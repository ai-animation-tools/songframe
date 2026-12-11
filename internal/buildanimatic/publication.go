package buildanimatic

import (
	"path/filepath"
	"strings"

	"songframe/internal/mediaadapters"
	"songframe/internal/scenarioapply"
	"songframe/internal/toolrt"
)

// publish передаёт готовый комплект общему журналу с потоковыми резервами медиа.
// Вызывающий удерживает projectfs от проверки входов до завершения публикации/отката.
// Повреждённая производная квитанция не нужна для замены; из исправной берётся
// только имя прежнего ролика, чтобы убрать его вместе с новой публикацией.
func publish(root, work, videoName string) error {
	local, err := mediaadapters.StateDir()
	if err != nil {
		return err
	}
	journal := scenarioapply.NewStore(local)
	prefix := "plan/animatic/latest/"
	changes := []scenarioapply.Change{}
	for _, name := range []string{videoName, "manifest.json", "README.md"} {
		changes = append(changes, scenarioapply.Change{Path: prefix + name, SourcePath: filepath.Join(work, name)})
	}
	changes = append(changes, scenarioapply.Change{Path: prefix + "index.html"})
	if value, err := toolrt.LoadJSONFile(filepath.Join(root, filepath.FromSlash(prefix), "manifest.json")); err == nil {
		previous, err := get(value, "video_file", nil)
		if name, ok := previous.(string); err == nil && ok && name != videoName && filepath.Base(name) == name && strings.HasSuffix(name, ".mp4") {
			changes = append(changes, scenarioapply.Change{Path: prefix + name})
		}
	}
	return journal.PublishLocked(root, changes)
}
