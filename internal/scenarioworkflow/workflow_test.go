package scenarioworkflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/tools"
)

// Проверки сбоев сценарного прохода: отмена и недопустимый ответ ничего не пишут в проект, сбой
// любой фазы применения не оставляет полупримененного состояния, повтор не создаёт дубликата,
// занятый проект отклоняет действия. Вход — образец checks-base (как у эталонов scenario-workflow).

// sampleProject — копия образца во временной папке (реальный путь).
func sampleProject(t *testing.T) string {
	t.Helper()
	for _, item := range golden.Load(t, "scenario-workflow") {
		if item.Name == "view-sample" {
			project, err := filepath.EvalSymlinks(item.BuildProject(t))
			if err != nil {
				t.Fatal(err)
			}
			return project
		}
	}
	t.Fatal("нет случая view-sample")
	return ""
}

// treeDigest — SHA-256 дерева проекта (пути и байты) без .git.
func treeDigest(t *testing.T, root string) string {
	t.Helper()
	files := treeFiles(t, root)
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	hash := sha256.New()
	for _, path := range paths {
		sum := sha256.Sum256(files[path])
		hash.Write([]byte(path + "\x00" + hex.EncodeToString(sum[:]) + "\n"))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// prepared — проект с готовым предложением прохода pass.
type prepared struct {
	project, localDir string
	agents            *fakeAgents
	workflow          *Workflow
	id                string
}

const revisePatch = `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M03","action":"Порыв ветра раскачивает фонарики над водой."}]}`

// prepare запускает проход и завершает задание ответом result; options дополняет зависимости.
func prepare(t *testing.T, pass, result string, configure func(*Options)) prepared {
	t.Helper()
	project := sampleProject(t)
	agents := &fakeAgents{}
	options := Options{LocalDir: filepath.Join(t.TempDir(), "state"), Agents: agents}
	if configure != nil {
		configure(&options)
	}
	workflow := New(options)
	input := StartInput{Project: project, Pass: pass}
	if pass == "revise" {
		note := "Больше ветра"
		input.Note, input.SelectedIDs = &note, []string{"M03"}
	}
	if pass != "treatment" {
		if _, err := workflow.ApproveCurrent(project); err != nil {
			t.Fatal(err)
		}
	}
	if result == "" {
		result = treatmentAnswer(t, project)
	}
	view, err := workflow.Start(input)
	if err != nil {
		t.Fatal(err)
	}
	agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), result })
	if view, err = workflow.View(project); err != nil || view.Proposal == nil {
		t.Fatalf("вид: %v", err)
	}
	return prepared{project: project, localDir: options.LocalDir, agents: agents, workflow: workflow, id: view.Proposal.ID}
}

// treatmentAnswer — ответ прохода частей: текущие кастинг и части сценария с новым логлайном и описанием.
func treatmentAnswer(t *testing.T, project string) string {
	t.Helper()
	castData, err := os.ReadFile(filepath.Join(project, "plan", "cast.json"))
	if err != nil {
		t.Fatal(err)
	}
	scenes, err := os.ReadFile(filepath.Join(project, "plan", "scenes.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(scenes)
	if err != nil {
		t.Fatal(err)
	}
	// Новое описание сущности меняет и опись исходников: публикация пишет три файла.
	castText := strings.Replace(string(castData), `"appearance": "Музыкант, держит фонарик"`, `"appearance": "Музыкант с фонариком"`, 1)
	text := strings.Replace(dynvalue.Stringify(scenario.TreatmentOf(value)), `"logline":"`, `"logline":"Новый логлайн. `, 1)
	return `{"schemaVersion":1,"pass":"treatment","cast":` + castText + `,"treatment":` + text + `}`
}

func TestCancelAndInvalidAnswerWriteNothing(t *testing.T) {
	for _, result := range []string{"не JSON", `{"schemaVersion":1,"pass":"treatment"}`, `{"schemaVersion":1,"pass":"scenes","scenes":{}}`} {
		project := sampleProject(t)
		digest := treeDigest(t, project)
		agents := &fakeAgents{}
		workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
		if _, err := workflow.Start(StartInput{Project: project, Pass: "treatment"}); err != nil {
			t.Fatal(err)
		}
		agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), result })
		view, err := workflow.View(project)
		if err != nil || view.Proposal.Status != "invalid" {
			t.Fatalf("%q: %v %+v", result, err, view.Proposal)
		}
		if _, err := workflow.Apply(project, view.Proposal.ID); err == nil || err.Error() != textProposalNotApplicable {
			t.Fatalf("применение недопустимого ответа: %v", err)
		}
		if treeDigest(t, project) != digest {
			t.Fatalf("%q: проект изменился", result)
		}
	}
	project := sampleProject(t)
	digest := treeDigest(t, project)
	agents := &fakeAgents{}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if _, err := workflow.Start(StartInput{Project: project, Pass: "treatment"}); err != nil {
		t.Fatal(err)
	}
	agents.update(func(job *AgentJob) { job.Status = "cancelled" })
	view, err := workflow.View(project)
	if err != nil || view.Proposal.Status != "cancelled" || view.Proposal.Message != textProposalCancelled {
		t.Fatalf("отмена: %v %+v", err, view.Proposal)
	}
	if _, err := workflow.Discard(project, view.Proposal.ID); err != nil {
		t.Fatal(err)
	}
	if treeDigest(t, project) != digest {
		t.Fatal("отмена изменила проект")
	}
}

