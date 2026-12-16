package scenarioworkflow

import (
	"errors"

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
	if result.scenes, err = readStoryScenes(project); err != nil {
		return nil, err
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
