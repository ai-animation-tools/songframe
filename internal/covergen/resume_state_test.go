package covergen

import (
	"testing"
	"time"
)

// TestOldCloseCannotRemoveReopenedSession управляет остановкой старого Close в ожидании
// исполнителя. Завершившийся соседний Close и Resume представлены заменой записи под g.mu.
func TestOldCloseCannotRemoveReopenedSession(t *testing.T) {
	generator := New(Options{})
	reached, done := make(chan struct{}), make(chan struct{})
	old := &record{session: Session{ID: "same-session"}, cancel: func() { close(reached) }, done: done}
	current := &record{session: Session{ID: "same-session", Status: StatusGenerating}}
	generator.sessions[old.session.ID] = old
	finished := make(chan error, 1)
	go func() { finished <- generator.Close(old.session.ID) }()
	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("Close не дошёл до ожидания")
	}
	generator.mu.Lock()
	generator.sessions[old.session.ID] = current
	close(done)
	generator.mu.Unlock()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close не завершился")
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if generator.sessions[old.session.ID] != current {
		t.Fatal("старое закрытие удалило новое получение")
	}
}
