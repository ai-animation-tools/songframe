package referenceimage

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/assetpackage"
	"songframe/internal/toolrt"
)

// sourceDependencies собирает точные адреса исходников из комплектов и рабочих/отложенных
// попыток. Текущий выбор кастинга и постановка не заменяют эти документы: готовый материал
// продолжает читать прежний файл даже после удаления изображения из выбора.
func sourceDependencies(project string) (map[string]bool, error) {
	retained := map[string]bool{}
	source := filepath.Join(project, "source")
	add := func(base, name string) {
		if name == "" {
			return
		}
		full := filepath.Clean(filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(name, `\`, "/"))))
		relative, err := filepath.Rel(source, full)
		if err == nil && filepath.IsLocal(relative) {
			retained[filepath.ToSlash(relative)] = true
		}
	}
	for _, area := range []string{"assets/shots", "assets/replaced", "plan/batches", "plan/awaiting"} {
		assets := strings.HasPrefix(area, "assets/")
		err := filepath.WalkDir(filepath.Join(project, filepath.FromSlash(area)), func(file string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			name := entry.Name()
			if assets && name != "manifest.json" {
				return nil
			}
			if !assets && name != "workflow.json" && name != "request.json" && name != "keyframe-prompts.json" {
				return nil
			}
			text, err := toolrt.ReadText(file)
			if err != nil {
				return err
			}
			data, err := toolrt.LoadsJSON(text)
			if err != nil {
				return fmt.Errorf("Не удалось проверить зависимости исходников в %s: %w", filepath.ToSlash(strings.TrimPrefix(file, project+string(os.PathSeparator))), err)
			}
			if name == "keyframe-prompts.json" {
				frames, ok := data.([]any)
				if !ok {
					return fmt.Errorf("Не удалось проверить зависимости исходников: keyframe-prompts.json должен содержать список.")
				}
				for _, row := range frames {
					frame, ok := row.(*toolrt.Dict)
					if !ok {
						return fmt.Errorf("Не удалось проверить зависимости исходников: опора должна содержать объект.")
					}
					if value, exists := frame.Get("referencePaths"); exists {
						paths, ok := value.([]any)
						if !ok {
							return fmt.Errorf("Не удалось проверить зависимости исходников: referencePaths должен содержать список.")
						}
						for _, value := range paths {
							path, ok := value.(string)
							if !ok {
								return fmt.Errorf("Не удалось проверить зависимости исходников: путь опоры должен быть строкой.")
							}
							add(project, path)
						}
					}
				}
				return nil
			}
			if _, ok := data.(*toolrt.Dict); !ok {
				return fmt.Errorf("Не удалось проверить зависимости исходников: %s должен содержать объект.", name)
			}
			if assets {
				return assetpackage.Descriptors(data, func(item *toolrt.Dict) error {
					if toolrt.Equal(item.Value("root"), "source") {
						if path, ok := item.Value("path").(string); ok {
							add(source, path)
						}
					}
					return nil
				})
			}
			// Рабочий workflow может ещё не иметь хеша. Запрос читает путь относительно своей
			// папки, а явные source/пути и root:source сохраняют проектную систему координат.
			var visit func(any)
			visit = func(value any) {
				switch node := value.(type) {
				case *toolrt.Dict:
					if path, ok := node.Value("path").(string); ok {
						switch {
						case toolrt.Equal(node.Value("root"), "source"):
							add(source, path)
						case strings.HasPrefix(strings.ReplaceAll(path, `\`, "/"), "source/"):
							add(project, path)
						default:
							add(filepath.Dir(file), path)
						}
					}
					for _, key := range node.Keys() {
						visit(node.Value(key))
					}
				case []any:
					for _, item := range node {
						visit(item)
					}
				}
			}
			visit(data)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return retained, nil
}
