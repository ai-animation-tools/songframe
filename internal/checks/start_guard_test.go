package checks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// guardWait ждёт только синтетическое задание: тест не запускает предметные инструменты.
func guardWait(t *testing.T, manager *jobs.Manager, id string) jobs.Info {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info, err := manager.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// TestRunRejects проверяет отказ до запуска инструмента. Следующая известная
// проверка должна пройти на том же сервисе и вызвать только свой инструмент.
func TestRunRejects(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(filepath.Join(root, "profile"), jobs.Options{SkipRestore: true})
	service := New(manager)
	var calls atomic.Int32
	service.run = func(path, tool string, args []string) (tools.Result, error) {
		calls.Add(1)
		if path != project || tool != "lint_registry" || len(args) != 1 || args[0] != "--strict" {
			t.Errorf("неверный вызов: %q %q %v", path, tool, args)
		}
		code := 0
		return tools.Result{Code: &code}, nil
	}
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	const id ID = "bogus"
	job, err := service.Run(project, id, Options{})
	var unknown *unknownCheckError
	if !errors.As(err, &unknown) || unknown.id != id {
		t.Fatalf("причина отказа для %q: %T %v", id, err, err)
	}
	if err.Error() != textUnknownCheck(string(id)) || strings.Count(err.Error(), string(id)) != 1 {
		t.Fatalf("сообщение потеряло ID проверки: %v", err)
	}
	if job.ID != "" || len(manager.List()) != 0 || calls.Load() != 0 {
		t.Fatalf("отказ создал задание или вызвал инструмент: %q, вызовов %d", job.ID, calls.Load())
	}
	if after, err := golden.TreeDigest(root); err != nil || after != before {
		t.Fatalf("отказ изменил проект или профиль: %v", err)
	}
	job, err = service.Run(project, Lint, Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	if done := guardWait(t, manager, job.ID); done.Status != jobs.StatusDone || calls.Load() != 1 || len(manager.List()) != 1 {
		t.Fatalf("проверка после отказа: %+v, вызовов %d", done, calls.Load())
	}
}

// TestChecksStartGuardDoubleClick одновременно нажимает все входы сервиса и не допускает второго задания.
func TestChecksStartGuardDoubleClick(t *testing.T) {
	for _, entry := range []string{"run", "all", "views"} {
		t.Run(entry, func(t *testing.T) {
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			service := New(manager)
			release := make(chan struct{})
			service.run = func(string, string, []string) (tools.Result, error) {
				<-release
				code := 0
				return tools.Result{Code: &code}, nil
			}
			project := t.TempDir()
			start := func() (jobs.Info, error) {
				switch entry {
				case "run":
					return service.Run(project, Lint, Options{})
				case "all":
					return service.RunAll(project, Options{})
				default:
					return service.UpdateViews(project)
				}
			}
			var group sync.WaitGroup
			results := make(chan error, 2)
			barrier := make(chan struct{})
			for range 2 {
				group.Add(1)
				go func() { defer group.Done(); <-barrier; _, err := start(); results <- err }()
			}
			close(barrier)
			group.Wait()
			close(results)
			var accepted, rejected int
			for err := range results {
				if err == nil {
					accepted++
				} else if err.Error() == textCheckStillRunning {
					rejected++
				} else {
					t.Error(err)
				}
			}
			list := manager.List()
			close(release)
			for _, job := range list {
				guardWait(t, manager, job.ID)
			}
			if accepted != 1 || rejected != 1 || len(list) != 1 {
				t.Fatalf("принято %d, отклонено %d, заданий %d", accepted, rejected, len(list))
			}
			// Завершение освобождает тот же вход, без нового сервиса и сброса менеджера.
			job, err := start()
			if err != nil {
				t.Fatal(err)
			}
			if done := guardWait(t, manager, job.ID); done.Status != jobs.StatusDone {
				t.Fatalf("повтор: %+v", done)
			}
		})
	}
}

// TestChecksStartGuardProjectAndKinds проверяет занятость своего проекта и независимость чужих заданий.
func TestChecksStartGuardProjectAndKinds(t *testing.T) {
	for _, kind := range []jobs.Kind{jobs.KindCheck, jobs.KindTool, jobs.KindReview} {
		for _, sameProject := range []bool{false, true} {
			t.Run(string(kind)+map[bool]string{true: "-same", false: "-other"}[sameProject], func(t *testing.T) {
				manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
				service := New(manager)
				service.run = func(string, string, []string) (tools.Result, error) { code := 0; return tools.Result{Code: &code}, nil }
				project := t.TempDir()
				other := t.TempDir()
				if sameProject {
					other = project
				}
				release := make(chan struct{})
				blocked, err := manager.Start(jobs.Spec{Kind: kind, Title: "Подставное задание", Project: other, Steps: []jobs.Step{{Tool: "stub", Run: func(context.Context, *jobs.StepContext) error { <-release; return nil }}}})
				if err != nil {
					t.Fatal(err)
				}
				job, err := service.UpdateViews(project)
				close(release)
				guardWait(t, manager, blocked.ID)
				wantBlocked := sameProject && kind != jobs.KindReview
				if wantBlocked {
					if err == nil || err.Error() != textCheckStillRunning || len(manager.List()) != 1 {
						t.Fatalf("ожидался отказ без задания: %+v %v", job, err)
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					guardWait(t, manager, job.ID)
				}
			})
		}
	}
}

// TestChecksStartGuardAfterFailure сохраняет возможность нового запуска после отказа журнала и шага.
func TestChecksStartGuardAfterFailure(t *testing.T) {
	state := t.TempDir()
	manager := jobs.New(state, jobs.Options{SkipRestore: true})
	service := New(manager)
	service.run = func(string, string, []string) (tools.Result, error) {
		return tools.Result{}, errors.New("Подставной отказ шага")
	}
	path := filepath.Join(state, "jobs")
	if err := os.WriteFile(path, []byte("барьер регистрации"), 0600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if _, err := service.RunAll(project, Options{}); err == nil || len(manager.List()) != 0 {
		t.Fatalf("ошибка регистрации: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		job, err := service.Run(project, Lint, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if done := guardWait(t, manager, job.ID); done.Status != jobs.StatusFailed {
			t.Fatalf("исход шага: %+v", done)
		}
	}
}
