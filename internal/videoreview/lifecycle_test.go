package videoreview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
)

// terminalOnCancel имитирует завершение агента между чтением его состояния и отменой.
// Снимок Cancel соответствует действительному контракту agents.Manager: готовое не меняется.
type terminalOnCancel struct {
	*fakeAgents
	status string
	answer string
}

func (f *terminalOnCancel) Cancel(id string) (agents.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job := f.jobs[id]
	job.Status, job.Result = f.status, f.answer
	return *job, nil
}

// TestCancelPreservesTerminalReview проверяет позднюю отмену до первого View с готовым ответом.
// Подставные кадры и агент не запускают процессы; повреждённый ответ проходит обычный ParseReport.
func TestCancelPreservesTerminalReview(t *testing.T) {
	for _, tc := range []struct {
		name, status, answer, expected string
		race                           bool
	}{
		{"готовый", "completed", reportJSON(), StatusCompleted, false},
		{"неверный-ответ", "completed", "{}", StatusFailed, false},
		{"ошибка-агента", "failed", "", StatusFailed, false},
		{"прерванный-агент", "interrupted", "", StatusFailed, false},
		{"потерянный-агент", "missing", "", StatusFailed, false},
		{"отменённый-агент", "cancelled", "", StatusCancelled, false},
		{"работающий-агент", "running", "", StatusCancelled, false},
		{"готовый-при-отмене", "completed", reportJSON(), StatusCompleted, true},
		{"неверный-при-отмене", "completed", "{}", StatusFailed, true},
		{"ошибка-при-отмене", "failed", "", StatusFailed, true},
		{"прерванный-при-отмене", "interrupted", "", StatusFailed, true},
		{"ещё-работает-при-отмене", "running", "", StatusRunning, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			review := h.service(nil)
			if tc.race {
				review.options.Agents = &terminalOnCancel{fakeAgents: h.agents, status: tc.status, answer: tc.answer}
			}
			if _, err := review.Start(h.project, h.directory); err != nil {
				t.Fatal(err)
			}
			h.wait(review, StatusRunning)
			if !tc.race {
				if tc.status == "missing" {
					h.agents.mu.Lock()
					delete(h.agents.jobs, h.agents.order[0])
					h.agents.mu.Unlock()
				} else {
					h.agents.update(0, func(job *agents.Job) { job.Status, job.Result = tc.status, tc.answer })
				}
			}
			view, err := review.Cancel(h.project, h.directory)
			if err != nil || view.Status != tc.expected || (view.Report != nil) != (tc.expected == StatusCompleted) {
				t.Fatalf("отмена потеряла итог: %+v, %v", view, err)
			}
			stored, err := read(h.directory)
			if err != nil || stored.status() != tc.expected {
				t.Fatalf("не сохранён итог: %+v, %v", stored, err)
			}
			if len(h.agents.starts) != 1 {
				t.Fatal("поздняя отмена повторно запустила агента")
			}
		})
	}
}

// TestReviewSelectionCleanup удаляет временные кадры и ссылки при отказах после Extract,
// сохраняя исходные материалы и чужие папки; новый запуск заменяет только прежний известный ID.
func TestReviewSelectionCleanup(t *testing.T) {
	for _, stage := range []string{"extract", "manifest", "brief", "source", "agent", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			h := newHarness(t)
			review := h.service(nil)
			var selection string
			extracted := make(chan struct{})
			if stage == "agent" {
				review.options.Agents = &reviewStartHook{fakeAgents: h.agents, fail: true}
			}
			review.options.Extract = func(ctx context.Context, input ExtractInput) (Manifest, error) {
				selection = input.Out
				manifest, err := h.extract(ctx, input)
				if err != nil {
					return manifest, err
				}
				switch stage {
				case "extract":
					return Manifest{}, errors.New("подставной отказ после публикации")
				case "manifest":
					manifest.SchemaVersion = 2
				case "source":
					writeFile(t, h.original, []byte("подставная замена источника"))
				case "cancel":
					close(extracted)
					<-ctx.Done()
					return manifest, ctx.Err()
				}
				return manifest, nil
			}
			if stage == "brief" {
				h.briefHook = func(string) (string, error) {
					return "", errors.New("подставной отказ контекста")
				}
			}
			foreign := filepath.Join(h.directory, reviewDir, "чужая-папка", "source.txt")
			writeFile(t, foreign, []byte("сохранить"))
			if _, err := review.Start(h.project, h.directory); err != nil {
				t.Fatal(err)
			}
			if stage == "cancel" {
				<-extracted
				if _, err := review.Cancel(h.project, h.directory); err != nil {
					t.Fatal(err)
				}
				review.Shutdown()
			} else {
				h.wait(review, StatusFailed)
			}
			review.wg.Wait()
			record, err := read(h.directory)
			if err != nil {
				t.Fatal(err)
			}
			if len(record.frames()) != 0 || len(record.imageHashes()) != 0 || record.duration() != nil {
				t.Fatal("остались ссылки на удалённые кадры")
			}
			if record.errorText() == nil {
				t.Fatal("потеряна причина отказа")
			}
			if selection != "" {
				if _, err := os.Stat(selection); !os.IsNotExist(err) {
					t.Fatalf("выборка не очищена: %v", err)
				}
			}
			if string(readFile(t, foreign)) != "сохранить" {
				t.Fatal("удалена чужая папка")
			}
			if len(h.agents.starts) != 0 {
				t.Fatal("ошибочная подготовка запустила агента")
			}
		})
	}
}

