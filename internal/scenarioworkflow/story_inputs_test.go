package scenarioworkflow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/referenceimage"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
)

// saveStorySources повторяет первое сохранение исходников без установленного
// ffprobe. Заглушка трека нужна форме, его длительность остаётся неизвестной.
func saveStorySources(t *testing.T, root string) {
	t.Helper()
	track := filepath.Join(t.TempDir(), "Песня.mp3")
	if err := os.WriteFile(track, []byte("звуковая дорожка"), 0600); err != nil {
		t.Fatal(err)
	}
	lyrics, idea := "[Куплет]\r\nСлышен гул трамвая", "  Встреча на остановке"
	saver := referenceimage.SourceSaver{Journal: scenarioapply.NewStore(t.TempDir())}
	manifest, err := saver.SaveSources(t.Context(), root, sourceedit.Input{
		Track:  &sourceedit.PathInput{Path: track},
		Lyrics: &sourceedit.TextInput{Text: &lyrics},
		Idea:   &sourceedit.TextInput{Text: &idea},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dynvalue.Parse(manifest)
	if err != nil || dynvalue.GetPath(doc, "track", "duration_seconds") != nil {
		t.Fatal("ожидался трек без длительности", err)
	}
}

// TestTimedPassesWithoutTiming проверяет запрет до вычисления окон и запуска агента.
func TestTimedPassesWithoutTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	before := workflowFiles(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	view, err := w.View(root)
	if err != nil || !slices.Contains(view.Problems, textScenarioTimingRequired) ||
		view.CanStartTreatment || view.CanStartScenes || view.CanRevise || view.CanStartBounds || view.CanApproveCurrent {
		t.Fatalf("без разметки: %+v, %v", view, err)
	}
	for _, pass := range []string{"treatment", "scenes", "revise", "bounds"} {
		if _, err := w.Start(StartInput{Project: root, Pass: pass}); err == nil || err.Error() != textScenarioTimingRequired {
			t.Fatalf("%s: %v", pass, err)
		}
	}
	if agents.starts != 0 {
		t.Fatal("запущен агент")
	}
	checkChanges(t, "отказ до разметки", before, root)
}

// TestReopenTreatment читает готовые записи для одного образца независимо
// от кода записи. Автор может запросить новые части при уже утверждённой паре.
func TestReopenTreatment(t *testing.T) {
	root := sampleProject(t)
	for path, fixture := range map[string]string{
		statePath(root):   "scenes-window-changed/state.json",
		pendingPath(root): "start-busy/pending.json",
	} {
		if err := projectfs.WriteFile(path, golden.ReadFile(t, "scenario-workflow", fixture), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := workflowFiles(t, root)
	agents := &fakeAgents{jobs: []AgentJob{{Project: root, ID: "job-0", Status: "running"}}}
	options := Options{LocalDir: t.TempDir(), Agents: agents}
	w := New(options)
	if _, err := w.readStorySnapshot(root); err != nil {
		t.Fatal(err)
	}
	view, err := w.View(root)
	if err != nil || !view.TreatmentApproved || view.Proposal == nil || view.Proposal.Pass != "treatment" ||
		view.Proposal.Status != "running" || view.Proposal.Stale {
		t.Fatalf("открытие: %+v, %v", view.Proposal, err)
	}
	reopenScenes(t, w, root, "")
	checkChanges(t, "открытие", before, root)
	id := view.Proposal.ID
	agents.update(func(job *AgentJob) {
		job.Status, job.ExitCode, job.Result = "completed", new(int), treatmentAnswer(t, root)
	})
	view, err = New(options).View(root)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" || view.Proposal.ID != id || !view.CanStartScenes {
		t.Fatalf("ответ: %+v, %v", view.Proposal, err)
	}
	checkChanges(t, "получение ответа", before, root, PendingPath)
	// Второй экземпляр того же проекта позволяет проверить оба решения
	// по предложению, которое было начато до появления сюжета.
	copyRoot := t.TempDir()
	if err := os.CopyFS(copyRoot, os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
	discarded, err := New(options).Discard(copyRoot, id)
	if err != nil || discarded.Proposal != nil || !discarded.CanStartScenes || !discarded.TreatmentApproved {
		t.Fatal("отклонение", err, discarded.Problems)
	}
	checkChanges(t, "отклонение", before, copyRoot, PendingPath)
	view, err = New(options).Apply(root, id)
	if err != nil || view.Proposal == nil || view.Proposal.Status != "applied" || !view.CanStartScenes {
		t.Fatalf("применение: %+v, %v", view.Proposal, err)
	}
	reopenScenes(t, w, root, "")
}

// TestStoryPassWithoutTiming читает ту же сохранённую форму, что и
// TestTimedPassesWithoutTiming, до и после выбора предыдущего клипа.
func TestStoryPassWithoutTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	read := func() *storyInputs {
		t.Helper()
		before := workflowFiles(t, root)
		got, err := w.readStoryInputs(root)
		if err != nil {
			t.Fatal(err)
		}
		if got.idea != "  Встреча на остановке\n" || got.lyrics != "[Куплет]\nСлышен гул трамвая\n" {
			t.Fatal("тексты отличаются от сохранённых")
		}
		checkChanges(t, "входы сюжета", before, root)
		return got
	}
	if got := read(); got.scenes != nil || len(got.folders) != 0 {
		t.Fatal("появился отсутствующий сценарий или список")
	}
	folder := newPreviousFolder(previousProject(t, "Прибытие", "Пальто"))
	if err := w.savePreviousFolders(root, []PreviousFolder{folder}); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.scenes == nil || len(got.folders) != 1 || got.folders[0].Part.ID != folder.Part.ID || got.folders[0].Path != folder.Path {
		t.Fatal("потеряна сохранённая привязка", got.folders)
	}
}

// TestStorySavedTexts проверяет внешнюю замену каждого из текстов после
// сохранения. Подмена не должна попасть в сюжет под прежней записью описи.
func TestStorySavedTexts(t *testing.T) {
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	for _, path := range []string{"source/description.md", "source/text.md"} {
		root := earlyStoryProject(t)
		saveStorySources(t, root)
		if err := os.WriteFile(filepath.Join(root, path), []byte("Замена вне приложения"), 0600); err != nil {
			t.Fatal(err)
		}
		before := workflowFiles(t, root)
		if _, err := w.readStoryInputs(root); err == nil || err.Error() != textSourceFileChanged(path) {
			t.Fatalf("%s: ожидался отказ без записи, получено %v", path, err)
		}
		checkChanges(t, path, before, root)
	}
}

// TestStoryUnusedImage моделирует перенос без запасного вида из описи.
// Для постановки сохранена проверка всех зарегистрированных файлов.
func TestStoryUnusedImage(t *testing.T) {
	root := sampleProject(t)
	other, err := os.ReadFile(filepath.Join(root, "source/heroes/lev.png"))
	if err != nil {
		t.Fatal(err)
	}
	previousSpare(t, root, other)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if view, err := w.ApproveCurrent(root); err != nil || !view.CanStartScenes {
		t.Fatalf("планы недоступны до переноса: %+v, %v", view.Problems, err)
	}
	const missing = "source/" + previousSparePath
	if err := os.Remove(filepath.Join(root, missing)); err != nil {
		t.Fatal(err)
	}
	before := workflowFiles(t, root)
	if _, err := w.readStoryInputs(root); err != nil {
		t.Fatal(err)
	}
	view, err := w.View(root)
	if err != nil || view.CanStartScenes || !slices.Contains(view.Problems, textSourceImageChanged(missing)) {
		t.Fatalf("пропавший вид: %+v, %v", view.Problems, err)
	}
	reopenScenes(t, w, root, textSourceImageChanged(missing))
	checkChanges(t, "пропавший вид", before, root)
}
