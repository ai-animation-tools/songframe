package scenarioworkflow

import (
	"errors"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfile"
	"songframe/internal/projectfs"
)

// scenesInputs — проверенные входы подробных планов. При оформленном
// сюжете части с числовыми границами ещё предстоит предложить.
// Без него основой остаются утверждённые кастинг и части из documents.
type scenesInputs struct {
	*inputs
	fps  int
	cast *castInputs
}

// pairApproved сверяет только зависимости пары. Список папок сам по себе
// не меняет ни её утверждение, ни доступность подготовки планов.
func (i *inputs) pairApproved(approval *dynvalue.Object) bool {
	return i.pairValid && len(i.problems) == 0 && approval != nil && i.matchesApproval(approval)
}

// readScenesInputs проверяет сохранённые материалы независимо от занятости
// агента. Утверждение пары не заменяет решения по оформленному сюжету.
func (w *Workflow) readScenesInputs(path string) (*scenesInputs, error) {
	b, err := w.readProposalBasis(path, "scenes")
	if err != nil {
		return nil, err
	}
	if err := b.ready(); err != nil {
		return nil, err
	}
	return b.plans, nil
}

// ready проверяет основу и материалы до подготовки подробных планов.
func (result *scenesInputs) ready(state *dynvalue.Object) error {
	if result.cast == nil {
		approval, _ := dynvalue.AsObject(state.Value("approval"))
		if !result.pairApproved(approval) {
			if !result.pairValid && len(result.documentProblems) > 0 {
				return errors.New(strings.Join(result.documentProblems, " "))
			}
			return errors.New("Сначала утвердите актуальные кастинг и части.")
		}
	} else {
		if err := result.cast.requireStory(state); err != nil {
			return err
		}
		if !result.cast.approved(state) {
			return errors.New("Сначала утвердите актуальный кастинг по сюжету.")
		}
	}
	// Как у действия «Создать сценарий», достаточно одного выбранного вида
	// на весь состав. Остальные карточки могут иметь только описание.
	if !result.hasCastImage {
		return errors.New("На странице «Кастинг» добавьте изображение хотя бы одному герою или объекту.")
	}
	return nil
}

// hasStoryMaterials учитывает ручную постановку, у которой выбраны папки,
// но ещё нет разбивки на эпизоды. Решения по паре от этого не меняются.
func hasStoryMaterials(scenes any, pass string) bool {
	story := dynvalue.Get(scenes, "story")
	return dynvalue.Get(story, "outline") != dynvalue.Undefined ||
		(pass == "check" || pass == "revise") && len(arrayItems(dynvalue.Get(story, "previousParts"))) > 0
}

// readScenesCurrent собирает данные одной версии проекта. Папки других
// клипов открывает вызывающий после освобождения блокировки.
func (w *Workflow) readScenesCurrent(path string, result *scenesInputs, pass string) (*storyInputs, error) {
	lock := projectfs.LockProject(path)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(path); err != nil {
		return nil, err
	}
	var err error
	result.inputs, err = readInputs(path)
	if err != nil {
		return nil, err
	}
	if len(result.problems) > 0 {
		return nil, errors.New(strings.Join(result.problems, " "))
	}
	result.fps, err = projectfile.FrameRate(result.project)
	if err != nil {
		return nil, err
	}
	scenes := result.documents.Scenes
	if !hasStoryMaterials(scenes, pass) {
		return nil, nil
	}
	current := &storyInputs{project: result.project, scenes: scenes}
	current.scenesDigest, _ = result.hashes.get("plan/scenes.json")
	if err := current.readTexts(result.manifest); err != nil {
		return nil, err
	}
	current.folders, err = w.PreviousFolders(result.project, scenes)
	if err != nil {
		return nil, err
	}
	result.cast = &castInputs{cards: result.documents.Cast}
	return current, result.cast.readImages(result.project, result.manifest)
}
