package schemes

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// TestPublicationSaveRefusesPendingJournal проверяет шлюз до записи схем:
// незавершённый монтаж или приёмка оставляет прежний документ побайтно.
func TestPublicationSaveRefusesPendingJournal(t *testing.T) {
	for _, history := range []string{"montage-history", "derived-history"} {
		t.Run(history, func(t *testing.T) {
			root := newProject(t)
			if _, err := Save(root, sample()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(Path(root))
			if err != nil {
				t.Fatal(err)
			}
			journal := filepath.Join(root, "plan", history, "run", "journal.json")
			if err := os.MkdirAll(filepath.Dir(journal), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(journal, []byte(`{"state":"publishing"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = Save(root, Empty())
			var blocked *projectfs.BlockedError
			if !errors.As(err, &blocked) {
				t.Fatalf("ожидался запрет до восстановления: %v", err)
			}
			after, err := os.ReadFile(Path(root))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("отказ изменил схемы: %v", err)
			}
		})
	}
}

// TestPublicationSaveWaitsForProjectLock проверяет, что схема не вклинивается
// между заменами файлов другой публикации и проверяет журнал после ожидания.
func TestPublicationSaveWaitsForProjectLock(t *testing.T) {
	root := newProject(t)
	if _, err := Save(root, sample()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(Path(root))
	if err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		_, err := Save(root, Empty())
		done <- err
	}()
	<-started
	select {
	case err := <-done:
		lock.Unlock()
		t.Fatalf("Save обошёл общий замок: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	journal := filepath.Join(root, "plan", "montage-history", "run", "journal.json")
	if err := os.MkdirAll(filepath.Dir(journal), 0o700); err != nil {
		lock.Unlock()
		t.Fatal(err)
	}
	err = os.WriteFile(journal, []byte(`{"state":"publishing"}`), 0o600)
	lock.Changed()
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		var blocked *projectfs.BlockedError
		if !errors.As(err, &blocked) {
			t.Fatalf("Save не проверил журнал после ожидания: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Save не дождался освобождения проекта")
	}
	after, err := os.ReadFile(Path(root))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ожидавшая запись изменила схемы: %v", err)
	}
}
