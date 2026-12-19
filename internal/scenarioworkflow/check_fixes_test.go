package scenarioworkflow

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/scenario"
)

// Заголовки и новое положение принадлежат ответу агента. Те же значения должны
// дойти до сообщений, предпросмотра и сохранённого сценария.
const (
	stateTitle  = "Мира у края"
	storyTitle  = "Сюжет"
	newPosition = "на середине причала"
)

// fixReport — ответ агента с двумя проблемами: правка положения Миры в M02 и проблема сюжета без
// правок.
const fixReport = `{"schemaVersion":1,"summary":"Итог.","issues":[` +
	`{"group":"state","severity":"high","shots":["M02"],"entities":["mira"],"title":"` + stateTitle + `","problem":"П","why":"П","fix":"И",` +
	`"changes":[{"shot":"M02","phase":"before","entity":"mira","property":"position","value":"` + newPosition + `"}]},` +
	`{"group":"story","severity":"low","shots":["M04"],"entities":[],"title":"` + storyTitle + `","problem":"П","why":"П","fix":"И","changes":[]}]}`

// checkProject создаёт отдельную копию входов проверки без готового отчёта.
func checkProject(t *testing.T) string {
	t.Helper()
	var ready golden.Case
	for _, item := range golden.Load(t, "scenario-check") {
		if item.Name == "ready" {
			ready = item
		}
	}
	project, err := filepath.EvalSymlinks(ready.BuildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	return project
}

// fixProject готовит отчёт с исправимой проблемой и замечанием без правок.
func fixProject(t *testing.T) (string, *Workflow) {
	t.Helper()
	project := checkProject(t)
	return project, runFixCheck(t, project)
}

// runFixCheck проводит задание до готового отчёта на переданном сценарии.
func runFixCheck(t *testing.T, project string) *Workflow {
	t.Helper()
	agents := &fakeAgents{}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if _, err := workflow.StartCheck(project); err != nil {
		t.Fatal(err)
	}
	agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), fixReport })
	if view, err := workflow.CheckView(project); err != nil || view.Status != CheckReady {
		t.Fatalf("отчёт не готов: %v %+v", err, view)
	}
	return workflow
}

