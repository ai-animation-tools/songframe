package scenarioapply

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
	"songframe/internal/scenario"
)

// Проверки сбоев публикации сценария: сбой до, между и после замен, повторный запуск,
// конфликт с внешней правкой, сохранность неизвестных новых данных и запрет записи при конфликте.
// Все проверки — на временных проектах, без настоящих клипов.

// newProject — минимальный проект с маркером и документами сценария.
func newProject(t *testing.T) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "Клип с пробелом")
	files := map[string]string{
		"plan/project.json":   `{"name":"Тест"}` + "\n",
		"plan/cast.json":      `{"cast":"old"}` + "\n",
		"plan/treatment.json": `{"treatment":"old"}` + "\n",
		"plan/scenes.json":    `{"scenes":"old"}` + "\n",
		"ROADMAP.md":          "# Старый план\n",
	}
	for name, text := range files {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

// newStore — хранилище в отдельном каталоге состояния, подключённое к шлюзу на время теста.
func newStore(t *testing.T) Store {
	t.Helper()
	store := NewStore(t.TempDir())
	store.RegisterWriteCheck()
	t.Cleanup(func() { projectfs.SetWriteCheck("scenario-apply", nil) })
	return store
}

// publication — типичная публикация: две замены, новый файл и удаление производного вида.
func publication() []Change {
	return []Change{
		{Path: "plan/cast.json", Next: []byte(`{"cast":"new"}` + "\n")},
		{Path: "plan/scenes.json", Next: []byte(`{"scenes":"new"}` + "\n")},
		{Path: "plan/storyboard.md", Next: []byte("# Раскадровка\n")},
		{Path: "ROADMAP.md", Next: nil},
	}
}

// tree — содержимое и права всех файлов проекта.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		result[filepath.ToSlash(rel)] = info.Mode().Perm().String() + " " + string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertTree(t *testing.T, want, got map[string]string) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("состав файлов\n  ждали: %v\n  есть:  %v", want, got)
	}
	for path, value := range want {
		if got[path] != value {
			t.Fatalf("%s\n  ждали: %q\n  есть:  %q", path, value, got[path])
		}
	}
}

// expectedAfter — дерево после успешной публикации publication().
func expectedAfter(t *testing.T, before map[string]string) map[string]string {
	t.Helper()
	after := map[string]string{}
	for path, value := range before {
		after[path] = value
	}
	after["plan/cast.json"] = "-rw-r----- " + `{"cast":"new"}` + "\n"
	after["plan/scenes.json"] = "-rw-r----- " + `{"scenes":"new"}` + "\n"
	after["plan/storyboard.md"] = "-rw------- # Раскадровка\n"
	delete(after, "ROADMAP.md")
	return after
}

// writeBlocked проверяет, что обычная запись документа сценария запрещена шлюзом.
func writeBlocked(t *testing.T, project string) {
	t.Helper()
	err := scenario.WriteDocument(project, "plan/treatment.json", map[string]any{})
	var blocked *projectfs.BlockedError
	if !errors.As(err, &blocked) || blocked.Root != project || len(blocked.Problems) != 1 ||
		blocked.Problems[0] != textRecoveryPending || !strings.Contains(err.Error(), textRecoveryPending) {
		t.Fatalf("запись не запрещена: %v", err)
	}
}

func TestPublishReplacesFilesAndClearsJournal(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	if err := store.Publish(project, publication()); err != nil {
		t.Fatal(err)
	}
	assertTree(t, expectedAfter(t, before), tree(t, project))
	if store.Pending(project) {
		t.Fatal("журнал остался после успешной публикации")
	}
	if _, err := os.Stat(store.directory(project)); !os.IsNotExist(err) {
		t.Fatalf("резервы не убраны: %v", err)
	}
	if err := scenario.WriteDocument(project, "plan/treatment.json", map[string]any{}); err != nil {
		t.Fatalf("запись после публикации: %v", err)
	}
}

