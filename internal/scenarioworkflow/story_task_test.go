package scenarioworkflow

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/status"
)

const nightStory = `{"schemaVersion":1,"pass":"story","logline":"Последний рейс","outline":{"summary":"Поезд уходит.","episodes":[{"id":"departure","music":"Куплет","action":"Гаснет свет.","needs":["Вокзал"]}],"questions":["В какой части вернулся смотритель?"]}}`

// TestStoryTaskWithoutTiming запускает обе попытки из редактора. После
// остановки и отказа в публикации тот же черновик доступен при открытии.
func TestStoryTaskWithoutTiming(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	a, b := previousProject(t, "Зима", "Пальто"), sampleProject(t)
	first, second := treeDigest(t, a), treeDigest(t, b)
	if err := w.savePreviousFolders(root, []PreviousFolder{newPreviousFolder(b), newPreviousFolder(a)}); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	input := StartInput{Project: root, Pass: "story"}
	run := func() {
		t.Helper()
		v, err := New(w.options).Start(input)
		if err != nil || v.Job == nil || v.Job.Status != "running" {
			t.Fatal(err, v.Job)
		}
		task := agents.inputs[len(agents.inputs)-1]
		data, err := dynvalue.Parse([]byte(task.Context))
		get := func(keys ...string) any { return dynvalue.GetPath(data, keys...) }
		if err != nil || get("idea") != "  Встреча на остановке\n" || get("lyrics") != "[Куплет]\nСлышен гул трамвая\n" ||
			get("previousParts", "1", "cast", "entities", "0", "appearance") != "Пальто" || get("previousParts", "0", "castImages", "0", "attachment") != 1.0 ||
			len(task.Images) != 4 || strings.Contains(task.Context, a) || strings.Contains(task.Context, b) ||
			task.Task != "ai-clip-scenario:story" || !strings.Contains(task.Prompt, "previousNotes") {
			t.Fatal(err, get("idea"), get("lyrics"), len(task.Images), get("previousParts", "1", "title"))
		}
		for _, path := range task.Images {
			if data, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(data, []byte{255, 216}) {
				t.Fatal("нет вложения", err)
			}
		}
		if input.RevisionID == "" && get("previous") != dynvalue.Undefined {
			t.Fatal("чужое предложение")
		}
		if input.RevisionID != "" && (get("previous", "logline") != "Последний рейс" || get("note") != " Ещё\nсвета ") {
			t.Fatal("потерян выбранный ответ")
		}
	}
	run()
	one := completeProposal(t, w, root, nightStory)
	if _, err := w.SaveRevisionDraft(root, one.ID, one.ID, " Ещё\nсвета "); err != nil {
		t.Fatal(err)
	}
	input.RevisionID = one.ID
	run()
	agents.update(func(job *AgentJob) { job.Status = "cancelled" })
	if got := pollProposal(t, w, root, "ready"); got.ID != one.ID || got.History.Message == "" || got.History.Draft != " Ещё\nсвета " {
		t.Fatal("отмена", got.History)
	}
	run()
	two := completeProposal(t, w, root, strings.Replace(nightStory, "Последний", "Утренний", 1))
	if len(two.History.Versions) != 2 || two.History.Versions[1].ParentID != one.ID {
		t.Fatal(two.History)
	}
	if _, err := w.SaveRevisionDraft(root, two.ID, one.ID, "ещё"); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "до применения", files, root, PendingPath)
	edit := StoryEdit{Project: root, ID: one.ID, Logline: "  ", Outline: one.History.Versions[0].Outline}
	if _, err := w.ApproveStory(edit); err == nil {
		t.Fatal("утверждён пустой логлайн")
	}
	if got := pollProposal(t, w, root, "ready"); got.History.Draft != "ещё" || got.ID != one.ID {
		t.Fatal(got.History)
	}
	edit.Logline = "Авторская версия"
	v, err := New(w.options).ApproveStory(edit)
	if err != nil || v.Proposal.Status != "applied" {
		t.Fatal(err)
	}
	checkStoryApproval(t, w, root, true, b, a)
	if revisionScenes(t, root).Value("logline") != edit.Logline || treeDigest(t, a) != first || treeDigest(t, b) != second {
		t.Fatal("нарушена область правки")
	}
	checkChanges(t, "после применения", files, root, PendingPath, StatePath, "plan/scenes.json")
}

