package scenarioworkflow

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// registerAttempt подставляет менеджер на границе регистрации. Формирование
// промптов и вызов внешнего процесса в этих проверках не участвуют.
func registerAttempt(t *testing.T, w *Workflow, root, pass string) {
	t.Helper()
	basis, err := w.readProposalBasis(root, pass)
	if err != nil {
		t.Fatal(err)
	}
	if err := basis.ready(); err != nil {
		t.Fatal(err)
	}
	_, err = w.options.Agents.Start(AgentStartInput{Project: root, Task: "ai-clip-scenario:" + pass, BeforeStart: func(id string) error {
		return w.recordProposal(root, basis, id)
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func storyResult(line string) string {
	return dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "pass", "story", "logline", line,
		"outline", agentCutObject("summary", "Ночной рейс", "episodes", &dynvalue.Array{Items: []any{
			agentCutObject("id", "arrival", "action", "Поезд прибывает.", "music", "Куплет", "needs", stringArray(nil)),
		}}, "questions", stringArray(nil))))
}

// revisionTask отдаёт тестовому менеджеру только проверяемую часть задания.
func revisionTask(input revisionInput) (AgentStartInput, error) {
	data, err := json.Marshal(input)
	return AgentStartInput{Context: string(data)}, err
}

func pollProposal(t *testing.T, w *Workflow, root, status string) *Proposal {
	t.Helper()
	view, err := New(w.options).View(root)
	if err != nil || view.Proposal == nil || view.Proposal.Status != status {
		t.Fatalf("ожидалось %s, получено %+v, %v", status, view.Proposal, err)
	}
	return view.Proposal
}

func completeProposal(t *testing.T, w *Workflow, root, answer string) *Proposal {
	t.Helper()
	w.options.Agents.(*fakeAgents).update(func(job *AgentJob) { job.Status, job.Result, job.ExitCode = "completed", answer, new(int) })
	return pollProposal(t, w, root, "ready")
}

// TestRevisionHistory проверяет выбор и ветвление через сохранённый pending.
// Новый экземпляр Workflow на каждом шаге видит только файлы и историю заданий.
func TestRevisionHistory(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	files := workflowFiles(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	registerAttempt(t, w, root, "story")
	first := completeProposal(t, w, root, storyResult("Начало"))
	current := first
	revise := func(parent *Proposal, line, note string, notes ...string) *Proposal {
		t.Helper()
		if err := New(w.options).saveRevisionDraft(root, current.ID, parent.ID, note); err != nil {
			t.Fatal(err)
		}
		if got := pollProposal(t, w, root, "ready"); got.ID != parent.ID || got.JobID != parent.JobID || string(got.After) != string(parent.After) {
			t.Fatal("не восстановлена выбранная версия")
		}
		err := New(w.options).startRevision(root, parent.ID, func(input revisionInput) (AgentStartInput, error) {
			before, _ := dynvalue.Parse(parent.After)
			if input.Note != note || !slices.Equal(input.PreviousNotes, notes) || input.Previous.Value("logline") != dynvalue.GetPath(before, "scenes", "logline") {
				t.Fatal("чужая ветка", input)
			}
			return revisionTask(input)
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := pollProposal(t, w, root, "ready"); got.ID != parent.ID || got.JobID != parent.JobID {
			t.Fatal("запрос затёр предложение")
		}
		current = completeProposal(t, w, root, storyResult(line))
		if current.Stale || current.ID == parent.ID || current.JobID == parent.JobID {
			t.Fatal("новая редакция не выбрана", current.Message)
		}
		return current
	}
	const note = "  Перенеси встречу.\r\nСохрани финал.  "
	second := revise(first, "Рассвет", note)
	third := revise(second, "Сумерки", "Добавь героя", note)
	fourth := revise(second, "Полдень", "Измени свет", note)
	stored, _ := pendingProposal(readState(root))
	rows := proposalRows(stored)
	if len(rows) != 4 || stored.Has("draft") || stored.Has("request") {
		t.Fatal("не сохранены четыре готовые версии")
	}
	for i, p := range []*Proposal{first, second, third, fourth} {
		v := pendingEdition(rows[i])
		if v.ID != p.ID || v.JobID != p.JobID || v.ParentID != []string{"", first.ID, second.ID, second.ID}[i] || !slices.Equal(dynvalue.Raw(v.After.object()), p.After) {
			t.Fatalf("редакция %d", i+1)
		}
	}
	revise(third, "Вечер", "Уточни", note, "Добавь героя")
	checkChanges(t, "ветвление", files, root, PendingPath)
}

// TestRevisionRetry проходит отказ менеджера и все исходы задания.
// Выход из приложения до ответа отражается статусом interrupted в истории.
func TestRevisionRetry(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	registerAttempt(t, w, root, "story")
	first := completeProposal(t, w, root, storyResult("Начало"))
	const note = "  Уточни начало.\r\n  Покажи дорогу. "
	if err := w.saveRevisionDraft(root, first.ID, first.ID, note); err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, root)
	for _, status := range []string{"refused", "cancelled", "failed", "interrupted", "invalid", "completed"} {
		if status == "refused" {
			agents.refuse = errors.New("Агент недоступен")
		}
		err := New(w.options).startRevision(root, first.ID, revisionTask)
		if status == "refused" {
			if !errors.Is(err, agents.refuse) {
				t.Fatal(err)
			}
			agents.refuse = nil
			status = "failed"
		} else if err != nil {
			t.Fatal(err)
		} else {
			if err := w.saveRevisionDraft(root, first.ID, first.ID, "замена"); err == nil {
				t.Fatal("подменена основа идущего запроса")
			}
			if status == "completed" {
				next := completeProposal(t, w, root, storyResult("Дорога"))
				if next.ID == first.ID || next.JobID == first.JobID {
					t.Fatal("повтор не дал результата")
				}
				break
			}
			agents.update(func(job *AgentJob) {
				job.Status = status
				if status == "invalid" {
					job.Status, job.ExitCode, job.Result = "completed", new(int), "не JSON"
				}
			})
		}
		for range 2 {
			got := pollProposal(t, w, root, "ready")
			stored, _ := pendingProposal(readState(root))
			if got.ID != first.ID || got.JobID != first.JobID || !slices.Equal(got.After, first.After) || stored.Value("draft") != note || dynvalue.GetPath(stored, "request", "status") != status || len(proposalRows(stored)) != 1 {
				t.Fatal("потерян результат или черновик", status)
			}
		}
	}
	checkChanges(t, "повтор", files, root, PendingPath)
}

// TestApplySelectedEdition возвращается к ответу до последней правки.
// В проект должен попасть показанный вариант из истории успешных заданий.
func TestApplySelectedEdition(t *testing.T) {
	root, docs := agentCutDocuments(t, 30)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if _, err := w.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	view, err := w.Start(StartInput{Project: root, Pass: "scenes"})
	if err != nil || view.Proposal == nil {
		t.Fatal(err)
	}
	answer := func(action string) string {
		candidate := agentCutAnswer(t, docs, 30, 2)
		revisionShot(candidate, "M01").Set("action", action)
		return dynvalue.Stringify(agentCutObject("schemaVersion", 1.0, "pass", "scenes", "scenes", candidate, "explanation", action))
	}
	first := completeProposal(t, w, root, answer("Свет гаснет."))
	revise := func(p *Proposal, action string) *Proposal {
		if err := w.saveRevisionDraft(root, p.ID, p.ID, action); err != nil {
			t.Fatal(err)
		}
		if err := w.startRevision(root, p.ID, revisionTask); err != nil {
			t.Fatal(err)
		}
		return completeProposal(t, w, root, answer(action))
	}
	second := revise(first, "Свет загорается.")
	third := revise(second, "Мерцание.")
	if err := w.saveRevisionDraft(root, third.ID, second.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Apply(root, third.ID); err == nil {
		t.Fatal("применена невыбранная версия")
	}
	selected := pollProposal(t, w, root, "ready")
	if selected.JobID != second.JobID || selected.Explanation != "Свет загорается." || !slices.Equal(first.Before, selected.Before) {
		t.Fatal("изменились данные сравнения")
	}
	view, err = New(w.options).Apply(root, second.ID)
	if err != nil || view.Proposal.Status != "applied" || !strings.Contains(dynvalue.Stringify(revisionShot(revisionScenes(t, root), "M01")), "Свет загорается.") {
		t.Fatal("не применена вторая редакция", err)
	}
}

// TestPendingReplacement проверяет оба направления. Автор закрыл сравнение
// и снова нажал кнопку запуска, но ещё не отклонил результат.
func TestPendingReplacement(t *testing.T) {
	p := prepare(t, "treatment", "", nil)
	basis, err := p.workflow.readProposalBasis(p.project, "story")
	if err != nil {
		t.Fatal(err)
	}
	files := workflowFiles(t, p.project)
	if err := p.workflow.recordProposal(p.project, basis, "next"); err == nil {
		t.Fatal("перезаписан treatment")
	}
	checkChanges(t, "отказ замены", files, p.project)
	if _, err := p.workflow.Apply(p.project, p.id); err != nil {
		t.Fatal(err)
	}
	registerAttempt(t, p.workflow, p.project, "story")
	ready := completeProposal(t, p.workflow, p.project, storyResult("Мост"))
	if err := p.workflow.saveRevisionDraft(p.project, ready.ID, ready.ID, "Мост над рекой"); err != nil {
		t.Fatal(err)
	}
	files = workflowFiles(t, p.project)
	starts := p.agents.starts
	if _, err := p.workflow.Start(StartInput{Project: p.project, Pass: "treatment"}); err == nil || p.agents.starts != starts {
		t.Fatal("заменена редакция")
	}
	checkChanges(t, "сохранение черновика", files, p.project)
	if view, err := p.workflow.Discard(p.project, ready.ID); err != nil || view.Proposal != nil {
		t.Fatal("отклонение", err)
	}
}

// TestRevisionLostHistory открывает проект с пустой историей заданий.
// Копия проекта содержит pending, а история менеджера хранится в профиле.
func TestRevisionLostHistory(t *testing.T) {
	root := earlyStoryProject(t)
	saveStorySources(t, root)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	registerAttempt(t, w, root, "story")
	first := completeProposal(t, w, root, storyResult("Путь"))
	if err := w.saveRevisionDraft(root, first.ID, first.ID, "Продолжи"); err != nil {
		t.Fatal(err)
	}
	if err := w.startRevision(root, first.ID, revisionTask); err != nil {
		t.Fatal(err)
	}
	other := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if got := pollProposal(t, other, root, "ready"); got.ID != first.ID {
		t.Fatal("потерян выбранный ответ")
	}
	stored, _ := pendingProposal(readState(root))
	if dynvalue.GetPath(stored, "request", "status") != "interrupted" || stored.Value("draft") != "Продолжи" {
		t.Fatal("потеряно прерывание")
	}
	files := workflowFiles(t, root)
	if _, err := other.Apply(root, first.ID); err == nil || err.Error() != textAgentResultMissing {
		t.Fatal("применение без задания", err)
	}
	checkChanges(t, "нет истории", files, root)
}
