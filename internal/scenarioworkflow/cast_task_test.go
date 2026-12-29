package scenarioworkflow

import (
	"os"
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

const castAnswer = `{"schemaVersion":1,"pass":"cast","cards":[{"id":"guest","role":"Встречающий","initial_state":{"position":"У вагона"}}],"bindings":{"A":{"друг":["guest"]}},"problems":[],"explanation":"Гость из первой части"}`

// TestCastTaskBeforeTiming проверяет выбранную ветку, оригиналы и появление
// первой карточки из описи только при утверждении.
func TestCastTaskBeforeTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	a, b := previousProject(t, "Зима", "Пальто"), sampleProject(t)
	first, second := treeDigest(t, a), treeDigest(t, b)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(a), newPreviousFolder(b)}); err != nil {
		t.Fatal(err)
	}
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	if _, err := saver.SaveSources(t.Context(), root, sourceedit.Input{References: []sourceedit.ReferenceInput{guestReference(t)}}, ""); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, "У вокзала", "Друг выходит из вагона.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	run := func(id string) any {
		t.Helper()
		v, err := New(w.options).Start(StartInput{Project: root, Pass: "cast", RevisionID: id})
		if err != nil || v.Job == nil || v.Job.Status != "running" {
			t.Fatal(err, v.Job)
		}
		task := agents.inputs[len(agents.inputs)-1]
		if !strings.Contains(task.Prompt, "оставь пустой список") || !strings.Contains(task.Prompt, "Порядок кодов не задаёт приоритет") {
			t.Fatal("в задании отсутствуют правила неполного выбора")
		}
		data, err := dynvalue.Parse([]byte(task.Context))
		get := func(keys ...string) any { return dynvalue.GetPath(data, keys...) }
		if err != nil || task.Task != "ai-clip-scenario:cast" || !strings.Contains(task.Prompt, "previousNotes") || get("idea") != "  Встреча на остановке\n" || get("scenes", "story", "outline", "episodes", "0", "action") != "Друг выходит из вагона." || get("previousParts", "0", "cast", "entities", "0", "appearance") != "Пальто" || get("references", "0", "id") != "guest" || len(task.Images) != 0 || get("castImages", "0", "attachment") != dynvalue.Undefined || get("cast", "entities", "1") != dynvalue.Undefined {
			t.Fatal(err, len(task.Images), get("references", "0", "id"), get("castImages", "0", "attachment"))
		}

		return data
	}
	run("")
	one := completeProposal(t, w, root, castAnswer)
	const note = "  Дополни\nроль."
	if _, err := w.SaveRevisionDraft(root, one.ID, one.ID, note); err != nil {
		t.Fatal(err)
	}
	run(one.ID)
	agents.update(func(job *AgentJob) { job.Status = "cancelled" })
	v, err := New(w.options).View(root)
	if err != nil || v.CastStage.Message == "" || v.CastStage.Draft != note || v.Proposal.ID != one.ID {
		t.Fatal(err, v.CastStage)
	}
	run(one.ID)
	agents.update(func(job *AgentJob) {
		job.Status = "completed"
		job.ExitCode = new(int)
		job.Result = strings.Replace(castAnswer, `"role"`, `"images":[],"role"`, 1)
	})
	v, err = New(w.options).View(root)
	if err != nil || !strings.Contains(v.CastStage.Message, "images") || v.CastStage.Draft != note || v.Proposal.ID != one.ID {
		t.Fatal(err, v.CastStage)
	}
	run(one.ID)
	two := completeProposal(t, w, root, strings.Replace(castAnswer, "Встречающий", "Путник", 1))
	branch := func(from *Proposal, comment, role string) *Proposal {
		if _, err := w.SaveRevisionDraft(root, from.ID, two.ID, comment); err != nil {
			t.Fatal(err)
		}
		request := run(two.ID)
		if dynvalue.GetPath(request, "previous", "cast", "entities", "1", "role") != "Путник" || !deepEqual(dynvalue.Get(request, "previousNotes"), stringArray([]string{note})) || dynvalue.Get(request, "note") != comment || strings.Contains(dynvalue.Stringify(request), "Третья версия") {
			t.Fatal("чужая ветка")
		}
		return completeProposal(t, w, root, strings.Replace(castAnswer, "Встречающий", role, 1))
	}
	three := branch(two, "Измени", "Третья версия")
	four := branch(three, "Иначе", "Четвёртая версия")
	if _, err := w.SaveRevisionDraft(root, four.ID, two.ID, ""); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "до утверждения", files, root, PendingPath)
	if v, err := New(w.options).Apply(root, two.ID); err != nil || !v.CastStage.Approved {
		t.Fatal(err)
	}
	c := reopenCast(t, w, root, true)
	card := castEntities(c.cards)["guest"]
	if card == nil || card.Value("appearance") != "В пальто" || card.Value("role") != "Путник" || len(c.images.Items) != 1 || treeDigest(t, a) != first || treeDigest(t, b) != second {
		t.Fatal("потерян выбранный ответ или изменились материалы")
	}
	checkChanges(t, "после утверждения", files, root, PendingPath, StatePath, "plan/cast.json", "plan/scenes.json")
	checkStoryApproval(t, w, root, true, a, b)
}

