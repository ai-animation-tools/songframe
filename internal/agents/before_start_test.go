package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/projectfs"
)

// beforeStartAdapter завершает задание на подставной диагностике. Остальные методы не
// вызываются: проверка порядка запуска не требует CLI, процесса или сетевого обращения.
type beforeStartAdapter struct {
	Adapter
	check func() error
}

func (a beforeStartAdapter) Check(context.Context, Settings) (CheckResult, error) {
	return CheckResult{}, a.check()
}

// beforeStartManager готовит выбранного агента и оба маршрута запуска на синтетическом проекте.
// Адаптер намеренно останавливается до process.Run, проверяя сохранённый ID на входе в диагностику.
func beforeStartManager(t *testing.T, images bool, options Options) (*Manager, string, func(StartInput) (Job, error)) {
	t.Helper()
	local := t.TempDir()
	settings := NewSettingsStore(local)
	if _, err := settings.SaveAgent(&Settings{Provider: Codex}); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(settings, options)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := manager.ShutdownAndWait(ctx); err != nil {
			t.Error(err)
		}
	})
	if !images {
		return manager, local, manager.Start
	}
	directory := filepath.Join(local, "image-jobs", "candidate")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	return manager, local, func(input StartInput) (Job, error) {
		return manager.StartImages(input, directory, Settings{Provider: Codex})
	}
}

// TestManagerBeforeStartPersistsIDBeforeExecution доказывает постоянную связь с предложением
// до истории, журнала, started и даже диагностики адаптера для текстового и image-маршрута.
func TestManagerBeforeStartPersistsIDBeforeExecution(t *testing.T) {
	for _, images := range []bool{false, true} {
		t.Run(fmt.Sprintf("images=%t", images), func(t *testing.T) {
			project := testProject(t, "{}")
			journal := &recordingJournal{}
			var adapters atomic.Int32
			checked := make(chan string, 1)
			manager, local, start := beforeStartManager(t, images, Options{
				Journal: journal,
				Adapter: func(string) Adapter {
					adapters.Add(1)
					return beforeStartAdapter{check: func() error {
						var record struct {
							JobID string `json:"jobId"`
						}
						data, err := os.ReadFile(filepath.Join(project, "plan", "proposal.json"))
						if err == nil {
							err = json.Unmarshal(data, &record)
						}
						if err != nil {
							checked <- "ошибка чтения сохранённого ID: " + err.Error()
						} else {
							checked <- record.JobID
						}
						return errors.New("Подставная диагностика завершена без запуска CLI")
					}}
				},
			})
			log := watch(manager)
			callbackID := ""
			job, err := start(StartInput{Project: project, Task: "Задание", Prompt: "Предложение", BeforeStart: func(id string) error {
				callbackID = id
				if adapters.Load() != 0 || len(manager.jobs) != 0 || len(manager.running) != 0 || len(journal.begins) != 0 || len(NewHistory(local).Read()) != 0 {
					return errors.New("Задание опубликовано до сохранения ID")
				}
				return projectfs.WriteProjectJSON(project, "plan/proposal.json", map[string]string{"jobId": id})
			}})
			if err != nil {
				t.Fatal(err)
			}
			if callbackID != job.ID || !historyFile.MatchString("agent-"+job.ID+".json") {
				t.Fatalf("callback ID=%q, job ID=%q", callbackID, job.ID)
			}
			select {
			case id := <-checked:
				if id != job.ID {
					t.Fatalf("диагностика не увидела постоянный ID: %q, ожидается %q", id, job.ID)
				}
			case <-time.After(time.Second):
				t.Fatal("адаптер не вызван после сохранения ID")
			}
			log.wait(t)
			if jobs := NewHistory(local).Read(); len(jobs) != 1 || jobs[0].ID != job.ID {
				t.Fatalf("история задания: %+v", jobs)
			}
			journal.mu.Lock()
			begins := len(journal.begins)
			journal.mu.Unlock()
			if begins != 1 || adapters.Load() != 1 {
				t.Fatalf("журнал=%d, адаптеры=%d", begins, adapters.Load())
			}
		})
	}
}

// TestManagerBeforeStartFailureDoesNotPublishJob проверяет отказ до любой постоянной записи
// задания и события started; подставной адаптер не должен создаваться ни на одном маршруте.
func TestManagerBeforeStartFailureDoesNotPublishJob(t *testing.T) {
	for _, images := range []bool{false, true} {
		t.Run(fmt.Sprintf("images=%t", images), func(t *testing.T) {
			journal := &recordingJournal{}
			var adapters atomic.Int32
			manager, local, start := beforeStartManager(t, images, Options{Journal: journal, Adapter: func(string) Adapter {
				adapters.Add(1)
				return beforeStartAdapter{check: func() error { return errors.New("Нежелательный запуск") }}
			}})
			log := watch(manager)
			refused := errors.New("Предложение не удалось сохранить")
			callbackID := ""
			job, err := start(StartInput{Project: testProject(t, "{}"), Task: "Задание", Prompt: "Предложение", BeforeStart: func(id string) error {
				callbackID = id
				return refused
			}})
			if !errors.Is(err, refused) || job.ID != "" || callbackID == "" {
				t.Fatalf("job=%+v callback ID=%q err=%v", job, callbackID, err)
			}
			if jobs := manager.List(""); len(jobs) != 0 || len(NewHistory(local).Read()) != 0 || len(manager.running) != 0 {
				t.Fatalf("отказ оставил задание: %+v", jobs)
			}
			if _, ok := manager.Get(callbackID); ok {
				t.Fatal("отказанное задание доступно по ID")
			}
			if adapters.Load() != 0 || len(journal.begins) != 0 || len(journal.ends) != 0 || len(log.events) != 0 {
				t.Fatalf("отказ запустил побочные действия: адаптеры=%d begin=%d end=%d events=%v", adapters.Load(), len(journal.begins), len(journal.ends), log.events)
			}
		})
	}
}