// workflowFiles дополняет дерево эталона записями, которые тот сверяет отдельно.
// При отказе даже потеря временного предложения лишит пользователя возможности повтора.
func workflowFiles(t *testing.T, project string) map[string][]byte {
	t.Helper()
	files := treeFiles(t, project)
	for _, path := range []string{StatePath, PendingPath} {
		data, err := scenarioapply.ReadFile(project, path)
		if err != nil {
			t.Fatal(err)
		}
		if data != nil {
			files[path] = data
		}
	}
	return files
}

// expectRefusal проверяет отказ до публикации и повторного запуска агента.
// Сначала важна сама причина с параметрами, затем переданное пользователю объяснение.
func expectRefusal(t *testing.T, project string, w *Workflow, want error, action func() error) {
	t.Helper()
	before := workflowFiles(t, project)
	agent := w.options.Agents.(*fakeAgents)
	starts := agent.starts
	publish := w.options.Publish
	defer func() { w.options.Publish = publish }()
	w.options.Publish = func(input Publication) error {
		t.Fatalf("отказ не остановил публикацию %s", input.Pass)
		return nil
	}
	err := action()
	if !errors.Is(err, want) || err.Error() == "" || err.Error() != want.Error() {
		t.Fatalf("получен отказ %T (%v), ожидался %T (%v)", err, err, want, want)
	}
	if agent.starts != starts || !maps.EqualFunc(before, workflowFiles(t, project), bytes.Equal) {
		t.Fatalf("отказ %T изменил проект или запустил задание", want)
	}
}

// TestAgentRefusalStoresNothing различает отказ доступа до менеджера и отказ самого
// менеджера. После устранения причины запуск должен создать только одно предложение.
func TestAgentRefusalStoresNothing(t *testing.T) {
	project := sampleProject(t)
	busy := errors.New("Проект занят другим заданием.")
	access := errors.New("Выберите агента в настройках.")
	agent := &fakeAgents{refuse: busy}
	w := New(Options{LocalDir: t.TempDir(), Agents: agent})
	input := StartInput{Project: project, Pass: "treatment"}
	before := workflowFiles(t, project)
	if _, err := w.Start(input); !errors.Is(err, busy) || err.Error() != busy.Error() || agent.starts != 1 || len(agent.jobs) != 0 {
		t.Fatalf("отказ менеджера: %v, вызовов %d, заданий %d", err, agent.starts, len(agent.jobs))
	}
	if !maps.EqualFunc(before, workflowFiles(t, project), bytes.Equal) {
		t.Fatal("отказ менеджера изменил проект")
	}
	agent.refuse = nil
	checks := 0
	w.options.RequireAgentAccess = func(root string) error {
		if root != project {
			t.Fatalf("доступ проверен для %s", root)
		}
		checks++
		return access
	}
	expectRefusal(t, project, w, access, func() error {
		_, err := w.Start(input)
		return err
	})
	if checks != 1 {
		t.Fatalf("проверок доступа: %d", checks)
	}
	w.options.RequireAgentAccess = nil
	view, err := w.Start(input)
	if err != nil || agent.starts != 2 || len(agent.jobs) != 1 || view.Proposal == nil || view.Proposal.Status != "running" || view.Proposal.JobID != agent.jobs[0].ID {
		t.Fatalf("повтор запуска: %v, предложение %+v", err, view.Proposal)
	}
}

