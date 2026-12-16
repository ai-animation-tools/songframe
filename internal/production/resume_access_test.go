package production_test

import (
	"context"
	"strings"
	"testing"

	"songframe/internal/agents"
	"songframe/internal/app"
	"songframe/internal/jobs"
	"songframe/internal/projectfile"
)

// После обрыва скачивания пользователь выбирает ручной способ для следующих видео.
// Получение прежнего заказа требует входа в исходный сервис и не меняет этот выбор.
func TestResumeAfterVideoProviderChange(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"fetch_errors":[1]}`)
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	done := e.wait(info)
	request := e.view().Request
	if done.Status != jobs.StatusFailed || request.AttemptStatus == nil || *request.AttemptStatus != "download_pending" || request.GenerationID == nil {
		t.Fatal(done.Log)
	}
	id := *request.GenerationID
	settings := switchVideoToManual(t, e.project)
	status := agents.Unauthenticated
	access := &agents.AccessChecker{
		Settings: agents.NewSettingsStore(t.TempDir()),
		ProviderAuth: func(_ context.Context, provider string) (agents.ProviderAuth, error) {
			if provider != "test" {
				t.Fatalf("проверен другой сервис: %s", provider)
			}
			return agents.ProviderAuth{Status: status}, nil
		},
	}
	bridge := app.NewProductionService(e.prod, access, nil, nil)
	calls := len(e.service.Calls(""))
	if _, err := bridge.Resume(t.Context(), e.project, e.pkg); err == nil || !strings.Contains(err.Error(), "Тестовый сервис") {
		t.Fatalf("ожидалась просьба войти в исходный сервис: %v", err)
	}
	status = agents.Authenticated
	resumed, err := bridge.Resume(t.Context(), e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(resumed); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	checkProviderCalls(t, e.service, calls, []string{"poll", "fetch"})
	if e.paid() != 1 || e.service.Calls("poll")[1].Value("generation_id") != id || e.view().Stage != "downloaded" {
		t.Fatal("не получен прежний заказ")
	}
	after, err := projectfile.ReadSettings(e.project)
	if err != nil || string(after.Generation) != string(settings.Generation) {
		t.Fatalf("изменились настройки: %v", err)
	}
}

// switchVideoToManual сохраняет новый способ через ту же форму настроек, что и приложение.
func switchVideoToManual(t *testing.T, project string) projectfile.Settings {
	t.Helper()
	projects := &app.ProjectService{}
	settings, err := projects.SaveSettings(project, projectfile.SettingsInput{
		Name: "Проверка", AnimaticVideo: "clip.mp4",
		Generation: []byte(`{"video":{"provider":"manual","provider_selected":true,
 "resolution":"1080p","aspect_ratio":"16:9","watermark":false,"duration_rule":"exact_window"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

// Смена способа после оценки по-прежнему запрещает новую отправку по прежнему согласию.
func TestSubmitAfterVideoProviderChange(t *testing.T) {
	e := newEnv(t, "test-video")
	quote := e.quote()
	view := e.view()
	switchVideoToManual(t, e.project)
	bridge := app.NewProductionService(e.prod, &agents.AccessChecker{Settings: agents.NewSettingsStore(t.TempDir())}, nil, nil)
	_, err := bridge.Submit(t.Context(), e.project, e.pkg, *view.Request.SHA256, view.DecisionToken, quote.Token, "")
	if err == nil || !strings.Contains(err.Error(), "Провайдер медиа изменился") || e.paid() != 0 {
		t.Fatalf("ожидался отказ до отправки: %v", err)
	}
}
