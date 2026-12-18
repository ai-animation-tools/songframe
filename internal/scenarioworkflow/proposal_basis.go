package scenarioworkflow

import (
	"errors"
	"fmt"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// proposalBasis связывает предложение с теми материалами, из которых
// будет составлено задание. В публикацию планов идут только файловые ключи.
type proposalBasis struct {
	scaffold     *dynvalue.Object
	fromScenario bool
	pass         string
	story        *storySnapshot
	cast         *castInputs
	plans        *scenesInputs
}

// readProposalBasis повторно читает материалы до проверки утверждений.
// Так при правке идеи можно назвать источник, даже если одновременно
// перестали действовать решения о сюжете и составе.
func (w *Workflow) readProposalBasis(root, pass string) (*proposalBasis, error) {
	return w.proposalSnapshot(root, pass, true)
}

// proposalSnapshot разделяет чтение текущего проекта и предыдущих клипов.
func (w *Workflow) proposalSnapshot(root, pass string, previews bool) (*proposalBasis, error) {
	b := &proposalBasis{pass: pass}
	var current *storyInputs
	var err error
	switch pass {
	case "story", "cast":
		if pass == "cast" {
			b.cast = &castInputs{}
			if previews {
				b.cast.originals = make(map[string][]byte)
			}
		}
		current, err = w.readEarlyInputs(root, b.cast)
	case "scenes", "revise", "bounds", "check":
		b.plans = &scenesInputs{}
		current, err = w.readScenesCurrent(root, b.plans, previews)
		b.cast = b.plans.cast
	default:
		return nil, errors.New(textWorkflowInvalidStart)
	}
	if err != nil {
		return nil, err
	}
	if current != nil {
		b.story, err = current.withPrevious(previews)
		if err != nil {
			return nil, err
		}
		if b.cast != nil {
			b.cast.story = b.story
		}
	}
	return b, nil
}

// ready проверяет решения автора по уже прочитанному снимку.
func (b *proposalBasis) ready() error {
	if b.plans != nil {
		if b.pass != "scenes" {
			return nil
		}
		return b.plans.ready(readApprovals(b.plans.project))
	}
	if b.cast != nil {
		return b.cast.requireStory(readApprovals(b.story.current.project))
	}
	return nil
}

// sourceHashes дополняет общую основу зависимостями конкретного шага.
// Номер предыдущего клипа нужен для адресной причины изменения материалов.
func (b *proposalBasis) sourceHashes() *hashes {
	result := b.story.sourceHashes()
	for i, source := range b.story.previous {
		result.set(fmt.Sprintf("part%d", i+1), &source.Digest)
	}
	if b.pass == "cast" {
		result.set("cast", documentDigest(b.cast.cards))
		result.set("references", documentDigest(b.cast.references))
		result.set("castImages", documentDigest(b.cast.available))
	}
	return result
}

// pending готовит запись для BeforeStart. Обычная пара без оформленного
// сюжета по-прежнему использует только снимок файлов.
func (b *proposalBasis) pending(jobID string) *dynvalue.Object {
	var stored *dynvalue.Object
	if p := b.plans; p != nil {
		stored = newPending(jobID, b.pass, nil, p.documents, p.hashes, nil, p.duration)
	} else {
		current := b.story.current
		before := Documents{Scenes: current.scenes, Treatment: scenario.TreatmentOf(current.scenes)}
		if b.cast != nil {
			before.Cast = b.cast.cards
		}
		files := newHashes()
		files.set("plan/scenes.json", current.scenesDigest)
		stored = newPending(jobID, b.pass, nil, before, files, nil, nil)
	}
	if b.scaffold != nil {
		stored.Set("scaffold", b.scaffold)
	}
	if b.pass == "cast" {
		stored.Set("castReferences", b.cast.references)
	}
	if b.story != nil {
		stored.Set("sources", b.sourceHashes().object())
	}
	if b.fromScenario {
		stored.Set("fromScenario", true)
	}
	return stored
}

// checkBasis не передаёт ключи содержательных зависимостей файловому
// проверяющему. Источники открываются по очереди без общей блокировки.
func (w *Workflow) checkBasis(root string, stored *dynvalue.Object) error {
	if stored.Has("sources") {
		_, err := w.checkedBasis(root, stored, false)
		return err
	}
	matches, err := snapshotMatches(root, hashesFrom(stored.Value("expectedHashes")))
	if err != nil {
		return err
	}
	if !matches {
		return errProposalNotApplicable
	}
	return nil
}

// recordProposal вызывается из BeforeStart первого запроса под mu Workflow.
// Новый проход не должен затереть ожидающий ответ, в том числе treatment.
func (w *Workflow) recordProposal(root string, basis *proposalBasis, jobID string) error {
	state := readState(root)
	if _, row := pendingProposal(state); row != nil && (row.Value("status") == "ready" || row.Value("status") == "running") {
		return errProposalNotApplicable
	}
	stored := basis.pending(jobID)
	if err := w.checkBasis(root, stored); err != nil {
		return err
	}
	state.Set("pending", stored)
	return writePending(root, state)
}

// checkedBasis возвращает тот же снимок, который прошёл сверку. Для
// повторного задания он уже содержит готовые вложения.
func (w *Workflow) checkedBasis(root string, stored *dynvalue.Object, previews bool) (*proposalBasis, error) {
	b, err := w.proposalSnapshot(root, optionalString(dynvalue.GetPath(stored, "proposal", "pass")), previews)
	if err != nil {
		return nil, err
	}
	b.fromScenario = stored.Value("fromScenario") == true
	return b, b.matchesPending(stored)
}

// matchesPending сверяет источники с общей основой всех редакций.
func (b *proposalBasis) matchesPending(stored *dynvalue.Object) error {
	files := hashesFrom(stored.Value("expectedHashes"))
	if b.story == nil {
		return errors.New("Изменился сюжет текущего клипа.")
	}
	expected := hashesFrom(stored.Value("sources"))
	current := b.sourceHashes()
	if reason := changedSource(expected, current); reason != "" {
		return errors.New(reason)
	}
	if !expected.matches(current) {
		previous := arrayItems(dynvalue.GetPath(stored, "proposal", "before", "scenes", "story", "previousParts"))
		for i, source := range b.story.previous {
			if i >= len(previous) || dynvalue.Get(previous[i], "id") != source.Part.ID {
				break
			}
			if !sameDigest(expected.values[fmt.Sprintf("part%d", i+1)], &source.Digest) {
				return fmt.Errorf("Изменились материалы предыдущего клипа №%d «%s».", i+1, source.Part.Title)
			}
		}
		return errors.New("Изменился список или порядок предыдущих клипов.")
	}
	if !sameDigest(files.values["plan/scenes.json"], b.story.current.scenesDigest) {
		return errors.New("Изменился сценарий текущего клипа.")
	}
	if err := b.ready(); err != nil {
		return err
	}
	if b.plans != nil && !files.matches(b.plans.hashes) {
		return errors.New(textStaleProjectFiles)
	}
	return nil
}

// changedSource показывает первое отличие тех материалов, которые входят в оба вида снимков.
func changedSource(expected, current *hashes) string {
	for _, field := range []struct{ key, reason string }{
		{"idea", "Изменилась идея клипа."}, {"lyrics", "Изменился текст песни."},
		{"cast", "Изменился кастинг."}, {"references", "Изменились референсы."}, {"castImages", "Изменился выбор изображений."},
		{"logline", "Изменился логлайн."}, {"outline", "Изменились эпизоды или изложение сюжета."}, {"bindings", "Изменились связи эпизодов с карточками."},
	} {
		if !sameDigest(current.values[field.key], expected.values[field.key]) {
			return field.reason
		}
	}
	return ""
}

// approvalReason не приписывает первое утверждение правке автора. В решении хранится
// общий снимок прошлых клипов, поэтому указать номер изменившегося клипа здесь нельзя.
func approvalReason(previous any, current *hashes) string {
	if previous == dynvalue.Undefined || current == nil {
		return ""
	}
	expected := hashesFrom(previous)
	if reason := changedSource(expected, current); reason != "" {
		return reason
	}
	if !sameDigest(current.values["previousParts"], expected.values["previousParts"]) {
		return "Изменились список, порядок или материалы предыдущих клипов."
	}
	return ""
}
