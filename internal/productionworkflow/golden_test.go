package productionworkflow

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/providers"
	"songframe/internal/providers/kling"
	"songframe/internal/sceneregistry"
	"songframe/internal/tools"
)

// Эталон testdata/golden/production-workflow/cases.json: шаги
// сценариев над копией checks-base/project с поддельным менеджером агентов, настоящим
// continuity_brief и подставным каталогом моделей тестового провайдера. Go-тест повторяет те же
// шаги и сверяет результат, ошибки, записи предложений проекта, запуски агента и вызовы инструментов.

// goldenFile — cases.json: тексты по SHA-256 и сценарии.
type goldenFile struct {
	Blobs     map[string]string `json:"blobs"`
	Scenarios []struct {
		Name  string       `json:"name"`
		Steps []goldenStep `json:"steps"`
	} `json:"scenarios"`
}

// goldenStep — вход шага (op и параметры) и ожидаемый исход.
type goldenStep struct {
	Op   string          `json:"op"`
	Path string          `json:"path"`
	JSON json.RawMessage `json:"json"`
	Text *string         `json:"text"`
	Copy string          `json:"copy"`
	// Append — op write дописывает text в конец файла: байты входа меняются, содержание — нет.
	Append      bool                       `json:"append"`
	Config      map[string]json.RawMessage `json:"config"`
	Shot        string                     `json:"shot"`
	PackageDir  string                     `json:"packageDir"`
	Input       *StartInput                `json:"input"`
	Result      json.RawMessage            `json:"result"`
	Status      string                     `json:"status"`
	ExitCode    json.RawMessage            `json:"exitCode"`
	Set         map[string]json.RawMessage `json:"set"`
	ID          string                     `json:"id"`
	FreshAgents bool                       `json:"freshAgents"`
	Name        string                     `json:"name"`
	Target      string                     `json:"target"`
	Error       map[string]any             `json:"error"`
	Local       json.RawMessage            `json:"local"`
	Starts      []struct {
		Project string `json:"project"`
		Task    string `json:"task"`
		Prompt  string `json:"prompt"`
		Context string `json:"context"`
	} `json:"starts"`
	Tools []toolCall `json:"tools"`
}

// toolCall — вызов инструмента комплекса.
type toolCall struct {
	Name string   `json:"name"`
	Args []string `json:"args"`
}

// fakeAgents — подставной менеджер агентов эталона: задания не запускают CLI, итог задаёт шаг.
type fakeAgents struct {
	mu     sync.Mutex
	jobs   []*agents.Job
	starts []agents.StartInput
}

func (f *fakeAgents) Start(input agents.StartInput) (agents.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, input)
	job := &agents.Job{
		SchemaVersion: 1, ID: "job-" + dynvalue.NumberToString(float64(len(f.jobs)+1)), Sequence: 1, Project: input.Project, Provider: "codex",
		Task: input.Task, Permissions: "read-only", Status: "running",
	}
	if input.BeforeStart != nil {
		if err := input.BeforeStart(job.ID); err != nil {
			return agents.Job{}, err
		}
	}
	f.jobs = append(f.jobs, job)
	return *job, nil
}

func (f *fakeAgents) Get(id string) (agents.Job, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, job := range f.jobs {
		if job.ID == id {
			return *job, true
		}
	}
	return agents.Job{}, false
}

func (f *fakeAgents) List(project string) []agents.Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := []agents.Job{}
	for _, job := range f.jobs {
		if job.Project == project {
			list = append(list, *job)
		}
	}
	return list
}

// last — последнее задание.
func (f *fakeAgents) last(t *testing.T) *agents.Job {
	if len(f.jobs) == 0 {
		t.Fatal("заданий нет")
	}
	return f.jobs[len(f.jobs)-1]
}

// testRules — тестовый провайдер с правилами запроса адаптера kling без FrameDefined и режимов
// по референсам, правки и переноса движения; режимы проверяют свои тесты.
type testRules struct{ *mediatest.Service }

func (testRules) RequestRules() mediaapi.RequestRules {
	rules := kling.RequestRules()
	rules.FrameDefined = nil
	rules.Video.References = nil
	rules.Video.Edit = nil
	rules.Video.Motion = nil
	return rules
}

