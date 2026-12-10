package referenceimage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/sourceedit"
	"songframe/internal/sources"
)

// RestoredImage описывает только добавляемое изображение: Path относительно source,
// File — подготовленные полные байты вне проекта. Существующие изображения сюда не входят.
type RestoredImage struct {
	Path string
	File string
}

// PlanRestoredImages добавляет восстановленные изображения в копию нынешней описи.
// Как Attach, создаёт недостающие референсы и типы, дописывает файлы в конец и считает
// метаданные по фактическим байтам; исторические подписи и дополнительные поля сохраняются.
func PlanRestoredImages(project string, current, historical, document any, restored []RestoredImage) (*dynvalue.Object, error) {
	var manifest *dynvalue.Object
	if current != nil {
		manifest, _ = dynvalue.AsObject(dynvalue.DeepClone(current))
		if manifest == nil {
			return nil, errors.New(sources.ManifestInvalid)
		}
	} else {
		manifest = dynvalue.NewObject()
		manifest.Set("schema_version", 1.0)
		manifest.Set("references", &dynvalue.Array{Items: []any{}})
	}
	references, ok := manifest.Value("references").(*dynvalue.Array)
	if !ok {
		return nil, errors.New(sources.ManifestInvalid)
	}
	kinds, ok := manifest.Value("kinds").(*dynvalue.Array)
	if !ok || len(kinds.Items) == 0 {
		kinds = defaultKinds()
		manifest.Set("kinds", kinds)
	}
	historicalReferences, _ := dynvalue.AsArray(dynvalue.Get(historical, "references"))
	historicalKinds, _ := dynvalue.AsArray(dynvalue.Get(historical, "kinds"))
	entities, _ := dynvalue.AsArray(dynvalue.Get(document, "entities"))
	changed := false
	for _, entity := range entities {
		id := dynvalue.Get(entity, "id")
		images, _ := dynvalue.AsArray(dynvalue.Get(entity, "images"))
		for _, image := range images {
			var restoredImage *RestoredImage
			for index := range restored {
				if restored[index].Path == dynvalue.ToString(image) {
					restoredImage = &restored[index]
					break
				}
			}
			if restoredImage == nil {
				continue
			}
			ref, _ := findRestoreByID(references.Items, id).(*dynvalue.Object)
			oldRef := findRestoreByID(historicalReferences, id)
			if ref == nil {
				ref, _ = dynvalue.AsObject(dynvalue.DeepClone(oldRef))
				if ref == nil {
					ref = dynvalue.NewObject()
				}
				ref.Set("id", id)
				for _, key := range []string{"kind", "name", "short_name"} {
					if _, ok := ref.Value(key).(string); !ok {
						ref.Set(key, dynvalue.Get(entity, key))
					}
				}
				ref.Set("description", dynvalue.Get(entity, "appearance"))
				if !availableRestorePrompt(project, ref.Value("prompt")) {
					ref.Set("prompt", nil)
				}
				if dynvalue.Get(ref, "kind") == "world" {
					ref.Set("kind", "style")
				}
				ref.Set("files", &dynvalue.Array{Items: []any{}})
				references.Items = append(references.Items, ref)
				changed = true
			}
			if findKind(kinds, ref.Value("kind")) == nil {
				addKind(kinds, dynvalue.ToString(ref.Value("kind")))
				added := kinds.Items[len(kinds.Items)-1].(*dynvalue.Object)
				if oldKind, ok := dynvalue.AsObject(findRestoreByID(historicalKinds, ref.Value("kind"))); ok {
					// Папка выбирается тем же правилом конфликтов, что Attach; остальные
					// подписи и заметки недостающего типа берутся из исторической записи.
					copy := dynvalue.DeepClone(oldKind).(*dynvalue.Object)
					dir, _ := oldKind.Value("dir").(string)
					available := kindDirPattern.MatchString(dir)
					for _, current := range kinds.Items[:len(kinds.Items)-1] {
						if dynvalue.Get(current, "dir") == dir {
							available = false
						}
					}
					if !available {
						copy.Set("dir", added.Value("dir"))
					}
					kinds.Items[len(kinds.Items)-1] = copy
				}
				changed = true
			}
			files, ok := ref.Value("files").(*dynvalue.Array)
			if !ok {
				return nil, &dynvalue.TypeError{Message: "ref.files: ожидается список"}
			}
			file, err := restoredDescriptor(project, *restoredImage, oldRef, len(files.Items))
			if err != nil {
				return nil, err
			}
			if hasPath(files, restoredImage.Path) {
				for index, existing := range files.Items {
					if dynvalue.Get(existing, "path") == restoredImage.Path {
						updated, ok := dynvalue.AsObject(dynvalue.DeepClone(existing))
						if !ok {
							return nil, fmt.Errorf("Некорректный описатель изображения %s.", restoredImage.Path)
						}
						// Как sourceedit.describe, пересчитываем факты восстановленного
						// файла; место в списке и нынешние дополнительные поля сохраняются.
						for _, key := range []string{"path", "sha256", "bytes", "view", "note", "prompt"} {
							if value := file.Value(key); value != dynvalue.Undefined {
								updated.Set(key, value)
							} else {
								updated.Delete(key)
							}
						}
						files.Items[index] = updated
						changed = true
					}
				}
				continue
			}
			files.Items = append(files.Items, file)
			changed = true
		}
	}
	typed, err := typedKinds(kinds)
	if err != nil {
		return nil, err
	}
	if problems := sourceedit.ValidateKinds(typed); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, " "))
	}
	if changed {
		manifest.Set("updated_at", now().UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	return manifest, nil
}

// findRestoreByID выбирает ту же первую запись, что поиск сущности и типа в Attach.
func findRestoreByID(values []any, id any) any {
	for _, value := range values {
		if dynvalue.StrictEqual(dynvalue.Get(value, "id"), id) {
			return value
		}
	}
	return nil
}

// restoredDescriptor сохраняет исторические подписи, но размер и отпечаток считает по
// восстановленным байтам. Отсутствующий файл промпта не становится висячей ссылкой в описи.
func restoredDescriptor(project string, restored RestoredImage, oldRef any, count int) (*dynvalue.Object, error) {
	file := dynvalue.NewObject()
	oldFiles, _ := dynvalue.AsArray(dynvalue.Get(oldRef, "files"))
	for _, oldFile := range oldFiles {
		if dynvalue.Get(oldFile, "path") == restored.Path {
			if object, ok := dynvalue.AsObject(dynvalue.DeepClone(oldFile)); ok {
				file = object
			}
			break
		}
	}
	source, err := os.Open(restored.File)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, source)
	if err != nil {
		return nil, err
	}
	file.Set("path", restored.Path)
	file.Set("sha256", hex.EncodeToString(hash.Sum(nil)))
	file.Set("bytes", float64(size))
	view, _ := file.Value("view").(string)
	if !sources.IsReferenceView(view) {
		view = "full"
		if count > 0 {
			view = "other"
		}
	}
	file.Set("view", view)
	if _, ok := file.Value("note").(string); !ok {
		file.Set("note", "")
	}
	if prompt, ok := file.Value("prompt").(string); ok && prompt != "" && !availableRestorePrompt(project, prompt) {
		file.Delete("prompt")
	}
	return file, nil
}

// availableRestorePrompt разрешает историческую привязку только к нынешнему обычному
// файлу внутри source. Промпты не извлекаются из точки, ссылки и выход за папку не допускаются.
func availableRestorePrompt(project string, value any) bool {
	prompt, ok := value.(string)
	if !ok || prompt == "" {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(prompt))
	if filepath.IsAbs(prompt) || clean != prompt || strings.ContainsAny(prompt, "\\:\x00") || strings.HasPrefix(clean, "../") {
		return false
	}
	current := filepath.Join(project, "source")
	info, err := os.Lstat(current)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	parts := strings.Split(prompt, "/")
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if index == len(parts)-1 {
			return info.Mode().IsRegular()
		}
		if !info.IsDir() {
			return false
		}
	}
	return false
}
