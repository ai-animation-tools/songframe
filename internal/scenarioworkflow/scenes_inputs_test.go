package scenarioworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
	"songframe/internal/timing"
)

// reopenScenes проверяет подготовку в новом Workflow без записи даже при отказе.
func reopenScenes(t *testing.T, w *Workflow, root, reason string) *scenesInputs {
	t.Helper()
	defer checkChanges(t, "готовность планов", workflowFiles(t, root), root)
	input, err := New(w.options).readScenesInputs(root)
	if reason != "" {
		if input != nil || err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("ожидался отказ по причине %q, получено %v", reason, err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	return input
}

// scenesSources берёт только исходники образца, без его постановки и утверждений.
func scenesSources(t *testing.T) (string, string) {
	t.Helper()
	root, sample := earlyStoryProject(t), sampleProject(t)
	if err := os.CopyFS(filepath.Join(root, "source"), os.DirFS(filepath.Join(sample, "source"))); err != nil {
		t.Fatal(err)
	}
	return root, sample
}

// TestScenesInputsUnknownDuration сохраняет ручные границы до получения
// длительности от проигрывателя в проекте без ffprobe. Конец строки
// не определяет конец трека.
func TestScenesInputsUnknownDuration(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	line := agentCutObject("id", 1.0, "source_line", 2.0, "start", 1.0, "end", 3.0, "verified", true)
	draft := agentCutObject("status", "Разметка вручную", "duration_decoded", nil, "lines", &dynvalue.Array{Items: []any{line}})
	saved, err := timing.SaveProject(root, draft)
	if err != nil || saved.Value("duration_decoded") != nil {
		t.Fatal(saved, err)
	}
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	reopenScenes(t, w, root, textScenarioTimingRequired)
}

// TestScenesInputsBeforeParts проходит от первого состава без разметки
// до подготовки планов без единой числовой части или схемы.
func TestScenesInputsBeforeParts(t *testing.T) {
	root, sample := scenesSources(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saveOutline(t, w, root, "Вечерняя прогулка.", "Друг зажигает фонарь.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if _, err := cast.Init(root); err != nil {
		t.Fatal(err)
	}
	bindFriend(t, w, root, "lev")
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	reopenScenes(t, w, root, textScenarioTimingRequired)

	// Редактор разрешает сохранять часть строк и подтверждать их по одной.
	doc, err := readJSON(sample, timing.TimingPath)
	if err != nil {
		t.Fatal(err)
	}
	save := func() {
		t.Helper()
		if _, err := timing.SaveProject(root, doc); err != nil {
			t.Fatal(err)
		}
	}
	lines := dynvalue.Get(doc, "lines").(*dynvalue.Array)
	all := lines.Items
	lines.Items = all[:1]
	save()
	reopenScenes(t, w, root, textTimingIncomplete)
	lines.Items = all
	first := all[0].(*dynvalue.Object)
	first.Set("verified", false)
	save()
	reopenScenes(t, w, root, textTimingUnverified)
	if view, err := w.View(root); err != nil || !strings.Contains(view.TimingProblem, textTimingUnverified) || view.CanStartScenes {
		t.Fatal("не показана причина возврата к разметке", view, err)
	}
	first.Set("verified", true)
	save()
	input := reopenScenes(t, w, root, "")
	if input.fps != 24 || input.duration == nil || *input.duration != 30 || input.cast == nil ||
		len(arrayItems(dynvalue.Get(input.documents.Scenes, "sequences"))) != 0 || input.pairValid {
		t.Fatal("ожидалась разметка на 30 секунд при 24 кадрах/с без готовых частей")
	}

	// Выбор изображений принадлежит карточкам. Даже при полной описи
	// автор может снять все отметки и утвердить смысловой состав.
	cards := cast.Read(root).Value
	for _, card := range arrayItems(dynvalue.Get(cards, "entities")) {
		card.(*dynvalue.Object).Set("images", stringArray(nil))
	}
	saveCastDraft(t, w, root, cards)
	reopenScenes(t, w, root, "утвердите актуальный кастинг")
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	reopenScenes(t, w, root, "добавьте изображение")
	if view, err := w.View(root); err != nil || view.CastStage == nil || !view.CastStage.Approved || !view.CastStage.StoryApproved || view.CanStartScenes {
		t.Fatal("утверждение состава и готовность материалов должны различаться", view, err)
	}
	castEntities(cards)["lev"].Set("images", stringArray([]string{"heroes/lev.png"}))
	saveCastDraft(t, w, root, cards)
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	if len(reopenScenes(t, w, root, "").cast.images.Items) != 1 {
		t.Fatal("достаточно одного выбранного вида")
	}
}

// TestScenesInputsApprovals отличает список папок от оформленного сюжета.
// При прежнем логлайне пара остаётся актуальной и могла бы скрыть правку эпизода.
func TestScenesInputsApprovals(t *testing.T) {
	root, previous := sampleProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	reopenScenes(t, w, root, "утвердите актуальные кастинг и части")
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(previous)}); err != nil {
		t.Fatal(err)
	}
	// В другом профиле привязок нет. Для утверждённой пары они не нужны.
	if input := reopenScenes(t, New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}}), root, ""); input.cast != nil {
		t.Fatal("список папок принят за оформленный сюжет")
	}
	line := revisionScenes(t, root).Value("logline").(string)
	saveOutline(t, w, root, line, "Друг зажигает фонарь.")
	bindFriend(t, w, root, "lev")
	approve := func(reason string) {
		t.Helper()
		view, err := New(w.options).View(root)
		if err != nil || view.CastStage == nil || view.CastStage.StoryApproved || view.CanStartScenes || !strings.Contains(view.CastStage.Problem, reason) {
			t.Fatal(reason, view.CastStage, err)
		}
		reopenScenes(t, w, root, "утвердите актуальный сюжет")
		if err := w.approveStory(root); err != nil {
			t.Fatal(err)
		}
		reopenScenes(t, w, root, "утвердите актуальный кастинг")
		if err := w.approveCast(root); err != nil {
			t.Fatal(err)
		}
		before := workflowFiles(t, previous)
		input := reopenScenes(t, w, root, "")
		if input.cast == nil || len(input.cast.story.previous) != 1 || input.fps != 30 {
			t.Fatal("потеряны материалы продолжения или частота проекта")
		}
		checkChanges(t, "предыдущий клип", before, previous)
	}
	approve("утвердите актуальный сюжет")
	saveOutline(t, w, root, line, "Друг гасит фонарь.")
	if view, err := w.View(root); err != nil || !view.TreatmentApproved {
		t.Fatal("для проверки требуется действующая пара", err)
	}
	approve("эпизоды")
	doc := revisionScenes(t, previous)
	revisionShot(doc, "M01").Set("action", "Лодка отходит от берега.")
	saveStoryDraft(t, w, previous, doc)
	approve("предыдущих клипов")
	// Форма отправляет весь список референсов даже при изменении одной идеи.
	form := sourceedit.Input{Idea: &sourceedit.TextInput{Text: new("Утро у реки")}}
	for _, item := range arrayItems(reopenScenes(t, w, root, "").cast.references) {
		ref := item.(*dynvalue.Object)
		row := sourceedit.ReferenceInput{ID: ref.Value("id").(string), Kind: ref.Value("kind").(string),
			Name: ref.Value("name").(string), ShortName: ref.Value("short_name").(string)}
		for _, file := range arrayItems(ref.Value("files")) {
			row.Files = append(row.Files, sourceedit.FileInput{ExistingPath: new(dynvalue.Get(file, "path").(string)), View: new(dynvalue.Get(file, "view").(string))})
		}
		form.References = append(form.References, row)
	}
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	if _, err := saver.SaveSources(t.Context(), root, form, ""); err != nil {
		t.Fatal(err)
	}
	approve("идея клипа")
}

