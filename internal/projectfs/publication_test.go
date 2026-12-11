package projectfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPublicationSnapshotRejectsChangedInputs проверяет свежесть всего проекта,
// включая соседа, музыку и появление файлов, отсутствовавших при подготовке.
func TestPublicationSnapshotRejectsChangedInputs(t *testing.T) {
	for _, name := range []string{"plan/scenes.json", "assets/shots/M02/README.md", "source/track.mp3", "ROADMAP.md", "source/montage-history/notes.txt", "source/.hidden.png", "plan/batches/attempt/workflow.json", "plan/awaiting/M03/K01.png"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			lock := LockProject(root)
			defer lock.Unlock()
			// Появление, изменение и удаление одинаково делают подготовленную копию устаревшей.
			for _, next := range []string{"первая версия", "новая версия", ""} {
				snapshot, err := SnapshotProject(root)
				if err != nil {
					t.Fatal(err)
				}
				if err := snapshot.Verify(root); err != nil {
					t.Fatalf("неизменный снимок отклонён: %v", err)
				}
				if next == "" {
					err = os.Remove(path)
				} else {
					err = os.WriteFile(path, []byte(next), 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := snapshot.Verify(root); err == nil {
					t.Fatalf("изменение %s не обнаружено", name)
				}
			}
		})
	}
}

// TestPublicationCopyKeepsDocumentsIndependent проверяет, что расчёт представлений
// в staging не пишет в исходный README, а замена медиа не меняет уже снятую копию.
func TestPublicationCopyKeepsDocumentsIndependent(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	for _, name := range []string{"assets/shots/M01/README.md", "source/track.mp3", "plan/montage-history/run/journal.json"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("исходные байты"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lock := LockProject(root)
	defer lock.Unlock()
	snapshot, err := SnapshotProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := snapshot.CopyTo(root, target); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join("assets", "shots", "M01", "README.md")
	if err := os.WriteFile(filepath.Join(target, readme), []byte("пересчитано"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(filepath.Join(root, "source", "track.mp3"), []byte("новая музыка"), 0); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, readme), filepath.Join(target, "source", "track.mp3")} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "исходные байты" {
			t.Fatalf("копия связала изменяемые байты: %s: %q, %v", path, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "plan", "montage-history")); !os.IsNotExist(err) {
		t.Fatalf("журнал попал в снимок: %v", err)
	}
}

// TestPublicationLockSharesCanonicalRoot проверяет общую очередь писателей
// при обращении через разные имена одной папки проекта.
func TestPublicationLockSharesCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("символическая ссылка недоступна: %v", err)
	}
	first := LockProject(root)
	before := first.Revision()
	started, acquired := make(chan struct{}), make(chan uint64, 1)
	go func() {
		close(started)
		second := LockProject(alias)
		acquired <- second.Revision()
		second.Unlock()
	}()
	<-started
	select {
	case <-acquired:
		first.Unlock()
		t.Fatal("второй писатель прошёл удерживаемую границу")
	case <-time.After(50 * time.Millisecond):
	}
	first.Changed()
	first.Unlock()
	select {
	case revision := <-acquired:
		if revision != before+1 {
			t.Fatalf("потеряна ревизия публикации: %d → %d", before, revision)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("второй писатель не дождался освобождения")
	}
}

// Квитанция и PNG одного кадра участвуют в общей границе: смена только происхождения
// отменяет публикацию представлений, даже если изображение осталось прежним.
func TestPublicationContinuityOriginSnapshot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plan/batches/attempt/continuity/manifest.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"frames":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := LockProject(root)
	snapshot, err := SnapshotProject(root)
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"frames":{"M01-last.png":{"source":"новая версия"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lock = LockProject(root)
	defer lock.Unlock()
	if err := snapshot.Verify(root); err == nil {
		t.Fatal("смена происхождения не попала в общий снимок")
	}
}
