package scenarioworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenarioapply"
	"songframe/internal/tools"
)

// diagnosticTools оставляет настоящую проверку постановки, а создание представлений и врезок
// заменяет исполнителями без медиа. Неизвестный инструмент или расширение аргументов — отказ теста.
func diagnosticTools(t *testing.T, failLint *bool) *int {
	t.Helper()
	previous := runTool
	t.Cleanup(func() { runTool = previous })
	count := new(int)
	runTool = func(root, name string, args []string) (tools.Result, error) {
		zero := 0
		switch name {
		case "lint_registry":
			if strings.Join(args, " ") != "--scenario-only" {
				t.Fatalf("неадресная проверка публикации: %v", args)
			}
			*count++
			if *failLint {
				one := 1
				return tools.Result{Code: &one, Stderr: "синтетический отказ проверки постановки"}, nil
			}
			return tools.Run(root, name, args)
		case "continuity_brief":
			if len(args) != 4 || args[0] == "" || args[1] != "--phase" || (args[2] != "before" && args[2] != "after") || args[3] != "--json" {
				t.Fatalf("неожиданные аргументы врезки: %v", args)
			}
		case "update_scene_views":
			if len(args) != 0 && strings.Join(args, " ") != "--check" {
				t.Fatalf("неожиданные аргументы представлений: %v", args)
			}
		default:
			t.Fatalf("запрещённый исполнитель: %s %v", name, args)
		}
		return tools.Result{Code: &zero}, nil
	}
	return count
}

// TestScenarioDiagnosticsPublication проверяет сценарную доработку с чужим повреждённым
// запросом и сюжетным архивом. Публикация идёт через штатные projectfs и журнал; отказ
// проверки сохраняет всё дерево, повтор применяет только выбранную постановку.
func TestScenarioDiagnosticsPublication(t *testing.T) {
	project := sampleProject(t)
	path := filepath.Join(project, "plan", "scenes.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	scenes, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	neighbor := arrayItems(dynvalue.Get(scenes, "scenes"))[0].(*dynvalue.Object)
	neighbor.Set("action", "Курьер входит в городской архив за картой.")
	if err := os.WriteFile(path, jsonBytes(scenes), 0o600); err != nil {
		t.Fatal(err)
	}
	request := filepath.Join(project, "plan", "batches", "M88-attempt-01", "request.json")
	if err := os.MkdirAll(filepath.Dir(request), 0o700); err != nil {
		t.Fatal(err)
	}
	damaged := []byte("{повреждённый старый запрос")
	if err := os.WriteFile(request, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	full, err := tools.Run(project, "lint_registry", []string{"--json"})
	if err != nil || full.Code == nil || *full.Code != 1 || !strings.Contains(full.Stdout, "M88-attempt-01/request.json") {
		t.Fatalf("полная диагностика скрыла запрос: %+v %v", full, err)
	}
	agents := &fakeAgents{}
	local := t.TempDir()
	workflow := New(Options{LocalDir: local, Agents: agents})
	if _, err := workflow.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	note := "Измени действие M03"
	if _, err := workflow.Start(StartInput{Project: project, Pass: "revise", Note: &note, SelectedIDs: []string{"M03"}}); err != nil {
		t.Fatal(err)
	}
	agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), revisePatch })
	view, err := workflow.View(project)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
		t.Fatalf("нет предложения: %+v %v", view, err)
	}
	before := treeDigest(t, project)
	fail := true
	count := diagnosticTools(t, &fail)
	if _, err := workflow.Apply(project, view.Proposal.ID); err == nil {
		t.Fatal("отказ проверки проигнорирован")
	}
	if got := treeDigest(t, project); got != before {
		t.Fatal("отказ проверки изменил проект")
	}
	if scenarioapply.NewStore(local).Pending(project) {
		t.Fatal("отказ оставил незавершённый журнал")
	}
	fail = false
	applied, err := workflow.Apply(project, view.Proposal.ID)
	if err != nil || applied.Proposal == nil || applied.Proposal.Status != "applied" {
		t.Fatalf("чужой запрос сорвал публикацию: %+v %v", applied, err)
	}
	if *count != 2 {
		t.Fatalf("не проверены отказ и повтор: %d", *count)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := dynvalue.Parse(saved)
	if err != nil {
		t.Fatal(err)
	}
	shots := arrayItems(dynvalue.Get(after, "scenes"))
	if dynvalue.Stringify(shots[0]) != dynvalue.Stringify(neighbor) {
		t.Fatal("нетронутый сосед изменён")
	}
	if !strings.Contains(dynvalue.ToString(dynvalue.Get(shots[2], "action")), "Порыв ветра") {
		t.Fatal("правка выбранного плана не опубликована")
	}
	preserved, err := os.ReadFile(request)
	if err != nil || string(preserved) != string(damaged) {
		t.Fatalf("диагностика исправила чужой запрос: %v", err)
	}
	if scenarioapply.NewStore(local).Pending(project) {
		t.Fatal("успех оставил незавершённый журнал")
	}
}

// TestScenarioDiagnosticsWarningsSurviveProductionError проверяет данные, которые получает
// агент: повреждённая квитанция не должна стереть уже найденную подсказку постановки.
func TestScenarioDiagnosticsWarningsSurviveProductionError(t *testing.T) {
	project := sampleProject(t)
	scenesPath := filepath.Join(project, "plan", "scenes.json")
	raw, err := os.ReadFile(scenesPath)
	if err != nil {
		t.Fatal(err)
	}
	scenes, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := dynvalue.AsObject(scenes)
	doc.Set("visual_direction", "Ориентир непрерывности: [свет](assets/example.mp4).")
	if err := os.WriteFile(scenesPath, jsonBytes(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(project, "assets", "shots", "M01", "manifest.json")
	raw, err = os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := dynvalue.AsObject(value)
	manifest.Set("generation", nil)
	if err := os.WriteFile(manifestPath, jsonBytes(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, project)
	warnings := registryWarnings(project)
	if !strings.Contains(strings.Join(warnings, "\n"), "непрерывности") {
		t.Fatalf("агент потерял предупреждения: %v", warnings)
	}
	if treeDigest(t, project) != before {
		t.Fatal("чтение предупреждений изменило проект")
	}
}
