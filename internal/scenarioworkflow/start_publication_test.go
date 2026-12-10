package scenarioworkflow

import (
	"os"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// publicationAgents наблюдает постоянную запись внутри callback, до появления running.
// Сама программа агента не запускается: fakeAgents только сохраняет снимок задания.
type publicationAgents struct {
	*fakeAgents
	before func(string)
	after  func(string, error)
}

func (a *publicationAgents) Start(input AgentStartInput) (AgentJob, error) {
	callback := input.BeforeStart
	if callback == nil {
		return AgentJob{}, os.ErrInvalid
	}
	input.BeforeStart = func(id string) error {
		if a.before != nil {
			a.before(id)
		}
		err := callback(id)
		if a.after != nil {
			a.after(id, err)
		}
		return err
	}
	return a.fakeAgents.Start(input)
}

// TestScenarioProposalSavedBeforeExecution проверяет проход, доработку, проверку и совет:
// постоянная запись с ID существует до регистрации задания; отказ не оставляет занятого проекта.
func TestScenarioProposalSavedBeforeExecution(t *testing.T) {
	for _, kind := range []string{"treatment", "scenes", "revise", "check", "advice"} {
		for _, fail := range []bool{false, true} {
			name := kind + "/успех"
			if fail {
				name = kind + "/отказ"
			}
			t.Run(name, func(t *testing.T) {
				project := sampleProject(t)
				observed := false
				a := &publicationAgents{fakeAgents: &fakeAgents{}}
				w := New(Options{LocalDir: t.TempDir(), Agents: a})
				if kind == "scenes" || kind == "revise" {
					if _, err := w.ApproveCurrent(project); err != nil {
						t.Fatal(err)
					}
				}
				before := treeDigest(t, project)
				if fail {
					a.before = func(string) {
						projectfs.SetWriteCheck("start-publication", func(root string) []string {
							if root == project {
								return []string{"отказ постоянной записи"}
							}
							return nil
						})
					}
					t.Cleanup(func() { projectfs.SetWriteCheck("start-publication", nil) })
				}
				a.after = func(id string, err error) {
					observed = true
					if fail {
						if err == nil {
							t.Fatal("нет отказа callback")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					var storedID string
					switch kind {
					case "check":
						storedID = dynvalue.ToString(readCheck(project).doc.Value("jobId"))
					case "advice":
						storedID = dynvalue.ToString(readAdvice(project).doc.Value("jobId"))
					default:
						_, proposal := pendingProposal(readState(project))
						if proposal != nil {
							storedID = dynvalue.ToString(proposal.Value("jobId"))
						}
					}
					if storedID != id {
						t.Fatalf("до запуска нет постоянного ID %s: %q", id, storedID)
					}
				}
				var err error
				switch kind {
				case "check":
					_, err = w.StartCheck(project)
				case "advice":
					_, err = w.StartAdvice(project)
				default:
					input := StartInput{Project: project, Pass: kind}
					if kind == "revise" {
						note := "Уточнить действие"
						input.Note = &note
						input.SelectedIDs = []string{"M03"}
					}
					_, err = w.Start(input)
				}
				if !observed {
					t.Fatalf("callback не вызван: %v", err)
				}
				if fail {
					if err == nil {
						t.Fatal("запуск не вернул отказ")
					}
					if len(a.List(project)) != 0 || treeDigest(t, project) != before {
						t.Fatal("при отказе появилось задание или изменился проект")
					}
				} else if err != nil || len(a.List(project)) != 1 {
					t.Fatalf("запуск: %v", err)
				}
			})
		}
	}
}
