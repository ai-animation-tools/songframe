package scenarioworkflow

import (
	"bytes"
	"errors"
	"maps"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// checkBoundaryAnswer сверяет причину до преобразования в сообщение и затем проводит
// тот же ответ через задание. При отказе доступен новый проход, но не применение.
func checkBoundaryAnswer(t *testing.T, project string, docs Documents, answer map[string]any, want error) {
	t.Helper()
	w, agent := revisionRunner(t, project)
	before := workflowFiles(t, project)
	raw := agentCutJSON(t, answer)
	original := dynvalue.Stringify(docs.object())
	after, err := proposalDocuments(raw, "bounds", docs, nil, nil, 30, 30)
	if answer["boundaries"] != nil {
		if err != nil {
			t.Fatalf("отказ до проверки привязки: %v", err)
		}
		input, readErr := readInputs(project)
		if readErr != nil {
			t.Fatal(readErr)
		}
		err = checkBoundaryAlignment(input, docs, after)
	}
	if !errors.Is(err, want) || dynvalue.Stringify(docs.object()) != original {
		t.Fatalf("отказ %T (%v) вместо %T (%v) или изменена основа", err, err, want, want)
	}
	if _, err := w.Start(StartInput{Project: project, Pass: "bounds"}); err != nil {
		t.Fatal(err)
	}
	agent.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), raw })
	view, err := w.View(project)
	if err != nil || view.Proposal == nil || !view.CanStartBounds || !view.CanStartScenes || agent.starts != 1 {
		t.Fatalf("проход границ: %v, предложение %+v", err, view.Proposal)
	}
	proposal := view.Proposal
	current := workflowFiles(t, project)
	delete(current, PendingPath)
	if !maps.EqualFunc(before, current, bytes.Equal) {
		t.Fatal("просмотр изменил файлы вне предложения")
	}
	if want == nil {
		if proposal.Status != "ready" || proposal.Stale {
			t.Fatal("сохранённые окна повторов нельзя применить")
		}
		return
	}
	if proposal.Status != "invalid" || proposal.Message == "" || proposal.Message != want.Error() || !bytes.Equal(proposal.Before, proposal.After) || len(proposal.ChangedIDs) != 0 {
		t.Fatalf("неверное отклонение границ: статус %s, сообщение %q, планы %v", proposal.Status, proposal.Message, proposal.ChangedIDs)
	}
	expectRefusal(t, project, w, errProposalNotApplicable, func() error {
		_, err := w.Apply(project, proposal.ID)
		return err
	})
}

// TestBoundaryDeclineExplainsReason сохраняет всё объяснение агента, включая совет
// по следующему действию, даже если изменится язык вводной фразы.
func TestBoundaryDeclineExplainsReason(t *testing.T) {
	project, before := agentCutDocuments(t, 30)
	reason := "Для нового действия нужен третий план. Используйте «Создать сценарий»."
	answer := map[string]any{"schemaVersion": 1, "pass": "bounds", "boundaries": nil, "explanation": reason}
	want := boundaryDecline{reason}
	if !strings.Contains(want.Error(), reason) {
		t.Fatal("объяснение агента передаётся не полностью")
	}
	checkBoundaryAnswer(t, project, before, answer, want)
}

// TestBoundaryKeepsLyricAssignments не даёт спрятать потерянную строку произвольной
// подписью инструментала при сохранённых ID и сплошных кадровых окнах.
func TestBoundaryKeepsLyricAssignments(t *testing.T) {
	project, before := agentCutDocuments(t, 30)
	answer := boundaryAnswer(t, before, 30)
	answer["boundaries"].([]any)[1].(map[string]any)["original"] = "Новая инструментальная подпись"
	checkBoundaryAnswer(t, project, before, answer, errLyricAssignment)
}

// TestBoundaryPartOrderDoesNotRewriteParts отделяет временной порядок проверки от
// порядка хранения: сохранённые части не переставляются при предложении границ.
func TestBoundaryPartOrderDoesNotRewriteParts(t *testing.T) {
	_, before := agentCutDocuments(t, 30)
	parts := arrayItems(dynvalue.Get(before.Scenes, "sequences"))
	parts[0], parts[1] = parts[1], parts[0]
	original := dynvalue.Stringify(dynvalue.Get(before.Scenes, "sequences"))
	after, err := proposalDocuments(agentCutJSON(t, boundaryAnswer(t, before, 30)), "bounds", before, nil, nil, 30, 30)
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.Stringify(dynvalue.Get(after.Scenes, "sequences")) != original {
		t.Fatal("проверка переставила части")
	}
}

// TestBoundaryApplyMatchesPreview отказывает даже пригодной подмене ответа:
// согласие пользователя относится к показанным окнам, а не к любому валидному результату.
func TestBoundaryApplyMatchesPreview(t *testing.T) {
	p := readyBoundary(t)
	p.agents.update(func(job *AgentJob) {
		parsed, err := dynvalue.Parse([]byte(job.Result))
		if err != nil {
			t.Fatal(err)
		}
		items := arrayItems(dynvalue.Get(parsed, "boundaries"))
		items[1].(*dynvalue.Object).Set("end_frame_exclusive", 391.0)
		items[2].(*dynvalue.Object).Set("start_frame", 391.0)
		job.Result = dynvalue.Stringify(parsed)
	})
	expectRefusal(t, p.project, p.workflow, errBoundaryPreviewChanged, func() error {
		_, err := p.workflow.Apply(p.project, p.id)
		return err
	})
	view, err := p.workflow.View(p.project)
	if err != nil || !view.CanStartBounds || view.Proposal == nil || view.Proposal.ID != p.id || view.Proposal.Status != "ready" || p.agents.starts != 1 {
		t.Fatalf("после подмены потерян просмотр или новый проход: %v", err)
	}
}
