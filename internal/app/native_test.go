package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"songframe/internal/diagnostics"
	"songframe/internal/scenarioworkflow"
)

// TestNativePreviewLifecycle проверяет реальные переходы сервиса без зависимости от оконного менеджера.
func TestNativePreviewLifecycle(t *testing.T) {
	service, err := NewNativeService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer service.ServiceShutdown()
	service.validMediaURL = func(value string) bool { return value == "http://127.0.0.1:1234/media/1/трек.mp3" }
	var events []string
	service.emit = func(name string, _ any) { events = append(events, name) }
	opened, closed, focused := 0, 0, 0
	var onClose func()
	service.openWindow = func(input PreviewInput, callback func()) (func(), func(), error) {
		opened++
		onClose = callback
		// Модель доступна ещё до возврата фабрики окна, когда renderer уже может вызвать binding.
		if got, err := service.Preview(input.Session); err != nil || *got != input {
			t.Fatalf("модель раннего renderer: %+v %v", got, err)
		}
		return func() { closed++; callback() }, func() { focused++ }, nil
	}
	input := PreviewInput{Session: "песня 1", MediaURL: "http://127.0.0.1:1234/media/1/трек.mp3", Title: "Просмотр"}
	if err := service.OpenPreview(input); err != nil {
		t.Fatal(err)
	}
	if err := service.OpenPreview(input); err != nil {
		t.Fatal(err)
	}
	if opened != 1 || focused != 1 {
		t.Fatalf("повтор создал окно: opened=%d focused=%d", opened, focused)
	}
	if err := service.PreviewReady(input.Session); err != nil {
		t.Fatal(err)
	}
	if err := service.PreviewReady(input.Session); err != nil {
		t.Fatal(err)
	}
	if err := service.ClosePreview(input.Session); err != nil {
		t.Fatal(err)
	}
	if err := service.ClosePreview(input.Session); err != nil {
		t.Fatal(err)
	}
	if closed != 1 || strings.Join(events, ",") != "preview:ready,preview:closed" {
		t.Fatalf("неверная очистка: closed=%d events=%v", closed, events)
	}
	if _, err := service.Preview(input.Session); err == nil {
		t.Fatal("закрытая модель осталась")
	}
	if err := service.PreviewReady(input.Session); err == nil {
		t.Fatal("закрытая модель сообщила готовность")
	}
	if err := service.OpenPreview(input); err != nil {
		t.Fatal(err)
	}
	previousOnClose := onClose
	if err := service.ClosePreview(input.Session); err != nil {
		t.Fatal(err)
	}
	if err := service.OpenPreview(input); err != nil {
		t.Fatal(err)
	}
	previousOnClose()
	if _, err := service.Preview(input.Session); err != nil {
		t.Fatal("позднее закрытие прежнего окна удалило новое")
	}
}

// TestNativePreviewRejectsUnregisteredURL не позволяет обойти регистрацию медиа через preview.
func TestNativePreviewRejectsUnregisteredURL(t *testing.T) {
	service, err := NewNativeService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer service.ServiceShutdown()
	service.validMediaURL = func(string) bool { return false }
	if err := service.OpenPreview(PreviewInput{Session: "1", MediaURL: "https://example.com/video"}); err == nil {
		t.Fatal("неподтверждённый URL принят")
	}
}

// TestNativePreviewCloseDuringCreate проверяет закрытие владельца, пока система ещё создаёт окно.
func TestNativePreviewCloseDuringCreate(t *testing.T) {
	service, err := NewNativeService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer service.ServiceShutdown()
	service.validMediaURL = func(string) bool { return true }
	closed := 0
	service.openWindow = func(input PreviewInput, callback func()) (func(), func(), error) {
		service.ClosePreview(input.Session)
		return func() { closed++; callback() }, func() {}, nil
	}
	if err := service.OpenPreview(PreviewInput{Session: "1", MediaURL: "local"}); err != nil {
		t.Fatal(err)
	}
	if closed != 1 {
		t.Fatalf("незавершённое окно не закрыто: %d", closed)
	}
	if _, err := service.Preview("1"); err == nil {
		t.Fatal("удалённая сессия восстановлена")
	}
}

