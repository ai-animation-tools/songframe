package productionworkflow

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/providers"
	"songframe/internal/providers/agentexec"
	"songframe/internal/providers/codex"
)

// publicationAgents наблюдает границу запуска существующей заглушки: предложение уже
// должно лежать на диске, а running ещё не попал в список заданий. CLI не запускается.
type publicationAgents struct {
	*imageAgents
	t       *testing.T
	observe func(jobID string, publish func(string) error) error
}

// wrap передаёт производственный callback заглушке без изменения порядка её запуска.
func (a *publicationAgents) wrap(input agents.StartInput) agents.StartInput {
	a.t.Helper()
	if input.BeforeStart == nil {
		a.t.Fatal("задание запрошено без постоянной записи перед запуском")
	}
	publish := input.BeforeStart
	input.BeforeStart = func(jobID string) error { return a.observe(jobID, publish) }
	return input
}

// Start проверяет текстовый путь описания и видеопромпта.
func (a *publicationAgents) Start(input agents.StartInput) (agents.Job, error) {
	return a.fakeAgents.Start(a.wrap(input))
}

// StartImages проверяет передачу callback через исполнителя провайдера и KeyframeImages.
func (a *publicationAgents) StartImages(input agents.StartInput, directory string, settings agents.Settings) (agents.Job, error) {
	return a.imageAgents.StartImages(a.wrap(input), directory, settings)
}

// publicationBlock — причина, которую шлюз должен передать без потерь.
const publicationBlock = "Тестовый отказ постоянной записи предложения."

// publicationPrevious сохраняет законченное предложение, которое не мешает новому запуску.
// При отказе его байты должны остаться прежними: ошибка запуска не равна отклонению предложения.
func publicationPrevious(t *testing.T, run *goldenRun, stage, directory, target string, hashes *dynvalue.Object) map[string][]byte {
	t.Helper()
	c, err := ReadContext(run.project, "M01", directory)
	if err != nil {
		t.Fatal(err)
	}
	stored := &Stored{Tree: dynvalue.NewObject()}
	proposal := proposalTree("previous-proposal", "", stage, "Сохранённый текст")
	proposal.Set("status", "failed")
	stored.Tree.Set("proposal", proposal)
	if directory == "" {
		stored.Tree.Set("packageDir", nil)
	} else {
		stored.Tree.Set("packageDir", directory)
	}
	stored.Tree.Set("target", target)
	stored.Tree.Set("hashes", hashes)
	stored.Tree.Set("rules", c.RulesFor(stage).Tree())
	if err := run.workflow.Store().Write(run.project, "M01", stored); err != nil {
		t.Fatal(err)
	}
	return treeBytes(t, run.project)
}

// publicationObserver включает отказ ровно при постоянной записи, после всех проверок
// подготовки. Успех проверяется внутри запуска, до добавления задания в fakeAgents.jobs.
func publicationObserver(t *testing.T, run *goldenRun, manager *publicationAgents, stage, directory, target string, hashes *dynvalue.Object, reject bool) *int {
	t.Helper()
	called := new(int)
	manager.observe = func(jobID string, publish func(string) error) error {
		*called++
		if len(manager.jobs) != 0 {
			t.Fatal("running зарегистрирован до постоянной записи предложения")
		}
		if reject {
			const owner = "test-production-start-publication"
			projectfs.SetWriteCheck(owner, func(root string) []string {
				if root == run.project {
					return []string{publicationBlock}
				}
				return nil
			})
			defer projectfs.SetWriteCheck(owner, nil)
			return publish(jobID)
		}
		if err := publish(jobID); err != nil {
			return err
		}
		stored := (Store{}).Read(run.project, "M01")
		if stored == nil {
			t.Fatal("перед running отсутствует читаемое предложение на диске")
		}
		if stored.ID() == "" || stored.ID() == "previous-proposal" || stored.JobID() != jobID || stored.Stage() != stage || stored.Status() != "running" {
			t.Fatalf("предложение перед запуском: %s", dynvalue.Stringify(stored.Tree))
		}
		if stored.PackageDir() != directory || stored.Target() != target || stored.ImageJob() != (stage == "frames") {
			t.Fatalf("пакет или вид предложения не соответствует запуску: %s", dynvalue.Stringify(stored.Tree))
		}
		// Файловый снимок снят до подготовки. Локальные объявления и образы добавляются
		// после получения фактических входов агента; их свежесть проверяют отдельные тесты.
		files := stored.Hashes().Clone()
		if stage == "description" || stage == "prompt" {
			if digest, ok := files.Value(capabilitiesSnapshotKey).(string); !ok || !sha256Pattern.MatchString(digest) {
				t.Fatal("перед running отсутствует снимок объявлений модели")
			}
			if files.Value(looksSnapshotKey) == dynvalue.Undefined {
				t.Fatal("перед running отсутствует снимок образов")
			}
		}
		files.Delete(capabilitiesSnapshotKey)
		files.Delete(looksSnapshotKey)
		if got := dynvalue.Stringify(files); got != dynvalue.Stringify(hashes) {
			t.Fatalf("потерян файловый снимок до запуска: %s; ожидался %s", got, dynvalue.Stringify(hashes))
		}
		if same, err := SameSnapshot(run.project, stored); err != nil || !same {
			t.Fatalf("снимок не соответствует входам: same=%v, err=%v", same, err)
		}
		if len(manager.jobs) != 0 {
			t.Fatal("running зарегистрирован внутри callback публикации")
		}
		return nil
	}
	return called
}

