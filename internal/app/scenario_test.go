package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioworkflow"
)

// TestScenarioPreviousDraft проходит границу сервиса от пустого проекта
// до повторного открытия. Локальный путь не попадает в переносимый документ.
func TestScenarioPreviousDraft(t *testing.T) {
	root, source, local := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{root, source} {
		if err := projectfs.WriteFile(filepath.Join(dir, "plan/project.json"), []byte(`{"name":"Маяк","fps":24}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	service := NewScenarioService(local, scenarioworkflow.New(scenarioworkflow.Options{LocalDir: local, Agents: noAgents{}}))
	first, err := service.View(root)
	if err != nil || string(first.Scenes) != "null" || first.PreviousFolders == nil || len(first.PreviousFolders) != 0 {
		t.Fatal(first, err)
	}
	if _, err := os.Stat(filepath.Join(root, "plan/scenes.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	folders := []scenarioworkflow.PreviousFolder{{Part: scenario.PreviousPart{ID: "first"}, Path: source}}
	saved, err := service.SaveWithPrevious(root, json.RawMessage("null"), folders, "production", nil, "")
	if err != nil || strings.Contains(string(saved), source) {
		t.Fatal(string(saved), err)
	}
	view, err := service.View(root)
	if err != nil || string(view.Scenes) != string(saved) || len(view.PreviousFolders) != 1 || view.PreviousFolders[0].Path != source || view.PreviousFolders[0].Part.Title != "Маяк" {
		t.Fatal(view, err)
	}
	draft := json.RawMessage(strings.Replace(string(saved), `"logline":""`, `"logline":"Возвращение"`, 1))
	empty := []scenarioworkflow.PreviousFolder{}
	impact, err := service.PreviousImpact(root, draft, empty)
	if err != nil || len(impact.Shots) != 0 || impact.ProductionVersion == "" {
		t.Fatal(impact, err)
	}
	result, err := service.SaveWithPrevious(root, draft, empty, "production", nil, impact.ProductionVersion)
	if err != nil || !strings.Contains(string(result), `"previousParts":[]`) || !strings.Contains(string(result), "Возвращение") {
		t.Fatal(string(result), err)
	}
}