// TestStoryOnlySavePreservesProduction проверяет сценарий с готовыми планами.
// При применении без правок публикуется именно выбранный ответ.
func TestStoryOnlySavePreservesProduction(t *testing.T) {
	root := sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	files := workflowFiles(t, root)
	original := revisionScenes(t, root)
	if _, err := w.Start(StartInput{Project: root, Pass: "story", FromScenario: true}); err != nil {
		t.Fatal(err)
	}
	ready := completeProposal(t, w, root, nightStory)
	if _, err := w.Apply(root, ready.ID); err != nil {
		t.Fatal(err)
	}
	checkChanges(t, "постановка", files, root, PendingPath, StatePath, "plan/scenes.json")
	checkStoryApproval(t, w, root, true)
	saved := revisionScenes(t, root)
	saved.Delete("story")
	saved.Set("logline", original.Value("logline"))
	if !bytes.Equal(scenario.Encode(saved), scenario.Encode(original)) {
		t.Fatal("изменилась постановка")
	}
}

// TestManualStory создаёт первую редакцию без агента и разметки.
func TestManualStory(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	value, _ := dynvalue.Parse([]byte(nightStory))
	if _, err := w.ApproveStory(StoryEdit{Project: root, Logline: "  Утро ", Outline: dynvalue.Raw(dynvalue.Get(value, "outline"))}); err != nil {
		t.Fatal(err)
	}
	checkStoryApproval(t, w, root, true)
	checkEarlyStatus(t, root)
	if agents.starts != 0 || revisionScenes(t, root).Value("logline") != "  Утро " {
		t.Fatal("подмена ручного ввода")
	}
}

// TestStoryRetryBranch проходит через публичный запуск после двух правок.
// При возврате к ранней версии в запрос не попадает соседняя ветка.
func TestStoryRetryBranch(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	files := workflowFiles(t, root)
	input := StartInput{Project: root, Pass: "story"}
	for _, answer := range []string{
		strings.Replace(nightStory, `"music":`, `"start":0,"music":`, 1),
		strings.Replace(nightStory, `"outline":`, `"cast":{},"outline":`, 1),
		`{"schemaVersion":1,"pass":"story","logline":"Рейс","outline":{"summary":"Поезд уходит.","episodes":[],"questions":[]}}`,
	} {
		if _, err := w.Start(input); err != nil {
			t.Fatal(err)
		}
		agents.update(func(job *AgentJob) { job.Status, job.Result, job.ExitCode = "completed", answer, new(int) })
		bad := pollProposal(t, w, root, "invalid")
		if _, err := w.Discard(root, bad.ID); err != nil {
			t.Fatal(err)
		}
		checkChanges(t, "недопустимый ответ", files, root)
	}
	if _, err := w.Start(input); err != nil {
		t.Fatal(err)
	}
	first := completeProposal(t, w, root, nightStory)
	revise := func(current, parent *Proposal, note, line string) *Proposal {
		t.Helper()
		if _, err := w.SaveRevisionDraft(root, current.ID, parent.ID, note); err != nil {
			t.Fatal(err)
		}
		input.RevisionID = parent.ID
		if _, err := New(w.options).Start(input); err != nil {
			t.Fatal(err)
		}
		return completeProposal(t, w, root, storyResult(line))
	}
	second := revise(first, first, "Уточни", "Вечер")
	third := revise(second, second, "Другой день", "Полдень")
	fourth := revise(third, second, "Верни свет", "Утро")
	checkChanges(t, "до утверждения сюжета", files, root, PendingPath)
	context := agents.inputs[len(agents.inputs)-1].Context
	if strings.Contains(context, "Полдень") || strings.Contains(context, "Другой день") || !strings.Contains(context, `"previousNotes":["Уточни"]`) || !strings.Contains(context, `"logline":"Вечер"`) {
		t.Fatal("нарушена ветка")
	}
	if _, err := w.SaveRevisionDraft(root, fourth.ID, third.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Apply(root, fourth.ID); err == nil {
		t.Fatal("применена невыбранная версия")
	}
	if _, err := New(w.options).Apply(root, third.ID); err != nil {
		t.Fatal(err)
	}
	if revisionScenes(t, root).Value("logline") != "Полдень" {
		t.Fatal("применена другая редакция")
	}
}

// checkEarlyStatus проверяет страницу проекта после обычного сохранения до разметки.
func checkEarlyStatus(t *testing.T, root string) {
	t.Helper()
	doc := revisionScenes(t, root)
	if problems, err := scenario.ValidateProjectScenes(root, doc); err != nil || len(problems) != 0 {
		t.Fatal("повторная проверка в редакторе", problems, err)
	}
	got, err := status.ComputeBase(root)
	if err != nil || got.Checks.Treatment || got.Checks.Scenes || strings.Contains(strings.Join(got.Problems, " "), "scenes.json") {
		t.Fatal(got, err)
	}
}
