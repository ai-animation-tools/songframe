package scenarioworkflow

import (
	"slices"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/referenceimage"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/sourceedit"
)

// saveStoryDraft проводит черновик через обычную оценку и сохранение сценария.
func saveStoryDraft(t *testing.T, w *Workflow, root string, doc *dynvalue.Object) {
	t.Helper()
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	impact, err := saver.SaveImpact(root, doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveScenesKeeping(root, doc, nil, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
}

// saveOutline готовит результат ручной правки через владельца сюжета.
// Редактора в интерфейсе пока нет.
func saveOutline(t *testing.T, w *Workflow, root, logline, action string) {
	t.Helper()
	current, err := w.readStoryInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	episode := agentCutObject("id", "A", "music", "Куплет", "action", action, "needs", stringArray([]string{"друг"}))
	outline := agentCutObject("summary", "Вечерняя встреча", "episodes", &dynvalue.Array{Items: []any{episode}}, "questions", stringArray(nil))
	doc, err := scenario.WithOutline(current.scenes, logline, outline, scenario.ExpectedFPS(root, current.scenes))
	if err != nil {
		t.Fatal(err)
	}
	saveStoryDraft(t, w, root, doc)
}

// checkStoryApproval открывает проект с тем же профилем без сохранённого в памяти снимка.
func checkStoryApproval(t *testing.T, w *Workflow, root string, want bool, parts ...string) {
	t.Helper()
	defer checkChanges(t, "чтение утверждения", workflowFiles(t, root), root)
	snapshot := captureStory(t, New(w.options), root, parts...)
	if snapshot.approved(readState(root)) != want {
		t.Fatalf("ожидалась актуальность сюжета %t", want)
	}
}

// TestStoryApprovalBeforeTiming проверяет возвращение к утверждённому тексту
// и независимую правку каждого источника до разметки песни.
func TestStoryApprovalBeforeTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	checkStoryApproval(t, w, root, false)
	const line = "Друзья встречаются после долгой разлуки."
	const action = "Друзья идут навстречу друг другу."
	saveOutline(t, w, root, line, action)
	checkStoryApproval(t, w, root, false)
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	checkStoryApproval(t, w, root, true)
	saveOutline(t, w, root, line, "Друзья машут друг другу.")
	checkStoryApproval(t, w, root, false)
	saveOutline(t, w, root, line, action)
	checkStoryApproval(t, w, root, true)
	saveOutline(t, w, root, "Друзья мирятся.", action)
	checkStoryApproval(t, w, root, false)

	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	for _, input := range []sourceedit.Input{
		{Idea: &sourceedit.TextInput{Text: new("Встреча на набережной")}},
		{Lyrics: &sourceedit.TextInput{Text: new("[Куплет]\nГорят огни")}},
	} {
		if err := w.approveStory(root); err != nil {
			t.Fatal(err)
		}
		checkStoryApproval(t, w, root, true)
		if _, err := saver.SaveSources(t.Context(), root, input, ""); err != nil {
			t.Fatal(err)
		}
		checkStoryApproval(t, w, root, false)
	}
}

// TestStoryApprovalPrevious отличает порядок и материалы предыдущих
// частей от постановки текущей. Одного списка даже с логлайном мало.
func TestStoryApprovalPrevious(t *testing.T) {
	root, a, b := sampleProject(t), sampleProject(t), previousProject(t, "Зима", "Пальто")
	w, _ := revisionRunner(t, root)
	rows := []PreviousFolder{newPreviousFolder(a), newPreviousFolder(b)}
	if err := w.savePreviousFolders(root, rows); err != nil {
		t.Fatal(err)
	}
	before := workflowFiles(t, root)
	checkStoryApproval(t, w, root, false, a, b)
	if err := w.approveStory(root); err == nil {
		t.Fatal("утверждён список без сюжета")
	}
	checkChanges(t, "нет сюжета", before, root)
	saveOutline(t, w, root, revisionScenes(t, root).Value("logline").(string), "Зажигаются фонари.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	checkStoryApproval(t, w, root, true, a, b)
	// Связь с карточкой принадлежит кастингу, хотя записана рядом с outline.
	bindFriend(t, w, root, "lev")
	checkStoryApproval(t, w, root, true, a, b)
	slices.Reverse(rows)
	if err := w.savePreviousFolders(root, rows); err != nil {
		t.Fatal(err)
	}
	checkStoryApproval(t, w, root, false, b, a)
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, a} {
		doc := revisionScenes(t, path)
		revisionShot(doc, "M01").Set("action", "Лодка отходит от берега.")
		saveStoryDraft(t, w, path, doc)
		checkStoryApproval(t, w, root, path == root, b, a)
	}
}

// TestStoryApprovalTreatment проверяет оба утверждения при готовом ответе.
// Применение treatment меняет логлайн и требует сверить прежний сюжет.
func TestStoryApprovalTreatment(t *testing.T) {
	root := sampleProject(t)
	w, agents := revisionRunner(t, root)
	// Набор ключей берём из сохранённого утверждения того же образца без story.
	fixture, err := dynvalue.Parse(golden.ReadFile(t, "scenario-workflow", "scenes-window-changed/state.json"))
	if err != nil {
		t.Fatal(err)
	}
	pairKeys := hashesFrom(dynvalue.Get(fixture, "approval")).keys
	saveOutline(t, w, root, "Друзья готовят праздник.", "Зажигаются фонари.")
	bindFriend(t, w, root, "lev")
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApproveScenes(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Start(StartInput{Project: root, Pass: "treatment"}); err != nil {
		t.Fatal(err)
	}
	agents.update(func(job *AgentJob) {
		job.Status, job.ExitCode, job.Result = "completed", new(int), treatmentAnswer(t, root)
	})
	view, err := w.View(root)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
		t.Fatal(view.Proposal, err)
	}
	before := workflowFiles(t, root)
	story := dynvalue.Stringify(revisionScenes(t, root).Value("story"))
	record := readApprovals(root)
	if !slices.Equal(pairKeys, hashesFrom(record.Value("approval")).keys) || !record.Has("scenesApproval") {
		t.Fatal("изменились ключи пары или нет утверждения планов")
	}
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "утверждение сюжета", before, root, StatePath)
	checkStoryApproval(t, w, root, true)
	withStory := readApprovals(root)
	record.Set("storyApproval", withStory.Value("storyApproval"))
	if dynvalue.Stringify(record) != dynvalue.Stringify(withStory) {
		t.Fatal("изменились прежние утверждения")
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "утверждение кастинга", before, root, StatePath)
	reopenCast(t, w, root, true)
	withCast := readApprovals(root)
	record.Set("castApproval", withCast.Value("castApproval"))
	if dynvalue.Stringify(record) != dynvalue.Stringify(withCast) {
		t.Fatal("утверждение кастинга изменило прежние решения")
	}
	id := view.Proposal.ID
	view, err = New(w.options).View(root)
	if err != nil || !view.TreatmentApproved || view.ScenesNeedReview || view.Proposal == nil ||
		view.Proposal.ID != id || view.Proposal.Stale || view.Proposal.Status != "ready" {
		t.Fatal(view, err)
	}
	view, err = New(w.options).Apply(root, id)
	if err != nil || !view.CanStartScenes || view.Proposal == nil || view.Proposal.Status != "applied" {
		t.Fatal(view, err)
	}
	if dynvalue.Stringify(revisionScenes(t, root).Value("story")) != story {
		t.Fatal("применение частей изменило содержание сюжета")
	}
	applied := readApprovals(root)
	for _, key := range []string{"storyApproval", "castApproval"} {
		if dynvalue.Stringify(applied.Value(key)) != dynvalue.Stringify(record.Value(key)) {
			t.Fatalf("применение частей изменило %s", key)
		}
	}
	checkStoryApproval(t, w, root, false)
	reopenScenes(t, w, root, "утвердите актуальный сюжет")
}
