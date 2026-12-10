package shotworkflow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// TestPublicationFrameNoteWaitsForProject проверяет прямой вход приложения: опоры
// не меняются, пока другой владелец публикует общий снимок представлений.
func TestPublicationFrameNoteWaitsForProject(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "plan", "batches", "attempt")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plan", "project.json"), []byte(`{"name":"Проверка очереди"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := writeFrameNotePackage(t)
	original, err := os.ReadFile(filepath.Join(source, "workflow.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "workflow.json")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	done, started := make(chan error, 1), make(chan struct{})
	go func() {
		close(started)
		done <- AddFrameNote(directory, "K01", "Уточнить направление взгляда", "frame")
	}()
	<-started
	select {
	case err := <-done:
		lock.Unlock()
		t.Fatalf("замечание пересекло публикацию: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	current, err := os.ReadFile(path)
	if err != nil || string(current) != string(original) {
		lock.Unlock()
		t.Fatalf("ожидающая запись изменила опоры: %v", err)
	}
	lock.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("писатель опор не продолжил работу")
	}
	current, err = os.ReadFile(path)
	if err != nil || string(current) == string(original) {
		t.Fatalf("замечание не записано: %v", err)
	}
}
