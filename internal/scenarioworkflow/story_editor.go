package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
)

// StoryEdit содержит только редактируемые поля. ID связывает ручную правку
// с просмотренным ответом. Без ID автор пишет сюжет самостоятельно.
type StoryEdit struct {
	Project string                `json:"project"`
	ID      string                `json:"id"`
	Logline string                `json:"logline"`
	Outline json.RawMessage       `json:"outline"`
	Renames []scenario.NeedRename `json:"renames,omitempty"`
}

// StoryVersion даёт редактору сюжет без копий постановки и кастинга.
type StoryVersion struct {
	ID       string          `json:"id"`
	ParentID string          `json:"parentId"`
	Note     string          `json:"note"`
	Logline  string          `json:"logline"`
	Outline  json.RawMessage `json:"outline"`
}

// StoryHistory отделяет последние замечание и ошибку запроса от готовых версий.
type StoryHistory struct {
	Versions []StoryVersion `json:"versions"`
	Draft    string         `json:"draft"`
	Message  string         `json:"message"`
}

// storyHistory восстанавливает сравнение и после отказа в доработке.
func storyHistory(stored *dynvalue.Object) *StoryHistory {
	h := &StoryHistory{Draft: optionalString(stored.Value("draft")), Message: optionalString(dynvalue.GetPath(stored, "request", "message"))}
	for _, row := range proposalRows(stored) {
		v := pendingEdition(row)
		h.Versions = append(h.Versions, StoryVersion{
			ID: v.ID, ParentID: v.ParentID, Note: v.Note,
			Logline: optionalString(dynvalue.Get(v.After.Scenes, "logline")),
			Outline: dynvalue.Raw(dynvalue.GetPath(v.After.Scenes, "story", "outline")),
		})
	}
	return h
}

// SaveRevisionDraft запоминает выбор автора и замечание до вызова агента.
func (w *Workflow) SaveRevisionDraft(project, id, selected, note string) (View, error) {
	root, err := dynvalue.Realpath(project)
	if err != nil {
		return View{}, err
	}
	if err := w.saveRevisionDraft(root, id, selected, note); err != nil {
		return View{}, err
	}
	return w.View(root)
}

// checkStoryEdit ограничивает вход редактора и агента. Расширения хранимого
// документа переносит WithOutline, присылать их изменения извне нельзя.
func checkStoryEdit(line string, outline any) error {
	if dynvalue.Trim(line) == "" {
		return errors.New("Укажите логлайн сюжета.")
	}
	check := func(value any, keys ...string) error {
		obj, ok := dynvalue.AsObject(value)
		if !ok {
			return errors.New(textProposalInvalidDocument)
		}
		for _, key := range obj.Keys() {
			if !slices.Contains(keys, key) {
				return fmt.Errorf("Сюжет не может менять поле %q", key)
			}
		}
		return nil
	}
	if err := check(outline, "summary", "episodes", "questions"); err != nil {
		return err
	}
	if dynvalue.Trim(optionalString(dynvalue.Get(outline, "summary"))) == "" {
		return errors.New("Добавьте изложение сюжета.")
	}
	episodes := arrayItems(dynvalue.Get(outline, "episodes"))
	if len(episodes) == 0 {
		return errors.New("Добавьте эпизод сюжета и свяжите его с частью песни.")
	}
	for i, item := range episodes {
		if err := check(item, "id", "music", "action", "needs"); err != nil {
			return err
		}
		if dynvalue.Trim(optionalString(dynvalue.Get(item, "music"))) == "" || dynvalue.Trim(optionalString(dynvalue.Get(item, "action"))) == "" {
			return fmt.Errorf("Эпизод %d. Укажите часть песни и действие.", i+1)
		}
	}
	return nil
}

// ApproveStory публикует ручной текст. При правке предложения действуют
// те же проверки задания и источников, что при Apply без редактирования.
func (w *Workflow) ApproveStory(edit StoryEdit) (View, error) {
	root, err := dynvalue.Realpath(edit.Project)
	if err != nil {
		return View{}, err
	}
	if edit.ID != "" {
		_, err = w.apply(root, edit.ID, &edit, nil)
	} else {
		err = w.writeManualStory(root, edit)
	}
	if err != nil {
		return View{}, err
	}
	return w.View(root)
}

// writeManualStory не требует задания или утверждения пары.
func (w *Workflow) writeManualStory(root string, edit StoryEdit) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	state := readState(root)
	_, row := pendingProposal(state)
	if w.busy(root) || row != nil && (row.Value("status") == "running" || row.Value("status") == "ready") {
		return errProposalNotApplicable
	}
	b, err := w.proposalSnapshot(root, "story", false)
	if err != nil {
		return err
	}
	return w.publishStory(root, state, nil, b.story.current.scenes, &edit, b.story)
}

// publishStory не строит производные виды и не нормализует соседние части.
// Проверив прошлые клипы, сверяем текущий сценарий и тексты под блокировкой
// до конца публикации. mu Workflow удерживает выбор и утверждения автора.
func (w *Workflow) publishStory(root string, state, row *dynvalue.Object, scenes any, edit *StoryEdit, snapshot *storySnapshot) error {
	if edit != nil {
		outline, err := dynvalue.Parse(edit.Outline)
		if err != nil {
			return errors.New(textProposalInvalidDocument)
		}
		if err := checkStoryEdit(edit.Logline, outline); err != nil {
			return err
		}
		// В предложении уже могут отсутствовать удалённые строки. Для
		// переноса по выбору режиссёра берём сохранённые назначения.
		base := snapshot.current.scenes
		scenes, err = scenario.WithOutline(base, edit.Logline, outline, scenario.ExpectedFPS(root, base), edit.Renames...)
		if err != nil {
			return err
		}
	}
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	current := snapshot.current
	files := newHashes()
	files.set("plan/scenes.json", current.scenesDigest)
	if err := verifyHashes(root, files); err != nil {
		return err
	}
	manifest, err := readManifest(root)
	if err != nil {
		return err
	}
	texts := storyInputs{project: root}
	if err := texts.readTexts(manifest); err != nil {
		return err
	}
	if current.idea != texts.idea || current.lyrics != texts.lyrics {
		return errors.New(textInputsChanged)
	}
	current.scenes = scenes
	approval := snapshot.approval()
	if approval == nil {
		return errors.New("Для утверждения нужны логлайн и сюжет.")
	}
	state.Set("storyApproval", approval.object())
	changes := []scenarioapply.Change{{Path: "plan/scenes.json", Next: scenario.Encode(scenes)}, approvalChange(state)}
	if row != nil {
		if edit != nil {
			result := Documents{Scenes: scenes, Treatment: scenario.TreatmentOf(scenes)}
			row.Set("after", result.object())
		}
		row.Set("status", "applied")
		row.Set("stale", false)
		changes = append(changes, pendingChange(state))
	}
	store := scenarioapply.NewStore(w.options.LocalDir)
	changes, err = store.Changes(root, changes)
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		defer lock.Changed()
	}
	return store.PublishLocked(root, changes)
}
