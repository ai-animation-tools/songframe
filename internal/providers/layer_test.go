package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers/kling"
	"songframe/internal/savedlooks"
	"songframe/internal/texttest"
	"songframe/internal/tools"
)

// fakePaid — платный провайдер test для общей логики слоя: правила, вход, проверка входа и
// строка «Среды» задаются тестом.
type fakePaid struct {
	auth   mediaapi.AuthStatus
	login  func(ctx context.Context, options mediaapi.LoginOptions) mediaapi.LoginResult
	mu     sync.Mutex
	checks int
}

func (f *fakePaid) RequestRules() mediaapi.RequestRules {
	rules := kling.RequestRules()
	rules.FrameDefined = nil
	return rules
}

func (f *fakePaid) AuthStatus(context.Context, time.Duration) mediaapi.AuthStatus {
	f.mu.Lock()
	f.checks++
	f.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	return f.auth
}

func (f *fakePaid) Login(ctx context.Context, options mediaapi.LoginOptions) mediaapi.LoginResult {
	return f.login(ctx, options)
}

func (f *fakePaid) Environment() mediaapi.Environment {
	bundled := true
	return mediaapi.Environment{
		Checks: []mediaapi.EnvironmentCheck{{ID: "test", Label: fakeTitle, Detail: mediaapi.TextEnvironmentWaiting, Status: "pending", Bundled: &bundled, LoginProvider: "test", ProductionOnly: true}},
		Run: func(_ context.Context, update func(string, mediaapi.EnvironmentUpdate)) {
			ok, detail, elapsed := true, mediaapi.TextBundledClient, 0
			update("test", mediaapi.EnvironmentUpdate{Status: "done", OK: &ok, Detail: &detail, ElapsedMs: &elapsed})
		},
	}
}

const fakeTitle = "Тестовый сервис"

// withFake регистрирует test в реестре и таблице адаптеров.
func withFake(t *testing.T, fake *fakePaid) {
	t.Helper()
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: fakeTitle, Kinds: []string{"image", "video"}, Paid: true}))
	t.Cleanup(mediaadapters.Register("test", fake))
}

// loginLibrarySource выдаёт локальный список аккаунта без CLI, сети и остальных операций адаптера.
type loginLibrarySource struct {
	mediaapi.SavedLooks
	account string
	calls   int
}

func (s *loginLibrarySource) ListSavedLooks(context.Context, time.Duration) (mediaapi.SavedLookLibrary, error) {
	s.calls++
	return mediaapi.SavedLookLibrary{Account: s.account}, nil
}

// TestLoginInvalidatesSavedLooks — после успешного, неуспешного и отменённого входа память
// перечитывается: адаптер может сменить сеанс до отказа завершающего шага.
func TestLoginInvalidatesSavedLooks(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			source := &loginLibrarySource{account: "account-a"}
			store := savedlooks.Store{Dir: t.TempDir()}
			if _, _, err := store.Library(ctx, source, "test", 0, savedlooks.Cached); err != nil {
				t.Fatal(err)
			}
			fake := &fakePaid{login: func(context.Context, mediaapi.LoginOptions) mediaapi.LoginResult {
				source.account = "account-b"
				if outcome == "cancelled" {
					cancel()
				}
				return mediaapi.LoginResult{OK: outcome == "success"}
			}}
			withFake(t, fake)
			result, err := NewLayer(Options{}).Login(ctx, " TEST ", nil)
			if err != nil || result.OK != (outcome == "success") {
				t.Fatalf("вход: %+v %v", result, err)
			}
			library, _, err := store.Library(context.Background(), source, "test", 0, savedlooks.Cached)
			if err != nil || library.Account != "account-b" || source.calls != 2 {
				t.Fatalf("библиотека после входа: %+v %v, списков %d", library, err, source.calls)
			}
		})
	}
}