// TestCastManualPreservesCards проверяет противоречие и ручную связь
// с новой карточкой при сохранении не участвующих в эпизоде героев.
func TestCastManualPreservesCards(t *testing.T) {
	root := sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	// Два вида в ручном порядке. Опись отдаёт их в обратном порядке.
	extra, err := os.ReadFile(filepath.Join(root, "source/heroes/lev.png"))
	if err != nil {
		t.Fatal(err)
	}
	previousSpare(t, root, extra)
	old := cast.Read(root).Value.(*dynvalue.Object)
	old.Set("custom", agentCutObject("flag", nil))
	hero := castEntities(old)["lev"]
	hero.Set("extra", stringArray([]string{"особенность"}))
	hero.Set("height", 1.77)
	first := dynvalue.GetPath(old, "entities", "1").(*dynvalue.Object)
	first.Set("images", stringArray([]string{previousSparePath, "heroes/mira.png"}))
	saveCastDraft(t, w, root, old)
	saveOutline(t, w, root, "Новый рейс", "Друг уходит.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	before := reopenCast(t, w, root, false).cards
	scenes := revisionScenes(t, root)
	files := workflowFiles(t, root)
	if _, err := w.Start(StartInput{Project: root, Pass: "cast"}); err != nil {
		t.Fatal(err)
	}
	answer := `{"schemaVersion":1,"pass":"cast","cards":[{"id":"visitor","name":"Посетитель","kind":"character","role":"Друг"}],"bindings":{"A":{"друг":["visitor"]}},"problems":["В M01 остался исключённый герой."],"explanation":"Новый участник"}`
	one := completeProposal(t, w, root, answer)
	if len(one.Warnings) != 1 || one.Explanation != "Новый участник" {
		t.Fatal(one.Warnings, one.Explanation)
	}
	after, _ := dynvalue.Parse(one.After)
	cards := dynvalue.Get(after, "cast")
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	edit := CastEdit{Project: root, ID: one.ID, Bindings: dynvalue.Raw(friendBindings("visitor"))}
	approve := func() error {
		impact, err := saver.CastSaveImpact(root, cards)
		if err != nil {
			return err
		}
		edit.Cast = dynvalue.Raw(cards)
		edit.ProductionVersion = impact.ProductionVersion
		_, err = w.ApproveCast(edit)
		return err
	}
	keep := castEntities(cards)["lev"]
	keep.Delete("extra")
	if err := approve(); err == nil {
		t.Fatal("удалено авторское поле")
	}
	checkChanges(t, "после ошибки", files, root, PendingPath)
	keep.Set("extra", hero.Value("extra"))
	castEntities(cards)["visitor"].Set("role", "Проводник")
	if err := approve(); err != nil {
		t.Fatal(err)
	}
	saved := reopenCast(t, w, root, true).cards
	if !deepEqual(dynvalue.Get(saved, "custom"), dynvalue.Get(before, "custom")) || castEntities(saved)["visitor"].Value("role") != "Проводник" {
		t.Fatal("утрачены правки")
	}
	for id, card := range castEntities(before) {
		if !deepEqual(card, castEntities(saved)[id]) {
			t.Fatal("подмена", id)
		}
	}
	expected, err := scenario.WithBindings(scenes, friendBindings("visitor"))
	if err != nil || !deepEqual(expected, revisionScenes(t, root)) {
		t.Fatal("изменена постановка")
	}
	checkChanges(t, "после правки", files, root, PendingPath, StatePath, "plan/cast.json", "plan/scenes.json")
	checkStoryApproval(t, w, root, true)
}

// TestCastAgentScope проверяет отказ на границе ответа реального прохода.
// Автор может привязать существующего героя сам даже после отклонения ответа.
func TestCastAgentScope(t *testing.T) {
	root := sampleProject(t)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	saveOutline(t, w, root, "Рейс", "Друг ждёт.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	for _, patch := range []string{`"images":[]`, `"name":"Другая личность"`, `"kind":"location"`, `"height":2`, `"appearance":"Подмена"`, `"initial_state":{"fake_key":"свойство"}`} {
		if _, err := w.Start(StartInput{Project: root, Pass: "cast"}); err != nil {
			t.Fatal(err)
		}
		agents.update(func(job *AgentJob) {
			job.Status = "completed"
			job.ExitCode = new(int)
			job.Result = `{"schemaVersion":1,"pass":"cast","cards":[{"id":"lev",` + patch + `}],"bindings":{"A":{"друг":["lev"]}},"problems":[],"explanation":""}`
		})
		if got := pollProposal(t, w, root, "invalid"); got.Message == "" {
			t.Fatal(patch)
		}
	}
	if _, err := w.Start(StartInput{Project: root, Pass: "cast"}); err != nil {
		t.Fatal(err)
	}
	got := completeProposal(t, w, root, `{"schemaVersion":1,"pass":"cast","cards":[],"bindings":{},"problems":["Неясно, кто встречает."],"explanation":""}`)
	if _, err := w.Apply(root, got.ID); err == nil || !strings.Contains(err.Error(), "друг") {
		t.Fatal("неполный состав", err)
	}
	checkChanges(t, "отказы", files, root, PendingPath)
	v, err := w.Discard(root, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw := v.CastStage.Current
	cards, _ := dynvalue.Parse(raw)
	impact, err := (scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}).CastSaveImpact(root, cards)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApproveCast(CastEdit{Project: root, Cast: raw, Bindings: dynvalue.Raw(friendBindings("lev")), ProductionVersion: impact.ProductionVersion}); err != nil {
		t.Fatal(err)
	}
	reopenCast(t, w, root, true)
}
