package savedlooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
)

// TestLocalReportDistinguishesUnknownAndUnbound разделяет известное отсутствие привязок и
// отсутствие библиотеки у связанного проекта; в обоих случаях список аккаунта не запрашивается.
func TestLocalReportDistinguishesUnknownAndUnbound(t *testing.T) {
	f := newCacheFixture(t)
	report, known, err := f.store.LocalReport(mediatest.ID, f.project)
	if err != nil || !known || len(report.States) != 1 || report.States[0].Status != StatusNone || len(report.Looks) != 0 || f.lists() != 0 {
		t.Fatalf("Без привязок: %+v, известно %t, ошибка %v", report, known, err)
	}
	if err := f.store.Bind(mediatest.ID, Binding{Account: "account", Project: f.project, Reference: "hero", Look: "look", Images: []string{"h1", "h2"}}); err != nil {
		t.Fatal(err)
	}
	if _, known, err := f.store.LocalReport(mediatest.ID, f.project); err != nil || known || f.lists() != 0 {
		t.Fatalf("Без библиотеки: известно %t, ошибка %v", known, err)
	}
}

// TestLocalReportUsesCurrentBindingsWithoutList пересчитывает фактический ID и состояние образа
// по последней библиотеке и текущей описи, не обновляя даже просроченную память через провайдера.
func TestLocalReportUsesCurrentBindingsWithoutList(t *testing.T) {
	f := newCacheFixture(t)
	bind := func(look string) {
		t.Helper()
		if err := f.store.Bind(mediatest.ID, Binding{Account: "account", Project: f.project, Reference: "hero", Look: look, Images: []string{"h1", "h2"}}); err != nil {
			t.Fatal(err)
		}
	}
	bind("first")
	library := mediaapi.SavedLookLibrary{Account: "account", Looks: []mediaapi.SavedLook{{ID: "first", Name: "Первый"}, {ID: "second", Name: "Второй"}}}
	f.store.remember(mediatest.ID, library, f.clock.Add(-24*time.Hour))
	library.Looks[0].Name = "Испорченная исходная копия"
	check := func(look, status string) Report {
		t.Helper()
		report, known, err := f.store.LocalReport(mediatest.ID, f.project)
		if err != nil || !known || report.Account != "account" || len(report.States) != 1 || report.States[0].Look != look || report.States[0].Status != status || f.lists() != 0 {
			t.Fatalf("Локальный отчёт: %+v, известно %t, ошибка %v", report, known, err)
		}
		return report
	}
	report := check("first", StatusReady)
	if report.States[0].Name != "Первый" {
		t.Fatal("Память библиотеки зависит от исходной копии.")
	}
	report.Looks[0].ID = "changed"
	report.States[0].Name = "changed"
	report.States[0].Matches = append(report.States[0].Matches, "changed")
	if again := check("first", StatusReady); again.States[0].Name != "Первый" || again.Looks[0].ID != "first" || len(again.States[0].Matches) != 1 {
		t.Fatal("Правка отчёта изменила память библиотеки или привязок.")
	}
	bind("second")
	check("second", StatusReady)
	writeManifest(t, f.project, map[string][]string{"hero": {"h1", "h3"}})
	check("second", StatusStale)
	f.store.RemoveLook(mediatest.ID, "account", "second")
	check("second", StatusMissing)
	if err := f.store.Unbind(mediatest.ID, "account", f.project, "hero"); err != nil {
		t.Fatal(err)
	}
	report, known, err := f.store.LocalReport(mediatest.ID, f.project)
	if err != nil || !known || len(report.Looks) != 0 || report.States[0].Status != StatusNone || f.lists() != 0 {
		t.Fatalf("После отвязки: %+v, известно %t, ошибка %v", report, known, err)
	}
}

// TestLocalReportRejectsDamagedLocalInputs не выдаёт повреждение описи или привязок за известное
// отсутствие образов; проверка остаётся полностью локальной.
func TestLocalReportRejectsDamagedLocalInputs(t *testing.T) {
	for _, damaged := range []string{"manifest", "bindings"} {
		t.Run(damaged, func(t *testing.T) {
			f := newCacheFixture(t)
			path := filepath.Join(f.project, "source", "manifest.json")
			if damaged == "bindings" {
				path = f.store.path(mediatest.ID)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, known, err := f.store.LocalReport(mediatest.ID, f.project); err == nil || known || f.lists() != 0 {
				t.Fatalf("Повреждение %s: известно %t, ошибка %v", damaged, known, err)
			}
		})
	}
}
