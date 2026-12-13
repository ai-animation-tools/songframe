package scenarioapply

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/projectfs"
)

// После полного отката вызывающий получает исходную ошибку, а проект снова доступен для записи.
func checkPublicationFailure(t *testing.T, store Store, project string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) || got.Error() != want.Error() {
		t.Fatalf("потеряна ошибка публикации %v: %v", want, got)
	}
	if len(tree(t, store.localDir)) != 0 || projectfs.CheckWrite(project) != nil {
		t.Fatal("после отказа остались файлы журнала или запрет записи")
	}
}

// При неполном откате важно различать оба сбоя, даже если они описаны одинаково.
// Отдельно проверяем передачу в сообщение каждой причины вместе с путём файла.
func checkIncompleteRollback(t *testing.T, got, publish, rollback error, paths []string) {
	t.Helper()
	var failure *incompleteRollback
	var problems *restoreFailures
	if !errors.As(got, &failure) || !errors.Is(failure.publication, publish) ||
		!errors.As(failure.rollback, &problems) || len(problems.files) != len(paths) {
		t.Fatalf("потеряны причины публикации или отката %v: %v", paths, got)
	}
	details := make([]string, len(paths))
	for i, path := range paths {
		file := problems.files[i]
		if file.path != path || !errors.Is(file.cause, rollback) {
			t.Fatalf("неверный отказ отката %s: %v", path, got)
		}
		details[i] = path + ": " + rollback.Error()
	}
	checkRollbackMessage(t, got, publish, strings.Join(details, " "))
}

// Оформление может меняться, но обе исходные причины должны дойти до пользователя целиком.
func checkRollbackMessage(t *testing.T, got, publish error, details string) {
	t.Helper()
	if got.Error() != textRecoveryIncomplete(publish.Error(), details) ||
		!strings.Contains(got.Error(), publish.Error()) || !strings.Contains(got.Error(), details) {
		t.Fatalf("неполное объяснение отказа: %v", got)
	}
}

// replacementFault отличает попытку публикации от возврата прежних файлов.
// Пути позволяют заметить повторную запись даже при полном совпадении байтов.
type replacementFault struct {
	publish, rollback error
	calls             []string
}

// failOn отказывает на n-й замене и, при sticky, на каждой попытке отката.
func failOn(t *testing.T, n int, sticky bool) *replacementFault {
	t.Helper()
	fault := &replacementFault{publish: errors.New("диск переполнен"), rollback: errors.New("отказ возврата файла")}
	original := replaceFile
	replaceFile = func(path string, data []byte, mode os.FileMode) error {
		fault.calls = append(fault.calls, path)
		if len(fault.calls) == n {
			return fault.publish
		}
		if sticky && len(fault.calls) > n {
			return fault.rollback
		}
		return original(path, data, mode)
	}
	t.Cleanup(func() { replaceFile = original })
	return fault
}

// checkReplacements проверяет публикацию до отказа включительно и только возврат
// уже заменённых документов. В этих наборах каждый документ существовал до записи.
func (f *replacementFault) checkReplacements(t *testing.T, project string, attempted []Change) {
	t.Helper()
	var want []string
	for _, part := range [][]Change{attempted, attempted[:len(attempted)-1]} {
		for _, change := range part {
			want = append(want, filepath.Join(project, change.Path))
		}
	}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("замены: %v, ожидались %v", f.calls, want)
	}
}

// forbidChanges ловит даже запись тех же байтов и удаление отсутствующего файла.
// До завершения проверки резервов ни одна из этих операций недопустима.
func forbidChanges(t *testing.T) {
	t.Helper()
	replace, remove, clear, stream := replaceFile, removeFile, removeJournal, copyStream
	t.Cleanup(func() { replaceFile, removeFile, removeJournal, copyStream = replace, remove, clear, stream })
	unexpected := func(path string) error {
		t.Fatalf("изменение до допуска к записи: %s", path)
		return nil
	}
	replaceFile = func(path string, _ []byte, _ os.FileMode) error { return unexpected(path) }
	copyStream = func(path, _, _ string, _ os.FileMode) error { return unexpected(path) }
	removeFile, removeJournal = unexpected, unexpected
}

// checkRecoveryRefusal проверяет оба входа восстановления. После переноса
// журнал остаётся привязан к прежнему пути, а данные сверяем в новой папке.
func checkRecoveryRefusal(t *testing.T, store Store, project, current string, want error, path string) {
	t.Helper()
	before, profile := sourceTree(t, current), sourceTree(t, store.localDir)
	forbidChanges(t)
	for _, recoverProject := range []func() error{store.RecoverAll, func() error { return store.Recover(project) }} {
		err := recoverProject()
		if !errors.Is(err, want) {
			t.Fatalf("ожидалась причина %v, получена %v", want, err)
		}
		if !strings.Contains(err.Error(), want.Error()) || !strings.Contains(want.Error(), path) {
			t.Fatalf("потеряно объяснение с путём %s: %v", path, err)
		}
		writeBlocked(t, project)
		assertSourceTree(t, before, current)
		assertSourceTree(t, profile, store.localDir)
	}
}
