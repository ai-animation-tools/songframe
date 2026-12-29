package scenarioworkflow

import (
	"maps"
	"slices"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/productionworkflow"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
)

// pairBindings задаёт роли текущего клипа независимо от распределения планов.
func pairBindings(friend string) *dynvalue.Object {
	links := friendBindings(friend)
	links.Set("B", agentCutObject("друзья", stringArray([]string{"lev", "mira"})))
	return links
}

// bindEpisodePair добавляет к сюжету saveOutline встречу обоих героев.
func bindEpisodePair(t *testing.T, w *Workflow, root string) {
	t.Helper()
	doc := revisionScenes(t, root)
	episodes := dynvalue.GetPath(doc, "story", "outline", "episodes").(*dynvalue.Array)
	episodes.Items = append(episodes.Items, agentCutObject("id", "B", "music", "Припев", "action", "Друзья отпускают фонарики.", "needs", stringArray([]string{"друзья"})))
	doc, err := scenario.WithBindings(doc, pairBindings("lev"))
	if err != nil {
		t.Fatal(err)
	}
	saveStoryDraft(t, w, root, doc)
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
}

// pairPlanAnswer оставляет общий план M02, затем показывает одного героя
// и пустое небо. Мира переходит на берег, пока камера смотрит вверх.
func pairPlanAnswer(t *testing.T, task AgentStartInput, template *dynvalue.Object) *dynvalue.Object {
	t.Helper()
	reply := planAnswer(t, task, template)
	doc := reply.Value("scenes")
	dynvalue.GetPath(doc, "sequences", "1").(*dynvalue.Object).Set("episodeIds", stringArray([]string{"B"}))
	solo := revisionShot(doc, "M03")
	solo.Set("references", stringArray([]string{"lev"}))
	solo.Set("card", agentCutObject("primary_reference", "lev"))
	solo.Set("action", "Лев поднимает руку.")
	solo.Set("state_changes", dynvalue.NewObject())
	empty := revisionShot(doc, "M04")
	empty.Set("references", stringArray(nil))
	empty.Set("card", agentCutObject("primary_reference", ""))
	empty.Set("camera", "Общий план неба")
	empty.Set("action", "По небу плывут облака.")
	empty.Set("lipsync", false)
	empty.Set("state_changes", agentCutObject("after", agentCutObject("mira", agentCutObject("position", "на берегу"))))
	return reply
}

// checkPairShots сверяет сохранённые факты, таблицу и материалы производства.
// Мир передаётся всегда, закадровая смена состояния относится к непрерывности.
func checkPairShots(t *testing.T, w *Workflow, root string) {
	t.Helper()
	table, err := w.EntityShots(root)
	if err != nil {
		t.Fatal(err)
	}
	for shot, visible := range map[string][]string{"M03": {"lev"}, "M04": {}} {
		var got []string
		for _, row := range table.Rows {
			if slices.Contains(row.Shots, shot) {
				got = append(got, row.Entity)
			}
		}
		if !slices.Equal(got, visible) {
			t.Fatal("таблица появлений", shot, got)
		}
		c, err := productionworkflow.ReadContext(root, shot, "")
		if err != nil {
			t.Fatal(err)
		}
		if shot == "M04" && dynvalue.GetPath(c.Scene, "state_changes", "after", "mira", "position") != "на берегу" {
			t.Fatal("потеряно изменение за кадром")
		}
		var cards []string
		for _, card := range c.Cast.Items {
			cards = append(cards, optionalString(dynvalue.Get(card, "id")))
		}
		if !slices.Equal(cards, append([]string{"world"}, visible...)) || !slices.Equal(c.References.Keys(), visible) {
			t.Fatal("материалы производства", shot, cards, c.References.Keys())
		}
	}
}

// TestBindingEditKeepsProduction проверяет изменение состава через ручное
// утверждение при двух принятых планах, рабочей попытке и свежем аниматике.
func TestBindingEditKeepsProduction(t *testing.T) {
	root := sampleProject(t)
	w, _ := revisionRunner(t, root)
	saveOutline(t, w, root, "Вечер на пристани", "Друг зажигает фонарь.")
	bindEpisodePair(t, w, root)
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApproveScenes(root); err != nil {
		t.Fatal(err)
	}
	freshViewsProject(t, root, false)
	fingerprints := func() *dynvalue.Object {
		t.Helper()
		initial, err := cast.InitialStates(cast.Read(root).Value)
		if err != nil {
			t.Fatal(err)
		}
		got, err := scenario.SceneFingerprints(revisionScenes(t, root), initial)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := fingerprints()
	states, err := production.ShotStates(root)
	if err != nil || !states["M01"].Accepted || !states["M02"].Accepted || !states["M03"].Produced || states["M03"].Accepted {
		t.Fatal("нет приёмок или попытки", states, err)
	}
	files := workflowFiles(t, root)
	decisions := readApprovals(root)
	view, err := w.View(root)
	if err != nil || !view.CastStage.Approved {
		t.Fatal("нет утверждённого состава", err)
	}
	cards, err := dynvalue.Parse(view.CastStage.Current)
	if err != nil {
		t.Fatal(err)
	}
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	impact, err := saver.CastSaveImpact(root, cards)
	if err != nil || len(impact.Shots) != 0 {
		t.Fatal("лишний выбор по производству", impact.Shots, err)
	}
	links := pairBindings("mira")
	_, err = w.ApproveCast(CastEdit{Project: root, Cast: view.CastStage.Current, Bindings: dynvalue.Raw(links), ProductionVersion: impact.ProductionVersion})
	if err != nil {
		t.Fatal(err)
	}
	view, err = New(w.options).View(root)
	if err != nil || !view.CastStage.Approved || !view.CastStage.StoryApproved || !view.TreatmentApproved || view.ScenesNeedReview ||
		!deepEqual(dynvalue.GetPath(revisionScenes(t, root), "story", "bindings"), links) {
		t.Fatal("после открытия потеряны назначения или утверждения", err)
	}
	after := readApprovals(root)
	for _, key := range []string{"storyApproval", "approval", "scenesApproval"} {
		if !decisions.Has(key) || !deepEqual(decisions.Value(key), after.Value(key)) {
			t.Fatal("изменилось утверждение", key)
		}
	}
	checkChanges(t, "смена встречающего", files, root, StatePath, "plan/scenes.json")
	requireFreshAnimatic(t, root)
	if current, err := production.ShotStates(root); err != nil || !maps.Equal(current, states) || !deepEqual(before, fingerprints()) {
		t.Fatal("изменились постановка или производство", current, err)
	}
	// M02 и его повтор M05 наследуют положение Миры из кастинга.
	// В M04 оно задано независимо в state_changes.before.
	castEntities(cards)["mira"].Value("initial_state").(*dynvalue.Object).Set("position", "в лодке")
	impact, err = saver.CastSaveImpact(root, cards)
	if err != nil || len(impact.Shots) != 2 || impact.Shots[0].ID != "M02" || !impact.Shots[0].Accepted || impact.Shots[1].ID != "M05" {
		t.Fatal("неверная оценка начального положения", impact.Shots, err)
	}
}
