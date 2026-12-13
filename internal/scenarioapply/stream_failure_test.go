package scenarioapply

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// failSecondStream проверяет один и тот же отказ для аниматика и материалов плана.
// В ручной замене перед первым переносом удаляются сводки, их тоже нужно вернуть.
// Новый ролик аниматика при смене имени удаляется без копирования резерва.
func failSecondStream(t *testing.T, store Store, project string, changes []Change, sticky bool, failure error) {
	t.Helper()
	before := sourceTree(t, project)
	var transfers []Change
	var restores []string
	for _, change := range changes {
		if change.SourcePath != "" {
			transfers = append(transfers, change)
			if len(transfers) == 2 {
				break
			}
		}
		if _, exists := before[change.Path]; exists {
			restores = append(restores, change.Path)
		}
	}
	if len(transfers) != 2 {
		t.Fatal("для проверки отказа нужны два переноса")
	}
	first, err := os.ReadFile(transfers[0].SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("отказ переноса резерва")
	original := copyStream
	defer func() { copyStream = original }()
	calls := 0
	var restored []string
	backups := map[string]bool{}
	copyStream = func(target, temporary, source string, mode os.FileMode) error {
		switch {
		case temporary == "":
			if calls != 0 || backups[target] {
				t.Fatalf("поздняя или повторная запись резерва %s", target)
			}
			backups[target] = true
		case filepath.Dir(source) == store.directory(project):
			relative, err := filepath.Rel(project, target)
			if err != nil {
				t.Fatal(err)
			}
			restored = append(restored, filepath.ToSlash(relative))
			if sticky {
				return rollback
			}
		default:
			if calls >= len(transfers) || source != transfers[calls].SourcePath || target != filepath.Join(project, transfers[calls].Path) {
				t.Fatalf("лишний или неверный перенос %s в %s", source, target)
			}
			calls++
			if calls == 2 {
				got, err := os.ReadFile(filepath.Join(project, transfers[0].Path))
				if err != nil || string(got) != string(first) {
					t.Fatal("до второго переноса первый файл не опубликован")
				}
				return failure
			}
		}
		return original(target, temporary, source, mode)
	}
	err = store.Publish(project, changes)
	if calls != 2 || !slices.Equal(restored, restores) {
		t.Fatalf("переносов %d вместо двух, возврат %v вместо %v", calls, restored, restores)
	}
	if sticky {
		checkIncompleteRollback(t, err, failure, rollback, restores)
		if !store.Pending(project) {
			t.Fatal("после сбоя отката нет журнала")
		}
		writeBlocked(t, project)
		return
	}
	checkPublicationFailure(t, store, project, err, failure)
	assertSourceTree(t, before, project)
}
