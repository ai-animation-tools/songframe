package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/resources"
)

const storyConstraints = "\nУчитывай идею, сюжет, связи и последствия прошлых частей previousParts в порядке автора. Различай локальные ID разных частей. Не меняй сюжет и состав, соблюдай границы задания."

// planTask использует те же правила постановки, что и обычный сценарий.
// Для продолжения основа содержит окна вместо уже утверждённых частей.
func (w *Workflow) planTask(b *proposalBasis, r *revisionInput) (AgentStartInput, error) {
	p := b.plans
	base, err := p.planScaffold(b.story.current.lyrics)
	if err != nil {
		return AgentStartInput{}, err
	}
	b.scaffold = base
	prompt, err := resources.SkillFile(resources.SkillScenario, "plans.md")
	if err != nil {
		return AgentStartInput{}, err
	}
	skill, err := resources.Skill(resources.SkillScenario)
	if err != nil {
		return AgentStartInput{}, err
	}
	_, rules, ok := strings.Cut(skill, "Смена плана имеет причину:")
	if !ok {
		return AgentStartInput{}, errors.New("Не найдены правила постановки планов.")
	}
	cuts, _, ok := strings.Cut(rules, "## pass=bounds")
	_, states, found := strings.Cut(skill, "## Состояние героев и мира")
	if !ok || !found {
		return AgentStartInput{}, errors.New("Не найдены правила состояний планов.")
	}
	prompt += "\nСмена плана имеет причину:" + cuts + "## Состояние героев и мира" + states
	parts, images, files, err := w.storyMaterials(b)
	if err != nil {
		return AgentStartInput{}, err
	}
	ctx, err := proposalContext(p.inputs, "scenes", nil, "", base)
	if err != nil {
		return AgentStartInput{}, err
	}
	ctx.Delete("treatment")
	prev := &dynvalue.Array{Items: []any{}}
	for _, part := range parts {
		prev.Items = append(prev.Items, part)
	}
	ctx.Set("previousParts", prev)
	ctx.Set("castImages", images)
	if r != nil {
		ctx.Set("previous", r.Previous)
		ctx.Set("previousNotes", stringArray(r.PreviousNotes))
		ctx.Set("note", r.Note)
	}
	return AgentStartInput{Project: p.project, Task: "ai-clip-scenario:scenes", Prompt: prompt, Context: dynvalue.Stringify(ctx), Images: files, Place: &AgentPlace{Page: "scenario"}}, nil
}

// lateStory передаёт адресным заданиям сохранённые факты истории.
// Изображения для проверки по-прежнему отбирает владелец проверки.
func (w *Workflow) lateStory(input *inputs, pass string) (*proposalBasis, error) {
	if dynvalue.GetPath(input.documents.Scenes, "story", "outline") == dynvalue.Undefined {
		return nil, nil
	}
	b, err := w.proposalSnapshot(input.project, pass, false)
	if err != nil {
		return nil, err
	}
	if !input.hashes.matches(b.plans.hashes) {
		return nil, errors.New(textInputsChanged)
	}
	return b, nil
}

// storyContext сохраняет принадлежность карточек к исходной части.
func (b *proposalBasis) storyContext(ctx *dynvalue.Object) {
	parts := &dynvalue.Array{Items: []any{}}
	for _, source := range b.story.previous {
		part := source.contextPart()
		for _, image := range arrayItems(part.Value("castImages")) {
			image.(*dynvalue.Object).Delete("digest")
		}
		parts.Items = append(parts.Items, part)
	}
	ctx.Set("previousParts", parts)
}

// PlanVersion хранит различия ветки отдельно от последствий для производства.
type PlanVersion struct {
	ID       string          `json:"id"`
	ParentID string          `json:"parentId"`
	Note     string          `json:"note"`
	Scenes   json.RawMessage `json:"scenes"`
}

// PlanHistory восстанавливает выбор, замечание и причину возврата к кастингу.
type PlanHistory struct {
	Versions     []PlanVersion `json:"versions"`
	Draft        string        `json:"draft"`
	Message      string        `json:"message"`
	CastRequired string        `json:"castRequired"`
}

// planHistory возвращает сравниваемые документы всех редакций без копий кастинга.
func planHistory(stored, selected *dynvalue.Object) *PlanHistory {
	h := &PlanHistory{Draft: optionalString(stored.Value("draft")), Message: optionalString(dynvalue.GetPath(stored, "request", "message")), CastRequired: optionalString(selected.Value("castRequired"))}
	for _, row := range proposalRows(stored) {
		v := pendingEdition(row)
		h.Versions = append(h.Versions, PlanVersion{v.ID, v.ParentID, v.Note, dynvalue.Raw(v.After.Scenes)})
	}
	return h
}