// TestReviewReplacementOwnsPreviousSelection проверяет передачу владения только после записи
// новой проверки: запрет projectfs не удаляет кадры прежнего готового отчёта.
func TestReviewReplacementOwnsPreviousSelection(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	complete(h, 0, reportJSON())
	h.wait(review, StatusCompleted)
	previous, err := read(h.directory)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(h.directory, reviewDir, previous.id())
	// Сверяем весь проект, пока следующий запуск ещё не заменил прежнюю выборку.
	t.Run("запрет записи", func(t *testing.T) {
		if files, err := os.ReadDir(old); err != nil || len(files) != 5 {
			t.Fatalf("до замены ожидались три кадра и две опоры, получено %v, %v", files, err)
		}
		golden.ExpectUnchanged(t, h.project)
		projectfs.SetWriteCheck("video-review-cleanup-test", func(root string) []string {
			if root == h.project {
				return []string{"подставной запрет публикации"}
			}
			return nil
		})
		t.Cleanup(func() { projectfs.SetWriteCheck("video-review-cleanup-test", nil) })
		if _, err := review.Start(h.project, h.directory); err == nil {
			t.Fatal("запрет публикации проигнорирован")
		}
		if len(h.toolCalls) != 3 || h.agents.attempts != 1 {
			t.Fatal("при запрете записи повторилась подготовка или запуск агента")
		}
	})
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	if len(h.toolCalls) != 6 || h.agents.attempts != 2 || len(h.agents.starts) != 2 {
		t.Fatal("ожидалась ровно одна повторная подготовка и передача агенту")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("прежняя выборка не удалена: %v", err)
	}
	current, err := read(h.directory)
	if err != nil {
		t.Fatal(err)
	}
	if current.id() == previous.id() {
		t.Fatal("новый запуск использовал прежний ID")
	}
	for _, frame := range current.frames() {
		if _, err := os.Stat(filepath.Join(h.directory, frame.Path)); err != nil {
			t.Fatal(err)
		}
	}
}

// reviewStartHook подставляет отказ старта или запрет записи сразу после передачи кадров агенту.
// Настоящий менеджер и процессы не используются, проверяется только граница владения выборкой.
type reviewStartHook struct {
	*fakeAgents
	fail             bool
	failAfterPublish bool
	before           func() error
	after            func()
}

func (f *reviewStartHook) Start(input agents.StartInput) (agents.Job, error) {
	if f.fail {
		return agents.Job{}, errors.New("подставной отказ запуска агента")
	}
	if f.before != nil {
		if err := f.before(); err != nil {
			return agents.Job{}, err
		}
	}
	if f.failAfterPublish {
		if err := input.BeforeStart("reserved-job"); err != nil {
			return agents.Job{}, err
		}
		return agents.Job{}, errors.New("подставной отказ истории после резервирования ID")
	}
	job, err := f.fakeAgents.Start(input)
	if f.after != nil {
		f.after()
	}
	return job, err
}

