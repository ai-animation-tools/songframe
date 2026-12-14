package acceptance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
)

// TestComputeMatchesGolden сверяет итог Compute (отпечатки, состояние и причины) с
// expected-acceptance.json эталонов статуса.
func TestComputeMatchesGolden(t *testing.T) {
	checked := 0
	for _, item := range golden.Load(t, "status") {
		want, err := os.ReadFile(filepath.Join(item.Dir, "expected-acceptance.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		checked++
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			scenes, ok := dynvalue.ReadJSONFile(filepath.Join(path, "plan", "scenes.json"))
			if !ok {
				t.Fatal("эталон есть, а scenes.json не читается")
			}
			result, err := Compute(path, scenes)
			// В результате приёмки только строки, карты и null. Сохраняем все поля,
			// включая неизвестные, чтобы не скрыть расхождение при разборе структуры Go.
			var fields map[string]any
			if parseErr := json.Unmarshal(want, &fields); parseErr != nil {
				t.Fatal(parseErr)
			}
			if key, ok := fields["throws"].(string); ok {
				golden.AssertTypeError(t, key, err)
				if !reflect.DeepEqual(result, Result{}) {
					t.Fatalf("при отказе вернулась часть результата: %+v", result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fields["problem"] != nil {
				problem, ok := fields["problem"].(map[string]any)
				if !ok {
					t.Fatal("в problem ожидается причина с параметрами или null")
				}
				fields["problem"] = golden.Message(t, problem, map[string]string{
					"sceneComparisonFailed.stateChangesInvalid": TextSceneComparisonFailed(scenario.TextStateChangesInvalid("${shot}").Error()),
				})
				want, err = json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
			}
			golden.AssertValue(t, want, result, path)
		})
	}
	if checked == 0 {
		t.Fatal("нет ни одного expected-acceptance.json")
	}
}