// publicationOutcome отличает отказ постоянной записи от раннего отказа подготовки:
// callback точно вызван, running отсутствует, прежнее предложение не перезаписано.
func publicationOutcome(t *testing.T, run *goldenRun, called *int, previous map[string][]byte, reject bool, err error) {
	t.Helper()
	if *called != 1 {
		t.Fatalf("callback вызван %d раз, ошибка: %v", *called, err)
	}
	if reject {
		var blocked *projectfs.BlockedError
		if !errors.As(err, &blocked) || blocked.Root != run.project || !slices.Equal(blocked.Problems, []string{publicationBlock}) || !strings.Contains(err.Error(), publicationBlock) {
			t.Fatalf("не возвращён отказ постоянной записи: %v", err)
		}
		if jobs := run.agents.List(run.project); len(jobs) != 0 {
			t.Fatalf("отказ оставил running: %+v", jobs)
		}
		if !reflect.DeepEqual(previous, treeBytes(t, run.project)) {
			t.Fatal("отказ изменил проект или прежнее предложение")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	jobs := run.agents.List(run.project)
	stored := run.workflow.Store().Read(run.project, "M01")
	if len(jobs) != 1 || jobs[0].Status != "running" || stored == nil || stored.JobID() != jobs[0].ID {
		t.Fatalf("запуск и постоянная запись разошлись: jobs=%+v, stored=%+v", jobs, stored)
	}
}

// TestProductionStartPublishesBeforeRunning покрывает обе текстовые ветки запуска:
// описание новой попытки и доработку видеопромпта существующего пакета.
func TestProductionStartPublishesBeforeRunning(t *testing.T) {
	for _, stage := range []string{"description", "prompt"} {
		for _, reject := range []bool{false, true} {
			name := stage + map[bool]string{false: "/published", true: "/write-rejected"}[reject]
			t.Run(name, func(t *testing.T) {
				run := ownRun(t)
				manager := &publicationAgents{imageAgents: &imageAgents{fakeAgents: run.agents}, t: t}
				run.workflow.options.Agents = manager
				input := StartInput{Project: run.project, Shot: "M01", Action: "prepare"}
				if stage == "prompt" {
					input.PackageDir = promptReady(t, run, 2)
					input.Action, input.Stage = "revise", &stage
					note := "Уточнить движение камеры."
					input.Note = &note
				}
				prepared, err := run.workflow.prepare(input)
				if err != nil {
					t.Fatal(err)
				}
				previous := publicationPrevious(t, run, stage, input.PackageDir, prepared.target, prepared.hashes)
				called := publicationObserver(t, run, manager, stage, input.PackageDir, prepared.target, prepared.hashes, reject)
				_, err = run.workflow.Start(context.Background(), input)
				if len(manager.starts) != 1 || len(manager.images) != 0 {
					t.Fatal("неверное число запусков текста")
				}
				publicationOutcome(t, run, called, previous, reject, err)
			})
		}
	}
}

// TestProductionFramesPublishBeforeRunning оставляет настоящий codex.ImageExecutor:
// callback обязан пережить Prepare/Submit и KeyframeImages вплоть до StartImages.
func TestProductionFramesPublishBeforeRunning(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(map[bool]string{false: "published", true: "write-rejected"}[reject], func(t *testing.T) {
			run := ownRun(t)
			manager := &publicationAgents{imageAgents: &imageAgents{fakeAgents: run.agents}, t: t}
			run.workflow.options.Agents = manager
			images := &KeyframeImages{LocalDir: run.local, Agents: manager}
			t.Cleanup(providers.RegisterAgent(providers.AgentAdapter{ID: "test-agent", Images: func(deps agentexec.Deps) agentexec.Executor {
				return codex.NewImages(deps)
			}}))
			run.workflow.options.Media = providers.NewLayer(providers.Options{Agents: agentexec.Deps{
				Images: images, Agent: func(string) (agents.Settings, error) { return agents.Settings{Provider: "codex"}, nil },
			}})
			c, err := ReadContext(run.project, "M01", "")
			if err != nil {
				t.Fatal(err)
			}
			seconds := math.Floor(c.Window) + 1
			view, err := run.workflow.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M01", Stage: "description",
				Description: "Лодка движется вдоль берега.", RequestSeconds: seconds, Keyframes: ownFrames(2, seconds)})
			if err != nil {
				t.Fatal(err)
			}
			directory := *view.PackageDir
			runTool(t, run.project, "shot_workflow", "decide", "--dir", directory, "--verdict", "approve")
			plan, err := run.workflow.planFrames(run.project, "M01", directory)
			if err != nil {
				t.Fatal(err)
			}
			previous := publicationPrevious(t, run, "frames", directory, directory, plan.hashes)
			called := publicationObserver(t, run, manager, "frames", directory, directory, plan.hashes, reject)
			_, err = run.workflow.GenerateFrames(context.Background(), run.project, "M01", directory)
			publicationOutcome(t, run, called, previous, reject, err)
			if len(manager.starts) != 0 || len(manager.images) != 1 || manager.images[0].input.BeforeStart == nil {
				t.Fatal("исполнитель не передал callback запуска опор")
			}
			if reject {
				if _, err := os.Stat(filepath.Clean(manager.images[0].workDir)); !os.IsNotExist(err) {
					t.Fatalf("отказ оставил рабочую папку незапущенного задания: %v", err)
				}
			}
		})
	}
}
