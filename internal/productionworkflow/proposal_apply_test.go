package productionworkflow

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/tools"
)

// rejectApplied прерывает только первую запись applied. Для своего текста и ответа
// агента проверяем исходную ошибку, единственную запись отката и байты ready до повтора.
func rejectApplied(t *testing.T, run *goldenRun) func(error) {
	t.Helper()
	previous := journalIO
	t.Cleanup(func() { journalIO = previous })
	failure := errors.New("подставной отказ записи applied")
	path := run.workflow.store.Path(run.project, "M01")
	calls, starts := 0, len(run.agents.starts)
	var ready []byte
	journalIO.writeProposal = func(target string, data []byte, mode fs.FileMode) error {
		calls++
		if target != path {
			t.Fatalf("запись чужого предложения: %s", target)
		}
		if calls == 1 {
			var err error
			ready, err = os.ReadFile(path)
			next, parseErr := dynvalue.Parse(data)
			if err != nil || parseErr != nil || dynvalue.GetPath(next, "proposal", "status") != "applied" {
				t.Fatalf("ожидалась публикация applied: %v, %v", err, parseErr)
			}
			return failure
		}
		return previous.writeProposal(target, data, mode)
	}
	return func(err error) {
		t.Helper()
		journalIO = previous
		if !errors.Is(err, failure) || err.Error() != failure.Error() {
			t.Fatalf("потерян исходный отказ записи: %v", err)
		}
		after, readErr := os.ReadFile(path)
		if calls != 2 || len(run.agents.starts) != starts || readErr != nil || !bytes.Equal(ready, after) {
			t.Fatalf("откат предложения: записей %d, запусков %d, чтение %v", calls, len(run.agents.starts)-starts, readErr)
		}
	}
}

// TestAppliedProposalSharesPackagePublication проходит настоящий локальный Apply своего
// описания с подставным каталогом: applied фиксируется вместе с пакетом и не теряется при отказе.
func TestAppliedProposalSharesPackagePublication(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "proposal-write-fails"}[reject], func(t *testing.T) {
			run := ownRun(t)
			before := treeBytes(t, run.project)
			var check func(error)
			if reject {
				check = rejectApplied(t, run)
			}
			input := OwnInput{Project: run.project, Shot: "M01", Stage: "description", Description: "Ветер качает бумажные флажки.", RequestSeconds: 9, Keyframes: ownFrames(2, 9)}
			view, err := run.workflow.SaveOwn(context.Background(), input)
			stored := run.workflow.store.Read(run.project, "M01")
			if stored == nil {
				t.Fatalf("предложение потеряно: %v", err)
			}
			if reject {
				check(err)
				after := treeBytes(t, run.project)
				delete(after, rel(run.project, run.workflow.store.Path(run.project, "M01")))
				if !reflect.DeepEqual(before, after) || stored.Status() != "ready" || dynvalue.GetPath(stored.Proposal(), "after", "description") != input.Description {
					t.Fatalf("отказ: %v, статус %s", err, stored.Status())
				}
				if _, err := os.Stat(stored.Target()); !os.IsNotExist(err) {
					t.Fatalf("новый пакет не откатился: %v", err)
				}
				if _, err := run.workflow.Apply(context.Background(), run.project, "M01", "", stored.ID()); err != nil {
					t.Fatal(err)
				}
			} else if err != nil || view.PackageDir == nil || stored.Status() != "applied" {
				t.Fatalf("публикация: %v, статус %s", err, stored.Status())
			}
			current := run.workflow.store.Read(run.project, "M01")
			if current.Status() != "applied" {
				t.Fatalf("после повтора: %s", current.Status())
			}
			if err := RecoverProject(run.local, run.project); err != nil {
				t.Fatal(err)
			}
			if New(run.workflow.options).store.Read(run.project, "M01").Status() != "applied" {
				t.Fatal("applied потерян при новом владельце")
			}
		})
	}
}

// TestAppliedProposalRechecksExternalInputs меняет схему после записи результата пакета:
// финальная проверка отменяет старое предложение, сохраняя новую внешнюю правку пользователя.
func TestAppliedProposalRechecksExternalInputs(t *testing.T) {
	run := ownRun(t)
	original := run.workflow.options.Run
	changed := false
	run.workflow.options.Run = func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		result, err := original(ctx, project, name, args)
		if err == nil && name == "shot_workflow" && len(args) > 0 && args[0] == "ask" && !changed {
			changed = true
			err = os.WriteFile(filepath.Join(project, "plan", "schemes.json"), []byte(`{"schemes":[{"id":"s1","location":"pier","title":"Новая схема","objects":[]}]}`), 0o600)
		}
		return result, err
	}
	_, err := run.workflow.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M01", Stage: "description", Description: "Флажки колышутся на ветру.", RequestSeconds: 9, Keyframes: ownFrames(2, 9)})
	if err == nil || !changed {
		t.Fatalf("внешняя правка пропущена: %v", err)
	}
	stored := run.workflow.store.Read(run.project, "M01")
	if stored == nil || stored.Status() != "ready" {
		t.Fatal("не сохранено готовое предложение")
	}
	if _, err := os.Stat(stored.Target()); !os.IsNotExist(err) {
		t.Fatalf("старый результат пакета остался: %v", err)
	}
	value, readErr := readJSON(filepath.Join(run.project, "plan", "schemes.json"))
	if readErr != nil || dynvalue.Get(dynvalue.Get(value, "schemes").(*dynvalue.Array).Items[0], "title") != "Новая схема" {
		t.Fatal("новая схема потеряна при откате")
	}
}

// TestFrameProposalGuardsAutomaticApply проверяет тот же Apply, который вызывает UI для
// готовых опор: первая схема блокирует старый результат; успех удаляет копии только после фиксации.
func TestFrameProposalGuardsAutomaticApply(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "applied", true: "first-scheme-stale"}[changed], func(t *testing.T) {
			run := ownRun(t)
			view, err := run.workflow.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M01", Stage: "description", Description: "Бумажные флажки над площадью.", RequestSeconds: 9, Keyframes: ownFrames(2, 9)})
			if err != nil {
				t.Fatal(err)
			}
			dir := *view.PackageDir
			if _, err := run.workflow.options.Run(context.Background(), run.project, "shot_workflow", []string{"decide", "--dir", dir, "--verdict", "approve"}); err != nil {
				t.Fatal(err)
			}
			image := filepath.Join(run.project, "source", "heroes", "mira.png")
			if _, err := run.workflow.ImportFrames(run.project, "M01", dir, []FrameCandidate{{ID: "K01", Path: image}}); err != nil {
				t.Fatal(err)
			}
			stored := run.workflow.store.Read(run.project, "M01")
			copyPath := stored.images()[0].(*dynvalue.Object).Value("path").(string)
			if changed {
				if err := os.WriteFile(filepath.Join(run.project, "plan", "schemes.json"), []byte(`{"schemes":[{"id":"s1","location":"pier","title":"Новая схема","objects":[]}]}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err = run.workflow.Apply(context.Background(), run.project, "M01", dir, stored.ID())
			if changed {
				if err == nil || run.workflow.store.Read(run.project, "M01").Status() != "ready" {
					t.Fatalf("старые опоры применены: %v", err)
				}
				if _, err := os.Stat(copyPath); err != nil {
					t.Fatalf("копия кандидата потеряна: %v", err)
				}
			} else {
				if err != nil || run.workflow.store.Read(run.project, "M01").Status() != "applied" {
					t.Fatalf("опоры не опубликованы: %v", err)
				}
				if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
					t.Fatalf("копия после фиксации не убрана: %v", err)
				}
			}
		})
	}
}
