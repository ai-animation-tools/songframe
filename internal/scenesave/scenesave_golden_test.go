package scenesave

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// TestSaveMatchesGolden проверяет оценку, проверку черновика и запись на отдельных
// копиях. Сбой чтения производства при оценке не должен скрывать результат валидации
// или прямого вызова сохранения с версией того же входа.
func TestSaveMatchesGolden(t *testing.T) {
	messages := map[string]string{
		"shotUnknownReference":        scenario.TextShotUnknownReference("${shot}", "${reference}"),
		"shotPrimaryReferenceMissing": scenario.TextShotPrimaryReferenceMissing("${shot}"),
		"statePropertyInvalid":        scenario.StatePropertyInvalid("${shot}", "${entity}", "${property}").Error(),
		"shotCameraMissing":           scenario.TextShotCameraMissing("${shot}"),
		"derivedSelfReference":        scenario.TextDerivedSelfReference("${shot}"),
		"invalidSaveMode":             textInvalidSaveMode,
		"productionStatusCorrupt":     textStatusCorrupt("${path}"),
	}
	for _, item := range golden.Load(t, "scenario-scenes") {
		t.Run(item.Name, func(t *testing.T) {
			input, err := dynvalue.Parse(item.Read(t, "scenes-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			wantImpact := golden.ExpandMessages(t, item.Read(t, "expected-impact.json"), "shots", "reason", impactMessages())
			// Список затронутых планов известен ещё до чтения комплектов. Проверяем его
			// отдельно, чтобы ошибка производства не скрыла неверную причину или порядок.
			t.Run("reasons", func(t *testing.T) {
				project := item.ReadOnlyProject(t)
				draft := impactDraft(project, dynvalue.DeepClone(input))
				shots, _, _, err := affectedShots(project, readRegistry(project), draft)
				if err != nil {
					t.Fatal(err)
				}
				var impact Impact
				if err := json.Unmarshal(wantImpact, &impact); err != nil {
					t.Fatal(err)
				}
				want := make([]affected, len(impact.Shots))
				for i, shot := range impact.Shots {
					want[i] = affected{id: shot.ID, reason: shot.Reason}
				}
				if got := related(shots); !slices.Equal(got, want) {
					t.Fatalf("причины изменений: получено %v, ожидалось %v", got, want)
				}
			})
			t.Run("impact", func(t *testing.T) {
				project := item.ReadOnlyProject(t)
				impact, err := SaveImpact(project, dynvalue.DeepClone(input))
				if err != nil {
					t.Fatal(err)
				}
				golden.AssertValue(t, wantImpact, impact, project)
			})
			t.Run("validate", func(t *testing.T) {
				project := item.ReadOnlyProject(t)
				var want golden.Problems
				if err := json.Unmarshal(item.Read(t, "expected-validate.json"), &want); err != nil {
					t.Fatal(err)
				}
				problems, err := scenario.ValidateProjectScenes(project, dynvalue.DeepClone(input))
				if err != nil {
					t.Fatal(err)
				}
				want.Assert(t, messages, problems, project)
			})
			t.Run("save", func(t *testing.T) {
				project := item.CopyProject(t)
				saver := Saver{Journal: scenarioapply.NewStore(t.TempDir())}
				var spec struct {
					Mode string   `json:"mode"`
					Keep []string `json:"keep"`
				}
				if err := json.Unmarshal(item.Read(t, "case.json"), &spec); err != nil {
					t.Fatal(err)
				}
				// Режим selective — выбор по плану (SaveScenesKeeping): принятыми остаются планы keep.
				save := func(data any) (*dynvalue.Object, error) {
					version := testSaveVersion(t, project, data, "scenario")
					if spec.Mode == "selective" {
						return saver.SaveScenesKeeping(project, data, spec.Keep, version)
					}
					return saver.SaveScenesWithMode(project, data, spec.Mode, version)
				}

				want := item.WriteExpectation(t)
				// В отказе записи путь к статусу выводится с разделителем текущей ОС.
				for _, problem := range want.Error {
					if path, ok := problem["path"].(string); ok {
						problem["path"] = filepath.FromSlash(path)
					}
				}
				item.AssertWrite(t, project, want, messages, input, save)
				if saver.Journal.Pending(project) {
					t.Fatal("остался незавершённый журнал сохранения")
				}
			})
		})
	}
}
