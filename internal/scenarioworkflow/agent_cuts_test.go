package scenarioworkflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// agentCutDocuments берёт синтетический образец только как источник полного кастинга.
// Окна переводятся на запрошенную сетку без медиа, внешних агентов и изменений эталона.
func agentCutDocuments(t *testing.T, fps float64) (string, Documents) {
	t.Helper()
	project := sampleProject(t)
	read := func(name string) any {
		data, err := os.ReadFile(filepath.Join(project, "plan", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		value, err := dynvalue.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	scenes := read("scenes").(*dynvalue.Object)
	scenes.Set("fps", fps)
	for _, item := range arrayItems(scenes.Value("scenes")) {
		shot := item.(*dynvalue.Object)
		for _, key := range []string{"start_frame", "end_frame_exclusive"} {
			shot.Set(key, dynvalue.ToNumber(shot.Value(key))*fps/30)
		}
	}
	return project, Documents{Cast: read("cast"), Treatment: scenario.TreatmentOf(scenes), Scenes: scenes}
}

// agentCutAnswer делает неравные окна вступления: границы не повторяют прежний каркас.
// Соседние части, их ссылки и состояние берутся из той же утверждённой основы.
func agentCutAnswer(t *testing.T, before Documents, fps float64, count int) *dynvalue.Object {
	t.Helper()
	candidate := dynvalue.DeepClone(before.Scenes).(*dynvalue.Object)
	shots := arrayItems(candidate.Value("scenes"))
	first := shots[0].(*dynvalue.Object)
	boundaries := []float64{0, 3 * fps, 8 * fps}
	if count == 3 {
		boundaries = []float64{0, 2 * fps, 5 * fps, 8 * fps}
	}
	result := []any{}
	for i := 0; i < count; i++ {
		shot := dynvalue.DeepClone(first).(*dynvalue.Object)
		id := "M01"
		if i > 0 {
			id = fmt.Sprintf("M01.%d", i)
		}
		shot.Set("id", id)
		shot.Set("start_frame", boundaries[i])
		shot.Set("end_frame_exclusive", boundaries[i+1])
		shot.Set("original", fmt.Sprintf("Инструментальный эпизод %d", i+1))
		if i > 0 {
			previous := "M01"
			if i > 1 {
				previous = fmt.Sprintf("M01.%d", i-1)
			}
			shot.Set("state_from", previous)
		}
		result = append(result, shot)
	}
	result = append(result, shots[1:]...)
	candidate.Set("scenes", &dynvalue.Array{Items: result})
	return candidate
}

// agentCutJSON строит оболочку ответа без зависимости от порядка ключей Go map.
func agentCutJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestAgentSceneCuts принимает разные числа неравных планов и отвергает непригодные окна.
// Проверяется договор ответа, а не воспроизведение старой арифметики каркаса.
func TestAgentSceneCuts(t *testing.T) {
	for _, fps := range []float64{24, 25, 30} {
		for _, count := range []int{2, 3} {
			t.Run(fmt.Sprintf("%g/%d", fps, count), func(t *testing.T) {
				_, before := agentCutDocuments(t, fps)
				original := dynvalue.Stringify(before.object())
				candidate := agentCutAnswer(t, before, fps, count)
				answer := `{"schemaVersion":1,"pass":"scenes","scenes":` + dynvalue.Stringify(candidate) + `}`
				after, err := proposalDocuments(answer, "scenes", before, nil, nil, 30, fps)
				if err != nil {
					t.Fatal(err)
				}
				if len(arrayItems(dynvalue.Get(after.Scenes, "scenes"))) != count+4 {
					t.Fatal("число планов агента заменено")
				}
				if dynvalue.Get(arrayItems(dynvalue.Get(after.Scenes, "scenes"))[0], "end_frame_exclusive") != 3*fps && count == 2 {
					t.Fatal("неравная граница не сохранена")
				}
				if dynvalue.Stringify(before.object()) != original {
					t.Fatal("разбор изменил исходные документы")
				}
			})
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*dynvalue.Object)
	}{
		{"разрыв", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[1].(*dynvalue.Object).Set("start_frame", 91.0)
		}},
		{"наложение", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[1].(*dynvalue.Object).Set("start_frame", 89.0)
		}},
		{"пустое окно", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("end_frame_exclusive", 0.0)
		}},
		{"дробный кадр", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("end_frame_exclusive", 90.5)
		}},
		{"первый кадр", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("start_frame", 1.0)
		}},
		{"последний кадр", func(doc *dynvalue.Object) {
			shots := arrayItems(doc.Value("scenes"))
			shots[len(shots)-1].(*dynvalue.Object).Set("end_frame_exclusive", 902.0)
		}},
		{"чужая часть", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("sequence", "missing")
		}},
		{"выход за часть", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("sequence", "verse")
		}},
		{"дубликат кода", func(doc *dynvalue.Object) { arrayItems(doc.Value("scenes"))[1].(*dynvalue.Object).Set("id", "M01") }},
		{"неверная частота", func(doc *dynvalue.Object) { doc.Set("fps", 25.0) }},
		{"чужой референс", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("references", &dynvalue.Array{Items: []any{"missing"}})
		}},
		{"сломанное наследование", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object).Set("state_from", "M05")
		}},
		{"изменённая часть", func(doc *dynvalue.Object) {
			arrayItems(doc.Value("sequences"))[0].(*dynvalue.Object).Set("direction", "Другая утверждённая постановка")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, before := agentCutDocuments(t, 30)
			candidate := agentCutAnswer(t, before, 30, 2)
			tc.change(candidate)
			initial := dynvalue.Stringify(before.object())
			_, err := proposalDocuments(`{"schemaVersion":1,"pass":"scenes","scenes":`+dynvalue.Stringify(candidate)+`}`, "scenes", before, nil, nil, 30, 30)
			if err == nil {
				t.Fatal("непригодный ответ принят")
			}
			if dynvalue.Stringify(before.object()) != initial {
				t.Fatal("отказ изменил исходный документ")
			}
		})
	}
}