// captureConfig — настройки сценария эталона (поле config случая).
type captureConfig struct {
	ScenarioApproved   bool                       `json:"scenarioApproved"`
	PackageBusy        bool                       `json:"packageBusy"`
	FailCapabilities   bool                       `json:"failCapabilities"`
	CapabilityProblems []providers.CatalogProblem `json:"-"`
	AudioSlot          bool                       `json:"audioSlot"`
	MutateOnBrief      *struct {
		Path string `json:"path"`
		Text string `json:"text"`
		// Append — дописать Text в конец файла: меняются байты входа, но не его содержание.
		Append bool `json:"append"`
	} `json:"mutateOnBrief"`
}

var (
	uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	videoCmds   = []string{"text_to_video", "image_to_video", "omni_ref_video", "motion_control"}
)

// goldenFields убирает поля вида, которых нет в эталоне и которые служат только интерфейсу
// (NextStage, ReplaceFrame и доступность листа, проверенная в TestSheetAttempt): остальной вид сверяется с эталоном как есть.
func goldenFields(value any) any {
	if view, ok := value.(View); ok {
		view.NextStage, view.ReplaceFrame = nil, nil
		view.SheetAvailable, view.SheetModel, view.SheetReason = false, "", ""
		return view
	}
	return value
}

// workflowChecks хранит ожидания одного сценария, включая последнее состояние
// записей предложений для шагов с local: unchanged.
type workflowChecks struct {
	blobs, messages, expectedLocal map[string]string
}

// Записи предложений хранятся с отступами. Не меняем формат и байты прочих файлов.
func (r *workflowChecks) proposalText(t *testing.T, text string) string {
	value, err := dynvalue.Parse([]byte(text))
	proposal, ok := dynvalue.AsObject(dynvalue.Get(value, "proposal"))
	if err != nil || !ok || !proposal.Has("message") {
		return text
	}
	r.expand(t, value)
	return dynvalue.StringifyIndent(value, "  ") + "\n"
}

// Проверяем и файлы за пределами сверяемых деревьев, включая исходники и копии
// кандидатов. При отказе Apply обновление статуса предложения может быть ожидаемым.
func refusalFiles(t *testing.T, project string, problem map[string]any) map[string][]byte {
	t.Helper()
	if problem == nil {
		return nil
	}
	return treeBytes(t, project)
}

// checkRefusalFiles показывает первый затронутый файл по завершении шага.
func checkRefusalFiles(t *testing.T, label, project string, before map[string][]byte, local json.RawMessage) {
	t.Helper()
	if before == nil {
		return
	}
	after := treeBytes(t, project)
	if string(local) != `"unchanged"` {
		// При обновлении статуса сами записи сверяет compareLocal. Копии кандидатов
		// в подпапках остаются под побайтовой проверкой.
		for _, files := range []map[string][]byte{before, after} {
			for name := range files {
				if path.Dir(name) == sceneregistry.ProposalsDir {
					delete(files, name)
				}
			}
		}
	}
	for name, data := range before {
		if got, ok := after[name]; !ok || !bytes.Equal(data, got) {
			t.Fatalf("%s: при отказе изменён или удалён %s", label, name)
		}
		delete(after, name)
	}
	for name := range after {
		t.Fatalf("%s: при отказе создан %s", label, name)
	}
}

func TestGoldenProductionWorkflow(t *testing.T) {
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image, mediaproviders.Video},
		Paid: true, DefaultImageResolution: "2k", LipSync: &mediaproviders.LipSync{Min: 5, Max: 30}}))
	t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
	t.Cleanup(mediaadapters.Register(mediatest.ID, testRules{Service: &mediatest.Service{Dir: t.TempDir()}}))
	var file goldenFile
	if err := json.Unmarshal(golden.ReadFile(t, "production-workflow", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "checks-base", "project")
	for _, scenario := range file.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			run := newRun(t, base, file.Blobs)
			for index, step := range scenario.Steps {
				run.step(t, index, step)
			}
		})
	}
}

// goldenRun — состояние одного сценария: проект, каталог состояния, поддельные зависимости.
type goldenRun struct {
	project, local string
	workflowChecks
	config   captureConfig
	agents   *fakeAgents
	workflow *Workflow
	mu       sync.Mutex
	calls    []toolCall
}

