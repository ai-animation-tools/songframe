package scenarioapply

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/projectfs"
)

// sourceMode отличает нулевые права от отсутствия записи.
func sourceMode(value uint32) *uint32 { return &value }

// sourcePut создаёт синтетический файл с точными правами для проверки журнала.
func sourcePut(t *testing.T, name, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

// sourceTree учитывает пустые каталоги и права: одного прежнего файлового дерева мало
// для первого сохранения и удаления последнего изображения произвольного типа.
func sourceTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == root {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		value := fmt.Sprintf("d %04o", info.Mode().Perm())
		if !entry.IsDir() {
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			value = fmt.Sprintf("f %04o %s", info.Mode().Perm(), data)
		}
		result[filepath.ToSlash(relative)] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// assertSourceTree сверяет весь комплект, включая папки без файлов.
func assertSourceTree(t *testing.T, want map[string]string, root string) {
	t.Helper()
	if got := sourceTree(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("дерево проекта изменилось:\nполучено %#v\nожидалось %#v", got, want)
	}
}

// sourcePublication сочетает замену трека, создание и удаление изображения, старую пустую
// папку и новую папку. Наличие кастинга меняет только состав той же публикации.
func sourcePublication(t *testing.T, withCast bool) (string, []Change, []DirectoryChange) {
	t.Helper()
	project := newProject(t)
	if !withCast {
		if err := os.Remove(filepath.Join(project, "plan", "cast.json")); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"source/track.mp3": "старый трек", "source/old/image.png": "старое изображение",
		"source/manifest.json": "старая опись", "source/unlisted.txt": "чужой исходник",
	} {
		sourcePut(t, filepath.Join(project, filepath.FromSlash(name)), data, 0o640)
	}
	if err := os.Chmod(filepath.Join(project, "source", "old"), 0o751); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(project, "source", "unused"), 0o711); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(project, "source", "unused"), 0o711); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	track, image := filepath.Join(stage, "track.mp3"), filepath.Join(stage, "image.png")
	sourcePut(t, track, "новый трек", 0o644)
	sourcePut(t, image, "новое изображение", 0o604)
	files := []Change{
		{Path: "source/track.mp3", SourcePath: track, NextMode: sourceMode(0o644)},
		{Path: "source/new/image.png", SourcePath: image, NextMode: sourceMode(0o604)},
		{Path: "source/old/image.png"}, {Path: "source/manifest.json", Next: []byte("новая опись")},
	}
	if withCast {
		files = append(files, Change{Path: "plan/cast.json", Next: []byte("новый кастинг")}, Change{Path: "plan/scenes.json", Next: []byte("новая карта references")})
	}
	return project, files, []DirectoryChange{{Path: "source/new", NextMode: sourceMode(0o750)}, {Path: "source/old"}, {Path: "source/unused"}}
}

// TestSourcePublicationCommitsTree проверяет единый результат и права обеих веток.
func TestSourcePublicationCommitsTree(t *testing.T) {
	for _, withCast := range []bool{false, true} {
		t.Run(fmt.Sprint(withCast), func(t *testing.T) {
			project, files, dirs := sourcePublication(t, withCast)
			store := newStore(t)
			expected := sourceTree(t, project)
			expected["source/track.mp3"] = "f 0644 новый трек"
			expected["source/new"] = "d 0750"
			expected["source/new/image.png"] = "f 0604 новое изображение"
			expected["source/manifest.json"] = "f 0640 новая опись"
			delete(expected, "source/old/image.png")
			delete(expected, "source/old")
			delete(expected, "source/unused")
			if withCast {
				expected["plan/cast.json"] = "f 0640 новый кастинг"
				expected["plan/scenes.json"] = "f 0640 новая карта references"
			}
			if err := store.PublishTree(project, files, dirs); err != nil {
				t.Fatal(err)
			}
			assertSourceTree(t, expected, project)
			if store.Pending(project) {
				t.Fatal("успех оставил журнал")
			}
		})
	}
}

// TestSourcePublicationMetadataFailureRollsBack возвращает уже опубликованные медиа и
// пустые папки при отказе байтовой записи; прежний fault hook остаётся рабочим.
func TestSourcePublicationMetadataFailureRollsBack(t *testing.T) {
	for _, withCast := range []bool{false, true} {
		t.Run(fmt.Sprint(withCast), func(t *testing.T) {
			project, files, dirs := sourcePublication(t, withCast)
			store := newStore(t)
			before := sourceTree(t, project)
			failOn(t, 1, false)
			if err := store.PublishTree(project, files, dirs); err == nil {
				t.Fatal("ожидался отказ описи")
			}
			assertSourceTree(t, before, project)
			if store.Pending(project) {
				t.Fatal("полный откат оставил pending")
			}
		})
	}
}

