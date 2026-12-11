package productionworkflow

import (
	"context"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/providers"
	"songframe/internal/tools"
)

// snapshotCapabilitiesRules ограничивает видимые агенту команды, чтобы смена скрытого
// объявления не устаревала предложение. Остальные правила берутся у подставного провайдера.
type snapshotCapabilitiesRules struct{ requestRules }

// RequestRules задаёт видимые команды объявления и отказа без обращения к сервису.
func (snapshotCapabilitiesRules) RequestRules() mediaapi.RequestRules {
	rules := (requestRules{}).RequestRules()
	rules.DraftVideoCommands = []string{"image_to_video", "text_to_video"}
	return rules
}

// TestCapabilitiesSnapshotWithoutLooks проверяет смену фактически видимой модели независимо
// от образов: локальная сверка не запускает инструмент и отказывает при неизвестной памяти.
func TestCapabilitiesSnapshotWithoutLooks(t *testing.T) {
	t.Cleanup(mediaproviders.Register(mediatest.ID, mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Video}, Paid: true}))
	t.Cleanup(mediaadapters.Register(mediatest.ID, snapshotCapabilitiesRules{}))
	calls := 0
	model, hidden, problem := "first", "hidden-first", ""
	run := func(context.Context, string, string, []string) (tools.Result, error) {
		calls++
		code := 0
		return tools.Result{Code: &code, Stdout: `{"reports":[{"command":"image_to_video","models":{"` + model + `":{"arguments":{},"slots":{},"limits":{}}}},{"command":"hidden","models":{"` + hidden + `":{}}}],"problems":[{"command":"text_to_video","message":"` + problem + `"}]}`}, nil
	}
	settings, scene := dynvalue.NewObject(), dynvalue.NewObject()
	settings.Set("provider", mediatest.ID)
	c := &Context{Project: t.TempDir(), Settings: settings, Scene: scene}
	workflow := New(Options{Catalog: &providers.Catalogs{Run: run}})
	if _, err := workflow.capabilitiesSnapshot(c); err == nil || calls != 0 {
		t.Fatal("Неизвестный локальный каталог нельзя получать вызовом инструмента.")
	}
	// Отказы отдельных команд должны быть непустыми по контракту каталога.
	problem = "Первая проблема."
	reports, message := workflow.capabilities(context.Background(), c)
	first, err := workflow.capabilitiesSnapshot(c)
	if err != nil || len(reports) != 1 || first != capabilitiesDigest(reports, message) || calls != 1 {
		t.Fatalf("Свежий и локальный отбор различаются: %v, вызовов %d", err, calls)
	}
	model = "second"
	if hash, err := workflow.capabilitiesSnapshot(c); err != nil || hash != first || calls != 1 {
		t.Fatal("Локальная сверка самовольно запросила новую модель.")
	}
	workflow.capabilities(context.Background(), c)
	second, err := workflow.capabilitiesSnapshot(c)
	if err != nil || second == first || calls != 2 {
		t.Fatalf("Новая видимая модель не изменила снимок: %v, вызовов %d", err, calls)
	}
	hidden = "hidden-second"
	workflow.capabilities(context.Background(), c)
	if hash, err := workflow.capabilitiesSnapshot(c); err != nil || hash != second || calls != 3 {
		t.Fatal("Скрытая модель изменила значимый снимок.")
	}
	problem = "Другая проблема."
	workflow.capabilities(context.Background(), c)
	if hash, err := workflow.capabilitiesSnapshot(c); err != nil || hash == second || calls != 4 {
		t.Fatal("Видимая проблема не изменила снимок.")
	}
	restarted := New(Options{Catalog: &providers.Catalogs{Run: run}})
	if _, err := restarted.capabilitiesSnapshot(c); err == nil || calls != 4 {
		t.Fatal("Новый владелец памяти принял прежний каталог за известный или вызвал инструмент.")
	}
}
