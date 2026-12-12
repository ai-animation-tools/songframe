package scenesave

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptance"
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

// TestScenarioSaveKeepsUnrelatedInheritance проходит обычную оценку и публикацию.
// M11 наследует состояние Миры, но снимает пустой причал, а M12 снова показывает Миру.
func TestScenarioSaveKeepsUnrelatedInheritance(t *testing.T) {
	for _, prior := range []struct {
		name  string
		stale bool
	}{{"действующая приёмка", false}, {"устаревшая приёмка", true}} {
		t.Run(prior.name, func(t *testing.T) {
			project := castCase(t)
			document := readCastDocument(t, project)
			document["entities"] = append(document["entities"].([]any), map[string]any{
				"id": "pier", "kind": "location", "name": "Причал", "images": []any{"locations/pier.png"},
				"initial_state": map[string]any{},
			})
			versionPut(t, project, "source/locations/pier.png", "изображение причала")
			versionPut(t, project, "plan/cast.json", dynvalue.Stringify(castInput(t, document)))
			registry := readScenes(t, project)
			registry["references"].(map[string]any)["pier"] = map[string]any{"name": "Причал", "path": "source/locations/pier.png"}
			list := registry["scenes"].([]any)
			m10, m11, m12 := list[0].(map[string]any), list[1].(map[string]any), list[2].(map[string]any)
			m10["id"], m11["id"], m12["id"] = "M10", "M11", "M12"
			m10["state_changes"] = map[string]any{"after": map[string]any{"mira": map[string]any{"clothes_condition": "влажная куртка"}}}
			m11["action"] = "Пустой причал. Вода качает швартовы."
			m11["references"], m11["state_changes"], m11["state_from"] = []any{"pier"}, map[string]any{}, "M10"
			m11["card"] = map[string]any{"primary_reference": "pier"}
			m12["state_from"] = "M11"
			delete(m12, "derived_from")
			m13 := cloneMap(t, m11)
			m13["id"], m13["start_frame"], m13["end_frame_exclusive"] = "M13", 270, 360
			m13["state_from"], m13["derived_from"] = nil, map[string]any{"shot": "M11"}
			registry["scenes"] = append(list, m13)
			registry["sequences"].([]any)[1].(map[string]any)["end"] = 12
			registry["audio"].(map[string]any)["end_seconds"] = "12"
			sourceManifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "source", "manifest.json"))
			reasonObject(sourceManifest, "track").Set("duration_seconds", 12.0)
			versionPut(t, project, "source/manifest.json", dynvalue.Stringify(sourceManifest))
			versionPut(t, project, "plan/scenes.json", dynvalue.Stringify(castInput(t, registry)))

			// Используем байты видео из синтетики. У производного M13 источник M11, но
			// собственный отпечаток M13 при правке состояния Миры не меняется.
			old := current(t, project, "M11")
			stored := old
			derived := current(t, project, "M13")
			manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "assets", "shots", "M02", "manifest.json"))
			kit := dynvalue.Spread(manifest)
			video := string(readBytes(t, project, "assets/shots/M02/video.mp4"))
			for _, id := range []string{"M10", "M11", "M13"} {
				kit.Set("shot", id)
				if id == "M13" {
					kit.Set("kind", "derived_video")
					kit.Set("generation", castInput(t, map[string]any{
						"source_shot": "M11", "source_scene_sha256": old,
						"source_accepted_video_sha256": dynvalue.GetPath(kit, "accepted_edit", "video", "sha256"),
					}))
				}
				versionPut(t, project, "assets/shots/"+id+"/manifest.json", dynvalue.Stringify(kit))
				versionPut(t, project, "assets/shots/"+id+"/video.mp4", video)
			}
			want := acceptance.Completed
			if prior.stale {
				stored = strings.Repeat("0", 64)
				want = acceptance.Stale
			}
			accepted := map[string]string{"M10": current(t, project, "M10"), "M11": stored, "M13": derived}
			if err := writeAcceptedFingerprints(project, []string{"M10", "M11", "M13"}, accepted, nil); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"M11", "M13"} {
				if got := acceptanceOf(t, project).Accepted[id]; got != want {
					t.Fatalf("до правки %s = %q, ожидается %q", id, got, want)
				}
			}
			const folder = "batches/M11-attempt-01"
			versionPut(t, project, "plan/"+folder+"/workflow.json", dynvalue.Stringify(castInput(t, map[string]any{
				"shot": "M11", "stage": "prompt_review", "scene_sha256": stored, "keyframes": []any{},
			})))
			receipt := readBytes(t, project, "assets/shots/M13/manifest.json")

			m10["state_changes"].(map[string]any)["after"].(map[string]any)["mira"] = map[string]any{"clothes_condition": "сухая куртка"}
			draft := castInput(t, registry)
			saver := versionSaver(t)
			before := treeFiles(t, project)
			impact, err := saver.SaveImpact(project, draft)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, shot := range impact.Shots {
				ids = append(ids, shot.ID)
			}
			if !slices.Equal(ids, []string{"M10", "M12"}) {
				t.Errorf("оценка показала %v, ожидаются M10 и M12", ids)
			}
			assertPublicationTree(t, project, before)
			if !prior.stale {
				// Даже при автоматическом переносе позднее появление схемы отменяет оценку.
				versionPut(t, project, "plan/schemes.json", `{"schema_version":1,"schemes":[]}`)
				before = treeFiles(t, project)
				_, err = saver.SaveScenesKeeping(project, draft, nil, impact.ProductionVersion)
				assertVersionRefused(t, project, before, err)
				impact, err = saver.SaveImpact(project, draft)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := saver.SaveScenesKeeping(project, draft, nil, impact.ProductionVersion); err != nil {
				t.Fatal(err)
			}
			now := current(t, project, "M11")
			if now == old {
				t.Fatal("старый и новый отпечатки M11 совпали")
			}
			if !prior.stale {
				stored = now
			}
			if got := acceptedFingerprints(project)["M11"]; got != stored {
				t.Error("сохранённый отпечаток M11 не соответствует ожидаемой приёмке")
			}
			if got := packageFingerprint(t, project, folder); got != stored {
				t.Error("отпечаток попытки M11 не соответствует её актуальности")
			}
			result := acceptanceOf(t, project)
			for _, id := range []string{"M11", "M13"} {
				if got := result.Accepted[id]; got != want {
					t.Errorf("после записи %s = %q, ожидается %q", id, got, want)
				}
			}
			if result.Accepted["M10"] != acceptance.Stale {
				t.Error("изменённый M10 остался принятым без выбора пользователя")
			}
			if result.Fingerprints["M13"] != derived || string(readBytes(t, project, "assets/shots/M13/manifest.json")) != string(receipt) {
				t.Error("при переносе источника изменились постановка или квитанция M13")
			}
			if review := sourceReview(t, project, "M13"); prior.stale && review != nil ||
				!prior.stale && (review == nil || review.Value("source_scene_sha256") != now) {
				t.Error("подтверждение материала M13 не соответствует актуальности M11")
			}
		})
	}
}

