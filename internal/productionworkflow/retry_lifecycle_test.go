package productionworkflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/tools"
)

const textRetryLifecycleParameters = `{"action":"prepare","note":"  Сохранить выбор.  ","stage":"description","keyframes":1,"looks":["mira"],"method":"keyframes"}`

// textRetryReady запускает только заглушку агента и завершает её синтетическим описанием.
// Apply получает настоящий снимок Start и готовое предложение, а не вручную составленную запись.
func textRetryReady(t *testing.T, run *goldenRun) *Stored {
	t.Helper()
	note, stage, count := "  Сохранить выбор.  ", "description", 1
	_, err := run.workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M01", Action: "prepare",
		Note: &note, Stage: &stage, Keyframes: &count, Looks: []string{"mira"}, Method: "keyframes"})
	if err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	job.Status, job.Result = "completed", `{"schemaVersion":1,"stage":"description","description":"Бумажные флажки на ветру.","requestSeconds":9,"keyframes":[{"id":"K01","role":"first","timeSeconds":0,"prompt":"Флажки над площадью.","referencePaths":[]}]}`
	code := 0
	job.ExitCode = &code
	view, err := run.workflow.View(run.project, "M01", "")
	if err != nil {
		t.Fatal(err)
	}
	assertTextRetry(t, view.Retry, textRetryLifecycleParameters)
	stored := run.workflow.store.Read(run.project, "M01")
	if stored == nil || stored.Status() != "ready" {
		t.Fatalf("описание не стало готовым предложением: %s", view.Proposal)
	}
	return stored
}

// textRetryApplyRunner заменяет только четыре текстовые команды Apply минимальными JSON-записями.
// Неизвестная команда отклоняется: настоящие инструменты, изображения и процессы не запускаются.
func textRetryApplyRunner(run *goldenRun, crashBeforeProposal bool) Runner {
	previous := run.workflow.options.Run
	return func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		if name != "shot_workflow" {
			return previous(ctx, project, name, args)
		}
		if len(args) == 0 {
			return tools.Result{}, errors.New("нет команды синтетического Apply")
		}
		directory := ""
		for index := 1; index < len(args)-1; index++ {
			if args[index] == "--dir" {
				directory = args[index+1]
			}
		}
		if directory == "" {
			return tools.Result{}, errors.New("нет пакета синтетического Apply")
		}
		path := filepath.Join(directory, "workflow.json")
		var workflow *dynvalue.Object
		if args[0] == "init" {
			workflow = dynvalue.NewObject()
			workflow.Set("schema_version", float64(1))
			workflow.Set("shot", "M01")
			workflow.Set("stage", "description_review")
		} else {
			var err error
			workflow, err = packageDocument(directory, "нет синтетического пакета")
			if err != nil {
				return tools.Result{}, err
			}
		}
		switch args[0] {
		case "init":
		case "plan-keyframes":
			frames, _ := dynvalue.Parse([]byte(`[{"id":"K01","role":"first","time_seconds":0,"approved":false,"path":null,"sha256":null}]`))
			timing, _ := dynvalue.Parse([]byte(`{"request_seconds":9}`))
			workflow.Set("keyframes", frames)
			workflow.Set("timing", timing)
		case "set-stage":
			workflow.Set("stage", args[len(args)-1])
		case "ask":
			question := dynvalue.NewObject()
			question.Set("stage", "description_review")
			workflow.Set("pending_decision", question)
		default:
			return tools.Result{}, fmt.Errorf("неожиданная команда синтетического Apply: %v", args)
		}
		if err := writeJSON(path, workflow); err != nil {
			return tools.Result{}, err
		}
		if crashBeforeProposal && args[0] == "ask" {
			panic("синтетический обрыв до публикации предложения")
		}
		code := 0
		return tools.Result{Code: &code}, nil
	}
}

// textRetryCrashApply останавливает тот же Apply на выбранной границе без запуска процесса.
// Panic оставляет устойчивый журнал; новый владелец затем проверяет его обычным восстановлением.
func textRetryCrashApply(t *testing.T, run *goldenRun, stored *Stored) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("синтетический обрыв Apply не достигнут")
		}
	}()
	_, _ = run.workflow.Apply(context.Background(), run.project, "M01", "", stored.ID())
}

// TestTextRetryApplyLifecycle проводит исходный retry через успех, отказ записи applied и обрыв
// по обе стороны её публикации. Резерв и восстановленная запись сверяются с прежними байтами.
func TestTextRetryApplyLifecycle(t *testing.T) {
	for _, outcome := range []string{"applied", "write-rejected", "crash-before-proposal", "crash-after-proposal"} {
		t.Run(outcome, func(t *testing.T) {
			run := textRetryRun(t)
			stored := textRetryReady(t, run)
			path := run.workflow.store.Path(run.project, "M01")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			run.workflow.options.Run = textRetryApplyRunner(run, outcome == "crash-before-proposal")
			previousIO := journalIO
			t.Cleanup(func() { journalIO = previousIO })
			if outcome == "write-rejected" {
				calls := 0
				journalIO.writeProposal = func(path string, data []byte, mode fs.FileMode) error {
					calls++
					if calls == 1 {
						return errors.New("синтетический отказ записи applied")
					}
					return previousIO.writeProposal(path, data, mode)
				}
			}
			if outcome == "crash-after-proposal" {
				journalIO.afterProposalWrite = func() { panic("синтетический обрыв после applied") }
			}
			if strings.HasPrefix(outcome, "crash-") {
				textRetryCrashApply(t, run, stored)
				journal := journalDirectory(run.local, run.project, stored.Target())
				backup, err := os.ReadFile(filepath.Join(journal, "proposal.bak"))
				if err != nil || !bytes.Equal(backup, before) {
					t.Fatalf("резерв потерял исходный retry: %v", err)
				}
				pending, err := readPending(filepath.Join(journal, "pending.json"))
				if err != nil || pending.Proposal == nil {
					t.Fatalf("обрыв потерял участника предложения: %v", err)
				}
				assertStoredTextRetry(t, run.workflow.store.Read(run.project, "M01"), textRetryLifecycleParameters)
			} else {
				view, err := run.workflow.Apply(context.Background(), run.project, "M01", "", stored.ID())
				if outcome == "applied" {
					if err != nil {
						t.Fatal(err)
					}
					assertTextRetry(t, view.Retry, textRetryLifecycleParameters)
				} else if err == nil || !strings.Contains(err.Error(), "синтетический отказ") {
					t.Fatalf("не возвращён заданный отказ Apply: %v", err)
				}
			}
			journalIO = previousIO
			if err := RecoverProject(run.local, run.project); err != nil {
				t.Fatal(err)
			}
			fresh := New(run.workflow.options)
			if outcome != "applied" {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("восстановление изменило готовое предложение с retry: %v", err)
				}
				if _, err := os.Stat(stored.Target()); !os.IsNotExist(err) {
					t.Fatalf("пакет не откатился: %v", err)
				}
				fresh.options.Run = textRetryApplyRunner(run, false)
				view, err := fresh.Apply(context.Background(), run.project, "M01", "", stored.ID())
				if err != nil {
					t.Fatal(err)
				}
				assertTextRetry(t, view.Retry, textRetryLifecycleParameters)
			}
			final := fresh.store.Read(run.project, "M01")
			if final == nil || final.Status() != "applied" {
				t.Fatal("применённое предложение не сохранилось после нового владельца")
			}
			assertStoredTextRetry(t, final, textRetryLifecycleParameters)
		})
	}
}
