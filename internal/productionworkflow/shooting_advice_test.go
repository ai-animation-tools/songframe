package productionworkflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// В карточку попадают только варианты задания, без произвольного вывода агента.
func TestShootingAdviceSchema(t *testing.T) {
	options := []ShootingOption{{ID: "a"}, {ID: "b"}, {ID: "c", Unavailable: "Нет входа"}}
	const good = `{"schemaVersion":1,"optionId":"a","reason":"Стык","warning":"Риск","alternative":{"optionId":"b","reason":"Поворот"}}`
	for _, word := range []string{"Стык", "Риск", "Поворот"} {
		if parseShootingAdvice(strings.Replace(good, word, strings.Repeat("я", 600), 1), options) == nil {
			t.Fatal("Отклонены 600 знаков", word)
		}
		if parseShootingAdvice(strings.Replace(good, word, strings.Repeat("я", 601), 1), options) != nil {
			t.Fatal("Принято больше 600 знаков", word)
		}
	}
	for _, raw := range []string{
		"Проза " + good, good + " пояснение", good + good,
		strings.Replace(good, `"a"`, `"unknown"`, 1),
		strings.Replace(good, `"b"`, `"c"`, 1),
		strings.Replace(good, `"b"`, `"a"`, 1),
		strings.Replace(good, `"a"`, `null`, 1),
		strings.Replace(good, `"warning":"Риск",`, "", 1),
		strings.Replace(good, `"reason"`, `"extra":1,"reason"`, 1),
		strings.Replace(good, `"Стык"`, `" "`, 1),
		strings.Replace(good, `"Поворот"`, `"Поворот","extra":1`, 1),
	} {
		if parseShootingAdvice(raw, options) != nil {
			t.Fatalf("Принят неверный ответ %s", raw)
		}
	}
	if r := parseShootingAdvice(`{"schemaVersion":1,"optionId":null,"reason":"Нужна запись движения.","warning":null,"alternative":null}`, options); r == nil || r.OptionID != nil {
		t.Fatal("Нет ответа без выбора")
	}
}

// Меняем только постановку, оставляя окно песни тем же. Ответ тестового
// агента проверяет передачу контекста и применение схемы, а не качество совета.
func TestShootingAdvice(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	ctx := t.Context()
	var previous string
	for _, row := range []struct{ camera, reason string }{{"Точный стык с предыдущим кадром", "Закрепить позы на стыке."}, {"Камера обходит двух героев", "Оставить свободу движения камеры."}} {
		changeShootingTestScene(t, run, "M02", func(scene, _ *dynvalue.Object) { scene.Set("camera", row.camera) })
		if previous != "" {
			stale, err := w.ShootingAdvice(ctx, run.project, "M02", previous)
			if err != nil || stale.Status != "invalid" || stale.Report != nil {
				t.Fatal("Устаревший совет", err)
			}
		}
		state, err := w.StartShootingAdvice(ctx, run.project, "M02")
		if err != nil || state.Status != "running" {
			t.Fatal(state, err)
		}
		task := run.agents.starts[len(run.agents.starts)-1]
		var input struct {
			Options       []ShootingOption
			WindowSeconds float64
		}
		if err := json.Unmarshal([]byte(task.Context), &input); err != nil || len(input.Options) == 0 || input.WindowSeconds != 4 || !strings.Contains(task.Context, row.camera) || !strings.Contains(task.Context, `"before"`) || !strings.Contains(task.Context, `"after"`) {
			t.Fatal("Контекст съёмки", err)
		}
		job := run.agents.last(t)
		job.InputHashes.Context = digestHex([]byte(task.Context))
		job.Status = "completed"
		job.ExitCode = new(int)
		job.Result = fmt.Sprintf(`{"schemaVersion":1,"optionId":%q,"reason":%q,"warning":null,"alternative":null}`, input.Options[0].ID, row.reason)
		ready, err := w.ShootingAdvice(ctx, run.project, "M02", state.JobID)
		if err != nil || ready.Status != "ready" || ready.Report == nil || ready.Report.Reason != row.reason {
			t.Fatal(ready, err)
		}
		previous = job.ID
	}
	job := run.agents.last(t)
	job.Result = "Попробуйте другую модель"
	for status, want := range map[string]string{"cancelled": "cancelled", "failed": "failed", "completed": "invalid"} {
		job.Status = status
		result, err := w.ShootingAdvice(ctx, run.project, "M02", job.ID)
		if err != nil || result.Status != want || result.Report != nil || strings.Contains(result.Message, job.Result) {
			t.Fatal(result, err)
		}
	}
}
