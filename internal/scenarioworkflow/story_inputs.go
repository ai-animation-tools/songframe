package scenarioworkflow

import (
	"encoding/json"
	"errors"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/status"
)

// storyInputs — сохранённая основа словесного сюжета в текущем проекте.
// У неё нет кадровых окон, длительности и обязательного кастинга.
// Папки задают порядок последующего чтения материалов других проектов.
type storyInputs struct {
	project      string
	idea, lyrics string
	scenes       any
	scenesDigest *string
	folders      []PreviousFolder
}

// readStoryInputs читает тексты, сценарий и привязки под одной блокировкой.
// Открывать сами предыдущие проекты можно только после её освобождения.
func (w *Workflow) readStoryInputs(path string) (*storyInputs, error) {
	return w.readEarlyInputs(path, nil)
}

// readEarlyInputs берёт карточки и тексты из одной версии проекта.
// Для самого сюжета кастинг и его изображения не требуются.
func (w *Workflow) readEarlyInputs(path string, cast *castInputs) (*storyInputs, error) {
	project, err := dynvalue.Realpath(path)
	if err != nil {
		return nil, err
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return nil, err
	}
	if status.ReadMarker(project) == nil {
		return nil, errors.New(textProjectSettingsUnreadable)
	}
	manifest, err := readManifest(project)
	if err != nil {
		return nil, err
	}
	result := &storyInputs{project: project}
	if err := result.readTexts(manifest); err != nil {
		return nil, err
	}
	scenes, data, err := readStoryScenes(project)
	if err != nil {
		return nil, err
	}
	result.scenes = scenes
	if data != nil {
		result.scenesDigest = new(digestText(data))
	}
	if result.folders, err = w.PreviousFolders(project, result.scenes); err != nil {
		return nil, err
	}
	if cast != nil {
		cast.cards, err = readStoryCast(project, manifest)
		if err != nil {
			return nil, err
		}
		if err := cast.readMaterials(project, manifest); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// readTexts берёт одну и ту же основу сюжета на всех трёх шагах.
func (s *storyInputs) readTexts(manifest *dynvalue.Object) error {
	var err error
	s.idea, err = storyText(s.project, manifest.Value("idea"))
	if err != nil {
		return err
	}
	s.lyrics, err = storyText(s.project, manifest.Value("lyrics"))
	return err
}

// storyText сверяет с описью именно те байты, из которых получен текст.
func storyText(project string, record any) (string, error) {
	relative, expected, err := sourceRecord(project, record, textStorySourcesRequired)
	if err != nil {
		return "", err
	}
	data, err := scenarioapply.ReadFile(project, relative)
	if err != nil {
		return "", err
	}
	if data == nil || digestText(data) != expected {
		return "", sourceChanged(project, relative, textSourceFileChanged)
	}
	return dynvalue.DecodeUTF8(data), nil
}

// storySnapshot объединяет входы текущего клипа и материалы предыдущих
// частей в порядке, который сохранил автор.
type storySnapshot struct {
	current  *storyInputs
	previous []previousSource
}

// readStorySnapshot начинает чтение других клипов только после возврата
// readStoryInputs, когда блокировка текущего проекта уже освобождена.
func (w *Workflow) readStorySnapshot(path string) (*storySnapshot, error) {
	current, err := w.readStoryInputs(path)
	if err != nil {
		return nil, err
	}
	return current.withPrevious(true)
}

// withPrevious открывает другие проекты после освобождения текущего.
func (current *storyInputs) withPrevious(verifyImages bool) (*storySnapshot, error) {
	previous, err := previousSnapshots(current.project, current.folders, verifyImages)
	if err != nil {
		return nil, err
	}
	return &storySnapshot{current: current, previous: previous}, nil
}

// sourceHashes задаёт общие зависимости задания и утверждения. Путь может
// измениться при переносе, а Part.Snapshot отражает момент выбора папки.
// Поэтому берём ключ каждой части и отпечаток заново прочитанных материалов.
func (s *storySnapshot) sourceHashes() *hashes {
	parts := make([][2]string, len(s.previous))
	for i, source := range s.previous {
		parts[i] = [2]string{source.Part.ID, source.Digest}
	}
	data, _ := json.Marshal(parts) // Только пары строк, порядок частей значим.
	result := newHashes()
	result.set("idea", new(digestText([]byte(s.current.idea))))
	result.set("lyrics", new(digestText([]byte(s.current.lyrics))))
	result.set("previousParts", new(digestText(data)))
	return result
}

// sameSources сравнивает основу сюжета независимо от правок текущего сценария.
func (s *storySnapshot) sameSources(other *storySnapshot) bool {
	return s.sourceHashes().matches(other.sourceHashes())
}

// approval добавляет к источникам только сохранённый результат работы над
// сюжетом. Список папок может появиться раньше самого сюжета. Структуру
// outline при чтении уже проверил scenario.StoryOf.
func (s *storySnapshot) approval() *hashes {
	logline := optionalString(dynvalue.Get(s.current.scenes, "logline"))
	outline := dynvalue.GetPath(s.current.scenes, "story", "outline")
	if dynvalue.Trim(logline) == "" || outline == dynvalue.Undefined {
		return nil
	}
	result := s.sourceHashes()
	result.set("logline", new(digestText([]byte(logline))))
	result.set("outline", documentDigest(outline))
	return result
}

// documentDigest сохраняет порядок списков, но не порядок полей объектов.
func documentDigest(value any) *string {
	return new(digestText([]byte(scenario.CanonicalJSON(value))))
}

// approved проверяет содержимое, поэтому возврат к утверждённой редакции
// восстанавливает актуальность без перезаписи решения автора.
func (s *storySnapshot) approved(state *dynvalue.Object) bool {
	return hashesFrom(state.Value("storyApproval")).matches(s.approval())
}

// matches проверяет основу для записи предложения. Даже если источники
// сюжета прежние, нельзя заменить изменившийся с тех пор файл сценария.
func (s *storySnapshot) matches(other *storySnapshot) bool {
	return sameDigest(s.current.scenesDigest, other.current.scenesDigest) && s.sameSources(other)
}