// TestReviewKeepsSelectionAfterAgentHandoff не удаляет используемые агентом изображения при
// позднем запрете записи: связь уже сохранена до старта, новый запуск запрещён живым агентом.
func TestReviewKeepsSelectionAfterAgentHandoff(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	review.options.Agents = &reviewStartHook{fakeAgents: h.agents, after: func() {
		projectfs.SetWriteCheck("video-review-handoff-test", func(root string) []string {
			if root == h.project {
				return []string{"подставной отказ записи после запуска"}
			}
			return nil
		})
	}}
	t.Cleanup(func() { projectfs.SetWriteCheck("video-review-handoff-test", nil) })
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	review.wg.Wait()
	if len(h.agents.starts) != 1 {
		t.Fatal("агент не получил выборку")
	}
	for _, image := range h.agents.starts[0].Images {
		if _, err := os.Stat(image); err != nil {
			t.Fatalf("используемое изображение удалено: %v", err)
		}
	}
	projectfs.SetWriteCheck("video-review-handoff-test", nil)
	if _, err := review.Start(h.project, h.directory); err == nil {
		t.Fatal("новая проверка запущена при работающем агенте")
	}
	for _, image := range h.agents.starts[0].Images {
		if _, err := os.Stat(image); err != nil {
			t.Fatal(err)
		}
	}
}

// TestReviewCleanupFailureRetainsOwner сохраняет прежний ID при отказе удаления части выборки.
// После устранения файлового запрета следующий запуск повторяет очистку того же владельца.
func TestReviewCleanupFailureRetainsOwner(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("Проверка отказа удаления требует файловых прав обычного пользователя Unix.")
	}
	h := newHarness(t)
	review := h.service(nil)
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	complete(h, 0, reportJSON())
	h.wait(review, StatusCompleted)
	before, err := read(h.directory)
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(h.directory, reviewDir, before.id(), "временно-недоступно")
	writeFile(t, filepath.Join(blocked, "кадр.txt"), []byte("подставной кадр"))
	if err := os.Chmod(blocked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) })
	if _, err := review.Start(h.project, h.directory); err == nil {
		t.Fatal("очистка вопреки запрету завершилась без ошибки")
	}
	after, err := read(h.directory)
	if err != nil || after.id() != before.id() {
		t.Fatalf("утрачен владелец оставшихся файлов: %v", err)
	}
	if after.status() != StatusFailed || len(after.frames()) != 0 || len(after.imageHashes()) != 0 || after.duration() != nil || after.doc.Value("report") != nil || after.errorText() == nil {
		t.Fatal("частичная очистка оставила готовый отчёт или ссылки на исчезнувшие кадры")
	}
	if len(h.agents.starts) != 1 {
		t.Fatal("агент запущен после отказа очистки")
	}
	if err := os.Chmod(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	if _, err := os.Stat(filepath.Dir(blocked)); !os.IsNotExist(err) {
		t.Fatalf("повтор не очистил прежнюю выборку: %v", err)
	}
}

// TestReviewStartUsesManagerBeforeProjectLock проверяет порядок замков подставным исполнителем:
// до входа в Start граница проекта свободна, а BeforeStart сохраняет связь до появления задания.
func TestReviewStartUsesManagerBeforeProjectLock(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	review.options.Agents = &reviewStartHook{fakeAgents: h.agents, before: func() error {
		free := make(chan struct{})
		go func() {
			lock := projectfs.LockProject(h.project)
			lock.Unlock()
			close(free)
		}()
		select {
		case <-free:
			return nil
		case <-time.After(time.Second):
			return errors.New("Start вызван под projectfs: обратный порядок замков")
		}
	}}
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusRunning)
	record, err := read(h.directory)
	if err != nil || record.jobID() == "" {
		t.Fatalf("связь до запуска не сохранена: %v", err)
	}
}

// TestReviewReservedIDIsNotHandoff очищает выборку, если BeforeStart сохранил ID,
// но менеджер отказал до запуска: назначенный ID не означает, что агент читает изображения.
func TestReviewReservedIDIsNotHandoff(t *testing.T) {
	h := newHarness(t)
	review := h.service(nil)
	review.options.Agents = &reviewStartHook{fakeAgents: h.agents, failAfterPublish: true}
	if _, err := review.Start(h.project, h.directory); err != nil {
		t.Fatal(err)
	}
	h.wait(review, StatusFailed)
	review.wg.Wait()
	record, err := read(h.directory)
	if err != nil {
		t.Fatal(err)
	}
	if record.jobID() != "" || len(record.frames()) != 0 || record.duration() != nil {
		t.Fatal("резервирование принято за передачу агенту")
	}
	if len(h.agents.starts) != 0 {
		t.Fatal("отказ истории запустил агента")
	}
	if _, err := os.Stat(filepath.Join(h.directory, reviewDir, record.id())); !os.IsNotExist(err) {
		t.Fatalf("выборка не очищена: %v", err)
	}
}
