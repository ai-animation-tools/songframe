package dashboard_test

import (
	"encoding/json"
	"testing"

	"songframe/internal/dashboard"
	"songframe/internal/derivedshot"
	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/shotstatus"
)

// TestGolden — домен production-view: просмотр производства и дашборд на образце с
// правками случаев. Состояние инструментов (tools) относится к машине и не сравнивается.
func TestGolden(t *testing.T) {
	for _, c := range golden.Load(t, "production-view") {
		t.Run(c.Name, func(t *testing.T) {
			project := c.BuildProject(t)
			golden.ExpectUnchanged(t, project)
			view, err := production.ViewProduction(project)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			delete(document, "tools")
			golden.AssertValue(t, expectedView(t, c.Read(t, "expected-production.json")), document, project)
			board, err := dashboard.ViewDashboard(project)
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertValue(t, expectedView(t, c.Read(t, "expected-dashboard.json")), board, project)
		})
	}
}

// expectedView раскрывает только сообщения производства. Вопрос, подписи
// из проекта и остальные поля обеих страниц сравниваются без подстановок.
func expectedView(t *testing.T, data []byte) []byte {
	t.Helper()
	messages := map[string]string{
		"scenarioRequired":  production.TextScenarioRequired,
		"sceneChanged":      production.SceneChanged,
		"workflowNotObject": shotstatus.TextWorkflowNotObject,
		"brokenWorkflow":    production.TextBrokenPackageBlocksQueue("${path}", shotstatus.TextWorkflowNotObject),
		"providerRequired":  production.TextRetryProviderRequired("${shot}"),
		"derived":           derivedshot.Reason("${source}"),
		"acceptedVideo":     production.TextAcceptedVideoSaved,
		"notStarted":        production.TextNotStarted,
		"decisionPending":   production.TextDecisionPending("${question}"),
		"keyframesReview":   production.TextKeyframesReview,
	}
	var view map[string]any
	if err := json.Unmarshal(data, &view); err != nil {
		t.Fatal(err)
	}
	expand := func(v any) string { return golden.Message(t, v.(map[string]any), messages) }
	problems := func(obj map[string]any) {
		list := obj["problems"].([]any)
		for i, item := range list {
			list[i] = expand(item)
		}
	}
	problems(view)
	broken, _ := view["broken"].([]any)
	for _, item := range broken {
		entry := item.(map[string]any)
		entry["reason"] = expand(entry["reason"])
	}
	for _, item := range view["shots"].([]any) {
		shot := item.(map[string]any)
		shot["stageLabel"] = expand(shot["stageLabel"])
		if reason := shot["regenerateProblem"]; reason != nil {
			shot["regenerateProblem"] = expand(reason)
		}
		if pkg, ok := shot["package"].(map[string]any); ok {
			pkg["stageLabel"] = expand(pkg["stageLabel"])
		}
		packages, _ := shot["packages"].([]any)
		for _, raw := range packages {
			pkg := raw.(map[string]any)
			pkg["stageLabel"] = expand(pkg["stageLabel"])
			problems(pkg)
		}
	}
	result, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
