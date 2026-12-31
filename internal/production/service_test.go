package production_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/acceptshot"
	"songframe/internal/buildreview"
	"songframe/internal/jobs"
	"songframe/internal/mediacmd"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/promptlog"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// Тесты общей логики производства на тестовом провайдере test (internal/mediatest): платные
// сервисы и сеть не вызываются, отправки считаются по журналу calls.jsonl тестового сервиса.
// Проект — копия образца checks-base; пакет M03 готовится настоящими инструментами shot_workflow
// и media_request.

const pricing = `{"schema_version": 1, "currency": "credits", "models": {"test-video": {"base_credits": 2, "per_second": {"1080p": 7, "720p": null}}, "test-video-fast": {"base_credits": 0, "per_second": {"1080p": null}}}, "observed": []}`

// env — проект, тестовый сервис, менеджер заданий и сервис производства одного теста.
type env struct {
	t       *testing.T
	project string
	pkg     string
	// pricing — таблица цен окружения: тест переписывает её, чтобы цена изменилась после оценки.
	pricing string
	service *mediatest.Service
	jobs    *jobs.Manager
	prod    *production.Service
	tokens  int
}

func copyTree(t *testing.T, source, target string) {
	t.Helper()
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(source, path)
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) tool(name string, args ...string) tools.Result {
	e.t.Helper()
	result, err := tools.Run(e.project, name, args)
	if err != nil || result.Code == nil || *result.Code != 0 {
		e.t.Fatalf("%s %v: %s %s %v", name, args, result.Stdout, result.Stderr, err)
	}
	return result
}

// newEnv — проект с пакетом M03 на вопросе отправки подготовленного запроса (request_choice).
func newEnv(t *testing.T, model string) *env {
	t.Helper()
	return newEnvSpec(t, model, "")
}

