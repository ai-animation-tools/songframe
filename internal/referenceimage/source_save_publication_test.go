package referenceimage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"songframe/internal/projectfs"
	"songframe/internal/sourceedit"
)

// TestSourceSaveWithoutCastLatePreparationFailure воспроизводит отказ папки изображения после
// подготовки нового трека. Рабочие исходники и опись остаются прежними без повторного сохранения.
func TestSourceSaveWithoutCastLatePreparationFailure(t *testing.T) {
	item := caseByName(t, "sources-save", "update")
	root := item.CopyProject(t)
	input, _ := readInput(t, item)
	if err := os.MkdirAll(filepath.Join(root, "source"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Форма меняет папку типа; файл на её месте вызывает поздний отказ копирования картинки.
	kinds := append([]sourceedit.Kind(nil), sourceedit.DefaultKinds...)
	kinds[0].Dir = "blocked"
	input.Kinds = &kinds
	if err := os.WriteFile(filepath.Join(root, "source", "blocked"), []byte("занято"), 0o640); err != nil {
		t.Fatal(err)
	}
	before, folders := digest(t, root), dirs(root)
	if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil {
		t.Fatal("ожидался поздний отказ")
	}
	if !reflect.DeepEqual(before, digest(t, root)) || !reflect.DeepEqual(folders, dirs(root)) {
		t.Fatal("отказ изменил живое дерево")
	}
}

// TestSourceSaveCancelledBeforePublication отклоняет уже подготовленную замену источников
// в обеих ветках. Файлы, каталоги и канонические документы не зависят от повтора формы.
func TestSourceSaveCancelledBeforePublication(t *testing.T) {
	for _, domain := range []string{"sources-save", "sources-save-cast"} {
		t.Run(domain, func(t *testing.T) {
			name := "update"
			if domain == "sources-save-cast" {
				name = "new-images"
			}
			item := caseByName(t, domain, name)
			root := item.CopyProject(t)
			input, _ := readInput(t, item)
			before, folders := digest(t, root), dirs(root)
			old := beforeSourcePublish
			t.Cleanup(func() { beforeSourcePublish = old })
			beforeSourcePublish = func(string) error { return errors.New("отказ перед публикацией") }
			saver := testSourceSaver(t)
			if _, err := saver.SaveSources(context.Background(), root, input, ""); err == nil {
				t.Fatal("ожидался отказ")
			}
			if !reflect.DeepEqual(before, digest(t, root)) || !reflect.DeepEqual(folders, dirs(root)) {
				t.Fatal("подготовка изменила рабочие файлы")
			}
			if saver.Journal.Pending(root) {
				t.Fatal("отказ до публикации оставил журнал")
			}
		})
	}
}

// TestSourceSaveSymlinkCannotWriteThroughStaging ловит ссылку до клонирования: отказ
// не должен оставлять подготовленные файлы в живой или внешней папке назначения ссылки.
func TestSourceSaveSymlinkCannotWriteThroughStaging(t *testing.T) {
	for _, relative := range []string{"source", "source/heroes"} {
		t.Run(relative, func(t *testing.T) {
			item := caseByName(t, "sources-save", "update")
			root := item.CopyProject(t)
			input, _ := readInput(t, item)
			link := filepath.Join(root, filepath.FromSlash(relative))
			outside := t.TempDir()
			if err := os.WriteFile(filepath.Join(outside, "marker"), []byte("сохранить"), 0o640); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Skip(err)
			}
			before, external := digest(t, root), digest(t, outside)
			if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil {
				t.Fatal("ожидался отказ пути со ссылкой")
			}
			if !reflect.DeepEqual(before, digest(t, root)) || !reflect.DeepEqual(external, digest(t, outside)) {
				t.Fatal("подготовка прошла по ссылке")
			}
		})
	}
}

// refusedSourceSave сверяет границу отказа одной формы. Зависимость останавливает
// сохранение до первой записи, а чужая правка во время синхронизации кастинга
// должна пережить отказ уже подготовленной формы.
func refusedSourceSave(t *testing.T, saver SourceSaver, root string, input sourceedit.Input, duringCast func() error) error {
	t.Helper()
	before, folders := digest(t, root), dirs(root)
	original, publish := saveCast, beforeSourcePublish
	defer func() { saveCast, beforeSourcePublish = original, publish }()
	var checks, casts, publications int
	const owner = "test-source-refusal"
	projectfs.SetWriteCheck(owner, func(project string) []string {
		if project == root {
			checks++
		}
		return nil
	})
	defer projectfs.SetWriteCheck(owner, nil)
	saveCast = func(stage string, document any) error {
		casts++
		if duringCast == nil || casts != 1 || stage == root || checks != 1 {
			t.Fatal("лишняя запись кастинга или запись вне копии")
		}
		if !reflect.DeepEqual(before, digest(t, root)) {
			t.Fatal("форма изменила проект до записи кастинга в копию")
		}
		if err := duringCast(); err != nil {
			return err
		}
		// Только опись принадлежит второму писателю. Остальное сверяем с исходным деревом.
		before["source/manifest.json"] = digest(t, root)["source/manifest.json"]
		return original(stage, document)
	}
	beforeSourcePublish = func(project string) error {
		publications++
		if duringCast == nil || publications != 1 || project != root || casts != 1 {
			t.Fatal("лишний вызов перед публикацией исходников")
		}
		return publish(project)
	}
	result, err := saver.SaveSources(context.Background(), root, input, "")
	if err == nil || result != nil {
		t.Fatalf("ожидался отказ без новой описи: %v", err)
	}
	// В позднем случае шлюз проходят подготовка формы и чужая запись, но не журнал формы.
	if duringCast == nil && checks != 0 || duringCast != nil && (checks != 2 || casts != 1 || publications != 1) {
		t.Fatalf("до отказа: проверок записи %d, записей кастинга %d, подготовок публикации %d", checks, casts, publications)
	}
	if !reflect.DeepEqual(before, digest(t, root)) || !reflect.DeepEqual(folders, dirs(root)) || saver.Journal.Pending(root) {
		t.Fatal("отказ изменил дерево проекта или оставил незавершённый журнал")
	}
	return err
}

// TestSourceSaveRejectsConcurrentPreparation подтверждает короткую границу: синхронизация
// кастинга в копии не держит живой проект, а чужая публикация отменяет старую форму до записи.
func TestSourceSaveRejectsConcurrentPreparation(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "new-images")
	root := item.CopyProject(t)
	input, _ := readInput(t, item)
	external := map[string]any{"schema_version": float64(1), "references": []any{}, "external": "новое решение"}
	err := refusedSourceSave(t, testSourceSaver(t), root, input, func() error {
		done := make(chan error, 1)
		go func() { done <- projectfs.WriteProjectJSON(root, "source/manifest.json", external) }()
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			// После выхода из SaveSources замок должен освободиться даже при ошибке реализации.
			t.Cleanup(func() {
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					t.Error("чужая запись осталась заблокированной")
				}
			})
			return errors.New("подготовка удерживает живой проект")
		}
	})
	if !errors.Is(err, projectfs.ErrSnapshotChanged) || err.Error() != projectfs.ErrSnapshotChanged.Error() || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("ожидался отказ старого снимка: %v", err)
	}
	if got := readJSON(t, filepath.Join(root, "source", "manifest.json")); !reflect.DeepEqual(got, external) {
		t.Fatal("новое решение заменено старой формой")
	}
}

// TestSourceSaveRejectsLateDirectoryMode связывает также пустые папки и их права:
// файловый снимок сам по себе такого изменения не заметит.
func TestSourceSaveRejectsLateDirectoryMode(t *testing.T) {
	item := caseByName(t, "sources-save", "update")
	root := item.CopyProject(t)
	input, _ := readInput(t, item)
	folder := filepath.Join(root, "source", "empty")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	old := beforeSourcePublish
	t.Cleanup(func() { beforeSourcePublish = old })
	beforeSourcePublish = func(string) error { return os.Chmod(folder, 0o700) }
	before := digest(t, root)
	if _, err := testSourceSaver(t).SaveSources(context.Background(), root, input, ""); err == nil {
		t.Fatal("ожидался отказ после смены прав папки")
	}
	if !reflect.DeepEqual(before, digest(t, root)) {
		t.Fatal("старая форма записана после изменения папки")
	}
	info, err := os.Stat(folder)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("новые права заменены: %v", err)
	}
}