func newRun(t *testing.T, base string, blobs map[string]string) *goldenRun {
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := &goldenRun{project: filepath.Join(work, "project"), local: filepath.Join(work, "local"), workflowChecks: workflowChecks{blobs: blobs}, agents: &fakeAgents{},
		config: captureConfig{ScenarioApproved: true}}
	if err := os.CopyFS(run.project, os.DirFS(base)); err != nil {
		t.Fatal(err)
	}
	run.messages = workflowMessages(run.project)
	run.workflow = run.create()
	return run
}

// create — новый экземпляр прохода (перезапуск приложения).
func (r *goldenRun) create() *Workflow {
	return New(Options{
		LocalDir: r.local, Jobs: jobs.New(r.local, jobs.Options{SkipRestore: true}), Agents: r.agents, Run: r.runTool, Catalog: &providers.Catalogs{Run: r.runTool},
		IsScenarioApproved: func(string) bool { return r.config.ScenarioApproved },
		IsPackageBusy:      func(string, string) bool { return r.config.PackageBusy },
		ExtractFrame:       fakeExtractFrame,
		ProbeVideo:         fakeShotProbe,
	})
}

// fakeShotProbe даёт длительность монтажей M01 и M02 образца (240 и 120 кадров при 30 кадрах/с).
// В тестовых видео лежат текстовые заглушки, ffprobe для них не вызывается.
func fakeShotProbe(_ context.Context, video string) (EditProbe, error) {
	seconds := 8.0
	if filepath.Base(filepath.Dir(video)) == "M02" {
		seconds = 4
	}
	return EditProbe{Seconds: seconds}, nil
}

// fakeExtractFrame — кадр без FFmpeg: файл с подписью видео и позиции, чтобы эталон не зависел
// от FFmpeg окружения.
func fakeExtractFrame(_ context.Context, video, position, target string, side int) error {
	return os.WriteFile(target, []byte(filepath.Base(filepath.Dir(video))+":"+position+":"+strconv.Itoa(side)), 0o666)
}

// runTool — настоящий continuity_brief и подставной media_request capabilities.
func (r *goldenRun) runTool(ctx context.Context, project, name string, args []string) (tools.Result, error) {
	r.mu.Lock()
	r.calls = append(r.calls, toolCall{Name: name, Args: slices.Clone(args)})
	r.mu.Unlock()
	if name == "media_request" && len(args) > 0 && args[0] == "capabilities" {
		if r.config.FailCapabilities {
			code := 1
			return tools.Result{Code: &code, Stderr: "Каталог временно недоступен."}, nil
		}
		reports := &dynvalue.Array{}
		for _, command := range videoCmds {
			if slices.ContainsFunc(r.config.CapabilityProblems, func(problem providers.CatalogProblem) bool { return problem.Command == command }) {
				continue
			}
			slots := `{"first_image":{"required":true},"tail_image":{}` + map[bool]string{true: `,"audio_1":{}`}[r.config.AudioSlot] + `}`
			report, _ := dynvalue.Parse([]byte(`{"command":"` + command + `","models":{"test-video":{"arguments":{"duration":{"allowed":["9"]},"resolution":{"allowed":["1080p"]}},"slots":` + slots + `}}}`))
			reports.Items = append(reports.Items, report)
		}
		problems := &dynvalue.Array{}
		for _, problem := range r.config.CapabilityProblems {
			item := dynvalue.NewObject()
			item.Set("command", problem.Command)
			item.Set("message", problem.Message)
			problems.Items = append(problems.Items, item)
		}
		output := dynvalue.NewObject()
		output.Set("reports", reports)
		output.Set("problems", problems)
		code := 0
		return tools.Result{Code: &code, Stdout: dynvalue.Stringify(output)}, nil
	}
	result, err := tools.RunContext(ctx, project, name, args)
	if err == nil && r.config.MutateOnBrief != nil && slices.Contains(args, "after") {
		path := filepath.Join(r.project, r.config.MutateOnBrief.Path)
		text := []byte(r.config.MutateOnBrief.Text)
		if r.config.MutateOnBrief.Append {
			current, err := os.ReadFile(path)
			if err != nil {
				return result, err
			}
			text = append(current, text...)
		}
		if err := os.WriteFile(path, text, 0o644); err != nil {
			return result, err
		}
		r.config.MutateOnBrief = nil
	}
	return result, err
}

