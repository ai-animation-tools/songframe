package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// Таблица «Сущности по планам» показывает те же факты, что получает агент рекомендаций: планы,
// крупные планы, стороны камеры и изображения с видом; образ — только у видов, которые принимает
// модель, и только при известных статусах.
func TestEntityShotsMatchAdviceFacts(t *testing.T) {
	var item golden.Case
	for _, candidate := range golden.Load(t, "reference-advice") {
		if candidate.Name == "ready" {
			item = candidate
		}
	}
	project := item.BuildProject(t)
	path := filepath.Join(project, "plan", "scenes.json")
	var scenes map[string]any
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &scenes); err != nil {
		t.Fatal(err)
	}
	for _, raw := range scenes["scenes"].([]any) {
		scene := raw.(map[string]any)
		switch scene["id"] {
		case "M02":
			scene["viewpoint"] = map[string]any{"location": "pier", "side": "south", "size": "close"}
		case "M04":
			scene["viewpoint"] = map[string]any{"location": "pier", "side": "west", "size": "wide"}
		case "M05":
			scene["viewpoint"] = map[string]any{"location": "pier", "side": "south", "size": "detail"}
		}
	}
	data, _ = json.Marshal(scenes)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	looks := AdviceLooks{Model: "test-video", Limit: 3, Kinds: []string{"character", "location"}, Statuses: map[string]string{"mira": "ready", "boat": "ready"}}
	workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}, AdviceLooks: func(string) (AdviceLooks, error) { return looks, nil }})
	view, err := workflow.EntityShots(project)
	if err != nil {
		t.Fatal(err)
	}
	if !view.HasScenes || len(view.Rows) != 4 {
		t.Fatalf("вид таблицы: %+v", view)
	}
	mira := view.Rows[0]
	got, _ := json.Marshal(mira)
	want := `{"entity":"mira","name":"Мира","kind":"character","shots":["M02","M04","M05"],"closeShots":["M02","M05"],` +
		`"cameraSides":[{"side":"south","count":2},{"side":"west","count":1}],` +
		`"images":[{"path":"heroes/mira.png","view":"full","label":"Мира","note":""}],"savedLook":"ready"}`
	if string(got) != want {
		t.Fatalf("строка Миры:\n%s\nожидалось\n%s", got, want)
	}
	// Лодка — вид, которого модель не принимает: статуса нет, хотя он известен; Лев без записи — none.
	if view.Rows[1].SavedLook == nil || *view.Rows[1].SavedLook != "none" || view.Rows[2].SavedLook != nil {
		t.Fatalf("статусы образов: %v %v", view.Rows[1].SavedLook, view.Rows[2].SavedLook)
	}

	// Те же цифры в контексте рекомендаций.
	input, err := readInputs(project)
	if err != nil {
		t.Fatal(err)
	}
	context, _, err := adviceContext(input, looks)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := dynvalue.Parse([]byte(context))
	facts := arrayItems(dynvalue.Get(parsed, "facts"))
	if len(facts) != len(view.Rows) {
		t.Fatalf("фактов %d, строк %d", len(facts), len(view.Rows))
	}
	for index, fact := range facts {
		row := view.Rows[index]
		sides := dynvalue.NewObject()
		for _, side := range row.CameraSides {
			sides.Set(side.Side, float64(side.Count))
		}
		status := ""
		if row.SavedLook != nil {
			status = *row.SavedLook
		}
		factStatus := ""
		if value := dynvalue.Get(fact, "savedLook"); value != dynvalue.Undefined {
			factStatus = dynvalue.ToString(value)
		}
		if dynvalue.Get(fact, "entity") != row.Entity ||
			dynvalue.Stringify(dynvalue.Get(fact, "shots")) != dynvalue.Stringify(stringArray(row.Shots)) ||
			dynvalue.Stringify(dynvalue.Get(fact, "closeShots")) != dynvalue.Stringify(stringArray(row.CloseShots)) ||
			dynvalue.Stringify(dynvalue.Get(fact, "cameraSides")) != dynvalue.Stringify(sides) ||
			len(arrayItems(dynvalue.Get(fact, "images"))) != len(row.Images) || factStatus != status {
			t.Fatalf("факт %d расходится с таблицей: %s / %+v", index, dynvalue.Stringify(fact), row)
		}
	}

	// Без сценария строки есть, планов нет; сбой сведений об образах — без статусов.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	failing := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}, AdviceLooks: func(string) (AdviceLooks, error) { return looks, os.ErrDeadlineExceeded }})
	view, err = failing.EntityShots(project)
	if err != nil {
		t.Fatal(err)
	}
	if view.HasScenes || len(view.Rows) != 4 || len(view.Rows[0].Shots) != 0 || view.Rows[0].SavedLook != nil || len(view.Rows[0].Images) != 1 {
		t.Fatalf("без сценария: %+v", view)
	}
}
