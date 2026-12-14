package scenesave

import (
	"bytes"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
)

// TestSavePartsDraft проверяет один документ при прямой записи и при публикации с версией.
// У пустого названия и числа вместо названия разные последствия независимо от текста отказа.
func TestSavePartsDraft(t *testing.T) {
	const file = "plan/scenes.json"
	const draft = `{"schema_version":1,"fps":30,"logline":"Свет",
		"sequences":[{"id":"one","title":"Вход","direction":"Темнеет","start":0,"end":2,"entities":[]}],
		"scenes":[]}`
	for _, tc := range []struct {
		name, field        string
		value              any
		save, agent, clean bool
	}{
		{"готовые части", "logline", "Вечер", true, true, true},
		{"нет названия", "title", "", true, false, false},
		{"первый кадр пропущен", "start", 0.04, true, false, false},
		{"нет частей", "sequences", &dynvalue.Array{Items: []any{}}, true, false, false},
		{"нет списка планов", "scenes", nil, false, true, false},
		{"другая версия", "schema_version", 2.0, false, false, false},
		{"другая частота", "fps", 25.0, false, true, false},
		{"неверный логлайн", "logline", 42.0, false, false, false},
		{"неверный тип названия", "title", 42.0, false, false, false},
	} {
		for _, mode := range []string{"direct", ModeProduction} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				project := t.TempDir()
				versionPut(t, project, "plan/project.json", `{"fps":30}`)
				versionPut(t, project, file, draft)
				before := golden.TreeFiles(t, project)
				input, err := dynvalue.Parse(before[file])
				if err != nil {
					t.Fatal(err)
				}
				doc := input.(*dynvalue.Object)
				switch tc.field {
				case "title", "start":
					parts, _ := dynvalue.AsArray(doc.Value("sequences"))
					parts[0].(*dynvalue.Object).Set(tc.field, tc.value)
				default:
					doc.Set(tc.field, tc.value)
				}
				want := scenario.Encode(doc)
				problems, err := scenario.ValidateProjectScenes(project, doc)
				if err != nil || (len(problems) == 0) != tc.clean {
					t.Fatalf("проверка редактора: %v, %v", problems, err)
				}
				// Первый проход получает только части, без частоты и списка планов реестра.
				_, err = scenario.NormalizeTreatment(scenario.TreatmentOf(doc), 2.0, 30)
				if (err == nil) != tc.agent {
					t.Fatalf("приём частей агента: %v", err)
				}
				assertPublicationTree(t, project, before)

				var saved *dynvalue.Object
				if mode == "direct" {
					saved, err = scenario.SaveScenes(project, doc)
				} else {
					saver := versionSaver(t)
					impact, impactErr := saver.SaveImpact(project, doc)
					if impactErr != nil || impact.ProductionVersion == "" {
						t.Fatalf("оценка сохранения: %v", impactErr)
					}
					assertPublicationTree(t, project, before)
					previous := beforeSavePublish
					t.Cleanup(func() { beforeSavePublish = previous })
					beforeSavePublish = func(string) error {
						if !tc.save {
							t.Error("отклонённый черновик дошёл до публикации")
						}
						return nil
					}
					saved, err = saver.SaveScenesWithMode(project, doc, ModeProduction, impact.ProductionVersion)
				}
				if !tc.save {
					assertPublicationTree(t, project, before)
					if err == nil || saved != nil {
						t.Fatal("ожидался отказ без результата")
					}
					return
				}
				if err != nil || saved == nil || !bytes.Equal(scenario.Encode(saved), want) {
					t.Fatalf("не удалось сохранить заданные части: %v", err)
				}
				after := golden.TreeFiles(t, project)
				golden.AssertFiles(t, map[string]string{file: "changed"}, golden.Changes(before, after))
				if !bytes.Equal(after[file], want) {
					t.Fatal("файл отличается от введённого черновика")
				}
			})
		}
	}
}