// TestDialogOptions сохраняет фильтры, множественный выбор и отдельный режим папок.
func TestDialogOptions(t *testing.T) {
	input := &PickOptions{Title: "Песня", Multiple: true, Filters: []PickFilter{{Name: "Звук", Extensions: []string{"mp3", ".wav"}}}}
	files, err := dialogOptions(input, false)
	if err != nil {
		t.Fatal(err)
	}
	if !files.CanChooseFiles || files.CanChooseDirectories || !files.AllowsMultipleSelection || files.Filters[0].Pattern != "*.mp3;*.wav" {
		t.Fatalf("опции файлов: %+v", files)
	}
	folder, err := dialogOptions(input, true)
	if err != nil {
		t.Fatal(err)
	}
	if folder.CanChooseFiles || !folder.CanChooseDirectories || folder.AllowsMultipleSelection {
		t.Fatalf("опции папки: %+v", folder)
	}
	if _, err := dialogOptions(&PickOptions{Filters: []PickFilter{{Extensions: []string{"mp3;*"}}}}, false); err == nil {
		t.Fatal("инъекция фильтра принята")
	}
}

// TestFileDialogSelectionContract подставляет ответы файловых диалогов без запуска Wails.
// Отказ и отмена не регистрируют путь и не создают диагностический отчёт.
func TestFileDialogSelectionContract(t *testing.T) {
	failure := errors.New("dialog failed after message: cancelled by user")
	for _, mode := range []struct {
		name     string
		err      error
		selected bool
		wantErr  error
	}{
		{name: "пустой выбор"},
		{name: "отмена Windows", err: errors.New("cancelled by user"), selected: true},
		{name: "ошибка", err: failure, selected: true, wantErr: failure},
		{name: "путь выбран", selected: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			dir := t.TempDir()
			service, err := NewNativeService(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = service.ServiceShutdown() })
			path := filepath.Join(dir, "отчёт.txt")
			second := filepath.Join(dir, "другой.txt")
			single := ""
			var many []string
			if mode.selected {
				single, many = path, []string{second, path}
			}
			service.promptOpen = func(*application.OpenFileDialogOptions) (string, error) { return single, mode.err }
			service.promptOpenMany = func(*application.OpenFileDialogOptions) ([]string, error) { return many, mode.err }
			service.promptSave = func(*application.SaveFileDialogOptions) (string, error) { return single, mode.err }
			var registered []string
			service.allowFile = func(path string) { registered = append(registered, path) }
			chosen := mode.selected && mode.err == nil

			for _, action := range []struct {
				name string
				call func() (*string, error)
			}{
				{"папка", func() (*string, error) { return service.PickFolder(nil) }},
				{"компонент", func() (*string, error) { return service.PickComponentFile("ffmpeg") }},
				{"отчёт", service.SaveReport},
			} {
				t.Run(action.name, func(t *testing.T) {
					got, err := action.call()
					if err != mode.wantErr || (got != nil) != chosen || (got != nil && *got != path) {
						t.Fatalf("выбор пути: %v, %v", got, err)
					}
				})
			}
			for _, multiple := range []bool{false, true} {
				got, err := service.PickFiles(&PickOptions{Multiple: multiple})
				if err != mode.wantErr || (err == nil && got == nil) {
					t.Fatalf("выбор файлов: %v, %v", got, err)
				}
				var want []string
				if chosen {
					want = []string{path}
					if multiple {
						want = many
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("выбор файлов: %v, ожидалось %v", got, want)
				}
			}
			_, statErr := os.Stat(path)
			if chosen {
				if statErr != nil || !slices.Equal(registered, []string{path, second, path}) {
					t.Fatalf("запись отчёта: %v, зарегистрировано: %v", statErr, registered)
				}
			} else if !os.IsNotExist(statErr) || len(registered) != 0 {
				t.Fatalf("побочные эффекты отказа или отмены: %v, %v", statErr, registered)
			}
		})
	}
}

