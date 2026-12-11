package scenarioapply

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
)

// animaticPublication повторяет комплект полной сборки: три потоковые замены,
// удаление старой страницы и, при смене имени, удаление прежнего MP4 тем же журналом.
// Произвольные байты вместо видео позволяют проверять публикацию без кодеков.
func animaticPublication(t *testing.T, renameVideo bool) (string, []Change) {
	t.Helper()
	project := newProject(t)
	prefix := "plan/animatic/latest/"
	for name, data := range map[string]string{
		"animatic.mp4": "прежний MP4\x00", "manifest.json": "{\n  \"video_file\": \"animatic.mp4\", \"extra\": null\n}\n",
		"README.md": "# Прежний аниматик\r\n", "index.html": "<html>Прежняя страница</html>\n",
	} {
		sourcePut(t, filepath.Join(project, filepath.FromSlash(prefix+name)), data, 0o640)
	}
	videoName := "animatic.mp4"
	if renameVideo {
		videoName = "animatic-new.mp4"
	}
	stage := t.TempDir()
	files := []Change{}
	for _, file := range []struct{ name, data string }{
		{videoName, "новый MP4\x00"},
		{"manifest.json", fmt.Sprintf("{\n  \"video_file\": %q, \"extra\": null\n}\n", videoName)},
		{"README.md", "# Новый аниматик\r\n"},
	} {
		input := filepath.Join(stage, file.name)
		sourcePut(t, input, file.data, 0o604)
		files = append(files, Change{Path: prefix + file.name, SourcePath: input})
	}
	files = append(files, Change{Path: prefix + "index.html"})
	if renameVideo {
		files = append(files, Change{Path: prefix + "animatic.mp4"})
	}
	return project, files
}

// TestAnimaticPublicationAllowedTargets ограничивает расширение готовым комплектом latest:
// кэш, вложенные пути и посторонние файлы не становятся целями общего журнала.
func TestAnimaticPublicationAllowedTargets(t *testing.T) {
	for _, name := range []string{"animatic.mp4", "animatic-new.mp4", "manifest.json", "README.md", "index.html"} {
		if !AllowedTarget("plan/animatic/latest/" + name) {
			t.Errorf("файл готового комплекта запрещён: %s", name)
		}
	}
	for _, name := range []string{
		"plan/animatic/latest", "plan/animatic/latest/other.json", "plan/animatic/latest/video.webm",
		"plan/animatic/latest/nested/video.mp4", "plan/animatic/latest/../video.mp4",
		"plan/animatic/latest//video.mp4", "plan/animatic/latest/video.mp4/child",
		"plan/animatic/.cache/video.mp4", "plan/animatic/other/video.mp4",
	} {
		if AllowedTarget(name) {
			t.Errorf("посторонний путь разрешён: %s", name)
		}
	}
}

// TestAnimaticPublicationCommitsStreamedBundle проверяет новые байты и права всего
// комплекта при сохранении имени ролика и при публикации нового имени.
func TestAnimaticPublicationCommitsStreamedBundle(t *testing.T) {
	for _, renameVideo := range []bool{false, true} {
		t.Run(fmt.Sprint(renameVideo), func(t *testing.T) {
			project, files := animaticPublication(t, renameVideo)
			store := newStore(t)
			expected := sourceTree(t, project)
			for _, file := range files {
				if file.SourcePath == "" {
					delete(expected, file.Path)
					continue
				}
				data, err := os.ReadFile(file.SourcePath)
				if err != nil {
					t.Fatal(err)
				}
				expected[file.Path] = "f 0604 " + string(data)
			}
			changes, err := store.Changes(project, files)
			if err != nil || len(changes) != len(files) {
				t.Fatalf("потеряны изменения комплекта: %d, %v", len(changes), err)
			}
			if err := store.Publish(project, changes); err != nil {
				t.Fatal(err)
			}
			assertSourceTree(t, expected, project)
			if store.Pending(project) {
				t.Fatal("успех оставил журнал")
			}
		})
	}
}