// TestSourcePublicationInterruptedPhases проверяет каждый префикс замен с кастингом и без.
// Новый Store восстанавливает точное дерево и права; повторный Recover ничего не меняет.
func TestSourcePublicationInterruptedPhases(t *testing.T) {
	for _, withCast := range []bool{false, true} {
		countFiles := 4
		if withCast {
			countFiles = 6
		}
		for count := 0; count <= countFiles; count++ {
			t.Run(fmt.Sprintf("cast=%t/files=%d", withCast, count), func(t *testing.T) {
				project, files, dirs := sourcePublication(t, withCast)
				store := newStore(t)
				before := sourceTree(t, project)
				_, record, err := store.beginTree(project, files, dirs)
				if err != nil {
					t.Fatal(err)
				}
				if err := createDirectories(project, record.Directories, true); err != nil {
					t.Fatal(err)
				}
				partial := record
				partial.Files = record.Files[:count]
				partial.Directories = nil
				if err := applyTree(project, partial, files[:count]); err != nil {
					t.Fatal(err)
				}
				if count == len(files) {
					if err := finishDirectories(project, record.Directories, true); err != nil {
						t.Fatal(err)
					}
				}
				if err := projectfs.CheckWrite(project); err == nil {
					t.Fatal("pending не блокирует запись")
				}
				restarted := NewStore(store.localDir)
				if err := restarted.RecoverAll(); err != nil {
					t.Fatal(err)
				}
				assertSourceTree(t, before, project)
				if err := restarted.Recover(project); err != nil {
					t.Fatal(err)
				}
				assertSourceTree(t, before, project)
			})
		}
	}
}