// Три читателя делят текущую проверку. После неё новый ответ адаптера
// определяет доступ независимо от текста предыдущего ответа.
func TestProviderAuthSharesCurrentCheck(t *testing.T) {
	const message = "Войдите."
	fake := &fakePaid{auth: mediaapi.AuthStatus{Status: agents.Unauthenticated, Message: message}}
	withFake(t, fake)
	layer := NewLayer(Options{})
	var wait sync.WaitGroup
	results := make([]agents.ProviderAuth, 3)
	failures := make([]error, len(results))
	for index := range results {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results[index], failures[index] = layer.ProviderAuth(context.Background(), " TEST ")
		}()
	}
	wait.Wait()
	for i, result := range results {
		if failures[i] != nil || result.Status != agents.Unauthenticated || result.Message != message {
			t.Fatalf("результат %+v, ошибка %v", result, failures[i])
		}
	}
	if fake.checks != 1 {
		t.Fatalf("проверок %d, ожидалась одна общая", fake.checks)
	}
	// Готовый результат не кэшируется; подтверждённый вход не несёт пояснения.
	fake.auth = mediaapi.AuthStatus{Status: agents.Authenticated, Message: "лишнее"}
	if result, err := layer.CheckAuth(context.Background(), "test"); err != nil || result != (agents.ProviderAuth{Status: agents.Authenticated}) || fake.checks != 2 {
		t.Fatalf("повтор %+v, проверок %d, ошибка %v", result, fake.checks, err)
	}
	fake.auth = mediaapi.AuthStatus{Status: "strange", Message: "лишнее"}
	result, err := layer.ProviderAuth(t.Context(), "test")
	if err != nil || result.Status != agents.AuthUnknown || fake.checks != 3 {
		t.Fatalf("неизвестный ответ %+v, проверок %d, ошибка %v", result, fake.checks, err)
	}
	if result.Message != textAuthCheckFailed(fakeTitle) || !strings.Contains(result.Message, fakeTitle) {
		t.Fatalf("пояснение сбоя проверки входа %q", result.Message)
	}
	if _, err := layer.ProviderAuth(context.Background(), "codex"); err == nil || err.Error() != textPaidExecutorMissing {
		t.Fatalf("не платный провайдер: %v", err)
	}
}

