package scenarioworkflow

import (
	"slices"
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

// TestIncompleteCastReview проходит от неполного предложения до ручного
// решения по каждой карточке. Повторный запуск приложения читает ту же редакцию.
func TestIncompleteCastReview(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	if _, err := saver.SaveSources(t.Context(), root, sourceedit.Input{References: []sourceedit.ReferenceInput{guestReference(t)}}, ""); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, "У вокзала", "Друг выходит из вагона.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	before := workflowFiles(t, root)
	if _, err := w.Start(StartInput{Project: root, Pass: "cast"}); err != nil {
		t.Fatal(err)
	}
	const answer = `{"schemaVersion":1,"pass":"cast","cards":[{"id":"guest","role":"Спутник"},{"id":"bag","name":"Сумка","kind":"prop"}],"bindings":{"A":{"друг":[]}},"problems":["Проверить багаж"],"explanation":"После рейса"}`
	p := completeProposal(t, w, root, answer)
	w = New(w.options)
	v, err := w.View(root)
	if err != nil || v.Proposal == nil || v.Proposal.Explanation != "После рейса" || !slices.Equal(v.Proposal.Warnings, []string{"Проверить багаж"}) || len(v.CastStage.Versions) != 1 {
		t.Fatal("неполная редакция", err)
	}
	version := v.CastStage.Versions[0]
	cards, err := dynvalue.Parse(version.Cast)
	if err != nil {
		t.Fatal(err)
	}
	entities := castEntities(cards)
	if len(entities) != 3 || dynvalue.Get(entities["guest"], "appearance") != "В пальто" || len(arrayItems(entities["guest"].Value("images"))) != 1 || entities["bag"] == nil {
		t.Fatal("не показаны карточки или утрачен исходный референс")
	}
	if _, err := w.Apply(root, p.ID); err == nil {
		t.Fatal("применён неполный ответ")
	}
	edit := CastEdit{Project: root, ID: p.ID, Cast: version.Cast, Bindings: dynvalue.Raw(friendBindings("guest"))}
	if _, err := w.ApproveCast(edit); err == nil || !strings.Contains(err.Error(), "bag") {
		t.Fatal("не осталось вопроса по сумке", err)
	}
	list := dynvalue.Get(cards, "entities").(*dynvalue.Array)
	list.Items = slices.DeleteFunc(list.Items, func(item any) bool { return dynvalue.Get(item, "id") == "bag" })
	edit.Cast = dynvalue.Raw(cards)
	impact, err := (scenesave.Saver{Journal: saver.Journal}).CastSaveImpact(root, cards)
	if err != nil {
		t.Fatal(err)
	}
	edit.ProductionVersion = impact.ProductionVersion
	for _, rejected := range [][]string{nil, {"guest", "bag"}, {"world", "bag"}} {
		edit.Rejected = rejected
		if _, err := w.ApproveCast(edit); err == nil {
			t.Fatal("принята потеря карточки", rejected)
		}
		checkChanges(t, "отказ", before, root, PendingPath)
	}
	edit.Rejected = []string{"bag"}
	if _, err := w.ApproveCast(edit); err != nil {
		t.Fatal(err)
	}
	saved := reopenCast(t, w, root, true)
	if !deepEqual(cards, saved.cards) || agents.starts != 1 {
		t.Fatal("изменился состав или повторился запрос")
	}
	_, row := pendingProposal(readState(root))
	original, err := dynvalue.Parse(p.After)
	if err != nil || row == nil || !deepEqual(row.Value("after"), original) {
		t.Fatal("переписана редакция агента")
	}
	checkChanges(t, "утверждение", before, root, PendingPath, StatePath, "plan/cast.json", "plan/scenes.json")
}

// TestCastInvalidAddresses проверяет границу между пробелом и подменой
// адреса, в том числе неизвестный второй код рядом с существующим.
func TestCastInvalidAddresses(t *testing.T) {
	root := sampleProject(t)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	saveOutline(t, w, root, "Встреча", "Друг ждёт.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	for _, fields := range []string{
		``, `"bindings":{"друг":"lev"},`, `"bindings":{"B":{"друг":["lev"]}},`, `"bindings":{"A":{"лишний":["lev"]}},`,
		`"bindings":{"A":{"друг":["lev","unknown"]}},`, `"bindings":{"A":{"друг":["lev",null]}},`,
	} {
		if _, err := w.Start(StartInput{Project: root, Pass: "cast"}); err != nil {
			t.Fatal(err)
		}
		agents.update(func(job *AgentJob) {
			job.Status, job.ExitCode, job.Result = "completed", new(int), `{"schemaVersion":1,"pass":"cast","cards":[],`+fields+`"problems":[],"explanation":""}`
		})
		bad := pollProposal(t, w, root, "invalid")
		if _, err := w.Discard(root, bad.ID); err != nil {
			t.Fatal(err)
		}
		checkChanges(t, "повреждённая связь", files, root)
	}
}

// TestEpisodeAssignments сохраняет одинаковые строки с разным составом.
// Переименование в ответе агента рассматривается относительно проекта.
func TestEpisodeAssignments(t *testing.T) {
	root := sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	const outline = `{"summary":"Вечер","episodes":[{"id":"A","action":"Входят","music":"Куплет","needs":["дуэт","дуэт"]},{"id":"B","action":"Уходят","music":"Припев","needs":["дуэт"]}],"questions":[]}`
	story := StoryEdit{Project: root, Logline: "Концерт", Outline: []byte(outline)}
	if _, err := w.ApproveStory(story); err != nil {
		t.Fatal(err)
	}
	cards := cast.Read(root).Value
	impact, err := (scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}).CastSaveImpact(root, cards)
	if err != nil {
		t.Fatal(err)
	}
	edit := CastEdit{Project: root, Cast: dynvalue.Raw(cards), ProductionVersion: impact.ProductionVersion,
		Bindings: []byte(`{"A":{"дуэт":["mira","lev","mira"]},"B":{"дуэт":["lev"]}}`)}
	if _, err := w.ApproveCast(edit); err != nil {
		t.Fatal(err)
	}
	verify := func(want string, approved bool) {
		t.Helper()
		got := reopenCast(t, w, root, approved)
		wantLinks, err := dynvalue.Parse([]byte(want))
		if err != nil || !deepEqual(dynvalue.GetPath(got.story.current.scenes, "story", "bindings"), wantLinks) || !deepEqual(got.cards, cards) {
			t.Fatal("изменились назначения или карточки", err)
		}
	}
	verify(`{"A":{"дуэт":["lev","mira"]},"B":{"дуэт":["lev"]}}`, true)
	// Независимо от порядка записи списка результат утверждения тот же.
	doc := revisionScenes(t, root)
	dynvalue.GetPath(doc, "story", "bindings", "A").(*dynvalue.Object).Set("дуэт", stringArray([]string{"mira", "lev"}))
	saveStoryDraft(t, w, root, doc)
	reopenCast(t, w, root, true)
	dynvalue.GetPath(doc, "story", "bindings", "B").(*dynvalue.Object).Set("дуэт", stringArray([]string{"mira"}))
	saveStoryDraft(t, w, root, doc)
	reopenCast(t, w, root, false)
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Start(StartInput{Project: root, Pass: "story"}); err != nil {
		t.Fatal(err)
	}
	revised := strings.Replace(outline, `"дуэт","дуэт"`, `"гости"`, 1)
	p := completeProposal(t, w, root, `{"schemaVersion":1,"pass":"story","logline":"Концерт","outline":`+revised+`}`)
	story.ID, story.Outline = p.ID, []byte(revised)
	story.Renames = []scenario.NeedRename{{EpisodeID: "A", From: "дуэт", To: "гости"}}
	if _, err := w.ApproveStory(story); err != nil {
		t.Fatal(err)
	}
	verify(`{"A":{"гости":["mira","lev"]},"B":{"дуэт":["mira"]}}`, false)
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	story.ID, story.Outline, story.Renames = "", []byte(outline), nil
	if _, err := w.ApproveStory(story); err != nil {
		t.Fatal(err)
	}
	verify(`{"A":{},"B":{"дуэт":["mira"]}}`, false)
	refuseCast(t, w, root, "«дуэт»")
}