func TestChangesSkipsUnchangedFiles(t *testing.T) {
	project, store := newProject(t), newStore(t)
	changes, err := store.Changes(project, []Change{
		{Path: "plan/cast.json", Next: []byte(`{"cast":"old"}` + "\n")},
		{Path: "plan/edit-list.md", Next: nil},
		{Path: "plan/scenes.json", Next: []byte("{}")},
	})
	if err != nil || len(changes) != 1 || changes[0].Path != "plan/scenes.json" {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	if err := store.Publish(project, nil); err != nil {
		t.Fatalf("пустая публикация: %v", err)
	}
}

// Сбой до первой замены (запись резерва) не трогает проект и не оставляет журнала.
func TestFailureBeforePublicationLeavesProject(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	t.Run("отказ резерва", func(t *testing.T) {
		forbidChanges(t)
		original := writeBackup
		t.Cleanup(func() { writeBackup = original })
		previous, err := os.ReadFile(filepath.Join(project, "plan/cast.json"))
		if err != nil {
			t.Fatal(err)
		}
		failure := errors.New("нет места для резерва")
		calls := 0
		writeBackup = func(path string, data []byte) error {
			calls++
			if path != filepath.Join(store.directory(project), "0.bak") || string(data) != string(previous) {
				t.Fatalf("неверный первый резерв: %s, %q", path, data)
			}
			return failure
		}
		checkPublicationFailure(t, store, project, store.Publish(project, publication()), failure)
		if calls != 1 {
			t.Fatalf("записей резерва: %d, ожидалась одна", calls)
		}
		assertTree(t, before, tree(t, project))
	})
	// Недопустимый путь отклоняется тоже до замен.
	err := store.Publish(project, []Change{{Path: "plan/cast.json", Next: []byte("{}")}, {Path: "plan/project.json", Next: []byte("{}")}})
	if err == nil || err.Error() != textUnsupportedFile("plan/project.json") {
		t.Fatalf("недопустимый файл: %v", err)
	}
	assertTree(t, before, tree(t, project))
}

// Сбой между заменами сразу откатывает уже заменённые файлы с их правами.
func TestFailureBetweenReplacementsRollsBack(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	changes := publication()
	fault := failOn(t, 2, false)
	checkPublicationFailure(t, store, project, store.Publish(project, changes), fault.publish)
	fault.checkReplacements(t, project, changes[:2])
	assertTree(t, before, tree(t, project))
}

// Сбой после всех замен (журнал не удалился) тоже откатывает публикацию целиком.
func TestFailureAfterPublicationRollsBack(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	original := removeJournal
	failure := errors.New("журнал занят")
	calls := 0
	removeJournal = func(path string) error {
		calls++
		if path != filepath.Join(store.directory(project), "pending.json") {
			t.Fatalf("чужой журнал: %s", path)
		}
		if calls == 1 {
			assertTree(t, expectedAfter(t, before), tree(t, project))
			return failure
		}
		assertTree(t, before, tree(t, project))
		return original(path)
	}
	t.Cleanup(func() { removeJournal = original })
	checkPublicationFailure(t, store, project, store.Publish(project, publication()), failure)
	if calls != 2 {
		t.Fatalf("удалений журнала: %d, ожидалось два", calls)
	}
	assertTree(t, before, tree(t, project))
}

// Если после возврата файлов нельзя убрать журнал, повторная запись всё ещё опасна.
// При новом открытии достаточно удалить журнал без повторной замены документов.
func TestRollbackJournalRemovalFailure(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := sourceTree(t, project)
	changes := publication()
	fault := failOn(t, 2, false)
	original := removeJournal
	t.Cleanup(func() { removeJournal = original })
	busy := errors.New("не удалось удалить журнал после отката")
	calls := 0
	removeJournal = func(string) error {
		calls++
		return busy
	}
	err := store.Publish(project, changes)
	var failure *incompleteRollback
	if !errors.As(err, &failure) || !errors.Is(failure.publication, fault.publish) ||
		!errors.Is(failure.rollback, busy) || calls != 1 || !store.Pending(project) {
		t.Fatalf("потерян отказ очистки журнала, попыток %d: %v", calls, err)
	}
	checkRollbackMessage(t, err, fault.publish, busy.Error())
	writeBlocked(t, project)
	assertSourceTree(t, before, project)
	removeJournal = original
	if err := NewStore(store.localDir).Recover(project); err != nil {
		t.Fatal(err)
	}
	fault.checkReplacements(t, project, changes[:2])
	assertSourceTree(t, before, project)
	if store.Pending(project) || projectfs.CheckWrite(project) != nil {
		t.Fatal("после удаления журнала не разрешена запись")
	}
}

// Неудачный откат оставляет журнал: запись запрещена, восстановление при открытии и повторный
// запуск возвращают прежние файлы и снимают запрет.
func TestIncompleteRollbackBlocksWritesUntilRecovery(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := tree(t, project)
	original := replaceFile
	changes := publication()
	fault := failOn(t, 2, true)
	err := store.Publish(project, changes)
	checkIncompleteRollback(t, err, fault.publish, fault.rollback, []string{changes[0].Path})
	partial := tree(t, project)
	want := maps.Clone(before)
	want[changes[0].Path] = expectedAfter(t, before)[changes[0].Path]
	assertTree(t, want, partial)
	profile := sourceTree(t, store.localDir)
	if !store.Pending(project) {
		t.Fatal("журнал удалён без восстановления")
	}
	writeBlocked(t, project)
	if err := store.Publish(project, publication()); err == nil || err.Error() != textRecoveryPending {
		t.Fatalf("публикация поверх журнала: %v", err)
	}
	fault.checkReplacements(t, project, changes[:2])
	assertTree(t, partial, tree(t, project))
	assertSourceTree(t, profile, store.localDir)
	replaceFile = original
	if err := store.Recover(project); err != nil {
		t.Fatal(err)
	}
	assertTree(t, before, tree(t, project))
	if store.Pending(project) || projectfs.CheckWrite(project) != nil {
		t.Fatal("после восстановления остался журнал или запрет записи")
	}
	// Повторный запуск ничего не делает.
	if err := store.Recover(project); err != nil {
		t.Fatal(err)
	}
	if err := store.RecoverAll(); err != nil {
		t.Fatal(err)
	}
	assertTree(t, before, tree(t, project))
}

// crash оставляет состояние «процесс прерван после k замен»: резервы и журнал записаны,
// применены первые k изменений.
func crash(t *testing.T, store Store, project string, changes []Change, k int) {
	t.Helper()
	absolutePath, _ := filepath.Abs(project)
	if _, _, err := store.begin(absolutePath, changes); err != nil {
		t.Fatal(err)
	}
	if err := apply(absolutePath, changes[:k]); err != nil {
		t.Fatal(err)
	}
}

// Прерывание на любой фазе восстанавливается при старте; повторный запуск ничего не меняет.
func TestRecoverAllAfterCrashAtEveryPhase(t *testing.T) {
	changes := publication()
	for k := 0; k <= len(changes); k++ {
		project, store := newProject(t), newStore(t)
		before := tree(t, project)
		crash(t, store, project, changes, k)
		writeBlocked(t, project)
		if err := store.RecoverAll(); err != nil {
			t.Fatalf("k=%d: %v", k, err)
		}
		assertTree(t, before, tree(t, project))
		if err := store.RecoverAll(); err != nil {
			t.Fatalf("повтор k=%d: %v", k, err)
		}
		if err := store.Publish(project, changes); err != nil {
			t.Fatalf("публикация после восстановления k=%d: %v", k, err)
		}
		assertTree(t, expectedAfter(t, before), tree(t, project))
	}
}

// Внешняя правка после сбоя — конфликт: ни один файл не перезаписывается и не удаляется,
// журнал и резервы остаются, запись в частично опубликованный проект запрещена.
func TestRecoveryConflictKeepsExternalEdits(t *testing.T) {
	changes := publication()
	cases := []struct {
		name       string
		applied    int
		path, edit string
	}{
		{"изменён опубликованный файл", 3, "plan/cast.json", `{"cast":"руками"}`},
		{"изменён новый файл", 3, "plan/storyboard.md", "# Новые данные\n"},
		{"удалённый файл создан заново", 4, "ROADMAP.md", "# Свой план\n"},
		{"не опубликованный ещё файл изменён", 1, "plan/scenes.json", `{"scenes":"руками"}`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			project, store := newProject(t), newStore(t)
			crash(t, store, project, changes, item.applied)
			if err := os.WriteFile(filepath.Join(project, filepath.FromSlash(item.path)), []byte(item.edit), 0o644); err != nil {
				t.Fatal(err)
			}
			edited, profile := tree(t, project), tree(t, store.localDir)
			directory := store.directory(project)

			forbidChanges(t)
			for _, step := range []struct {
				name string
				run  func() error
			}{
				{"открытие", func() error { return store.Recover(project) }},
				{"запуск", store.RecoverAll},
			} {
				err := step.run()
				var conflict *FileConflictError
				if !errors.As(err, &conflict) || conflict.Path != item.path || conflict.Directory != directory {
					t.Fatalf("%s: ожидался конфликт %s в %s: %v", step.name, item.path, directory, err)
				}
				if !strings.Contains(err.Error(), item.path) || !strings.Contains(err.Error(), filepath.Join(directory, "pending.json")) {
					t.Fatalf("%s: потерян путь файла или журнала: %v", step.name, err)
				}
				writeBlocked(t, project)
				assertTree(t, edited, tree(t, project))
				assertTree(t, profile, tree(t, store.localDir))
			}
		})
	}
}