// TestExistingScenarioPreserved проверяет чтение и несвязанное сохранение существующего сценария.
// Ни старый шаг нарезки, ни дополнительные поля не дают повода менять состав и окна.
func TestExistingScenarioPreserved(t *testing.T) {
	project, docs := agentCutDocuments(t, 30)
	doc := docs.Scenes.(*dynvalue.Object)
	doc.Set("extra", agentCutObject("note", "Сохранённая авторская заметка"))
	arrayItems(doc.Value("sequences"))[0].(*dynvalue.Object).Set("max_shot_seconds", 6.0)
	first := arrayItems(doc.Value("scenes"))[0].(*dynvalue.Object)
	first.Set("extra", agentCutObject("note", "Не пересчитывать окно"))
	path := filepath.Join(project, "plan", "scenes.json")
	if err := os.WriteFile(path, scenario.Encode(doc), 0644); err != nil {
		t.Fatal(err)
	}
	snapshot := treeDigest(t, project)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	for range 2 {
		if _, err := w.View(project); err != nil {
			t.Fatal(err)
		}
	}
	if treeDigest(t, project) != snapshot {
		t.Fatal("чтение изменило проект")
	}
	doc.Set("visual_direction", "Уточнён общий свет, монтаж прежний.")
	result, err := scenario.SaveScenes(project, doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"scenes", "sequences", "extra"} {
		if !deepEqual(dynvalue.Get(result, key), doc.Value(key)) {
			t.Fatalf("несвязанное сохранение изменило %s", key)
		}
	}
}

// agentCutObject сохраняет порядок полей синтетических расширений документа.
func agentCutObject(pairs ...any) *dynvalue.Object {
	result := dynvalue.NewObject()
	for i := 0; i < len(pairs); i += 2 {
		result.Set(pairs[i].(string), pairs[i+1])
	}
	return result
}
