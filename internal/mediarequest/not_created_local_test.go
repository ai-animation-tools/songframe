package mediarequest

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediatest"
	"songframe/internal/toolrt"
)

// unknownRequest воспроизводит обрыв отправки без ID у провайдера.
func unknownRequest(t *testing.T) (string, string, string) {
	t.Helper()
	t.Cleanup(mediaadapters.Register("local-silent", silentAdapter{}))
	root, work, sha := prepared(t, "local-silent")
	_, state, err := LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("status", "submission_unknown")
	if err := writeState(work, state); err != nil {
		t.Fatal(err)
	}
	return root, work, sha
}

// TestLocalNotCreatedSubmitGuard проверяет приоритет незавершённого возврата
// и отсутствие отправки даже у адаптера, способного принять запрос.
func TestLocalNotCreatedSubmitGuard(t *testing.T) {
	root, work, sha := unknownRequest(t)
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
	if err := rejectedSubmit(t, root, work, sha); !errors.Is(err, errReturnPending) {
		t.Fatalf("не тот запрет: %v", err)
	}
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	restore := mediaadapters.Register("local-silent", service)
	err = rejectedSubmit(t, root, work, sha)
	restore()
	if !errors.Is(err, errReturnPending) || len(service.Calls("")) != 0 {
		t.Fatalf("адаптер вызван или изменил причину запрета: %v", err)
	}
	if _, err := NotCreated(root, work, packageDir); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(name)
	if err != nil || string(before) != string(after) {
		t.Fatal("повтор добавил решение")
	}
	if _, err := CompleteNotCreated(root, packageDir, work); err == nil {
		t.Fatal("завершение без нового вопроса разрешено")
	}
	after, err = os.ReadFile(name)
	if err != nil || string(before) != string(after) {
		t.Fatal("отказ завершения изменил решение")
	}
	value, _ = toolrt.LoadsJSON(`{"stage":"request_choice","request_dir":"request","pending_decision":{"stage":"request_choice","question":"Отправить?","options":["send","park"]}}`)
	if err := toolrt.WriteJSONAtomic(filepath.Join(packageDir, "workflow.json"), value); err != nil {
		t.Fatal(err)
	}
	if _, err := CompleteNotCreated(root, packageDir, work); err != nil {
		t.Fatal(err)
	}
	if pending, tracked, err := NotCreatedResolved(work); err != nil || pending || !tracked {
		t.Fatalf("потеряна отметка о завершении возврата: %v", err)
	}
	checkSubmitAccess(t, root, work, sha, "local-silent")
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

// TestLocalNotCreatedStandalone — без рабочего процесса новое согласие
// даёт вызывающий, отметка workflow_restored не требуется.
func TestLocalNotCreatedStandalone(t *testing.T) {
	root, work, sha := unknownRequest(t)
	if _, err := NotCreated(root, work); err != nil {
		t.Fatal(err)
	}
	if resolved, tracked, err := NotCreatedResolved(work); err != nil || !resolved || tracked {
		t.Fatalf("ожидалось решение без привязки к производству: %v", err)
	}
	checkSubmitAccess(t, root, work, sha, "local-silent")
}
