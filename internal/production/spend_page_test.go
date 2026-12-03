package production

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/mediaproviders"
	"songframe/internal/purchases"
	"songframe/internal/spend"
)

// Страница «Расход»: запись удалённой попытки плана — потерянное с частью сценария, кастинг и
// строка вне приложения — свои статусы; доллары — по средней цене баланса покупок, без даты — нет.
// CSV содержит выбранные строки в заданном порядке.
func TestSpendPage(t *testing.T) {
	project := t.TempDir()
	plan := filepath.Join(project, "plan")
	if err := os.MkdirAll(plan, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"scenes.json": `{"sequences":[{"id":"intro","title":"Вступление"}],"scenes":[{"id":"M01","sequence":"intro"}]}`,
		"spend.json": `{"schema_version":1,"entries":[` +
			`{"shot":"M01","attempt":"plan/batches/M01-a","kind":"video","provider":"test","request_sha256":"v1","generation_id":"g1","status":"sent","amount":40,"unit":"credits","at":"2026-11-20T10:00:00Z"},` +
			`{"shot":"M01","attempt":"plan/batches/M01-b","kind":"video","provider":"test","request_sha256":"v2","generation_id":"g2","status":"sent","amount":40,"unit":"credits"},` +
			`{"shot":"","attempt":"plan/reference-images/R1/request","kind":"image","provider":"test","request_sha256":"c1","generation_id":"i1","status":"sent","amount":4,"unit":"credits","at":"2026-12-02T09:00:00Z","source":"casting","note":"Портрет"},` +
			`{"shot":"","attempt":"","kind":"video","provider":"","request_sha256":"","generation_id":null,"status":"manual","amount":300,"unit":"RUB","at":"2026-10-05T00:00:00Z","source":"outside","note":"проба на сайте","id":"o1","user_amount":true}]}`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(plan, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	page, err := SpendPageFor(project, []purchases.Purchase{
		{Date: "2026-11-01", Kind: purchases.KindOnce, Provider: "test", Unit: purchases.UnitCredits, USD: 100, Units: 10000},
		{Date: "2026-10-01", Kind: purchases.KindOnce, Unit: purchases.UnitRUB, USD: 3, Units: 300},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 4 || len(page.Parts) != 1 || !page.HasPurchases {
		t.Fatalf("страница %+v", page)
	}
	byStatus := map[string]SpendRow{}
	for _, row := range page.Rows[2:] {
		byStatus[row.Status] = row
	}
	first, second, casting, outside := page.Rows[0], page.Rows[1], byStatus[SpendCasting], byStatus[SpendOutside]
	if first.Status != SpendLost || first.Part != "intro" || first.USD == nil || *first.USD != 0.4 {
		t.Fatalf("первая %+v", first)
	}
	if second.USD != nil || second.At != "" {
		t.Fatalf("без даты %+v", second)
	}
	if casting.Status != SpendCasting || casting.USD == nil || *casting.USD != 0.04 {
		t.Fatalf("кастинг %+v", casting)
	}
	if outside.Status != SpendOutside || outside.OutsideID != "o1" || outside.Outside == nil || outside.Outside.Date != "2026-10-05" || outside.USD == nil || *outside.USD != 3 {
		t.Fatalf("вне приложения %+v", outside)
	}
	data, err := SpendCSV(page, []string{outside.ID, first.ID, "нет-такой"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "2026-10-05,,,видео,вне приложения,вне приложения,,300,₽,,3.00,,проба на сайте") ||
		!strings.HasPrefix(lines[2], "2026-11-20,M01,Вступление,видео,план,потеряно,test,40,кредиты,,0.40,,") {
		t.Fatalf("CSV:\n%s", data)
	}
}

// Кредиты своего видео (ручной провайдер) считаются по единственному сервису с купленными
// кредитами; при нескольких таких сервисах суммы в долларах нет.
func TestValueRowsManualCredits(t *testing.T) {
	amount, unit := 90.0, "credits"
	entries := []spend.Entry{{Shot: "M01", Attempt: "plan/batches/M01-c", Kind: "video", Provider: "manual", Status: spend.StatusManual,
		Amount: &amount, Unit: &unit, UserAmount: true, At: "2026-11-21T00:00:00Z"}}
	value := func(list []purchases.Purchase) *float64 {
		rows := []SpendRow{rowOf(entries[0])}
		valueRows(rows, entries, list)
		return rows[0].USD
	}
	one := []purchases.Purchase{{Date: "2026-11-20", Kind: purchases.KindOnce, Provider: "test", Unit: purchases.UnitCredits, USD: 100, Units: 10000}}
	if usd := value(one); usd == nil || *usd != 0.9 {
		t.Fatalf("один сервис: %v", usd)
	}
	two := append(one, purchases.Purchase{Date: "2026-11-20", Kind: purchases.KindOnce, Provider: "other", Unit: purchases.UnitCredits, USD: 1, Units: 1})
	if usd := value(two); usd != nil {
		t.Fatalf("два сервиса: %v", *usd)
	}
}

// Сервис траты сравнивается с покупками по id реестра: «Kling» в журнале и kling в покупке — один
// баланс.
func TestValueRowsProviderCase(t *testing.T) {
	restore := mediaproviders.Register("test", mediaproviders.Info{Title: "Test", Kinds: []string{mediaproviders.Video}, Paid: true})
	defer restore()
	amount, unit := 100.0, "credits"
	entries := []spend.Entry{{Shot: "M01", Attempt: "assets/shots/M01", Kind: "video", Provider: " Test", Status: spend.StatusManual,
		Amount: &amount, Unit: &unit, At: "2026-11-21T00:00:00Z"}}
	rows := []SpendRow{rowOf(entries[0])}
	valueRows(rows, entries, []purchases.Purchase{{Date: "2026-11-20", Kind: purchases.KindOnce, Provider: "test", Unit: purchases.UnitCredits, USD: 100, Units: 10000}})
	if rows[0].USD == nil || *rows[0].USD != 1 {
		t.Fatalf("сумма %v", rows[0].USD)
	}
}

// Сумма в долларах сверх купленного баланса отмечается в CSV отдельной колонкой «$ по оценке»,
// не путаясь с «Оценкой» — неизвестным списанием сервиса.
func TestSpendCSVUSDEstimated(t *testing.T) {
	amount, usd, unit := 50.0, 0.75, "credits"
	page := SpendPage{Rows: []SpendRow{{ID: "a", Shot: "M02", Kind: "video", Source: "plan", Status: SpendAccepted, Amount: &amount, Unit: &unit,
		USD: &usd, USDEstimated: true, At: "2026-11-22T00:00:00Z"}}}
	data, err := SpendCSV(page, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `,"Сумма, $",$ по оценке,Примечание`) ||
		lines[1] != "2026-11-22,M02,,видео,план,принято,,50,кредиты,,0.75,да," {
		t.Fatalf("CSV:\n%s", data)
	}
}
