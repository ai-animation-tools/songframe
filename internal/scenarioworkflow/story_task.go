package scenarioworkflow

import (
	"encoding/json"
	"errors"

	"songframe/internal/dynvalue"
	"songframe/resources"
)

// proposalTask использует один и тот же порядок материалов при первом
// предложении и на каждой ветке доработки. Пути профиля остаются у менеджера.
func (w *Workflow) proposalTask(b *proposalBasis, revision *revisionInput, paths []string) (AgentStartInput, error) {
	if b.pass == "scenes" {
		return w.planTask(b, revision, paths)
	}
	prompt, err := resources.SkillFile(resources.SkillScenario, b.pass+".md")
	if err != nil {
		return AgentStartInput{}, err
	}
	task := AgentStartInput{Project: b.story.current.project, Task: "ai-clip-scenario:" + b.pass, Prompt: prompt, Place: &AgentPlace{Page: "scenario"}}
	current := b.story.current
	goal := "Предложить новый сюжет"
	if b.fromScenario {
		goal = "Оформить сюжет по текущему сценарию"
	}
	var scenes, cards, refs, images any
	if current.scenes != nil {
		scenes = storyFields(current.scenes, "logline")
		if b.fromScenario {
			scenes = historyScenes(current.scenes, "story")
		}
	}
	if b.cast != nil {
		goal = ""
		cards = b.cast.seed
		refs = referenceDescriptions(b.cast.references)
		images, task.Images, err = w.taskImages(b.story.current.project, b.pass, b.cast, paths)
		if err != nil {
			return AgentStartInput{}, err
		}
	}
	context, err := json.Marshal(struct {
		Pass          string          `json:"pass"`
		Goal          string          `json:"goal,omitempty"`
		Idea          string          `json:"idea"`
		Lyrics        string          `json:"lyrics"`
		Scenes        any             `json:"scenes"`
		PreviousParts *dynvalue.Array `json:"previousParts"`
		Cast          any             `json:"cast,omitempty"`
		References    any             `json:"references,omitempty"`
		Images        any             `json:"castImages,omitempty"`
		*revisionInput
	}{b.pass, goal, current.idea, current.lyrics, scenes, b.historyParts(), cards, refs, images, revision})
	task.Context = string(context)
	return task, err
}

// referenceDescriptions отделяет кандидатов от описи файлов. Подписи и
// номера действительно приложенных видов приходят один раз в castImages.
func referenceDescriptions(refs any) *dynvalue.Array {
	result := &dynvalue.Array{Items: []any{}}
	for _, ref := range arrayItems(refs) {
		result.Items = append(result.Items, taskFields(ref, "id", "kind", "name", "short_name", "description"))
	}
	return result
}

// startWithStory запускает проход по снимку истории. Готовый ответ нельзя заменить
// новым первым запросом, даже когда его основа уже устарела.
func (w *Workflow) startWithStory(input StartInput, paths []string) (View, error) {
	root, err := dynvalue.Realpath(input.Project)
	if err != nil {
		return View{}, err
	}
	if input.RevisionID != "" {
		err = w.startRevision(root, input.RevisionID, func(r revisionInput) (AgentStartInput, error) {
			if r.basis == nil || r.Previous.Value("pass") != input.Pass {
				return AgentStartInput{}, errProposalNotApplicable
			}
			return w.proposalTask(r.basis, &r, paths)
		})
	} else {
		err = w.firstWithStory(root, input.Pass, input.FromScenario, paths)
	}
	if err != nil {
		return View{}, err
	}
	return w.View(root)
}

// firstWithStory готовит выбранные вложения без блокировки проекта и повторно сверяет
// источники при регистрации задания менеджером.
func (w *Workflow) firstWithStory(root, pass string, fromScenario bool, paths []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy(root) {
		return errors.New(textCheckBusy)
	}
	if _, row := pendingProposal(readState(root)); row != nil && (row.Value("status") == "running" || row.Value("status") == "ready") {
		return errProposalNotApplicable
	}
	b, err := w.readProposalBasis(root, pass)
	if err != nil {
		return err
	}
	if err := b.ready(); err != nil {
		return err
	}
	if b.story == nil {
		return errProposalNotApplicable
	}
	b.fromScenario = pass == "story" && fromScenario
	task, err := w.proposalTask(b, nil, paths)
	if err != nil {
		return err
	}
	task.BeforeStart = func(id string) error { return w.recordProposal(root, b, id) }
	_, err = w.options.Agents.Start(task)
	return err
}
