package scenarioworkflow

import (
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/timing"
)

// planProject начинает с утверждённого сюжета и состава без единой числовой части.
// Песня образца даёт проверенные строки, у двух частей совпадает название.
func planProject(t *testing.T) (*Workflow, string, string, *dynvalue.Object) {
	t.Helper()
	root, part := sampleProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	template := revisionScenes(t, root)
	early := template.Clone()
	early.Set("sequences", stringArray(nil))
	early.Set("scenes", stringArray(nil))
	early.Set("extra", agentCutObject("author", nil))
	writeRevisionScenes(t, root, early)
	doc, err := readJSON(root, timing.TimingPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{"0", "2"} {
		s := dynvalue.GetPath(doc, "sections", index).(*dynvalue.Object)
		s.Set("name", "Припев")
		s.Set("origin", "manual")
	}
	if _, err := timing.SaveProject(root, doc); err != nil {
		t.Fatal(err)
	}
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(part)}); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, "Праздник у воды", "Друг зажигает фонарь.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	return w, root, part, template
}

// planAnswer использует постановку образца, но заполняет только поля,
// которыми управляет агент. Логлайн и дополнительные поля он не возвращает.
func planAnswer(t *testing.T, task AgentStartInput, template *dynvalue.Object) *dynvalue.Object {
	t.Helper()
	data, err := dynvalue.Parse([]byte(task.Context))
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.GetPath(data, "scenes", "sequences", "2", "occurrence") != 2.0 || len(task.Images) != 0 || !strings.Contains(task.Prompt, "castRequired") {
		t.Fatal("потерян повтор или приложены лишние изображения", len(task.Images), dynvalue.Stringify(dynvalue.GetPath(data, "scenes", "sequences")))
	}
	doc := dynvalue.Get(data, "scenes").(*dynvalue.Object)
	doc.Delete("story")
	doc.Delete("extra")
	doc.Set("visual_direction", template.Value("visual_direction"))
	doc.Set("scenes", dynvalue.DeepClone(template.Value("scenes")))
	ids := map[any]any{}
	for i, window := range arrayItems(doc.Value("sequences")) {
		row := window.(*dynvalue.Object)
		old := arrayItems(template.Value("sequences"))[i]
		ids[dynvalue.Get(old, "id")] = row.Value("id")
		row.Set("episodeIds", stringArray([]string{"A"}))
		for _, key := range []string{"direction", "entities", "lipsync"} {
			row.Set(key, dynvalue.Get(old, key))
		}
	}
	for _, shot := range arrayItems(doc.Value("scenes")) {
		shot.(*dynvalue.Object).Set("sequence", ids[dynvalue.Get(shot, "sequence")])
	}
	return agentCutObject("schemaVersion", 1.0, "pass", "scenes", "scenes", doc, "questions", stringArray([]string{"Повторить действие во втором припеве?"}), "explanation", "Во втором припеве показан результат.")
}

