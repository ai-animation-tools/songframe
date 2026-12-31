package production_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/production"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// TestLocalNotCreatedRecovery прерывает каждый файловый шаг и повторяет только возврат.
// Разрешены только not-created (решение/завершение), set-stage/ask; отправка и медиа недостижимы.
func TestLocalNotCreatedRecovery(t *testing.T) {
	for _, variant := range []struct{ kind, stop string }{{"video", "после решения"}, {"video", "set-stage"}, {"video", "ask"}, {"video", "complete-not-created"}, {"image", "после решения"}, {"image", "set-stage"}, {"image", "ask"}, {"image", "complete-not-created"}} {
		stop, kind := variant.stop, variant.kind
		t.Run(kind+"/"+stop, func(t *testing.T) {
			e := newEnv(t, "test-video")
			state := attempt(t, e.pkg)
			state["status"] = "submission_unknown"
			state["extension"] = map[string]any{"сохранить": true}
			data, _ := json.Marshal(state)
			if err := os.WriteFile(filepath.Join(e.pkg, "request/attempt.json"), data, 0644); err != nil {
				t.Fatal(err)
			}
			e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "submitted")
			e.tool("shot_workflow", "decide", "--dir", e.pkg, "--verdict", "send")
			if kind == "image" {
				localImageRecovery(t, e)
			}
			target := "request_choice"
			if kind == "image" {
				target = "image_request_choice"
			}
			stopped := false
			runner := func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
				if len(args) == 0 || !((name == "media_request" && args[0] == "not-created") || (name == "shot_workflow" && (args[0] == "set-stage" || args[0] == "ask"))) {
					return tools.Result{}, errors.New("запрещённый исполнитель: " + name)
				}
				operation := args[0]
				if slices.Contains(args, "--complete-workflow") {
					operation = "complete-not-created"
				}
				if !stopped && operation == stop {
					stopped = true
					return tools.Result{}, errors.New("подставной отказ")
				}
				result, err := tools.RunContext(ctx, root, name, args)
				if !stopped && stop == "после решения" && operation == "not-created" {
					stopped = true
					return tools.Result{}, errors.New("обрыв после решения")
				}
				return result, err
			}
			e.prod = production.New(production.Options{Jobs: e.jobs, Run: runner, PricingFile: e.pricing})
			if err := e.prod.MarkNotCreated(e.project, e.pkg); err == nil {
				t.Fatal("не сработал отказ")
			}
			view := e.view()
			if view.Request == nil || !view.Request.NotCreatedRecovery {
				t.Fatal("не показано завершение возврата")
			}
			before := attempt(t, e.pkg)
			history := before["unknown_outcomes"].([]any)
			if len(history) != 1 {
				t.Fatal("нет единственного решения")
			}
			if _, err := e.prod.Quote(e.project, e.pkg, *view.Request.SHA256, view.DecisionToken); err == nil {
				t.Fatal("оценка доступна до конца возврата")
			}
			// Новый экземпляр имитирует перезапуск: восстановление опирается на файлы.
			e.prod = production.New(production.Options{Jobs: e.jobs, Run: runner, PricingFile: e.pricing})
			if err := e.prod.MarkNotCreated(e.project, e.pkg); err != nil {
				t.Fatal(err)
			}
			view = e.view()
			after := attempt(t, e.pkg)
			if view.Stage != target || view.Pending() == nil || view.Request.NotCreatedRecovery {
				t.Fatal("возврат не завершён")
			}
			history = after["unknown_outcomes"].([]any)
			if len(history) != 1 || history[0].(map[string]any)["workflow_restored"] != true || after["extension"].(map[string]any)["сохранить"] != true {
				t.Fatal("утрачена история или расширение")
			}
			workflowBefore, err := os.ReadFile(filepath.Join(e.pkg, "workflow.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := e.prod.MarkNotCreated(e.project, e.pkg); err == nil {
				t.Fatal("завершённый возврат повторён")
			}
			workflowAfter, _ := os.ReadFile(filepath.Join(e.pkg, "workflow.json"))
			if string(workflowBefore) != string(workflowAfter) {
				t.Fatal("повтор изменил новый вопрос")
			}
			e.tool("shot_workflow", "decide", "--dir", e.pkg, "--verdict", "revise")
			if e.view().Request.NotCreatedRecovery {
				t.Fatal("новое решение принято за незавершённый возврат")
			}
			if e.paid() != 0 {
				t.Fatal("появилась отправка")
			}
		})
	}
}

