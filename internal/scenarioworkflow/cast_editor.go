package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/schemes"
)

// CastEdit связывает показанный состав с выбором по затронутым планам.
// Пустой ID означает самостоятельную работу с текущими карточками.
type CastEdit struct {
	Project           string          `json:"project"`
	ID                string          `json:"id"`
	Cast              json.RawMessage `json:"cast"`
	Bindings          json.RawMessage `json:"bindings"`
	Rejected          []string        `json:"rejected,omitempty"`
	Keep              []string        `json:"keep"`
	ProductionVersion string          `json:"productionVersion"`
}

// CastVersion содержит только сравниваемые поля, без копий постановки.
type CastVersion struct {
	ID       string          `json:"id"`
	ParentID string          `json:"parentId"`
	Note     string          `json:"note"`
	Cast     json.RawMessage `json:"cast"`
	Bindings json.RawMessage `json:"bindings"`
}

// CastStage разделяет текущий состав, готовность и редакции предложения.
type CastStage struct {
	// Problem объясняет недоступность кастинга, Review — почему нужно заново сверить доступный состав.
	StoryApproved bool            `json:"storyApproved"`
	Review        string          `json:"review"`
	Problem       string          `json:"problem"`
	Approved      bool            `json:"approved"`
	Current       json.RawMessage `json:"current"`
	References    []string        `json:"references"`
	Locations     []string        `json:"locations"`
	Versions      []CastVersion   `json:"versions"`
	Draft         string          `json:"draft"`
	Message       string          `json:"message"`
}

// castStage оставляет сравнение доступным при пропаже прошлого клипа.
func castStage(root string, state *dynvalue.Object, b *proposalBasis, err error) *CastStage {
	stage := &CastStage{Versions: []CastVersion{}, References: []string{}, Locations: []string{}}
	if stored, p := pendingProposal(state); p != nil && p.Value("pass") == "cast" && p.Value("status") == "ready" {
		stage.Draft = optionalString(stored.Value("draft"))
		stage.Message = optionalString(dynvalue.GetPath(stored, "request", "message"))
		for _, row := range proposalRows(stored) {
			v := pendingEdition(row)
			stage.Versions = append(stage.Versions, CastVersion{v.ID, v.ParentID, v.Note, dynvalue.Raw(v.After.Cast), dynvalue.Raw(dynvalue.GetPath(v.After.Scenes, "story", "bindings"))})
		}
	}
	if doc, _, err := schemes.Read(root); err == nil {
		for _, s := range doc.Schemes {
			if schemes.GeometryProblem(s) == "" {
				stage.Locations = append(stage.Locations, s.Location)
			}
		}
	}
	if err != nil {
		stage.Problem = err.Error()
		return stage
	}
	c := b.cast
	if err := c.requireStory(state); err != nil {
		stage.Problem = approvalReason(state.Value("storyApproval"), c.story.approval())
		if stage.Problem == "" {
			stage.Problem = err.Error()
		}
		return stage
	}
	stage.StoryApproved = true
	stage.Current = dynvalue.Raw(c.seed)
	if state.Has("castApproval") {
		stage.Approved, stage.Review = c.compareApproval(state.Value("castApproval"))
	}
	for _, ref := range arrayItems(c.references) {
		stage.References = append(stage.References, optionalString(dynvalue.Get(ref, "id")))
	}
	return stage
}

// ApproveCast принимает выбранную редакцию с авторской правкой или
// ручные связи с текущим кастингом. Версия производства получена через CastSaveImpact.
func (w *Workflow) ApproveCast(edit CastEdit) (View, error) {
	root, err := dynvalue.Realpath(edit.Project)
	if err != nil {
		return View{}, err
	}
	if edit.ID != "" {
		_, err = w.apply(root, edit.ID, nil, &edit)
	} else {
		w.mu.Lock()
		state := readState(root)
		if _, row := pendingProposal(state); w.busy(root) || row != nil && (row.Value("status") == "ready" || row.Value("status") == "running") {
			err = errProposalNotApplicable
		} else if b, e := w.proposalSnapshot(root, "cast", false); e != nil {
			err = e
		} else if err = b.ready(); err == nil {
			err = w.publishCast(root, state, nil, b, Documents{Cast: b.cast.seed, Scenes: b.story.current.scenes}, &edit)
		}
		w.mu.Unlock()
	}
	if err != nil {
		return View{}, err
	}
	return w.View(root)
}

