package scenarioapply

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/projectfs"
)

// movePublication — синтетический пакет и журнал расхода: внутри есть медиа и пустая
// папка с отдельными правами. Публикация меняет только workflow, план опор и путь расхода.
func movePublication(t *testing.T) (string, Store, directoryMoveEntry, []Change) {
	t.Helper()
	project, store := newProject(t), newStore(t)
	move := directoryMoveEntry{From: "plan/batches/M01-one", To: "plan/awaiting/M01"}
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

// interruptedPackageMove оставляет настоящий pending.json на выбранном месте обрыва.
// Процесс не убивается: синтетическое состояние равно точке между штатными операциями.
func interruptedPackageMove(t *testing.T, point string) (string, Store, directoryMoveEntry, map[string]string) {
	t.Helper()
	project, store, move, changes := movePublication(t)
	before := tree(t, project)
	// Воспроизводим старый журнал на диске без команды переноса. Первые две
	// записи совпадают с обычной публикацией, третья допустима только при переносе.
	directory, record, err := store.begin(project, changes[:2])
	if err != nil {
		t.Fatal(err)
	}
	record.Directories, err = prepareDirectories(project, append(changes, Change{Path: move.To, Next: []byte{}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(project, move.From)
	err = filepath.Walk(root, func(name string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		node := moveNode{Path: filepath.ToSlash(relative), Directory: info.IsDir(), Mode: uint32(info.Mode().Perm())}
		if !node.Directory {
			node.Digest, err = fileDigest(name)
		}
		move.Nodes = append(move.Nodes, node)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	record.Move = &move
	previous, err := os.ReadFile(filepath.Join(project, changes[2].Path))
	if err != nil {
		t.Fatal(err)
	}
	backup, mode := "2.bak", uint32(0640)
	if err := writeBackup(filepath.Join(directory, backup), previous); err != nil {
		t.Fatal(err)
	}
	record.Files = append(record.Files, entry{Path: changes[2].Path, Backup: &backup, Mode: &mode, Before: digest(previous), Next: digest(changes[2].Next)})
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(directory, "pending.json"), data, 0600)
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
	project, store, _, before := interruptedPackageMove(t, "spend")
	rename := renameDirectory
	t.Cleanup(func() { renameDirectory = rename })
	renameDirectory = func(string, string) error { return errors.New("повторный отказ при откате") }
	if err := store.Recover(project); err == nil || !store.Pending(project) {
		t.Fatalf("повторный отказ потерял журнал: %v", err)
	}
	renameDirectory = rename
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