// compareAttachedFrames — на этапе prompt агент получает изображениями ровно те кадры, что
// attachedFrames контекста отмечает приложенными, в том же порядке: уменьшенные JPEG в каталоге
// вложений, а не исходные файлы проекта.
func (r *goldenRun) compareAttachedFrames(t *testing.T, label string, start agents.StartInput) {
	t.Helper()
	var context struct {
		AttachedFrames []struct {
			ID       string  `json:"id"`
			Shot     string  `json:"shot"`
			Position string  `json:"position"`
			Seconds  float64 `json:"seconds"`
			Attached bool    `json:"attached"`
		} `json:"attachedFrames"`
	}
	if err := json.Unmarshal([]byte(start.Context), &context); err != nil || context.AttachedFrames == nil {
		return
	}
	names := []string{}
	for _, frame := range context.AttachedFrames {
		if !frame.Attached {
			continue
		}
		if frame.ID != "" {
			names = append(names, "frame-"+frame.ID+".jpg")
		} else if frame.Position == "middle" {
			names = append(names, frame.Shot+"-"+strconv.FormatFloat(frame.Seconds, 'f', 2, 64)+".jpg")
		} else {
			names = append(names, frame.Shot+"-"+frame.Position+".jpg")
		}
	}
	got := []string{}
	for _, image := range start.Images {
		if strings.HasPrefix(image, r.project) {
			t.Fatalf("%s: вложение %s — файл проекта, а не уменьшенная копия", label, image)
		}
		got = append(got, filepath.Base(image))
	}
	if !slices.Equal(got, names) {
		t.Fatalf("%s: вложения %v, ожидались %v", label, got, names)
	}
}

// normalize — маркеры путей и UUID, как в эталоне.
func (r *goldenRun) normalize(text string) string {
	text = strings.ReplaceAll(text, r.local, "<local>")
	text = strings.ReplaceAll(text, r.project, "<project>")
	return uuidPattern.ReplaceAllString(text, "<id>")
}

// packagePath — путь пакета шага (от проекта) или "".
func (r *goldenRun) packagePath(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Join(r.project, path)
}

// recordPath — запись предложения плана в папке проекта.
func (r *goldenRun) recordPath(shot string) string {
	return Store{}.Path(r.project, shot)
}

// step исполняет шаг и сверяет его исход с эталоном.
func (r *goldenRun) step(t *testing.T, index int, step goldenStep) {
	t.Helper()
	label := strconv.Itoa(index) + " " + step.Op
	startsBefore, callsBefore := len(r.agents.starts), len(r.calls)
	manager := r.agents
	before := refusalFiles(t, r.project, step.Error)
	// В stale-snapshot подставной инструмент сам дописывает перевод строки в кастинг.
	if change := r.config.MutateOnBrief; before != nil && change != nil && change.Append {
		before[change.Path] = append(before[change.Path], change.Text...)
	}
	result, err := r.execute(t, step)
	if manager != r.agents {
		startsBefore = 0
	}
	r.checkError(t, label, step.Error, err)
	checkRefusalFiles(t, label, r.project, before, step.Local)
	if step.Op != "finish" && step.Error == nil && len(step.Result) > 0 {
		r.compareResult(t, label, step.Result, result, r.normalize)
	}
	r.compareLocal(t, label, r.project, step.Local, r.normalize)
	starts := r.agents.starts[startsBefore:]
	if len(starts) != len(step.Starts) {
		t.Fatalf("%s: запусков агента %d, ожидалось %d", label, len(starts), len(step.Starts))
	}
	for position, start := range starts {
		want := step.Starts[position]
		if r.normalize(start.Project) != want.Project || start.Task != want.Task {
			t.Fatalf("%s: запуск %s %s, ожидался %s %s", label, start.Project, start.Task, want.Project, want.Task)
		}
		if got := r.normalize(start.Prompt); got != r.blobs[want.Prompt] {
			t.Fatalf("%s: промпт отличается\n%s", label, firstDifference(got, r.blobs[want.Prompt]))
		}
		if got := r.normalize(start.Context); got != r.blobs[want.Context] {
			t.Fatalf("%s: контекст отличается\n%s", label, firstDifference(got, r.blobs[want.Context]))
		}
		r.compareAttachedFrames(t, label, start)
	}
	calls := r.calls[callsBefore:]
	gotCalls, _ := json.Marshal(calls)
	wantCalls, _ := json.Marshal(step.Tools)
	if len(calls) == 0 && len(step.Tools) == 0 {
		return
	}
	if r.normalize(string(gotCalls)) != string(wantCalls) {
		t.Fatalf("%s: вызовы инструментов\n got %s\nwant %s", label, r.normalize(string(gotCalls)), wantCalls)
	}
}

