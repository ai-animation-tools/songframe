package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/resources"
)

const storyConstraints = "\nУчитывай previousParts в порядке автора. Коды и имена локальны, сходство не доказывает тождество. Сверяй события по действиям и изменениям состояния, различай знания зрителя и героев. ending показывает возможный стык и источники значений. При смене времени не переноси позу автоматически. Для воспоминания найди исходный эпизод и его линию state_from. Укажи существенные пробелы, соблюдай границы задания."

// planTask использует те же правила постановки, что и обычный сценарий.
// Для продолжения основа содержит окна вместо уже утверждённых частей.
func (w *Workflow) planTask(b *proposalBasis, r *revisionInput, paths []string) (AgentStartInput, error) {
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
	images, files, err := w.taskImages(b.story.current.project, b.pass, b.cast, paths)
	if err != nil {
		return AgentStartInput{}, err
	}
	// Используем тексты именно того снимка, по которому построены окна.
	ctx := dynvalue.NewObject()
	ctx.Set("mode", "proposal")
	ctx.Set("pass", b.pass)
	ctx.Set("idea", b.story.current.idea)
	ctx.Set("lyrics", b.story.current.lyrics)
	ctx.Set("fps", float64(p.fps))
	ctx.Set("timing", p.timing)
	ctx.Set("cast", p.documents.Cast)
	addTaskSchemes(ctx, p.project)
	ctx.Set("scenes", storyFields(base, "logline", "visual_direction", "sequences", "scenes", "references", "fps", "audio", "schema_version"))
	ctx.Set("previousParts", b.historyParts())
	ctx.Set("castImages", images)
	if r != nil {
		ctx.Set("previous", r.Previous)
		ctx.Set("previousNotes", stringArray(r.PreviousNotes))
		ctx.Set("note", r.Note)
	}
	return AgentStartInput{Project: p.project, Task: "ai-clip-scenario:scenes", Prompt: prompt + storyConstraints, Context: dynvalue.Stringify(ctx), Images: files, Place: &AgentPlace{Page: "scenario"}}, nil
}

// lateStory передаёт адресным заданиям сохранённые факты истории.
// Изображения для проверки по-прежнему отбирает владелец проверки.
func (w *Workflow) lateStory(input *inputs, pass string) (*proposalBasis, error) {
	if !hasStoryMaterials(input.documents.Scenes, pass) {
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
