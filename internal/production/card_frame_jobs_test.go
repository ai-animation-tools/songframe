package production

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/projectfs"
)

// managedCardFixture строит только синтетические байты принятого файла и его описание.
// Менеджер пишет историю в отдельный профиль; ни один исполнитель медиа здесь не настоящий.
func managedCardFixture(t *testing.T) (string, string, any, View, *Service, *jobs.Manager) {
	t.Helper()
	project, dir, manifest := cardEnv(t, "", nil, shaA)
	source := filepath.Join(dir, "video.mp4")
	sha, _ := filedigest.File(source)
	video := dynvalue.GetPath(manifest, "accepted_edit", "video").(*dynvalue.Object)
	video.Set("sha256", sha)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(dynvalue.Stringify(manifest)), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	view := View{Shots: []*ShotProduction{{ID: "M91", Asset: &Asset{Dir: dir, Video: &source, Version: sha}}}}
	return project, dir, manifest, view, New(Options{Jobs: manager}), manager
}

// TestCardFrameReadOnlyMissing показывает отсутствие побочных эффектов у чтения без готовой картинки.
func TestCardFrameReadOnlyMissing(t *testing.T) {
	calls := stubExtract(t, false)
	project, dir, manifest, _, _, _ := managedCardFixture(t)
	for range 3 {
		if _, ok := CardFrameFor(project, dir, manifest); ok {
			t.Fatal("картинка появилась без задания")
		}
	}
	if *calls != 0 {
		t.Fatal("чтение вызвало исполнитель")
	}
	state, _ := mediaadapters.StateDir()
	if _, err := os.Stat(filepath.Join(state, cardFrameFolder)); !os.IsNotExist(err) {
		t.Fatalf("чтение создало кэш: %v", err)
	}
}

// TestCardFrameManagedLifecycle проверяет наблюдаемое задание, дедупликацию, отмену и отказ
// после подготовки отдельной копии. Освобождённая граница проекта допускает соседнюю публикацию.
func TestCardFrameManagedLifecycle(t *testing.T) {
	for _, mode := range []string{"готово", "отказ", "отмена", "поздняя отмена исполнителя", "источник изменён", "манифест изменён"} {
		t.Run(mode, func(t *testing.T) {
			project, dir, manifest, view, service, manager := managedCardFixture(t)
			saved := extractCardFrame
			entered, release := make(chan string, 1), make(chan struct{})
			extractCardFrame = func(ctx context.Context, source, target string, _ int) error {
				entered <- source
				<-release
				if mode == "отказ" {
					return errors.New("подставной отказ кадра")
				}
				if mode == "отмена" {
					return ctx.Err()
				}
				return os.WriteFile(target, []byte("jpeg"), 0o644)
			}
			t.Cleanup(func() { extractCardFrame = saved })
			if err := service.ScheduleCardFrames(project, view); err != nil {
				t.Fatal(err)
			}
			var copyPath string
			select {
			case copyPath = <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("исполнитель не начался")
			}
			if _, ok := CardFrameFor(project, dir, manifest); ok {
				t.Fatal("ранний кадр")
			}
			if err := service.ScheduleCardFrames(project, view); err != nil {
				t.Fatal(err)
			}
			list := manager.List()
			if len(list) != 1 || list[0].Status != jobs.StatusRunning || list[0].Steps[0].Tool != "production_card_frame" {
				t.Fatalf("задания: %+v", list)
			}
			// Захват в отдельной горутине не зависает на извлечении кадра.
			unlocked := make(chan struct{})
			go func() { lock := projectfs.LockProject(project); lock.Unlock(); close(unlocked) }()
			select {
			case <-unlocked:
			case <-time.After(2 * time.Second):
				t.Fatal("обработка держит границу проекта")
			}
			if copyPath == *view.Shots[0].Asset.Video {
				t.Fatal("исполнитель получил живой источник")
			}
			if mode == "источник изменён" {
				if err := os.WriteFile(*view.Shots[0].Asset.Video, []byte("новая версия"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "манифест изменён" {
				if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(mode, "отмена") {
				manager.Cancel(list[0].ID, "остановка кадра")
			}
			if data, err := os.ReadFile(copyPath); err != nil || string(data) != "video" {
				t.Fatalf("копия изменена: %q, %v", data, err)
			}
			close(release)
			waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			finished, err := manager.Wait(waitCtx, list[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			want := jobs.StatusFailed
			if mode == "готово" {
				want = jobs.StatusDone
			}
			if finished.Status != want {
				t.Fatalf("итог %s, ждали %s: %s", finished.Status, want, finished.Log)
			}
			state, _ := mediaadapters.StateDir()
			target := filepath.Join(state, cardFrameFolder, view.Shots[0].Asset.Version+".jpg")
			_, statErr := os.Stat(target)
			if mode == "готово" && statErr != nil || mode != "готово" && !os.IsNotExist(statErr) {
				t.Fatalf("публикация: %v", statErr)
			}
			if mode == "готово" {
				if _, ok := CardFrameFor(project, dir, manifest); !ok {
					t.Fatal("готовая картинка недоступна")
				}
			}
			if matches, _ := filepath.Glob(filepath.Join(state, cardFrameFolder, ".*")); len(matches) > 0 {
				t.Fatalf("временные файлы: %v", matches)
			}
			if err := service.ScheduleCardFrames(project, view); err != nil {
				t.Fatal(err)
			}
			if len(manager.List()) != 1 {
				t.Fatal("опрос повторил завершённое задание")
			}
		})
	}
}

// TestCardFrameJobStartFailure подтверждает, что отказ истории предшествует извлечению кадра.
func TestCardFrameJobStartFailure(t *testing.T) {
	calls := stubExtract(t, false)
	project, _, _, view, service, _ := managedCardFixture(t)
	blocked := filepath.Join(t.TempDir(), "занято")
	if err := os.WriteFile(blocked, []byte("файл"), 0o644); err != nil {
		t.Fatal(err)
	}
	service.options.Jobs = jobs.New(blocked, jobs.Options{SkipRestore: true})
	if err := service.ScheduleCardFrames(project, view); err == nil {
		t.Fatal("нет отказа истории")
	}
	if *calls != 0 {
		t.Fatal("извлечение запущено до истории")
	}
}

// TestCardFrameReadySupportSkipsJob не запускает медиа для уже показанной опоры или готового кэша.
func TestCardFrameReadySupportSkipsJob(t *testing.T) {
	project, _, _, view, service, manager := managedCardFixture(t)
	frame := "готовая опора"
	view.Shots[0].Asset.Frame = &frame
	if err := service.ScheduleCardFrames(project, view); err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 0 {
		t.Fatal("готовая картинка получила задание")
	}
}
