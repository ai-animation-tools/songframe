package exportbundle

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"songframe/internal/toolrt"
)

// StagePrefix задаёт имя временного рабочего каталога рядом с назначением.
// Готовый пакет переносится из его подпапки и не наследует служебный маркер.
const StagePrefix = ".songframe-bundle-"

// StageMarker отмечает только рабочий контейнер, поэтому похожее пользовательское
// имя само по себе не скрывает готовый пакет или папку с несколькими пакетами.
const StageMarker = ".songframe-export-work"

// beforeBundlePublish — адресный барьер проверки смены источников, отмены и отказа
// до единственной замены папки; штатный путь ничего здесь не делает.
var beforeBundlePublish = func(root, target, stage string) error { return nil }

// renameBundle заменяется только синтетической проверкой отказа конечной публикации.
var renameBundle = os.Rename

// targets удерживает назначение прямых запусков инструмента до полной публикации.
// Сервис дополнительно удерживает путь с момента создания задания, ещё до запуска Run.
var targets = struct {
	sync.Mutex
	paths map[string]bool
}{paths: map[string]bool{}}

// TargetsOverlap запрещает одновременно занимать одну папку и её потомка: иначе
// публикация или удаление родителя может захватить ещё работающий вложенный экспорт.
func TargetsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

// reserveTarget атомарно удерживает путь и возвращает освобождение для всех исходов.
// После аварийного завершения память не мешает повтору в пустую конечную папку.
func reserveTarget(target string) (func(), error) {
	targets.Lock()
	defer targets.Unlock()
	for path := range targets.paths {
		if TargetsOverlap(path, target) {
			return nil, toolrt.New(toolrt.ValueError, "Пакет ещё собирается. Дождитесь завершения задания.")
		}
	}
	targets.paths[target] = true
	return func() { targets.Lock(); delete(targets.paths, target); targets.Unlock() }, nil
}

// ErrBatchesRoot запрещает занимать общий каталог пакетов одним экспортом.
var ErrBatchesRoot error = toolrt.New(toolrt.ValueError, "Укажите отдельную папку пакета внутри plan/batches, а не сам plan/batches.")

// CheckTarget согласует сервис и инструмент: общий каталог не является пакетом,
// а новый пакет не вкладывается внутрь другого готового или рабочего результата.
func CheckTarget(root, target string) error {
	batches := filepath.Join(root, "plan", "batches")
	if target == batches {
		return ErrBatchesRoot
	}
	if toolrt.IsRelativeTo(target, root) && !toolrt.IsRelativeTo(target, batches) {
		return toolrt.New(toolrt.ValueError, textOutsideProject)
	}
	for parent := filepath.Dir(target); ; parent = filepath.Dir(parent) {
		for _, name := range []string{"bundle.json", "workflow.json", "request.json", "request/request.json", StageMarker} {
			if toolrt.Exists(filepath.Join(parent, filepath.FromSlash(name))) {
				return toolrt.New(toolrt.ValueError, "Выберите папку вне уже готового или рабочего пакета.")
			}
		}
		if parent == filepath.Dir(parent) || parent == batches {
			break
		}
	}
	return nil
}

// emptyTarget повторяется непосредственно перед публикацией: появившиеся чужие
// файлы не удаляются ради переноса готового staging.
func emptyTarget(target string) error {
	entries, err := os.ReadDir(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return toolrt.OSErrorFrom(err, target)
	}
	if len(entries) != 0 {
		return toolrt.New(toolrt.ValueError, textFolderNotEmpty)
	}
	return nil
}

// publishBundle переносит целую папку на том же разделе. У назначения нет прежнего
// комплекта, поэтому многофайловый журнал не нужен; отказ возвращает пустую папку для повтора.
func publishBundle(stage, target string) error {
	if err := emptyTarget(target); err != nil {
		return err
	}
	if info, err := os.Stat(target); err == nil {
		if err := os.Chmod(stage, info.Mode().Perm()); err != nil {
			return toolrt.OSErrorFrom(err, stage)
		}
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return toolrt.OSErrorFrom(err, target)
	}
	if err := renameBundle(stage, target); err != nil {
		_ = os.Mkdir(target, 0o777)
		return toolrt.OSErrorFrom(err, target)
	}
	return nil
}
