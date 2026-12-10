package scenarioworkflow

import (
	"songframe/internal/projectfs"
	"testing"
)

// TestProposalPendingJournalDisablesScenarioStarts проверяет три панели запуска:
// отказ общего шлюза виден заранее, агент не стартует, дерево проекта не меняется.
func TestProposalPendingJournalDisablesScenarioStarts(t *testing.T) {
	project := sampleProject(t)
	agents := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agents})
	if _, err := w.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, project)
	projectfs.SetWriteCheck("proposal-gate", func(root string) []string {
		if root == project {
			return []string{"требуется восстановление"}
		}
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("proposal-gate", nil) })
	view, err := w.View(project)
	if err != nil {
		t.Fatal(err)
	}
	if view.CanStartTreatment || view.CanStartScenes || view.CanRevise || len(view.Problems) == 0 {
		t.Fatalf("проход разрешён: %+v", view)
	}
	check, err := w.CheckView(project)
	if err != nil || check.CanStart || check.Reason == nil {
		t.Fatalf("проверка: %+v %v", check, err)
	}
	advice, err := w.AdviceView(project)
	if err != nil || advice.CanStart || advice.Reason == nil {
		t.Fatalf("совет: %+v %v", advice, err)
	}
	if _, err := w.Start(StartInput{Project: project, Pass: "treatment"}); err == nil {
		t.Fatal("проход запущен")
	}
	if _, err := w.StartCheck(project); err == nil {
		t.Fatal("проверка запущена")
	}
	if _, err := w.StartAdvice(project); err == nil {
		t.Fatal("совет запущен")
	}
	if len(agents.List(project)) != 0 || treeDigest(t, project) != before {
		t.Fatal("отказ запустил задание или изменил проект")
	}
}
