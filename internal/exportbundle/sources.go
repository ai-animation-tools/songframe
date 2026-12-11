package exportbundle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/projectfs"
	"songframe/internal/projectviews"
	"songframe/internal/sceneviews"
	"songframe/internal/toolrt"
)

// captureSources получает согласованную рабочую копию под общей границей проекта.
// Производные документы принадлежат копии; исходные журналы только проверяются, без восстановления.
func captureSources(root, stage string, outputs ...string) (*projectfs.Snapshot, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(root); err != nil {
		return nil, err
	}
	snapshot, err := projectfs.SnapshotProjectExcluding(root, func(name string) bool {
		for _, output := range outputs {
			rel, err := filepath.Rel(root, output)
			if err == nil {
				rel = filepath.ToSlash(rel)
				if name == rel || strings.HasPrefix(name, rel+"/") {
					return true
				}
			}
		}
		// Другой экспорт не является источником этого задания. Проверка маркера
		// динамическая: появление и исчезновение его staging не меняют снимок проекта.
		if strings.HasPrefix(name, "plan/batches/") {
			for parent := filepath.Dir(filepath.Join(root, filepath.FromSlash(name))); parent != filepath.Join(root, "plan", "batches"); parent = filepath.Dir(parent) {
				if toolrt.Exists(filepath.Join(parent, StageMarker)) || toolrt.Exists(filepath.Join(parent, "bundle.json")) {
					return true
				}
			}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	if err := snapshot.CopyTo(root, stage); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// sourceStage выделяет временную копию вне дерева проекта: её создание и удаление
// не меняют исходники и не становятся входами собственной финальной сверки.
func sourceStage(root string, outputs ...string) (string, *projectfs.Snapshot, error) {
	stage, err := os.MkdirTemp("", "songframe-bundle-source-")
	if err != nil {
		return "", nil, err
	}
	snapshot, err := captureSources(root, stage, outputs...)
	if err != nil {
		_ = os.RemoveAll(stage)
		return "", nil, err
	}
	return stage, snapshot, nil
}

// checkVideoSources связывает описатели оригинала и принятого монтажа с фактическими
// байтами. Чтение без кэша замечает замену на месте с прежними размером и временем.
func checkVideoSources(root string, bundle *toolrt.Dict) error {
	for _, row := range rowsOf(bundle) {
		if row.Value("status") != "video" {
			continue
		}
		for _, pair := range [][2]string{{"original", "original_sha256"}, {"accepted_clip", "accepted_sha256"}} {
			path, err := pathJoin(root, row.Value(pair[0]))
			if err != nil {
				return err
			}
			actual, err := projectviews.FileSHA(toolrt.ResolvePath(path))
			if err != nil {
				return toolrt.New(toolrt.ValueError, textFileMissing+toolrt.Str(row.Value(pair[0])))
			}
			if actual != row.Value(pair[1]) {
				return toolrt.New(toolrt.ValueError, fmt.Sprintf("Материал плана %s изменился: %s. Повторите сборку по текущим данным.", row.Value("shot"), row.Value(pair[0])))
			}
		}
	}
	return nil
}

// prepareViews сохраняет существующего владельца карточек и позволяет проверять
// отказ подготовки без приложения; вызывается исключительно на рабочей копии.
var prepareViews = func(root string) error { _, err := sceneviews.Update(root, false); return err }

// checkMedia проверяет существование всех ссылок и запоминает внешние байты, которых
// нет в проектном снимке. Повторный обход перед публикацией проверяет и песню вне проекта.
func checkMedia(root, liveRoot string, bundle *toolrt.Dict) (map[string]string, error) {
	external := map[string]string{}
	err := visitMedia(bundle, func(value any) (any, error) {
		if _, err := toolrt.HashKey(value); err != nil {
			return nil, err
		}
		if !toolrt.Truthy(value) {
			return value, nil
		}
		base := root
		text, _ := value.(string)
		if !filepath.IsLocal(filepath.FromSlash(text)) {
			base = liveRoot
		}
		path, err := pathJoin(base, value)
		if err != nil {
			return nil, err
		}
		path = toolrt.ResolvePath(path)
		if !toolrt.IsFile(path) {
			return nil, toolrt.New(toolrt.ValueError, textFileMissing+toolrt.Str(value))
		}
		resolved := toolrt.ResolvePath(path)
		if base == liveRoot {
			digest, err := projectviews.FileSHA(resolved)
			if err != nil {
				return nil, err
			}
			external[resolved] = digest
		}
		return value, nil
	}, false)
	return external, err
}

// verifyExternal дополняет проектный снимок внешними файлами, не меняя сохранённый
// формат пакета: абсолютная ссылка остаётся ссылкой на выбранный источник.
func verifyExternal(files map[string]string) error {
	for path, expected := range files {
		current, err := projectviews.FileSHA(path)
		if err != nil || current != expected {
			return toolrt.New(toolrt.ValueError, "Внешний материал изменился во время сборки. Повторите экспорт.")
		}
	}
	return nil
}
