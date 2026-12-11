package mediarequest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/mediaadapters"
	"songframe/internal/toolrt"
)

// TestLocalNotCreatedSubmitGuard не позволяет CLI миновать незавершённый возврат.
// Адаптер намеренно не умеет отправлять: до него должен сработать отдельный запрет.
func TestLocalNotCreatedSubmitGuard(t *testing.T) {
	defer mediaadapters.Register("local-silent", silentAdapter{})()
	root, work, sha := prepared(t, "local-silent")
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("status", "submission_unknown")
	if err := writeState(work, state); err != nil {
		t.Fatal(err)
	}
	packageDir := filepath.Dir(work)
	value, _ := toolrt.LoadsJSON(`{"stage":"submitted","request_dir":"request"}`)
	if err := toolrt.WriteJSONAtomic(filepath.Join(packageDir, "workflow.json"), value); err != nil {
		t.Fatal(err)
	}
	if _, err := NotCreated(root, work, packageDir); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(work, "attempt.json")
	before, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Submit(context.Background(), root, work, sha, nil, 1); err == nil || err.Error() != "Сначала завершите возврат к новому вопросу об отправке." {
		t.Fatalf("не тот запрет: %v", err)
	}
	after, err := os.ReadFile(name)
	if err != nil || string(before) != string(after) {
		t.Fatal("отказ изменил попытку")
	}
	if _, err := NotCreated(root, work, packageDir); err != nil {
		t.Fatal(err)
	}
	after, _ = os.ReadFile(name)
	if string(before) != string(after) {
		t.Fatal("повтор добавил решение")
	}
	if _, err := CompleteNotCreated(root, packageDir, work); err == nil {
		t.Fatal("завершение без нового вопроса разрешено")
	}
	after, _ = os.ReadFile(name)
	if string(before) != string(after) {
		t.Fatal("отказ завершения изменил решение")
	}
	value, _ = toolrt.LoadsJSON(`{"stage":"request_choice","request_dir":"request","pending_decision":{"stage":"request_choice","question":"Отправить?","options":["send","park"]}}`)
	if err := toolrt.WriteJSONAtomic(filepath.Join(packageDir, "workflow.json"), value); err != nil {
		t.Fatal(err)
	}
	if _, err := CompleteNotCreated(root, packageDir, work); err != nil {
		t.Fatal(err)
	}
	if _, err := Submit(context.Background(), root, work, sha, nil, 1); err == nil || err.Error() != "Провайдер 'local-silent' не поддерживает это действие." {
		t.Fatalf("завершённый возврат остался заблокирован: %v", err)
	}
}

// TestLocalNotCreatedResolutionScope отличает незавершённый возврат от обычного prepared,
// нового исхода, результата и уже завершённого решения. Поля истории не переопределяются.
func TestLocalNotCreatedResolutionScope(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"обычный prepared", `{"status":"prepared"}`, false},
		{"ожидает возврата", `{"status":"prepared","unknown_outcomes":[{"resolution":"not_created"}]}`, true},
		{"возврат завершён", `{"status":"prepared","unknown_outcomes":[{"resolution":"not_created","workflow_restored":true}]}`, false},
		{"другой исход", `{"status":"prepared","unknown_outcomes":[{"resolution":"not_created"},{"resolution":"manual_result"}]}`, false},
		{"новая отправка", `{"status":"submitting","unknown_outcomes":[{"resolution":"not_created"}]}`, false},
		{"появился ID", `{"status":"prepared","generation_id":"new-id","unknown_outcomes":[{"resolution":"not_created"}]}`, false},
		{"появился оригинал", `{"status":"prepared","downloads":[{"path":"original.mp4"}],"unknown_outcomes":[{"resolution":"not_created"}]}`, false},
		{"публикуется оригинал", `{"status":"prepared","pending_originals":[],"unknown_outcomes":[{"resolution":"not_created"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := toolrt.LoadsJSON(tc.text)
			if err != nil {
				t.Fatal(err)
			}
			if got := notCreatedResolved(value.(*toolrt.Dict)); got != tc.want {
				t.Fatalf("восстановление %v, нужно %v", got, tc.want)
			}
		})
	}
}

// TestLocalNotCreatedStandalone сохраняет самостоятельный lifecycle инструмента:
// без workflow возврат не требует отметки чужого владельца, адаптер при этом не умеет отправлять.
func TestLocalNotCreatedStandalone(t *testing.T) {
	defer mediaadapters.Register("local-silent", silentAdapter{})()
	root, work, sha := prepared(t, "local-silent")
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("status", "submission_unknown")
	if err := writeState(work, state); err != nil {
		t.Fatal(err)
	}
	if _, err := NotCreated(root, work); err != nil {
		t.Fatal(err)
	}
	if _, err := Submit(context.Background(), root, work, sha, nil, 1); err == nil || err.Error() != "Провайдер 'local-silent' не поддерживает это действие." {
		t.Fatalf("самостоятельный запрос заблокирован workflow: %v", err)
	}
}
