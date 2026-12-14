package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/golden"
)

// Эталоны testdata/golden/scenario-check описывают проверку сценария агентом с поддельным
// менеджером агентов: вид до запуска, вход задания (промпт, контекст и имена вложений), итог
// задания и запись plan/scenario-check.json. Копии изображений сравниваются по составу: их байты
// зависят от кодировщика JPEG.

// checkStep — шаг case.json эталона проверки.
type checkStep struct {
	Op      string          `json:"op"`
	Result  *string         `json:"result"`
	Message *string         `json:"message"`
	Path    string          `json:"path"`
	Text    *string         `json:"text"`
	View    json.RawMessage `json:"view"`
	Error   golden.Problems `json:"error"`
	Agent   *struct {
		Task    string   `json:"task"`
		Context string   `json:"context"`
		Images  []string `json:"images"`
	} `json:"agent"`
}

func TestGoldenCheck(t *testing.T) {
	prompt := string(golden.ReadFile(t, "scenario-check", "prompt.txt"))
	for _, item := range golden.Load(t, "scenario-check") {
		t.Run(item.Name, func(t *testing.T) {
			var spec struct {
				Steps []checkStep `json:"steps"`
			}
			if err := json.Unmarshal(item.Read(t, "case.json"), &spec); err != nil {
				t.Fatal(err)
			}
			path := item.BuildProject(t)
			project, err := filepath.EvalSymlinks(path)
			if err != nil {
				t.Fatal(err)
			}
			localDir := t.TempDir()
			agents := &fakeAgents{}
			workflow := New(Options{LocalDir: localDir, Agents: agents})
			names := &normalizer{project: project, state: localDir}
			for index, step := range spec.Steps {
				label := item.Name + "#" + itoa(index) + " " + step.Op
				var view CheckView
				var err error
				ran := true
				starts := agents.starts
				beforeStep := workflowFiles(t, project)
				switch step.Op {
				case "view":
					view, err = workflow.CheckView(path)
				case "start":
					// После отказа в этих шагах возможен только опрос.
					if step.Error != nil {
						golden.ExpectUnchanged(t, localDir)
					}
					view, err = workflow.StartCheck(path)
				case "finish":
					agents.update(func(job *AgentJob) {
						job.Status, job.ExitCode, job.Result = "completed", new(int), *step.Result
					})
					ran = false
				case "cancel":
					agents.update(func(job *AgentJob) { job.Status, job.ExitCode = "cancelled", nil })
					ran = false
				case "fail":
					agents.update(func(job *AgentJob) {
						code := 1
						job.Status, job.ExitCode, job.Message = "failed", &code, *step.Message
					})
					ran = false
				case "drop":
					agents.mu.Lock()
					agents.jobs = nil
					agents.mu.Unlock()
					ran = false
				case "write":
					if err := os.WriteFile(filepath.Join(project, filepath.FromSlash(step.Path)), []byte(*step.Text), 0o644); err != nil {
						t.Fatal(err)
					}
					ran = false
				case "editCast":
					editCast(t, project)
					ran = false
				default:
					t.Fatalf("%s: неизвестный шаг", label)
				}
				if !ran {
					continue
				}
				agents.checkStarts(t, label, starts, step.Agent != nil)
				if step.Agent != nil {
					input := agents.inputs[len(agents.inputs)-1]
					if input.Task != step.Agent.Task || input.Prompt != prompt {
						t.Fatalf("%s: задание %s или промпт отличаются от эталона", label, input.Task)
					}
					if want := string(item.Read(t, step.Agent.Context)); input.Context != want {
						golden.AssertJSON(t, []byte(want), []byte(input.Context))
						t.Fatalf("%s: контекст отличается порядком или форматом", label)
					}
					images := []string{}
					for _, image := range input.Images {
						if rel, err := filepath.Rel(localDir, image); err != nil || !filepath.IsLocal(rel) {
							t.Fatalf("%s: вложение вне каталога состояния: %s", label, image)
						}
						if info, err := os.Stat(image); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
							t.Fatalf("%s: нет копии изображения %s: %v", label, image, err)
						}
						images = append(images, filepath.Base(image))
					}
					if !slices.Equal(images, step.Agent.Images) {
						t.Fatalf("%s: вложения %v, в эталоне %v", label, images, step.Agent.Images)
					}
				}
				if step.Error != nil {
					checkChanges(t, label, beforeStep, project)
					assertRefusalResult(t, label, step.Error, view, err)
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				names.assertView(t, label, step.View, view)
				if view.Status == CheckReady {
					checkChanges(t, label, beforeStep, project, CheckAttemptPath, CheckPath)
				} else {
					checkChanges(t, label, beforeStep, project, CheckAttemptPath)
				}
			}
			names.assertRecord(t, item, "record.json", CheckPath)
			names.assertRecord(t, item, "attempt.json", CheckAttemptPath)
		})
	}
}

// TestRejectedCheckKeepsReport повторяет проверку после готового отчёта.
// Пока второе задание работает, повторный запуск не должен заменить его вложения.
// Ошибка разбора сохраняется отдельно и не должна затереть первый отчёт.
func TestRejectedCheckKeepsReport(t *testing.T) {
	project, w := fixProject(t)
	agents := w.options.Agents.(*fakeAgents)
	golden.ExpectUnchanged(t, filepath.Join(project, CheckPath))
	initial := workflowFiles(t, project)
	view, err := w.StartCheck(project)
	if err != nil || view.Status != CheckRunning || view.CanStart || len(agents.inputs) != 2 || len(agents.inputs[1].Images) == 0 {
		t.Fatalf("повторная проверка не началась с вложениями: %v", err)
	}
	checkChanges(t, "start", initial, project, CheckAttemptPath)
	golden.ExpectUnchanged(t, w.options.LocalDir)
	before := workflowFiles(t, project)
	blocked, err := w.StartCheck(project)
	assertRefusalResult(t, "start", golden.Problems{{"key": "checkBusy"}}, blocked, err)
	checkChanges(t, "start", before, project)
	agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), "{" })
	view, err = w.CheckView(project)
	if err != nil || view.Status != CheckInvalid || !view.CanStart || view.Report != nil || view.Message == nil || *view.Message != textCheckNotObject {
		t.Fatalf("неверный итог повторной проверки: %+v, %v", view, err)
	}
	if attempt := readCheckFile(filepath.Join(project, CheckAttemptPath)); attempt == nil || attempt.status() != CheckInvalid || attempt.doc.Value("message") != textCheckNotObject {
		t.Fatal("не сохранена причина отказа во второй попытке")
	}
	agents.checkStarts(t, "view", 2, false)
	checkChanges(t, "view", before, project, CheckAttemptPath)
}
