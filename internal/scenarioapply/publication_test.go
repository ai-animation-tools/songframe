package scenarioapply

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// publicationBarrier ограничивает ожидание управляемого межпоточного перехода.
// При нарушении порядка тест завершится с причиной, а не зависнет на весь пакет.
func publicationBarrier(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("не достигнут барьер записи проекта")
	}
}

// TestPublicationRecoveryWaitsForAnotherStore проверяет общую границу разных Store:
// восстановление не откатывает живую публикацию, пока та заменяет комплект файлов.
func TestPublicationRecoveryWaitsForAnotherStore(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	recovery := NewStore(store.localDir)
	replacing, release, recoveryStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var replaced atomic.Bool
	resume := func() { releaseOnce.Do(func() { close(release) }) }
	original := replaceFile
	replaceFile = func(path string, data []byte, mode os.FileMode) error {
		if err := original(path, data, mode); err != nil {
			return err
		}
		if replaced.CompareAndSwap(false, true) {
			close(replacing)
			<-release
		}
		return nil
	}
	t.Cleanup(func() { replaceFile = original })
	var workers sync.WaitGroup
	t.Cleanup(func() { resume(); workers.Wait() })
	published, recovered := make(chan error, 1), make(chan error, 1)
	workers.Add(1)
	go func() {
		defer workers.Done()
		published <- store.Publish(project, publication())
	}()
	publicationBarrier(t, replacing)
	workers.Add(1)
	go func() {
		defer workers.Done()
		close(recoveryStarted)
		recovered <- recovery.Recover(project)
	}()
	publicationBarrier(t, recoveryStarted)
	select {
	case err := <-recovered:
		t.Fatalf("восстановление прошло сквозь живую публикацию: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	resume()
	if err := <-published; err != nil {
		t.Fatalf("публикация: %v", err)
	}
	if err := <-recovered; err != nil {
		t.Fatalf("восстановление после завершения публикации: %v", err)
	}
	assertTree(t, expectedAfter(t, before), tree(t, project))
	if store.Pending(project) {
		t.Fatal("завершённая публикация оставила журнал")
	}
}

// TestPublicationWriterChecksGateAfterRecovery проверяет очередь после прерывания:
// писатель ждёт восстановления, затем проверяет шлюз. Успешный откат разрешает новую
// запись, а неудачный оставляет журнал и не даёт записать поверх частичного результата.
func TestPublicationWriterChecksGateAfterRecovery(t *testing.T) {
	for _, failRecovery := range []bool{false, true} {
		name := "восстановление завершено"
		if failRecovery {
			name = "восстановление прервано"
		}
		t.Run(name, func(t *testing.T) {
			project, store := newProject(t), newStore(t)
			before := tree(t, project)
			crash(t, store, project, publication(), 1)
			partial := tree(t, project)
			restoring, release, writerStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var releaseOnce, replaceOnce sync.Once
			resume := func() { releaseOnce.Do(func() { close(release) }) }
			original := replaceFile
			replaceFile = func(path string, data []byte, mode os.FileMode) error {
				replaceOnce.Do(func() {
					close(restoring)
					<-release
				})
				if failRecovery {
					return errors.New("ошибка восстановления")
				}
				return original(path, data, mode)
			}
			t.Cleanup(func() { replaceFile = original })
			var workers sync.WaitGroup
			t.Cleanup(func() { resume(); workers.Wait() })
			recovered, written := make(chan error, 1), make(chan error, 1)
			workers.Add(1)
			go func() {
				defer workers.Done()
				recovered <- NewStore(store.localDir).Recover(project)
			}()
			publicationBarrier(t, restoring)
			const next = "{\"cast\":\"после восстановления\"}\n"
			workers.Add(1)
			go func() {
				defer workers.Done()
				close(writerStarted)
				lock := projectfs.LockProject(project)
				defer lock.Unlock()
				err := projectfs.CheckWrite(project)
				if err == nil {
					err = projectfs.WriteFile(filepath.Join(project, "plan", "cast.json"), []byte(next), 0)
					lock.Changed()
				}
				written <- err
			}()
			publicationBarrier(t, writerStarted)
			select {
			case err := <-written:
				t.Fatalf("писатель обошёл незавершённое восстановление: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			resume()
			recoveryErr, writeErr := <-recovered, <-written
			if failRecovery {
				var blocked *projectfs.BlockedError
				if recoveryErr == nil || !errors.As(writeErr, &blocked) || !store.Pending(project) {
					t.Fatalf("неудачный откат не сохранил запрет: восстановление=%v, запись=%v", recoveryErr, writeErr)
				}
				assertTree(t, partial, tree(t, project))
				return
			}
			if recoveryErr != nil || writeErr != nil {
				t.Fatalf("восстановление=%v, следующая запись=%v", recoveryErr, writeErr)
			}
			before["plan/cast.json"] = "-rw-r----- " + next
			assertTree(t, before, tree(t, project))
			if store.Pending(project) {
				t.Fatal("успешный откат оставил запрет записи")
			}
		})
	}
}