// TestApplyFaults — сбой каждой фазы применения оставляет проект прежним, предложение готовым к
// повтору и не оставляет журнала; повтор после устранения сбоя применяет ровно один раз.
func TestApplyFaults(t *testing.T) {
	type fault struct {
		name  string
		pass  string
		setup func(t *testing.T, p prepared) (restore func())
	}
	failTool := func(name string, args ...string) func(*testing.T, prepared) func() {
		return func(t *testing.T, p prepared) func() {
			previous := runTool
			runTool = func(root, tool string, given []string) (tools.Result, error) {
				if tool == name && strings.Join(given, " ") == strings.Join(args, " ") {
					code := 1
					return tools.Result{Code: &code, Stderr: "сбой " + name}, nil
				}
				return previous(root, tool, given)
			}
			return func() { runTool = previous }
		}
	}
	readOnly := func(relative string) func(*testing.T, prepared) func() {
		return func(t *testing.T, p prepared) func() {
			// root пишет и в папку без права записи: сбой не воспроизвести (контейнерные раннеры CI).
			if os.Geteuid() == 0 {
				t.Skip("права доступа не ограничивают root")
			}
			path := filepath.Join(p.project, filepath.FromSlash(relative))
			if err := os.Chmod(path, 0o555); err != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Chmod(path, 0o755) }
		}
	}
	faults := []fault{
		{"lint", "revise", failTool("lint_registry", "--scenario-only")},
		{"brief", "revise", failTool("continuity_brief", "M03", "--phase", "after", "--json")},
		{"views", "revise", failTool("update_scene_views")},
		{"views-check", "revise", failTool("update_scene_views", "--check")},
		{"change-during-staging", "revise", func(t *testing.T, p prepared) func() {
			previous := runTool
			runTool = func(root, tool string, given []string) (tools.Result, error) {
				if tool == "update_scene_views" && len(given) == 0 {
					if err := os.WriteFile(filepath.Join(p.project, "source", "description.md"), []byte("Правка во время проверки.\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return previous(root, tool, given)
			}
			original, _ := os.ReadFile(filepath.Join(p.project, "source", "description.md"))
			return func() {
				runTool = previous
				_ = os.WriteFile(filepath.Join(p.project, "source", "description.md"), original, 0o644)
			}
		}},
		{"before-publish", "revise", func(t *testing.T, p prepared) func() {
			beforePublish = func(string) error { return errors.New("сбой перед публикацией") }
			return func() { beforePublish = func(string) error { return nil } }
		}},
		{"replace-cards", "revise", readOnly("plan/animatic/cards")},
		{"replace-storyboard", "revise", readOnly("plan")},
		{"treatment-before-publish", "treatment", func(t *testing.T, p prepared) func() {
			beforePublish = func(string) error { return errors.New("сбой перед публикацией") }
			return func() { beforePublish = func(string) error { return nil } }
		}},
		{"treatment-replace-manifest", "treatment", readOnly("source")},
	}
	for _, item := range faults {
		t.Run(item.name, func(t *testing.T) {
			result := ""
			if item.pass == "revise" {
				result = revisePatch
			}
			p := prepare(t, item.pass, result, nil)
			digest := treeDigest(t, p.project)
			restore := item.setup(t, p)
			_, err := p.workflow.Apply(p.project, p.id)
			restore()
			if err == nil {
				t.Fatal("сбой не остановил применение")
			}
			if treeDigest(t, p.project) != digest {
				t.Fatalf("после сбоя %q проект изменился", err)
			}
			if scenarioapply.NewStore(p.localDir).Pending(p.project) {
				t.Fatal("остался журнал применения")
			}
			view, err := p.workflow.View(p.project)
			if err != nil || view.Proposal.Status != "ready" || view.Busy {
				t.Fatalf("после сбоя предложение не готово к повтору: %v %+v", err, view)
			}
			// Повтор после устранения сбоя применяет предложение ровно один раз.
			if view, err = p.workflow.Apply(p.project, p.id); err != nil || view.Proposal.Status != "applied" {
				t.Fatalf("повтор: %v", err)
			}
			applied := treeDigest(t, p.project)
			if applied == digest {
				t.Fatal("повтор ничего не применил")
			}
			if _, err := p.workflow.Apply(p.project, p.id); err == nil || err.Error() != textProposalNotApplicable {
				t.Fatalf("второе применение: %v", err)
			}
			if treeDigest(t, p.project) != applied {
				t.Fatal("второе применение изменило проект")
			}
		})
	}
}

func TestPendingRecoveryBlocksApply(t *testing.T) {
	p := prepare(t, "revise", revisePatch, nil)
	digest := treeDigest(t, p.project)
	sum := sha256.Sum256([]byte(p.project))
	directory := filepath.Join(p.localDir, "scenario-apply", hex.EncodeToString(sum[:]))
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "pending.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.workflow.Apply(p.project, p.id); err == nil || err.Error() != textRecoveryPending {
		t.Fatalf("незавершённое восстановление: %v", err)
	}
	if treeDigest(t, p.project) != digest {
		t.Fatal("проект изменился")
	}
}

// TestBusyWhilePreparing — пока готовится основа, вид сообщает busy, а запуск и применение
// отклоняются; после подготовки проект снова свободен.
func TestBusyWhilePreparing(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	p := prepare(t, "revise", revisePatch, func(options *Options) {
		options.Basis = func(project string) (any, error) {
			close(entered)
			<-release
			return defaultBasis(project)
		}
	})
	if _, err := p.workflow.Discard(p.project, p.id); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	wait.Add(1)
	var startErr error
	go func() {
		defer wait.Done()
		_, startErr = p.workflow.Start(StartInput{Project: p.project, Pass: "scenes"})
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("основа не начала готовиться")
	}
	view, err := p.workflow.View(p.project)
	if err != nil || !view.Busy || view.CanStartScenes || view.CanStartTreatment {
		t.Fatalf("во время подготовки: %v %+v", err, view)
	}
	if _, err := p.workflow.Start(StartInput{Project: p.project, Pass: "treatment"}); err == nil || err.Error() != textWorkflowStartBlocked {
		t.Fatalf("второй запуск: %v", err)
	}
	close(release)
	wait.Wait()
	if startErr != nil {
		t.Fatal(startErr)
	}
	view, err = p.workflow.View(p.project)
	if err != nil || !view.Busy || view.Proposal.Status != "running" || view.Proposal.Pass != "scenes" {
		t.Fatalf("после подготовки: %v %+v", err, view)
	}
	if _, err := p.workflow.Apply(p.project, view.Proposal.ID); err == nil || err.Error() != textProposalNotApplicable {
		t.Fatalf("применение работающего задания: %v", err)
	}
}

// TestCorruptStateIgnored — повреждённая запись сценарного прохода не даёт утверждения и не мешает виду.
func TestCorruptStateIgnored(t *testing.T) {
	project := sampleProject(t)
	localDir := t.TempDir()
	path := statePath(project)
	for _, text := range []string{"{", `{"schemaVersion":1,"approval":{"/abs":null}}`, `{"schemaVersion":1,"pending":{"duration":0}}`} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		view, err := New(Options{LocalDir: localDir, Agents: &fakeAgents{}}).View(project)
		if err != nil || view.TreatmentApproved || view.Proposal != nil || !view.CanApproveCurrent {
			t.Fatalf("%s: %v %+v", text, err, view)
		}
		if data, _ := os.ReadFile(path); !bytes.Equal(data, []byte(text)) {
			t.Fatal("вид переписал повреждённую запись")
		}
	}
}