// TestScenesProposalPreservesStory проводит выбранную редакцию через публикацию,
// адресную правку, границы и проверку с неизменной предысторией.
func TestScenesProposalPreservesStory(t *testing.T) {
	w, root, part, template := planProject(t)
	// В обеих частях есть A, друг и обе карточки. В первой части встречает Мира.
	saveOutline(t, w, part, "Первые огни", "Друг встречает лодку.")
	bindFriend(t, w, part, "mira")
	bindEpisodePair(t, w, root)
	agents := w.options.Agents.(*fakeAgents)
	before := revisionScenes(t, root)
	past := treeDigest(t, part)
	view, err := w.Start(StartInput{Project: root, Pass: "scenes"})
	if err != nil || view.Proposal == nil || len(view.Problems) != 0 {
		t.Fatal(err, view.Problems)
	}
	reply := pairPlanAnswer(t, agents.inputs[0], template)
	partial := dynvalue.DeepClone(reply).(*dynvalue.Object)
	partial.Set("castRequired", "Нужен смотритель для финала.")
	parts := dynvalue.GetPath(partial, "scenes", "sequences").(*dynvalue.Array)
	parts.Items = parts.Items[:1]
	shots := dynvalue.GetPath(partial, "scenes", "scenes").(*dynvalue.Array)
	shots.Items = shots.Items[:1]
	first := completeProposal(t, w, root, dynvalue.Stringify(partial))
	if first.Plans == nil || first.Plans.CastRequired == "" || len(first.Warnings) == 0 {
		t.Fatal("нет причины возврата")
	}
	if _, err = w.Apply(root, first.ID); err == nil || !deepEqual(before, revisionScenes(t, root)) {
		t.Fatal("частичное применение")
	}
	const note = "Сохрани начало.\nОбойдись без смотрителя."
	if _, err = w.SaveRevisionDraft(root, first.ID, first.ID, note); err != nil {
		t.Fatal(err)
	}
	if _, err = New(w.options).Start(StartInput{Project: root, Pass: "scenes", RevisionID: first.ID}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agents.inputs[1].Context, "Нужен смотритель") {
		t.Fatal("нет выбранной версии")
	}

	second := completeProposal(t, w, root, dynvalue.Stringify(reply))
	if second.ID == first.ID || second.Plans.CastRequired != "" || len(second.ChangedIDs) == 0 {
		t.Fatal(second.Message)
	}
	if _, err = w.SaveRevisionDraft(root, second.ID, second.ID, "Новый ракурс"); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Start(StartInput{Project: root, Pass: "scenes", RevisionID: second.ID}); err != nil {
		t.Fatal(err)
	}
	dynvalue.GetPath(reply, "scenes", "scenes", "0").(*dynvalue.Object).Set("action", "Третий вариант")
	third := completeProposal(t, w, root, dynvalue.Stringify(reply))
	if len(third.Plans.Versions) != 3 || !strings.Contains(agents.inputs[2].Context, "Обойдись без смотрителя") {
		t.Fatal("нет ветки")
	}
	if _, err = w.SaveRevisionDraft(root, third.ID, second.ID, ""); err != nil {
		t.Fatal(err)
	}
	view, err = New(w.options).Apply(root, second.ID)
	if err != nil || !view.CanStartBounds || !view.CanRevise || view.ScenesNeedReview {
		t.Fatal(err, view.Problems)
	}
	after := revisionScenes(t, root)
	checkPairShots(t, w, root)
	if !view.CanStartScenes || !view.TreatmentApproved || view.CastStage == nil || !view.CastStage.Approved {
		t.Fatal("утверждения потеряны")
	}
	if !deepEqual(after.Value("story"), before.Value("story")) || !deepEqual(after.Value("extra"), before.Value("extra")) || dynvalue.GetPath(after, "scenes", "0", "action") == "Третий вариант" {
		t.Fatal("подмена документа")
	}
	neighbor := revisionShot(after, "M04")
	revised := finishRevision(t, w, agents, root, "M01", `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M01","action":"Гаснет фонарь."}]}`, nil)
	if _, err = w.Apply(root, revised.Proposal.ID); err != nil {
		t.Fatal(err, revised.Proposal.Message)
	}
	input, err := readInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Start(StartInput{Project: root, Pass: "bounds"}); err != nil {
		t.Fatal(err)
	}
	bounds := completeProposal(t, w, root, agentCutJSON(t, boundaryAnswer(t, input.documents, 30)))
	if _, err = w.Apply(root, bounds.ID); err != nil {
		t.Fatal(err)
	}
	final := revisionScenes(t, root)
	if !deepEqual(final.Value("story"), before.Value("story")) || !deepEqual(neighbor, revisionShot(final, "M04")) || treeDigest(t, part) != past {
		t.Fatal("повреждены сосед или история")
	}
	windows := arrayItems(final.Value("sequences"))
	for i, id := range []string{"A", "B", "A"} {
		if len(windows) != 3 || !deepEqual(dynvalue.Get(windows[i], "episodeIds"), stringArray([]string{id})) {
			t.Fatal("потеряно распределение эпизодов", id)
		}
	}
	if _, err = w.StartCheck(root); err != nil {
		t.Fatal(err)
	}
	for _, task := range agents.inputs {
		data := taskData(t, task)
		if task.Task == "ai-clip-scenario:bounds" {
			for _, key := range []string{"previousParts", "manifest", "cast", "treatment", "schemes", "idea"} {
				if dynvalue.Get(data, key) != dynvalue.Undefined {
					t.Fatal("лишнее в границах", key)
				}
			}
			if !deepEqual(dynvalue.GetPath(data, "scenes", "scenes", "0", "action"), "Гаснет фонарь.") {
				t.Fatal("потеряно действие плана")
			}
			continue
		}
		if task.Task == "ai-clip-scenario:scenes" && (!strings.Contains(task.Prompt, "Участие в эпизоде не требует появления в каждом плане.") ||
			!strings.Contains(task.Prompt, "Голос и закадровая смена состояния сами по себе не означают появления в кадре")) {
			t.Fatal("отсутствуют правила видимости")
		}
		if len(arrayItems(dynvalue.Get(data, "previousParts"))) != 1 || !strings.Contains(task.Prompt, storyConstraints) || !deepEqual(dynvalue.GetPath(data, "scenes", "story", "outline"), dynvalue.GetPath(before, "story", "outline")) ||
			!deepEqual(dynvalue.GetPath(data, "scenes", "story", "bindings"), pairBindings("lev")) ||
			!deepEqual(dynvalue.GetPath(data, "previousParts", "0", "scenes", "story", "bindings"), friendBindings("mira")) ||
			dynvalue.GetPath(data, "scenes", "story", "previousParts") != dynvalue.Undefined {
			t.Fatal(task.Task)
		}
	}
	agents.update(func(job *AgentJob) {
		job.Status, job.ExitCode, job.Result = "completed", new(int), `{"schemaVersion":1,"summary":"Итог.","issues":[]}`
	})
	check, err := w.CheckView(root)
	if err != nil || check.Status != CheckReady || check.Stale || treeDigest(t, part) != past {
		t.Fatal(check, err)
	}
	changePreviousShot(t, w, part)
	if check, err = w.CheckView(root); err != nil || !check.Stale {
		t.Fatal("не замечено изменение истории", err)
	}
}

