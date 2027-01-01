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
	options := []ShootingOption{{ID: "a", Method: shootingKeyframes, KeyframeCounts: []int{1, 3}}, {ID: "b"}, {ID: "c", Unavailable: "Нет входа"}}
	const good = `{"schemaVersion":1,"optionId":"a","keyframes":3,"reason":"Стык","warning":"Риск","alternative":{"optionId":"b","reason":"Поворот"}}`
	if report := parseShootingAdvice(good, options); report == nil || report.Keyframes == nil || *report.Keyframes != 3 {
		t.Fatal("Потеряно рекомендованное число опор")
	}
	for _, value := range []string{"null", "0", "2", "3.5", "4", `"3"`} {
		if parseShootingAdvice(strings.Replace(good, `"keyframes":3`, `"keyframes":`+value, 1), options) != nil {
			t.Fatalf("Принято недоступное число опор %s", value)
		}
	}
	for _, word := range []string{"Стык", "Риск", "Поворот"} {
		if parseShootingAdvice(strings.Replace(good, word, strings.Repeat("я", 600), 1), options) == nil {
			t.Fatal("Отклонены 600 знаков", word)
		}
		if parseShootingAdvice(strings.Replace(good, word, strings.Repeat("я", 601), 1), options) != nil {
			t.Fatal("Принято больше 600 знаков", word)
		}
	}
	for _, raw := range []string{
		strings.Replace(good, `"keyframes":3,`, "", 1),
		`{"schemaVersion":1,"optionId":"b","keyframes":3,"reason":"Стык","warning":null,"alternative":null}`,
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
	if r := parseShootingAdvice(`{"schemaVersion":1,"optionId":null,"keyframes":null,"reason":"Нужна запись движения.","warning":null,"alternative":null}`, options); r == nil || r.OptionID != nil {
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
		option := input.Options[0]
		if option.Method != shootingKeyframes || len(option.KeyframeCounts) == 0 {
			t.Fatalf("Нет допустимого числа опор в задании: %+v", option)
		}
		count := option.KeyframeCounts[0]
		job.Result = fmt.Sprintf(`{"schemaVersion":1,"optionId":%q,"keyframes":%d,"reason":%q,"warning":null,"alternative":null}`, option.ID, count, row.reason)
		ready, err := w.ShootingAdvice(ctx, run.project, "M02", state.JobID)
		if err != nil || ready.Status != "ready" || ready.Report == nil || ready.Report.Reason != row.reason || ready.Report.Keyframes == nil || *ready.Report.Keyframes != count {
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

// Промежуточная опора доступна только у одной из двух моделей тестового каталога.
// После применения совета то же число должно попасть в задание описания.
func TestShootingAdviceKeyframes(t *testing.T) {
	run := ownRun(t)
	w := requestWorkflow(t, run)
	ctx := t.Context()
	state, err := w.StartShootingAdvice(ctx, run.project, "M01")
	if err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	job.InputHashes.Context = digestHex([]byte(run.agents.starts[0].Context))
	job.Status = "completed"
	job.ExitCode = new(int)
	for _, model := range []string{"test-cheap", "test-keyframes"} {
		job.Result = fmt.Sprintf(`{"schemaVersion":1,"optionId":"keyframes:%s","keyframes":3,"reason":"Нужна промежуточная поза.","warning":null,"alternative":null}`, model)
		advice, err := w.ShootingAdvice(ctx, run.project, "M01", state.JobID)
		if err != nil {
			t.Fatal(err)
		}
		if model == "test-cheap" {
			if advice.Status != "invalid" || advice.Report != nil {
				t.Fatal("Принята третья опора у модели с двумя входами")
			}
			continue
		}
		if advice.Status != "ready" || advice.Report == nil || advice.Report.Keyframes == nil || *advice.Report.Keyframes != 3 {
			t.Fatal(advice)
		}
		_, err = w.Start(ctx, StartInput{Project: run.project, Shot: "M01", Action: "prepare", ShootingModel: model, Keyframes: advice.Report.Keyframes})
		if err != nil {
			t.Fatal(err)
		}
		task, err := dynvalue.Parse([]byte(run.agents.starts[len(run.agents.starts)-1].Context))
		if err != nil || dynvalue.Get(task, "keyframeCount") != 3.0 || dynvalue.GetPath(task, "settings", "model") != model {
			t.Fatal("Задание описания потеряло число опор или модель", err)
		}
	}
}
