package scenarioworkflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
)

// checkStaleEdition проверяет все три границы после правки. Менеджер
// не должен получить повторный запрос, даже если исходный ответ успешен.
func checkStaleEdition(t *testing.T, w *Workflow, root string, p *Proposal, reason string) {
	t.Helper()
	const note = "  Дополни.\r\nСохрани финал."
	if err := w.saveRevisionDraft(root, p.ID, p.ID, note); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	agents := w.options.Agents.(*fakeAgents)
	starts := agents.starts
	for range 2 {
		got := pollProposal(t, w, root, "ready")
		if !got.Stale || !strings.Contains(got.Message, reason) || got.ID != p.ID || !slices.Equal(got.After, p.After) {
			t.Fatalf("ожидалась причина %q, получено %q", reason, got.Message)
		}
	}
	if err := New(w.options).startRevision(root, p.ID, revisionTask); err == nil || !strings.Contains(err.Error(), reason) || agents.starts != starts {
		t.Fatal("отправка", err)
	}
	if _, err := New(w.options).Apply(root, p.ID); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatal("применение", err)
	}
	if dynvalue.GetPath(readState(root), "pending", "draft") != note {
		t.Fatal("исчезло замечание")
	}
	checkChanges(t, "устаревшая редакция", files, root)
}

// TestStorySourceChangeRejectsPending сохраняет правку до получения ответа.
// Материалы в сравнении относятся к исходному запросу.
func TestStorySourceChangeRejectsPending(t *testing.T) {
	for _, tc := range []struct{ name, reason string }{
		{"idea", "идея"}, {"lyrics", "текст песни"}, {"order", "порядок"}, {"missing", "№2"}, {"previous", "материалы предыдущего клипа №2"}, {"current", "сценарий текущего"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
			root := earlyStoryProject(t)
			saveStorySources(t, root)
			a, b := sampleProject(t), sampleProject(t)
			if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(a), newPreviousFolder(b)}); err != nil {
				t.Fatal(err)
			}
			initial := captureStory(t, w, root, a, b)
			registerAttempt(t, w, root, "story")
			running := pollProposal(t, w, root, "running")
			if running.Stale {
				t.Fatal("снимок устарел без правки")
			}
			switch tc.name {
			case "idea", "lyrics":
				text := &sourceedit.TextInput{Text: new("Новая строка")}
				input := sourceedit.Input{Idea: text}
				if tc.name == "lyrics" {
					input = sourceedit.Input{Lyrics: text}
				}
				saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(w.options.LocalDir)}
				if _, err := saver.SaveSources(t.Context(), root, input, ""); err != nil {
					t.Fatal(err)
				}
			case "order":
				rows := initial.current.folders
				slices.Reverse(rows)
				if err := w.savePreviousFolders(root, rows); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Rename(b, b+"-перенос"); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Rename(b+"-перенос", b); err != nil {
						t.Error(err)
					}
				})
			case "previous":
				changePreviousShot(t, w, b)
			case "current":
				saveOutline(t, w, root, "Свой вариант", "Вагон останавливается.")
			}
			got := completeProposal(t, w, root, storyResult("Первый рейс"))
			if !slices.Equal(got.Before, running.Before) || !strings.Contains(string(got.After), "Первый рейс") {
				t.Fatal("подменена основа ответа")
			}
			checkStaleEdition(t, w, root, got, tc.reason)
		})
	}
}

func changePreviousShot(t *testing.T, w *Workflow, root string) {
	t.Helper()
	doc := revisionScenes(t, root)
	revisionShot(doc, "M01").Set("action", "В окне появляется свет.")
	saveStoryDraft(t, w, root, doc)
}

// TestRevisionBeforeStart меняет предыдущий клип во время подготовки
// материалов задания. Проверка BeforeStart должна остановить регистрацию.
func TestRevisionBeforeStart(t *testing.T) {
	root, part := sampleProject(t), sampleProject(t)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(part)}); err != nil {
		t.Fatal(err)
	}
	registerAttempt(t, w, root, "story")
	first := completeProposal(t, w, root, storyResult("Утро"))
	if err := w.saveRevisionDraft(root, first.ID, first.ID, "Туман"); err != nil {
		t.Fatal(err)
	}
	err := w.startRevision(root, first.ID, func(r revisionInput) (AgentStartInput, error) {
		changePreviousShot(t, w, part)
		return revisionTask(r)
	})
	if err == nil || !strings.Contains(err.Error(), "№1") || len(agents.jobs) != 1 {
		t.Fatal("зарегистрирована устаревшая попытка", err)
	}
	stored, selected := pendingProposal(readState(root))
	if stored.Value("draft") != "Туман" || selected.Value("id") != first.ID {
		t.Fatal("потерян черновик")
	}
}