// TestPlanAnswers проверяет ответы на реальное задание до записи. Ошибки
// генерации не должны менять ни сохранённую основу, ни область прав агента.
func TestPlanAnswers(t *testing.T) {
	w, root, _, template := planProject(t)
	bindEpisodePair(t, w, root)
	if _, err := w.Start(StartInput{Project: root, Pass: "scenes"}); err != nil {
		t.Fatal(err)
	}
	task := w.options.Agents.(*fakeAgents).inputs[0]
	reply := pairPlanAnswer(t, task, template)
	stored, row := pendingProposal(readState(root))
	before := documentsFrom(row.Value("before"))
	initial := dynvalue.Stringify(stored)
	for _, tc := range []struct {
		name, path, key string
		bad             any
	}{
		{"подмена сюжета", "", "story", nil}, {"чужое поле", "", "extra", true}, {"логлайн", "", "logline", "Подмена"},
		{"припев", "sequences.2", "occurrence", 1.0}, {"нет эпизода", "sequences.1", "episodeIds", stringArray([]string{"B", "C"})},
		{"не распределён B", "sequences.1", "episodeIds", stringArray([]string{"A"})},
		{"новый участник", "sequences.1", "entities", stringArray([]string{"guest"})},
		{"кадр", "scenes.0", "start_frame", 1.0}, {"часть", "scenes.1", "sequence", "part_01"},
		{"референс", "scenes.1", "references", stringArray([]string{"guest"})},
		{"состояние", "scenes.1", "state_from", "M99"}, {"повтор", "scenes.1", "derived_from", agentCutObject("shot", "M99")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := dynvalue.DeepClone(reply)
			field := dynvalue.Get(candidate, "scenes")
			if tc.path != "" {
				field = dynvalue.GetPath(field, strings.Split(tc.path, ".")...)
			}
			field.(*dynvalue.Object).Set(tc.key, tc.bad)
			if _, err := proposalDocuments(dynvalue.Stringify(candidate), "scenes", before, stored.Value("scaffold"), nil, 30, 30); err == nil {
				t.Fatal("ответ принят")
			}
		})
	}
	if dynvalue.Stringify(stored) != initial {
		t.Fatal("изменена основа")
	}
}

// TestPlanWindows проверяет отказы до запуска и восстановление пустой
// карты из подтверждённых строк, без записи в разметку.
func TestPlanWindows(t *testing.T) {
	w, root, _, _ := planProject(t)
	p := reopenScenes(t, w, root, "")
	sections := arrayItems(dynvalue.Get(p.timing, "sections"))
	first := sections[0].(*dynvalue.Object)
	first.Set("start", 1.0)
	if _, err := p.planScaffold(""); err == nil || !strings.Contains(err.Error(), "Начало, с") {
		t.Fatal(err)
	}
	first.Set("start", 0.0)
	sections[1].(*dynvalue.Object).Set("start", 0.001)
	if _, err := p.planScaffold(""); err == nil || !strings.Contains(err.Error(), "Конец, с") {
		t.Fatal(err)
	}
	p.timing.Set("sections", stringArray(nil))
	if base, err := p.planScaffold(p.cast.story.current.lyrics); err != nil || len(arrayItems(base.Value("sequences"))) == 0 {
		t.Fatal(err)
	}
}

