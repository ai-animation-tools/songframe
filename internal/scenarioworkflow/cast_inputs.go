package scenarioworkflow

import (
	"errors"
	"fmt"

	"songframe/internal/dynvalue"
)

// castInputs разделяет доступные референсы и сохранённый выбор автора.
// Добавление референса на странице исходников само по себе не создаёт карточку.
type castInputs struct {
	story      *storySnapshot
	cards      any
	references any
	images     *dynvalue.Array
}

// readImages вызывается под блокировкой текущего проекта с описью,
// по которой прочитаны идея и текст. Виды без привязки к карточкам не открываем.
func (c *castInputs) readImages(project string, manifest *dynvalue.Object) error {
	c.references = manifest.Value("references")
	var err error
	c.images, err = readCastImages(project, c.cards, manifest, nil)
	return err
}

// readCastInputs допускает подготовку первого состава без карточек,
// разметки и длительности, но только по актуальному решению о сюжете.
func (w *Workflow) readCastInputs(path string) (*castInputs, error) {
	input := &castInputs{}
	current, err := w.readEarlyInputs(path, input)
	if err != nil {
		return nil, err
	}
	if err := input.checkStory(current, readApprovals(current.project)); err != nil {
		return nil, err
	}
	return input, nil
}

// checkStory сверяет решение автора с материалами предыдущих частей.
// Вызывать после освобождения блокировки текущего проекта.
func (c *castInputs) checkStory(current *storyInputs, state *dynvalue.Object) error {
	var err error
	c.story, err = current.withPrevious()
	if err != nil {
		return err
	}
	if !c.story.approved(state) {
		return errors.New("Сначала утвердите актуальный сюжет.")
	}
	return nil
}

// approval проверяет связи именно при утверждении. После правки сюжета
// прежний состав остаётся доступен для доработки, даже если появился новый участник.
func (c *castInputs) approval() (*hashes, error) {
	if c.cards == nil {
		return nil, errors.New("Для утверждения сохраните кастинг.")
	}
	story := dynvalue.Get(c.story.current.scenes, "story")
	bindings := dynvalue.Get(story, "bindings")
	entities := castEntities(c.cards)
	for _, episode := range arrayItems(dynvalue.GetPath(story, "outline", "episodes")) {
		for _, need := range stringItems(dynvalue.Get(episode, "needs")) {
			id := optionalString(dynvalue.Get(bindings, need))
			if entities[id] == nil {
				return nil, fmt.Errorf("Эпизод %s. Выберите карточку кастинга для требования «%s».", dynvalue.Get(episode, "id"), need)
			}
		}
	}
	result := c.story.approval()
	result.set("cast", documentDigest(c.cards))
	result.set("bindings", documentDigest(bindings))
	result.set("castImages", documentDigest(c.images))
	return result, nil
}

// approved сверяет сохранённый состав с тем сюжетом, по которому его утвердили.
func (c *castInputs) approved(state *dynvalue.Object) bool {
	approval, err := c.approval()
	return err == nil && hashesFrom(state.Value("castApproval")).matches(approval)
}
