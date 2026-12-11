package productionworkflow

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
)

// TestPendingProposalReadsCurrentInputs сверяет сводку без предварительного открытия
// окна предложения: готовая запись не переписывается, свежесть вычисляется по текущим входам.
func TestPendingProposalReadsCurrentInputs(t *testing.T) {
	run := ownRun(t)
	prepared, err := run.workflow.prepare(StartInput{Project: run.project, Shot: "M01", Action: "prepare"})
	if err != nil {
		t.Fatal(err)
	}
	publicationPrevious(t, run, "description", "", prepared.target, prepared.hashes)
	stored := run.workflow.Store().Read(run.project, "M01")
	stored.Proposal().Set("status", "ready")
	if err := run.workflow.Store().Write(run.project, "M01", stored); err != nil {
		t.Fatal(err)
	}
	path := run.workflow.Store().Path(run.project, "M01")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []bool{false, true} {
		if changed {
			project := filepath.Join(run.project, "plan", "project.json")
			data, err := os.ReadFile(project)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(project, append(data, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		summary := run.workflow.PendingProposals(run.project)["M01"]
		value, err := dynvalue.Parse(summary.Value)
		if err != nil || (dynvalue.Get(value, "stale") == true) != changed {
			t.Fatalf("сводка: %s, %v", summary.Value, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("сводка переписала ready: %v", err)
		}
	}
}
