package scenarioworkflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/dynvalue"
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
	source.Digest = digestText(scenario.Encode(source.Materials))
	return source, info, nil
}

// capturePreviousSource читает только канонические документы. Журналы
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
	materials, err := previousDocuments(root)
	if err != nil {
		return previousSource{}, err
	}
	return previousSource{Part: part, Materials: materials}, nil
}

// previousDocuments не требует готовности к новому проходу и не переходит
// по ссылкам на другие части истории. Непринятое предложение не читается.
func previousDocuments(root string) (*dynvalue.Object, error) {
	materials := dynvalue.NewObject()
	manifest, err := sources.DescriptionManifest(root)
	if err != nil {
		return nil, err
	}
	if manifest != nil {
		materials.Set("references", dynvalue.Get(manifest, "references"))
	}
	for _, path := range []string{"plan/scenes.json", "plan/cast.json"} {
		data, err := scenarioapply.ReadFile(root, path)
		if err != nil {
			return nil, err
		}
		if data == nil {
			continue
		}
		value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if path == "plan/scenes.json" {
			if err := checkScenesShape(value); err != nil {
				return nil, err
			}
			if _, err := scenario.StoryOf(value); err != nil {
				return nil, err
			}
			materials.Set("scenes", value)
		} else {
			projected, err := scenarioCast(value, manifest)
			if err != nil {
				return nil, err
			}
			materials.Set("cast", projected)
		}
	}
	if view, ok := schemes.AgentView(root); ok {
		materials.Set("schemes", view)
	}
	return materials, nil
}
