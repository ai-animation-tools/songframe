package spend

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// fixedNow подменяет время новой записи на время теста.
func fixedNow(t *testing.T, value string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	previous := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = previous })
}

// Новая запись получает дату один раз: повторный Sync и найденное позже списание её не меняют;
// старая запись без даты читается и остаётся без даты; видео вне приложения берёт время загрузки.
func TestEntryDate(t *testing.T) {
	root := t.TempDir()
	journalPath := filepath.Join(root, "plan", "spend.json")
	if err := os.MkdirAll(filepath.Dir(journalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"schema_version":1,"entries":[{"shot":"M01","attempt":"plan/batches/M01-old","kind":"video","provider":"нет-такого","request_sha256":"v0","generation_id":"gen-0","status":"sent","amount":5,"unit":null}]}`
	if err := os.WriteFile(journalPath, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	fixedNow(t, "2026-12-01T10:00:00Z")
	request(t, root, "plan/batches/M02-attempt-01/request", "M02", "video", sent("v1", "gen-1", nil))
	request(t, root, "plan/batches/M03-attempt-01/request", "M03", "video", map[string]any{"status": "manual_downloaded", "request_sha256": "v3",
		"manual_generation": map[string]any{"attached_at": "2026-11-20T08:00:00Z", "cost": map[string]any{"amount": 100, "unit": "RUB"}}})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	fixedNow(t, "2026-12-05T10:00:00Z")
	request(t, root, "plan/batches/M02-attempt-01/request", "M02", "video", sent("v1", "gen-1", 40))
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	dates := map[string]string{}
	for _, entry := range entries(t, root) {
		dates[entry.Shot] = entry.At
	}
	if dates["M01"] != "" || dates["M02"] != "2026-12-01T10:00:00Z" || dates["M03"] != "2026-11-20T08:00:00Z" {
		t.Fatalf("даты %v", dates)
	}
	if err := SetDate(root, Ref{Shot: "M01", Attempt: "plan/batches/M01-old", Kind: "video", Provider: "нет-такого", RequestSHA256: "v0",
		GenerationID: ptr("gen-0")}, "2026-11-16"); err != nil {
		t.Fatal(err)
	}
	if err := SetDate(root, Ref{Shot: "M01", Attempt: "plan/batches/M01-old", Kind: "video", Provider: "нет-такого", RequestSHA256: "v0",
		GenerationID: ptr("gen-0")}, "2026-11-17"); err == nil {
		t.Fatal("известная дата заменена")
	}
	for _, entry := range entries(t, root) {
		if entry.Shot == "M01" && entry.At != "2026-11-16T00:00:00Z" {
			t.Fatalf("дата M01 %q", entry.At)
		}
	}
}

// Генерация кастинга — запись без плана с подписью и датой; повторная запись после списания
// обновляет ту же строку, а расход планов не меняется.
func TestRecordCasting(t *testing.T) {
	root := t.TempDir()
	fixedNow(t, "2026-12-02T09:00:00Z")
	dir := "plan/reference-images/R1/image-jobs/one/request"
	request(t, root, dir, "M00", "image", map[string]any{"status": "submitted", "request_sha256": "c1", "generation_id": "img-9", "credits_consumed": nil})
	if err := RecordCasting(root, filepath.Join(root, filepath.FromSlash(dir)), "Портрет героя в полный рост\nвторая строка"); err != nil {
		t.Fatal(err)
	}
	fixedNow(t, "2026-12-02T09:05:00Z")
	request(t, root, dir, "M00", "image", map[string]any{"status": "downloaded", "request_sha256": "c1", "generation_id": "img-9", "credits_consumed": 4})
	if err := RecordCasting(root, filepath.Join(root, filepath.FromSlash(dir)), "Портрет героя в полный рост"); err != nil {
		t.Fatal(err)
	}
	list := entries(t, root)
	if len(list) != 1 {
		t.Fatalf("записей %d", len(list))
	}
	entry := list[0]
	if entry.Shot != "" || entry.Source != SourceCasting || entry.Note != "Портрет героя в полный рост" || entry.At != "2026-12-02T09:00:00Z" ||
		entry.Amount == nil || *entry.Amount != 4 {
		t.Fatalf("запись %+v", entry)
	}
	if got := Summarize(list, "M00", nil); len(got.Entries) != 0 {
		t.Fatalf("кастинг попал в план: %+v", got)
	}
	if err := RecordCasting(root, filepath.Join(t.TempDir(), "request"), "чужая папка"); err != nil || len(entries(t, root)) != 1 {
		t.Fatalf("папка вне проекта записана: %v", err)
	}
}

// Ручная строка добавляется, меняется и удаляется по ID; неверные поля отклоняются; отправки
// так не удаляются.
func TestOutsideRows(t *testing.T) {
	root := t.TempDir()
	valid := Outside{Date: "2026-11-29", Kind: "video", Amount: 108, Unit: "credits", Provider: "test", Note: "правка на сайте"}
	for _, bad := range []Outside{
		{Date: "29.11.2026", Kind: "video", Amount: 1, Unit: "RUB", Note: "x"},
		{Date: "2026-11-29", Kind: "audio", Amount: 1, Unit: "RUB", Note: "x"},
		{Date: "2026-11-29", Kind: "video", Amount: 0, Unit: "RUB", Note: "x"},
		{Date: "2026-11-29", Kind: "video", Amount: 1, Unit: "credits", Note: "x"},
		{Date: "2026-11-29", Kind: "video", Amount: 1, Unit: "RUB", Note: "  "},
	} {
		if _, err := AddOutside(root, bad); err == nil {
			t.Fatalf("принята строка %+v", bad)
		}
	}
	id, err := AddOutside(root, valid)
	if err != nil {
		t.Fatal(err)
	}
	const note = "проба на сайте"
	valid.Amount, valid.Note = 120, "  "+note+" "
	if err := UpdateOutside(root, id, valid); err != nil {
		t.Fatal(err)
	}
	list := entries(t, root)
	outside := Entry{ID: id, Source: SourceOutside, Kind: valid.Kind, Status: StatusManual, UserAmount: true,
		At: "2026-11-29T00:00:00Z", Note: note, Provider: valid.Provider, Unit: &valid.Unit, Amount: &valid.Amount}
	if id == "" || len(list) != 1 || !equal(list[0], outside) {
		t.Fatalf("строка %+v", list)
	}
	if err := Sync(root); err != nil || !slices.EqualFunc(entries(t, root), list, equal) {
		t.Fatalf("Sync потерял строку: %v", err)
	}
	if err := DeleteOutside(root, id); err != nil {
		t.Fatal(err)
	}
	checkMissingOutside(t, root, valid, id)
	if len(entries(t, root)) != 0 {
		t.Fatal("строка не удалена")
	}

	// Устаревший ID не должен затронуть другую ручную строку. Даже если
	// в журнале такой же ID есть у отправки, править её здесь нельзя.
	casting := Entry{Source: SourceCasting, ID: id, Kind: "image", Provider: "test", Status: StatusSent,
		Attempt: "plan/reference-images/R1/image-jobs/one/request", GenerationID: ptr("img-9"), RequestSHA256: "c1", Amount: ptrFloat(4)}
	if err := write(root, []Entry{casting}); err != nil {
		t.Fatal(err)
	}
	other, err := AddOutside(root, valid)
	if err != nil || other == "" || other == id {
		t.Fatalf("вторая строка: %q, %v", other, err)
	}
	outside.ID = other
	checkMissingOutside(t, root, valid, id, "", "unknown")
	if !slices.EqualFunc(entries(t, root), []Entry{outside, casting}, equal) {
		t.Fatal("отказ изменил соседние расходы")
	}
	if err := DeleteOutside(root, other); err != nil || !slices.EqualFunc(entries(t, root), []Entry{casting}, equal) {
		t.Fatalf("удаление ручной строки затронуло отправку: %v", err)
	}
}

// checkMissingOutside проверяет одинаковый отказ в пустом журнале и рядом с другими расходами.
func checkMissingOutside(t *testing.T, root string, valid Outside, keys ...string) {
	t.Helper()
	before, err := projectfs.SnapshotProject(root)
	if err != nil {
		t.Fatal(err)
	}
	// Отказ должен произойти до шлюза, даже если запись тех же байтов незаметна по файлам.
	projectfs.SetWriteCheck(t.Name(), func(project string) []string {
		if project == root {
			t.Error("по отсутствующей строке начата запись")
		}
		return nil
	})
	defer projectfs.SetWriteCheck(t.Name(), nil)
	for _, key := range keys {
		if err := DeleteOutside(root, key); !errors.Is(err, errOutsideMissing) {
			t.Fatalf("повторное удаление %q: %v", key, err)
		}
		if err := UpdateOutside(root, key, valid); !errors.Is(err, errOutsideMissing) {
			t.Fatalf("правка отсутствующей строки %q: %v", key, err)
		}
		if err := before.Verify(root); err != nil {
			t.Fatalf("отказ по ID %q изменил файлы: %v", key, err)
		}
	}
}
