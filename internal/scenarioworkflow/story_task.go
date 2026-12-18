package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"songframe/internal/dynvalue"
	"songframe/resources"
)

// proposalTask использует один и тот же порядок материалов при первом
// предложении и на каждой ветке доработки. Пути профиля остаются у менеджера.
func (w *Workflow) proposalTask(b *proposalBasis, revision *revisionInput) (AgentStartInput, error) {
	if b.pass == "scenes" {
		return w.planTask(b, revision)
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
	parts, images, files, err := w.storyMaterials(b)
	if err != nil {
		return AgentStartInput{}, err
	}
	var cards, refs any
	if b.cast != nil {
		goal = ""
		cards, refs = b.cast.seed, b.cast.references
	}
	context, err := json.Marshal(struct {
		Pass          string             `json:"pass"`
		Goal          string             `json:"goal,omitempty"`
		Idea          string             `json:"idea"`
		Lyrics        string             `json:"lyrics"`
		Scenes        any                `json:"scenes"`
		PreviousParts []*dynvalue.Object `json:"previousParts"`
		Cast          any                `json:"cast,omitempty"`
		References    any                `json:"references,omitempty"`
		Images        any                `json:"castImages,omitempty"`
		*revisionInput
	}{b.pass, goal, current.idea, current.lyrics, current.scenes, parts, cards, refs, images, revision})
	task.Context, task.Images = string(context), files
	return task, err
}

// contextPart сохраняет происхождение карточек и отделяет вложения
// запроса от неизменяемого снимка предыдущего клипа.
func (source previousSource) contextPart() *dynvalue.Object {
	part := dynvalue.DeepClone(source.Materials).(*dynvalue.Object)
	part.Set("id", source.Part.ID)
	part.Set("title", source.Part.Title)
	return part
}

// storyMaterials нумерует вложения по всему запросу, сначала прошлые
// части, затем выбранные и доступные виды текущего клипа. Каталог живёт
// до следующего задания того же прохода: CLI открывает файлы после Start.
func (w *Workflow) storyMaterials(b *proposalBasis) ([]*dynvalue.Object, any, []string, error) {
	var files []string
	var directory string
	budget := w.imageBudget()
	attach := func(title string, images any, previews map[string][]byte) error {
		attached := map[string]int{}
		for _, image := range arrayItems(images) {
			item, _ := dynvalue.AsObject(image)
			item.Delete("digest")
			path := optionalString(item.Value("path"))
			if attached[path] == 0 {
				data := previews[path]
				if len(files) >= checkImagesMax || len(data) > budget || len(data) > checkImageFileMax {
					hint := "Можно написать сюжет вручную."
					if b.plans != nil {
						hint = "Можно составить планы вручную."
					} else if b.cast != nil {
						hint = "Можно оформить кастинг вручную."
					}
					return fmt.Errorf("Не все изображения помещаются в запрос, начиная с клипа «%s». %s", title, hint)
				}
				if directory == "" {
					var err error
					directory, err = w.imageDirectory(b.story.current.project, "scenario-"+b.pass)
					if err != nil {
						return err
					}
				}
				file := filepath.Join(directory, fmt.Sprintf("I%02d.jpg", len(files)+1))
				if err := os.WriteFile(file, data, 0600); err != nil {
					return err
				}
				budget -= len(data)
				files = append(files, file)
				attached[path] = len(files)
			}
			item.Set("attachment", float64(attached[path]))
		}
		return nil
	}
	parts := make([]*dynvalue.Object, 0, len(b.story.previous))
	for _, source := range b.story.previous {
		part := source.contextPart()
		if err := attach(source.Part.Title, part.Value("castImages"), source.Images); err != nil {
			return nil, nil, nil, err
		}
		parts = append(parts, part)
	}
	var current any
	if c := b.cast; c != nil {
		if err := shrinkMaterials(c.originals); err != nil {
			return nil, nil, nil, err
		}
		if b.plans != nil {
			current = dynvalue.DeepClone(c.images)
		} else {
			current = dynvalue.DeepClone(c.available)
		}
		if err := attach("Текущий клип", current, c.originals); err != nil {
			return nil, nil, nil, err
		}
	}
	return parts, current, files, nil
}

// startWithStory запускает проход по снимку истории. Готовый ответ нельзя заменить
// новым первым запросом, даже когда его основа уже устарела.
func (w *Workflow) startWithStory(input StartInput) (View, error) {
	root, err := dynvalue.Realpath(input.Project)
	if err != nil {
		return View{}, err
	}
	if input.RevisionID != "" {
		err = w.startRevision(root, input.RevisionID, func(r revisionInput) (AgentStartInput, error) {
			if r.basis == nil || r.Previous.Value("pass") != input.Pass {
				return AgentStartInput{}, errProposalNotApplicable
			}
			return w.proposalTask(r.basis, &r)
		})
	} else {
		err = w.firstWithStory(root, input.Pass, input.FromScenario)
	}
	if err != nil {
		return View{}, err
	}
	return w.View(root)
}

// firstWithStory готовит JPEG без блокировки проекта и повторно сверяет
// источники при регистрации задания менеджером.
func (w *Workflow) firstWithStory(root, pass string, fromScenario bool) error {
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
	task, err := w.proposalTask(b, nil)
	if err != nil {
		return err
	}
	task.BeforeStart = func(id string) error { return w.recordProposal(root, b, id) }
	_, err = w.options.Agents.Start(task)
	return err
}
