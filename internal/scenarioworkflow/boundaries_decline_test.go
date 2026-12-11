package scenarioworkflow

import (
	"songframe/internal/dynvalue"
	"strings"
	"testing"
)

// TestBoundaryDeclineExplainsReason сохраняет в отказе причину несовместимого состава,
// а не превращает корректный отказ агента в сообщение о сломанном JSON.
func TestBoundaryDeclineExplainsReason(t *testing.T) {
	_, before := agentCutDocuments(t, 30)
	_, err := proposalDocuments(`{"schemaVersion":1,"pass":"bounds","boundaries":null,"explanation":"Для нового действия нужен третий план. Используйте «Создать сценарий»."}`, "bounds", before, nil, nil, 30, 30)
	if err == nil || !strings.Contains(err.Error(), "нужен третий план") {
		t.Fatalf("нет причины отказа: %v", err)
	}
}

// TestBoundaryKeepsLyricAssignments не даёт спрятать потерянную строку произвольной
// подписью инструментала при сохранённых ID и сплошных кадровых окнах.
func TestBoundaryKeepsLyricAssignments(t *testing.T) {
	project, before := agentCutDocuments(t, 30)
	answer := boundaryAnswer(t, before, 30)
	answer["boundaries"].([]any)[1].(map[string]any)["original"] = "Новая инструментальная подпись"
	after, err := proposalDocuments(agentCutJSON(t, answer), "bounds", before, nil, nil, 30, 30)
	if err != nil {
		t.Fatal(err)
	}
	input, err := readInputs(project)
	if err != nil {
		t.Fatal(err)
	}
	beforeText := dynvalue.Stringify(before.Scenes)
	err = checkBoundaryAlignment(input, before, after)
	if err == nil || !strings.Contains(err.Error(), "строку песни") {
		t.Fatalf("потеря строки не обнаружена: %v", err)
	}
	if dynvalue.Stringify(before.Scenes) != beforeText {
		t.Fatal("проверка изменила исходный сценарий")
	}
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
	before := treeDigest(t, p.project)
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
	if _, err := p.workflow.Apply(p.project, p.id); err == nil || !strings.Contains(err.Error(), "после просмотра") {
		t.Fatalf("подмена не отклонена: %v", err)
	}
	if treeDigest(t, p.project) != before {
		t.Fatal("подмена изменила канонику")
	}
}
