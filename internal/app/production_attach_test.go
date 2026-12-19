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
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/projectfile"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

// TestAttachResultOffline — после потери ответа без ID пользователь нашёл опору в истории.
// Выбранный файл становится кандидатом без проверки входа и обращения к сервису.
func TestAttachResultOffline(t *testing.T) {
	project, dir, provider := submittedImage(t, "stage-image-submitted-unknown", toolrt.NewDict())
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
	info, err := service.AttachResult(project, dir, []string{file}, false)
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

// submittedImage готовит копию заказа опоры с известным или потерянным ID и локальный сервис.
func submittedImage(t *testing.T, fixture string, config *toolrt.Dict) (string, string, *mediatest.Service) {
	t.Helper()
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	input := golden.Case{Dir: filepath.Join(root, "shot-workflow", fixture)}
	project := input.BuildProject(t)
	dir := filepath.Join(project, "plan", "batches", "M03-attempt-01")
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{"image"}, Paid: true}))
	provider, err := mediatest.New(t.TempDir(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(provider.Register())
	return project, dir, provider
}

// Заказ опоры принят до смены сервиса. Получение по его ID не требует запуска нового исполнителя.
func TestResumeImageAfterProviderChange(t *testing.T) {
	config, err := toolrt.LoadsJSON(`{"results":{"image":"original.png"}}`)
	if err != nil {
		t.Fatal(err)
	}
	project, dir, service := submittedImage(t, "stage-image-submitted", config.(*toolrt.Dict))
	if err := os.WriteFile(filepath.Join(service.Dir, "original.png"), mediatest.BuiltinPNG, 0600); err != nil {
		t.Fatal(err)
	}

	// Образцу перехода этапа достаточно ID. Для скачивания нужен и пустой список
	// оригиналов, который приложение создаёт при подготовке запроса.
	path := filepath.Join(dir, "image-01", "attempt.json")
	raw, err := toolrt.LoadJSONFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw.(*toolrt.Dict).Set("downloads", []any{})
	if err := toolrt.WriteJSONAtomic(path, raw); err != nil {
		t.Fatal(err)
	}
	projects := &ProjectService{}
	if _, err := projects.SaveSettings(project, projectfile.SettingsInput{
		Name: "Проверка", AnimaticVideo: "clip.mp4",
		Generation: []byte(`{"image":{"provider":"codex","provider_selected":true}}`),
	}); err != nil {
		t.Fatal(err)
	}
	access := &agents.AccessChecker{
		Settings: agents.NewSettingsStore(t.TempDir()),
		Check: func(context.Context, agents.Settings) (agents.CheckResult, error) {
			t.Fatal("запущена проверка нового исполнителя")
			return agents.CheckResult{}, nil
		},
		ProviderAuth: func(_ context.Context, id string) (agents.ProviderAuth, error) {
			if id != "test" {
				t.Fatalf("проверен другой сервис: %s", id)
			}
			return agents.ProviderAuth{Status: agents.Authenticated}, nil
		},
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	bridge := NewProductionService(production.New(production.Options{Jobs: manager}), access, nil, nil)
	info, err := bridge.Resume(t.Context(), project, dir)
	if err != nil {
		t.Fatal(err)
	}
	done, err := manager.Wait(t.Context(), info.ID)
	if err != nil || done.Status != jobs.StatusDone {
		t.Fatalf("%v: %s", err, done.Log)
	}
	view, err := production.ReadPackage(project, dir)
	if err != nil || view == nil || view.Request == nil || view.Stage != "image_downloaded" || len(view.Request.Downloads) != 1 {
		t.Fatalf("опора не получена: %v", err)
	}
	data, err := os.ReadFile(view.Request.Downloads[0])
	polls := service.Calls("poll")
	if err != nil || !bytes.Equal(data, mediatest.BuiltinPNG) || len(polls) != 1 || polls[0].Value("generation_id") != "g-1" || len(service.Calls("submit")) != 0 {
		t.Fatal("ожидался оригинал прежнего заказа без новой отправки")
	}
}

// Сервис завершил только две картинки из трёх. Утерянный ответ моделирует тот же
// образец, что и у полного заказа, но с исходным количеством вариантов, равным трём.
func TestPartialImageHistoryOffline(t *testing.T) {
	project, dir, provider := submittedImage(t, "stage-image-submitted-unknown", toolrt.NewDict())
	work := filepath.Join(dir, "image-01")
	request, state, err := mediarequest.LoadAttempt(work, false)
	if err != nil {
		t.Fatal(err)
	}
	request.Set("outputs", toolrt.NewInt(3))
	digest, err := requestsnapshot.Digest(request)
	if err != nil {
		t.Fatal(err)
	}
	state.Set("request_sha256", digest)
	workflowPath := filepath.Join(dir, "workflow.json")
	workflow, err := toolrt.LoadJSONFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	workflow.(*toolrt.Dict).Value("image_requests").([]any)[0].(*toolrt.Dict).Set("request_sha256", digest)
	if err := toolrt.WriteJSONAtomic(workflowPath, workflow); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]*toolrt.Dict{"request.json": request, "attempt.json": state} {
		if err := toolrt.WriteJSONAtomic(filepath.Join(work, name), value); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{filepath.Join(t.TempDir(), "one.png"), filepath.Join(t.TempDir(), "two.png")}
	for _, file := range files {
		if err := os.WriteFile(file, mediatest.BuiltinPNG, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewProductionService(production.New(production.Options{Jobs: manager}), nil, nil, nil)
	before, err := production.ReadPackage(project, dir)
	if err != nil || before == nil || before.Request == nil || before.Request.Outputs != 3 {
		t.Fatalf("нет исходного количества: %v", err)
	}
	job, err := service.AttachResult(project, dir, files, true)
	if err != nil {
		t.Fatal(err)
	}
	done, err := manager.Wait(t.Context(), job.ID)
	if err != nil || done.Status != jobs.StatusDone {
		t.Fatalf("не завершено: %v %s", err, done.Log)
	}
	view, err := production.ReadPackage(project, dir)
	if err != nil || view == nil || view.Stage != "image_downloaded" || view.Request == nil || view.Request.Outputs != 3 || len(view.Request.Downloads) != 2 || len(provider.Calls("")) != 0 {
		t.Fatalf("ожидались два результата из трёх без обращения в сервис: %v", err)
	}
}
