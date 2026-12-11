package spend

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/projectfs"
)

// TestRelocatedJournalPreservesRecords проверяет подготовку байтов без самостоятельной
// записи: сумма, дата и подпись перемещаются вместе с точной попыткой и её запросами.
func TestRelocatedJournalPreservesRecords(t *testing.T) {
	root := t.TempDir()
	amount, unit := 35.0, "RUB"
	from, to := "plan/batches/M01-one", "plan/awaiting/M01"
	before := []Entry{
		{Shot: "M01", Attempt: from, Kind: "image", Frame: "K01", FileSHA256: "synthetic", Status: StatusManual, Amount: &amount, Unit: &unit, At: "2026-11-20T09:00:00Z", UserAmount: true, Note: "Своя опора"},
		{Shot: "M01", Attempt: from + "/request", Kind: "video", Provider: "test", RequestSHA256: "request", Status: StatusUnknown, At: "2026-11-20T09:10:00Z"},
		{Shot: "M01", Attempt: from + "-other", Kind: "image", Frame: "K01", FileSHA256: "synthetic", Status: StatusManual, Amount: &amount, Unit: &unit, At: "2026-11-20T09:20:00Z"},
	}
	if err := write(root, before); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(File))
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := RelocatedJournal(root, from, to)
	if err != nil {
		t.Fatal(err)
	}
	var got journal
	if err := json.Unmarshal(data, &got); err != nil || len(got.Entries) != len(before) {
		t.Fatalf("подготовленный журнал: записей %d, ошибка %v", len(got.Entries), err)
	}
	for index, expected := range before {
		if index == 0 {
			expected.Attempt = to
		} else if index == 1 {
			expected.Attempt = to + "/request"
		}
		if !equal(got.Entries[index], expected) {
			t.Errorf("изменились поля записи %d помимо пути попытки", index)
		}
	}
	current, err := os.ReadFile(file)
	if err != nil || string(current) != string(original) {
		t.Fatalf("подготовка сама изменила журнал: %v", err)
	}
}

// TestRelocatedJournalRefusals не даёт молча заменить повреждённый журнал или объединить
// новую опору с прежним расходом папки назначения. Отсутствие записей не создаёт файл.
func TestRelocatedJournalRefusals(t *testing.T) {
	root := t.TempDir()
	from, to := "plan/batches/M01-one", "plan/awaiting/M01"
	if got, err := RelocatedJournal(root, from, to); err != nil || got != nil {
		t.Fatalf("пустой журнал: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(File))); !os.IsNotExist(err) {
		t.Fatalf("пустая подготовка создала журнал: %v", err)
	}
	for _, invalid := range []string{"../outside", "/absolute", "plan/../outside"} {
		if _, err := RelocatedJournal(root, invalid, to); err == nil {
			t.Errorf("принят неверный путь %q", invalid)
		}
	}
	if err := projectfs.WriteFile(filepath.Join(root, filepath.FromSlash(File)), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RelocatedJournal(root, from, to); err == nil {
		t.Fatal("повреждённый журнал принят")
	}
	entries := []Entry{
		{Attempt: from, Kind: "image", Frame: "K01", FileSHA256: "synthetic", Status: StatusManual},
		{Attempt: to, Kind: "image", Frame: "K01", FileSHA256: "synthetic", Status: StatusManual},
	}
	if err := write(root, entries); err != nil {
		t.Fatal(err)
	}
	if _, err := RelocatedJournal(root, from, to); err == nil {
		t.Fatal("конфликт расхода папки назначения принят")
	}
}
