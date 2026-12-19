package scenarioapply

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/projectfs"
)

// movePublication — синтетический пакет и журнал расхода: внутри есть медиа и пустая
// папка с отдельными правами. Публикация меняет только workflow, план опор и путь расхода.
func movePublication(t *testing.T) (string, Store, DirectoryMove, []Change) {
	t.Helper()
	project, store := newProject(t), newStore(t)
	move := DirectoryMove{From: "plan/batches/M01-one", To: "plan/awaiting/M01"}
	files := map[string]string{
		move.From + "/keyframe-prompts.json": "прежняя опора\n",
		move.From + "/workflow.json":         "прежний workflow\n",
		move.From + "/frames/original.png":   "неизменяемые синтетические байты оригинала",
		"plan/spend.json":                    "прежняя сумма и дата\n",
	}
	for relative, data := range files {
		name := filepath.Join(project, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(data), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(project, filepath.FromSlash(move.From), "empty"), 0o710); err != nil {
		t.Fatal(err)
	}
	mode := uint32(0o600)
	changes := []Change{
		{Path: move.From + "/workflow.json", Next: []byte("готовый workflow\n"), NextMode: &mode},
		{Path: "plan/spend.json", Next: []byte("новая папка, прежние сумма и дата\n")},
		{Path: move.From + "/keyframe-prompts.json", Next: []byte("новая опора\n")},
	}
	return project, store, move, changes
}

// publishPackageMove соблюдает ту же границу, что shot_workflow park.
func publishPackageMove(project string, store Store, move DirectoryMove, changes []Change) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	defer lock.Changed()
	return store.PublishMoveLocked(project, move, changes)
}

// TestPackageMovePublishesTogether подтверждает единый итог: путь, новые документы,
// неизменённые байты медиа и точные права каталогов, без pending.json после успеха.
func TestPackageMovePublishesTogether(t *testing.T) {
	project, store, move, changes := movePublication(t)
	if err := publishPackageMove(project, store, move, changes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(move.From))); !os.IsNotExist(err) {
		t.Fatalf("прежняя папка осталась: %v", err)
	}
	for relative, want := range map[string]string{
		move.To + "/keyframe-prompts.json": string(changes[2].Next),
		move.To + "/workflow.json":         string(changes[0].Next),
		move.To + "/frames/original.png":   "неизменяемые синтетические байты оригинала",
		"plan/spend.json":                  string(changes[1].Next),
	} {
		got, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(relative)))
		if err != nil || string(got) != want {
			t.Fatalf("итог %s: %v", relative, err)
		}
	}
	for relative, mode := range map[string]os.FileMode{move.To + "/empty": 0o710, move.To + "/workflow.json": 0o600} {
		info, err := os.Stat(filepath.Join(project, filepath.FromSlash(relative)))
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("права %s: %v", relative, err)
		}
	}
	if store.Pending(project) {
		t.Fatal("после успеха остался журнал")
	}
}

// TestPackageMoveFailuresRollback проверяет отказы резерва до публикации, самого rename,
// записи расхода после rename и удаления pending.json. Все возвращают точное прежнее дерево.
func TestPackageMoveFailuresRollback(t *testing.T) {
	for _, point := range []string{"backup", "move", "spend", "commit"} {
		t.Run(point, func(t *testing.T) {
			project, store, move, changes := movePublication(t)
			before := tree(t, project)
			backup, rename, replace, remove := writeBackup, renameDirectory, replaceFile, removeJournal
			t.Cleanup(func() { writeBackup, renameDirectory, replaceFile, removeJournal = backup, rename, replace, remove })
			failed := false
			fail := func() bool {
				if failed {
					return false
				}
				failed = true
				return true
			}
			switch point {
			case "backup":
				writeBackup = func(string, []byte) error { return errors.New("отказ резерва до публикации") }
			case "move":
				renameDirectory = func(from, to string) error {
					if fail() {
						return errors.New("отказ переноса")
					}
					return rename(from, to)
				}
			case "spend":
				replaceFile = func(name string, data []byte, mode os.FileMode) error {
					if filepath.Base(name) == "spend.json" && fail() {
						return errors.New("отказ расхода после переноса")
					}
					return replace(name, data, mode)
				}
			case "commit":
				removeJournal = func(name string) error {
					if fail() {
						return errors.New("отказ завершения публикации")
					}
					return remove(name)
				}
			}
			if err := publishPackageMove(project, store, move, changes); err == nil {
				t.Fatal("отказ не получен")
			}
			assertTree(t, before, tree(t, project))
			if store.Pending(project) {
				t.Fatal("после полного отката остался журнал")
			}
			if _, err := os.Stat(filepath.Join(project, "plan", "awaiting")); !os.IsNotExist(err) {
				t.Fatalf("откат оставил новую родительскую папку: %v", err)
			}
		})
	}
}