// TestPlanWindowBeforeStart сохраняет ручную разметку с короткой паузой
// перед первой частью. Редактор допускает её, а для постановки нужен кадр 0.
func TestPlanWindowBeforeStart(t *testing.T) {
	w, root, _, _ := planProject(t)
	doc, err := readJSON(root, timing.TimingPath)
	if err != nil {
		t.Fatal(err)
	}
	first := dynvalue.GetPath(doc, "sections", "0").(*dynvalue.Object)
	for _, start := range []float64{1, 0} {
		first.Set("start", start)
		if _, err := timing.SaveProject(root, doc); err != nil {
			t.Fatal(err)
		}
		view, err := w.View(root)
		if err != nil || view.CanStartScenes != (start == 0) || strings.Contains(view.TimingProblem, "Начало, с") != (start != 0) {
			t.Fatal(view.TimingProblem, view.Problems, err)
		}
	}
}

// TestPlanRevisionBranch проходит остановку после возврата к раннему ответу.
// Новый экземпляр читает сохранённое предложение и историю заданий менеджера.
func TestPlanRevisionBranch(t *testing.T) {
	w, root, _, template := planProject(t)
	files := workflowFiles(t, root)
	agents := w.options.Agents.(*fakeAgents)
	start := func(id string) {
		t.Helper()
		view, err := New(w.options).Start(StartInput{Project: root, Pass: "scenes", RevisionID: id})
		if err != nil || !view.Busy || view.Job == nil || view.Job.Status != "running" {
			t.Fatal("запуск планов", err, view.Job)
		}
	}
	start("")
	answer := planAnswer(t, agents.inputs[0], template)
	finish := func(action string) *Proposal {
		t.Helper()
		dynvalue.GetPath(answer, "scenes", "scenes", "0").(*dynvalue.Object).Set("action", action)
		return completeProposal(t, w, root, dynvalue.Stringify(answer))
	}
	selectVersion := func(from, to *Proposal, note string) {
		t.Helper()
		if _, err := w.SaveRevisionDraft(root, from.ID, to.ID, note); err != nil {
			t.Fatal(err)
		}
	}
	first := finish("Горит фонарь.")
	const note = "Оставь фонарь.\nДобавь дождь."
	selectVersion(first, first, note)
	start(first.ID)
	second := finish("У фонаря идёт дождь.")
	selectVersion(second, second, "Замени дождь снегом.")
	start(second.ID)
	third := finish("Падает снег.")
	const branch = "  Сохрани дождь.\nДобавь ветер."
	selectVersion(third, second, branch)
	start(second.ID)
	agents.update(func(job *AgentJob) { job.Status = "cancelled" })
	view, err := New(w.options).View(root)
	if err != nil || view.Busy || view.Job == nil || view.Job.Status != "cancelled" || view.Proposal == nil || view.Proposal.Status != "ready" {
		t.Fatal("остановка", err, view.Job)
	}
	stopped := pollProposal(t, w, root, "ready")
	if stopped.ID != second.ID || stopped.Plans.Draft != branch || stopped.Plans.Message != textRevisionCancelled || len(stopped.Plans.Versions) != 3 {
		t.Fatal("после остановки потеряна редакция или замечание")
	}
	checkChanges(t, "остановка", files, root, PendingPath)
	start(second.ID)
	ctx := agents.inputs[len(agents.inputs)-1].Context
	data, err := dynvalue.Parse([]byte(ctx))
	if err != nil || dynvalue.Get(data, "note") != branch || !deepEqual(dynvalue.Get(data, "previousNotes"), stringArray([]string{note})) ||
		dynvalue.GetPath(data, "previous", "scenes", "0", "action") != "У фонаря идёт дождь." || strings.Contains(ctx, "Падает снег.") {
		t.Fatal("повтор получил чужую ветку", err)
	}
	fourth := finish("Дождь и ветер.")
	versions := fourth.Plans.Versions
	if len(versions) != 4 || versions[3].ParentID != second.ID || versions[2].ID != third.ID || versions[2].Note != "Замени дождь снегом." {
		t.Fatal("потеряна история")
	}
	selectVersion(fourth, third, "")
	checkChanges(t, "до применения", files, root, PendingPath)
	if _, err := New(w.options).Apply(root, third.ID); err != nil || dynvalue.GetPath(revisionScenes(t, root), "scenes", "0", "action") != "Падает снег." {
		t.Fatal("не применена третья редакция", err)
	}
}