// Отмена завершает ожидание без ошибки вызова. Следующая попытка
// проверяет отдельный исход, когда адаптер не прислал объяснения.
func TestLoginAnnouncesURLAndCancels(t *testing.T) {
	started := make(chan struct{})
	reportURL := make(chan struct{})
	reported := make(chan struct{})
	fake := &fakePaid{login: func(ctx context.Context, options mediaapi.LoginOptions) mediaapi.LoginResult {
		if options.OpenBrowser || options.Timeout != 300*time.Second {
			t.Errorf("параметры входа %+v", options)
		}
		options.Report("BROWSER_NOT_OPENED")
		close(started)
		select {
		case <-reportURL:
		case <-ctx.Done():
			return mediaapi.LoginResult{Message: "прервано"}
		}
		options.Report("AUTHORIZE_URL https://example.invalid/authorize?x=1")
		options.Report("AUTHORIZE_URL https://example.invalid/second")
		close(reported)
		<-ctx.Done()
		return mediaapi.LoginResult{Message: "прервано"}
	}}
	withFake(t, fake)
	var opened []string
	layer := NewLayer(Options{OpenURL: func(url string) error { opened = append(opened, url); return nil }})
	var urls []LoginURL
	done := make(chan struct{})
	var result LoginResult
	var loginErr error
	go func() {
		result, loginErr = layer.Login(context.Background(), "test", func(url LoginURL) { urls = append(urls, url) })
		close(done)
	}()
	<-started
	t.Cleanup(func() { layer.CancelLogin("test") })
	if active := layer.ActiveLogins(); len(active) != 1 || active["test"] != "" {
		t.Fatalf("ожидание до адреса: %v", active)
	}
	close(reportURL)
	<-reported
	if active := layer.ActiveLogins(); len(active) != 1 || active["test"] != "https://example.invalid/authorize?x=1" {
		t.Fatalf("ожидание с адресом: %v", active)
	}
	layer.CancelLogin("TEST") // ключ — id как есть: другое написание не отменяет вход
	select {
	case <-done:
		t.Fatal("вход отменён ключом другого написания")
	case <-time.After(30 * time.Millisecond):
	}
	layer.CancelLogin("test")
	<-done
	if active := layer.ActiveLogins(); len(active) != 0 {
		t.Fatalf("снимок после отмены: %v", active)
	}
	if loginErr != nil || result.OK || result.Message != textLoginCancelled(fakeTitle) || !strings.Contains(result.Message, fakeTitle) {
		t.Fatalf("отмена %+v, ошибка %v", result, loginErr)
	}
	if len(opened) != 1 || opened[0] != "https://example.invalid/authorize?x=1" || len(urls) != 1 || urls[0] != (LoginURL{Provider: "test", URL: opened[0]}) {
		t.Fatalf("адреса %v %v", opened, urls)
	}
	// Пустой ответ после отмены не подтверждает вход и не открывает прежний адрес.
	calls := 0
	fake.login = func(context.Context, mediaapi.LoginOptions) mediaapi.LoginResult {
		calls++
		return mediaapi.LoginResult{OK: false}
	}
	result, err := layer.Login(t.Context(), "test", nil)
	if err != nil || result.OK || calls != 1 || len(layer.ActiveLogins()) != 0 || len(opened) != 1 {
		t.Fatalf("незавершённый вход %+v, ошибка %v, вызовов %d, адреса %v", result, err, calls, opened)
	}
	if result.Message != textLoginIncomplete(fakeTitle) || !strings.Contains(result.Message, fakeTitle) {
		t.Fatalf("пояснение незавершённого входа %q", result.Message)
	}
}

