package production_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/agents"
	"songframe/internal/app"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/projectfile"
	"songframe/internal/tools"
)

// После обрыва скачивания пользователь выбирает ручной способ для следующих видео.
// Получение прежнего заказа требует входа в исходный сервис и не меняет этот выбор.
func TestResumeAfterVideoProviderChange(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"fetch_errors":[1],"submit":{"credits_consumed":17}}`)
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
	page, err := production.SpendPageFor(e.project, nil)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, row := range page.Rows {
		if row.Shot == "M03" && row.Kind == "video" && row.Provider != nil && *row.Provider == "test" {
			count++
			if row.Amount == nil || *row.Amount != 17 || row.Estimated {
				t.Fatal("не сохранилось фактическое списание")
			}
		}
	}
	if count != 1 {
		t.Fatalf("записей оплаты после восстановления: %d", count)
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
	// Повторное предъявление того же согласия доменному сервису после отказа маршрута.
	if _, err := e.submit(quote, ""); !errors.Is(err, production.ErrQuoteRequired) || e.paid() != 0 {
		t.Fatal("согласие осталось действительным", err)
	}
}

// testConnection позволяет сменить вход без изменения цены и баланса сервиса.
type testConnection struct {
	*mediatest.Service
	current mediaapi.OrderConnection
}

func (s *testConnection) Connection(context.Context, time.Duration) (mediaapi.OrderConnection, error) {
	return s.current, nil
}

// Для очереди и немедленного заказа старое подтверждение нельзя использовать
// после смены аккаунта, даже если новая цена полностью совпадает.
func TestAccountChangeBurnsQuote(t *testing.T) {
	for _, stage := range []string{"request_choice", "ready"} {
		t.Run(stage, func(t *testing.T) {
			e := newEnv(t, "test-video")
			adapter := &testConnection{e.service, mediaapi.OrderConnection{Route: "route", Owner: "one"}}
			t.Cleanup(mediaadapters.Register("test", adapter))
			if stage == "ready" {
				if err := e.prod.Park(e.project, e.pkg); err != nil {
					t.Fatal(err)
				}
				e.pkg = filepath.Join(e.project, "plan", "awaiting", "M03")
			}
			quote := e.quote()
			adapter.current.Owner = "two"
			if _, err := e.submit(quote, ""); !errors.Is(err, mediaapi.ErrConnectionChanged) || e.paid() != 0 || e.view().Stage != stage || e.sha() != quote.RequestSha {
				t.Fatal("смена аккаунта не сохранила подготовленный запрос", err)
			}
			adapter.current.Owner = "one"
			if _, err := e.submit(quote, ""); !errors.Is(err, production.ErrQuoteRequired) || e.paid() != 0 {
				t.Fatal("старое согласие восстановилось", err)
			}
			info, err := e.submit(e.quote(), "")
			if err != nil {
				t.Fatal(err)
			}
			if done := e.wait(info); done.Status != jobs.StatusDone || e.paid() != 1 || attempt(t, e.pkg)["order_owner"] != "one" {
				t.Fatal(done.Log)
			}
		})
	}
}

// Закрытие приложения после watch оставляет скачанный файл на этапе submitted.
// При следующем открытии для перехода к приёмке не требуется доступ к аккаунту.
func TestDownloadedOrderWithoutLogin(t *testing.T) {
	e := newEnv(t, "test-video")
	e.prod = production.New(production.Options{Jobs: e.jobs, PricingFile: e.pricing, Run: func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		if name == "shot_workflow" && args[0] == "set-stage" && args[len(args)-1] == "downloaded" {
			return tools.Result{}, context.Canceled
		}
		return tools.RunContext(ctx, project, name, args)
	}})
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	if e.view().Stage != "submitted" || attempt(t, e.pkg)["status"] != "downloaded" {
		t.Fatal("не воспроизведено прерывание после скачивания")
	}
	calls := len(e.service.Calls(""))
	service := production.New(production.Options{Jobs: e.jobs})
	bridge := app.NewProductionService(service, &agents.AccessChecker{ProviderAuth: func(context.Context, string) (agents.ProviderAuth, error) {
		t.Fatal("запрошен вход для локального оригинала")
		return agents.ProviderAuth{}, nil
	}}, nil, nil)
	job, err := bridge.Resume(t.Context(), e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(job); done.Status != jobs.StatusDone || e.view().Stage != "downloaded" || len(e.service.Calls("")) != calls {
		t.Fatal(done.Log)
	}
}