// firstDifference — окрестность первого расхождения двух текстов.
func firstDifference(got, want string) string {
	position := 0
	for position < len(got) && position < len(want) && got[position] == want[position] {
		position++
	}
	from := max(position-200, 0)
	return "got:  …" + got[from:min(position+200, len(got))] + "\nwant: …" + want[from:min(position+200, len(want))]
}

// compareResult сверяет результат шага (вид, сводку) в форме компактного JSON.
func (r *workflowChecks) compareResult(t *testing.T, label string, want json.RawMessage, got any, normalize func(string) string) {
	t.Helper()
	data, err := json.Marshal(goldenFields(got))
	if err != nil {
		t.Fatal(err)
	}
	gotText := normalize(dynvalue.Stringify(mustParse(t, data)))
	if summaries, ok := got.(map[string]Summary); ok {
		// Порядок ключей сводки в эталоне не сравнивается; план ищется по ID.
		expected := mustParse(t, want).(*dynvalue.Object)
		if len(expected.Keys()) != len(summaries) {
			t.Fatalf("%s: сводка %s, ожидалась %s", label, gotText, want)
		}
		for _, shot := range expected.Keys() {
			summary, found := summaries[shot]
			if !found || normalize(string(summary.Value)) != dynvalue.Stringify(expected.Value(shot)) {
				t.Fatalf("%s: сводка %s: %s, ожидалась %s", label, shot, summary.Value, dynvalue.Stringify(expected.Value(shot)))
			}
		}
		return
	}
	expected := mustParse(t, want)
	r.expand(t, expected)
	if wantText := dynvalue.Stringify(expected); gotText != wantText {
		t.Fatalf("%s: результат отличается\n%s", label, firstDifference(gotText, wantText))
	}
}

func mustParse(t *testing.T, data []byte) any {
	t.Helper()
	value, err := dynvalue.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// compareLocal сверяет файлы записей предложений в папке проекта plan/batches/proposals (копии
// кандидатов в подпапках планов сверяются через imageHashes записей и отдельными тестами).
func (r *workflowChecks) compareLocal(t *testing.T, label, project string, want json.RawMessage, normalize func(string) string) {
	t.Helper()
	if string(want) != `"unchanged"` {
		expected := map[string]string{}
		if err := json.Unmarshal(want, &expected); err != nil {
			t.Fatalf("%s: local %s", label, want)
		}
		r.expectedLocal = map[string]string{}
		for name, sha := range expected {
			text, ok := r.blobs[sha]
			if !ok || digestHex([]byte(text)) != sha {
				t.Fatalf("%s: отсутствует или повреждён эталон записи %s", label, name)
			}
			r.expectedLocal[name] = r.proposalText(t, text)
		}
	}
	got := map[string]string{}
	folder := Store{}.Folder(project)
	entries, err := os.ReadDir(folder)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[entry.Name()] = normalize(string(data))
	}
	if len(got) != len(r.expectedLocal) {
		t.Fatalf("%s: записи предложений %v, ожидались %v", label, keysOf(got), keysOf(r.expectedLocal))
	}
	for name, text := range r.expectedLocal {
		if value, found := got[name]; !found || value != text {
			t.Fatalf("%s: запись %s отличается\n%s", label, name, firstDifference(got[name], text))
		}
	}
}

