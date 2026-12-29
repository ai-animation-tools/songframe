package scenarioworkflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/animaticfresh"
	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/lintregistry"
	"songframe/internal/productionworkflow"
	"songframe/internal/projectfs"
	"songframe/internal/referenceimage"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/sceneregistry"
	"songframe/internal/scenesave"
	"songframe/internal/sourceedit"
)

// earlyShotsProject оставляет от образца песню, разметку и словари.
// В описи ещё нет ни одного референса. У предмета нет даже начального состояния.
func earlyShotsProject(t *testing.T) (*Workflow, string) {
	t.Helper()
	root := sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	doc := revisionScenes(t, root)
	doc.Set("sequences", stringArray(nil))
	doc.Set("scenes", stringArray(nil))
	doc.Set("references", dynvalue.NewObject())
	writeRevisionScenes(t, root, doc)
	cards := cast.Read(root).Value
	entities := dynvalue.Get(cards, "entities").(*dynvalue.Array)
	entities.Items = entities.Items[:3]
	entities.Items[1] = agentCutObject("id", "bag", "kind", "prop", "name", "Чемодан", "short_name", "Чемодан", "role", "Багаж", "appearance", "Синий чемодан", "images", stringArray(nil), "initial_state", dynvalue.NewObject())
	entities.Items[2].(*dynvalue.Object).Set("images", stringArray(nil))
	manifest, err := readJSON(root, "source/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest.(*dynvalue.Object).Set("references", stringArray(nil))
	if err := projectfs.WriteJSON(filepath.Join(root, "source/manifest.json"), manifest); err != nil {
		t.Fatal(err)
	}
	if err := projectfs.WriteJSON(cast.Path(root), cards); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, "Ожидание", "Друг оставляет чемодан и говорит за дверью.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	return w, root
}

// earlyShotsReply заполняет только постановку по трём окнам реальной разметки.
// Проверяем разбор документа независимо от запуска задания.
func earlyShotsReply(base *dynvalue.Object) *dynvalue.Object {
	doc := dynvalue.DeepClone(base).(*dynvalue.Object)
	doc.Delete("story")
	doc.Set("visual_direction", "Мягкий свет.")
	shots := &dynvalue.Array{}
	for i, window := range arrayItems(doc.Value("sequences")) {
		row := window.(*dynvalue.Object)
		id := []string{"lev", "bag", ""}[i]
		action := []string{"Человек останавливается.", "Чемодан стоит у двери.", "В пустом коридоре слышен голос за дверью."}[i]
		ids := []string{}
		if id != "" {
			ids = append(ids, id)
		}
		row.Set("episodeIds", stringArray([]string{"A"}))
		row.Set("direction", action)
		row.Set("entities", stringArray(ids))
		row.Set("lipsync", false)
		changes := dynvalue.NewObject()
		if i == 2 {
			changes.Set("after", agentCutObject("lev", agentCutObject("position", "за дверью")))
		}
		shots.Items = append(shots.Items, agentCutObject("id", []string{"M01", "M02", "M03"}[i], "original", row.Value("title"), "sequence", row.Value("id"),
			"start_frame", row.Value("start").(float64)*30, "end_frame_exclusive", row.Value("end").(float64)*30,
			"camera", "Общий план", "action", action, "continuity", "Свет не меняется.", "references", stringArray(ids), "lipsync", false,
			"card", agentCutObject("primary_reference", id), "state_from", nil, "state_changes", changes))
	}
	doc.Set("scenes", shots)
	return agentCutObject("schemaVersion", 1.0, "pass", "scenes", "scenes", doc, "questions", stringArray(nil), "explanation", "Один план на каждое окно.")
}

// TestEarlyShots проходит от текстовой постановки до первого вида и смены
// основного изображения через те же сохранения, что у редакторов проекта.
func TestEarlyShots(t *testing.T) {
	w, root := earlyShotsProject(t)
	basis, err := w.readProposalBasis(root, "scenes")
	if err != nil {
		t.Fatal(err)
	}
	base, err := basis.plans.planScaffold(basis.story.current.lyrics)
	if err != nil {
		t.Fatal(err)
	}
	reply := earlyShotsReply(base)
	parse := func() (Documents, error) {
		return proposalDocuments(dynvalue.Stringify(reply), "scenes", basis.plans.documents, base, nil, 30, 30)
	}
	for _, id := range []string{"world", "unknown"} {
		second := revisionShot(reply.Value("scenes"), "M02")
		second.Set("references", stringArray([]string{id}))
		second.Set("card", agentCutObject("primary_reference", id))
		if _, err := parse(); err == nil || !strings.Contains(err.Error(), scenario.TextShotUnknownReference("M02", id)) {
			t.Fatalf("допущен участник %s", id)
		}
		second.Set("references", stringArray([]string{"bag"}))
		if problems, err := scenario.ValidateScenes(reply.Value("scenes"), basis.plans.documents.Cast, 30, 30.0); err != nil || !slices.Contains(problems, scenario.TextShotPrimaryReferenceMissing("M02")) {
			t.Fatalf("главный объект %s: %v %v", id, problems, err)
		}
		second.Set("card", agentCutObject("primary_reference", "bag"))
	}
	third := revisionShot(reply.Value("scenes"), "M03")
	third.Set("card", agentCutObject("primary_reference", "bag"))
	if _, err := parse(); err == nil {
		t.Fatal("назначен посторонний объект")
	}
	third.Set("card", agentCutObject("primary_reference", ""))
	third.Set("references", stringArray([]string{"—"}))
	if _, err := parse(); err != nil {
		t.Fatal("не принят прочерк", err)
	}
	third.Set("references", stringArray(nil))
	// Подготовка и применение ответа проходят через те же входы, что на странице.
	if view, err := w.View(root); err != nil || !view.CanStartScenes {
		t.Fatal("недоступно создание без изображений", err, view.Problems)
	}
	if _, err := w.Start(StartInput{Project: root, Pass: "scenes"}); err != nil {
		t.Fatal(err)
	}
	agents := w.options.Agents.(*fakeAgents)
	if agents.starts != 1 || len(agents.inputs[0].Images) != 0 {
		t.Fatal("ожидался один текстовый запрос")
	}
	ready := completeProposal(t, w, root, dynvalue.Stringify(reply))
	if view, err := New(w.options).Apply(root, ready.ID); err != nil || !view.TreatmentApproved || view.ScenesNeedReview {
		t.Fatal("применение после открытия", err, view.Problems)
	}
	draft := revisionScenes(t, root)
	// Изменение части требует явной сверки. Дальше проверяем оба решения.
	dynvalue.GetPath(draft, "sequences", "0").(*dynvalue.Object).Set("direction", "В коридоре ждут открытия двери.")
	revisionShot(draft, "M01").Set("camera", "Общий неподвижный план.")
	saveStoryDraft(t, w, root, draft)
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApproveScenes(root); err != nil {
		t.Fatal(err)
	}
	before := revisionScenes(t, root)
	original := earlyFingerprints(t, root, before, "")
	check := func(bag string, count int) {
		t.Helper()
		view, err := New(w.options).View(root)
		if err != nil || !view.TreatmentApproved || view.ScenesNeedReview || view.CastStage == nil || !view.CastStage.Approved || len(view.Problems) != 0 {
			t.Fatalf("утверждения: %v %v %v %v", view.TreatmentApproved, view.ScenesNeedReview, view.Problems, err)
		}
		if review, err := animaticfresh.ScenarioNeedsReview(root); review || err != nil {
			t.Fatal(review, err)
		}
		doc := revisionScenes(t, root)
		for _, key := range []string{"scenes", "story", "sequences"} {
			if !deepEqual(doc.Value(key), before.Value(key)) {
				t.Fatal(key)
			}
		}
		refs := doc.Value("references").(*dynvalue.Object)
		if bag == "" && refs.Len() != 0 || bag != "" && dynvalue.GetPath(refs, "bag", "path") != "source/"+bag {
			t.Fatal(dynvalue.Stringify(refs))
		}
		if earlyFingerprints(t, root, doc, bag) != original {
			t.Fatal("изменились отпечатки")
		}
		earlyFacts(t, w, root, count)
	}
	check("", 0)
	// Переименование кода равно удалению участника, даже если на него пока нет файла.
	invalid := cast.Read(root).Value
	castEntities(invalid)["bag"].Set("id", "case")
	tree := treeDigest(t, root)
	if _, err := scenesave.CastSaveImpact(root, invalid); err == nil || !strings.Contains(err.Error(), "M02") {
		t.Fatal(err)
	}
	if _, err := scenesave.SaveCastKeeping(root, invalid, nil); err == nil || !strings.Contains(err.Error(), "M02") || tree != treeDigest(t, root) {
		t.Fatal("потеря карточки", err)
	}

	b, err := w.readProposalBasis(root, "revise")
	if err != nil {
		t.Fatal(err)
	}
	pending := b.pending("edit")
	if err := w.checkBasis(root, pending); err != nil {
		t.Fatal(err)
	}
	oldCheck := checkHashes(b.plans.inputs)
	oldAdvice := adviceHashes(b.plans.inputs, &AdviceLooks{})
	sample := sampleProject(t)
	form := sourceedit.Input{Kinds: &sourceedit.DefaultKinds, References: []sourceedit.ReferenceInput{{ID: "bag", Kind: "prop", Name: "Чемодан", Files: []sourceedit.FileInput{{SourcePath: new(filepath.Join(sample, "source/heroes/mira.png"))}}}}}
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	save := func() error { _, err := saver.SaveSources(t.Context(), root, form, ""); return err }
	if err := save(); err != nil {
		t.Fatal(err)
	}
	check("props/bag.png", 1)
	fresh, err := readInputs(root)
	if err != nil || oldCheck.matches(checkHashes(fresh)) || oldAdvice.matches(adviceHashes(fresh, &AdviceLooks{})) {
		t.Fatal("не устарели зависимые результаты", err)
	}
	if err := w.checkBasis(root, pending); err == nil {
		t.Fatal("старое предложение можно применить")
	}
	form.References[0].Files = []sourceedit.FileInput{{ExistingPath: new("props/bag.png")}, {SourcePath: new(filepath.Join(sample, "source/heroes/lev.png"))}}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	check("props/bag.png", 2)
	cards := cast.Read(root).Value
	castEntities(cards)["bag"].Set("images", stringArray([]string{"props/bag-2.png"}))
	saveCastDraft(t, w, root, cards)
	check("props/bag-2.png", 1)
	form.References[0].Files = []sourceedit.FileInput{{ExistingPath: new("props/bag-2.png")}}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	check("props/bag-2.png", 1)
	form.References = nil
	unchanged := treeDigest(t, root)
	if err := save(); err == nil || treeDigest(t, root) != unchanged {
		t.Fatal("удалён используемый файл", err)
	}
	cards = cast.Read(root).Value
	hero := castEntities(cards)["lev"]
	role := hero.Value("role")
	hero.Set("role", "Пассажир")
	saveCastDraft(t, w, root, cards)
	if view, err := w.View(root); err != nil || view.CastStage.Approved || !view.ScenesNeedReview {
		t.Fatal("не замечена смена роли", err)
	}
	hero.Set("role", role)
	saveCastDraft(t, w, root, cards)
	check("props/bag-2.png", 1)
	originalCards := dynvalue.DeepClone(cards)
	hero.Value("initial_state").(*dynvalue.Object).Set("position", "у входа")
	impact, err := scenesave.CastSaveImpact(root, cards)
	if err != nil || len(impact.Shots) != 2 || impact.Shots[0].ID != "M01" || impact.Shots[1].ID != "M03" {
		t.Fatalf("начальное положение: %v %v", impact.Shots, err)
	}
	saveCastDraft(t, w, root, cards)
	if view, err := w.View(root); err != nil || view.CastStage.Approved || !view.ScenesNeedReview {
		t.Fatal("не замечено новое начальное состояние", err)
	}
	if got := earlyFingerprints(t, root, revisionScenes(t, root), "props/bag-2.png"); got == original {
		t.Fatal("правка положения не изменила постановку")
	}
	saveCastDraft(t, w, root, originalCards)
	check("props/bag-2.png", 1)
	if err := os.WriteFile(filepath.Join(root, "source/props/bag-2.png"), []byte("испорчен"), 0600); err != nil {
		t.Fatal(err)
	}
	if view, err := w.View(root); err != nil || len(view.Problems) == 0 || view.TreatmentApproved {
		t.Fatal("не обнаружена подмена", err)
	}
}

// earlyFingerprints сверяет обе реализации и фактический состав материалов производства.
func earlyFingerprints(t *testing.T, root string, doc any, bag string) string {
	t.Helper()
	registry, err := sceneregistry.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	context, err := sceneregistry.CastFor(root)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := sceneregistry.SceneFingerprints(registry, context)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := cast.InitialStates(cast.Read(root).Value)
	if err != nil {
		t.Fatal(err)
	}
	current, err := scenario.SceneFingerprints(doc, initial)
	if err != nil {
		t.Fatal(err)
	}
	states, err := scenario.ResolveStates(doc, initial)
	if err != nil || dynvalue.GetPath(states.Value("M03").(scenario.ResolvedState).After, "lev", "position") != "за дверью" {
		t.Fatal("потеряно изменение за кадром", err)
	}
	for _, sid := range []string{"M01", "M02", "M03"} {
		if current.Value(sid) != tools.Value(sid) {
			t.Fatal(sid)
		}
		c, err := productionworkflow.ReadContext(root, sid, "")
		if err != nil {
			t.Fatal(err)
		}
		want := map[string][]string{"M01": {"world", "lev"}, "M02": {"world", "bag"}, "M03": {"world"}}[sid]
		var got []string
		for _, card := range c.Cast.Items {
			got = append(got, optionalString(dynvalue.Get(card, "id")))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: карточки %v, нужны %v", sid, got, want)
		}
		if (c.References.Len() != 0) != (sid == "M02" && bag != "") {
			t.Fatalf("%s: неверный состав производства", sid)
		}
	}
	report, err := lintregistry.Lint(root)
	if err != nil || len(report.Errors) != 0 {
		t.Fatal(report, err)
	}

	return dynvalue.Stringify(current)
}

// earlyFacts сверяет таблицу и данные совета с постановкой независимо от доступных видов.
func earlyFacts(t *testing.T, w *Workflow, root string, count int) {
	t.Helper()
	table, err := w.EntityShots(root)
	if err != nil || len(table.Rows) != 2 {
		t.Fatal(table, err)
	}
	input, err := readInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	advice, _, err := adviceContext(input, AdviceLooks{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := dynvalue.Parse([]byte(advice))
	if err != nil {
		t.Fatal(err)
	}
	facts := arrayItems(dynvalue.Get(parsed, "facts"))
	for i, row := range table.Rows {
		want := []string{map[string]string{"lev": "M01", "bag": "M02"}[row.Entity]}
		if !slices.Equal(row.Shots, want) || len(row.CameraSides)+len(row.CloseShots) != 0 || row.Entity == "bag" && len(row.Images) != count {
			t.Fatal(row)
		}
		if dynvalue.Get(facts[i], "entity") != row.Entity || !slices.Equal(stringItems(dynvalue.Get(facts[i], "shots")), want) || len(arrayItems(dynvalue.Get(facts[i], "images"))) != len(row.Images) {
			t.Fatal("совет расходится с таблицей", row.Entity)
		}
	}
}

// TestFirstPortraitByID различает двух одноимённых героев. Подсказка
// исходников наследует авторский текст, ручная правка меняет только одну карточку.
func TestFirstPortraitByID(t *testing.T) {
	w, root := earlyShotsProject(t)
	cards := cast.Read(root).Value
	lev := castEntities(cards)["lev"]
	second := dynvalue.DeepClone(lev).(*dynvalue.Object)
	second.Set("id", "guest")
	second.Set("role", "Провожающий")
	second.Set("appearance", "Серая куртка")
	list := dynvalue.Get(cards, "entities").(*dynvalue.Array)
	list.Items = append(list.Items, second)
	saveCastDraft(t, w, root, cards)
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	ref := guestReference(t)
	ref.Name = lev.Value("name").(string)
	ref.Description = nil
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	save := func() {
		t.Helper()
		if _, err := saver.SaveSources(t.Context(), root, sourceedit.Input{References: []sourceedit.ReferenceInput{ref}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	save()
	current := castEntities(reopenCast(t, w, root, true).cards)
	if !deepEqual(current["lev"], lev) || current["guest"].Value("appearance") != "Серая куртка" || current["guest"].Value("role") != "Провожающий" || !slices.Equal(stringItems(current["guest"].Value("images")), []string{"heroes/guest.png"}) {
		t.Fatal("перепутаны карточки или потеряно описание")
	}
	ref.Files = []sourceedit.FileInput{{ExistingPath: new("heroes/guest.png")}}
	ref.Description = new("Серая куртка с нашивкой")
	save()
	if _, err := cast.Init(root); err != nil {
		t.Fatal(err)
	}
	current = castEntities(reopenCast(t, w, root, false).cards)
	if !deepEqual(current["lev"], lev) || current["guest"].Value("appearance") != *ref.Description || !deepEqual(current["guest"].Value("initial_state"), second.Value("initial_state")) {
		t.Fatal("дополнение затёрло правки")
	}
}

// TestFullApprovalFirstImage добавляет первый файл из формы исходников.
// Если одновременно поменялось описание, утверждение уже не относится к карточке.
func TestFullApprovalFirstImage(t *testing.T) {
	for _, description := range []*string{nil, new("Чёрный чемодан")} {
		w, root := earlyShotsProject(t)
		basis, err := w.readProposalBasis(root, "scenes")
		if err != nil {
			t.Fatal(err)
		}
		base, err := basis.plans.planScaffold(basis.story.current.lyrics)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Start(StartInput{Project: root, Pass: "scenes"}); err != nil {
			t.Fatal(err)
		}
		ready := completeProposal(t, w, root, dynvalue.Stringify(earlyShotsReply(base)))
		if _, err = w.Apply(root, ready.ID); err != nil {
			t.Fatal(err)
		}
		in, err := readInputs(root)
		if err != nil {
			t.Fatal(err)
		}
		state := readApprovals(root)
		state.Set("approval", in.materialHashes().object())
		state.Value("scenesApproval").(*dynvalue.Object).Set("hashes", in.materialHashes().object())
		if err := writeState(root, state); err != nil {
			t.Fatal(err)
		}
		form := sourceedit.Input{Kinds: &sourceedit.DefaultKinds, References: []sourceedit.ReferenceInput{{ID: "bag", Kind: "prop", Name: "Чемодан", Description: description, Files: []sourceedit.FileInput{{SourcePath: new(filepath.Join(sampleProject(t), "source/heroes/mira.png"))}}}}}
		saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir), ViewApprovals: ViewApprovalChanges}
		if _, err := saver.SaveSources(t.Context(), root, form, ""); err != nil {
			t.Fatal(err)
		}
		v, err := New(w.options).View(root)
		review := description != nil
		if err != nil || v.TreatmentApproved == review || v.ScenesNeedReview != review || v.CastStage == nil || v.CastStage.Approved == review {
			t.Fatal("добавление первого вида", review, err, v.Problems)
		}
	}
}
