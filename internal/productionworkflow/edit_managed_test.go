package productionworkflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/mediatest"
	"songframe/internal/projectfs"
)

// TestEditManagedLifecycle проверяет создание на синтетическом комплекте.
// Задержанный резчик подставной: журнал, отмена и снимок проверяются без медиапроцессов.
func TestEditManagedLifecycle(t *testing.T) {
	for _, mode := range []string{"готово", "отмена задания", "отмена вызова", "сбой резчика", "смена исходника", "смена сценария", "смена манифеста", "смена внешней картинки", "поздняя отмена исполнителя", "сбой журнала"} {
		t.Run(mode, func(t *testing.T) {
			run := ownRun(t)
			w := editWorkflow(t, run)
			editKit(t, run, "M01")
			started, release := make(chan struct{}), make(chan struct{})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			source := filepath.Join(run.project, "assets", "shots", "M01", "video.mp4")
			imagePath := filepath.Join(t.TempDir(), "image.png")
			if err := os.WriteFile(imagePath, mediatest.BuiltinPNG, 0600); err != nil {
				t.Fatal(err)
			}
			w.options.CutVideo = func(ctx context.Context, frozen, target string, first, last int) error {
				close(started)
				if mode == "отмена вызова" {
					<-ctx.Done()
					return ctx.Err()
				}
				select {
				case <-ctx.Done():
					if mode != "поздняя отмена исполнителя" {
						return ctx.Err()
					}
					<-release
				case <-release:
				}
				data, err := os.ReadFile(frozen)
				if err != nil {
					return err
				}
				if string(data) != "accepted-M01" {
					return errors.New("источник не закреплён")
				}
				if mode == "сбой резчика" {
					return errors.New("синтетический отказ резчика")
				}
				if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
					return err
				}
				return os.WriteFile(target, data, 0600)
			}
			if mode == "сбой журнала" {
				if err := os.MkdirAll(run.local, 0700); err != nil {
					t.Fatal(err)
				}
				// Каталог сведений jobs занят обычным файлом: действие не должно начаться.
				if err := os.WriteFile(filepath.Join(run.local, "jobs"), []byte("занято"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			type result struct {
				view View
				err  error
			}
			done := make(chan result, 1)
			go func() {
				v, e := w.CreateEdit(ctx, EditInput{Project: run.project, Shot: "M01", Video: editAccepted, Start: 0, End: 5, Request: "Убрать блик", Images: []EditImage{{Path: imagePath}}})
				done <- result{v, e}
			}()
			if mode == "сбой журнала" {
				select {
				case got := <-done:
					if got.err == nil {
						t.Fatal("нет отказа хранения")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("вызов завис")
				}
				select {
				case <-started:
					t.Fatal("резчик запущен без журнала")
				default:
				}
				return
			}
			select {
			case <-started:
			case got := <-done:
				t.Fatalf("ранний итог: %v", got.err)
			case <-time.After(5 * time.Second):
				t.Fatal("резчик не стартовал")
			}
			list := w.options.Jobs.List()
			if len(list) != 1 || list[0].Status != jobs.StatusRunning || list[0].Steps[0].Tool != "create_edit" {
				t.Fatalf("задание: %+v", list)
			}
			if !w.Busy(run.project, "M01", "") {
				t.Fatal("план не занят")
			}
			if _, err := w.CreateEdit(ctx, EditInput{Project: run.project, Shot: "M01", Video: editAccepted, Start: 0, End: 5, Request: "ещё"}); err == nil {
				t.Fatal("двойной запуск разрешён")
			}
			// Долгая обработка не удерживает общую границу проекта.
			unlocked := make(chan struct{})
			go func() { l := projectfs.LockProject(run.project); l.Unlock(); close(unlocked) }()
			select {
			case <-unlocked:
			case <-time.After(time.Second):
				t.Fatal("кодирование держит projectfs")
			}
			switch mode {
			case "отмена задания", "поздняя отмена исполнителя":
				w.options.Jobs.Cancel(list[0].ID, jobs.StoppedMessage)
			case "отмена вызова":
				cancel()
			case "смена манифеста":
				p := filepath.Join(run.project, "assets", "shots", "M01", "manifest.json")
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, append(b, ' '), 0600); err != nil {
					t.Fatal(err)
				}
			case "смена внешней картинки":
				if err := os.WriteFile(imagePath, append(append([]byte{}, mediatest.BuiltinPNG...), 'x'), 0600); err != nil {
					t.Fatal(err)
				}
			case "смена исходника":
				if err := os.WriteFile(source, []byte("другой оригинал"), 0600); err != nil {
					t.Fatal(err)
				}
			case "смена сценария":
				p := filepath.Join(run.project, "plan", "scenes.json")
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(p, append(b, ' '), 0600); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			var got result
			select {
			case got = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("нет окончательного итога")
			}
			finished, _ := w.options.Jobs.Get(list[0].ID)
			if w.Busy(run.project, "M01", "") {
				t.Fatal("занятость осталась")
			}
			if mode == "готово" {
				if got.err != nil || finished.Status != jobs.StatusDone || got.view.PackageDir == nil {
					t.Fatalf("итог: %+v %v", finished, got.err)
				}
				workflow, err := packageDocument(*got.view.PackageDir, "")
				if err != nil {
					t.Fatal(err)
				}
				if dynvalue.GetPath(workflow, "edit", "request") != "Убрать блик" {
					t.Fatal("потеряна просьба")
				}
			} else {
				if got.err == nil || finished.Status != jobs.StatusFailed {
					t.Fatalf("неверный успех: %+v %v", finished, got.err)
				}
				dirs, _ := filepath.Glob(filepath.Join(run.project, "plan", "batches", "M01-attempt-*"))
				if len(dirs) != 0 {
					t.Fatalf("недописанная попытка: %v", dirs)
				}
			}
			leftovers, _ := filepath.Glob(filepath.Join(run.local, "edit-source-*"))
			if len(leftovers) != 0 {
				t.Fatal("копия не убрана")
			}
			if mode != "смена исходника" {
				b, _ := os.ReadFile(source)
				if string(b) != "accepted-M01" {
					t.Fatal("оригинал изменён")
				}
			}
		})
	}
}

// TestEditOptionsManaged показывает отдельное наблюдаемое чтение метаданных без запуска ffprobe.
func TestEditOptionsManaged(t *testing.T) {
	run := ownRun(t)
	w := editWorkflow(t, run)
	editKit(t, run, "M01")
	options, err := w.EditOptionsFor(context.Background(), run.project, "M01", "")
	if err != nil || len(options.Sources) != 2 {
		t.Fatalf("%+v %v", options, err)
	}
	list := w.options.Jobs.List()
	if len(list) != 1 || list[0].Status != jobs.StatusDone || list[0].Steps[0].Tool != "edit_options" {
		t.Fatalf("нет задания метаданных: %+v", list)
	}
}

// TestLocalMediaFinalResult сохраняет ошибку исполнителя и успешный итог при поздней отмене.
func TestLocalMediaFinalResult(t *testing.T) {
	for _, success := range []bool{false, true} {
		t.Run(map[bool]string{true: "готовая публикация", false: "ошибка исполнителя"}[success], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			w := New(Options{Jobs: manager})
			sentinel := errors.New("подставная причина")
			err := w.localMedia(ctx, "", "Локальная проба", "synthetic", func(context.Context) error {
				cancel()
				if success {
					return nil
				}
				return sentinel
			})
			if success && err != nil {
				t.Fatal(err)
			}
			if !success && !errors.Is(err, sentinel) {
				t.Fatalf("ошибка потеряна: %v", err)
			}
			list := manager.List()
			if len(list) != 1 {
				t.Fatal("нет записи")
			}
		})
	}
}

// TestDescriptionFramesManaged проверяет кадровую часть применения как отдельное задание.
// Синтетический исполнитель подтверждает отмену и готовую публикацию без FFmpeg.
func TestDescriptionFramesManaged(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{true: "отмена", false: "готово"}[stop], func(t *testing.T) {
			run := ownRun(t)
			w := run.workflow
			dir := filepath.Join(run.project, "plan/batches/M02-attempt-01")
			name := rel(run.project, filepath.Join(dir, "continuity/M01-last.png"))
			frames := []any{dynvalue.NewObject()}
			frames[0].(*dynvalue.Object).Set("referencePaths", &dynvalue.Array{Items: []any{name}})
			w.options.ExtractFrame = func(ctx context.Context, video, position, target string, side int) error {
				list := w.options.Jobs.List()
				if len(list) != 1 || list[0].Status != jobs.StatusRunning || list[0].Steps[0].Tool != "description_frames" {
					return errors.New("нет задания кадров")
				}
				lock := projectfs.LockProject(run.project)
				lock.Unlock()
				if stop {
					w.options.Jobs.Cancel(list[0].ID, jobs.StoppedMessage)
					<-ctx.Done()
					return ctx.Err()
				}
				return os.WriteFile(target, []byte("синтетический кадр"), 0600)
			}
			err := w.placeShotFrames(context.Background(), run.project, dir, frames)
			if stop && (err == nil || !strings.Contains(err.Error(), context.Canceled.Error())) {
				t.Fatalf("отмена потеряна: %v", err)
			}
			if !stop && err != nil {
				t.Fatal(err)
			}
			_, statErr := os.Stat(filepath.Join(dir, "continuity/M01-last.png"))
			if stop && !os.IsNotExist(statErr) || !stop && statErr != nil {
				t.Fatalf("публикация: %v", statErr)
			}
		})
	}
}