// interruptedPackageMove оставляет настоящий pending.json на выбранном месте обрыва.
// Процесс не убивается: синтетическое состояние равно точке между штатными операциями.
func interruptedPackageMove(t *testing.T, point string) (string, Store, DirectoryMove, map[string]string) {
	t.Helper()
	project, store, move, changes := movePublication(t)
	before := tree(t, project)
	_, record, err := store.beginMove(project, changes, nil, &move)
	if err != nil {
		t.Fatal(err)
	}
	if point == "before" {
		return project, store, move, before
	}
	if err := createDirectories(project, record.Directories, true); err != nil {
		t.Fatal(err)
	}
	if point == "temporary" {
		if err := os.WriteFile(filepath.Join(project, filepath.FromSlash(record.Files[0].Temporary)), []byte("недописанный workflow"), 0o600); err != nil {
			t.Fatal(err)
		}
		return project, store, move, before
	}
	if err := projectfs.WriteFile(filepath.Join(project, filepath.FromSlash(changes[0].Path)), changes[0].Next, 0o600); err != nil {
		t.Fatal(err)
	}
	if point == "workflow" {
		return project, store, move, before
	}
	if err := projectfs.WriteFile(filepath.Join(project, filepath.FromSlash(changes[2].Path)), changes[2].Next, 0); err != nil {
		t.Fatal(err)
	}
	if point == "prompts" {
		return project, store, move, before
	}
	if err := os.Rename(filepath.Join(project, filepath.FromSlash(move.From)), filepath.Join(project, filepath.FromSlash(move.To))); err != nil {
		t.Fatal(err)
	}
	if point == "spend" {
		if err := projectfs.WriteFile(filepath.Join(project, "plan", "spend.json"), changes[1].Next, 0); err != nil {
			t.Fatal(err)
		}
	}
	return project, store, move, before
}

// TestPackageMoveRecovery возвращает единое прежнее состояние после обрыва до изменений,
// во временной записи, после workflow, после rename и после расхода. Повтор безопасен.
func TestPackageMoveRecovery(t *testing.T) {
	for _, point := range []string{"before", "temporary", "workflow", "prompts", "move", "spend"} {
		t.Run(point, func(t *testing.T) {
			project, store, _, before := interruptedPackageMove(t, point)
			if err := store.Recover(project); err != nil {
				t.Fatal(err)
			}
			assertTree(t, before, tree(t, project))
			if store.Pending(project) {
				t.Fatal("восстановление не завершилось")
			}
			if err := store.Recover(project); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestPackageMoveConflictsHoldJournal не перезаписывает новые внешние данные в пакете,
// изменённый оригинал или заново созданную папку источника; до исправления запись запрещена.
func TestPackageMoveConflictsHoldJournal(t *testing.T) {
	for _, point := range []string{"extra", "original", "source"} {
		t.Run(point, func(t *testing.T) {
			project, store, move, _ := interruptedPackageMove(t, "spend")
			name := move.To + "/extra.txt"
			if point == "original" {
				name = move.To + "/frames/original.png"
			} else if point == "source" {
				name = move.From + "/external.txt"
			}
			target := filepath.Join(project, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("внешние новые байты"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := tree(t, project)
			if err := store.Recover(project); err == nil {
				t.Fatal("внешний конфликт не остановил восстановление")
			}
			assertTree(t, before, tree(t, project))
			if !store.Pending(project) {
				t.Fatal("конфликт потерял журнал")
			}
			writeBlocked(t, project)
		})
	}
}

// TestPackageMoveRollbackRetry сохраняет журнал при повторном отказе диска на обратном
// rename; следующее открытие завершает откат без повторной публикации или оплаты.
func TestPackageMoveRollbackRetry(t *testing.T) {
	project, store, move, changes := movePublication(t)
	before := tree(t, project)
	rename, replace := renameDirectory, replaceFile
	t.Cleanup(func() { renameDirectory, replaceFile = rename, replace })
	renameDirectory = func(from, to string) error {
		if filepath.ToSlash(to) == filepath.ToSlash(filepath.Join(project, filepath.FromSlash(move.From))) {
			return errors.New("повторный отказ при откате")
		}
		return rename(from, to)
	}
	replaceFile = func(name string, data []byte, mode os.FileMode) error {
		if filepath.Base(name) == "spend.json" {
			return errors.New("отказ расхода")
		}
		return replace(name, data, mode)
	}
	if err := publishPackageMove(project, store, move, changes); err == nil || !store.Pending(project) {
		t.Fatalf("повторный отказ потерял журнал: %v", err)
	}
	renameDirectory, replaceFile = rename, replace
	if err := store.Recover(project); err != nil {
		t.Fatal(err)
	}
	assertTree(t, before, tree(t, project))
}

// TestPackageMoveMarkerRecovery использует прежнее правило маркера: непустое строковое
// name разрешает восстановление, повреждённый или иной документ оставляет журнал нетронутым.
func TestPackageMoveMarkerRecovery(t *testing.T) {
	for _, marker := range []string{`{"name":"Проверка"}`, `{`, `[]`, `{"name":""}`, `{"name":42}`} {
		t.Run(marker, func(t *testing.T) {
			project, store, _, _ := interruptedPackageMove(t, "move")
			if err := os.WriteFile(filepath.Join(project, "plan", "project.json"), []byte(marker), 0o640); err != nil {
				t.Fatal(err)
			}
			err := store.Recover(project)
			if marker == `{"name":"Проверка"}` {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !store.Pending(project) {
				t.Fatalf("некорректный маркер разрешил восстановление: %v", err)
			}
		})
	}
}
