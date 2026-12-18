package scenarioworkflow

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediafile"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/schemes"
	"songframe/internal/sources"
	"songframe/internal/status"
	"songframe/internal/store"
)

// PreviousFolder — строка локального черновика. Повторный выбор меняет
// только Path. Для новой строки ключ создаётся один раз до перестановок.
type PreviousFolder struct {
	Part scenario.PreviousPart `json:"part"`
	Path string                `json:"path"`
}

// newPreviousFolder назначает ключ до первого чтения выбранной папки.
func newPreviousFolder(path string) PreviousFolder {
	return PreviousFolder{Part: scenario.PreviousPart{ID: randomUUID()}, Path: path}
}

// PreviousFolders восстанавливает список даже без привязок на этой машине.
// Отсутствие списка не требует доступа к профилю или другим проектам.
func (w *Workflow) PreviousFolders(project string, scenes any) ([]PreviousFolder, error) {
	story, err := scenario.StoryOf(scenes)
	if err != nil {
		return nil, err
	}
	var items []any
	if story != nil {
		items = arrayItems(story.Value("previousParts"))
	}
	result := make([]PreviousFolder, len(items))
	if len(items) == 0 {
		return result, nil
	}
	paths, err := store.NewLocalState(w.options.LocalDir).PreviousFolders(project)
	if err != nil {
		return nil, err
	}
	for i, item := range items {
		part := scenario.PreviousPart{
			ID:       optionalString(dynvalue.Get(item, "id")),
			Title:    optionalString(dynvalue.Get(item, "title")),
			Snapshot: optionalString(dynvalue.Get(item, "snapshot")),
		}
		result[i] = PreviousFolder{Part: part, Path: paths[part.ID]}
	}
	return result, nil
}

// previousSource отделяет сохранённое происхождение от прочитанного сейчас.
// Сравнение снимков не должно само обновлять ссылку в сценарии.
type previousSource struct {
	Part      scenario.PreviousPart
	Materials *dynvalue.Object
	Digest    string
	// Images — копии по пути внутри source этого клипа. Одинаковые пути в
	// разных частях независимы, повторный выбор в одной части делит копию.
	Images map[string][]byte
}

// readPreviousParts сохраняет порядок автора и область имён каждого клипа.
// Вызывать без блокировки текущего проекта. Каждая часть читается отдельно.
func readPreviousParts(project string, folders []PreviousFolder) ([]previousSource, error) {
	return previousSnapshots(project, folders, true)
}

// previousSnapshots при опросе сверяет байты тех же оригиналов без повторного
// декодирования и сжатия JPEG. Вложения нужны только при сборе материалов.
func previousSnapshots(project string, folders []PreviousFolder, previews bool) ([]previousSource, error) {
	result := make([]previousSource, 0, len(folders))
	if len(folders) == 0 {
		return result, nil
	}
	current, err := os.Stat(project)
	if err != nil {
		return nil, err
	}
	seen := make([]os.FileInfo, 0, len(folders))
	for i, folder := range folders {
		source, info, err := readPreviousSource(folder, current, seen, previews)
		if err != nil {
			label := folder.Part.Title
			if label == "" {
				label = folder.Path
			}
			return nil, fmt.Errorf("Предыдущий клип №%d «%s»: %w", i+1, label, err)
		}
		seen = append(seen, info)
		result = append(result, source)
	}
	return result, nil
}

// readPreviousSource сверяет сами папки, включая ссылки и разное написание
// одного пути. Обычное открытие проекта запустило бы восстановление журналов.
func readPreviousSource(folder PreviousFolder, current os.FileInfo, seen []os.FileInfo, previews bool) (previousSource, os.FileInfo, error) {
	if !filepath.IsAbs(folder.Path) {
		return previousSource{}, nil, errors.New("Выберите папку этого клипа заново.")
	}
	info, err := os.Stat(folder.Path)
	if err != nil {
		return previousSource{}, nil, fmt.Errorf("Папка недоступна. Выберите её заново. %w", err)
	}
	if os.SameFile(info, current) {
		return previousSource{}, nil, errors.New("Выбрана папка текущего проекта.")
	}
	for i, other := range seen {
		if os.SameFile(info, other) {
			return previousSource{}, nil, fmt.Errorf("Эта папка уже выбрана для клипа №%d.", i+1)
		}
	}
	root, err := dynvalue.Realpath(folder.Path)
	if err != nil {
		return previousSource{}, nil, err
	}
	source, err := capturePreviousSource(root, folder, previews)
	if err != nil {
		return previousSource{}, nil, err
	}
	// Оригиналы уже отделены от файлов проекта. Декодируем по одному за
	// пределами блокировки и оставляем только уменьшенные копии.
	if err := shrinkMaterials(source.Images); err != nil {
		return previousSource{}, nil, err
	}
	source.Digest = digestText(scenario.Encode(source.Materials))
	return source, info, nil
}

