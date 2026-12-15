package agents

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediaproviders"
)

// ai.access: явный выбор до диагностики, независимость агента и провайдеров медиа, повторная
// проверка выбора после асинхронной диагностики.

func accessFixture(t *testing.T, agent *Settings) (*AccessChecker, string, *int) {
	t.Helper()
	local := t.TempDir()
	if agent != nil {
		data, _ := json.Marshal(map[string]any{"agent": agent})
		writeTestFile(t, filepath.Join(local, SettingsFile), data)
	}
	calls := 0
	checker := &AccessChecker{
		Settings: NewSettingsStore(local),
		Check: func(_ context.Context, config Settings) (CheckResult, error) {
			calls++
			return CheckResult{Availability: Available, Authorization: Authenticated, Message: "ok " + config.Model}, nil
		},
	}
	return checker, local, &calls
}

func pointer(text string) *string { return &text }

// Просмотр и прямой допуск независимо проверяют только выбранного исполнителя.
// Сообщение диагностики передаётся дословно и само по себе не даёт разрешения.
func checkAccessDecision(t *testing.T, checker *AccessChecker, project, kind string, want ExecutorAccess, calls *int) {
	t.Helper()
	tree := func(root string) string {
		t.Helper()
		digest, err := golden.TreeDigest(root)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	files, settings := tree(project), tree(checker.Settings.dir)
	checkEffects := func(step string, expectedCalls int) {
		t.Helper()
		if *calls != expectedCalls {
			t.Fatalf("%s %s: проверок входа %d, ожидалось %d", step, kind, *calls, expectedCalls)
		}
		if tree(project) != files || tree(checker.Settings.dir) != settings {
			t.Fatalf("%s %s: изменились файлы проекта или настройки", step, kind)
		}
	}
	access, err := checker.GetAccess(t.Context(), &project, kind)
	got := access.Agent
	if kind == KindVideo {
		got = access.Video
	}
	if err != nil || got.Selected != want.Selected || got.Provider == nil || *got.Provider != *want.Provider || got.Available != want.Available {
		t.Fatalf("доступ %s: %+v, ошибка %v", kind, got, err)
	}
	problem := ActionProblem(access, kind)
	if (problem == "") != want.Available {
		t.Fatalf("действие %s: причина запрета %q", kind, problem)
	}
	if got.Message != want.Message || (!want.Available && problem != want.Message) {
		t.Fatalf("искажена диагностика %s: %q, причина %q, ожидалось %q", kind, got.Message, problem, want.Message)
	}
	checkEffects("GetAccess", 1)
	err = checker.RequireAccess(t.Context(), &project, kind)
	if (err == nil) != want.Available {
		t.Fatalf("прямой допуск %s: %v", kind, err)
	}
	if err != nil && err.Error() != want.Message {
		t.Fatalf("причина отказа %s: %v, ожидалось %q", kind, err, want.Message)
	}
	checkEffects("RequireAccess", 2)
}

func TestAccessSelection(t *testing.T) {
	checker, _, calls := accessFixture(t, nil)
	access, err := checker.GetAccess(t.Context(), nil, "")
	if err != nil || access.Agent.Selected || access.Agent.Message != TextAgentRequired || access.Image.Message != textMediaImageRequired || access.Video.Message != textMediaVideoRequired || *calls != 0 {
		t.Fatalf("без выбора: %+v %v", access, err)
	}
	if ActionProblem(access, KindAgent) != TextAgentRequired || checker.AssertSelection(nil, KindAgent) == nil {
		t.Fatal("агент не выбран")
	}

	restore := mediaproviders.Register("test", mediaproviders.Info{Title: "Тест", Kinds: []string{mediaproviders.Video}})
	defer restore()
	checker, _, calls = accessFixture(t, &Settings{Provider: Codex, Model: "m"})
	checker.ProviderAuth = func(context.Context, string) (ProviderAuth, error) { return ProviderAuth{Status: Unauthenticated}, nil }
	project := testProject(t, `{"generation":{"image":{"provider":"codex","provider_selected":true},"video":{"provider":"test","provider_selected":true}}}`)
	access, err = checker.GetAccess(t.Context(), &project, "")
	if err != nil || !access.Agent.Available || access.Agent.Message != "ok m" || !access.Image.Available || access.Image.Message != "ok " ||
		*access.Video.Provider != "test" || access.Video.Available || access.Video.Message != textLoginRequired("Тест") {
		t.Fatalf("выбор: %+v %v", access, err)
	}
	// Одинаковые конфигурации проверяются один раз, разные — отдельно.
	if *calls != 2 {
		t.Fatalf("проверок %d", *calls)
	}
	if ActionProblem(access, KindAgent) != "" || ActionProblem(access, KindImage) != "" || ActionProblem(access, KindVideo) != textLoginRequired("Тест") {
		t.Fatal("ActionProblem")
	}
	checker.ProviderAuth = func(context.Context, string) (ProviderAuth, error) { return ProviderAuth{Status: Authenticated}, nil }
	access, _ = checker.GetAccess(t.Context(), &project, KindVideo)
	if !access.Video.Available || access.Video.Message != textLoginConfirmed("Тест") || access.Agent.Message != textAgentUnchecked || access.Image.Message != textProviderUnchecked {
		t.Fatalf("только видео: %+v", access)
	}
	// Намеренно оставляем текст сбоя при успехе, чтобы отделить его от решения.
	failure := errors.New("сбой входа")
	for _, allowed := range []bool{false, true} {
		authCalls := 0
		checker.ProviderAuth = func(_ context.Context, provider string) (ProviderAuth, error) {
			authCalls++
			if provider != "test" {
				t.Fatalf("проверяется другой провайдер: %s", provider)
			}
			if !allowed {
				return ProviderAuth{}, failure
			}
			return ProviderAuth{Status: Authenticated, Message: failure.Error()}, nil
		}
		want := ExecutorAccess{Provider: pointer("test"), Selected: true, Available: allowed, Message: failure.Error()}
		checkAccessDecision(t, checker, project, KindVideo, want, &authCalls)
		if *calls != 2 {
			t.Fatalf("при проверке видео повторно вызван агент, всего проверок %d", *calls)
		}
	}

	// Сохранённый provider без provider_selected — не выбор; неизвестный провайдер не проверяется.
	other := testProject(t, `{"generation":{"image":{"provider":"codex"},"video":{"provider":"unknown","provider_selected":true}}}`)
	access, _ = checker.GetAccess(t.Context(), &other, "")
	if access.Image.Selected || access.Video.Message != textProviderUnsupported || access.Video.Available {
		t.Fatalf("defaults: %+v", access)
	}
	if err := checker.RequireAccess(t.Context(), &other, KindImage); err == nil || err.Error() != textMediaImageRequired {
		t.Fatalf("RequireAccess image: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	access, err = checker.GetAccess(t.Context(), &missing, "")
	if err != nil || access.Agent.Selected || access.Agent.Message == "" || access.Agent.Message != access.Image.Message {
		t.Fatalf("ошибка чтения проекта: %+v %v", access, err)
	}
}

func TestRequireAccess(t *testing.T) {
	checker, _, _ := accessFixture(t, &Settings{Provider: Claude})
	project := testProject(t, `{}`)
	// Программа доступна в обоих случаях. Меняется только подтверждение входа.
	const message = "Войдите."
	for _, status := range []string{Unauthenticated, Authenticated} {
		calls := 0
		checker.Check = func(_ context.Context, config Settings) (CheckResult, error) {
			calls++
			if config.Provider != Claude {
				t.Fatalf("проверяется другой агент: %s", config.Provider)
			}
			return CheckResult{Availability: Available, Authorization: status, Message: message}, nil
		}
		want := ExecutorAccess{Provider: pointer(Claude), Selected: true, Available: status == Authenticated, Message: message}
		checkAccessDecision(t, checker, project, KindAgent, want, &calls)
	}
	checker, local, _ := accessFixture(t, &Settings{Provider: Codex})
	if err := checker.RequireAccess(t.Context(), &project, KindAgent); err != nil {
		t.Fatal(err)
	}
	// Смена агента во время диагностики отменяет разрешение.
	check := checker.Check
	checker.Check = func(ctx context.Context, config Settings) (CheckResult, error) {
		if _, err := NewSettingsStore(local).SaveAgent(&Settings{Provider: Codex, Model: "other"}); err != nil {
			t.Fatal(err)
		}
		return check(ctx, config)
	}
	if err := checker.RequireAccess(t.Context(), &project, KindAgent); err == nil || err.Error() != textSettingsChanged {
		t.Fatalf("смена настроек: %v", err)
	}
	checker.Check = func(context.Context, Settings) (CheckResult, error) {
		if _, err := NewSettingsStore(local).SaveAgent(nil); err != nil {
			t.Fatal(err)
		}
		return CheckResult{Availability: Available, Authorization: Authenticated}, nil
	}
	if err := checker.RequireAccess(t.Context(), &project, KindAgent); err == nil || err.Error() != TextAgentRequired {
		t.Fatalf("агент снят во время проверки: %v", err)
	}
	if ActionProblem(Access{Agent: ExecutorAccess{Provider: pointer(Codex), Selected: true}}, KindAgent) != textAvailableAgentRequired {
		t.Fatal("причина по умолчанию")
	}
	if ActionProblem(Access{}, KindVideo) != textAvailableVideoRequired || ActionProblem(Access{}, KindImage) != textAvailableImageRequired {
		t.Fatal("причина медиа по умолчанию")
	}
}
