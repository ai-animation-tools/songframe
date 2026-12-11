package lintregistry

import (
	"strings"
	"testing"

	"songframe/internal/golden"
)

// TestStalePropertyContinuations различает первый и последний кадры исправления и ветви
// наследования: общий текст не должен приписывать исправленную позу планам со старым взглядом.
func TestStalePropertyContinuations(t *testing.T) {
	for _, mode := range []string{"unchanged", "before", "after", "both", "branch"} {
		t.Run(mode, func(t *testing.T) {
			root := diagnosticProject(t, "stale-state")
			cast := diagnosticObject(t, root, "plan/cast.json")
			for _, raw := range cast["entities"].([]any) {
				entity := raw.(map[string]any)
				entity["initial_state"] = map[string]any{}
				if entity["id"] == "mira" {
					entity["initial_state"] = map[string]any{"posture": "сидит", "facing": "смотрит на дверь"}
				}
			}
			diagnosticWrite(t, root, "plan/cast.json", cast)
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
					changes := map[string]any{"posture": "стоит"}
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
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			lintStaleState(root, report)
			after, err := golden.TreeDigest(root)
			if err != nil || after != before || len(report.Errors) != 0 {
				t.Fatalf("проверка изменила проект или получила ошибку: %+v", report)
			}
			wantCount := 2
			if mode == "unchanged" || mode == "both" {
				wantCount = 1
			}
			if len(report.Warnings) != wantCount {
				t.Fatalf("предупреждения: %+v", report.Warnings)
			}
			for _, warning := range report.Warnings {
				if warning.where != "M02 · Мира" {
					t.Fatalf("неверный первый план: %+v", warning)
				}
				_, more, _ := strings.Cut(warning.message, "Это же значение дальше получают: ")
				want := "M03, M04."
				if mode == "both" {
					want = ""
				} else if strings.Contains(warning.message, "«Поза»") {
					switch mode {
					case "before":
						want = ""
					case "after":
						want = "M03."
					case "branch":
						want = "M04."
					}
				}
				if more != want {
					t.Fatalf("чужое продолжение: %s; ожидалось %q", warning.message, want)
				}
			}
		})
	}
}

// TestStaleDifferentValuesSameSource не смешивает две ветви, которые взяли разные значения
// одного свойства с первого и последнего кадров одного плана-источника.
func TestStaleDifferentValuesSameSource(t *testing.T) {
	root := diagnosticProject(t, "stale-state")
	cast := diagnosticObject(t, root, "plan/cast.json")
	for _, raw := range cast["entities"].([]any) {
		raw.(map[string]any)["initial_state"] = map[string]any{}
	}
	diagnosticWrite(t, root, "plan/cast.json", cast)
	scenes := diagnosticObject(t, root, "plan/scenes.json")
	scenes["scenes"] = []any{
		map[string]any{"id": "M01", "references": []any{"mira", "pier"}, "state_from": nil, "state_changes": map[string]any{"before": map[string]any{"mira": map[string]any{"posture": "сидит"}}, "after": map[string]any{"mira": map[string]any{"posture": "стоит"}}}},
		map[string]any{"id": "M02", "references": []any{"mira", "garage"}, "state_from": map[string]any{"scene": "M01", "phase": "before"}, "state_changes": map[string]any{}},
		map[string]any{"id": "M03", "references": []any{"mira", "garage"}, "state_from": map[string]any{"scene": "M01", "phase": "after"}, "state_changes": map[string]any{}},
		map[string]any{"id": "M04", "references": []any{"mira", "garage"}, "state_from": "M02", "state_changes": map[string]any{}},
	}
	diagnosticWrite(t, root, "plan/scenes.json", scenes)
	report := &Report{}
	lintStaleState(root, report)
	if len(report.Errors) != 0 || len(report.Warnings) != 2 {
		t.Fatalf("ветви слиты: %+v", report)
	}
	first, second := report.Warnings[0], report.Warnings[1]
	if first.where != "M02 · Мира" || !strings.Contains(first.message, "«сидит»") || !strings.HasSuffix(first.message, "Это же значение дальше получают: M04.") {
		t.Fatalf("первая ветвь: %+v", first)
	}
	if second.where != "M03 · Мира" || !strings.Contains(second.message, "«стоит»") || strings.Contains(second.message, "дальше получают") {
		t.Fatalf("вторая ветвь: %+v", second)
	}
}
