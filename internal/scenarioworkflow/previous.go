package scenarioworkflow

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/acceptance"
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

// previousFolder — строка локального черновика. Повторный выбор меняет
// только Path. Для новой строки ключ создаётся один раз до перестановок.
type previousFolder struct {
	Part scenario.PreviousPart
	Path string
}

// newPreviousFolder назначает ключ до первого чтения выбранной папки.
func newPreviousFolder(path string) previousFolder {
	return previousFolder{Part: scenario.PreviousPart{ID: randomUUID()}, Path: path}
}

// previousFolders восстанавливает список даже без привязок на этой машине.
// Отсутствие списка не требует доступа к профилю или другим проектам.
func (w *Workflow) previousFolders(project string, scenes any) ([]previousFolder, error) {
	story, err := scenario.StoryOf(scenes)
	if err != nil {
		return nil, err
	}
	var items []any
	if story != nil {
		items = arrayItems(story.Value("previousParts"))
	}
	result := make([]previousFolder, len(items))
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
		result[i] = previousFolder{Part: part, Path: paths[part.ID]}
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
func readPreviousParts(project string, folders []previousFolder) ([]previousSource, error) {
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
		source, info, err := readPreviousSource(folder, current, seen)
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
func readPreviousSource(folder previousFolder, current os.FileInfo, seen []os.FileInfo) (previousSource, os.FileInfo, error) {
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
	source, err := capturePreviousSource(root, folder)
	if err != nil {
		return previousSource{}, nil, err
	}
	// Оригиналы уже отделены от файлов проекта. Декодируем по одному за
	// пределами блокировки и оставляем только уменьшенные копии.
	for path, data := range source.Images {
		preview, err := mediafile.ShrinkJPEGFrom(bytes.NewReader(data), checkImageSide, checkImageQuality)
		if err != nil {
			return previousSource{}, nil, fmt.Errorf("source/%s: %w", path, err)
		}
		source.Images[path] = preview
	}
	source.Digest = digestText(scenario.Encode(source.Materials))
	return source, info, nil
}

// capturePreviousSource читает документы и оригиналы выбранных видов. Журналы
// в профиле адресуются абсолютным путём, поэтому при выборе через ссылку
// проверяем и выбранный путь, и фактическую папку под общей блокировкой.
func capturePreviousSource(root string, folder previousFolder) (previousSource, error) {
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
	source := previousSource{Part: part, Materials: dynvalue.NewObject(), Images: make(map[string][]byte)}
	if err := source.readDocuments(root); err != nil {
		return previousSource{}, err
	}
	return source, nil
}

// readDocuments не требует готовности к новому проходу и не переходит
// по ссылкам на другие части истории. Непринятое предложение не читается.
func (source *previousSource) readDocuments(root string) error {
	materials := source.Materials
	manifest, err := sources.DescriptionManifest(root)
	if err != nil {
		return err
	}
	var scenesData, castData []byte
	for _, path := range []string{"plan/scenes.json", "plan/cast.json"} {
		data, err := scenarioapply.ReadFile(root, path)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if path == "plan/scenes.json" {
			if err := checkScenesShape(value); err != nil {
				return err
			}
			if _, err := scenario.StoryOf(value); err != nil {
				return err
			}
			scenesData = data
			materials.Set("scenes", value)
		} else {
			projected, err := scenarioCast(value, manifest)
			if err != nil {
				return err
			}
			castData = data
			materials.Set("cast", projected)
		}
	}
	if view, ok := schemes.AgentView(root); ok {
		materials.Set("schemes", view)
	}
	if scenesData != nil {
		if err := previousStatus(root, materials, scenesData, castData); err != nil {
			return err
		}
	}
	return source.readImages(root, manifest)
}

// readImages берёт выбор из карточек. Описание уже перенесено в appearance.
// Подпись чипа зависит даже от числа невыбранных вариантов в описи, поэтому
// в снимок входят только собственные сведения выбранного изображения.
func (source *previousSource) readImages(root string, manifest any) error {
	images := castImageList(source.Materials.Value("cast"), manifest)
	items := make([]any, 0, len(images))
	for _, image := range images {
		data, found := source.Images[image.path]
		if !found {
			relative, err := sourcePath(root, image.path)
			if err != nil {
				return fmt.Errorf("%s: %w", image.path, err)
			}
			data, err = scenarioapply.ReadFile(root, relative)
			if err != nil {
				return err
			}
			if data == nil {
				return errors.New(textCastImageMissing(image.name, relative))
			}
			source.Images[image.path] = data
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
	source.Materials.Set("castImages", &dynvalue.Array{Items: items})
	return nil
}

// previousStatus показывает факты утверждения и совпадение документов.
// Готовность повторно запустить проход прошлого клипа сюда не входит:
// она зависит также от его трека, разметки и всех файлов описи.
func previousStatus(root string, materials *dynvalue.Object, scenesData, castData []byte) error {
	state := readApprovals(root)
	record := dynvalue.NewObject()
	record.Set("reviewRequested", state.Value("needsScenesReview") == true)
	record.Set("hasTreatmentApproval", state.Has("approval"))
	record.Set("hasScenesApproval", state.Has("scenesApproval"))
	if saved, ok := dynvalue.GetPath(state, "scenesApproval", "sceneHash").(string); ok {
		record.Set("matchesApprovedDocument", saved == digestText(scenesData))
	}
	if approval, ok := dynvalue.AsObject(state.Value("approval")); ok {
		if saved, ok := approval.Value("plan/cast.json").(string); ok {
			record.Set("matchesApprovedCast", castData != nil && saved == digestText(castData))
		}
		if saved, ok := approval.Value(partsKey).(string); ok {
			parts := partsDigest(scenesData)
			record.Set("matchesApprovedParts", parts != nil && saved == *parts)
		}
	}
	materials.Set("scenarioStatus", record)

	scenes := materials.Value("scenes")
	list := arrayItems(dynvalue.Get(scenes, "scenes"))
	if len(list) == 0 {
		return nil
	}
	result, err := acceptance.Compute(root, scenes)
	if err != nil {
		return err
	}
	if result.Problem != nil {
		record.Set("comparisonProblem", *result.Problem)
	}
	// В порядке сценария, без попыток и без утверждений о содержании видео.
	kits := dynvalue.NewObject()
	for _, scene := range list {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		kitStatus, exists := result.Accepted[id]
		if !exists {
			continue
		}
		kit := dynvalue.NewObject()
		kit.Set("status", kitStatus)
		matches, known := result.SceneMatch(id)
		// Без двух отпечатков не называем устаревание сменой постановки.
		if reason := result.Reasons[id]; reason != "" && (reason != acceptance.SceneChanged || known) {
			kit.Set("reason", reason)
		}
		if known {
			kit.Set("matchesStaging", matches)
		}
		kits.Set(id, kit)
	}
	materials.Set("shotKits", kits)
	return nil
}
