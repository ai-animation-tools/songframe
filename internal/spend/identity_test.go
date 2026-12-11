package spend

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPaidIdentityKeepsRepeat проверяет две оплаты одинакового запроса, найденный номер
// и отказ от второй отправки: ни один переход не меняет сумму первой генерации.
func TestPaidIdentityKeepsRepeat(t *testing.T) {
	root := t.TempDir()
	first, second := "plan/batches/M02-attempt-01", "plan/batches/M02-attempt-02"
	request(t, root, first+"/request", "M02", "video", sent("same", "first", 10))
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, first)); err != nil {
		t.Fatal(err)
	}
	request(t, root, second+"/request", "M02", "video", map[string]any{"status": "submission_unknown", "request_sha256": "same", "quoted_credits": 12})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	if got := entries(t, root); len(got) != 2 {
		t.Fatalf("повтор заменил оплату: %+v", got)
	}
	request(t, root, second+"/request", "M02", "video", sent("same", "second", 12))
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	got := entries(t, root)
	if len(got) != 2 || got[0].GenerationID == nil || *got[0].GenerationID != "first" || *got[0].Amount != 10 || got[1].GenerationID == nil || *got[1].GenerationID != "second" || *got[1].Amount != 12 {
		t.Fatalf("найденный номер: %+v", got)
	}
	third := "plan/batches/M02-attempt-03/request"
	request(t, root, third, "M02", "video", map[string]any{"status": "submitting", "request_sha256": "same"})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	request(t, root, third, "M02", "video", map[string]any{"status": "prepared", "request_sha256": "same"})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	if got := entries(t, root); len(got) != 2 {
		t.Fatalf("not_created затронул оплаты: %+v", got)
	}
}

// TestPaidManualResultKeepsQuote сохраняет платную отправку после ручной загрузки
// найденного результата: это оценённая оплата сервиса, а не видео вне приложения.
func TestPaidManualResultKeepsQuote(t *testing.T) {
	root := t.TempDir()
	dir := "plan/batches/M02-attempt-01/request"
	request(t, root, dir, "M02", "video", map[string]any{"status": "submission_unknown", "request_sha256": "same", "quoted_credits": 10})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	request(t, root, dir, "M02", "video", map[string]any{"status": "downloaded", "request_sha256": "same", "quoted_credits": 10, "manual_result": true})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	got := entries(t, root)
	if len(got) != 1 || got[0].Status != StatusSent || !got[0].Estimated || got[0].Amount == nil || *got[0].Amount != 10 {
		t.Fatalf("ручной результат потерял оплату: %+v", got)
	}
}

// TestSpendEditExactAttempt проверяет точный адрес суммы и даты у одинаковых запросов.
// Ссылка с другим провайдером или появившимся номером должна устареть, а не выбрать соседа.
func TestSpendEditExactAttempt(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"plan/batches/M02-attempt-01", "plan/batches/M02-attempt-02"} {
		request(t, root, dir+"/request", "M02", "video", map[string]any{"status": "downloaded", "request_sha256": "same", "manual_generation": map[string]any{}})
	}
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	list, _ := readJournal(root)
	for i := range list {
		list[i].At = ""
	}
	if err := write(root, list); err != nil {
		t.Fatal(err)
	}
	ref := Ref{Shot: "M02", Attempt: "plan/batches/M02-attempt-02", Kind: "video", Provider: "нет-такого", RequestSHA256: "same"}
	amount := 50.0
	if err := SetAmount(root, ref, &amount, "credits"); err != nil {
		t.Fatal(err)
	}
	if err := SetDate(root, ref, "2026-01-02"); err != nil {
		t.Fatal(err)
	}
	got := entries(t, root)
	if len(got) != 2 || got[0].Amount != nil || got[0].At != "" || got[1].Amount == nil || *got[1].Amount != 50 || got[1].At != "2026-01-02T00:00:00Z" {
		t.Fatalf("правка другой записи: %+v", got)
	}
	ref.Provider = "другой"
	if SetAmount(root, ref, &amount, "credits") == nil {
		t.Fatal("неверный провайдер принят")
	}
	ref.Provider = "нет-такого"
	ref.GenerationID = ptr("found")
	if SetAmount(root, ref, &amount, "credits") == nil {
		t.Fatal("устаревший номер принят")
	}
}

// TestReferenceArchiveIdentity восстанавливает одинаковые запросы разных референсов
// и неизвестный исход без квитанции окна; чтение не создаёт журнал, повторное сохранение
// обновляет только найденный номер, дату и ручную цену оставляет своей строке.
func TestReferenceArchiveIdentity(t *testing.T) {
	root := t.TempDir()
	first := "plan/reference-images/one/image-jobs/attempt/request"
	second := "plan/reference-images/two/image-jobs/attempt/request"
	for _, dir := range []string{first, second} {
		request(t, root, dir, "M00", "image", map[string]any{"status": "submission_unknown", "request_sha256": "same"})
		path := filepath.Join(root, filepath.FromSlash(dir), "request.json")
		if err := os.WriteFile(path, []byte(`{"shot":"M00","kind":"image","provider":"нет-такого","prompt":{"path":"prompt.txt"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(dir), "prompt.txt"), []byte("Предмет на столе\nДетали"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list := entries(t, root)
	if len(list) != 2 || list[0].Note != "Предмет на столе" || list[0].Shot != "" {
		t.Fatalf("расход архива: %+v", list)
	}
	if _, err := os.Stat(filepath.Join(root, File)); !os.IsNotExist(err) {
		t.Fatal("Entries записал журнал")
	}
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	ref := Ref{Attempt: first, Kind: "image", Provider: "нет-такого", RequestSHA256: "same"}
	amount := 8.0
	if err := SetAmount(root, ref, &amount, "RUB"); err != nil {
		t.Fatal(err)
	}
	before := entries(t, root)[0]
	request(t, root, first, "M00", "image", sent("same", "found", nil))
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	list = entries(t, root)
	if len(list) != 2 || list[0].GenerationID == nil || *list[0].GenerationID != "found" || list[0].Amount == nil || *list[0].Amount != 8 || list[0].At != before.At || list[0].Note != before.Note {
		t.Fatalf("найденный номер заменил соседнюю оплату: %+v", list)
	}
	if err := SetAmount(root, ref, &amount, "RUB"); err == nil {
		t.Fatal("устаревшая ссылка без номера принята")
	}
	request(t, root, second, "M00", "image", map[string]any{"status": "prepared", "request_sha256": "same"})
	if err := Sync(root); err != nil {
		t.Fatal(err)
	}
	if list := entries(t, root); len(list) != 1 || list[0].GenerationID == nil {
		t.Fatalf("not_created потерял найденную оплату: %+v", list)
	}
}