// TestAnimaticPublicationSecondStreamFailureRollsBack отказывает при второй потоковой
// замене, когда MP4 уже опубликован. Отказ возвращает точные прежние файлы и права.
func TestAnimaticPublicationSecondStreamFailureRollsBack(t *testing.T) {
	for _, renameVideo := range []bool{false, true} {
		t.Run(fmt.Sprint(renameVideo), func(t *testing.T) {
			project, files := animaticPublication(t, renameVideo)
			store := newStore(t)
			before := sourceTree(t, project)
			original := copyStream
			t.Cleanup(func() { copyStream = original })
			calls := 0
			copyStream = func(target, temporary, source string, mode os.FileMode) error {
				if temporary != "" {
					calls++
					if calls == 2 {
						data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(files[0].Path)))
						if err != nil || string(data) != "новый MP4\x00" {
							t.Fatalf("первый перенос не выполнен до отказа второго: %q, %v", data, err)
						}
						return errors.New("отказ второго переноса")
					}
				}
				return original(target, temporary, source, mode)
			}
			if err := store.Publish(project, files); err == nil || !strings.Contains(err.Error(), "отказ второго переноса") {
				t.Fatalf("отказ второго переноса не обнаружен: %v", err)
			}
			assertSourceTree(t, before, project)
			if store.Pending(project) {
				t.Fatal("полный откат оставил журнал")
			}
		})
	}
}

// TestAnimaticPublicationInterruptedStreamRecovers моделирует остановку после каждого
// префикса замен и внутри следующего потока. Для восстановления staging уже не нужен.
func TestAnimaticPublicationInterruptedStreamRecovers(t *testing.T) {
	for _, renameVideo := range []bool{false, true} {
		_, sample := animaticPublication(t, renameVideo)
		for count := 0; count <= len(sample); count++ {
			t.Run(fmt.Sprintf("rename=%t/files=%d", renameVideo, count), func(t *testing.T) {
				project, files := animaticPublication(t, renameVideo)
				store := newStore(t)
				before := sourceTree(t, project)
				_, record, err := store.begin(project, files)
				if err != nil {
					t.Fatal(err)
				}
				partial := record
				partial.Files = record.Files[:count]
				if err := applyTree(project, partial, files[:count]); err != nil {
					t.Fatal(err)
				}
				if count < 3 {
					item := record.Files[count]
					sourcePut(t, filepath.Join(project, filepath.FromSlash(item.Temporary)), "оборванный поток", 0o600)
				}
				if err := os.RemoveAll(filepath.Dir(files[0].SourcePath)); err != nil {
					t.Fatal(err)
				}
				if err := projectfs.CheckWrite(project); err == nil {
					t.Fatal("прерванная публикация не блокирует запись")
				}
				restarted := NewStore(store.localDir)
				if err := restarted.Recover(project); err != nil {
					t.Fatal(err)
				}
				assertSourceTree(t, before, project)
				if err := restarted.Recover(project); err != nil {
					t.Fatal(err)
				}
				assertSourceTree(t, before, project)
				if err := projectfs.CheckWrite(project); err != nil {
					t.Fatalf("восстановление не сняло блокировку: %v", err)
				}
			})
		}
	}
}

// TestAnimaticPublicationRollbackFailureKeepsRecovery оставляет pending при отказе
// публикации и возврата MP4. Новое хранилище восстанавливает комплект из резервов.
func TestAnimaticPublicationRollbackFailureKeepsRecovery(t *testing.T) {
	project, files := animaticPublication(t, false)
	store := newStore(t)
	before := sourceTree(t, project)
	original := copyStream
	t.Cleanup(func() { copyStream = original })
	calls := 0
	copyStream = func(target, temporary, source string, mode os.FileMode) error {
		if temporary != "" {
			calls++
			if calls >= 2 {
				return errors.New("поток и откат недоступны")
			}
		}
		return original(target, temporary, source, mode)
	}
	if err := store.Publish(project, files); err == nil {
		t.Fatal("отказ публикации и отката не обнаружен")
	}
	if !store.Pending(project) {
		t.Fatal("неполный откат удалил журнал")
	}
	if err := projectfs.CheckWrite(project); err == nil {
		t.Fatal("неполный откат не блокирует запись")
	}
	copyStream = original
	if err := os.RemoveAll(filepath.Dir(files[0].SourcePath)); err != nil {
		t.Fatal(err)
	}
	restarted := NewStore(store.localDir)
	if err := restarted.RecoverAll(); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
	if restarted.Pending(project) {
		t.Fatal("восстановление оставило журнал")
	}
	if err := projectfs.CheckWrite(project); err != nil {
		t.Fatalf("восстановление не сняло блокировку: %v", err)
	}
}
