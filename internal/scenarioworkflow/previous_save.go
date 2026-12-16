package scenarioworkflow

import (
	"errors"

	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/store"
)

// savePreviousFolders принимает только строки списка. Снимки частей готовятся
// до блокировки текущего проекта, черновик остаётся у редактора до успеха.
func (w *Workflow) savePreviousFolders(project string, folders []previousFolder) error {
	sources, err := readPreviousParts(project, folders)
	if err != nil {
		return err
	}
	parts := make([]scenario.PreviousPart, len(sources))
	paths := make(map[string]string, len(sources))
	for i, source := range sources {
		parts[i] = source.Part
		parts[i].Snapshot = source.Digest
		paths[source.Part.ID] = folders[i].Path
	}

	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	journal := scenarioapply.NewStore(w.options.LocalDir)
	if journal.Pending(project) {
		return errors.New(textRecoveryPending)
	}
	current, err := readStoryScenes(project)
	if err != nil {
		return err
	}
	changes, err := scenesave.PreviousPartsChange(project, current, parts)
	if err != nil {
		return err
	}
	local := store.NewLocalState(w.options.LocalDir)
	return local.PublishPreviousFolders(project, paths, func() error {
		if len(changes) > 0 {
			defer lock.Changed()
		}
		return journal.PublishLocked(project, changes)
	})
}