// manualCards сверяет защищённые поля с показанной версией. Описание
// связанного референса меняется только в редакторе исходников.
func manualCards(base, raw, refs any) (*dynvalue.Object, error) {
	result := dynvalue.DeepClone(base).(*dynvalue.Object)
	cards := castEntities(result)
	linked := map[string]bool{}
	for _, ref := range arrayItems(refs) {
		linked[optionalString(dynvalue.Get(ref, "id"))] = true
	}
	for _, item := range arrayItems(dynvalue.Get(raw, "entities")) {
		id := optionalString(dynvalue.Get(item, "id"))
		card := cards[id]
		if card == nil {
			return nil, errProposalNotApplicable
		}
		card.Set("role", dynvalue.Get(item, "role"))
		if !linked[id] {
			card.Set("appearance", dynvalue.Get(item, "appearance"))
		}
		card.Set("initial_state", dynvalue.Get(item, "initial_state"))
	}
	if !deepEqual(result, raw) {
		return nil, errors.New("Изменились карточки или выбор изображений. Откройте кастинг заново.")
	}
	return cast.Normalize(result, cast.LoadDefaults())
}

// decideNewCards исключает из копии только явно отклонённые предложения.
// Отсутствие карточки в присланном редактором документе не считается отказом.
func decideNewCards(saved any, proposed *dynvalue.Object, scenes any, rejected []string) error {
	existing := castEntities(saved)
	used := castLinks(scenes)
	remove := map[string]bool{}
	for _, id := range rejected {
		remove[id] = true
	}
	list := proposed.Value("entities").(*dynvalue.Array)
	for _, item := range list.Items {
		id := optionalString(dynvalue.Get(item, "id"))
		if existing[id] != nil || dynvalue.Get(item, "kind") == cast.WorldID || used[id] {
			if remove[id] {
				return errProposalNotApplicable
			}
			continue
		}
		if !remove[id] {
			return fmt.Errorf("Свяжите новую карточку «%s» с требованием эпизода или откажитесь от неё.", id)
		}
	}
	list.Items = slices.DeleteFunc(list.Items, func(item any) bool { return remove[optionalString(dynvalue.Get(item, "id"))] })
	return nil
}

// publishCast использует одну публикацию с переносом по планам. Сверка
// прошлых частей завершается до заключительной блокировки текущего проекта.
func (w *Workflow) publishCast(root string, state, row *dynvalue.Object, b *proposalBasis, after Documents, edit *CastEdit) error {
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	cards, _ := dynvalue.AsObject(after.Cast)
	input := after.Cast
	var keep []string
	var version string
	if edit != nil {
		raw, err := dynvalue.Parse(edit.Cast)
		if err != nil {
			return err
		}
		input = raw
		links, err := dynvalue.Parse(edit.Bindings)
		if err != nil {
			return err
		}
		after.Scenes, err = scenario.WithBindings(after.Scenes, links)
		if err != nil {
			return err
		}
		keep, version = edit.Keep, edit.ProductionVersion
	}
	if row != nil {
		var rejected []string
		if edit != nil {
			rejected = edit.Rejected
		}
		if err := decideNewCards(b.cast.cards, cards, after.Scenes, rejected); err != nil {
			return err
		}
	}
	if edit != nil {
		var err error
		cards, err = manualCards(cards, input, b.cast.references)
		if err != nil {
			return err
		}
	} else {
		impact, err := saver.CastSaveImpact(root, cards)
		if err != nil {
			return err
		}
		for _, s := range impact.Shots {
			if s.Produced && !s.NothingToKeep {
				return errors.New("Подтвердите выбор по затронутым планам.")
			}
		}
		version = impact.ProductionVersion
	}
	// Сравниваем с входами запроса до подготовки рабочей копии.
	expected := b.sourceHashes()
	return saver.SaveStoryCast(root, input, cards, after.Scenes, keep, version, func() ([]scenarioapply.Change, error) {
		current, err := w.proposalSnapshot(root, "cast", false)
		if err != nil {
			return nil, err
		}
		if !expected.matches(current.sourceHashes()) || !sameDigest(b.story.current.scenesDigest, current.story.current.scenesDigest) {
			return nil, errors.New(textInputsChanged)
		}
		if err := current.ready(); err != nil {
			return nil, err
		}
		c := current.cast
		c.story.current.scenes = after.Scenes
		c.cards = cards
		manifest := dynvalue.NewObject()
		manifest.Set("references", c.references)
		if err := c.readImages(root, manifest); err != nil {
			return nil, err
		}
		approval, err := c.approval()
		if err != nil {
			return nil, err
		}
		state.Set("castApproval", approval.object())
		changes := []scenarioapply.Change{approvalChange(state)}
		if row != nil {
			// Исходная редакция остаётся доступной вместе с объяснением агента.
			// Результат ручных правок уже входит в документы проекта.
			row.Set("status", "applied")
			row.Set("stale", false)
			changes = append(changes, pendingChange(state))
		}
		return changes, nil
	})
}
