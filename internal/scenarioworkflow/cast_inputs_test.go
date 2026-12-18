package scenarioworkflow

import (
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/sourceedit"
)

// bindFriend использует требование эпизода из saveOutline. Пока редактор
// связей не подключён, меняем его через владельца документа.
func bindFriend(t *testing.T, w *Workflow, root, id string) {
	t.Helper()
	doc, err := scenario.WithBindings(revisionScenes(t, root), agentCutObject("друг", id))
	if err != nil {
		t.Fatal(err)
	}
	saveStoryDraft(t, w, root, doc)
}

// saveCastDraft повторяет оценку и сохранение со страницы кастинга.
func saveCastDraft(t *testing.T, w *Workflow, root string, document any) {
	t.Helper()
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	impact, err := saver.CastSaveImpact(root, document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveCastKeeping(root, document, nil, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
}

// reopenCast проверяет готовность к подготовке состава отдельно от его утверждения.
func reopenCast(t *testing.T, w *Workflow, root string, approved bool) *castInputs {
	t.Helper()
	defer checkChanges(t, "чтение кастинга", workflowFiles(t, root), root)
	input, err := New(w.options).readCastInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	if input.approved(readState(root)) != approved {
		t.Fatalf("ожидалась актуальность кастинга %t", approved)
	}
	return input
}

// refuseCast проверяет адресную причину отказа и сохранность всех файлов.
func refuseCast(t *testing.T, w *Workflow, root, reason string) {
	t.Helper()
	before := workflowFiles(t, root)
	if err := w.approveCast(root); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("ожидался отказ по причине %q, получено %v", reason, err)
	}
	checkChanges(t, "отказ утверждения кастинга", before, root)
}

// guestReference готовит первый референс без карточки для сюжета из saveOutline.
func guestReference(t *testing.T) sourceedit.ReferenceInput {
	t.Helper()
	image := filepath.Join(sampleProject(t), "source/heroes/lev.png")
	return sourceedit.ReferenceInput{ID: "guest", Kind: "character", Name: "Гость", Description: new("В пальто"),
		Files: []sourceedit.FileInput{{SourcePath: &image}}}
}

// TestStoryCastPassWithoutDuration проходит от референса без карточки
// до утверждения состава, снятия выбора картинки и смены кода участника.
func TestStoryCastPassWithoutDuration(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saveOutline(t, w, root, "Встреча на набережной.", "Друг выходит из трамвая.")
	refuseCast(t, w, root, "утвердите актуальный сюжет")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	ref := guestReference(t)
	saveReference := func() {
		t.Helper()
		if _, err := saver.SaveSources(t.Context(), root, sourceedit.Input{References: []sourceedit.ReferenceInput{ref}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	saveReference()
	input := reopenCast(t, w, root, false)
	if input.cards != nil || len(input.images.Items) != 0 || dynvalue.GetPath(input.references, "0", "id") != "guest" {
		t.Fatal("референс не отделён от сохранённой карточки")
	}
	refuseCast(t, w, root, "сохраните кастинг")
	if _, err := cast.Init(root); err != nil {
		t.Fatal(err)
	}
	input = reopenCast(t, w, root, false)
	if dynvalue.GetPath(input.cards, "entities", "1", "appearance") != "В пальто" ||
		dynvalue.GetPath(input.images, "0", "entity") != "guest" {
		t.Fatal("потеряны общее описание или выбор изображения")
	}
	refuseCast(t, w, root, "«друг»")
	bindFriend(t, w, root, "guest")
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	selected := reopenCast(t, w, root, true)
	path := dynvalue.GetPath(selected.images, "0", "path").(string)
	ref.Files[0] = sourceedit.FileInput{ExistingPath: &path, Note: "Пальто застёгнуто"}
	saveReference()
	if v, err := w.View(root); err != nil || v.CastStage == nil || !v.CastStage.StoryApproved || v.CastStage.Approved || !strings.Contains(v.CastStage.Review, "изображений") {
		t.Fatal("ожидалась сверка выбранных видов", v.CastStage, err)
	}
	if !dynvalue.DeepStrictEqual(selected.cards, reopenCast(t, w, root, false).cards) {
		t.Fatal("правка заметки изменила сами карточки")
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	reopenCast(t, w, root, true)
	doc := cast.Read(root).Value
	card := dynvalue.GetPath(doc, "entities", "1").(*dynvalue.Object)
	card.Set("images", stringArray(nil))
	saveCastDraft(t, w, root, doc)
	if len(reopenCast(t, w, root, false).images.Items) != 0 {
		t.Fatal("вид без выбора вернулся из описи")
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	reopenCast(t, w, root, true)
	ref.Files[0].Note = "Запасной вид"
	saveReference()
	reopenCast(t, w, root, true)
	card.Set("id", "visitor")
	saveCastDraft(t, w, root, doc)
	reopenCast(t, w, root, false)
	refuseCast(t, w, root, "«друг»")
	bindFriend(t, w, root, "visitor")
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	reopenCast(t, w, root, true)
	checkStoryApproval(t, w, root, true)
}

// TestCastApprovalChanges отличает правки карточки и связи от правок истории.
// Повторное утверждение изменившегося сюжета не утверждает за автора состав.
func TestCastApprovalChanges(t *testing.T) {
	root, previous := sampleProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(previous)}); err != nil {
		t.Fatal(err)
	}
	const line = "Встреча на набережной."
	saveOutline(t, w, root, line, "Друг встречает лодку.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	approve := func() {
		t.Helper()
		reopenCast(t, w, root, false)
		if err := w.approveCast(root); err != nil {
			t.Fatal(err)
		}
		reopenCast(t, w, root, true)
	}
	approve()
	bindFriend(t, w, root, "mira")
	approve()
	doc := cast.Read(root).Value
	dynvalue.GetPath(doc, "entities", "1").(*dynvalue.Object).Set("role", "Встречает гостей")
	saveCastDraft(t, w, root, doc)
	approve()
	edit := func(path string) {
		t.Helper()
		scenes := revisionScenes(t, path)
		revisionShot(scenes, "M01").Set("action", "Лодка подходит к берегу.")
		saveStoryDraft(t, w, path, scenes)
	}
	edit(root)
	reopenCast(t, w, root, true)
	for _, change := range []func(){
		func() { saveOutline(t, w, root, line, "Друг выходит на причал.") },
		func() { edit(previous) },
	} {
		change()
		refuseCast(t, w, root, "утвердите актуальный сюжет")
		if err := w.approveStory(root); err != nil {
			t.Fatal(err)
		}
		approve()
	}
}
