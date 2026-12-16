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

// storyTask использует один и тот же порядок материалов при первом
// предложении и на каждой ветке доработки. Пути профиля остаются у менеджера.
func (w *Workflow) storyTask(b *proposalBasis, revision *revisionInput) (AgentStartInput, error) {
	prompt, err := resources.SkillFile(resources.SkillScenario, "story.md")
	if err != nil {
		return AgentStartInput{}, err
	}
	task := AgentStartInput{Project: b.story.current.project, Task: "ai-clip-scenario:story", Prompt: prompt, Place: &AgentPlace{Page: "scenario"}}
	current := b.story.current
	goal := "Предложить новый сюжет"
	if b.fromScenario {
		goal = "Оформить сюжет по текущему сценарию"
	}
	parts, files, err := w.storyMaterials(b.story)
	if err != nil {
		return AgentStartInput{}, err
	}
	context, err := json.Marshal(struct {
		Pass          string             `json:"pass"`
		Goal          string             `json:"goal"`
		Idea          string             `json:"idea"`
		Lyrics        string             `json:"lyrics"`
		Scenes        any                `json:"scenes"`
		PreviousParts []*dynvalue.Object `json:"previousParts"`
		*revisionInput
	}{"story", goal, current.idea, current.lyrics, current.scenes, parts, revision})
	task.Context, task.Images = string(context), files
	return task, err
}

// storyMaterials нумерует вложения по порядку частей и изображений карточек.
// Одинаковые пути разных клипов независимы. Каталог живёт до следующего
// задания сюжета в этом проекте: CLI открывает файлы уже после Start.
func (w *Workflow) storyMaterials(snapshot *storySnapshot) ([]*dynvalue.Object, []string, error) {
	parts := make([]*dynvalue.Object, 0, len(snapshot.previous))
	var files []string
	var directory string
	budget := w.imageBudget()
	for _, source := range snapshot.previous {
		part := source.Materials.Clone()
		part.Set("id", source.Part.ID)
		part.Set("title", source.Part.Title)
		attached := map[string]int{}
		for _, image := range arrayItems(part.Value("castImages")) {
			item, _ := dynvalue.AsObject(image)
			item.Delete("digest")
			path := optionalString(item.Value("path"))
			if attached[path] == 0 {
				data := source.Images[path]
				if len(files) >= checkImagesMax || len(data) > budget || len(data) > checkImageFileMax {
					return nil, nil, fmt.Errorf("Не все изображения помещаются в запрос, начиная с клипа «%s». Можно написать сюжет вручную.", source.Part.Title)
				}
				if directory == "" {
					var err error
					directory, err = w.imageDirectory(snapshot.current.project, "scenario-story")
					if err != nil {
						return nil, nil, err
					}
				}
				file := filepath.Join(directory, fmt.Sprintf("I%02d.jpg", len(files)+1))
				if err := os.WriteFile(file, data, 0600); err != nil {
					return nil, nil, err
				}
				budget -= len(data)
				files = append(files, file)
				attached[path] = len(files)
			}
			item.Set("attachment", float64(attached[path]))
		}
		parts = append(parts, part)
	}
	return parts, files, nil
}

// startStory не требует кадровой шкалы. Готовый ответ нельзя заменить
// новым первым запросом, даже когда его основа уже устарела.
func (w *Workflow) startStory(input StartInput) (View, error) {
	root, err := dynvalue.Realpath(input.Project)
	if err != nil {
		return View{}, err
	}
	if input.RevisionID != "" {
		err = w.startRevision(root, input.RevisionID, func(r revisionInput) (AgentStartInput, error) {
			if r.Previous.Value("pass") != "story" {
				return AgentStartInput{}, errProposalNotApplicable
			}
			return w.storyTask(r.basis, &r)
		})
	} else {
		err = w.firstStory(root, input.FromScenario)
	}
	if err != nil {
		return View{}, err
	}
	return w.View(root)
}

// firstStory готовит JPEG без блокировки проекта и повторно сверяет
// источники при регистрации задания менеджером.
func (w *Workflow) firstStory(root string, fromScenario bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy(root) {
		return errors.New(textCheckBusy)
	}
	if _, row := pendingProposal(readState(root)); row != nil && (row.Value("status") == "running" || row.Value("status") == "ready") {
		return errProposalNotApplicable
	}
	b, err := w.readProposalBasis(root, "story")
	if err != nil {
		return err
	}
	if err := b.ready(); err != nil {
		return err
	}
	b.fromScenario = fromScenario
	task, err := w.storyTask(b, nil)
	if err != nil {
		return err
	}
	task.BeforeStart = func(id string) error { return w.recordProposal(root, b, id) }
	_, err = w.options.Agents.Start(task)
	return err
}