// Проект перенесён или без маркера: восстановление не создаёт папку из резервов и сохраняет журнал.
func TestRecoveryProjectUnavailable(t *testing.T) {
	project, store := newProject(t), newStore(t)
	before := sourceTree(t, project)
	crash(t, store, project, publication(), 2)
	moved := project + "-перенесён"
	if err := os.Rename(project, moved); err != nil {
		t.Fatal(err)
	}
	t.Run("по прежнему пути нет проекта", func(t *testing.T) {
		checkRecoveryRefusal(t, store, project, moved, projectUnavailable{project}, project)
		if _, err := os.Lstat(project); !os.IsNotExist(err) {
			t.Fatal("папка проекта создана из резервов")
		}
	})
	if err := os.Rename(moved, project); err != nil {
		t.Fatal(err)
	}
	if err := store.RecoverAll(); err != nil {
		t.Fatalf("после возврата папки: %v", err)
	}
	assertSourceTree(t, before, project)
	if store.Pending(project) || projectfs.CheckWrite(project) != nil {
		t.Fatal("после возврата проекта запись не разрешена")
	}
}

// Неверный журнал не восстанавливается и не удаляется.
func TestRecoveryRejectsInvalidJournal(t *testing.T) {
	project, store := newProject(t), newStore(t)
	crash(t, store, project, publication(), 1)
	pendingPath := filepath.Join(store.directory(project), "pending.json")
	data, _ := os.ReadFile(pendingPath)
	broken := strings.Replace(string(data), `"plan/cast.json"`, `"plan/project.json"`, 1)
	if err := os.WriteFile(pendingPath, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Recover(project); err == nil || !strings.Contains(err.Error(), textRecoveryFormatInvalid) {
		t.Fatalf("неверный журнал: %v", err)
	}
	if !store.Pending(project) {
		t.Fatal("журнал удалён")
	}
}

// Повреждённый резерв останавливает восстановление до любых замен.
func TestRecoveryRejectsDamagedBackup(t *testing.T) {
	// Помимо первого резерва портим второй. Первый уже можно прочитать,
	// но до проверки всего набора возвращать его рано.
	for _, item := range []struct {
		name   string
		index  int
		stream bool
	}{
		{"кастинг", 0, false},
		{"сцены", 1, false},
		{"манифест аниматика", 1, true},
	} {
		t.Run(item.name, func(t *testing.T) {
			store := newStore(t)
			var project string
			var changes []Change
			if item.stream {
				project, changes = animaticPublication(t, false)
			} else {
				project, changes = newProject(t), publication()
			}
			before := sourceTree(t, project)
			if item.stream {
				_, record, err := store.begin(project, changes)
				if err != nil {
					t.Fatal(err)
				}
				if err := applyTree(project, record, changes); err != nil {
					t.Fatal(err)
				}
			} else {
				crash(t, store, project, changes, 2)
			}
			backup := filepath.Join(store.directory(project), fmt.Sprintf("%d.bak", item.index))
			data, err := os.ReadFile(backup)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(backup, []byte("мусор"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Run("отказ", func(t *testing.T) {
				path := changes[item.index].Path
				checkRecoveryRefusal(t, store, project, project, backupDamaged{path}, path)
			})
			if err := os.WriteFile(backup, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := store.Recover(project); err != nil {
				t.Fatal(err)
			}
			assertSourceTree(t, before, project)
			if store.Pending(project) || projectfs.CheckWrite(project) != nil {
				t.Fatal("после возврата резерва запись не разрешена")
			}
		})
	}
}

// Ссылка на месте файла публикации не разыменовывается.
func TestPublishRejectsSymlinks(t *testing.T) {
	project, store := newProject(t), newStore(t)
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(project, "plan", "cast.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "plan", "cast.json")); err != nil {
		t.Skip("ссылки недоступны:", err)
	}
	err := store.Publish(project, publication())
	if err == nil || err.Error() != textOrdinaryPathRequired("plan/cast.json", false) {
		t.Fatalf("ссылка: %v", err)
	}
	if data, _ := os.ReadFile(outside); string(data) != "{}" {
		t.Fatal("файл вне проекта изменён")
	}
}
