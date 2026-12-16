package scenarioworkflow

import (
	"slices"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenario"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
)

// TestStoryPending сохраняет первый набросок до создания сценария и кастинга.
func TestStoryPending(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	snapshot := captureStory(t, w, root)
	outline := agentCutObject("summary", "Встреча.\r\nОтъезд.", "episodes", stringArray(nil), "questions", stringArray(nil))
	doc, err := scenario.WithOutline(nil, "  Последний трамвай  ", outline, 24)
	if err != nil {
		t.Fatal(err)
	}
	checkEarlyPending(t, snapshot, "story", Documents{Scenes: doc}, "pass", "logline", "outline")
}

// TestCastPending готовит предложение по утверждённому сюжету с первым
// референсом. Карточка и привязка существуют только в предложении.
func TestCastPending(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saveOutline(t, w, root, "Встреча", "Друг выходит из трамвая.")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
	if _, err := saver.SaveSources(t.Context(), root, sourceedit.Input{References: []sourceedit.ReferenceInput{guestReference(t)}}, ""); err != nil {
		t.Fatal(err)
	}
	input := reopenCast(t, w, root, false)
	cards, err := cast.FromSources(agentCutObject("references", input.references), nil, cast.LoadDefaults())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := scenario.WithBindings(input.story.current.scenes, agentCutObject("друг", "guest"))
	if err != nil {
		t.Fatal(err)
	}
	checkEarlyPending(t, input.story, "cast", Documents{Scenes: doc, Cast: cards}, "pass", "cast", "bindings")
}

// checkEarlyPending проверяет хранилище до подключения заданий. Вместо ответа
// агента передаём документы, подготовленные владельцами сюжета и карточек.
func checkEarlyPending(t *testing.T, snapshot *storySnapshot, pass string, after Documents, fields ...string) {
	t.Helper()
	root := snapshot.current.project
	before := Documents{Scenes: snapshot.current.scenes, Treatment: scenario.TreatmentOf(snapshot.current.scenes)}
	after.Treatment = scenario.TreatmentOf(after.Scenes)
	files := workflowFiles(t, root)
	expected := snapshot.sourceHashes()
	expected.set("plan/scenes.json", snapshot.current.scenesDigest)
	state := readState(root)
	state.Set("pending", newPending("job-1", pass, nil, before, expected, nil, nil))
	saveAndRead := func() *dynvalue.Object {
		t.Helper()
		if err := writePending(root, state); err != nil {
			t.Fatal(err)
		}
		checkChanges(t, "запись", files, root, PendingPath)
		defer checkChanges(t, "повторное чтение", workflowFiles(t, root), root)
		reopened := readState(root)
		stored, proposal := pendingProposal(reopened)
		if proposal == nil || stored.Value("duration") != nil || !deepEqual(reopened, state) {
			t.Fatal("потеряно предложение, снимок или решение автора")
		}
		state = reopened
		return proposal
	}
	proposal := saveAndRead()
	if proposal.Value("status") != "running" || !deepEqual(proposal.Value("before"), before.object()) {
		t.Fatal("не сохранилась основа запроса")
	}
	proposal.Set("after", after.object())
	proposal.Set("status", "ready")
	proposal = saveAndRead()
	edition := pendingEdition(proposal)
	request, err := revisionFor([]proposalEdition{edition}, pass, edition.ID, "Уточни начало")
	if err != nil || edition.JobID != "job-1" || !slices.Equal(request.Previous.Keys(), fields) || !deepEqual(edition.After.object(), after.object()) {
		t.Fatal("не восстановлена редакция для доработки", err)
	}
}

// TestTimedPendingDuration проверяет на границе записи те же ограничения,
// что действуют до запуска в TestTimedPassesWithoutTiming.
func TestTimedPendingDuration(t *testing.T) {
	for _, pass := range []string{"treatment", "scenes", "revise", "bounds"} {
		for _, duration := range []*float64{nil, new(0.0), new(-1.0), new(30.0)} {
			stored := newPending("job", pass, nil, Documents{}, newHashes(), nil, duration)
			if err := checkPending(stored); (err == nil) != (duration != nil && *duration > 0) {
				t.Fatalf("%s, длительность %v: %v", pass, durationValue(duration), err)
			}
		}
	}
}

// TestEarlyPassesNotStarted отличает поддержку хранения от доступа к агенту.
func TestEarlyPassesNotStarted(t *testing.T) {
	root := sampleProject(t)
	w, agents := revisionRunner(t, root)
	before := workflowFiles(t, root)
	for _, pass := range []string{"story", "cast"} {
		if _, err := w.Start(StartInput{Project: root, Pass: pass}); err == nil || err.Error() != textWorkflowInvalidStart {
			t.Fatalf("%s: %v", pass, err)
		}
	}
	if agents.starts != 0 {
		t.Fatal("запущен агент")
	}
	checkChanges(t, "отказ запуска", before, root)
}
