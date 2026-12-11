package montage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// TestMontageExportSessionProjects проверяет повторное открытие, изоляцию проектов,
// отсутствие записи при чтении и отсутствие восстановления в новом сервисе.
func TestMontageExportSessionProjects(t *testing.T) {
	root, draft := revisionProject(t)
	other, otherDraft := revisionProject(t)
	starter := &fakeJobs{}
	service := NewWithRunner(starter, func(context.Context, string, string, []string) (tools.Result, error) {
		t.Fatal("Starter не должен исполнять инструмент")
		return tools.Result{}, nil
	})
	initial, err := service.ViewProject(root)
	if err != nil || initial.LastExport != nil {
		t.Fatalf("начальный каталог: %+v %v", initial, err)
	}
	encoded, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["lastExport"]; exists {
		t.Fatal("каталог без экспорта изменил прежний DTO")
	}
	first, err := service.Export(root, draft)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Export(other, otherDraft)
	if err != nil {
		t.Fatal(err)
	}
	before := treeText(t, root)
	for _, key := range []string{root, filepath.Join(root, "plan", "..")} {
		view, err := service.ViewProject(key)
		if err != nil || view.LastExport == nil || view.LastExport.Job.ID != first.Job.ID || view.LastExport.Video != first.Video {
			t.Fatalf("повторное открытие: %+v %v", view, err)
		}
		// Возвращённый DTO не должен менять саму связь в сервисе.
		view.LastExport.Video = "чужой.mp4"
	}
	if !reflect.DeepEqual(before, treeText(t, root)) {
		t.Fatal("чтение каталога переписало проект")
	}
	view, err := service.ViewProject(other)
	if err != nil || view.LastExport == nil || view.LastExport.Job.ID != second.Job.ID || view.LastExport.Video != second.Video {
		t.Fatalf("другой проект: %+v %v", view, err)
	}
	reset, err := New(starter).ViewProject(root)
	if err != nil || reset.LastExport != nil {
		t.Fatalf("новый сеанс восстановил экспорт: %+v %v", reset, err)
	}
}

// sessionStarter позволяет отказать именно в начальной регистрации; исполнение шагов
// отсутствует, поэтому тест не зависит от инструментов и длительности фонового задания.
type sessionStarter struct {
	fakeJobs
	fail bool
}

func (s *sessionStarter) Start(spec jobs.Spec) (jobs.Info, error) {
	if s.fail {
		return jobs.Info{}, errors.New("Не удалось записать начальный журнал.")
	}
	return s.fakeJobs.Start(spec)
}

// TestMontageExportSessionLatest заменяет связь только при успешном запуске и проверяет
// канонический каталог через ссылку; ошибочный черновик также не стирает прежний экспорт.
func TestMontageExportSessionLatest(t *testing.T) {
	root, draft := revisionProject(t)
	starter := &sessionStarter{}
	service := New(starter)
	first, err := service.Export(root, draft)
	if err != nil {
		t.Fatal(err)
	}
	starter.fail = true
	if _, err := service.Export(root, draft); err == nil {
		t.Fatal("начальная регистрация не отказала")
	}
	if _, err := service.Export(root, nil); err == nil {
		t.Fatal("неверный черновик принят")
	}
	view, err := service.ViewProject(root)
	if err != nil || view.LastExport == nil || view.LastExport.Job.ID != first.Job.ID || view.LastExport.Video != first.Video {
		t.Fatalf("отказ стёр предыдущую связь: %+v %v", view, err)
	}
	starter.fail = false
	second, err := service.Export(root, draft)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "проект-ссылка")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("ссылки недоступны: %v", err)
	}
	view, err = service.ViewProject(alias)
	if err != nil || view.LastExport == nil || view.LastExport.Job.ID != second.Job.ID || view.LastExport.Video != second.Video || second.Video == first.Video {
		t.Fatalf("последний экспорт через ссылку: %+v %v", view, err)
	}
}

// TestMontageExportSessionJobStates читает фактический менеджер после running и после
// каждого конечного исхода. Runner полностью подставной; MP4 здесь содержит только текст.
func TestMontageExportSessionJobStates(t *testing.T) {
	for _, outcome := range []string{"done", "failed", "cancelled", "done-before-read"} {
		t.Run(outcome, func(t *testing.T) {
			status := jobs.StatusDone
			if outcome == "failed" || outcome == "cancelled" {
				status = jobs.StatusFailed
			}
			root, draft := revisionProject(t)
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			runner := revisionRunner(t, root, nil)
			service := NewWithRunner(manager, func(ctx context.Context, project, tool string, args []string) (tools.Result, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return tools.Result{}, ctx.Err()
				}
				if outcome == "failed" {
					return tools.Result{}, errors.New("Подставной отказ сборки.")
				}
				return runner(ctx, project, tool, args)
			})
			result, err := service.Export(root, draft)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("подставной исполнитель не запущен")
			}
			if outcome != "done-before-read" {
				view, err := service.ViewProject(root)
				if err != nil || view.LastExport == nil || view.LastExport.Job.Status != jobs.StatusRunning {
					t.Fatalf("идущее задание: %+v %v", view, err)
				}
			}
			if outcome == "cancelled" {
				manager.Cancel(result.Job.ID, "Остановлено тестом.")
			} else {
				unblock()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			final, err := manager.Wait(ctx, result.Job.ID)
			if err != nil || final.Status != status {
				t.Fatalf("завершение: %+v %v", final, err)
			}
			before := treeText(t, root)
			view, err := service.ViewProject(root)
			if err != nil || view.LastExport == nil || view.LastExport.Job.Status != status || view.LastExport.Video != result.Video || !reflect.DeepEqual(view.LastExport.Job, final) {
				t.Fatalf("конечный снимок: %+v %v", view, err)
			}
			if !reflect.DeepEqual(before, treeText(t, root)) {
				t.Fatal("чтение конечного задания переписало проект")
			}
		})
	}
}

// TestMontageExportSessionConcurrent наблюдает каталог одновременно с последовательными
// запусками; адресный -race проверяет общую карту, не исполняя ни одного инструмента.
func TestMontageExportSessionConcurrent(t *testing.T) {
	root, draft := revisionProject(t)
	service := New(&fakeJobs{})
	var readers sync.WaitGroup
	for range 3 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 12 {
				if _, err := service.ViewProject(root); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	for range 4 {
		if _, err := service.Export(root, draft); err != nil {
			t.Error(err)
		}
	}
	readers.Wait()
}