// newEnvSpec — newEnv с дополнительными полями extra замороженного запроса (`, "поле": …`).
func newEnvSpec(t *testing.T, model, extra string) *env {
	t.Helper()
	root := t.TempDir()
	project := filepath.Join(root, "Проект клипа")
	copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
	// Провайдер видео проекта выбран явно: без provider_selected повтор и отправка не разрешены.
	settings := filepath.Join(project, "plan", "project.json")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(strings.Replace(string(data), `"provider": "test",`, `"provider": "test", "provider_selected": true,`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Образец содержит пакет M03 на согласовании опор; тест готовит свой пакет с запросом.
	if err := os.RemoveAll(filepath.Join(project, "plan", "batches", "M03-attempt-01")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{"image", "video"}, Paid: true}))
	serviceDir := filepath.Join(root, "service")
	service, err := mediatest.New(serviceDir, toolrt.NewDict())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(serviceDir, "video.mp4"), []byte("\x00\x00\x00\x18ftypmp42original video bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	configure(t, service, `{"balance": 1000, "results": {"video": "video.mp4"}}`)
	t.Cleanup(service.Register())
	// Инструменты и журнал приёмки должны использовать один временный профиль.
	t.Setenv("SONGFRAME_LOCAL_DIR", filepath.Join(root, "state"))
	if err := os.WriteFile(filepath.Join(root, "pricing.json"), []byte(pricing), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(filepath.Join(root, "jobs-state"), jobs.Options{SkipRestore: true})
	e := &env{t: t, project: project, service: service, jobs: manager}
	e.pricing = filepath.Join(root, "pricing.json")
	e.prod = production.New(production.Options{Jobs: manager, PricingFile: e.pricing, NewToken: func() string {
		e.tokens++
		return "token-" + string(rune('a'+e.tokens-1))
	}})
	e.pkg = filepath.Join(project, "plan", "batches", "M03-attempt-01")
	e.prepareVideo(model, extra, "Один дубль.", mediatest.BuiltinPNG)
	return e
}

// prepareVideo создаёт отдельный замороженный запрос M03 в выбранной папке попытки.
func (e *env) prepareVideo(model, extra, prompt string, frame []byte) {
	e.t.Helper()
	e.prepareVideoAt(model, extra, prompt, frame, "1080p")
}

// prepareVideoAt задаёт разрешение до заморозки запроса.
func (e *env) prepareVideoAt(model, extra, prompt string, frame []byte, resolution string) {
	t := e.t
	t.Helper()
	spec := t.TempDir()
	if err := os.WriteFile(filepath.Join(spec, "prompt.txt"), []byte(prompt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spec, "frame.png"), frame, 0o644); err != nil {
		t.Fatal(err)
	}
	request := `{"schema_version": 1, "shot": "M03", "kind": "video", "provider": "test", "command": "image_to_video", "model": "` + model +
		`", "parameters": {"duration": 5, "resolution": "` + resolution + `"}, "inputs": [{"flag": "input", "slot": "first_image", "path": "frame.png", "role": "first"}], "prompt_file": "prompt.txt", "outputs": 1` + extra + `}`
	if err := os.WriteFile(filepath.Join(spec, "spec.json"), []byte(request), 0o644); err != nil {
		t.Fatal(err)
	}
	e.tool("shot_workflow", "init", "M03", "--dir", e.pkg)
	e.tool("media_request", "prepare", "--request", filepath.Join(spec, "spec.json"), "--work-dir", filepath.Join(e.pkg, "request"))
	for _, stage := range []string{"keyframes_review", "prompt_review"} {
		e.tool("shot_workflow", "set-stage", "--dir", e.pkg, stage)
	}
	e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "request_choice", "--request-dir", "request")
	e.tool("shot_workflow", "ask", "--dir", e.pkg, "--stage", "request_choice")
}

func configure(t *testing.T, service *mediatest.Service, text string) {
	t.Helper()
	value, err := toolrt.LoadsJSON(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Configure(value.(*toolrt.Dict)); err != nil {
		t.Fatal(err)
	}
}

// view — пакет M03 после обновления.
func (e *env) view() *production.PackageView {
	e.t.Helper()
	view, err := production.ReadPackage(e.project, e.pkg)
	if err != nil || view == nil {
		e.t.Fatalf("пакет: %v", err)
	}
	return view
}

func (e *env) sha() string { return *e.view().Request.SHA256 }

func (e *env) quote() production.Quote {
	e.t.Helper()
	view := e.view()
	quote, err := e.prod.Quote(e.project, e.pkg, *view.Request.SHA256, view.DecisionToken)
	if err != nil {
		e.t.Fatalf("оценка: %v", err)
	}
	return quote
}

func (e *env) submit(quote production.Quote, consent string) (jobs.Info, error) {
	view := e.view()
	return e.prod.Submit(e.project, e.pkg, *view.Request.SHA256, view.DecisionToken, quote.Token, consent)
}

func (e *env) wait(info jobs.Info) jobs.Info {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	finished, err := e.jobs.Wait(ctx, info.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return finished
}

func (e *env) paid() int { return len(e.service.Calls("submit")) }

func attempt(t *testing.T, pkg string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(pkg, "request", "attempt.json"))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// TestSubmitRequiresQuote — без оценки, с чужим SHA или прямым ответом send отправки нет.
func TestSubmitRequiresQuote(t *testing.T) {
	e := newEnv(t, "test-video")
	view := e.view()
	if err := e.rejectedSubmit(production.Quote{}); !errors.Is(err, production.ErrQuoteRequired) {
		t.Fatalf("отправка без оценки: %v", err)
	}
	check := e.beforeRefusal()
	if err := e.prod.Decide(e.project, e.pkg, "send", "", view.DecisionToken, ""); err == nil {
		t.Fatal("send через decide должен отклоняться")
	}
	if _, err := e.prod.Quote(e.project, e.pkg, strings.Repeat("0", 64), view.DecisionToken); err == nil {
		t.Fatal("оценка чужого SHA должна отклоняться")
	}
	check()
	quote := e.quote()
	if quote.Verdict != production.VerdictOK || quote.Credits == nil || *quote.Credits != 37 || quote.RequestSha != *view.Request.SHA256 {
		t.Fatalf("оценка %+v", quote)
	}
	check = e.beforeRefusal()
	if _, err := e.prod.Submit(e.project, e.pkg, strings.Repeat("0", 64), view.DecisionToken, quote.Token, ""); !errors.Is(err, production.ErrQuoteRequired) {
		t.Fatalf("отправка по другому SHA: %v", err)
	}
	check()
	// Неудачная попытка сожгла оценку: прежний token больше не действует.
	check = e.beforeRefusal()
	if _, err := e.submit(quote, ""); !errors.Is(err, production.ErrQuoteRequired) {
		t.Fatalf("повтор после отказа: %v", err)
	}
	check()
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// Потеря или порча квитанции уже после оценки останавливает и отправку,
// и новую оценку до запроса баланса. При открытии видна только порча.
func TestFrameOriginsBlockPayment(t *testing.T) {
	for _, missing := range []bool{false, true} {
		e := newEnv(t, "test-video")
		production.AddFrameOrigin(t, e.project, e.pkg)
		quote := e.quote()
		path := filepath.Join(e.pkg, "continuity", production.FrameOriginsFile)
		if missing {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
			t.Fatal(err)
		}
		check := e.beforeRefusal()
		view := e.view()
		origins := production.CheckFrameOrigins(e.project, e.pkg)
		if len(origins.Problems)+len(origins.Missing) != 1 || (len(origins.Missing) == 1) != missing || !slices.Equal(view.Problems, origins.Problems) {
			t.Fatalf("стык при открытии: %+v, %v", origins, view.Problems)
		}
		want := strings.Join(append(origins.Problems, origins.Missing...), " ")
		check()
		if err := e.rejectedSubmit(quote); err.Error() != want {
			t.Fatalf("отправка со спорным стыком: %v", err)
		}
		check = e.beforeRefusal()
		if got, err := e.prod.Quote(e.project, e.pkg, *view.Request.SHA256, view.DecisionToken); err == nil || err.Error() != want || got.Token != "" {
			t.Fatalf("оценка со спорным стыком: %v", err)
		}
		check()
	}
}

// TestSubmitOnceAndRetrieve — согласованная оценка даёт одну отправку; двойной клик и повтор
// с тем же token новой оплаты не создают; результат скачивается, пакет ждёт просмотра.
func TestSubmitOnceAndRetrieve(t *testing.T) {
	e := newEnv(t, "test-video")
	quote := e.quote()
	var wait sync.WaitGroup
	results := make([]error, 2)
	infos := make([]jobs.Info, 2)
	for index := range results {
		wait.Add(1)
		go func() {
			defer wait.Done()
			infos[index], results[index] = e.submit(quote, "")
		}()
	}
	wait.Wait()
	started := 0
	var info jobs.Info
	for index, err := range results {
		if err == nil {
			started++
			info = infos[index]
		}
	}
	if started != 1 {
		t.Fatalf("запущено заданий %d: %v", started, results)
	}
	finished := e.wait(info)
	if finished.Status != jobs.StatusDone {
		t.Fatalf("задание %+v", finished)
	}
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
	if _, err := e.submit(quote, ""); err == nil {
		t.Fatal("повтор с тем же token")
	}
	view := e.view()
	if view.Stage != "downloaded" || view.Pending() == nil || view.Pending().Stage != "downloaded" || view.Request == nil || view.Request.AttemptStatus == nil || *view.Request.AttemptStatus != "downloaded" {
		t.Fatalf("после получения: этап %s", view.Stage)
	}
	// Повторное получение по сохранённому ID не отправляет запрос заново.
	resumed, err := e.prod.Resume(e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(resumed)
	if e.paid() != 1 {
		t.Fatalf("resume отправил запрос: %d", e.paid())
	}
}

// TestQuoteChangesBurnConsent — смена материалов после оценки делает её недействительной.
func TestQuoteChangesBurnConsent(t *testing.T) {
	e := newEnv(t, "test-video")
	quote := e.quote()
	// Изменение постановки плана меняет decisionToken пакета.
	scenes := filepath.Join(e.project, "plan", "scenes.json")
	data, _ := os.ReadFile(scenes)
	if err := os.WriteFile(scenes, []byte(strings.Replace(string(data), `"id": "M03"`, `"id": "M03"`, 1)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.submit(quote, ""); err == nil {
		t.Fatal("отправка после смены материалов")
	}
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestUnknownPriceNeedsConsent — неизвестная цена: без согласия отказ, согласие той же оценки
// даёт одну отправку; согласие не переносится на новую оценку.
func TestUnknownPriceNeedsConsent(t *testing.T) {
	e := newEnv(t, "test-video-fast")
	configure(t, e.service, `{"balance":null,"submit":{"credits_consumed":17}}`)
	quote := e.quote()
	if quote.Verdict != production.VerdictUnknown || quote.Credits != nil || quote.Balance != nil || quote.FromObservedCharge {
		t.Fatalf("оценка %+v", quote)
	}
	if _, err := e.submit(quote, ""); err == nil {
		t.Fatal("неизвестная цена без согласия")
	}
	first := e.quote()
	second := e.quote()
	// Новая оценка сжигает прежнюю вместе с согласием на её неизвестную цену. Отказ по неизвестной
	// оценке не трогает действующую, поэтому следующий шаг проверяет её саму.
	if _, err := e.submit(first, first.Token); err == nil {
		t.Fatal("согласие прежней оценки после новой")
	}
	if _, err := e.submit(second, first.Token); err == nil {
		t.Fatal("согласие другой оценки")
	}
	third := e.quote()
	info, err := e.submit(third, third.Token)
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(info); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	// В следующей попытке меняется промпт, тарифная конфигурация совпадает с прежним списанием.
	configure(t, e.service, `{"balance":1000}`)
	e.pkg = filepath.Join(e.project, "plan", "batches", "M03-attempt-02")
	e.prepareVideo("test-video-fast", "", "Тот же запрос по тарифу с другим промптом.", mediatest.BuiltinPNG)
	observed := e.quote()
	if observed.Verdict != production.VerdictOK || observed.Credits == nil || *observed.Credits != 17 || !observed.FromObservedCharge {
		t.Fatalf("ожидалась цена из прежнего списания: %+v", observed)
	}
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestUnknownPriceBecameKnown — согласие давалось на неизвестную цену: если перед отправкой цена стала
// известной, отправка отказывает без оплаты даже при достаточном остатке; пользователь видит новую
// оценку с ценой и подтверждает уже её.
func TestUnknownPriceBecameKnown(t *testing.T) {
	e := newEnv(t, "test-video-fast")
	quote := e.quote()
	if quote.Verdict != production.VerdictUnknown || quote.Credits != nil {
		t.Fatalf("оценка %+v", quote)
	}
	known := strings.Replace(pricing, `"test-video-fast": {"base_credits": 0, "per_second": {"1080p": null}}`, `"test-video-fast": {"base_credits": 0, "per_second": {"1080p": 3}}`, 1)
	if err := os.WriteFile(e.pricing, []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.submit(quote, quote.Token); err == nil {
		t.Fatal("согласие на неизвестную цену отправило по известной")
	}
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
	fresh := e.quote()
	if fresh.Verdict != production.VerdictOK || fresh.Credits == nil {
		t.Fatalf("новая оценка %+v", fresh)
	}
	info, err := e.submit(fresh, "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestNewQuoteBurnsPrevious — у пакета действует только последняя оценка: прежняя после «Обновить
// стоимость» не отправляет (с согласием на неизвестную цену — TestUnknownPriceNeedsConsent).
func TestNewQuoteBurnsPrevious(t *testing.T) {
	e := newEnv(t, "test-video")
	first := e.quote()
	second := e.quote()
	if _, err := e.submit(first, ""); err == nil {
		t.Fatal("прежняя известная оценка после новой")
	}
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
	info, err := e.submit(second, "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestInsufficientBalance — известная нехватка средств блокирует отправку даже с согласием.
func TestInsufficientBalance(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"balance": 10}`)
	quote := e.quote()
	if quote.Verdict != production.VerdictInsufficientBalance {
		t.Fatalf("оценка %+v", quote)
	}
	if _, err := e.submit(quote, quote.Token); err == nil {
		t.Fatal("отправка при нехватке средств")
	}
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestUnknownBalanceBlocksPayment — согласие на неизвестную цену не заменяет
// сверку остатка, когда цена известна.
func TestUnknownBalanceBlocksPayment(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"balance": null}`)
	quote := e.quote()
	if quote.Verdict != production.VerdictUnknown || quote.Credits == nil || *quote.Credits != 37 || quote.Balance != nil {
		t.Fatalf("оценка %+v", quote)
	}
	check := e.beforeRefusal()
	if _, err := e.submit(quote, quote.Token); !errors.Is(err, production.ErrQuoteRequired) {
		t.Fatalf("отправка при неизвестном остатке: %v", err)
	}
	check()
}

// TestPriceChangedBeforeSubmit — после оценки и нехватка средств, и новый тариф
// требуют повторного подтверждения, даже если денег на новую цену хватает.
func TestPriceChangedBeforeSubmit(t *testing.T) {
	e := newEnv(t, "test-video")
	quote := e.quote()
	configure(t, e.service, `{"balance": 20}`)
	e.rejectedSubmit(quote, "account")

	configure(t, e.service, `{"balance": 42}`)
	quote = e.quote()
	if quote.Verdict != production.VerdictOK || quote.Credits == nil || *quote.Credits != 37 {
		t.Fatalf("исходная оценка %+v", quote)
	}
	changed := strings.Replace(pricing, `"1080p": 7`, `"1080p": 8`, 1)
	if err := os.WriteFile(e.pricing, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	e.rejectedSubmit(quote, "account")

	// Новую цену (2 + 5 × 8) можно подтвердить при остатке ровно на одну отправку.
	fresh := e.quote()
	if fresh.Verdict != production.VerdictOK || fresh.Credits == nil || *fresh.Credits != 42 || fresh.Balance == nil || *fresh.Balance != 42 {
		t.Fatalf("новая оценка %+v", fresh)
	}
	submitted(t, e, fresh)
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestServiceRefusalAsksAgain — явный отказ сервиса оставляет попытку неотправленной: пакет снова
// спрашивает об отправке, прежняя оценка не действует.
func TestServiceRefusalAsksAgain(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"submit": {"reject": "Сервис отклонил запрос."}}`)
	quote := e.quote()
	info, err := e.submit(quote, "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(info); finished.Status != jobs.StatusFailed {
		t.Fatalf("задание %+v", finished)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && e.view().Pending() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	view := e.view()
	if attempt(t, e.pkg)["status"] != "prepared" || view.Pending() == nil || view.Pending().Stage != "request_choice" {
		t.Fatalf("после отказа: статус %v, этап %s", attempt(t, e.pkg)["status"], view.Stage)
	}
	if _, err := e.submit(quote, ""); err == nil {
		t.Fatal("повтор после ошибки без новой оценки")
	}
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestOrderStopped отличает окончательный ответ сервиса от обрыва загрузки.
// В обоих случаях ID уже записан и попытка не должна попасть на приёмку.
func TestOrderStopped(t *testing.T) {
	for _, test := range []struct{ status, config, message string }{
		{"failed", `{"poll":{"status":"failed"}}`, "Продолжить получение нельзя"},
		{"download_pending", `{"fetch_errors":[1]}`, "Нажмите «Продолжить получение»"},
	} {
		t.Run(test.status, func(t *testing.T) {
			e := newEnv(t, "test-video")
			configure(t, e.service, test.config)
			quote := e.quote()
			info, err := e.submit(quote, "")
			if err != nil {
				t.Fatal(err)
			}
			done := e.wait(info)
			if done.Status != jobs.StatusFailed || done.Error == nil {
				t.Fatalf("ожидалась остановка с причиной, статус %s", done.Status)
			}
			if !strings.Contains(*done.Error, test.message) || strings.Contains(*done.Error, e.project) {
				t.Fatalf("причина остановки: %s", *done.Error)
			}
			v := e.view()
			if v.Stage != "submitted" || v.Pending() != nil || v.Request == nil || v.Request.AttemptStatus == nil || *v.Request.AttemptStatus != test.status ||
				v.Request.GenerationID == nil || *v.Request.GenerationID != "test-generation-1" || len(v.Request.Downloads) != 0 {
				t.Fatal("неверное состояние заказа")
			}
			if _, err := e.submit(quote, ""); err == nil || e.paid() != 1 || len(e.service.Calls("poll")) != 1 {
				t.Fatal("повторная отправка или лишний опрос")
			}
			if test.status == "failed" {
				if v.StageLabel != "заказ завершён с ошибкой" || len(e.service.Calls("fetch")) != 0 {
					t.Fatal("ожидание после отказа")
				}
				return
			}
			calls := len(e.service.Calls(""))
			resume, err := e.prod.Resume(e.project, e.pkg)
			if err != nil {
				t.Fatal(err)
			}
			if result := e.wait(resume); result.Status != jobs.StatusDone {
				t.Fatal(result.Log)
			}
			checkProviderCalls(t, e.service, calls, []string{"poll", "fetch"})
			got := e.view()
			if e.service.Calls("poll")[1].Value("generation_id") != *v.Request.GenerationID || got.Stage != "downloaded" || got.Pending() == nil || len(got.Request.Downloads) != 1 {
				t.Fatal("не восстановлен результат прежнего заказа")
			}
		})
	}
}

// TestBrokenSubmissionWithoutID — обрыв после отправки без ID: исход неизвестен, вопрос не
// возвращается, получение и повтор недоступны до решения пользователя.
func TestBrokenSubmissionWithoutID(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"submit": "unknown"}`)
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(info); finished.Status != jobs.StatusFailed || finished.Error == nil || !strings.Contains(*finished.Error, "историю генераций") {
		t.Fatalf("задание %+v", finished)
	}
	time.Sleep(50 * time.Millisecond)
	if status := attempt(t, e.pkg)["status"]; status != "submission_unknown" {
		t.Fatalf("статус %v", status)
	}
	if _, err := e.prod.Resume(e.project, e.pkg); err == nil {
		t.Fatal("получение без ID")
	}
	if _, err := e.prod.Quote(e.project, e.pkg, e.sha(), e.view().DecisionToken); err == nil {
		t.Fatal("оценка при неизвестном исходе")
	}
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestUnknownOutcomeWithoutID — сбой после отправки без ID: получение недоступно; «не создано»
// возвращает вопрос отправки, «прикрепить» делает файл оригиналом без новой оплаты.
func TestUnknownOutcomeWithoutID(t *testing.T) {
	e := newEnv(t, "test-video")
	path := filepath.Join(e.pkg, "request", "attempt.json")
	state := attempt(t, e.pkg)
	state["status"] = "submission_unknown"
	data, _ := json.MarshalIndent(state, "", "  ")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "submitted")
	if _, err := e.prod.Resume(e.project, e.pkg); err == nil {
		t.Fatal("получение без ID")
	}
	if _, err := e.prod.Regenerate(e.project, "M03", ""); err == nil {
		t.Fatal("повтор при неизвестном исходе")
	}
	if err := e.prod.DiscardAttempt(e.project, e.pkg); err == nil {
		t.Fatal("удаление незавершённой отправки")
	}
	file := filepath.Join(t.TempDir(), "result.mp4")
	if err := os.WriteFile(file, []byte("\x00\x00\x00\x18ftypmp42manual"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.prod.AttachResult(e.project, e.pkg, []string{"relative.mp4"}, false); err == nil {
		t.Fatal("относительный путь файла")
	}
	info, err := e.prod.AttachResult(e.project, e.pkg, []string{file}, false)
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(info); finished.Status != jobs.StatusDone {
		t.Fatalf("задание %+v", finished)
	}
	if e.paid() != 0 || e.view().Stage != "downloaded" {
		t.Fatalf("отправок %d, этап %s", e.paid(), e.view().Stage)
	}
}

// TestMarkNotCreated — генерации нет: попытка снова ждёт подтверждения, нужна новая оценка.
func TestMarkNotCreated(t *testing.T) {
	e := newEnv(t, "test-video")
	path := filepath.Join(e.pkg, "request", "attempt.json")
	state := attempt(t, e.pkg)
	state["status"] = "submitting"
	data, _ := json.MarshalIndent(state, "", "  ")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "submitted")
	if err := e.prod.MarkNotCreated(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	view := e.view()
	if view.Stage != "request_choice" || view.Pending() == nil || attempt(t, e.pkg)["status"] != "prepared" {
		t.Fatalf("после «не создано»: этап %s, статус %v", view.Stage, attempt(t, e.pkg)["status"])
	}
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// TestRestartLosesQuotes — оценки живут в памяти: новый сервис (перезапуск) не принимает прежний
// token, а получение по сохранённому ID после перезапуска новой оплаты не создаёт.
func TestRestartLosesQuotes(t *testing.T) {
	e := newEnv(t, "test-video")
	quote := e.quote()
	restarted := production.New(production.Options{Jobs: e.jobs})
	view := e.view()
	if _, err := restarted.Submit(e.project, e.pkg, *view.Request.SHA256, view.DecisionToken, quote.Token, ""); err == nil {
		t.Fatal("оценка пережила перезапуск")
	}
	if e.paid() != 0 {
		t.Fatalf("отправок %d", e.paid())
	}
}

// Сохранённая ранее попытка после удаления остаётся в журнале расходов.
func TestDiscardSavedRequest(t *testing.T) {
	e := newEnv(t, "test-video")
	e.savedRequest(false)
	// Сохранение не заменяет оценку и согласие на отправку.
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	if e.paid() != 1 {
		t.Fatalf("отправок %d", e.paid())
	}
	// Платная отправка — ровно одна запись журнала отправок с промптом и номером генерации.
	logged, err := promptlog.List(e.project, "")
	if err != nil || len(logged) != 1 || logged[0].JobID != info.ID || !logged[0].Paid || logged[0].Status != promptlog.StatusCompleted || logged[0].Place == nil || logged[0].Place.Shot != "M03" {
		t.Fatalf("журнал отправок %+v %v", logged, err)
	}
	if record, _ := promptlog.Get(e.project, logged[0].ID); record == nil || record.Prompt == "" || record.Paid == nil || record.Paid.GenerationID == nil {
		t.Fatalf("запись отправки %+v", record)
	}
	// Монтаж ссылается на скачанный оригинал по прежнему пути. До удаления
	// черновика отказ от попытки не должен оборвать эту ссылку.
	draft := filepath.Join(e.project, "plan/montage/cut.json")
	original := e.view().Request.Downloads[0]
	relative, err := filepath.Rel(e.project, original)
	if err != nil {
		t.Fatal(err)
	}
	writeJSONFile(t, draft, map[string]any{"name": "Тестовый монтаж", "clips": []any{map[string]any{"path": filepath.ToSlash(relative)}}})
	if err := e.prod.DiscardAttempt(e.project, e.pkg); err == nil || !strings.Contains(err.Error(), "Тестовый монтаж") {
		t.Fatal("не учтена ссылка монтажа", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(draft); err != nil {
		t.Fatal(err)
	}
	if err := e.prod.DiscardAttempt(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.pkg); !os.IsNotExist(err) {
		t.Fatalf("пакет не удалён: %v", err)
	}
	// Отправка удалённой попытки осталась в журнале расходов плана.
	if summary, err := production.SpendFor(e.project, "M03"); err != nil || summary.Videos != 1 || summary.Attempts != 1 || summary.Rejected != 0 {
		t.Fatalf("расход после удаления: %+v %v", summary, err)
	}
	e = newEnv(t, "test-video")
	if err := e.prod.DiscardAttempt(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.pkg); !os.IsNotExist(err) {
		t.Fatalf("пакет не удалён: %v", err)
	}
	if _, err := e.prod.Quote(e.project, filepath.Join(e.project, "plan"), strings.Repeat("0", 64), ""); err == nil {
		t.Fatal("папка вне plan/batches")
	}
}

// fakeMedia — подставные ffprobe и ffmpeg приёмки: оригинал «совпадает» с окном M03 (120 кадров
// 30/1), версия FFmpeg — фиксированная строка. Настоящий FFmpeg тесту не нужен.
func fakeMedia(t *testing.T, frames string) string {
	t.Helper()
	dir := t.TempDir()
	probe := filepath.Join(dir, "ffprobe")
	// Сохраняем программу и последний аргумент каждого вызова вне проекта.
	const trace = `#!/bin/sh
for input do :; done
printf '%s %s\n' "${0##*/}" "${input##*/}" >> "${0%/*}/calls"
`
	script := trace + "printf '%s' '{\"streams\": [{\"codec_type\": \"video\", \"width\": 1920, \"height\": 1080, \"r_frame_rate\": \"30/1\", \"duration\": \"4.000000\", \"nb_frames\": \"" + frames + "\"}], \"format\": {}, \"chapters\": []}'\n"
	if err := os.WriteFile(probe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte(trace+"echo 'ffmpeg version test-build'\necho 'built with test'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return ffmpeg, probe }
	t.Cleanup(func() { mediacmd.Programs = saved })
	return filepath.Join(dir, "calls")
}

// TestAcceptFullAndRegenerate — приёмка полного оригинала заданием accept_shot: комплект в
// assets, отпечаток приёмки, очистка пакета; повтор по снимку комплекта готовит новый пакет с
// вопросом отправки без оплаты.
func TestAcceptFullAndRegenerate(t *testing.T) {
	e := newEnv(t, "test-video")
	calls := fakeMedia(t, "120")
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	view := e.view()
	// Вызовы технической сводки при получении видео к приёмке не относятся.
	if err := os.WriteFile(calls, nil, 0600); err != nil {
		t.Fatal(err)
	}
	before := bundleProjectTree(t, e.project)
	requests, started := len(e.service.Calls("")), len(e.jobs.List())
	if _, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "full", ExpectedResultToken: "чужой"}); err == nil {
		t.Fatal("приёмка по устаревшему результату")
	}
	cut := 0.5
	if _, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "cut", ExpectedResultToken: view.ResultToken, CutStart: &cut, CutEnd: &cut}); err == nil {
		t.Fatal("участок без длины")
	}
	end := 4.0
	// Участок запускает accept_shot --cut со скоростью и удержаниями; подставной ffprobe не видит
	// звука песни, поэтому приёмка отказывает до записи комплекта.
	partial, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "cut", ExpectedResultToken: view.ResultToken, CutStart: &cut, CutEnd: &end, Speed: "1.5", HoldFirst: 2})
	if err != nil {
		t.Fatalf("участок: %v", err)
	}
	finished := e.wait(partial)
	if finished.Kind != jobs.KindAccept || finished.Status != jobs.StatusFailed || finished.CancelledByUser ||
		finished.Code == nil || *finished.Code != 1 || len(finished.Steps) != 1 || finished.Steps[0].Tool != "accept_shot" ||
		finished.Steps[0].Status != jobs.StepFailed || finished.Error == nil || *finished.Error != buildreview.NoAudioMessage ||
		!strings.Contains(finished.Log, `"--cut" "15:120" "--speed" "1.5" "--hold-first" "2"`) && !strings.Contains(finished.Log, "--cut 15:120 --speed 1.5 --hold-first 2") {
		t.Fatalf("участок %+v", finished)
	}
	// Приёмка проверяет копию оригинала, расчёт участка — его длину и песню.
	// Отсутствие звука останавливает расчёт до декодирования и рендера.
	trace, err := os.ReadFile(calls)
	if err != nil || string(trace) != "ffprobe original.mp4\nffprobe original.mp4\nffprobe track.mp3\n" {
		t.Fatalf("вызовы при приёмке участка: %q, %v", trace, err)
	}
	if len(e.service.Calls("")) != requests || len(e.jobs.List()) != started+1 || !maps.Equal(before, bundleProjectTree(t, e.project)) {
		t.Fatal("отказ приёмки изменил проект или запустил лишнюю работу")
	}
	if _, err := os.Stat(filepath.Join(e.project, "assets", "shots", "M03")); !os.IsNotExist(err) {
		t.Fatalf("комплект участка записан: %v", err)
	}
	accepted, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "full", ExpectedResultToken: view.ResultToken})
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(accepted); finished.Status != jobs.StatusDone {
		_, debug := acceptshot.Accept(context.Background(), e.project, "M03", acceptshot.Options{Package: e.pkg, Full: true, UpdateViews: true})
		t.Fatalf("приёмка %+v: %v", finished, debug)
	}
	for _, name := range []string{"manifest.json", "video.mp4", "original.mp4", "generation-request.json", "generation-prompt.txt", "preparation.json"} {
		if _, err := os.Stat(filepath.Join(e.project, "assets", "shots", "M03", name)); err != nil {
			t.Fatalf("комплект без %s: %v", name, err)
		}
	}
	if _, err := os.Stat(e.pkg); !os.IsNotExist(err) {
		t.Fatalf("пакет не очищен: %v", err)
	}
	status, _ := os.ReadFile(filepath.Join(e.project, "plan", "production-status.json"))
	if !strings.Contains(string(status), `"M03"`) {
		t.Fatalf("отпечаток приёмки не записан: %s", status)
	}
	productionView, err := production.ViewProduction(e.project)
	if err != nil {
		t.Fatal(err)
	}
	for _, shot := range productionView.Shots {
		if shot.ID == "M03" && (shot.State != production.StateCompleted || shot.RegenerateProblem != nil) {
			t.Fatalf("M03 после приёмки: %s %v", shot.State, *shot.RegenerateProblem)
		}
	}
	retry, err := e.prod.Regenerate(e.project, "M03", "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(retry); finished.Status != jobs.StatusDone {
		t.Fatalf("повтор %s", finished.Log)
	}
	// Приёмка удалила M03-attempt-01, но журнал расхода на неё ссылается: повтор берёт следующее имя.
	e.pkg = filepath.Join(e.project, "plan", "batches", "M03-attempt-02")
	retried := e.view()
	if retried.Stage != "request_choice" || retried.Pending() == nil || retried.Request == nil || *retried.Request.AttemptStatus != "prepared" {
		t.Fatalf("новый пакет: этап %s", retried.Stage)
	}
	if e.paid() != 1 {
		t.Fatalf("повтор отправил запрос: %d", e.paid())
	}
}

// TestRegenerateManualLipSync — речевой план у провайдера без липсинка делается вручную: повтор
// сохранённого запроса сервису недоступен с причиной в обзоре и отказом Regenerate.
func TestRegenerateManualLipSync(t *testing.T) {
	e := newEnv(t, "test-video")
	path := filepath.Join(e.project, "plan", "scenes.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var scenes map[string]any
	if err := json.Unmarshal(data, &scenes); err != nil {
		t.Fatal(err)
	}
	for _, raw := range scenes["scenes"].([]any) {
		if scene := raw.(map[string]any); scene["id"] == "M03" {
			scene["lipsync"] = true
		}
	}
	encoded, err := json.Marshal(scenes)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := production.ViewProduction(e.project)
	if err != nil {
		t.Fatal(err)
	}
	want := "M03: видео речевого плана создаётся вне приложения, повтор запроса недоступен. Начните новую попытку."
	for _, shot := range view.Shots {
		if shot.ID == "M03" && (shot.RegenerateProblem == nil || *shot.RegenerateProblem != want) {
			t.Fatalf("причина повтора речевого плана: %v", shot.RegenerateProblem)
		}
	}
	if _, err := e.prod.Regenerate(e.project, "M03", ""); err == nil || err.Error() != want {
		t.Fatalf("повтор речевого плана без липсинка: %v", err)
	}
}

// TestDecideOpen — ответ операции Go на открытый сейчас вопрос: берёт текущий токен сам, send
// по-прежнему отклоняет, без открытого вопроса отказывает, как устаревший токен.
func TestDecideOpen(t *testing.T) {
	e := newEnv(t, "test-video")
	// Даже вызов инструмента без записи был бы лишним при отказе.
	guard := production.New(production.Options{Jobs: e.jobs, Run: func(_ context.Context, _, name string, args []string) (tools.Result, error) {
		t.Fatalf("при отказе вызван %s %q", name, args)
		return tools.Result{}, nil
	}})
	refused := func(want string, action func() error) {
		t.Helper()
		check := e.beforeRefusal()
		if err := action(); err == nil || err.Error() != want {
			t.Fatalf("ожидался отказ %q, получено %v", want, err)
		}
		check()
	}
	token := e.view().DecisionToken
	refused(production.SeparateCostConfirmation, func() error {
		return guard.DecideOpen(e.project, e.pkg, "send", "")
	})
	refused(production.RefreshQuestion, func() error {
		return guard.Decide(e.project, e.pkg, "revise", "короче", "", "")
	})
	if err := e.prod.DecideOpen(e.project, e.pkg, "revise", "короче"); err != nil {
		t.Fatal(err)
	}
	if e.view().Pending() != nil {
		t.Fatal("вопрос остался открытым после ответа")
	}
	refused(production.DecisionMaterialsChanged, func() error {
		return guard.Decide(e.project, e.pkg, "approve", "", token, "")
	})
	refused(production.RefreshQuestion, func() error {
		return guard.DecideOpen(e.project, e.pkg, "approve", "")
	})
}
