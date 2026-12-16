package scenarioworkflow

import (
	"encoding/json"
	"errors"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/store"
)

// previousSaver фиксирует строки редактора, включая пути, до чтения источников.
// Фоновая оценка не открывает папки и не готовит копии изображений.
func (w *Workflow) previousSaver(folders []PreviousFolder) scenesave.Saver {
	data, _ := json.Marshal(folders) // Только строки и срез структур со строками.
	return scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir), PreviousDraft: string(data)}
}

// PreviousImpact сохраняет обычную оценку постановки для совместной правки.
func (w *Workflow) PreviousImpact(project string, input any, folders []PreviousFolder) (scenesave.VersionedImpact, error) {
	return w.previousSaver(folders).SaveImpact(project, input)
}

// SaveWithPrevious принимает изменённый список. nil вместо постановки означает
// адресную запись списка даже в проекте, где уже есть принятые планы.
func (w *Workflow) SaveWithPrevious(project string, input any, folders []PreviousFolder, mode string, keep []string, version string) (*dynvalue.Object, error) {
	sources, err := readPreviousParts(project, folders)
	if err != nil {
		return nil, err
	}
	parts := make([]scenario.PreviousPart, len(sources))
	paths := make(map[string]string, len(sources))
	for i, source := range sources {
		parts[i] = source.Part
		parts[i].Snapshot = source.Digest
		paths[source.Part.ID] = folders[i].Path
	}
	saver := w.previousSaver(folders)
	saver.PublishPrevious = func(publish func() error) error {
		return store.NewLocalState(w.options.LocalDir).PublishPreviousFolders(project, paths, publish)
	}
	if input != nil {
		return saver.SaveWithPrevious(project, input, parts, mode, keep, version)
	}
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return nil, err
	}
	if saver.Journal.Pending(project) {
		return nil, errors.New(textRecoveryPending)
	}
	current, _, err := readStoryScenes(project)
	if err != nil {
		return nil, err
	}
	next, changes, err := scenesave.PreviousPartsChange(project, current, parts)
	if err != nil {
		return nil, err
	}
	err = saver.PublishPrevious(func() error {
		if len(changes) > 0 {
			defer lock.Changed()
		}
		return saver.Journal.PublishLocked(project, changes)
	})
	return next, err
}
