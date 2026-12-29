package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioworkflow"
	"songframe/internal/status"
)

// noAgents — менеджер агентов без заданий: проверка свежести сценария агента не запускает.
type noAgents struct{}

func (noAgents) Start(scenarioworkflow.AgentStartInput) (scenarioworkflow.AgentJob, error) {
	return scenarioworkflow.AgentJob{}, errors.New("запуск агента в тесте не ожидается")
}

func (noAgents) Get(string) (scenarioworkflow.AgentJob, bool) {
	return scenarioworkflow.AgentJob{}, false
}

func (noAgents) List(string) []scenarioworkflow.AgentJob { return []scenarioworkflow.AgentJob{} }

// Изменение погоды в начальном состоянии мира затрагивает постановку.
// Форматирование JSON само по себе не меняет состав.
func changeCastWeather(t *testing.T, project string) {
	t.Helper()
	cards := cast.Read(project).Value
	state := dynvalue.GetPath(cards, "entities", "0", "initial_state").(*dynvalue.Object)
	state.Set("weather", "дождь")
	if err := projectfs.WriteJSON(cast.Path(project), cards); err != nil {
		t.Fatal(err)
	}
}

// TestStatusScenarioReview — projects.status добавляет проблему «проверьте сценарий», когда после
// утверждения частей изменился кастинг (reviewProblem), и сохраняет самостоятельный допуск проекта.
// Открытие проекта этой проверки не делает.
func TestStatusScenarioReview(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "Клип")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(root, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	workflow := scenarioworkflow.New(scenarioworkflow.Options{LocalDir: local, Agents: noAgents{}})
	service := NewProjectService(nil, local)
	ConnectScenarioReview(service, workflow)

	before, err := service.Status(project)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(before.Problems, textScenarioReviewRequired) {
		t.Fatalf("без утверждения сценарий не требует проверки: %v", before.Problems)
	}
	if _, err := workflow.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cast.Path(project))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cast.Path(project), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	approved, err := service.Status(project)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(approved.Problems, textScenarioReviewRequired) {
		t.Fatalf("утверждённый сценарий не требует проверки: %v", approved.Problems)
	}

	changeCastWeather(t, project)
	changed, err := service.Status(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed.Problems) == 0 || changed.Problems[len(changed.Problems)-1] != textScenarioReviewRequired || changed.State == status.StateComplete {
		t.Fatalf("после правки кастинга: %+v", changed)
	}
	base, err := status.Compute(project)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(base.Problems, textScenarioReviewRequired) {
		t.Fatalf("проверка без сценарного прохода не читает запись согласования: %v", base.Problems)
	}
}
