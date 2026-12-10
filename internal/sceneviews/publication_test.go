package sceneviews

import (
	"os"
	"path/filepath"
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
	beforePublishViews = func(project string) error {
		lock := projectfs.LockProject(project)
		defer lock.Unlock()
		path := filepath.Join(project, "plan", "scenes.json")
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		data = []byte(strings.Replace(string(data), "Лодка покачивается у причала.", "Лодка медленно отходит от причала.", 1))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		if _, err := UpdateLocked(project, false); err != nil {
			return err
		}
		lock.Changed()
		current, err = golden.TreeDigest(project)
		return err
	}
	if _, err := Update(root, false); err == nil || !strings.Contains(err.Error(), "Проект изменился") {
		t.Fatalf("поздняя публикация не отклонена: %v", err)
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
