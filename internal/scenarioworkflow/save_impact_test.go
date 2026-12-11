package scenarioworkflow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenesave"
)

// TestProposalComparisonIncludesSaveImpact сверяет предложение с владельцем оценки сохранения.
// Сами объекты зависимых планов не меняются: их всё равно нужно показывать вне выбранного списка.
func TestProposalComparisonIncludesSaveImpact(t *testing.T) {
	for _, kind := range []string{"общие правила", "направление части", "источник", "без правки", "некорректная основа", "невычислимая основа"} {
		t.Run(kind, func(t *testing.T) {
			project := sampleProject(t)
			saved, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
			if !ok {
				t.Fatal("нет сценария")
			}
			// У последнего плана источник первый; состояние не наследуется от него.
			list := arrayItems(dynvalue.Get(saved, "scenes"))
			source, _ := dynvalue.AsObject(list[0])
			dependent, _ := dynvalue.AsObject(list[len(list)-1])
			sourceID := dynvalue.ToString(source.Value("id"))
			dependentID := dynvalue.ToString(dependent.Value("id"))
			link := dynvalue.NewObject()
			link.Set("shot", sourceID)
			dependent.Set("derived_from", link)
			dependent.Set("state_from", nil)
			dependent.Set("state_changes", dynvalue.NewObject())
			if err := os.WriteFile(filepath.Join(project, "plan", "scenes.json"), jsonBytes(saved), 0o600); err != nil {
				t.Fatal(err)
			}
			before := Documents{Cast: cast.Read(project).Value, Scenes: saved}
			after := Documents{Cast: before.Cast, Scenes: dynvalue.DeepClone(saved)}
			candidate, _ := dynvalue.AsObject(after.Scenes)
			switch kind {
			case "общие правила":
				candidate.Set("visual_direction", "Тени от бумажных деревьев.")
			case "направление части":
				sequence := dynvalue.Get(source, "sequence")
				for _, raw := range arrayItems(candidate.Value("sequences")) {
					part, _ := dynvalue.AsObject(raw)
					if dynvalue.StrictEqual(part.Value("id"), sequence) {
						part.Set("direction", "Свет постепенно гаснет.")
					}
				}
			case "источник":
				edited, _ := dynvalue.AsObject(arrayItems(candidate.Value("scenes"))[0])
				edited.Set("action", "Останавливается у светлого проёма.")
			case "невычислимая основа":
				before.Scenes = dynvalue.DeepClone(saved)
				invalid, _ := dynvalue.AsObject(arrayItems(dynvalue.Get(before.Scenes, "scenes"))[0])
				invalid.Set("state_from", sourceID)
			case "некорректная основа":
				before.Scenes = nil
			}
			ids, err := changedSceneIds(before, after)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "источник" && !slices.Equal(ids, []string{sourceID, dependentID}) {
				t.Fatalf("зависимость скрыта: %v", ids)
			}
			if kind == "без правки" && len(ids) != 0 {
				t.Fatalf("ложные изменения: %v", ids)
			}
			if (kind == "общие правила" || kind == "некорректная основа" || kind == "невычислимая основа") && len(ids) != len(list) {
				t.Fatalf("пропущены планы: %v", ids)
			}
			if kind != "некорректная основа" && kind != "невычислимая основа" {
				impact, err := scenesave.SaveImpact(project, after.Scenes)
				if err != nil {
					t.Fatal(err)
				}
				expected := []string{}
				for _, shot := range impact.Shots {
					expected = append(expected, shot.ID)
				}
				if !slices.Equal(ids, expected) {
					t.Fatalf("сравнение %v, оценка сохранения %v", ids, expected)
				}
			}
		})
	}
}
