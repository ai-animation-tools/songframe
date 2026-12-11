package production_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/spend"
)

// TestDiscardRefusalKeepsSpend проверяет отказ до очистки ручных сумм: незавершённая
// отправка и принятая попытка не меняют ни журнал, ни папку даже при одинаковом запросе.
func TestDiscardRefusalKeepsSpend(t *testing.T) {
	for _, stage := range []string{"submitted", "accepted"} {
		t.Run(stage, func(t *testing.T) {
			e := newEnv(t, "test-video")
			state := attempt(t, e.pkg)
			state["status"] = "submitting"
			writeJSONFile(t, filepath.Join(e.pkg, "request", "attempt.json"), state)
			if stage == "accepted" {
				path := filepath.Join(e.pkg, "workflow.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var workflow map[string]any
				if err := json.Unmarshal(data, &workflow); err != nil {
					t.Fatal(err)
				}
				workflow["stage"] = stage
				writeJSONFile(t, path, workflow)
			} else {
				e.tool("shot_workflow", "set-stage", "--dir", e.pkg, stage)
			}
			journal := filepath.Join(e.project, filepath.FromSlash(spend.File))
			writeJSONFile(t, journal, map[string]any{"schema_version": 1, "entries": []any{map[string]any{"shot": "M03", "attempt": "plan/batches/M03-attempt-01", "kind": "image", "status": "manual", "frame": "K01", "file_sha256": "synthetic", "amount": 37, "unit": "RUB", "user_amount": true}}})
			before, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.prod.DiscardAttempt(e.project, e.pkg); err == nil {
				t.Fatal("удаление должно быть запрещено")
			}
			after, err := os.ReadFile(journal)
			if err != nil || string(before) != string(after) {
				t.Fatalf("отказ изменил расход: %v", err)
			}
			if _, err := os.Stat(e.pkg); err != nil {
				t.Fatal("отказ удалил попытку")
			}
		})
	}
}

// TestNotCreatedPersistsSpendRemoval снимает только неизвестную отправку сразу при
// явном ответе, без следующего случайного Sync в проекте.
func TestNotCreatedPersistsSpendRemoval(t *testing.T) {
	e := newEnv(t, "test-video")
	state := attempt(t, e.pkg)
	state["status"] = "submitting"
	writeJSONFile(t, filepath.Join(e.pkg, "request", "attempt.json"), state)
	e.tool("shot_workflow", "set-stage", "--dir", e.pkg, "submitted")
	if err := spend.Sync(e.project); err != nil {
		t.Fatal(err)
	}
	if list, err := spend.Entries(e.project); err != nil || len(list) != 1 {
		t.Fatalf("неизвестная отправка: %+v %v", list, err)
	}
	if err := e.prod.MarkNotCreated(e.project, e.pkg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(e.project, filepath.FromSlash(spend.File)))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("журнал потерян")
	}
	// Удаление живой папки отличает сохранённое снятие от подмешивания prepared при чтении.
	if err := os.RemoveAll(e.pkg); err != nil {
		t.Fatal(err)
	}
	if list, err := spend.Entries(e.project); err != nil || len(list) != 0 {
		t.Fatalf("неизвестная отправка осталась: %+v %v", list, err)
	}
}
