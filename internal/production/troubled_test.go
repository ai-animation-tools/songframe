package production

import (
	"context"
	"os"
	"path/filepath"
	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/shotstatus"
	"testing"
)

// TestLocalStatusProblemsStaySeparate сохраняет подробную проблему материалов на пакете,
// но общий статус берёт из лёгкой сводки документов. Предметные проверки сервиса не ослабляются.
func TestLocalStatusProblemsStaySeparate(t *testing.T) {
	for _, state := range []string{StateProgress, StateOutdated, StateUnknown} {
		root := t.TempDir()
		pkg := &PackageView{Shot: "M08", Relative: "plan/batches/M08-attempt-01", StageLabel: "ожидает решения", workflow: dynvalue.NewObject(), Problems: []string{"непригодный материал"}}
		shot, err := shotProduction(root, map[string]any{"id": "M08"}, "M08", []*PackageView{pkg}, nil, 30, acceptance.Result{}, "", shotstatus.ShotState{State: state, SelectedPath: pkg.Relative})
		if err != nil {
			t.Fatal(err)
		}
		if shot.State != state || len(shot.Packages[0].Problems) != 1 {
			t.Fatalf("утрачен статус или причина: %+v", shot)
		}
	}
}

// TestAcceptanceBlocksLiveNeighbour проверяет обе приёмки до чтения медиа: живой сосед
// на подготовке ещё не обязан иметь attempt.json, но его папку нельзя отдавать очистке.
func TestAcceptanceBlocksLiveNeighbour(t *testing.T) {
	root := t.TempDir()
	accepted := filepath.Join(root, "plan", "batches", "M07-attempt-01")
	neighbour := filepath.Join(root, "plan", "batches", "M07-attempt-02")
	for _, dir := range []string{accepted, neighbour} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "workflow.json"), []byte(`{"shot":"M07"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	gate := make(chan struct{})
	defer close(gate)
	info, err := manager.Start(jobs.Spec{Kind: jobs.KindTool, Title: "Подставное получение", Project: root, Steps: []jobs.Step{{Tool: "test", Run: func(ctx context.Context, _ *jobs.StepContext) error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown(context.Background(), "конец теста")
	service := New(Options{Jobs: manager})
	service.packageJobs[neighbour] = info.ID
	for _, accept := range []func() error{
		func() error { _, err := service.Accept(root, "M07", accepted, AcceptOptions{}); return err },
		func() error { _, err := service.AcceptStatic(root, "M07", accepted, false, nil); return err },
	} {
		if err := accept(); err == nil || err.Error() != textPackageBusy {
			t.Fatalf("живой сосед не заблокировал приёмку: %v", err)
		}
	}
	// Отметка приёмки за планом закрывает и запуск новых соседних операций.
	service.shotJobs[shotKey(root, "M07")] = info.ID
	if _, release, err := service.claim(root, neighbour); err == nil {
		release()
		t.Fatal("новая операция пересекла приёмку")
	}
}