// TestScenesInputsFirstTreatment проверяет переход к планам после применения
// первого предложения частей в проекте без сценария и без сюжетного раздела.
func TestScenesInputsFirstTreatment(t *testing.T) {
	root, sample := scenesSources(t)
	doc, err := readJSON(sample, timing.TimingPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := timing.SaveProject(root, doc); err != nil {
		t.Fatal(err)
	}
	agents := &fakeAgents{}
	options := Options{LocalDir: t.TempDir(), Agents: agents}
	view, err := New(options).Start(StartInput{Project: root, Pass: "treatment"})
	if err != nil || view.Proposal == nil {
		t.Fatal(view.Proposal, err)
	}
	id := view.Proposal.ID
	agents.update(func(job *AgentJob) {
		job.Status, job.ExitCode, job.Result = "completed", new(int), treatmentAnswer(t, sample)
	})
	view, err = New(options).View(root)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
		t.Fatal(view.Proposal, err)
	}
	w := New(options)
	reopenScenes(t, w, root, "утвердите актуальные кастинг и части")
	view, err = w.Apply(root, id)
	if err != nil || !view.CanStartScenes || !view.TreatmentApproved {
		t.Fatal(view.Problems, err)
	}
	input := reopenScenes(t, w, root, "")
	if input.cast != nil || dynvalue.Get(input.documents.Scenes, "story") != dynvalue.Undefined ||
		len(arrayItems(dynvalue.Get(input.documents.Scenes, "scenes"))) != 0 || !input.pairValid {
		t.Fatal("ожидались утверждённые кастинг и части без сюжета и планов")
	}
	// Сохранённая правка строки оставляет разметку пригодной, но меняет основу пары.
	dynvalue.GetPath(doc, "lines", "0").(*dynvalue.Object).Set("start", 8.1)
	if _, err := timing.SaveProject(root, doc); err != nil {
		t.Fatal(err)
	}
	reopenScenes(t, w, root, "утвердите актуальные кастинг и части")
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	reopenScenes(t, w, root, "")
	if _, err := New(options).Start(StartInput{Project: root, Pass: "scenes"}); err != nil {
		t.Fatal(err)
	}
}
