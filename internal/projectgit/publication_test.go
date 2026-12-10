package projectgit

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// TestPublicationRestoreChecksJournalAfterWaiting проверяет общую границу Git:
// журнал, появившийся во время ожидания другого писателя, запрещает возврат до
// автоматической точки и первой замены. Несохранённые документы и медиа сохраняются.
func TestPublicationRestoreChecksJournalAfterWaiting(t *testing.T) {
	project := repo(t)
	point := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	inputs := map[string]string{
		"plan/scenes.json":              `{"scenes":[{"id":"M01"},{"id":"M02"},{"id":"M03"}]}`,
		"plan/scenario-workflow.json":   `{"state":"текущий"}`,
		"plan/scenario-check.json":      `{"accepted":true}`,
		"assets/shots/M01/original.mp4": "синтетический оригинал",
	}
	for name, data := range inputs {
		write(t, project, name, data)
	}
	lock := projectfs.LockProject(project)
	held := true
	unlock := func() {
		if held {
			lock.Unlock()
			held = false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var worker sync.WaitGroup
	t.Cleanup(func() { unlock(); worker.Wait() })
	started, done := make(chan struct{}), make(chan error, 1)
	worker.Add(1)
	go func() {
		defer worker.Done()
		close(started)
		_, err := Restore(ctx, project, point, SectionScenario)
		done <- err
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("возврат обошёл общий замок: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	const journal = "plan/montage-history/interrupted/journal.json"
	const pending = `{"state":"publishing"}`
	write(t, project, journal, pending)
	lock.Changed()
	unlock()
	select {
	case err := <-done:
		var blocked *projectfs.BlockedError
		if !errors.As(err, &blocked) {
			t.Fatalf("возврат не проверил журнал после ожидания: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("возврат не завершился после освобождения проекта")
	}
	for name, data := range inputs {
		if actual := read(t, project, name); actual != data {
			t.Errorf("возврат с запрещённой записью изменил %s", name)
		}
	}
	if read(t, project, journal) != pending {
		t.Fatal("возврат изменил незавершённый журнал")
	}
	if strings.TrimSpace(git(t, project, "rev-parse", "HEAD")) != point {
		t.Fatal("запрет возврата оставил лишнюю автоматическую точку")
	}
}