// TestChangedInputs — предупреждение о пересмотре сценария называет фактически изменившиеся входы:
// после правки разметки — только её, причина сохраняется после нового утверждения пары и
// сбрасывается утверждением сцен.
func TestChangedInputs(t *testing.T) {
	project := sampleProject(t)
	workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	check := func(label string, view View, err error, review bool, want ...string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if view.ScenesNeedReview != review || strings.Join(view.ChangedInputs, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: пересмотр %v, изменения %v", label, view.ScenesNeedReview, view.ChangedInputs)
		}
	}
	view, err := workflow.ApproveCurrent(project)
	check("утверждение пары", view, err, false)
	view, err = workflow.ApproveScenes(project)
	if err == nil {
		t.Fatal("сцены утверждены без пересмотра")
	}
	timing := filepath.Join(project, "plan", "audio", "timing.json")
	data, err := os.ReadFile(timing)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(timing, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err = workflow.View(project)
	check("правка разметки", view, err, true, "timing")
	view, err = workflow.ApproveCurrent(project)
	check("новое утверждение пары", view, err, true, "timing")
	editCast(t, project)
	view, err = workflow.View(project)
	check("правка кастинга", view, err, true, "timing", "cast")
	view, err = workflow.ApproveCurrent(project)
	check("ещё одно утверждение пары", view, err, true, "timing", "cast")
	view, err = workflow.ApproveScenes(project)
	check("утверждение сцен", view, err, false)
}

// TestApprovalTravelsWithProject — утверждение лежит в папке проекта: копия папки в другом месте с
// пустым каталогом состояния (другой компьютер, переименование) видит ту же пару утверждённой, а
// возврат разметки к утверждённым байтам (откат через Git) снимает пересмотр.
func TestApprovalTravelsWithProject(t *testing.T) {
	project := sampleProject(t)
	if _, err := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}}).ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	copied, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(copied, os.DirFS(project)); err != nil {
		t.Fatal(err)
	}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	view, err := workflow.View(copied)
	if err != nil || !view.TreatmentApproved || view.CanApproveCurrent {
		t.Fatalf("копия проекта: %v %+v", err, view)
	}
	timing := filepath.Join(copied, "plan", "audio", "timing.json")
	original, err := os.ReadFile(timing)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(timing, append(append([]byte{}, original...), '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if view, err = workflow.View(copied); err != nil || view.TreatmentApproved {
		t.Fatalf("правка разметки после утверждения: %v %+v", err, view)
	}
	if err := os.WriteFile(timing, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if view, err = workflow.View(copied); err != nil || !view.TreatmentApproved {
		t.Fatalf("возврат разметки: %v %+v", err, view)
	}
}

// TestContextCarriesProjectFrameRate — контекст задания называет частоту кадров проекта из
// plan/project.json: проект на 24 кадрах/с без реестра сцен получает "fps":24 в контексте
// прохода частей, а промпт не требует фиксированной частоты.
func TestContextCarriesProjectFrameRate(t *testing.T) {
	project := sampleProject(t)
	marker := filepath.Join(project, "plan", "project.json")
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), `"fps": 30`, `"fps": 24`, 1)
	if changed == string(data) {
		t.Fatal("в маркере образца нет fps 30")
	}
	if err := os.WriteFile(marker, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	// Планы образца построены на 30 кадрах/с; части новой частоты начинаются без них.
	if err := os.Remove(filepath.Join(project, "plan", "scenes.json")); err != nil {
		t.Fatal(err)
	}
	agents := &fakeAgents{}
	workflow := New(Options{LocalDir: filepath.Join(t.TempDir(), "state"), Agents: agents})
	if _, err := workflow.Start(StartInput{Project: project, Pass: "treatment"}); err != nil {
		t.Fatal(err)
	}
	if len(agents.inputs) != 1 {
		t.Fatalf("запусков агента: %d", len(agents.inputs))
	}
	input := agents.inputs[0]
	if !strings.Contains(input.Context, `"fps":24,"timing":`) {
		t.Fatalf("в контексте нет частоты проекта: %.300s", input.Context)
	}
	if strings.Contains(input.Prompt, "30 fps") {
		t.Fatal("промпт называет фиксированную частоту 30 fps")
	}
}

