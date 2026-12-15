package exportbundle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/toolrt"
)

// TestBundleCommitRejectsChangedSource меняет источники после подготовки под общей
// границей. Ни ссылки, ни копии не публикуются по прежнему снимку, даже при прежнем inode.
func TestBundleCommitRejectsChangedSource(t *testing.T) {
	for _, copyMedia := range []bool{false, true} {
		for _, name := range []string{"assets/shots/M01/video.mp4", "assets/shots/M01/manifest.json", "source/song.mp3"} {
			t.Run(name+map[bool]string{false: "/links", true: "/copies"}[copyMedia], func(t *testing.T) {
				project := filepath.Join(t.TempDir(), "project")
				copyProject(t, project)
				// Путь песни берётся из синтетического сценария, без предположения о её имени.
				if name == "source/song.mp3" {
					bundle, err := collect(project)
					if err != nil {
						t.Fatal(err)
					}
					name = bundle.Value("song").(string)
				}
				old := beforeBundlePublish
				t.Cleanup(func() { beforeBundlePublish = old })
				beforeBundlePublish = func(root, target, stage string) error {
					lock := projectfs.LockProject(root)
					defer lock.Unlock()
					path := filepath.Join(root, filepath.FromSlash(name))
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					data[0] ^= 1
					lock.Changed()
					return os.WriteFile(path, data, 0o644)
				}
				target := filepath.Join(t.TempDir(), "bundle")
				if _, err := export(context.Background(), project, target, copyMedia); err == nil {
					t.Fatal("опубликована прежняя версия источников")
				}
				assertEmptyBundleTarget(t, target)
			})
		}
	}
}

// assertEmptyBundleTarget отличает пустое назначение для повтора от частичного
// комплекта; соседняя временная папка также должна быть убрана после обычного отказа.
func assertEmptyBundleTarget(t *testing.T, target string) {
	t.Helper()
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != 0 {
		t.Fatalf("назначение не пусто: %v, %v", entries, err)
	}
	stages, err := filepath.Glob(filepath.Join(filepath.Dir(target), StagePrefix+"*"))
	if err != nil || len(stages) != 0 {
		t.Fatalf("остались временные папки: %v, %v", stages, err)
	}
}

// TestBundleCommitRetry проверяет позднюю отмену, отказ подготовки и отказ переноса
// готовой папки. Повтор в прежнее назначение доступен без очистки исходного проекта.
func TestBundleCommitRetry(t *testing.T) {
	for _, failure := range []string{"cancel", "prepare", "rename"} {
		t.Run(failure, func(t *testing.T) {
			project := filepath.Join(t.TempDir(), "project")
			copyProject(t, project)
			before := golden.BundleTree(t, project)
			target := filepath.Join(t.TempDir(), "bundle")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			oldBarrier, oldRename := beforeBundlePublish, renameBundle
			t.Cleanup(func() { beforeBundlePublish, renameBundle = oldBarrier, oldRename })
			beforeBundlePublish = func(root, target, stage string) error {
				entries, err := os.ReadDir(target)
				if err != nil || len(entries) != 0 {
					t.Fatal("подготовка пишет в назначение")
				}
				if failure == "cancel" {
					cancel()
				}
				if failure == "prepare" {
					return errors.New("подставной отказ подготовки")
				}
				return nil
			}
			if failure == "rename" {
				renameBundle = func(string, string) error { return errors.New("подставной отказ переноса") }
			}
			if _, err := export(ctx, project, target, true); err == nil {
				t.Fatal("ожидался отказ")
			}
			assertEmptyBundleTarget(t, target)
			if !reflect.DeepEqual(before, golden.BundleTree(t, project)) {
				t.Fatal("отказ изменил исходный проект")
			}
			beforeBundlePublish, renameBundle = oldBarrier, oldRename
			if _, err := export(context.Background(), project, target, true); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, golden.BundleTree(t, project)) {
				t.Fatal("повтор изменил исходный проект")
			}
		})
	}
}

