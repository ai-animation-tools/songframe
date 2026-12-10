package scenarioworkflow

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
)

// TestRevisionPreservesIndependentFields проходит настоящий цикл предложения с подставным
// агентом: сосед сохраняется целиком, а false/null снимают только явно переданные признаки.
func TestRevisionPreservesIndependentFields(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "action-only"
		if explicit {
			name = "explicit-clear"
		}
		t.Run(name, func(t *testing.T) {
			project := sampleProject(t)
			path := filepath.Join(project, "plan", "scenes.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := dynvalue.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			var neighbor *dynvalue.Object
			for _, item := range arrayItems(dynvalue.Get(doc, "scenes")) {
				shot, _ := dynvalue.AsObject(item)
				if shot.Value("id") == "M02" {
					shot.Set("static_shot", false)
					neighbor = shot
				}
				if shot.Value("id") == "M03" {
					shot.Set("static_shot", false)
				}
			}
			if err := os.WriteFile(path, jsonBytes(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			before := fingerprints(t, project)
			agents := &fakeAgents{}
			workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
			if _, err := workflow.ApproveCurrent(project); err != nil {
				t.Fatal(err)
			}
			note := "Измени действие M03"
			if _, err := workflow.Start(StartInput{Project: project, Pass: "revise", Note: &note, SelectedIDs: []string{"M03"}}); err != nil {
				t.Fatal(err)
			}
			response := revisePatch
			if explicit {
				response = `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M03","action":"Ветер стихает у воды.","static_shot":false,"derived_from":null}]}`
			}
			agents.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), response })
			view, err := workflow.View(project)
			if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
				t.Fatalf("предложение не готово: %+v %v", view.Proposal, err)
			}
			if _, err := workflow.Apply(project, view.Proposal.ID); err != nil {
				t.Fatal(err)
			}
			after := fingerprints(t, project)
			if before.Value("M02") != after.Value("M02") {
				t.Error("изменён отпечаток нетронутого соседа")
			}
			if before.Value("M03") == after.Value("M03") {
				t.Error("отпечаток изменённого плана остался прежним")
			}
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			result, err := dynvalue.Parse(saved)
			if err != nil {
				t.Fatal(err)
			}
			for _, shot := range arrayItems(dynvalue.Get(result, "scenes")) {
				switch dynvalue.Get(shot, "id") {
				case "M02":
					if string(dynvalue.Raw(shot)) != string(dynvalue.Raw(neighbor)) {
						t.Error("объект соседа изменён")
					}
				case "M03":
					want := any(false)
					if explicit {
						want = dynvalue.Undefined
					}
					if dynvalue.Get(shot, "static_shot") != want {
						t.Error("независимый static_shot изменён либо явный сброс не применён")
					}
					if explicit && dynvalue.Get(shot, "derived_from") != dynvalue.Undefined {
						t.Error("явный null не снял derived_from")
					}
				}
			}
		})
	}
}