// Строки Git и Git LFS завершаются независимо. Журнал подставной
// программы учитывает оба запуска в произвольном порядке.
func TestCheckEnvironmentRowsAndGit(t *testing.T) {
	withFake(t, &fakePaid{})
	dir := t.TempDir()
	git := filepath.Join(dir, "git")
	if runtime.GOOS == "windows" {
		t.Skip("поддельный git — shell-скрипт")
	}
	checkCalls := func(log string, installed bool) {
		t.Helper()
		data, err := os.ReadFile(log)
		if !installed {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("вместо отсутствующей программы запущена другая: %q, ошибка %v", data, err)
			}
			return
		}
		calls := strings.Split(strings.TrimSpace(string(data)), "\n")
		slices.Sort(calls)
		if err != nil || !slices.Equal(calls, []string{"--version", "lfs version"}) {
			t.Fatalf("вызовы Git %q, ошибка %v", data, err)
		}
	}
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("GIT_TEST_LOG", log)
	const header = "#!/bin/sh\necho \"$*\" >> \"$GIT_TEST_LOG\"\n"
	script := header + "if [ \"$1\" = lfs ]; then printf '\\ngit-lfs/3.4.1 (GitHub; linux amd64; go 1.22.2)\\nлишняя строка\\n'; exit 0; fi\necho '  git version 2.43.0  '\n"
	if err := os.WriteFile(git, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	layer := NewLayer(Options{Git: git})
	var mu sync.Mutex
	var progress []mediaapi.EnvironmentCheck
	checks, err := layer.CheckEnvironment(context.Background(), func(check mediaapi.EnvironmentCheck) {
		mu.Lock()
		progress = append(progress, check)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, check := range checks {
		ids = append(ids, check.ID)
	}
	// Оба подключения Kling и test — строки платных провайдеров в порядке реестра, затем Git и Git LFS.
	if strings.Join(ids, ",") != "kling,kling-cn,test,git,git-lfs" {
		t.Fatalf("строки %v", ids)
	}
	gitRow := checks[3]
	if !gitRow.OK || gitRow.Detail != "git version 2.43.0" || gitRow.Status != "done" || gitRow.External == nil || !*gitRow.External || gitRow.ElapsedMs == nil {
		t.Fatalf("git %+v", gitRow)
	}
	// Деталь Git LFS — первая непустая строка вывода git lfs version.
	lfs := checks[4]
	if !lfs.OK || lfs.Detail != "git-lfs/3.4.1 (GitHub; linux amd64; go 1.22.2)" || lfs.Label != "Git LFS" || lfs.Hint != textGitLfsHint ||
		!lfs.ProductionOnly || lfs.External == nil || !*lfs.External || lfs.Status != "done" || lfs.ElapsedMs == nil {
		t.Fatalf("git lfs %+v", lfs)
	}
	if len(progress) < 10 || progress[0].Status != "pending" {
		t.Fatalf("прогресс %+v", progress)
	}
	checkCalls(log, true)
	// У каждой строки свой итог. Например, отсутствие подкоманды не должно
	// подменять сообщение самой программы Git или запускать её повторно.
	checkFailure := func(command, gitDetail, lfsDetail string, installed bool) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "calls")
		t.Setenv("GIT_TEST_LOG", log)
		t.Setenv("PATH", dir) // При ошибочной подстановке git из PATH запуск тоже попадёт в журнал.
		unchanged := watchFiles(t, dir)
		rows, err := NewLayer(Options{Git: command}).CheckEnvironment(t.Context(), nil)
		if err != nil || len(rows) != len(checks) {
			t.Fatalf("проверка %s: %v, %v", command, rows, err)
		}
		for i, detail := range []string{gitDetail, lfsDetail} {
			row := rows[i+3]
			if row.ID != ids[i+3] || row.OK || row.Status != "done" || row.ElapsedMs == nil || *row.ElapsedMs < 0 ||
				row.External == nil || !*row.External || !row.ProductionOnly || row.LoginProvider != "" {
				t.Fatalf("отказ %s: %+v", ids[i+3], row)
			}
			if row.Detail != detail || detail == "" {
				t.Fatalf("%s: получено %q, ожидалось %q", row.ID, row.Detail, detail)
			}
		}
		unchanged()
		checkCalls(log, installed)
	}
	missing := filepath.Join(dir, "нет")
	if !strings.Contains(textCommandNotFound(missing), missing) {
		t.Fatal("в сообщении нет пути к программе")
	}
	checkFailure(missing, textCommandNotFound(missing), textCommandNotFound(missing), false)
	writeGit := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(header+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	failing := writeGit("failing", "echo \"git: '$1' is not a git command.\" >&2\n[ \"$1\" = lfs ] && exit 1\nexit 3\n")
	checkFailure(failing, "git: '--version' is not a git command.", textGitLfsMissing, true)
	silent := writeGit("silent", "exit 3\n")
	if !strings.Contains(textCommandFailed(silent), silent+" --version") {
		t.Fatal("в сообщении нет команды проверки версии")
	}
	checkFailure(silent, textCommandFailed(silent), textGitLfsMissing, true)
}

func TestFirstLine(t *testing.T) {
	for text, want := range map[string]string{"": "", "\n  \n": "", " a \nb": "a", "\r\n x\r\ny": "x"} {
		if got := firstLine(text); got != want {
			t.Errorf("%q: %q, ожидалось %q", text, got, want)
		}
	}
}

// watchFiles сверяет пути и содержимое файлов после каждого отказа.
// Журнал запусков подставных команд находится вне проверяемой папки.
func watchFiles(t *testing.T, dir string) func() {
	t.Helper()
	before, err := golden.TreeDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if after, err := golden.TreeDigest(dir); err != nil || after != before {
			t.Fatalf("изменились файлы в %s, ошибка чтения %v", dir, err)
		}
	}
}