// TestSourcePublicationFirstSaveRestoresAbsentSource учитывает само появление source и
// вложенных папок: после аварии первого сохранения каталог source снова отсутствует.
func TestSourcePublicationFirstSaveRestoresAbsentSource(t *testing.T) {
	project := newProject(t)
	store := newStore(t)
	before := sourceTree(t, project)
	stage := filepath.Join(t.TempDir(), "image.png")
	sourcePut(t, stage, "первое изображение", 0o644)
	files := []Change{{Path: "source/nested/deep/image.png", SourcePath: stage, NextMode: sourceMode(0o644)}}
	dirs := []DirectoryChange{{Path: "source/nested/deep", NextMode: sourceMode(0o711)}}
	_, record, err := store.beginTree(project, files, dirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyTree(project, record, files); err != nil {
		t.Fatal(err)
	}
	if err := NewStore(store.localDir).Recover(project); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
}

// TestSourcePublicationDirectoryOnly сохраняет и возвращает пустые вложенные папки без
// фиктивного изменения JSON: каталог является самостоятельной записью общего журнала.
func TestSourcePublicationDirectoryOnly(t *testing.T) {
	project := newProject(t)
	store := newStore(t)
	before := sourceTree(t, project)
	dirs := []DirectoryChange{{Path: "source/empty/inside", NextMode: sourceMode(0o751)}}
	_, record, err := store.beginTree(project, nil, dirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyTree(project, record, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Recover(project); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
	if err := store.PublishTree(project, nil, dirs); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(project, "source", "empty", "inside")); err != nil || info.Mode().Perm() != 0o751 {
		t.Fatalf("права пустой папки: %v, %v", info, err)
	}
}

// TestSourcePublicationExternalDirectoryFileBlocksAllRecovery сохраняет внешнюю правку
// и не возвращает даже трек при конфликте в созданной операцией папке.
func TestSourcePublicationExternalDirectoryFileBlocksAllRecovery(t *testing.T) {
	project, files, dirs := sourcePublication(t, true)
	store := newStore(t)
	_, record, err := store.beginTree(project, files, dirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyTree(project, record, files); err != nil {
		t.Fatal(err)
	}
	sourcePut(t, filepath.Join(project, "source", "new", "external.txt"), "внешняя правка", 0o644)
	before := sourceTree(t, project)
	if err := NewStore(store.localDir).Recover(project); err == nil || !strings.Contains(err.Error(), "external.txt") {
		t.Fatalf("ожидался конфликт: %v", err)
	}
	assertSourceTree(t, before, project)
	if !store.Pending(project) {
		t.Fatal("конфликт удалил журнал")
	}
}

// TestSourcePublicationPartialStreamTempRemoved проверяет запись принадлежности temp:
// оборванное копирование не оставляет лишний файл или новый каталог после восстановления.
func TestSourcePublicationPartialStreamTempRemoved(t *testing.T) {
	project, files, dirs := sourcePublication(t, false)
	store := newStore(t)
	before := sourceTree(t, project)
	_, record, err := store.beginTree(project, files, dirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := createDirectories(project, record.Directories, true); err != nil {
		t.Fatal(err)
	}
	sourcePut(t, filepath.Join(project, filepath.FromSlash(record.Files[1].Temporary)), "оборванный поток", 0o600)
	if err := NewStore(store.localDir).Recover(project); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
}

// TestSourcePublicationStreamingFailureKeepsRecovery ломает публикацию и возврат потока.
// Журнал остаётся, новый Store после снятия отказа возвращает все исходники и каталоги.
func TestSourcePublicationStreamingFailureKeepsRecovery(t *testing.T) {
	project, files, dirs := sourcePublication(t, true)
	store := newStore(t)
	before := sourceTree(t, project)
	original := copyStream
	t.Cleanup(func() { copyStream = original })
	calls := 0
	copyStream = func(target, temporary, source string, mode os.FileMode) error {
		if temporary != "" {
			calls++
			if calls >= 2 {
				return errors.New("поток недоступен")
			}
		}
		return original(target, temporary, source, mode)
	}
	if err := store.PublishTree(project, files, dirs); err == nil {
		t.Fatal("ожидался отказ потока и отката")
	}
	if !store.Pending(project) {
		t.Fatal("неполный откат удалил журнал")
	}
	if err := projectfs.CheckWrite(project); err == nil {
		t.Fatal("неполный откат не блокирует запись")
	}
	copyStream = original
	if err := NewStore(store.localDir).Recover(project); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
}

// TestSourcePublicationChangesSeesMode отличает смену прав от неизменного файла.
func TestSourcePublicationChangesSeesMode(t *testing.T) {
	project, files, _ := sourcePublication(t, false)
	candidate := files[0]
	candidate.SourcePath = filepath.Join(project, "source", "track.mp3")
	store := newStore(t)
	changes, err := store.Changes(project, []Change{candidate})
	if err != nil || len(changes) != 1 {
		t.Fatalf("смена прав потеряна: %v, %v", changes, err)
	}
	candidate.NextMode = sourceMode(0o640)
	changes, err = store.Changes(project, []Change{candidate})
	if err != nil || len(changes) != 0 {
		t.Fatalf("неизменный файл: %v, %v", changes, err)
	}
}

// TestSourcePublicationRejectsUnsafeTargets охватывает исходники, обход пути и ссылки.
func TestSourcePublicationRejectsUnsafeTargets(t *testing.T) {
	for _, name := range []string{"source/track.mp3", "source/custom/nested/image.png", "source/.gitkeep"} {
		if !AllowedTarget(name) {
			t.Errorf("обычный исходник запрещён: %s", name)
		}
	}
	for _, name := range []string{"source", "source/../plan/project.json", "source//track.mp3", "source/./track.mp3", "source\\track.mp3", "/source/track.mp3"} {
		if AllowedTarget(name) {
			t.Errorf("опасный путь разрешён: %s", name)
		}
	}
	project, files, _ := sourcePublication(t, false)
	store := newStore(t)
	before := sourceTree(t, project)
	if err := store.PublishTree(project, files[:1], []DirectoryChange{{Path: "plan", NextMode: sourceMode(0o755)}}); err == nil {
		t.Fatal("явная чужая папка разрешена")
	}
	assertSourceTree(t, before, project)
	if err := os.Symlink(t.TempDir(), filepath.Join(project, "source", "linked")); err != nil {
		t.Skipf("ссылки недоступны: %v", err)
	}
	if err := store.PublishTree(project, []Change{{Path: "source/linked/image.png", SourcePath: files[0].SourcePath}}, nil); err == nil {
		t.Fatal("запись через ссылку разрешена")
	}
}

// TestSourcePublicationRejectsForgedTemporary запрещает журналу убирать внешний путь,
// даже когда он объявлен временным файлом потоковой операции.
func TestSourcePublicationRejectsForgedTemporary(t *testing.T) {
	project, files, dirs := sourcePublication(t, false)
	store := newStore(t)
	directory, record, err := store.beginTree(project, files, dirs)
	if err != nil {
		t.Fatal(err)
	}
	record.Files[0].Temporary = "source/unlisted.txt"
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "pending.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	before := sourceTree(t, project)
	if err := store.Recover(project); err == nil {
		t.Fatal("поддельный временный путь принят")
	}
	assertSourceTree(t, before, project)
}

// sourceExitReader завершает дочерний процесс внутри writer после первой порции.
// Это оставляет настоящий незакрытый temp вместо имитации уже завершённых rename.
type sourceExitReader struct{ read bool }

// Read обрывает процесс после записи первых байтов в собственный временный файл журнала.
func (reader *sourceExitReader) Read(buffer []byte) (int, error) {
	if reader.read {
		os.Exit(73)
	}
	reader.read = true
	return copy(buffer, "часть большого медиа"), nil
}

// TestSourcePublicationProcessCrashRecoversOwnTemp проверяет настоящее завершение процесса
// посреди записи медиа. Тест не запускает приложение или FFmpeg.
func TestSourcePublicationProcessCrashRecoversOwnTemp(t *testing.T) {
	if os.Getenv("SONGFRAME_TEST_SOURCE_CRASH") == "1" {
		project, local := os.Getenv("SONGFRAME_TEST_SOURCE_PROJECT"), os.Getenv("SONGFRAME_TEST_SOURCE_LOCAL")
		store := NewStore(local)
		files := []Change{{Path: "source/new/image.png", SourcePath: os.Getenv("SONGFRAME_TEST_SOURCE_INPUT"), NextMode: sourceMode(0o644)}}
		_, record, err := store.beginTree(project, files, []DirectoryChange{{Path: "source/new", NextMode: sourceMode(0o755)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := createDirectories(project, record.Directories, true); err != nil {
			t.Fatal(err)
		}
		item := record.Files[0]
		if err := projectfs.WriteFileFromTemporary(filepath.Join(project, filepath.FromSlash(item.Path)), filepath.Join(project, filepath.FromSlash(item.Temporary)), &sourceExitReader{}, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Fatal("поток не завершил процесс")
	}
	project := newProject(t)
	local := t.TempDir()
	stage := filepath.Join(t.TempDir(), "input.png")
	sourcePut(t, stage, "медиа", 0o644)
	before := sourceTree(t, project)
	command := exec.Command(os.Args[0], "-test.run=^TestSourcePublicationProcessCrashRecoversOwnTemp$")
	command.Env = append(os.Environ(), "SONGFRAME_TEST_SOURCE_CRASH=1", "SONGFRAME_TEST_SOURCE_PROJECT="+project, "SONGFRAME_TEST_SOURCE_LOCAL="+local, "SONGFRAME_TEST_SOURCE_INPUT="+stage)
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("дочерний процесс: %v\n%s", err, output)
	}
	store := NewStore(local)
	store.RegisterWriteCheck()
	t.Cleanup(func() { projectfs.SetWriteCheck("scenario-apply", nil) })
	if !store.Pending(project) {
		t.Fatal("обрыв не оставил pending")
	}
	if err := store.RecoverAll(); err != nil {
		t.Fatal(err)
	}
	assertSourceTree(t, before, project)
}

// sourceBoundedReader проверяет, что запись потока не требует ReadAll.
type sourceBoundedReader struct{ remaining int }

// Read ограничивает размер запрошенной порции независимо от общего размера медиа.
func (reader *sourceBoundedReader) Read(buffer []byte) (int, error) {
	if len(buffer) > 64*1024 {
		return 0, errors.New("запрошен неограниченный буфер")
	}
	if reader.remaining == 0 {
		return 0, io.EOF
	}
	count := min(len(buffer), reader.remaining)
	clear(buffer[:count])
	reader.remaining -= count
	return count, nil
}

// TestSourcePublicationAtomicStreamUsesBoundedBuffer проверяет общий атомарный writer:
// размер буфера не растёт вместе с объёмом исходника.
func TestSourcePublicationAtomicStreamUsesBoundedBuffer(t *testing.T) {
	name := filepath.Join(t.TempDir(), "track.mp3")
	if err := projectfs.WriteFileFrom(name, &sourceBoundedReader{remaining: 2 * 1024 * 1024}, 0o640); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(name); err != nil || info.Size() != 2*1024*1024 || info.Mode().Perm() != 0o640 {
		t.Fatalf("поток не записан с точным размером и правами: %v, %v", info, err)
	}
}