// TestScenarioSaveInheritanceUsesProductionInputs сохраняет предупреждение при участии сущности
// в постановке, при изменении источника видимого значения и при неоднозначной непрерывности.
func TestScenarioSaveInheritanceUsesProductionInputs(t *testing.T) {
	for _, name := range []string{"вне плана", "references", "state_changes", "место", "герой",
		"мир с другим кодом", "схема", "источник значения", "явное продолжение", "имя в действии", "производный"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			before := reasonRegistry(t)
			shot := reasonObject(before, "scenes", "1")
			kind := "prop"
			switch name {
			case "references":
				shot.Set("references", &dynvalue.Array{Items: []any{"lamp"}})
			case "state_changes":
				shot.Set("state_changes", castInput(t, map[string]any{"before": map[string]any{"lamp": map[string]any{"position": "на перилах"}}}))
			case "место":
				kind = "location"
				reasonObject(shot, "viewpoint").Set("location", "lamp")
			case "герой":
				reasonObject(shot, "viewpoint").Set("subjects", &dynvalue.Array{Items: []any{castInput(t, map[string]any{"entity": "lamp"})}})
			case "мир с другим кодом":
				kind = "world"
			case "схема":
				versionPut(t, root, "plan/schemes.json", `{"schema_version":1,"schemes":[{"id":"hall","title":"Зал","location":"hall","objects":[{"id":"lamp","name":"Фонарь","entity":"lamp","shape":{"type":"point","at":[1,2]}}]}]}`)
			case "явное продолжение":
				shot.Set("continuity", "Продолжить движение из M01.")
			case "имя в действии":
				shot.Set("action", "Виден фонарь на перилах.")
			case "производный":
				shot.Set("derived_from", castInput(t, map[string]any{"shot": "M01"}))
				shot.Set("state_from", nil)
			}
			versionPut(t, root, "plan/cast.json", `{"entities":[{"id":"lamp","kind":"`+kind+`","name":"Фонарь","initial_state":{}},{"id":"hall","kind":"location","initial_state":{"door":"открыта"}}]}`)
			after := dynvalue.DeepClone(before)
			reasonObject(after, "scenes", "0", "state_changes", "after", "lamp").Set("mode", "включена")
			if name == "источник значения" {
				// Значение двери не меняется, но в stateSources агент увидит M01.after вместо cast.
				reasonObject(after, "scenes", "0", "state_changes", "after").Set("hall", castInput(t, map[string]any{"door": "открыта"}))
			}
			shots, _, _, err := affectedShots(root, before, after)
			if err != nil {
				t.Fatal(err)
			}
			if len(shots) != 2 {
				t.Fatalf("ожидаются изменения отпечатков планов или материала, получено %+v", shots)
			}
			visible := slices.ContainsFunc(related(shots), func(shot affected) bool { return shot.id == "M02" })
			if visible != (name != "вне плана") {
				t.Errorf("видимость M02 = %t, оценка: %+v", visible, shots)
			}
		})
	}
}
