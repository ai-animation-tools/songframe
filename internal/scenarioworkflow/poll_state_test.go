package scenarioworkflow

import (
	"bytes"
	"os"
	"testing"
)

// TestPollPreservesDamagedApprovals проверяет завершение running-предложения с подставным
// агентом: ни успешный ответ, ни отказ/отмена не заменяют непригодные утверждения пустыми.
func TestPollPreservesDamagedApprovals(t *testing.T) {
	for _, damaged := range []string{`{"schemaVersion":1,"extra":{"keep":null}}`, "{\r\n", `{"schemaVersion":1,"approval":{"/bad":null},"extra":"сохранить"}`} {
		for _, status := range []string{"completed", "invalid", "failed", "cancelled", "interrupted"} {
			t.Run(status+damaged, func(t *testing.T) {
				p := prepare(t, "treatment", "", nil)
				state := readState(p.project)
				_, proposal := pendingProposal(state)
				proposal.Set("status", "running")
				if err := writePending(p.project, state); err != nil {
					t.Fatal(err)
				}
				p.agents.update(func(job *AgentJob) {
					job.Status = status
					if status == "invalid" {
						job.Status, job.Result = "completed", "{"
					}
				})
				if err := os.WriteFile(statePath(p.project), []byte(damaged), 0o600); err != nil {
					t.Fatal(err)
				}
				want := status
				if status == "completed" {
					want = "ready"
				}
				for i := 0; i < 2; i++ {
					view, err := p.workflow.View(p.project)
					if err != nil || view.Proposal == nil || view.Proposal.Status != want || view.TreatmentApproved {
						t.Fatalf("опрос: %+v, %v", view.Proposal, err)
					}
					data, err := os.ReadFile(statePath(p.project))
					if err != nil || !bytes.Equal(data, []byte(damaged)) {
						t.Fatalf("утверждения заменены: %q, %v", data, err)
					}
				}
			})
		}
	}
}
