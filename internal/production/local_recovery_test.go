package production_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/app"
	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/productionworkflow"
	"songframe/internal/tools"
)

func interruptedOrder(t *testing.T, cfg string) *env {
	e := newEnv(t, "test-video")
	configure(t, e.service, cfg)
	job, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	done := e.wait(job)
	if done.Status != jobs.StatusFailed || e.paid() != 1 {
		t.Fatal(done.Log)
	}
	return e
}

// Файл из истории уже записан. Открытие результата после перезапуска не требует сети.
func TestFinishLocalHistory(t *testing.T) {
	e := interruptedOrder(t, `{"submit":"unknown"}`)
	file := filepath.Join(e.service.Dir, "video.mp4")
	calls := len(e.service.Calls(""))
	logins := 0
	access := &agents.AccessChecker{Settings: agents.NewSettingsStore(t.TempDir()), ProviderAuth: func(context.Context, string) (agents.ProviderAuth, error) {
		logins++
		return agents.ProviderAuth{Status: agents.Unauthenticated}, nil
	}}
	interrupted := production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, project, tool string, args []string) (tools.Result, error) {
		if tool == "media_request" && args[0] == "watch" {
			return tools.Result{}, errors.New("остановка после attach")
		}
		return tools.RunContext(ctx, project, tool, args)
	}})
	bridge := app.NewProductionService(interrupted, access, nil, nil)
	job, err := bridge.AttachResult(e.project, e.pkg, []string{file}, false)
	if err != nil {
		t.Fatal(err)
	}
	done := e.wait(job)
	v := e.view()
	if done.Status != jobs.StatusFailed || v.Stage != "submitted" || *v.Request.AttemptStatus != "downloaded" || !v.Request.ManualResult || len(v.Request.Downloads) != 1 || logins != 0 {
		t.Fatal(done.Log)
	}
	original := v.Request.Downloads[0]
	bridge = app.NewProductionService(e.prod, access, nil, nil)
	job, err = bridge.Resume(t.Context(), e.project, e.pkg)
	if err != nil {
		t.Errorf("локальное продолжение: %v", err)
	} else if done = e.wait(job); done.Status != jobs.StatusDone {
		t.Error(done.Log)
	}
	v = e.view()
	if v.Stage != "downloaded" || v.Pending() == nil || logins != 0 || len(e.service.Calls("")) != calls || e.paid() != 1 {
		t.Errorf("этап %s, проверок входа %d, отправок %d", v.Stage, logins, e.paid())
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(original)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("оригинал изменён")
	}
}

// После прерывания своего видео не нужен повторный выбор оригинала.
func TestFinishLocalOwnVideo(t *testing.T) {
	e := newEnv(t, "test-video")
	flow := app.NewProductionFlow(productionworkflow.New(productionworkflow.Options{IsScenarioApproved: func(string) bool { return true }}))
	interrupted := production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, project, tool string, args []string) (tools.Result, error) {
		if tool == "media_request" && args[0] == "watch" {
			return tools.Result{}, errors.New("остановка после attach-manual")
		}
		return tools.RunContext(ctx, project, tool, args)
	}})
	bridge := app.NewProductionService(interrupted, nil, nil, flow)
	file := filepath.Join(e.service.Dir, "video.mp4")
	start, err := bridge.AttachOwnVideo(t.Context(), e.project, "M03", production.ManualResult{File: file, Source: "Камера"}, production.OwnVideoGeneration{})
	if err != nil {
		t.Fatal(err)
	}
	e.pkg = start.PackageDir
	done := e.wait(start.Job)
	v := e.view()
	if done.Status != jobs.StatusFailed || v.Stage != "submitted" || !v.Request.OwnVideo || *v.Request.AttemptStatus != "downloaded" || len(v.Request.Downloads) != 1 {
		t.Fatal(done.Log)
	}
	bridge = app.NewProductionService(e.prod, nil, nil, flow)
	job, err := bridge.Resume(t.Context(), e.project, e.pkg)
	if err != nil {
		t.Errorf("завершение своего видео: %v", err)
	} else if done = e.wait(job); done.Status != jobs.StatusDone {
		t.Error(done.Log)
	}
	if v = e.view(); v.Stage != "downloaded" || v.Pending() == nil || e.paid() != 0 {
		t.Errorf("этап %s, отправок %d", v.Stage, e.paid())
	}
}

// Истёкший вход не мешает закончить возврат, который уже подтверждён и записан.
func TestFinishLocalReturn(t *testing.T) {
	e := interruptedOrder(t, `{"submit":"unknown"}`)
	status := agents.Authenticated
	access := &agents.AccessChecker{Settings: agents.NewSettingsStore(t.TempDir()), ProviderAuth: func(context.Context, string) (agents.ProviderAuth, error) {
		return agents.ProviderAuth{Status: status}, nil
	}}
	interrupted := production.New(production.Options{Jobs: e.jobs, Run: func(ctx context.Context, project, tool string, args []string) (tools.Result, error) {
		if tool == "shot_workflow" && args[0] == "ask" {
			return tools.Result{}, errors.New("остановка после решения")
		}
		return tools.RunContext(ctx, project, tool, args)
	}})
	bridge := app.NewProductionService(interrupted, access, nil, nil)
	err := bridge.MarkNotCreated(t.Context(), e.project, e.pkg)
	if err == nil || !e.view().Request.NotCreatedRecovery {
		t.Fatalf("нет незавершённого возврата: %v", err)
	}
	status = agents.Unauthenticated
	bridge = app.NewProductionService(e.prod, access, nil, nil)
	if err = bridge.MarkNotCreated(t.Context(), e.project, e.pkg); err != nil {
		t.Error(err)
	}
	v := e.view()
	if v.Request.NotCreatedRecovery || v.Pending() == nil || e.paid() != 1 {
		t.Errorf("не завершён возврат, отправок %d", e.paid())
	}
}