// TestSaveAdviceDialogSelectionContract проверяет публичный сценарий экспорта на готовом синтетическом совете.
func TestSaveAdviceDialogSelectionContract(t *testing.T) {
	project := t.TempDir()
	advice := filepath.Join(project, filepath.FromSlash(scenarioworkflow.AdvicePath))
	if err := os.MkdirAll(filepath.Dir(advice), 0o755); err != nil {
		t.Fatal(err)
	}
	record := `{"schemaVersion":1,"status":"ready","entities":[],"report":{"schemaVersion":1,"summary":"Снимите глиняный чайник крупным планом.","items":[]}}`
	if err := os.WriteFile(advice, []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	service := NewScenarioWorkflowService(scenarioworkflow.New(scenarioworkflow.Options{LocalDir: t.TempDir(), Agents: noAgents{}}))
	path := filepath.Join(t.TempDir(), "совет.md")
	failed := errors.New("файловый диалог недоступен")
	for _, mode := range []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "отмена", err: errors.New("cancelled by user")},
		{name: "ошибка", err: failed, wantErr: failed},
		{name: "запись"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			service.saveDialog = func(application.Window) (string, error) { return path, mode.err }
			got, err := service.SaveAdvice(context.Background(), project)
			if err != mode.wantErr {
				t.Fatalf("сохранение совета: %v", err)
			}
			body, readErr := os.ReadFile(path)
			if mode.err != nil {
				if got != nil || !os.IsNotExist(readErr) {
					t.Fatalf("файл после отказа или отмены: %v, %v", got, readErr)
				}
				return
			}
			if got == nil || *got != path || readErr != nil || !strings.Contains(string(body), "глиняный чайник") {
				t.Fatalf("итог экспорта: %v, %q, %v", got, body, readErr)
			}
		})
	}
}

// TestNotificationTarget проверяет передачу проекта и маршрута без произвольной навигации.
func TestNotificationTarget(t *testing.T) {
	service, err := NewNativeService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer service.ServiceShutdown()
	var received NotificationTarget
	service.emit = func(name string, data any) {
		if name != "notifications:open" {
			t.Fatal(name)
		}
		received = data.(NotificationTarget)
	}
	input := NotificationTarget{Project: t.TempDir(), Route: "/project/timing"}
	if err := service.RouteNotification(input); err != nil {
		t.Fatal(err)
	}
	if received != input {
		t.Fatalf("потерян адрес: %+v", received)
	}
	input.Route = "javascript:alert(1)"
	if err := service.RouteNotification(input); err == nil {
		t.Fatal("произвольный маршрут принят")
	}
}

// TestNativeDiagnosticsRecoversAfterUnavailableProfile сохраняет запуск GUI при ошибке диска.
// Повторная операция после исправления пути начинает диагностику без перезапуска приложения.
func TestNativeDiagnosticsRecoversAfterUnavailableProfile(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "профиль")
	if err := os.WriteFile(profile, []byte("не каталог"), 0600); err != nil {
		t.Fatal(err)
	}
	service, err := NewNativeService(profile)
	if err != nil || service == nil {
		t.Fatalf("ошибка диагностики остановила приложение: %v", err)
	}
	defer service.ServiceShutdown()
	if _, err := service.CrashNotice(); err == nil {
		t.Fatal("ошибка профиля скрыта от интерфейса")
	}
	if err := os.Remove(profile); err != nil {
		t.Fatal(err)
	}
	if notice, err := service.CrashNotice(); err != nil || notice != nil {
		t.Fatalf("профиль не восстановился: %+v %v", notice, err)
	}
	if err := service.ReportRendererError(diagnostics.RendererErrorReport{Kind: "error", Message: "после восстановления"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(profile, "logs", "app.log")); err != nil {
		t.Fatal(err)
	}
}

// TestRevisionClose проверяет синхронный запрет, повтор после отказа и
// свободный проход повторного закрытия только после подтверждения записи.
func TestRevisionClose(t *testing.T) {
	service := &NativeService{}
	requests := 0
	closeWindow := func(cancel bool, want int) {
		t.Helper()
		event := application.NewWindowEvent()
		service.beforeClose(event, func() { requests++ })
		if event.IsCancelled() != cancel || requests != want {
			t.Fatalf("отмена %v, запросов %d", event.IsCancelled(), requests)
		}
	}
	closeWindow(false, 0)
	service.GuardClose(true)
	service.FinishClose(true)
	closeWindow(true, 1)
	closeWindow(true, 1)
	service.FinishClose(false)
	closeWindow(true, 2)
	service.FinishClose(true)
	closeWindow(false, 2)
	service.GuardClose(true)
	service.GuardClose(false)
	closeWindow(false, 2)
}