// TestCapabilitiesDispatch отличает неверный вид от неизвестного провайдера.
// Только поддерживаемая пара разрешает запрос каталога.
func TestCapabilitiesDispatch(t *testing.T) {
	withFake(t, &fakePaid{})
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "prompt.txt"), []byte("Синтетический запрос"), 0600); err != nil {
		t.Fatal(err)
	}
	unchanged := watchFiles(t, project)
	calls := 0
	layer := NewLayer(Options{Catalogs: &Catalogs{Run: catalogRun(0, &calls)}})
	for _, provider := range []string{"kling", "kling-cn", "test"} {
		caps, err := layer.Capabilities(t.Context(), project, "audio", provider)
		if !errors.Is(err, errMediaKindUnknown) || !reflect.DeepEqual(caps, mediaapi.Capabilities{}) || calls != 0 {
			t.Fatalf("вид медиа: %+v, ошибка %v, вызовов %d", caps, err, calls)
		}
		if err.Error() != textMediaKindUnknown || err.Error() == "" {
			t.Fatalf("объяснение отказа: %v", err)
		}
		unchanged()
	}
	for _, provider := range []string{"Kling", "unknown", ""} {
		caps, err := layer.Capabilities(t.Context(), project, "video", provider)
		if err != nil || calls != 0 || caps.Provider != provider || caps.Kind != "video" || caps.Available || caps.GenerationVerified ||
			caps.Models == nil || len(caps.Models) != 0 || len(caps.Problems) != 1 || caps.Problems[0] != textProviderUnsupported {
			t.Fatalf("%q: %+v %v, вызовов %d", provider, caps, err, calls)
		}
		if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`).MatchString(caps.CheckedAt) {
			t.Fatalf("checkedAt %q", caps.CheckedAt)
		}
		unchanged()
	}
	caps, err := layer.Capabilities(t.Context(), project, "image", "test")
	if err != nil || calls != 1 || !caps.Available || caps.Provider != "test" || caps.Kind != "image" || len(caps.Models) != 1 || caps.Models[0].ID != "m" {
		t.Fatalf("допустимая пара: %+v, ошибка %v, вызовов %d", caps, err, calls)
	}
	unchanged()
	if _, ok := layer.PaidMedia("kling", "video"); !ok {
		t.Fatal("платный адаптер Kling для видео")
	}
	if _, ok := layer.AgentImages("codex"); !ok {
		t.Fatal("исполнитель опор Codex")
	}
	if _, err := layer.ProjectAgentImages(" Kling "); err == nil || err.Error() != textImageAgentUnsupported {
		t.Fatalf("Kling не рисует опоры агентом: %v", err)
	}
	if _, err := layer.JobAgentImages(agents.Job{Provider: "claude"}); err == nil || err.Error() != textImageExecutorMissing {
		t.Fatalf("задание claude: %v", err)
	}
	if executor, err := layer.JobAgentImages(agents.Job{Provider: "codex"}); err != nil || executor.Provider() != "codex" {
		t.Fatalf("задание codex: %v", err)
	}
}

func TestAcceptsAudioInput(t *testing.T) {
	parse := func(text string) *dynvalue.Object {
		value, _ := dynvalue.Parse([]byte(text))
		return value.(*dynvalue.Object)
	}
	if AcceptsAudioInput([]CatalogReport{{Command: "a", Models: parse(`{"m":{"slots":{"first_image":{}}}}`)}}) {
		t.Fatal("без звукового слота")
	}
	if !AcceptsAudioInput([]CatalogReport{{Command: "a", Models: parse(`{"m":{"slots":{}}}`)}, {Command: "b", Models: parse(`{"m":{"slots":{"Voice_1":{}}}}`)}}) {
		t.Fatal("слот Voice_1 — звуковой вход")
	}
}

func TestCatalogSharesCurrentRequest(t *testing.T) {
	release := make(chan struct{})
	calls := 0
	var mu sync.Mutex
	catalogs := &Catalogs{Run: func(context.Context, string, string, []string) (tools.Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		<-release
		code := 0
		return tools.Result{Code: &code, Stdout: `{"reports":[],"problems":[]}`}, nil
	}}
	var wait sync.WaitGroup
	for range 3 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := catalogs.Read(context.Background(), "/клип", "kling", "image"); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wait.Wait()
	if _, err := catalogs.Read(context.Background(), "/клип", "kling", "image"); err != nil || calls != 2 {
		t.Fatalf("вызовов %d, ожидалось 2 (общий и новый): %v", calls, err)
	}
}

// TestPaidLifecycle — подготовка офлайн-подменой media_request prepare, проверка, отправка через
// владельца согласования и получение оригинала.
func TestPaidLifecycle(t *testing.T) {
	withFake(t, &fakePaid{})
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "ref.png"), png(64, 64), 0o666); err != nil {
		t.Fatal(err)
	}
	sum := func(data []byte) string { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }
	var spec *dynvalue.Object
	run := func(_ context.Context, _ string, name string, args []string) (tools.Result, error) {
		data, err := os.ReadFile(args[2])
		if err != nil {
			t.Fatal(err)
		}
		value, _ := dynvalue.Parse(data)
		spec = value.(*dynvalue.Object)
		dir := args[4]
		_ = os.MkdirAll(filepath.Join(dir, "inputs"), 0o777)
		prompt := []byte("Промпт.")
		_ = os.WriteFile(filepath.Join(dir, "prompt.txt"), prompt, 0o666)
		reference := png(64, 64)
		_ = os.WriteFile(filepath.Join(dir, "inputs", "ref.png"), reference, 0o666)
		request := `{"kind":"image","outputs":1,"prompt":{"path":"prompt.txt","sha256":"` + sum(prompt) + `"},"inputs":[{"path":"inputs/ref.png","sha256":"` + sum(reference) + `"}]}`
		_ = os.WriteFile(filepath.Join(dir, "request.json"), []byte(request), 0o666)
		_ = os.WriteFile(filepath.Join(dir, "attempt.json"), []byte(`{"status":"prepared","request_sha256":"`+sum([]byte(request))+`"}`), 0o666)
		code := 0
		return tools.Result{Code: &code, Stdout: `{"request_sha256":"` + sum([]byte(request)) + `"}`}, nil
	}
	paid, _ := PaidAdapter("test")
	media := NewPaidMedia(paid, "image", PaidOptions{Run: run})
	caps := mediaapi.Capabilities{Provider: "test", Kind: "image", Available: true, Models: []mediaapi.Model{{
		ID: "m", Command: "image_to_image", Arguments: json.RawMessage(`{"prompt":{},"image_count":{"allowed":["1"]}}`),
		Slots: json.RawMessage(`{"image_1":{"required":true}}`), Limits: json.RawMessage(`{}`),
	}}}
	input := PaidInput{Project: project, WorkDir: "attempt", Shot: "M01", Kind: "image", Command: "image_to_image", Model: "m", Prompt: "Промпт.",
		Inputs: []PaidInputItem{{Flag: "image", Path: "ref.png"}}, Outputs: 1, FrameID: "K01"}
	prepared, err := media.Prepare(context.Background(), input, caps)
	if err != nil {
		t.Fatal(err)
	}
	if got := dynvalue.Stringify(spec); !strings.Contains(got, `"model_selection":{"preferredModel":"m","selectedModel":"m","reason":"Предпочтительная модель m поддерживает все параметры запроса."}`) ||
		!strings.Contains(got, `"parameters":{"image_count":1}`) || !strings.Contains(got, `"inputs":[{"flag":"input","slot":"image_1","path":"`+filepath.Join(project, "ref.png")) {
		t.Fatalf("spec %s", got)
	}
	if prepared.RequestDir != filepath.Join(project, "attempt") || prepared.FrameID != "K01" {
		t.Fatalf("подготовка %+v", prepared)
	}
	if _, err := media.Collect(prepared); err == nil || err.Error() != textOriginalsIncomplete {
		t.Fatalf("до скачивания: %v", err)
	}
	var actions []string
	execute := func(_ context.Context, action string, _ PreparedRequest) error {
		actions = append(actions, action)
		return nil
	}
	if _, err := media.Submit(context.Background(), prepared, execute); err != nil {
		t.Fatal(err)
	}
	original := png(32, 16)
	if err := os.WriteFile(filepath.Join(prepared.RequestDir, "out.png"), original, 0o666); err != nil {
		t.Fatal(err)
	}
	attempt := `{"status":"downloaded","generation_id":"g","request_sha256":"` + prepared.RequestSha + `","downloads":[{"number":1,"path":"out.png","bytes":` + dynvalue.NumberToString(float64(len(original))) + `,"sha256":"` + sum(original) + `"}]}`
	if err := os.WriteFile(filepath.Join(prepared.RequestDir, "attempt.json"), []byte(attempt), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Submit(context.Background(), prepared, execute); err == nil || err.Error() != textAlreadySubmitted {
		t.Fatalf("повторная отправка: %v", err)
	}
	if _, err := media.Resume(context.Background(), prepared, execute); err != nil || strings.Join(actions, ",") != "submit,resume" {
		t.Fatalf("resume: %v %v", err, actions)
	}
	artifacts, err := media.Collect(prepared)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 || artifacts[0].Width != 32 || artifacts[0].Height != 16 || artifacts[0].FrameID != "K01" || artifacts[0].SHA256 != sum(original) {
		t.Fatalf("оригиналы %+v", artifacts)
	}
	if err := os.WriteFile(filepath.Join(prepared.RequestDir, "prompt.txt"), []byte("Другой."), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Collect(prepared); err == nil || err.Error() != textRequestInputChanged {
		t.Fatalf("изменённый промпт: %v", err)
	}
}

// TestTextsMatchFrontend сверяет подписи и отказы по ключам. В частности,
// совет продолжить уже отправленную попытку не подходит для изменённого запроса.
func TestTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "media.ts", "mediaTexts"), map[string]string{
		"jsonObjectRequired":      textJSONObjectRequired,
		"slotRequiresNamedInput":  textSlotRequiresNamed,
		"modelNotDeclared":        textModelNotDeclared,
		"invalidRequest":          textInvalidRequest,
		"outputCountMismatch":     textOutputCountMismatch,
		"invalidNamedInput":       textInvalidNamedInput,
		"localInputsRequired":     textLocalInputsRequired,
		"invalidCombinedLimit":    textInvalidCombinedLimit,
		"combinedLimitExceeded":   textCombinedLimitExceeded,
		"executorKindMismatch":    textExecutorKindMismatch,
		"requestShaMissing":       textRequestShaMissing,
		"executorRequestMismatch": textExecutorRequestMismach,
		"requestChanged":          textRequestChanged,
		"requestInputsDamaged":    textRequestInputsDamaged,
		"requestInputChanged":     textRequestInputChanged,
		"alreadySubmitted":        textAlreadySubmitted,
		"originalsIncomplete":     textOriginalsIncomplete,
		"originalListDamaged":     textOriginalListDamaged,
		"originalChanged":         textOriginalChanged,
		"originalHashMismatch":    textOriginalHashMismatch,
		"invalidImage":            textInvalidImage,
		"imageExtensionMismatch":  textImageExtensionMismatch,
		"invalidVideo":            textInvalidVideo,
	})
	texttest.Check(t, texttest.Read(t, "application.ts", "applicationTexts"), map[string]string{
		"paidExecutorMissing":   textPaidExecutorMissing,
		"providerUnsupported":   textProviderUnsupported,
		"mediaKindUnknown":      textMediaKindUnknown,
		"imageAgentUnsupported": textImageAgentUnsupported,
		"imageExecutorMissing":  textImageExecutorMissing,
	})
	texttest.Check(t, texttest.Read(t, "environment.ts", "environmentTexts"), map[string]string{
		"gitLabel":        textGitLabel,
		"gitHint":         textGitHint,
		"gitLfsLabel":     textGitLfsLabel,
		"gitLfsHint":      textGitLfsHint,
		"gitLfsMissing":   textGitLfsMissing,
		"versionChecking": textVersionChecking,
		"waiting":         mediaapi.TextEnvironmentWaiting,
	})
	texttest.Check(t, texttest.Read(t, "providers.ts", "providerTexts"), map[string]string{
		"bundledClient": mediaapi.TextBundledClient,
	})
}

