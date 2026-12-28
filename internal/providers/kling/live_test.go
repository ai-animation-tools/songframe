package kling

import (
	"context"
	"fmt"
	"os"
	"testing"

	"songframe/internal/providers/kling/mcp"
)

// TestLiveFree — ручная живая проверка бесплатных операций против настоящего сервиса; по
// умолчанию пропускается. Запуск из отдельного профиля:
//
//	SONGFRAME_KLING_LIVE_STATE=<каталог профиля> go test -v -run TestLiveFree ./internal/providers/kling/
//
// Токены пишутся и читаются только в <каталог профиля>/providers/<id>/credentials.json; файлы
// официальных программ не используются. Для CN задайте SONGFRAME_KLING_LIVE_CN=1. Адрес Global — SONGFRAME_KLING_BASE_URL (по умолчанию
// https://kling.ai). Без сохранённого входа или с SONGFRAME_KLING_LIVE_LOGIN=1 сначала выполняется
// вход: адрес авторизации печатается в stderr, его открывает пользователь. Затем auth status,
// account и capabilities обоих видов — без загрузки опор и без генерации; Submit/Poll здесь не
// вызываются.
func TestLiveFree(t *testing.T) {
	state := os.Getenv("SONGFRAME_KLING_LIVE_STATE")
	if state == "" {
		t.Skip("живая проверка: задайте SONGFRAME_KLING_LIVE_STATE")
	}
	adapter := New(state)
	adapter.Client.Mainland = os.Getenv("SONGFRAME_KLING_LIVE_CN") == "1"
	ctx := context.Background()
	if adapter.Client.ReadCredentials() == nil || os.Getenv("SONGFRAME_KLING_LIVE_LOGIN") == "1" {
		result := adapter.Login(ctx, mcp.LoginOptions{ReadOnly: true, Report: func(line string) { fmt.Fprintln(os.Stderr, line) }})
		t.Logf("login: %s", dumps(t, result))
		if result.Value("ok") != true {
			t.Fatal("вход не выполнен")
		}
	}
	status := adapter.AuthStatus(ctx, mcp.CallTimeout)
	t.Logf("auth_status: %s", dumps(t, status))
	if status.Value("status") != "authenticated" {
		t.Fatal("вход не подтверждён")
	}
	account, err := adapter.Account(ctx, mcp.CallTimeout)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.Value("balance") == nil {
		t.Fatal("баланс не получен")
	}
	connection, err := adapter.Connection(ctx, mcp.CallTimeout)
	if err != nil || connection.Owner == "" {
		t.Fatal("не удалось подтвердить владельца")
	}
	t.Logf("%s: аккаунт и баланс подтверждены", connection.Route)
	for _, kind := range []string{"image", "video"} {
		report, err := adapter.Capabilities(ctx, kind, mcp.CallTimeout)
		if err != nil {
			t.Fatalf("capabilities %s: %v", kind, err)
		}
		reports, _ := report.Value("reports").([]any)
		if len(reports) == 0 || len(report.Value("problems").([]any)) != 0 {
			t.Fatalf("каталог %s неполный", kind)
		}
		t.Logf("%s: команд %d", kind, len(reports))
	}
}
