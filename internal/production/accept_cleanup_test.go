package production_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/acceptshot"
	"songframe/internal/production"
)

// TestAcceptCleanupNamesPaidAttempts — окно приёмки получает ровно те попытки плана, которые очистка
// удалит и за которые заплачено: оплаченное видео с суммой, загруженное видео без цены (сумма
// неизвестна), отправки опор; без принимаемой попытки, бесплатной попытки, папки, удерживаемой
// монтажом, и попыток другого плана. Своя опора файлом в расход попытки не входит. Затем очистка
// удаляет каждую названную папку: список и удаление считаются одним отбором.
func TestAcceptCleanupNamesPaidAttempts(t *testing.T) {
	project := t.TempDir()
	batches := filepath.Join(project, "plan", "batches")
	for _, name := range []string{"M04-attempt-01", "M04-attempt-02", "M04-attempt-03", "M04-attempt-04", "M04-attempt-05", "M04-attempt-06", "M05-attempt-01"} {
		if err := os.MkdirAll(filepath.Join(batches, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Попытка другого плана не пуста: пустую папку очистка убирает как опустевшую пробу.
	writeJSONFile(t, filepath.Join(batches, "M05-attempt-01", "workflow.json"), map[string]any{"shot": "M05"})
	// Сохранённый рецепт монтажа удерживает папку от очистки.
	writeJSONFile(t, filepath.Join(batches, "M04-attempt-06", "montage.json"), map[string]any{})
	amount := func(value float64) *float64 { return &value }
	entry := func(attempt, kind, status string, value *float64, frame string) map[string]any {
		return map[string]any{"shot": attempt[:3], "attempt": "plan/batches/" + attempt, "kind": kind, "provider": "test", "request_sha256": attempt + kind + frame,
			"generation_id": nil, "status": status, "amount": value, "unit": "credits", "frame": frame}
	}
	writeJSONFile(t, filepath.Join(project, "plan", "spend.json"), map[string]any{"schema_version": 1, "entries": []any{
		entry("M04-attempt-01", "video", "sent", amount(60), ""),
		entry("M04-attempt-02", "video", "sent", amount(80), ""),
		entry("M04-attempt-03", "video", "manual", nil, ""),
		entry("M04-attempt-05", "image", "sent", amount(5), ""),
		entry("M04-attempt-05", "image", "sent", amount(5), ""),
		entry("M04-attempt-05", "image", "manual", amount(3), "K02"),
		entry("M04-attempt-06", "video", "sent", amount(60), ""),
		entry("M05-attempt-01", "video", "sent", amount(60), ""),
	}})
	accepted := filepath.Join(batches, "M04-attempt-02")
	got, err := production.AcceptCleanupFor(project, "M04", accepted)
	if err != nil {
		t.Fatal(err)
	}
	relatives := []string{}
	for _, attempt := range got {
		relatives = append(relatives, attempt.Relative)
	}
	if want := []string{"plan/batches/M04-attempt-01", "plan/batches/M04-attempt-03", "plan/batches/M04-attempt-05"}; !slices.Equal(relatives, want) {
		t.Fatalf("попытки = %v, нужно %v", relatives, want)
	}
	paid, uploaded, images := got[0], got[1], got[2]
	if !paid.PaidVideo || paid.UploadedVideo || paid.Unknown || len(paid.Totals) != 1 || paid.Totals[0].Amount != 60 || *paid.Totals[0].Provider != "test" {
		t.Fatalf("оплаченное видео: %+v", paid)
	}
	if paid.Dir != filepath.Join(batches, "M04-attempt-01") {
		t.Fatalf("папка попытки: %q", paid.Dir)
	}
	if !uploaded.UploadedVideo || uploaded.PaidVideo || !uploaded.Unknown || len(uploaded.Totals) != 0 {
		t.Fatalf("загруженное видео без цены: %+v", uploaded)
	}
	if images.PaidVideo || images.PaidImages != 2 || len(images.Totals) != 1 || images.Totals[0].Amount != 10 {
		t.Fatalf("оплаченные опоры без своей опоры: %+v", images)
	}

	removed, err := acceptshot.CleanWork(project, "M04", accepted)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range got {
		if !slices.Contains(removed, any(attempt.Relative)) {
			t.Fatalf("очистка не удалила названную %s: %v", attempt.Relative, removed)
		}
	}
	for _, kept := range []string{"M04-attempt-06", "M05-attempt-01"} {
		if _, err := os.Stat(filepath.Join(batches, kept)); err != nil {
			t.Fatalf("очистка удалила %s: %v", kept, err)
		}
	}

	if _, err := production.AcceptCleanupFor(project, "../M04", accepted); err == nil {
		t.Fatal("неверный код плана принят")
	}
}
