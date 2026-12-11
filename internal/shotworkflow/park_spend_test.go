package shotworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
	"songframe/internal/spend"
	"songframe/internal/toolrt"
)

// TestParkPreservesOwnFrameSpend проверяет перенос уже оценённой своей опоры вместе
// с пакетом: новая папка наследует сумму и дату, а отдельная попытка с теми же байтами
// сохраняет собственную запись. Перенос не должен оставлять строку прежнего пути.
func TestParkPreservesOwnFrameSpend(t *testing.T) {
	root, directory := referencesProject(t)
	frame := filepath.Join(directory, "frame.png")
	if err := os.WriteFile(frame, []byte("Синтетические байты своей опоры"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := sha(frame)
	if err != nil {
		t.Fatal(err)
	}
	data, err := load(directory)
	if err != nil {
		t.Fatal(err)
	}
	data.Set("stage", "request_choice")
	data.Set("request_dir", "request")
	data.Set("keyframes", []any{record("id", "K01", "path", "frame.png", "approved", true, "sha256", digest)})
	data.Set("approved_frames", record("K01", digest))
	if _, err := save(directory, data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "request"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "request", "request.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Общие байты не объединяют расходы двух независимых рабочих попыток.
	neighbor := filepath.Join(root, "plan", "batches", "M02-attempt-02")
	if err := os.Mkdir(neighbor, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := toolrt.WriteJSONAtomic(filepath.Join(neighbor, "workflow.json"), data); err != nil {
		t.Fatal(err)
	}
	if err := spend.Sync(root); err != nil {
		t.Fatal(err)
	}
	before, err := spend.Entries(root)
	if err != nil || len(before) != 2 {
		t.Fatalf("исходные отдельные опоры: записей %d, ошибка %v", len(before), err)
	}
	for index := range before {
		entry := &before[index]
		amount := float64(30 + index*10)
		ref := spend.Ref{Shot: entry.Shot, Attempt: entry.Attempt, Kind: entry.Kind, Frame: entry.Frame, FileSHA256: entry.FileSHA256}
		if err := spend.SetAmount(root, ref, &amount, "RUB"); err != nil {
			t.Fatal(err)
		}
		entry.Amount = &amount
		if entry.At == "" {
			t.Fatal("после синхронизации нет исходной даты")
		}
	}
	before, err = spend.Entries(root)
	if err != nil {
		t.Fatal(err)
	}
	// Дата расхода отличается от времени park: синхронизация не вправе подменить её новой.
	for index := range before {
		before[index].At = "2026-11-20T09:00:00Z"
	}
	if err := projectfs.WriteJSON(filepath.Join(root, filepath.FromSlash(spend.File)), map[string]any{"schema_version": 1, "entries": before}); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	_, parkErr := (&workflowTool{root: root}).park(directory, "user_saved", t.TempDir())
	lock.Unlock()
	if parkErr != nil {
		t.Fatalf("перенос: %v", parkErr)
	}
	if err := spend.Sync(root); err != nil {
		t.Fatal(err)
	}
	after, err := spend.Entries(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("перенос оставил лишнюю или потерял прежнюю запись: до %d, после %d", len(before), len(after))
	}
	for _, entry := range before {
		wantAttempt := entry.Attempt
		if wantAttempt == "plan/batches/M02-attempt-01" {
			wantAttempt = "plan/awaiting/M02"
		}
		found := false
		for _, current := range after {
			if current.Attempt != wantAttempt || current.Frame != entry.Frame {
				continue
			}
			found = true
			if current.Amount == nil || *current.Amount != *entry.Amount || current.At != entry.At || current.FileSHA256 != entry.FileSHA256 {
				t.Errorf("перенос изменил сумму, дату или байты опоры %s: сумма сохранена=%t, дата сохранена=%t, байты сохранены=%t", wantAttempt,
					current.Amount != nil && *current.Amount == *entry.Amount, current.At == entry.At, current.FileSHA256 == entry.FileSHA256)
			}
		}
		if !found {
			t.Errorf("после переноса нет опоры %s", wantAttempt)
		}
	}
}

// TestParkRepeatKeepsHistoricalSpend переносит новую попытку с теми же байтами после
// удаления прежней папки. Исторический расход сохраняется отдельно, а занятые имена
// суффиксов проверяются и по файлам, и по журналу.
func TestParkRepeatKeepsHistoricalSpend(t *testing.T) {
	root, directory := referencesProject(t)
	data, err := load(directory)
	if err != nil {
		t.Fatal(err)
	}
	data.Set("stage", "request_choice")
	data.Set("request_dir", "request")
	data.Set("approved_frames", record("K01", "synthetic-own-frame"))
	if _, err := save(directory, data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "request"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "request", "request.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	firstAmount, secondAmount, unit := 25.0, 40.0, "RUB"
	history := []spend.Entry{
		{Shot: "M02", Attempt: "plan/awaiting/M02", Kind: "image", Frame: "K01", FileSHA256: "synthetic-own-frame", Status: spend.StatusManual, Amount: &firstAmount, Unit: &unit, At: "2026-11-20T09:00:00Z", UserAmount: true},
		{Shot: "M02", Attempt: "plan/batches/M02-attempt-01", Kind: "image", Frame: "K01", FileSHA256: "synthetic-own-frame", Status: spend.StatusManual, Amount: &secondAmount, Unit: &unit, At: "2026-11-21T09:00:00Z", UserAmount: true},
	}
	if err := projectfs.WriteJSON(filepath.Join(root, filepath.FromSlash(spend.File)), map[string]any{"schema_version": 1, "entries": history}); err != nil {
		t.Fatal(err)
	}
	// Основная папка после прежней приёмки отсутствует, но один суффикс занят файлом.
	if err := os.MkdirAll(filepath.Join(root, "plan", "awaiting"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plan", "awaiting", "M02-attempt-01"), []byte("занято"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	target, parkErr := (&workflowTool{root: root}).park(directory, "user_saved", t.TempDir())
	lock.Unlock()
	if parkErr != nil {
		t.Fatal(parkErr)
	}
	if filepath.ToSlash(target) != filepath.ToSlash(filepath.Join(root, "plan", "awaiting", "M02-attempt-02")) {
		t.Fatalf("повтор получил неверную папку: %s", filepath.Base(target))
	}
	if err := spend.Sync(root); err != nil {
		t.Fatal(err)
	}
	entries, err := spend.Entries(root)
	if err != nil || len(entries) != 2 {
		t.Fatalf("повтор объединил или задвоил расход: %d, %v", len(entries), err)
	}
	for _, entry := range entries {
		want, at := firstAmount, history[0].At
		if strings.HasSuffix(entry.Attempt, "M02-attempt-02") {
			want, at = secondAmount, history[1].At
		}
		if entry.Amount == nil || *entry.Amount != want || entry.At != at {
			t.Errorf("повтор изменил сохранённую сумму или дату %s", entry.Attempt)
		}
	}
}

// TestParkLiveUniqueQueueRefuses не превращает уникальное имя в разрешение второй
// живой очереди одного плана. Проверяются и имя нового формата, и код в workflow.
func TestParkLiveUniqueQueueRefuses(t *testing.T) {
	for _, name := range []string{"M02-attempt-01", "переименованный-пакет"} {
		t.Run(name, func(t *testing.T) {
			root, directory := referencesProject(t)
			data, err := load(directory)
			if err != nil {
				t.Fatal(err)
			}
			data.Set("request_dir", "request")
			if _, err := save(directory, data); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(directory, "request"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, "request", "request.json"), []byte(`{}`), 0o600); err != nil {
				t.Fatal(err)
			}
			queued := filepath.Join(root, "plan", "awaiting", name)
			if err := os.MkdirAll(queued, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := toolrt.WriteJSONAtomic(filepath.Join(queued, "workflow.json"), data); err != nil {
				t.Fatal(err)
			}
			spendPath := filepath.Join(root, filepath.FromSlash(spend.File))
			if err := projectfs.WriteJSON(spendPath, map[string]any{"schema_version": 1, "entries": []spend.Entry{{Attempt: "plan/awaiting/M02", Kind: "image", Status: spend.StatusManual}}}); err != nil {
				t.Fatal(err)
			}
			workflow, err := os.ReadFile(filepath.Join(directory, "workflow.json"))
			if err != nil {
				t.Fatal(err)
			}
			journal, err := os.ReadFile(spendPath)
			if err != nil {
				t.Fatal(err)
			}
			queueBefore, err := os.ReadDir(filepath.Join(root, "plan", "awaiting"))
			if err != nil {
				t.Fatal(err)
			}
			lock := projectfs.LockProject(root)
			_, parkErr := (&workflowTool{root: root}).park(directory, "user_saved", t.TempDir())
			lock.Unlock()
			if parkErr == nil || !strings.Contains(parkErr.Error(), "сначала прочитайте и решите") {
				t.Fatalf("живая очередь не остановила перенос: %v", parkErr)
			}
			for path, before := range map[string][]byte{filepath.Join(directory, "workflow.json"): workflow, spendPath: journal} {
				after, err := os.ReadFile(path)
				if err != nil || string(after) != string(before) {
					t.Fatalf("отказ изменил %s: %v", filepath.Base(path), err)
				}
			}
			entries, err := os.ReadDir(filepath.Join(root, "plan", "awaiting"))
			if err != nil || len(entries) != len(queueBefore) {
				t.Fatalf("отказ создал вторую папку очереди: %d, %v", len(entries), err)
			}
			for index := range queueBefore {
				if queueBefore[index].Name() != entries[index].Name() {
					t.Fatal("отказ заменил папку очереди")
				}
			}
		})
	}
}