// shrinkMaterials готовит одинаковые вложения текущего и предыдущих проектов.
func shrinkMaterials(images map[string][]byte) error {
	for path, data := range images {
		preview, err := mediafile.ShrinkJPEGFrom(bytes.NewReader(data), checkImageSide, checkImageQuality)
		if err != nil {
			return fmt.Errorf("source/%s: %w", path, err)
		}
		images[path] = preview
	}
	return nil
}

// capturePreviousSource читает документы и оригиналы выбранных видов. Журналы
// в профиле адресуются абсолютным путём, поэтому при выборе через ссылку
// проверяем и выбранный путь, и фактическую папку под общей блокировкой.
func capturePreviousSource(root string, folder PreviousFolder, previews bool) (previousSource, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	paths := []string{root}
	if folder.Path != root {
		paths = append(paths, folder.Path)
	}
	for _, path := range paths {
		if err := projectfs.CheckWrite(path); err != nil {
			var blocked *projectfs.BlockedError
			if errors.As(err, &blocked) {
				return previousSource{}, errors.New(strings.Join(blocked.Problems, " "))
			}
			return previousSource{}, err
		}
	}
	marker := status.ReadMarker(root)
	if marker == nil {
		return previousSource{}, errors.New("В папке нет plan/project.json с названием проекта.")
	}
	part := folder.Part
	if part.Title == "" {
		part.Title = marker.Name
	}
	source := previousSource{Part: part, Materials: dynvalue.NewObject()}
	if previews {
		source.Images = make(map[string][]byte)
	}
	if err := source.readDocuments(root); err != nil {
		return previousSource{}, err
	}
	return source, nil
}

// readStoryScenes возвращает документ и его исходные байты для сверки перед записью.
// Только отсутствие файла разрешает создать сценарий с нуля.
func readStoryScenes(project string) (any, []byte, error) {
	data, err := scenarioapply.ReadFile(project, "plan/scenes.json")
	if err != nil || data == nil {
		return nil, nil, err
	}
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("plan/scenes.json: %w", err)
	}
	if err := checkScenesShape(value); err != nil {
		return nil, nil, err
	}
	return value, data, nil
}

// readDocuments берёт историю из сохранённых документов выбранной части.
// Автор сам определяет готовность клипа. Утверждения и приёмка планов
// не должны менять снимок, если материалы истории остались прежними.
func (source *previousSource) readDocuments(root string) error {
	materials := source.Materials
	manifest, err := sources.DescriptionManifest(root)
	if err != nil {
		return err
	}
	scenes, _, err := readStoryScenes(root)
	if err != nil {
		return err
	}
	if scenes != nil {
		if _, err := scenario.StoryOf(scenes); err != nil {
			return err
		}
		materials.Set("scenes", scenes)
	}
	cards, err := readStoryCast(root, manifest)
	if err != nil {
		return err
	}
	if cards != nil {
		materials.Set("cast", cards)
	}
	if view, ok := schemes.AgentView(root); ok {
		materials.Set("schemes", view)
	}
	images, err := readCastImages(root, cards, manifest, source.Images)
	if err != nil {
		return err
	}
	materials.Set("castImages", images)
	return nil
}

// readStoryCast читает сохранённые карточки с описаниями из описи.
// Отсутствие файла допустимо, в том числе перед первым кастингом.
func readStoryCast(root string, manifest any) (any, error) {
	data, err := scenarioapply.ReadFile(root, "plan/cast.json")
	if err != nil || data == nil {
		return nil, err
	}
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
	if err != nil {
		return nil, fmt.Errorf("plan/cast.json: %w", err)
	}
	return scenarioCast(value, manifest)
}

// readCastImages берёт выбор из карточек. Описание уже перенесено в appearance.
// Подпись чипа зависит даже от числа невыбранных вариантов в описи, поэтому
// в снимок входят только собственные сведения выбранного изображения.
// Оригиналы оставляем только для подготовки вложений предыдущей части.
func readCastImages(root string, cards, manifest any, originals map[string][]byte) (*dynvalue.Array, error) {
	images := castImageList(cards, manifest)
	items := make([]any, 0, len(images))
	for _, image := range images {
		data, found := originals[image.path]
		if !found {
			relative, err := sourcePath(root, image.path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", image.path, err)
			}
			data, err = scenarioapply.ReadFile(root, relative)
			if err != nil {
				return nil, err
			}
			if data == nil {
				return nil, errors.New(textCastImageMissing(image.name, relative))
			}
			if originals != nil {
				originals[image.path] = data
			}
		}
		item := dynvalue.NewObject()
		item.Set("id", image.id)
		item.Set("entity", image.entity)
		item.Set("path", image.path)
		item.Set("view", image.view)
		item.Set("note", image.note)
		item.Set("digest", digestText(data))
		items = append(items, item)
	}
	return &dynvalue.Array{Items: items}, nil
}
