package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// adviceInputObject и adviceInputWrite меняют только JSON временного синтетического проекта.
func adviceInputObject(t *testing.T, project, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(project, path))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func adviceInputWrite(t *testing.T, project, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, path), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestPreliminaryAdviceIndependentInputs запускает только fakeAgents. Даже при раннем отказе
// готовности прохода совет читает идею по пути описи и отслеживает изменение её содержимого.
func TestPreliminaryAdviceIndependentInputs(t *testing.T) {
	for _, mode := range []string{"no-track", "changed-track", "changed-image", "no-timing", "no-idea", "no-lyrics", "no-manifest", "invalid-manifest"} {
		t.Run(mode, func(t *testing.T) {
			project := sampleProject(t)
			if err := os.Remove(filepath.Join(project, "plan/scenes.json")); err != nil {
				t.Fatal(err)
			}
			manifest := adviceInputObject(t, project, "source/manifest.json")
			idea := manifest["idea"].(map[string]any)
			if err := os.Rename(filepath.Join(project, "source", idea["path"].(string)), filepath.Join(project, "source/idea-note.md")); err != nil {
				t.Fatal(err)
			}
			idea["path"] = "idea-note.md"
			remove := func(path string) {
				t.Helper()
				if err := os.Remove(filepath.Join(project, path)); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(project, path), []byte("Подставное изменённое содержимое"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "no-track":
				remove("source/track.mp3")
				manifest["track"] = nil
			case "changed-track":
				write("source/track.mp3")
			case "changed-image":
				write("source/heroes/mira.png")
			case "no-timing":
				remove("plan/audio/timing.json")
			case "no-idea":
				remove("source/idea-note.md")
			case "no-lyrics":
				remove("source/text.md")
			}
			adviceInputWrite(t, project, "source/manifest.json", manifest)
			if mode == "no-manifest" {
				remove("source/manifest.json")
			}
			if mode == "invalid-manifest" {
				adviceInputWrite(t, project, "source/manifest.json", map[string]any{"schema_version": 7})
			}
			agents := &fakeAgents{}
			workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
			before := treeDigest(t, project)
			view, err := workflow.AdviceView(project)
			if err != nil || !view.Preliminary || treeDigest(t, project) != before {
				t.Fatalf("чтение совета: %+v %v", view, err)
			}
			missing := mode == "no-idea" || mode == "no-lyrics" || mode == "no-manifest" || mode == "invalid-manifest"
			if view.CanStart == missing {
				t.Fatalf("доступность совета: %+v", view)
			}
			input, err := readInputs(project)
			wantProblem := textScenarioSourcesRequired
			switch mode {
			case "no-manifest", "invalid-manifest":
				wantProblem = textSourcesMissing
			case "changed-track":
				wantProblem = textSourceFileChanged("source/track.mp3")
			case "changed-image":
				wantProblem = textSourceImageChanged("source/heroes/mira.png")
			case "no-timing":
				wantProblem = textScenarioTimingRequired
			case "no-idea":
				wantProblem = textSourceFileChanged("source/idea-note.md")
			case "no-lyrics":
				wantProblem = textSourceFileChanged("source/text.md")
			}
			if err != nil || len(input.problems) != 1 || input.problems[0] != wantProblem {
				t.Fatalf("строгая проверка прохода потеряна: %+v %v", input, err)
			}
			_, err = workflow.StartAdvice(project)
			if missing {
				if err == nil || !strings.Contains(err.Error(), textAdviceNoInputs) || len(agents.inputs) != 0 || treeDigest(t, project) != before {
					t.Fatalf("отсутствующий вход запустил совет: %v", err)
				}
				return
			}
			if err != nil || len(agents.inputs) != 1 {
				t.Fatalf("запуск: %v", err)
			}
			context, err := dynvalue.Parse([]byte(agents.inputs[0].Context))
			if err != nil || dynvalue.Get(context, "preliminary") != true || dynvalue.Trim(dynvalue.ToString(dynvalue.Get(context, "idea"))) == "" || dynvalue.Trim(dynvalue.ToString(dynvalue.Get(context, "lyrics"))) == "" {
				t.Fatalf("контекст: %v", err)
			}
			agents.update(func(job *AgentJob) {
				job.Status, job.ExitCode, job.Result = "completed", new(int), `{"schemaVersion":1,"summary":"Подготовить референсы.","items":[]}`
			})
			view, err = workflow.AdviceView(project)
			if err != nil || view.Status != CheckReady || view.Stale {
				t.Fatalf("готовый совет: %+v %v", view, err)
			}
			write("source/idea-note.md")
			view, err = workflow.AdviceView(project)
			if err != nil || !view.Stale {
				t.Fatalf("правка идеи не устарила совет: %+v %v", view, err)
			}
		})
	}
}

// TestAdviceOffscreenStateIsNotPresence сверяет таблицу и контекст на одном изменённом
// сценарии. Область непрерывности по-прежнему включает закадровую сущность в обеих фазах.
func TestAdviceOffscreenStateIsNotPresence(t *testing.T) {
	for _, phase := range []string{"before", "after", "both"} {
		t.Run(phase, func(t *testing.T) {
			project := sampleProject(t)
			scenes := adviceInputObject(t, project, "plan/scenes.json")
			for _, raw := range scenes["scenes"].([]any) {
				plan := raw.(map[string]any)
				if plan["id"] != "M03" {
					continue
				}
				plan["viewpoint"] = map[string]any{"location": "pier", "size": "detail", "side": "east"}
				changes := map[string]any{}
				for _, at := range []string{"before", "after"} {
					if phase == at || phase == "both" {
						changes[at] = map[string]any{"mira": map[string]any{"posture": "стоит"}}
					}
				}
				plan["state_changes"] = changes
			}
			adviceInputWrite(t, project, "plan/scenes.json", scenes)
			workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
			before := treeDigest(t, project)
			view, err := workflow.EntityShots(project)
			if err != nil {
				t.Fatal(err)
			}
			input, err := readInputs(project)
			if err != nil {
				t.Fatal(err)
			}
			plans := arrayItems(dynvalue.Get(input.documents.Scenes, "scenes"))
			if !scenario.PlanEntities(plans[2], input.documents.Cast)["mira"] {
				t.Fatal("потеряна область непрерывности")
			}
			context, _, err := adviceContext(input, AdviceLooks{})
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := dynvalue.Parse([]byte(context))
			if err != nil {
				t.Fatal(err)
			}
			facts := arrayItems(dynvalue.Get(parsed, "facts"))
			if len(view.Rows) != 4 || len(facts) != 4 {
				t.Fatal("потерян состав сущностей")
			}
			foundMira, foundBoat := false, false
			for i, fact := range facts {
				row := view.Rows[i]
				if row.Entity == "mira" {
					foundMira = true
				}
				if row.Entity == "boat" {
					foundBoat = true
				}
				if row.Entity != dynvalue.Get(fact, "entity") || dynvalue.Stringify(dynvalue.Get(fact, "shots")) != dynvalue.Stringify(stringArray(row.Shots)) {
					t.Fatal("таблица и контекст разошлись")
				}
				if row.Entity == "mira" && (!slices.Equal(row.Shots, []string{"M02", "M04", "M05"}) || len(row.CloseShots) != 0 || len(row.CameraSides) != 0 || dynvalue.Stringify(dynvalue.Get(fact, "closeShots")) != "[]" || dynvalue.Stringify(dynvalue.Get(fact, "cameraSides")) != "{}") {
					t.Fatalf("закадровые факты: %+v", row)
				}
				if row.Entity == "boat" && !slices.Contains(row.CloseShots, "M03") {
					t.Fatal("потеряно настоящее присутствие")
				}
			}
			if !foundMira || !foundBoat {
				t.Fatal("нет проверяемых сущностей")
			}
			if treeDigest(t, project) != before {
				t.Fatal("чтение изменило проект")
			}
		})
	}
}