// localImageRecovery меняет только синтетические документы уже подготовленного запроса:
// тот же файловый путь проверяет независимый возврат изображения без генерации опоры.
func localImageRecovery(t *testing.T, e *env) {
	t.Helper()
	work := filepath.Join(e.pkg, "request")
	value, err := toolrt.LoadJSONFile(filepath.Join(work, "request.json"))
	if err != nil {
		t.Fatal(err)
	}
	request := value.(*toolrt.Dict)
	request.Set("kind", "image")
	request.Set("command", "text_to_image")
	digest, err := requestsnapshot.Digest(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := toolrt.WriteJSONAtomic(filepath.Join(work, "request.json"), request); err != nil {
		t.Fatal(err)
	}
	state := attempt(t, e.pkg)
	state["request_sha256"] = digest
	data, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(work, "attempt.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	value, err = toolrt.LoadJSONFile(filepath.Join(e.pkg, "workflow.json"))
	if err != nil {
		t.Fatal(err)
	}
	workflow := value.(*toolrt.Dict)
	workflow.Set("stage", "image_submitted")
	workflow.Set("image_request_dir", "request")
	workflow.Set("image_frame_id", "K01")
	workflow.Set("image_requests", []any{toolcli.Record("request_dir", "request", "frame_id", "K01", "provider", "test", "request_sha256", digest)})
	workflow.Set("pending_decision", nil)
	if err := toolrt.WriteJSONAtomic(filepath.Join(e.pkg, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
}

// TestLocalNotCreatedNestedRequest не угадывает владельца по родителю request:
// согласованный относительный путь может вести во вложенную папку попытки.
func TestLocalNotCreatedNestedRequest(t *testing.T) {
	e := newEnv(t, "test-video")
	nested := filepath.Join(e.pkg, "requests/video/one")
	if err := os.MkdirAll(filepath.Dir(nested), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.pkg, "request"), nested); err != nil {
		t.Fatal(err)
	}
	value, err := toolrt.LoadJSONFile(filepath.Join(nested, "attempt.json"))
	if err != nil {
		t.Fatal(err)
	}
	state := value.(*toolrt.Dict)
	state.Set("status", "submission_unknown")
	if err := toolrt.WriteJSONAtomic(filepath.Join(nested, "attempt.json"), state); err != nil {
		t.Fatal(err)
	}
	value, err = toolrt.LoadJSONFile(filepath.Join(e.pkg, "workflow.json"))
	if err != nil {
		t.Fatal(err)
	}
	workflow := value.(*toolrt.Dict)
	workflow.Set("request_dir", "requests/video/one")
	workflow.Set("stage", "submitted")
	workflow.Set("pending_decision", nil)
	if err := toolrt.WriteJSONAtomic(filepath.Join(e.pkg, "workflow.json"), workflow); err != nil {
		t.Fatal(err)
	}
	e.prod = production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
		if len(args) == 0 || !((name == "media_request" && args[0] == "not-created") || (name == "shot_workflow" && (args[0] == "set-stage" || args[0] == "ask"))) {
			return tools.Result{}, errors.New("запрещённый исполнитель")
		}
		return tools.RunContext(ctx, root, name, args)
	}})
	if err := e.prod.MarkNotCreated(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	view := e.view()
	if view.Request.Dir != nested || view.Request.NotCreatedRecovery || view.Pending() == nil {
		t.Fatal("вложенный возврат не завершён")
	}
}

// TestLocalNotCreatedLegacyReturn завершает уже записанное решение без отметки workflow:
// этап submitted доказывает обрыв возврата, новое решение в историю не добавляется.
func TestLocalNotCreatedLegacyReturn(t *testing.T) {
	e := newEnv(t, "test-video")
	state := attempt(t, e.pkg)
	state["status"] = "submission_unknown"
	data, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(e.pkg, "request/attempt.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "submitted")
	e.tool("media_request", "not-created", "--work-dir", filepath.Join(e.pkg, "request"))
	if !e.view().Request.NotCreatedRecovery {
		t.Fatal("не распознан оборванный возврат")
	}
	e.prod = production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
		if len(args) == 0 || !((name == "media_request" && args[0] == "not-created") || (name == "shot_workflow" && (args[0] == "set-stage" || args[0] == "ask"))) {
			return tools.Result{}, errors.New("запрещённый исполнитель")
		}
		return tools.RunContext(ctx, root, name, args)
	}})
	if err := e.prod.MarkNotCreated(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	view := e.view()
	history := attempt(t, e.pkg)["unknown_outcomes"].([]any)
	if view.Request.NotCreatedRecovery || view.Pending() == nil || len(history) != 1 || history[0].(map[string]any)["workflow_restored"] != true {
		t.Fatal("исходное решение не завершено")
	}
}
