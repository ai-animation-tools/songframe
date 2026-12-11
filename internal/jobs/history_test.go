package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestHistoryStartRequiresFiles доказывает отказ до регистрации, событий и предметного Run.
// Каталоги на месте файлов дают детерминированный сбой без зависимости от прав пользователя.
func TestHistoryStartRequiresFiles(t *testing.T) {
	for _, extension := range []string{".json", ".log"} {
		t.Run(extension, func(t *testing.T) {
			local := t.TempDir()
			stamp := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
			m := New(local, Options{SkipRestore: true, Now: func() time.Time { return stamp }})
			id := strconv.FormatInt(stamp.UnixMilli(), 36) + "-1"
			if err := os.MkdirAll(filepath.Join(local, "jobs", id+extension), 0700); err != nil {
				t.Fatal(err)
			}
			var ran, events atomic.Int32
			m.Subscribe(func(Change) { events.Add(1) })
			_, err := m.Start(Spec{Kind: KindCheck, Title: "Начальная история", Steps: []Step{{Tool: "synthetic", Run: func(context.Context, *StepContext) error { ran.Add(1); return nil }}}})
			if err == nil {
				t.Fatal("допущен запуск без начальной истории")
			}
			if len(m.List()) != 0 || ran.Load() != 0 || events.Load() != 0 {
				t.Fatal("отказ зарегистрировал или запустил задание")
			}
		})
	}
}