// fingerprints — текущие отпечатки планов проекта.
func fingerprints(t *testing.T, project string) *dynvalue.Object {
	t.Helper()
	read := func(path string) any {
		data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		value, err := dynvalue.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	initial, err := cast.InitialStates(read("plan/cast.json"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := scenario.SceneFingerprints(read("plan/scenes.json"), initial)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// accept — принятое видео планов shots по текущим отпечаткам: манифест с видео и запись статуса.
func accept(t *testing.T, project string, shots ...string) {
	t.Helper()
	current := fingerprints(t, project)
	scenes := revisionScenes(t, project)
	status := dynvalue.NewObject()
	status.Set("schema_version", 1.0)
	status.Set("current_animatic", nil)
	status.Set("current_animatic_status", "none")
	entries := dynvalue.NewObject()
	for _, shot := range shots {
		dir := filepath.Join(project, "assets", "shots", shot)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		video := []byte("video " + shot)
		if err := os.WriteFile(filepath.Join(dir, "video.mp4"), video, 0o644); err != nil {
			t.Fatal(err)
		}
		// Перенос приёмки возможен только для видео на сетке своего плана.
		scene := revisionShot(scenes, shot)
		frames := dynvalue.ToNumber(scene.Value("end_frame_exclusive")) - dynvalue.ToNumber(scene.Value("start_frame"))
		edit := agentCutObject("fps", scenes.Value("fps"), "frames", frames, "video", agentCutObject("path", "video.mp4", "sha256", digestText(video)))
		manifest := agentCutObject("schema_version", 1.0, "shot", shot, "kind", "generated_video", "accepted_edit", edit)
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), jsonBytes(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		entry := dynvalue.NewObject()
		entry.Set("scene_sha256", current.Value(shot))
		entries.Set(shot, entry)
	}
	status.Set("shots", entries)
	if err := os.WriteFile(filepath.Join(project, "plan", "production-status.json"), []byte(dynvalue.StringifyIndent(status, "  ")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCheckFixMessages проверяет выбор подсказки и сохранность заголовка или кода.
// Номер плана не заменяет заголовок проблемы, даже если упомянут в нём.
func TestCheckFixMessages(t *testing.T) {
	const title = "M02 и пропавшая лодка"
	const shot = "M05"
	for _, item := range []struct {
		reason          error
		message, detail string
	}{
		{fixWithoutChanges{title}, textCheckFixNoChanges(title), title},
		{fixAlreadyDone{title}, textCheckFixDone(title), title},
		{invalidKeep{shot}, textCheckFixKeepInvalid(shot), shot},
	} {
		if got := item.reason.Error(); got != item.message || !strings.Contains(got, item.detail) {
			t.Errorf("%T: неверное объяснение %q для %q", item.reason, got, item.detail)
		}
	}
}

// TestCheckFixes — правка проблемы состояния: предпросмотр называет текущее и новое значение и задетые
// принятые планы, применение пишет state_changes, оставляет принятым только выбранный план, отмечает
// проблему исправленной и не делает отчёт устаревшим. Проблема без правок и повтор отклоняются.
func TestCheckFixes(t *testing.T) {
	project, workflow := fixProject(t)
	accept(t, project, "M02", "M03")
	states, err := production.ShotStates(project)
	if err != nil || states["M02"].State != production.StateCompleted || states["M03"].State != production.StateCompleted {
		t.Fatalf("планы не приняты: %v %+v", err, states)
	}

	// Выбор проблемы без правок блокирует и смешанный набор целиком.
	initial := workflowFiles(t, project)
	for _, issues := range [][]int{{1}, {0, 1}} {
		expectRefusal(t, project, workflow, fixWithoutChanges{storyTitle}, func() error {
			_, err := workflow.CheckFixPreview(project, issues)
			return err
		})
		expectRefusal(t, project, workflow, fixWithoutChanges{storyTitle}, func() error {
			_, err := workflow.ApplyCheckFixes(CheckFixInput{Project: project, Issues: issues})
			return err
		})
	}
	preview, err := workflow.CheckFixPreview(project, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Changes) != 1 || !maps.EqualFunc(initial, workflowFiles(t, project), bytes.Equal) {
		t.Fatalf("неверный список правок или запись при просмотре: %+v", preview.Changes)
	}
	change := preview.Changes[0]
	if change.Value == nil || change.Shot != "M02" || change.EntityName != "Мира" || change.PropertyLabel != "Положение" || change.Current == nil || *change.Value != newPosition {
		t.Fatalf("правка %+v", change)
	}
	ids := []string{}
	for _, shot := range preview.Accepted {
		ids = append(ids, shot.ID)
		if shot.Direct != (shot.ID == "M02") {
			t.Fatalf("прямая правка %+v", shot)
		}
	}
	if len(ids) != 2 || !slices.Contains(ids, "M02") || !slices.Contains(ids, "M03") {
		t.Fatalf("задетые принятые %v", ids)
	}

	expectRefusal(t, project, workflow, invalidKeep{"M05"}, func() error {
		_, err := workflow.ApplyCheckFixes(CheckFixInput{Project: project, Issues: []int{0}, Keep: []string{"M05"}})
		return err
	})
	before := fingerprints(t, project)
	view, err := workflow.ApplyCheckFixes(CheckFixInput{Project: project, Issues: []int{0}, Keep: []string{"M03"}})
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != CheckReady || view.Stale || view.Report == nil || len(view.Report.Issues) != 2 || !view.Report.Issues[0].Fixed || view.Report.Issues[1].Fixed {
		t.Fatalf("вид после правки: статус %s, stale %v, отчёт %+v", view.Status, view.Stale, view.Report)
	}
	after := fingerprints(t, project)
	if dynvalue.StrictEqual(before.Value("M02"), after.Value("M02")) || dynvalue.StrictEqual(before.Value("M03"), after.Value("M03")) {
		t.Fatal("правка не изменила отпечатки M02 и M03")
	}
	states, err = production.ShotStates(project)
	if err != nil || states["M02"].State != production.StateStale || states["M03"].State != production.StateCompleted {
		t.Fatalf("после правки M02 должен устареть, M03 остаться принятым: %v %+v", err, states)
	}
	scene := revisionShot(revisionScenes(t, project), "M02")
	if got := dynvalue.GetPath(scene, "state_changes", "before", "mira", "position"); got != newPosition {
		t.Fatalf("state_changes M02: %v", got)
	}
	expectRefusal(t, project, workflow, fixAlreadyDone{stateTitle}, func() error {
		_, err := workflow.CheckFixPreview(project, []int{0})
		return err
	})
	expectRefusal(t, project, workflow, fixAlreadyDone{stateTitle}, func() error {
		_, err := workflow.ApplyCheckFixes(CheckFixInput{Project: project, Issues: []int{0}})
		return err
	})
	current := workflowFiles(t, project)
	for _, files := range []map[string][]byte{initial, current} {
		maps.DeleteFunc(files, func(path string, _ []byte) bool { return !strings.HasPrefix(path, "assets/shots/") })
	}
	if !maps.EqualFunc(initial, current, bytes.Equal) {
		t.Fatal("исправление затронуло комплекты планов")
	}
	if workflow.options.Agents.(*fakeAgents).starts != 1 {
		t.Fatal("исправление повторило задание проверки")
	}
}

// TestCheckResolve — отметка «решено вручную» ставится и снимается, закрывает проблему для правок и
// не трогает исправленную приложением.
func TestCheckResolve(t *testing.T) {
	project, workflow := fixProject(t)
	view, err := workflow.ResolveCheckIssue(CheckResolveInput{Project: project, Issue: 1, Resolved: true})
	if err != nil || !view.Report.Issues[1].Resolved || view.Report.Issues[0].Resolved {
		t.Fatalf("отметка: %v %+v", err, view.Report)
	}
	expectRefusal(t, project, workflow, fixAlreadyDone{storyTitle}, func() error {
		_, err := workflow.CheckFixPreview(project, []int{1})
		return err
	})
	if view, err = workflow.ResolveCheckIssue(CheckResolveInput{Project: project, Issue: 1}); err != nil || view.Report.Issues[1].Resolved {
		t.Fatalf("снятие отметки: %v", err)
	}
	if _, err := workflow.ApplyCheckFixes(CheckFixInput{Project: project, Issues: []int{0}}); err != nil {
		t.Fatal(err)
	}
	expectRefusal(t, project, workflow, fixAlreadyDone{stateTitle}, func() error {
		_, err := workflow.ResolveCheckIssue(CheckResolveInput{Project: project, Issue: 0, Resolved: true})
		return err
	})
	if _, err := workflow.ResolveCheckIssue(CheckResolveInput{Project: project, Issue: 5, Resolved: true}); err == nil {
		t.Fatal("неизвестная проблема принята")
	}
}

// TestReviseMarksCheckIssue — применённая доработка, запущенная из проблемы отчёта, отмечает её
// исправленной; доработка без связи и связь с другим отчётом отметок не ставят.
func TestReviseMarksCheckIssue(t *testing.T) {
	for _, item := range []struct {
		name  string
		issue *int
		job   string
		want  string
	}{
		{"связь", new(int), "check-1", "[0]"},
		{"без связи", nil, "check-1", "[]"},
		{"другой отчёт", new(int), "check-2", "[]"},
	} {
		t.Run(item.name, func(t *testing.T) {
			project := sampleProject(t)
			record := `{"schemaVersion":1,"status":"ready","jobId":"check-1","shots":["M03"],"entities":[],"properties":{},"hashes":{},` +
				`"report":{"schemaVersion":1,"summary":"Итог.","issues":[{"group":"story","severity":"medium","shots":["M03"],"entities":[],"title":"Т","problem":"П","why":"П","fix":"И","changes":[]}]},` +
				`"message":null,"fixed":[],"resolved":[]}`
			path := filepath.Join(project, filepath.FromSlash(CheckPath))
			if err := os.WriteFile(path, []byte(record), 0o644); err != nil {
				t.Fatal(err)
			}
			agents := &fakeAgents{}
			workflow := New(Options{LocalDir: filepath.Join(t.TempDir(), "state"), Agents: agents})
			if _, err := workflow.ApproveCurrent(project); err != nil {
				t.Fatal(err)
			}
			// После повторного открытия проекта менеджер уже не знает задание проверки.
			check, err := workflow.CheckView(project)
			if err != nil || check.Job != nil || check.ReportID != "check-1" {
				t.Fatalf("потеряна связь с отчётом: %v", err)
			}
			note := "Больше ветра"
			if _, err := workflow.Start(StartInput{Project: project, Pass: "revise", Note: &note, SelectedIDs: []string{"M03"}, CheckReportID: check.ReportID, CheckIssue: item.issue}); err != nil {
				t.Fatal(err)
			}
			agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), revisePatch })
			view, err := workflow.View(project)
			if err != nil || view.Proposal == nil {
				t.Fatalf("вид: %v", err)
			}
			if item.job != "check-1" {
				data, _ := os.ReadFile(path)
				if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"check-1"`, `"`+item.job+`"`, 1)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := workflow.Apply(project, view.Proposal.ID); err != nil {
				t.Fatal(err)
			}
			stored := readCheck(project)
			if got := dynvalue.Stringify(stored.doc.Value("fixed")); got != item.want {
				t.Fatalf("fixed %s, ожидалось %s", got, item.want)
			}
		})
	}
}

// TestReviseFromEarlierIssue отправляет сохранённый текст после новой проверки того же плана.
func TestReviseFromEarlierIssue(t *testing.T) {
	p := sampleProject(t)
	w, agent := revisionRunner(t, p)
	var reportID string
	for _, title := range []string{"Ветер", "Смена ракурса"} {
		if _, err := w.StartCheck(p); err != nil {
			t.Fatal(err)
		}
		report := fmt.Sprintf(`{"schemaVersion":1,"summary":"Итог.","issues":[{"group":"story","severity":"medium","shots":["M03"],"entities":[],"title":"%s","problem":"Нет","why":"Причина","fix":"Исправить","changes":[]}]}`, title)
		agent.update(func(j *AgentJob) { j.Status, j.ExitCode, j.Result = "completed", new(int), report })
		v, e := w.CheckView(p)
		if e != nil || v.Status != CheckReady || v.Report.Issues[0].Title != title {
			t.Fatal(e, v)
		}
		if title == "Ветер" {
			reportID = v.ReportID
			if reportID == "" {
				t.Fatal("нет номера готового отчёта")
			}
		} else if v.ReportID == reportID {
			t.Fatal("повторная проверка не сменила отчёт")
		}
	}
	note := "Добавить ветер"
	if _, e := w.Start(StartInput{Project: p, Pass: "revise", SelectedIDs: []string{"M03"}, Note: &note, CheckReportID: reportID, CheckIssue: new(int)}); e != nil {
		t.Fatal(e)
	}
	agent.update(func(j *AgentJob) { j.Status, j.ExitCode, j.Result = "completed", new(int), revisePatch })
	v, e := w.View(p)
	if e != nil || v.Proposal == nil {
		t.Fatal(e)
	}
	if _, e = w.Apply(p, v.Proposal.ID); e != nil {
		t.Fatal(e)
	}
	if got := readCheck(p).report().Issues[0]; got.Fixed || got.Title != "Смена ракурса" {
		t.Fatalf("Чужая проблема закрыта: %s", got.Title)
	}
}