func keysOf(values map[string]string) []string {
	keys := []string{}
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// execute выполняет шаг сценария эталона.
func (r *goldenRun) execute(t *testing.T, step goldenStep) (any, error) {
	t.Helper()
	switch step.Op {
	case "write":
		path := filepath.Join(r.project, step.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var data []byte
		switch {
		case step.Copy != "":
			var err error
			if data, err = os.ReadFile(filepath.Join(r.project, step.Copy)); err != nil {
				t.Fatal(err)
			}
		case len(step.JSON) > 0:
			data = []byte(dynvalue.StringifyIndent(mustParse(t, step.JSON), "  ") + "\n")
		default:
			data = []byte(*step.Text)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return nil, nil
	case "remove":
		if err := os.RemoveAll(filepath.Join(r.project, step.Path)); err != nil {
			t.Fatal(err)
		}
		return nil, nil
	case "set":
		for name, raw := range step.Config {
			switch name {
			case "capabilityProblems":
				r.config.CapabilityProblems = nil
				var problems []struct{ Command, Message string }
				if err := json.Unmarshal(raw, &problems); err != nil {
					t.Fatal(err)
				}
				for _, problem := range problems {
					r.config.CapabilityProblems = append(r.config.CapabilityProblems, providers.CatalogProblem{Command: problem.Command, Message: problem.Message})
				}
			default:
				if err := json.Unmarshal([]byte(`{"`+name+`":`+string(raw)+`}`), &r.config); err != nil {
					t.Fatal(err)
				}
			}
		}
		return nil, nil
	case "view":
		return r.workflow.View(r.project, step.Shot, r.packagePath(step.PackageDir))
	case "start", "startNoAgent":
		input := *step.Input
		input.Project = r.project
		input.PackageDir = r.packagePath(input.PackageDir)
		if step.Op == "startNoAgent" {
			// Запуск прохода приложением: сначала проверка доступа вида agent.
			checker := &agents.AccessChecker{Settings: agents.NewSettingsStore(t.TempDir())}
			project := r.project
			if err := checker.RequireAccess(context.Background(), &project, agents.KindAgent); err != nil {
				return nil, err
			}
		}
		return r.workflow.Start(context.Background(), input)
	case "finish":
		job := r.agents.last(t)
		result := mustParse(t, step.Result)
		if text, ok := result.(string); ok {
			job.Result = text
		} else {
			job.Result = dynvalue.Stringify(result)
		}
		job.Status = "completed"
		if step.Status != "" {
			job.Status = step.Status
		}
		code := 0
		if len(step.ExitCode) > 0 {
			code = int(dynvalue.ToNumber(mustParse(t, step.ExitCode)))
		}
		job.ExitCode = &code
		return nil, nil
	case "job":
		job := r.agents.last(t)
		for name, raw := range step.Set {
			value := mustParse(t, raw)
			switch name {
			case "status":
				job.Status = value.(string)
			case "exitCode":
				code := int(value.(float64))
				job.ExitCode = &code
			case "message":
				job.Message = value.(string)
			case "result":
				job.Result = value.(string)
			default:
				t.Fatalf("поле задания %s", name)
			}
		}
		return nil, nil
	case "discard":
		id := step.ID
		if id == "current" {
			id = ""
			if value, ok := dynvalue.ReadJSONFile(r.recordPath(step.Shot)); ok {
				id, _ = dynvalue.GetPath(value, "proposal", "id").(string)
			}
		}
		return r.workflow.Discard(r.project, step.Shot, r.packagePath(step.PackageDir), id)
	case "pending":
		return r.workflow.PendingProposals(r.project), nil
	case "restart":
		if step.FreshAgents {
			r.agents = &fakeAgents{}
		}
		r.workflow = r.create()
		return nil, nil
	case "writeLocal":
		folder := Store{}.Folder(r.project)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(dynvalue.Stringify(mustParse(t, step.JSON)), "<project>", r.project)
		if err := os.WriteFile(filepath.Join(folder, step.Name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return nil, nil
	case "patchLocal":
		path := r.recordPath(step.Shot)
		value, ok := dynvalue.ReadJSONFile(path)
		if !ok {
			t.Fatal("нет записи для patchLocal")
		}
		if step.Status != "" {
			value.(*dynvalue.Object).Value("proposal").(*dynvalue.Object).Set("status", step.Status)
		}
		if step.Target != "" {
			value.(*dynvalue.Object).Set("target", step.Target)
		}
		if err := os.WriteFile(path, []byte(dynvalue.StringifyIndent(value, "  ")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return nil, nil
	}
	t.Fatalf("неизвестная операция %s", step.Op)
	return nil, nil
}
