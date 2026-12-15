package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/projectfile"
	"songframe/internal/toolrt"
)

// TestAttachResultOffline — после потери ответа без ID пользователь нашёл опору в истории.
// Выбранный файл становится кандидатом без проверки входа и обращения к сервису.
func TestAttachResultOffline(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	input := golden.Case{Dir: filepath.Join(root, "shot-workflow", "stage-image-submitted-unknown")}
	project := input.BuildProject(t)
	dir := filepath.Join(project, "plan", "batches", "M03-attempt-01")
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{"image"}, Paid: true}))
	provider, err := mediatest.New(t.TempDir(), toolrt.NewDict())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(provider.Register())
	if _, err := projectfile.WriteSettings(project, projectfile.SettingsInput{
		Name: "Проверка", AnimaticVideo: "clip.mp4",
		Generation: []byte(`{"image":{"provider":"test","provider_selected":true}}`),
	}); err != nil {
		t.Fatal(err)
	}
	access := &agents.AccessChecker{Settings: agents.NewSettingsStore(t.TempDir()), ProviderAuth: func(context.Context, string) (agents.ProviderAuth, error) {
		t.Error("прикрепление местного файла запросило вход в сервис")
		return agents.ProviderAuth{Status: agents.Unauthenticated, Message: "Войдите."}, nil
	}}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewProductionService(production.New(production.Options{Jobs: manager}), access, nil, nil)
	file := filepath.Join(t.TempDir(), "frame.png")
	if err := os.WriteFile(file, mediatest.BuiltinPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := service.AttachResult(project, dir, []string{file})
	if err != nil {
		t.Fatal(err)
	}
	final, err := manager.Wait(t.Context(), info.ID)
	if err != nil || final.Status != jobs.StatusDone {
		t.Fatalf("прикрепление: %v %s", err, final.Log)
	}
	view, err := production.ReadPackage(project, dir)
	if err != nil || view == nil || view.Stage != "image_downloaded" || view.Request == nil || !view.Request.ManualResult || len(view.Request.Downloads) != 1 {
		t.Fatalf("ожидался кандидат опоры: %+v, %v", view, err)
	}
	data, err := os.ReadFile(view.Request.Downloads[0])
	if err != nil || !bytes.Equal(data, mediatest.BuiltinPNG) {
		t.Fatalf("оригинал не совпадает с выбранной картинкой: %v", err)
	}
	if calls := provider.Calls(""); len(calls) != 0 {
		t.Fatalf("обращений к сервису при прикреплении: %d", len(calls))
	}
}
