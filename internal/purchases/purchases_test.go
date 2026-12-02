package purchases

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Средняя цена баланса: годовая подписка приходит долями по месяцам, пакет пополняет баланс и
// живёт, пока не потрачен; трата сверх баланса — по текущей цене с пометкой; до первой покупки и
// без даты цены нет; у каждого сервиса свой баланс, доллары — по номиналу.
func TestValue(t *testing.T) {
	list := []Purchase{
		{Date: "2026-11-16", Kind: KindYearly, Provider: "test", Unit: UnitCredits, USD: 240, Units: 42000},
		{Date: "2026-11-20", Kind: KindOnce, Provider: "test", Unit: UnitCredits, USD: 70, Units: 3500},
		{Date: "2026-11-10", Kind: KindOnce, Unit: UnitRUB, USD: 10, Units: 1000},
	}
	spends := []Spend{
		{At: "2026-11-15T10:00:00Z", Provider: "test", Unit: UnitCredits, Amount: 100},
		{At: "2026-11-16T10:00:00Z", Provider: "test", Unit: UnitCredits, Amount: 3000},
		{At: "2026-11-21T10:00:00Z", Provider: "test", Unit: UnitCredits, Amount: 2000},
		{At: "2026-11-25T10:00:00Z", Provider: "test", Unit: UnitCredits, Amount: 3000},
		{At: "", Provider: "test", Unit: UnitCredits, Amount: 50},
		{At: "2026-11-01T00:00:00Z", Unit: UnitRUB, Amount: 300},
		{At: "2026-12-01T00:00:00Z", Unit: UnitRUB, Amount: 300},
		{At: "2026-12-01T00:00:00Z", Provider: "other", Unit: UnitCredits, Amount: 10},
		{At: "", Unit: UnitUSD, Amount: 12},
	}
	// 16.11: 3500 кр. за $20 → 3000 кр. = $17.14, остаток 500 кр. за $2.86; 20.11 пакет 3500 за $70 →
	// 4000 кр. за $72.86 (0.0182 $/кр.); 21.11: 2000 кр. = $36.43, остаток 2000 за $36.43;
	// 25.11: 3000 кр. — 2000 из баланса, 1000 сверх него, всё по 0.0182.
	price := 72.857142857142857 / 4000
	want := []Valuation{
		{},
		{USD: 3000 * 20.0 / 3500, OK: true},
		{USD: 2000 * price, OK: true},
		{USD: 3000 * price, OK: true, Estimated: true},
		{},
		{},
		{USD: 3, OK: true},
		{},
		{USD: 12, OK: true},
	}
	got := Value(list, spends)
	for index := range want {
		if got[index].OK != want[index].OK || got[index].Estimated != want[index].Estimated || math.Abs(got[index].USD-want[index].USD) > 1e-6 {
			t.Errorf("трата %d: %+v, нужно %+v", index, got[index], want[index])
		}
	}
}

// Месяц от дня покупки в коротком месяце заканчивается его последним днём.
func TestAddMonths(t *testing.T) {
	day := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	if got := AddMonths(day, 1).Format(time.DateOnly); got != "2026-02-28" {
		t.Fatalf("31 января + месяц: %s", got)
	}
	if got := AddMonths(day, 12).Format(time.DateOnly); got != "2027-01-31" {
		t.Fatalf("31 января + год: %s", got)
	}
}

// Сохранение проверяет покупки, назначает ID и читается обратно; повреждённый файл — ошибка.
func TestStoreSaveAndList(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("пустой: %v %v", list, err)
	}
	for _, bad := range []Purchase{
		{Date: "2026-11", Kind: KindOnce, Provider: "test", Unit: UnitCredits, USD: 1, Units: 1},
		{Date: "2026-11-16", Kind: "weekly", Provider: "test", Unit: UnitCredits, USD: 1, Units: 1},
		{Date: "2026-11-16", Kind: KindOnce, Unit: UnitCredits, USD: 1, Units: 1},
		{Date: "2026-11-16", Kind: KindYearly, Unit: UnitRUB, USD: 1, Units: 1},
		{Date: "2026-11-16", Kind: KindOnce, Provider: "test", Unit: UnitCredits, USD: 0, Units: 1},
	} {
		if _, err := store.Save([]Purchase{bad}); err == nil {
			t.Fatalf("принята покупка %+v", bad)
		}
	}
	saved, err := store.Save([]Purchase{
		{Date: "2026-12-10", Kind: KindOnce, Provider: "test", Unit: UnitCredits, USD: 50, Units: 3500},
		{Date: "2026-11-16", Kind: KindYearly, Provider: "test", Unit: UnitCredits, USD: 200, Units: 42000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved[0].Date != "2026-11-16" || saved[0].ID == "" {
		t.Fatalf("сохранено %+v", saved)
	}
	list, err := store.List()
	if err != nil || len(list) != 2 || list[0].ID != saved[0].ID {
		t.Fatalf("прочитано %+v %v", list, err)
	}
	if err := os.WriteFile(filepath.Join(dir, File), []byte(`{"schema_version":1,"purchases":[{"date":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(); err == nil {
		t.Fatal("повреждённый файл прочитан")
	}
}
