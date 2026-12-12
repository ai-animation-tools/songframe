package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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

// Код мира может отличаться от world, а предмет с таким кодом учитывается по ссылкам плана.
func TestEntityShotsAndAdviceIdentifyWorldByKind(t *testing.T) {
	project := sampleProject(t)
	castDoc := adviceInputObject(t, project, "plan/cast.json")
	entities := castDoc["entities"].([]any)
	entities[0].(map[string]any)["id"] = "ambience"
	castDoc["entities"] = append(entities, map[string]any{
		"id": "world", "kind": "prop", "name": "Маяк", "short_name": "Маяк",
		"role": "", "appearance": "", "images": []any{}, "initial_state": map[string]any{},
	})
	adviceInputWrite(t, project, "plan/cast.json", castDoc)

	scenes := adviceInputObject(t, project, "plan/scenes.json")
	first := scenes["scenes"].([]any)[0].(map[string]any)
	first["references"] = append(first["references"].([]any), "world")
	adviceInputWrite(t, project, "plan/scenes.json", scenes)
	before := treeDigest(t, project)

	workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	view, err := workflow.EntityShots(project)
	if err != nil {
		t.Fatal(err)
	}
	rowIDs := make([]string, 0, len(view.Rows))
	for _, row := range view.Rows {
		rowIDs = append(rowIDs, row.Entity)
		if row.Entity == "world" && (row.Kind != "prop" || !slices.Equal(row.Shots, []string{"M01"})) {
			t.Errorf("строка предмета: %+v", row)
		}
	}
	wantIDs := []string{"mira", "lev", "boat", "pier", "world"}
	if !slices.Equal(rowIDs, wantIDs) {
		t.Errorf("сущности таблицы: %v, ожидались %v", rowIDs, wantIDs)
	}

	input, err := readInputs(project)
	if err != nil {
		t.Fatal(err)
	}
	context, adviceIDs, err := adviceContext(input, AdviceLooks{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(adviceIDs, wantIDs) {
		t.Errorf("допустимые коды в совете: %v, ожидались %v", adviceIDs, wantIDs)
	}
	parsed, err := dynvalue.Parse([]byte(context))
	if err != nil {
		t.Fatal(err)
	}
	facts := arrayItems(dynvalue.Get(parsed, "facts"))
	factIDs := make([]string, 0, len(facts))
	for _, fact := range facts {
		id := dynvalue.ToString(dynvalue.Get(fact, "entity"))
		factIDs = append(factIDs, id)
		if id == "world" && (dynvalue.Get(fact, "kind") != "prop" || dynvalue.Stringify(dynvalue.Get(fact, "shots")) != `["M01"]`) {
			t.Errorf("факты о предмете: %s", dynvalue.Stringify(fact))
		}
	}
	if !slices.Equal(factIDs, wantIDs) {
		t.Errorf("сущности в фактах совета: %v, ожидались %v", factIDs, wantIDs)
	}
	if treeDigest(t, project) != before {
		t.Fatal("чтение изменило проект")
	}
}