// TestContextCarriesSchemes — постановке планов агент сценария получает схемы локаций без цвета объектов;
// проходу частей и проекту без схем ключа schemes нет.
func TestContextCarriesSchemes(t *testing.T) {
	project := sampleProject(t)
	contextFor := func(pass string) string {
		t.Helper()
		initial, err := readInputs(project)
		if err != nil {
			t.Fatal(err)
		}
		context, err := proposalContext(initial, pass, nil, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return dynvalue.Stringify(context)
	}
	if strings.Contains(contextFor("scenes"), `"schemes":`) {
		t.Fatal("проект без схем получил ключ schemes")
	}
	document := `{"schema_version":1,"schemes":[{"id":"s1","location":"pier","title":"Причал","objects":[` +
		`{"id":"o1","name":"Настил","shape":{"type":"rect","center":[0,15],"size":[20,4]},"height":1,"color":"#795548"}]}]}`
	if err := os.WriteFile(filepath.Join(project, "plan", "schemes.json"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	scenes := contextFor("scenes")
	if !strings.Contains(scenes, `"schemes":[{"id":"s1","location":"pier","title":"Причал","objects":[{"id":"o1","name":"Настил"`) {
		t.Fatalf("нет схем в контексте: %.300s", scenes[strings.Index(scenes, `"note"`)-1:])
	}
	if strings.Contains(scenes, "#795548") {
		t.Fatal("цвет объекта ушёл агенту")
	}
	if strings.Contains(contextFor("treatment"), `"schemes":`) {
		t.Fatal("проход частей получил схемы")
	}
}
