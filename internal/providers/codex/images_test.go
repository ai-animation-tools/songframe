package codex

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/mediaapi"
)

// TestCapabilities — возможности по диагностике программы и каталогу моделей.
func TestCapabilities(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 11, 4, 1, 2, 3, 4_000_000, time.UTC) }
	check := func(result agents.CheckResult, err error) func(context.Context) (agents.CheckResult, error) {
		return func(context.Context) (agents.CheckResult, error) { return result, err }
	}
	models := func(list []mediaapi.Model, err error) func(context.Context) ([]mediaapi.Model, error) {
		return func(context.Context) ([]mediaapi.Model, error) { return list, err }
	}
	row := ModelsFromCatalog([]agents.CodexModel{{Model: "gpt-image"}})
	cases := []struct {
		name      string
		options   ImageOptions
		available bool
		models    int
		problems  string
	}{
		{"ok", ImageOptions{Check: check(agents.CheckResult{Availability: agents.Available, Authorization: agents.Authenticated, Message: "ok"}, nil), Models: models(row, nil)}, true, 1, ""},
		{"unknown-auth", ImageOptions{Check: check(agents.CheckResult{Availability: agents.Available, Authorization: agents.AuthUnknown, Message: "Вход не проверен."}, nil), Models: models(nil, nil)}, true, 0, "Вход не проверен.|" + textModelsEmpty},
		{"catalog-failed", ImageOptions{Check: check(agents.CheckResult{Availability: agents.Available, Authorization: agents.Authenticated}, nil), Models: models(nil, errors.New("сбой"))}, true, 0, textModelsUnavailable},
		{"unauthenticated", ImageOptions{Check: check(agents.CheckResult{Availability: agents.Available, Authorization: agents.Unauthenticated, Message: "Войдите."}, nil), Models: models(row, nil)}, false, 0, "Войдите."},
		{"check-error", ImageOptions{Check: check(agents.CheckResult{}, errors.New("не запустился"))}, false, 0, "не запустился"},
	}
	for _, item := range cases {
		item.options.Now = now
		caps := NewImageExecutor(item.options).Capabilities(context.Background(), "/клип")
		if caps.Provider != ID || caps.Kind != Kind || caps.Available != item.available || len(caps.Models) != item.models ||
			strings.Join(caps.Problems, "|") != item.problems || caps.CheckedAt != "2026-11-04T01:02:03.004Z" || caps.GenerationVerified {
			t.Errorf("%s: %+v", item.name, caps)
		}
	}
	if string(row[0].Arguments) != "{}" || row[0].Command != "codex_exec" {
		t.Fatalf("модель каталога %+v", row[0])
	}
}

// imageStartStub считает обращения к запуску, в том числе отказ до создания задания.
type imageStartStub struct {
	calls atomic.Int32
	err   error
}

func (s *imageStartStub) Start(mediaapi.ImagesInput, ImagesRequest) (agents.Job, error) {
	s.calls.Add(1)
	return agents.Job{ID: "test-job"}, s.err
}

func (*imageStartStub) Collect(agents.Job) ([]mediaapi.FrameCandidate, error) {
	panic("сбор кандидатов в этом тесте не ожидается")
}

func (*imageStartStub) RequestSha(agents.Job) (string, error) {
	panic("чтение запроса задания в этом тесте не ожидается")
}

// TestSubmitConsumesPreparationAndPermit проверяет независимую одноразовость обеих сторон
// при параллельной отправке, ошибку Start и повтор с новым подтверждением.
func TestSubmitConsumesPreparationAndPermit(t *testing.T) {
	startErr := errors.New("подставной отказ запуска")
	for _, scenario := range []struct {
		name        string
		sharePermit bool
		startErr    error
	}{
		{name: "общая подготовка"},
		{name: "общее согласие", sharePermit: true},
		{name: "отказ запуска", startErr: startErr},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			project := t.TempDir()
			write(t, filepath.Join(project, "plan", "project.json"), []byte("{}"))
			stub := &imageStartStub{err: scenario.startErr}
			executor := NewImageExecutor(ImageOptions{Images: stub, Agent: func(string) (agents.Settings, error) {
				return agents.Settings{Provider: agents.Codex}, nil
			}})
			input := mediaapi.ImagesInput{Project: project, Frames: []mediaapi.FramePrompt{{ID: "K01", Prompt: "Лист бумаги на столе"}}}
			prepare := func() (*Prepared, *Permit) {
				t.Helper()
				prepared, err := executor.Prepare(input)
				if err != nil {
					t.Fatal(err)
				}
				return prepared, &Permit{RequestSha: prepared.RequestSha}
			}
			first, firstPermit := prepare()
			second, secondPermit := prepare()
			if scenario.sharePermit {
				secondPermit = firstPermit
			} else {
				second = first
			}
			start := make(chan struct{})
			outcomes := make(chan error, 2)
			submit := func(prepared *Prepared, permit *Permit) {
				<-start
				_, err := executor.Submit(prepared, permit)
				outcomes <- err
			}
			go submit(first, firstPermit)
			go submit(second, secondPermit)
			close(start)
			used, ran := 0, 0
			for range 2 {
				err := <-outcomes
				switch {
				case err != nil && err.Error() == textPreparationUsed:
					used++
				case err == scenario.startErr:
					ran++
				default:
					t.Fatalf("неожиданный итог отправки: %v", err)
				}
			}
			if used != 1 || ran != 1 || stub.calls.Load() != 1 {
				t.Fatalf("повтор %d, результат запуска %d, вызовов Start %d", used, ran, stub.calls.Load())
			}
			fresh, freshPermit := prepare()
			if _, err := executor.Submit(fresh, &Permit{RequestSha: "другой запрос"}); err == nil || err.Error() != textRequestChanged {
				t.Fatalf("отправка по чужому подтверждению: %v", err)
			}
			if _, err := executor.Submit(fresh, freshPermit); err != scenario.startErr || stub.calls.Load() != 2 {
				t.Fatalf("новая согласованная отправка: %v, вызовов Start %d", err, stub.calls.Load())
			}
		})
	}
}
