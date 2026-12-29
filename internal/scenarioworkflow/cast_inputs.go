package scenarioworkflow

import (
	"errors"
	"fmt"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// castInputs разделяет доступные референсы и сохранённый выбор автора.
// Добавление референса на странице исходников само по себе не создаёт карточку.
type castInputs struct {
	story      *storySnapshot
	cards      any
	references any
	images     *dynvalue.Array
	available  *dynvalue.Array
	seed       *dynvalue.Object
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
	b, err := w.readProposalBasis(path, "cast")
	if err != nil {
		return nil, err
	}
	if err := b.ready(); err != nil {
		return nil, err
	}
	return b.cast, nil
}

// requireStory сверяет решение с уже прочитанными источниками.
func (c *castInputs) requireStory(state *dynvalue.Object) error {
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
	bindings := dynvalue.NewObject()
	if dynvalue.Get(story, "bindings") != dynvalue.Undefined {
		var err error
		bindings, err = scenario.BindingSets(story)
		if err != nil {
			return nil, err
		}
	}
	entities := castEntities(c.cards)
	for _, episode := range arrayItems(dynvalue.GetPath(story, "outline", "episodes")) {
		ep := optionalString(dynvalue.Get(episode, "id"))
		for _, need := range stringItems(dynvalue.Get(episode, "needs")) {
			ids := stringItems(dynvalue.GetPath(bindings, ep, need))
			if len(ids) == 0 {
				return nil, fmt.Errorf("Эпизод %s. Выберите карточку кастинга для требования «%s».", ep, need)
			}
			for _, id := range ids {
				if entities[id] == nil {
					return nil, fmt.Errorf("Эпизод %s. Для требования «%s» не найдена карточка «%s».", ep, need, id)
				}
			}
		}
	}
	result := c.story.approval()
	result.set("cast", documentDigest(scenario.CastComposition(c.cards)))
	result.set("bindings", documentDigest(bindings))
	return result, nil
}

// compareApproval сохраняет силу утверждения с выбранными видами, пока
// совпадает весь снимок. Новое решение относится только к составу.
func (c *castInputs) compareApproval(saved any) (bool, string) {
	current, err := c.approval()
	if err != nil {
		return false, err.Error()
	}
	previous := hashesFrom(saved)
	if _, withImages := previous.get("castImages"); withImages {
		current.set("cast", documentDigest(c.cards))
		current.set("castImages", documentDigest(c.images))
	}
	if previous.matches(current) {
		return true, ""
	}
	return false, approvalReason(saved, current)
}

// approved сверяет сохранённый состав с тем сюжетом, по которому его утвердили.
func (c *castInputs) approved(state *dynvalue.Object) bool {
	approved, _ := c.compareApproval(state.Value("castApproval"))
	return approved
}

// castSeed добавляет мир, словари и только переданные вызывающим кодом референсы.
func castSeed(cards, refs any) (*dynvalue.Object, error) {
	manifest := dynvalue.NewObject()
	manifest.Set("references", refs)
	return cast.FromSources(manifest, cards, cast.LoadDefaults())
}

// readMaterials учитывает выбранные виды существующих карточек и доступные
// виды ещё не распределённых референсов. Это разные множества при утверждении.
func (c *castInputs) readMaterials(project string, manifest *dynvalue.Object) error {
	c.references = manifest.Value("references")
	if dynvalue.IsNullish(c.references) {
		c.references = stringArray(nil)
	}
	var err error
	c.seed, err = castSeed(c.cards, stringArray(nil))
	if err != nil {
		return err
	}
	pool, err := castSeed(c.cards, c.references)
	if err != nil {
		return err
	}
	c.available, err = readCastImages(project, pool, manifest, nil)
	if err != nil {
		return err
	}
	if len(castEntities(pool)) == len(castEntities(c.seed)) {
		c.images = c.available
		return nil
	}
	c.images, err = readCastImages(project, c.cards, manifest, nil)
	return err
}
