package lintregistry

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
)

// Значения заданы в кастинге или на разных кадрах плана-источника.
// Подписи свойств читаем из входного словаря, как данные самого проекта.
const (
	sitting    = "сидит"
	standing   = "стоит"
	facingDoor = "смотрит на дверь"
)

// continuationProject готовит одну и ту же смену места с начальным состоянием
// Миры или без него. Словарь читается до нормализации кастинга приложением.
func continuationProject(t *testing.T, initial map[string]any) (root, posture, facing string) {
	t.Helper()
	root = diagnosticProject(t, "stale-state")
	cast := diagnosticObject(t, root, "plan/cast.json")
	for _, raw := range cast["entities"].([]any) {
		entity := raw.(map[string]any)
		entity["initial_state"] = map[string]any{}
		if entity["id"] == "mira" && initial != nil {
			entity["initial_state"] = initial
		}
	}
	diagnosticWrite(t, root, "plan/cast.json", cast)
	labels := map[string]string{}
	for _, raw := range cast["properties"].(map[string]any)["character"].([]any) {
		field := raw.(map[string]any)
		labels[field["key"].(string)] = field["label"].(string)
	}
	return root, labels["posture"], labels["facing"]
}

// continuation описывает ожидаемые данные по входу. M01 на причале сменяется
// гаражом, источник значения — кастинг либо один из кадров M01.
func continuation(first string, cast bool, values []string, more ...string) staleText {
	return staleText{entity: "Мира", shot: first, here: "«Гараж»", origin: "M01", there: "«Причал»", fromCast: cast, values: values, more: append([]string{}, more...)}
}

// checkContinuations отдельно сверяет расчёт и то, что попадёт в отчёт.
// В сообщении важны подписи со значениями и точный перечень следующих планов.
func checkContinuations(t *testing.T, root string, want ...staleText) {
	t.Helper()
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := staleWarnings(root)
	report := &Report{}
	lintStaleState(root, report)
	if after, readErr := golden.TreeDigest(root); readErr != nil || after != before {
		t.Fatalf("проверка изменила проект: %v", readErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("группы свойств: %+v, %v, ожидались %+v", got, err, want)
	}
	if len(report.Errors) != 0 || len(report.Warnings) != len(want) {
		t.Fatalf("состав отчёта: %+v", report)
	}
	shotID := regexp.MustCompile(`M[0-9]+(?:\.[0-9]+)?`)
	for i, expected := range want {
		entry := report.Warnings[i]
		description := textStaleDescription(expected)
		more, ok := strings.CutPrefix(entry.message, description)
		if entry.level != "warning" || entry.file != "plan/scenes.json" || entry.where != expected.shot+" · "+expected.entity || !ok {
			t.Fatalf("предупреждение %d: %+v, ожидалось описание %q", i, entry, description)
		}
		for _, value := range append([]string{expected.entity, expected.shot, expected.here, expected.origin, expected.there}, expected.values...) {
			if !strings.Contains(description, value) {
				t.Fatalf("нет %q в описании: %s", value, description)
			}
		}
		// В продолжении сравниваем только коды планов, включая порядок и повторы.
		ids := shotID.FindAllString(more, -1)
		if !slices.Equal(ids, expected.more) || len(expected.more) == 0 && more != "" {
			t.Fatalf("продолжение %q, ожидались планы %v", more, expected.more)
		}
	}
}

// TestStalePropertyContinuations различает первый и последний кадры исправления
// и ответвление от M02, куда правка M03 вообще не попадает.
func TestStalePropertyContinuations(t *testing.T) {
	for _, mode := range []string{"unchanged", "before", "after", "both", "branch"} {
		t.Run(mode, func(t *testing.T) {
			root, posture, facing := continuationProject(t, map[string]any{"posture": sitting, "facing": facingDoor})
			scenes := diagnosticObject(t, root, "plan/scenes.json")
			plans := []any{}
			for i, id := range []string{"M01", "M02", "M03", "M04"} {
				location := "garage"
				var from any
				if i == 0 {
					location = "pier"
				} else {
					from = []string{"M01", "M02", "M03"}[i-1]
				}
				plan := map[string]any{"id": id, "references": []any{"mira", location}, "state_from": from, "state_changes": map[string]any{}}
				if id == "M03" && mode != "unchanged" {
					phase := "before"
					if mode == "after" {
						phase = "after"
					}
					changes := map[string]any{"posture": standing}
					if mode == "both" {
						changes["facing"] = "смотрит на окно"
					}
					plan["state_changes"] = map[string]any{phase: map[string]any{"mira": changes}}
				}
				if id == "M04" && mode == "branch" {
					plan["state_from"] = "M02"
				}
				plans = append(plans, plan)
			}
			scenes["scenes"] = plans
			diagnosticWrite(t, root, "plan/scenes.json", scenes)
			pose := "«" + posture + "» — «" + sitting + "»"
			gaze := "«" + facing + "» — «" + facingDoor + "»"
			switch mode {
			case "unchanged":
				checkContinuations(t, root, continuation("M02", true, []string{pose, gaze}, "M03", "M04"))
			case "both":
				checkContinuations(t, root, continuation("M02", true, []string{pose, gaze}))
			default:
				remaining := map[string][]string{"before": {}, "after": {"M03"}, "branch": {"M04"}}
				checkContinuations(t, root, continuation("M02", true, []string{pose}, remaining[mode]...), continuation("M02", true, []string{gaze}, "M03", "M04"))
			}
		})
	}
}

// TestStaleDifferentValuesSameSource не смешивает две ветви, которые взяли разные значения
// одного свойства с первого и последнего кадров одного плана-источника.
func TestStaleDifferentValuesSameSource(t *testing.T) {
	root, posture, _ := continuationProject(t, nil)
	scenes := diagnosticObject(t, root, "plan/scenes.json")
	scenes["scenes"] = []any{
		map[string]any{"id": "M01", "references": []any{"mira", "pier"}, "state_from": nil, "state_changes": map[string]any{"before": map[string]any{"mira": map[string]any{"posture": sitting}}, "after": map[string]any{"mira": map[string]any{"posture": standing}}}},
		map[string]any{"id": "M02", "references": []any{"mira", "garage"}, "state_from": map[string]any{"scene": "M01", "phase": "before"}, "state_changes": map[string]any{}},
		map[string]any{"id": "M03", "references": []any{"mira", "garage"}, "state_from": map[string]any{"scene": "M01", "phase": "after"}, "state_changes": map[string]any{}},
		map[string]any{"id": "M04", "references": []any{"mira", "garage"}, "state_from": "M02", "state_changes": map[string]any{}},
	}
	diagnosticWrite(t, root, "plan/scenes.json", scenes)
	checkContinuations(t, root,
		continuation("M02", false, []string{"«" + posture + "» — «" + sitting + "»"}, "M04"),
		continuation("M03", false, []string{"«" + posture + "» — «" + standing + "»"}))
}