// TestHistoryFinalSaveOnlyRetriesStorage отделяет поздний отказ сведений от результата:
// повтор сохраняет тот же итог и полный журнал, не вызывает Run/OnFinished ещё раз.
func TestHistoryFinalSaveOnlyRetriesStorage(t *testing.T) {
	local := t.TempDir()
	m := New(local, Options{})
	started, release := make(chan string, 1), make(chan struct{})
	var calls, finished atomic.Int32
	m.OnFinished(func(Info, string) { finished.Add(1) })
	info, err := m.Start(Spec{Kind: KindSubmit, Title: "Подставное действие", Steps: []Step{{Tool: "synthetic", Run: func(_ context.Context, s *StepContext) error {
		calls.Add(1)
		s.Log("До отказа\n")
		started <- s.JobID()
		<-release
		s.Log("После отказа\n")
		return nil
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	path := filepath.Join(local, "jobs", info.ID+".json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	close(release)
	final := wait(t, m, info.ID)
	if final.Status != StatusDone || final.Code == nil || *final.Code != 0 || final.Error != nil || final.StorageError == nil {
		t.Fatalf("итог: %+v", final)
	}
	if _, err := m.SaveHistory(info.ID); err == nil {
		t.Fatal("повтор при прежнем отказе скрыт")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	saved, err := m.SaveHistory(info.ID)
	if err != nil || saved.StorageError != nil || saved.Status != final.Status || *saved.Code != 0 || *saved.FinishedAt != *final.FinishedAt {
		t.Fatalf("повтор: %+v %v", saved, err)
	}
	if _, err = m.SaveHistory(info.ID); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || finished.Load() != 1 {
		t.Fatalf("повторены действия: %d / %d", calls.Load(), finished.Load())
	}
	restored := New(local, Options{})
	history, ok := restored.Get(info.ID)
	if !ok || history.Status != StatusDone || history.StorageError != nil || !strings.Contains(history.Log, "После отказа") {
		t.Fatalf("перезапуск: %+v", history)
	}
	if _, err := m.SaveHistory("нет"); err != ErrNotFound {
		t.Fatalf("неизвестный id: %v", err)
	}
}

// TestHistoryLogRecoversWholeSuffix сохраняет текст длиннее хвоста интерфейса и повторяет
// отказавшую запись без потерь/дублирования; существующий префикс остаётся на диске.
func TestHistoryLogRecoversWholeSuffix(t *testing.T) {
	local := t.TempDir()
	m := New(local, Options{})
	entered, writeMore, leave := make(chan string, 1), make(chan struct{}), make(chan struct{})
	suffix := strings.Repeat("Несохранённая строка\n", 2000)
	written := make(chan struct{})
	info, err := m.Start(Spec{Kind: KindCheck, Title: "Журнал", Steps: []Step{{Tool: "synthetic", Run: func(_ context.Context, s *StepContext) error {
		s.Log("Префикс\n")
		entered <- s.JobID()
		<-writeMore
		s.Log(suffix)
		close(written)
		<-leave
		return nil
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	path := m.LogPath(info.ID)
	backup := path + ".saved"
	m.mu.Lock()
	j := m.jobs[info.ID]
	_ = j.logFile.Close()
	j.logFile = nil
	m.mu.Unlock()
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	prefix, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	close(writeMore)
	<-written
	current, _ := m.Get(info.ID)
	if current.StorageError == nil || current.Status != StatusRunning {
		t.Fatalf("отказ не виден: %+v", current)
	}
	if _, err := m.SaveHistory(info.ID); err == nil {
		t.Fatal("отказ журнала скрыт")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	saved, err := m.SaveHistory(info.ID)
	if err != nil || saved.StorageError != nil {
		t.Fatalf("повтор: %+v %v", saved, err)
	}
	close(leave)
	final := wait(t, m, info.ID)
	if final.Status != StatusDone || final.StorageError != nil {
		t.Fatalf("итог: %+v", final)
	}
	for range 2 {
		if _, err := m.SaveHistory(info.ID); err != nil {
			t.Fatal(err)
		}
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != string(prefix)+suffix {
		t.Fatalf("журнал потерян/повторён: %d вместо %d байт", len(actual), len(prefix)+len(suffix))
	}
	if len([]rune(final.Log)) > LogTail {
		t.Fatal("размер хвоста нарушен")
	}
}

// TestHistorySyncFailureRetainsBytes моделирует отказ отложенной записи: WriteAt принял
// текст, Sync вернул ошибку и байты после подтверждённой позиции потерялись. Повтор обязан
// заново записать полный суффикс, а не только ещё раз вызвать Sync и скрыть предупреждение.
func TestHistorySyncFailureRetainsBytes(t *testing.T) {
	m := New(t.TempDir(), Options{})
	entered, release := make(chan struct{}), make(chan struct{})
	info, err := m.Start(Spec{Kind: KindCheck, Title: "Отказ сброса", Steps: []Step{{Tool: "synthetic", Run: func(_ context.Context, s *StepContext) error {
		s.Log("Префикс\n")
		close(entered)
		<-release
		s.Log(strings.Repeat("Ожидающие байты\n", 2000))
		return nil
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	var complete []byte
	m.mu.Lock()
	m.syncLog = func(file *os.File) error {
		if complete == nil {
			complete, _ = os.ReadFile(file.Name())
		}
		if err := file.Truncate(m.jobs[info.ID].logOffset); err != nil {
			return err
		}
		return errors.New("подставной отказ Sync после записи")
	}
	m.mu.Unlock()
	close(release)
	final := wait(t, m, info.ID)
	if final.Status != StatusDone || final.StorageError == nil {
		t.Fatalf("итог: %+v", final)
	}
	if _, err := m.SaveHistory(info.ID); err == nil {
		t.Fatal("прежний отказ Sync скрыт")
	}
	m.mu.Lock()
	m.syncLog = func(file *os.File) error { return file.Sync() }
	m.mu.Unlock()
	saved, err := m.SaveHistory(info.ID)
	if err != nil || saved.StorageError != nil {
		t.Fatalf("повтор: %+v %v", saved, err)
	}
	actual, err := os.ReadFile(m.LogPath(info.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(complete) <= LogTail || string(actual) != string(complete) {
		t.Fatalf("байты после Sync потеряны: %d вместо %d", len(actual), len(complete))
	}
}
