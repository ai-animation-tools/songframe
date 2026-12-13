package sceneviews

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/projectfs"
)

// viewsProject копирует синтетический образец; медиапроцессы и пользовательские клипы не нужны.
func viewsProject(t *testing.T) string {
	t.Helper()
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := os.CopyFS(root, os.DirFS(filepath.Join(base, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestLateUpdateKeepsNewPublication выпускает новую постановку и виды после расчёта старой
// копии. Поздний update обязан отказать до первой записи и оставить новый комплект побайтно.
func TestLateUpdateKeepsNewPublication(t *testing.T) {
	root := viewsProject(t)
	if err := os.WriteFile(filepath.Join(root, "plan", "storyboard.md"), []byte("Устаревший документ.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := beforePublishViews
	t.Cleanup(func() { beforePublishViews = previous })
	var current string
	var revision uint64
	calls, gates := 0, 0
	// Отдельная копия вправе записать свои виды. Рабочий проект должен
	// открыть шлюз только для новой публикации внутри барьера.
	projectfs.SetWriteCheck(t.Name(), func(project string) []string {
		if project == root {
			gates++
		}
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck(t.Name(), nil) })
	beforePublishViews = func(project string) error {
		calls++
		if calls > 1 {
			t.Fatal("повторный вызов перед публикацией")
		}
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		path := filepath.Join(project, "plan", "scenes.json")
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		const action = "Лодка медленно отходит от причала."
		data = []byte(strings.Replace(string(data), "Лодка покачивается у причала.", action, 1))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		changed, err := UpdateLocked(project, false)
		if err != nil {
			return err
		}
		board, err := os.ReadFile(filepath.Join(project, "plan", "storyboard.md"))
		if err != nil || !slices.Contains(changed, "plan/storyboard.md") || !strings.Contains(string(board), action) {
			t.Fatalf("новое действие не попало в раскадровку: %v, %v", changed, err)
		}
		lock.Changed()
		revision = lock.Revision()
		current, err = golden.TreeDigest(project)
		return err
	}
	changed, err := Update(root, false)
	if !errors.Is(err, projectfs.ErrSnapshotChanged) || len(changed) != 0 || calls != 1 || gates != 1 {
		t.Fatalf("поздняя публикация: %v, %v, вызовов %d, записей через шлюз %d", changed, err, calls, gates)
	}
	if stale, err := Update(root, true); err != nil || len(stale) != 0 || calls != 1 || gates != 1 {
		t.Fatalf("проверка новых представлений: %v, %v, вызовов %d, обращений к шлюзу %d", stale, err, calls, gates)
	}
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if lock.Revision() != revision {
		t.Fatal("поздний расчёт отметил ещё одну публикацию")
	}
	after, err := golden.TreeDigest(root)
	if err != nil || current == "" || after != current {
		t.Fatalf("новые файлы изменены: %v", err)
	}
}

// TestLockedUpdateUsesCallerBoundary подтверждает отсутствие повторного захвата mutex:
// тот же путь обновляет документы и проверяет их при уже удерживаемой границе проекта.
func TestLockedUpdateUsesCallerBoundary(t *testing.T) {
	root := viewsProject(t)
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := UpdateLocked(root, false)
		if err == nil {
			_, err = UpdateLocked(root, true)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UpdateLocked повторно захватил общую границу")
	}
}