// catalogRun — подмена media_request capabilities: сначала сбой первых failures вызовов, затем модели.
func catalogRun(failures int, calls *int) func(context.Context, string, string, []string) (tools.Result, error) {
	return func(context.Context, string, string, []string) (tools.Result, error) {
		*calls++
		if *calls <= failures {
			code := 1
			return tools.Result{Code: &code, Stderr: "сеть недоступна"}, nil
		}
		code := 0
		return tools.Result{Code: &code, Stdout: `{"reports":[{"command":"image_to_image","models":{"m":{"arguments":{"prompt":{}},"slots":{"image_1":{"required":true}},"limits":{}}}}],"problems":[]}`}, nil
	}
}

func TestCapabilitiesRetriesCatalogError(t *testing.T) {
	withFake(t, &fakePaid{})
	paid, _ := PaidAdapter("test")
	calls := 0
	media := NewPaidMedia(paid, "image", PaidOptions{Run: catalogRun(1, &calls)})
	caps := media.Capabilities(context.Background(), "/клип")
	if !caps.Available || len(caps.Problems) != 0 || calls != 2 {
		t.Fatalf("после одного сбоя: %+v, вызовов %d", caps, calls)
	}
}

func TestCapabilitiesRefusalNamesCatalogError(t *testing.T) {
	withFake(t, &fakePaid{})
	paid, _ := PaidAdapter("test")
	calls := 0
	media := NewPaidMedia(paid, "image", PaidOptions{Run: catalogRun(100, &calls)})
	caps := media.Capabilities(context.Background(), "/клип")
	if caps.Available || calls != 2 {
		t.Fatalf("сбой постоянный: %+v, вызовов %d, ожидался один повтор", caps, calls)
	}
	_, err := SelectPaidRequest(paid, PaidInput{Kind: "image", Command: "image_to_image"}, caps, nil)
	want := "Нет подтверждённых возможностей выбранного медиа Тестовый сервис: сеть недоступна. Повторите попытку."
	if err == nil || err.Error() != want {
		t.Fatalf("%v, ожидалось %q", err, want)
	}
	if got := TextCapabilitiesUnavailableWith("S", []string{"a", "b", "c", "d"}); got != "Нет подтверждённых возможностей выбранного медиа S: a; b и ещё 2. Повторите попытку." {
		t.Fatal(got)
	}
	if got := TextCapabilitiesUnavailableWith("S", nil); got != textCapabilitiesUnavailable("S") {
		t.Fatal(got)
	}
	calls = 0
	// Отмена завершает ожидание, но общий запрос каталога может ещё выполняться.
	// synctest.Test возвращается после завершения всех его горутин.
	synctest.Test(t, func(t *testing.T) {
		cancelled, cancel := context.WithCancel(t.Context())
		cancel()
		NewPaidMedia(paid, "image", PaidOptions{Run: catalogRun(100, &calls)}).Capabilities(cancelled, "/клип")
	})
	if calls > 1 {
		t.Fatalf("при отменённом ctx повтора быть не должно: %d", calls)
	}
}