// TestCastRevisionBeforeTiming проходит первое предложение и повтор до разметки.
// Явное создание карточек из исходников меняет основу неприменённого ответа.
func TestCastRevisionBeforeTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saveOutline(t, w, root, "Рейс", "Друг садится в вагон.")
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
	answer := func() string {
		return dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "pass", "cast", "cast", cards, "bindings", agentCutObject("друг", "guest")))
	}
	files := workflowFiles(t, root)
	registerAttempt(t, w, root, "cast")
	first := completeProposal(t, w, root, answer())
	if err := w.saveRevisionDraft(root, first.ID, first.ID, "Уточни одежду"); err != nil {
		t.Fatal(err)
	}
	if err := w.startRevision(root, first.ID, revisionTask); err != nil {
		t.Fatal(err)
	}
	dynvalue.GetPath(cards, "entities", "1").(*dynvalue.Object).Set("appearance", "В светлом пальто")
	second := completeProposal(t, w, root, answer())
	if second.Stale || second.ID == first.ID || !strings.Contains(string(second.After), "светлом пальто") {
		t.Fatal("не получен новый состав", second.Message)
	}
	checkChanges(t, "ожидание кастинга", files, root, PendingPath)
	if _, err := cast.Init(root); err != nil {
		t.Fatal(err)
	}
	checkStaleEdition(t, w, root, second, "кастинг")
}

// waitingScenes готовит планы по отдельным утверждениям сюжета и состава.
func waitingScenes(t *testing.T) (*Workflow, string, string, string) {
	t.Helper()
	root, part := sampleProject(t), sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(part)}); err != nil {
		t.Fatal(err)
	}
	saveOutline(t, w, root, revisionScenes(t, root).Value("logline").(string), "Друг входит.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	if err := w.approveCast(root); err != nil {
		t.Fatal(err)
	}
	plans := reopenScenes(t, w, root, "")
	registerAttempt(t, w, root, "scenes")
	answer := agentCutAnswer(t, plans.documents, 30, 2)
	return w, root, part, dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "pass", "scenes", "scenes", answer))
}

// TestScenesMissingImage моделирует перенос проекта без одного из файлов
// между завершением задания и первым открытием результата.
func TestScenesMissingImage(t *testing.T) {
	w, root, _, answer := waitingScenes(t)
	const path = "source/heroes/lev.png"
	if err := os.Rename(filepath.Join(root, path), filepath.Join(root, "перенесено.png")); err != nil {
		t.Fatal(err)
	}
	p := completeProposal(t, w, root, answer)
	if slices.Equal(p.Before, p.After) {
		t.Fatal("нет результата для сравнения")
	}
	checkStaleEdition(t, w, root, p, path)
	if err := os.Rename(filepath.Join(root, "перенесено.png"), filepath.Join(root, path)); err != nil {
		t.Fatal(err)
	}
	if got := pollProposal(t, w, root, "ready"); got.Stale || got.Message != "" {
		t.Fatal("не восстановлена актуальность", got.Message)
	}
	if view, err := w.Apply(root, p.ID); err != nil || view.Proposal == nil || view.Proposal.Status != "applied" {
		t.Fatal("не применены планы после возврата файла", err)
	}
}

// TestScenesSourceChangeBeforePublication проверяет правку предыдущего
// проекта, пока приложение проверяет копию постановки перед публикацией.
func TestScenesSourceChangeBeforePublication(t *testing.T) {
	w, root, part, answer := waitingScenes(t)
	p := completeProposal(t, w, root, answer)
	if p.Stale {
		t.Fatal(p.Message)
	}
	files := workflowFiles(t, root)
	old := beforePublish
	defer func() { beforePublish = old }()
	beforePublish = func(string) error {
		changePreviousShot(t, w, part)
		return nil
	}
	if _, err := w.Apply(root, p.ID); err == nil || !strings.Contains(err.Error(), "№1") {
		t.Fatal("не замечена правка при публикации", err)
	}
	checkChanges(t, "отказ публикации", files, root)
	checkStaleEdition(t, w, root, p, "№1")
}

// TestScenesProposalStorySource проверяет полный ответ действующего
// прохода. В основе задания нет списка папок, агент может его пропустить.
func TestScenesProposalStorySource(t *testing.T) {
	root, docs := agentCutDocuments(t, 30)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(sampleProject(t))}); err != nil {
		t.Fatal(err)
	}
	candidate := agentCutAnswer(t, docs, 30, 2)
	docs.Scenes = revisionScenes(t, root)
	parse := func() (Documents, error) {
		answer := dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "pass", "scenes", "scenes", candidate))
		return proposalDocuments(answer, "scenes", docs, nil, nil, 30, 30)
	}
	after, err := parse()
	if err != nil || !deepEqual(dynvalue.Get(after.Scenes, "story"), dynvalue.Get(docs.Scenes, "story")) {
		t.Fatal("утрачен источник", err)
	}
	candidate.Set("story", agentCutObject("previousParts", stringArray(nil)))
	if _, err := parse(); err == nil {
		t.Fatal("подменён список предыдущих частей")
	}
}
