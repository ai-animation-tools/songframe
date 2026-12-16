package scenarioworkflow

import (
	"errors"
	"slices"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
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
	if result.idea, err = storyText(project, manifest.Value("idea")); err != nil {
		return nil, err
	}
	if result.lyrics, err = storyText(project, manifest.Value("lyrics")); err != nil {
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
	return result, nil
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
	previous, err := readPreviousParts(current.project, current.folders)
	if err != nil {
		return nil, err
	}
	return &storySnapshot{current: current, previous: previous}, nil
}

// sameSources сравнивает тексты и упорядоченные материалы по ключам частей.
// Путь может измениться при переносе. Сохранённый Part.Snapshot отражает
// момент выбора папки, поэтому сравниваем заново прочитанные материалы.
func (s *storySnapshot) sameSources(other *storySnapshot) bool {
	return s.current.idea == other.current.idea && s.current.lyrics == other.current.lyrics &&
		slices.EqualFunc(s.previous, other.previous, func(a, b previousSource) bool {
			return a.Part.ID == b.Part.ID && a.Digest == b.Digest
		})
}

// matches проверяет основу для записи предложения. Даже если источники
// сюжета прежние, нельзя заменить изменившийся с тех пор файл сценария.
func (s *storySnapshot) matches(other *storySnapshot) bool {
	return sameDigest(s.current.scenesDigest, other.current.scenesDigest) && s.sameSources(other)
}
