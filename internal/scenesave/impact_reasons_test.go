package scenesave

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// Синтетический сценарий с явной ссылкой на состояние соседнего плана и двумя направлениями частей.
const reasonScenes = `{
	"schema_version":1,
	"fps":30,
	"audio":{"path":"source/song.mp3","end_seconds":"2"},
	"references":{},
	"visual_direction":"мягкий свет",
	"sequences":[{"id":"intro","title":"Вступление","direction":"широкий кадр"},{"id":"verse","title":"Куплет","direction":"средний кадр"}],
	"scenes":[
		{"id":"M01","sequence":"intro","start_frame":0,"end_frame_exclusive":30,"references":[],"state_from":null,"continuity":"",
		 "state_changes":{"after":{"lamp":{"mode":"погашена"}}}},
		{"id":"M02","sequence":"verse","start_frame":30,"end_frame_exclusive":60,"references":[],"state_from":"M01","continuity":"",
		 "viewpoint":{"location":"hall","side":"east"},"camera":"плавно","state_changes":{}}
	]
}`

func reasonRegistry(t *testing.T) *dynvalue.Object {
	t.Helper()
	value, err := dynvalue.Parse([]byte(reasonScenes))
	if err != nil {
		t.Fatal(err)
	}
	return value.(*dynvalue.Object)
}

// TestSceneSaveImpactMaskedInheritance отличает видимое наследование от совпавших и перекрытых значений.
func TestSceneSaveImpactMaskedInheritance(t *testing.T) {
	tests := []struct{ name, source, value, mask, want string }{
		{"другая ссылка с теми же значениями", "M03", "погашена", "", "изменена постановка плана, изменена ссылка на состояние"},
		{"обе версии перекрывают наследование", "M01", "включена", `"mode":"прикрыта",`, "изменена постановка плана"},
		{"своя правка и видимое наследование", "M01", "включена", "", "изменена постановка плана, изменилось состояние, унаследованное от M01"},
	}
	parse := func(t *testing.T, source, mode, mask, label string) *dynvalue.Object {
		t.Helper()
		raw := `{"scenes":[
			{"id":"M01","state_from":null,"state_changes":{"after":{"lamp":{"mode":"` + mode + `"}}}},
			{"id":"M03","state_from":null,"state_changes":{"after":{"lamp":{"mode":"погашена"}}}},
			{"id":"M02","state_from":"` + source + `","state_changes":{"before":{"lamp":{` + mask + `"label":"` + label + `"}}}}
		]}`
		data, err := dynvalue.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return data.(*dynvalue.Object)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := parse(t, "M01", "погашена", tt.mask, "бумага")
			after := parse(t, tt.source, tt.value, tt.mask, "металл")
			reason, err := testReasonOf(t.TempDir(), before, after, "M02")
			if err != nil || reason != tt.want {
				t.Fatalf("причина M02 = %q, ошибка = %v, ожидается %q", reason, err, tt.want)
			}
		})
	}
}

func reasonObject(value any, path ...string) *dynvalue.Object {
	return dynvalue.GetPath(value, path...).(*dynvalue.Object)
}

// TestSceneSaveImpactIndependentReasons проверяет видимый ответ владельца оценки, включая чтение без записи.
func TestSceneSaveImpactIndependentReasons(t *testing.T) {
	tests := []struct {
		name string
		edit func(draft, shot, source, part *dynvalue.Object)
		want string
	}{
		{"только точка", func(_, shot, _, _ *dynvalue.Object) {
			reasonObject(shot, "viewpoint").Set("side", "west")
		}, "изменена только точка съёмки"},
		{"точка и границы", func(_, shot, _, _ *dynvalue.Object) {
			reasonObject(shot, "viewpoint").Set("side", "west")
			shot.Set("end_frame_exclusive", 61.0)
		}, "изменена точка съёмки, сдвинуты границы плана"},
		{"границы без точки", func(_, shot, _, _ *dynvalue.Object) {
			shot.Set("end_frame_exclusive", 61.0)
		}, "сдвинуты границы плана"},
		{"точка и другое поле постановки", func(_, shot, _, _ *dynvalue.Object) {
			reasonObject(shot, "viewpoint").Set("side", "west")
			shot.Set("camera", "неподвижно")
		}, "изменена постановка плана"},
		{"точка и все внешние причины", func(draft, shot, source, part *dynvalue.Object) {
			reasonObject(shot, "viewpoint").Set("side", "west")
			shot.Set("end_frame_exclusive", 61.0)
			reasonObject(source, "state_changes", "after", "lamp").Set("mode", "включена")
			draft.Set("visual_direction", "жёсткий свет")
			part.Set("direction", "крупный кадр")
		}, "изменена точка съёмки, сдвинуты границы плана, изменилось состояние, унаследованное от M01, изменены общие визуальные правила, изменено направление части"},
		{"своя постановка и независимое наследование", func(_, shot, source, _ *dynvalue.Object) {
			shot.Set("camera", "неподвижно")
			reasonObject(source, "state_changes", "after", "lamp").Set("mode", "включена")
		}, "изменена постановка плана, изменилось состояние, унаследованное от M01"},
		{"своё состояние", func(_, shot, _, _ *dynvalue.Object) {
			changes := dynvalue.NewObject()
			after := dynvalue.NewObject()
			lamp := dynvalue.NewObject()
			lamp.Set("mode", "включена")
			after.Set("lamp", lamp)
			changes.Set("after", after)
			shot.Set("state_changes", changes)
		}, "изменена постановка плана"},
		{"правка направления чужой части", func(draft, _, _, _ *dynvalue.Object) {
			reasonObject(draft, "sequences", "0").Set("direction", "крупный кадр")
		}, ""},
		{"одни общие правила", func(draft, _, _, _ *dynvalue.Object) {
			draft.Set("visual_direction", "жёсткий свет")
		}, "изменены общие правила или направление части"},
		{"смена порядка ключей внутри точки", func(_, shot, _, _ *dynvalue.Object) {
			view := reasonObject(shot, "viewpoint")
			location := view.Value("location")
			view.Delete("location")
			view.Set("location", location)
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			plan := filepath.Join(root, "plan")
			if err := os.Mkdir(plan, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(plan, "scenes.json"), []byte(reasonScenes), 0o644); err != nil {
				t.Fatal(err)
			}
			draft := reasonRegistry(t)
			tt.edit(draft, reasonObject(draft, "scenes", "1"), reasonObject(draft, "scenes", "0"), reasonObject(draft, "sequences", "1"))
			before := treeFiles(t, root)
			result, err := (Saver{}).SaveImpact(root, draft)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			for _, shot := range result.Shots {
				if shot.ID == "M02" {
					got = shot.Reason
				}
			}
			if got != tt.want {
				t.Fatalf("причина M02 = %q, ожидается %q", got, tt.want)
			}
			if !reflect.DeepEqual(before, treeFiles(t, root)) {
				t.Fatal("оценка последствий изменила проект")
			}
		})
	}
}

// TestSceneSaveImpactFingerprintParity сверяет отпечатки с независимым владельцем CLI на тех же синтетических входах.
func TestSceneSaveImpactFingerprintParity(t *testing.T) {
	snapshot, err := scenario.SnapshotSceneFingerprints(reasonRegistry(t), dynvalue.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	tool, err := sceneregistry.SceneFingerprints(golden.ParseValue(t, reasonScenes), toolrt.NewDict())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"M01", "M02"} {
		if !dynvalue.StrictEqual(snapshot.Fingerprints.Value(id), tool.Value(id)) {
			t.Fatalf("разные отпечатки сценария и инструмента у %s", id)
		}
	}
}