// TestBundleCopyPreparesViewsInCopy делает карточку устаревшей: экспорт получает
// пересчитанный PNG, а исходная карточка и остальные файлы проекта остаются прежними.
func TestBundleCopyPreparesViewsInCopy(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project")
	copyProject(t, project)
	card := filepath.Join(project, "plan/animatic/cards/M03.png")
	if err := os.WriteFile(card, []byte("устаревшая карточка"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := golden.BundleTree(t, project)
	target := filepath.Join(t.TempDir(), "bundle")
	if _, err := export(context.Background(), project, target, true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, golden.BundleTree(t, project)) {
		t.Fatal("экспорт изменил исходники")
	}
	data, err := os.ReadFile(filepath.Join(target, "media/plan/animatic/cards/M03.png"))
	if err != nil || string(data) == "устаревшая карточка" {
		t.Fatalf("карточка пакета не обновлена: %v", err)
	}
}

// TestBundleTargetOccupiedDuringPrepare сохраняет появившийся чужой файл и не
// смешивает его с готовым экспортом при финальном переносе.
func TestBundleTargetOccupiedDuringPrepare(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project")
	copyProject(t, project)
	target := filepath.Join(t.TempDir(), "bundle")
	old := beforeBundlePublish
	t.Cleanup(func() { beforeBundlePublish = old })
	beforeBundlePublish = func(root, target, stage string) error {
		return os.WriteFile(filepath.Join(target, "чужой.txt"), []byte("сохранить"), 0o644)
	}
	if _, err := export(context.Background(), project, target, false); err == nil {
		t.Fatal("занятое назначение заменено")
	}
	data, err := os.ReadFile(filepath.Join(target, "чужой.txt"))
	if err != nil || string(data) != "сохранить" {
		t.Fatalf("чужой файл потерян: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "bundle.json")); !os.IsNotExist(err) {
		t.Fatalf("виден частичный пакет: %v", err)
	}
}

// TestBundleExternalLinks сохраняет абсолютную и относительную внешнюю ссылку без
// копирования; смена внешних байтов до публикации замечается вне проектного снимка.
func TestBundleExternalLinks(t *testing.T) {
	for _, relative := range []bool{false, true} {
		for _, changed := range []bool{false, true} {
			t.Run(map[bool]string{false: "absolute", true: "relative"}[relative]+map[bool]string{false: "/stable", true: "/changed"}[changed], func(t *testing.T) {
				base := t.TempDir()
				project := filepath.Join(base, "project")
				copyProject(t, project)
				external := filepath.Join(base, "external.wav")
				if err := os.WriteFile(external, []byte("внешняя песня"), 0o644); err != nil {
					t.Fatal(err)
				}
				scenePath := filepath.Join(project, "plan/scenes.json")
				value, err := toolrt.LoadJSONFile(scenePath)
				if err != nil {
					t.Fatal(err)
				}
				path := external
				if relative {
					path = "../external.wav"
				}
				value.(*toolrt.Dict).Value("audio").(*toolrt.Dict).Set("path", path)
				if err := toolrt.WriteJSONAtomic(scenePath, value); err != nil {
					t.Fatal(err)
				}
				old := beforeBundlePublish
				t.Cleanup(func() { beforeBundlePublish = old })
				if changed {
					beforeBundlePublish = func(string, string, string) error {
						return os.WriteFile(external, []byte("другая песня"), 0o644)
					}
				}
				target := filepath.Join(base, "bundle")
				_, err = export(context.Background(), project, target, false)
				if (err != nil) != changed {
					t.Fatalf("изменён=%v, ошибка %v", changed, err)
				}
				if changed {
					assertEmptyBundleTarget(t, target)
				}
			})
		}
	}
}

// TestBundleIndependentTargets собирает второй пакет между снимком и публикацией
// первого. Чужой готовый экспорт и его копии PNG не становятся источниками первого задания.
func TestBundleIndependentTargets(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project")
	copyProject(t, project)
	first := filepath.Join(project, "plan/batches/архив/первый")
	second := filepath.Join(project, "plan/batches/архив/второй")
	old := beforeBundlePublish
	t.Cleanup(func() { beforeBundlePublish = old })
	beforeBundlePublish = func(root, target, stage string) error {
		beforeBundlePublish = old
		_, err := export(context.Background(), root, second, true)
		return err
	}
	if _, err := export(context.Background(), project, first, true); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{first, second} {
		if _, err := os.Stat(filepath.Join(target, "bundle.json")); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBundleRelativeExternalCopy сохраняет ранее допустимую ссылку «../песня» при
// переносе расчёта в staging: копия остаётся внутри пакета, исходная песня не меняется.
func TestBundleRelativeExternalCopy(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "project")
	copyProject(t, project)
	external := filepath.Join(base, "external.wav")
	data := []byte("песня рядом с проектом")
	if err := os.WriteFile(external, data, 0o644); err != nil {
		t.Fatal(err)
	}
	scenePath := filepath.Join(project, "plan/scenes.json")
	value, err := toolrt.LoadJSONFile(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	value.(*toolrt.Dict).Value("audio").(*toolrt.Dict).Set("path", "../external.wav")
	if err := toolrt.WriteJSONAtomic(scenePath, value); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "bundle")
	if _, err := export(context.Background(), project, target, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{external, filepath.Join(target, "external.wav")} {
		actual, err := os.ReadFile(path)
		if err != nil || !reflect.DeepEqual(actual, data) {
			t.Fatalf("внешняя песня или её копия изменена: %v", err)
		}
	}
}
