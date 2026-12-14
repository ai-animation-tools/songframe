package tools_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediatest"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// TestPaidAttemptTools — media_request и cost_check подключены к реестру; вход к провайдеру
// (login, auth-status) выполняется без проекта, остальные действия требуют проекта до запуска.
func TestPaidAttemptTools(t *testing.T) {
	if !tools.Available("media_request") || !tools.Available("cost_check") {
		t.Fatal("инструменты платной попытки не зарегистрированы")
	}
	root := t.TempDir()
	t.Chdir(root)
	saved := tools.LocalDir
	tools.LocalDir = func() (string, error) {
		t.Fatal("доступ к профилю без проекта")
		return "", nil
	}
	defer func() { tools.LocalDir = saved }()

	// Проверяем передачу ошибки реестра, затем подключаем тот же ID и проверяем сам вызов.
	const provider = "nope"
	_, missing := mediaadapters.Lookup(provider)
	if !toolrt.Is(missing, toolrt.ValueError) || !strings.Contains(missing.Error(), toolrt.Repr(provider)) {
		t.Fatalf("ожидался отказ для неизвестного провайдера: %v", missing)
	}
	login := []string{"login", "--provider", provider}
	result, err := tools.Run("", "media_request", login)
	if err != nil || result.Code == nil || *result.Code != 1 || result.Stdout != "" ||
		result.Stderr != toolrt.TextMode(missing.Error()+"\n") {
		t.Fatalf("login без проекта: %+v, %v", result, err)
	}
	wantLogin := toolcli.Record("ok", true, "message", "Вход выполнен")
	service, err := mediatest.New(t.TempDir(), toolcli.Record(
		"login", wantLogin,
		"auth_status", toolcli.Record("status", "authenticated"),
	))
	if err != nil {
		t.Fatal(err)
	}
	defer mediaadapters.Register(provider, mediatest.WithAuth{Service: service})()
	result, err = tools.Run("", "media_request", login)
	answer, parseErr := toolrt.LoadsJSON(result.Stdout)
	if err != nil || result.Code == nil || *result.Code != 0 || result.Stderr != "" || parseErr != nil ||
		!toolrt.Equal(answer, wantLogin) {
		t.Fatalf("не передан ответ входа: %+v, %v, %v", result, err, parseErr)
	}
	result, err = tools.Run("", "media_request", []string{"auth-status", "--provider", provider})
	if err != nil || result.Code == nil || *result.Code != 0 || result.Stderr != "" || result.Stdout != toolrt.TextMode("authenticated\n") {
		t.Fatalf("проверка входа без проекта: %+v, %v", result, err)
	}
	before := golden.TreeFiles(t, service.Dir)
	for _, args := range [][]string{
		{"status", "--work-dir", "x"},
		{"submit", "--work-dir", "x", "--confirm", "unused"},
		{"check", "--work-dir", "x"},
	} {
		name := "media_request"
		if args[0] == "check" {
			name = "cost_check"
		}
		result, err := tools.Run("", name, args)
		if err != nil || result.Code == nil || *result.Code != 2 || result.Stdout != "" || strings.TrimSpace(result.Stderr) == "" {
			t.Fatalf("%s %s без проекта: %+v, %v", name, args[0], result, err)
		}
	}
	if calls := service.Calls(""); len(calls) != 2 || calls[0].Value("action") != "login" ||
		calls[0].Value("open_browser") != true || calls[1].Value("action") != "auth_status" {
		t.Fatalf("ожидались только вход и проверка входа, вызовов: %d", len(calls))
	}
	if !reflect.DeepEqual(before, golden.TreeFiles(t, service.Dir)) || len(golden.TreeFiles(t, root)) != 0 {
		t.Fatal("инструмент без проекта изменил файлы")
	}
}

// TestPaidAttemptStateDir — cost_check learn пишет наблюдение в каталог состояния Go-профиля
// (LocalDir); отменённый запуск возвращает Code nil.
func TestPaidAttemptStateDir(t *testing.T) {
	project := t.TempDir()
	work := filepath.Join(project, "plan", "batches", "M32-attempt-01", "request")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(work, "request.json"):    `{"schema_version": 1, "kind": "video", "provider": "test", "model": "m", "parameters": {"duration": 5, "resolution": "1080p"}, "outputs": 1}`,
		filepath.Join(work, "attempt.json"):    `{"status": "downloaded", "credits_consumed": 40}`,
		filepath.Join(project, "pricing.json"): `{"schema_version": 1, "models": {}, "observed": []}`,
	}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Register()()
	state := t.TempDir()
	saved := tools.LocalDir
	tools.LocalDir = func() (string, error) { return state, nil }
	defer func() { tools.LocalDir = saved }()
	result, err := tools.Run(project, "cost_check", []string{"learn", "--work-dir", work, "--pricing", filepath.Join(project, "pricing.json")})
	if err != nil || result.Code == nil || *result.Code != 0 {
		t.Fatalf("cost_check learn: %+v, %q, %v", result, result.Stderr, err)
	}
	if _, err := os.Stat(filepath.Join(state, "providers", "test", "pricing-observations.json")); err != nil {
		t.Fatalf("наблюдение не записано в каталог состояния: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = tools.RunContext(ctx, project, "media_request", []string{"status", "--work-dir", work})
	if err != nil || result.Code != nil {
		t.Fatalf("отменённый запуск: %+v, %v", result, err)
	}
}
