package mediaadapters

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers/kling"
	"songframe/internal/providers/kling/mcp"
	"songframe/internal/store"
	"songframe/internal/toolrt"
)

// StateDir — каталог состояния, в котором провайдеры хранят вход (`providers/<id>/`). По
// умолчанию — профиль приложения (SONGFRAME_LOCAL_DIR либо папка ОС); приложение подменяет
// его своим профилем при старте. Читается при каждом обращении: смена профиля не требует
// пересоздания таблицы.
var StateDir = func() (string, error) { return store.NewProfile(os.Getenv("SONGFRAME_LOCAL_DIR")).Path() }

// LoginBrowser открывает адрес авторизации для входа с OpenBrowser (CLI media_request login без
// --no-browser); nil — браузер не открывается. Приложение входит с OpenBrowser=false и открывает
// адрес само по строке AUTHORIZE_URL (internal/providers).
var LoginBrowser func(url string) error

// klingAdapter связывает таблицу с пакетом провайдера, не давая ему зависеть от таблицы, и
// приводит его ответы (словари toolrt.Dict) к типам контракта mediaapi. Клиент создаётся на каждый вызов
// по текущему StateDir: состояние входа живёт в файле, а не в памяти.
type klingAdapter struct{ id string }

var (
	_ mediaapi.SpecValidator        = klingAdapter{}
	_ mediaapi.PromptValidator      = klingAdapter{}
	_ mediaapi.FrozenFielder        = klingAdapter{}
	_ mediaapi.TaskTracer           = klingAdapter{}
	_ mediaapi.PromptWarningLimiter = klingAdapter{}
	_ mediaapi.Submitter            = klingAdapter{}
	_ mediaapi.Poller               = klingAdapter{}
	_ mediaapi.Fetcher              = klingAdapter{}
	_ mediaapi.CapabilitiesReporter = klingAdapter{}
	_ mediaapi.AccountReader        = klingAdapter{}
	_ mediaapi.PricingDataer        = klingAdapter{}
	_ mediaapi.InputNormalizer      = klingAdapter{}
	_ mediaapi.Loginer              = klingAdapter{}
	_ mediaapi.AuthStatusReader     = klingAdapter{}
	_ mediaapi.RulesProvider        = klingAdapter{}
	_ mediaapi.EnvironmentProvider  = klingAdapter{}
	_ mediaapi.AppearanceDescriber  = klingAdapter{}
	_ mediaapi.SavedLooks           = klingAdapter{}
)

// RequestRules — правила платного запроса Kling для слоя провайдеров приложения.
func (klingAdapter) RequestRules() mediaapi.RequestRules { return kling.RequestRules() }

// Environment — строка страницы «Инструменты»; название — из реестра провайдеров медиа.
func (k klingAdapter) Environment() mediaapi.Environment {
	info, _ := mediaproviders.Lookup(k.id)
	return kling.Environment(k.id, info.Title)
}

// client — адаптер Kling для текущего каталога состояния.
func (k klingAdapter) client() (*kling.Adapter, error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	adapter := kling.New(dir)
	adapter.Client.Mainland = k.id == mcp.ChinaID
	return adapter, nil
}

// failure переводит ошибки «запрос не отправлен» Kling в типы контракта: по ним общий цикл
// решает, что оплаты не было и попытку можно вернуть в prepared.
func failure(err error) error {
	var notSubmitted *kling.NotSubmittedError
	var rejected *kling.RejectedRequestError
	switch {
	case errors.As(err, &rejected):
		return &mediaapi.RejectedRequest{Message: rejected.Message}
	case errors.As(err, &notSubmitted):
		return &mediaapi.NotSubmitted{Message: notSubmitted.Message}
	}
	return err
}

func (klingAdapter) ValidateSpec(spec *toolrt.Dict) error {
	return (&kling.Adapter{}).ValidateSpec(spec)
}

func (klingAdapter) ValidatePrompt(prompt string) ([]string, error) {
	return (&kling.Adapter{}).ValidatePrompt(prompt), nil
}

func (klingAdapter) FrozenFields() *toolrt.Dict { return (&kling.Adapter{}).FrozenFields() }

func (klingAdapter) TaskTraceID() bool { return (&kling.Adapter{}).TaskTraceID() }

// PromptWarningChars — предел длины промпта Kling: длиннее него shot_workflow не утверждает видеопромпт.
func (klingAdapter) PromptWarningChars() int { return kling.PromptWarningChars }

func (k klingAdapter) PricingData() []byte {
	// У China Mainland пока известны только собственные фактические списания.
	if k.id == mcp.ChinaID {
		return []byte(`{"schema_version":1,"membership_required":true,"metered_slots":"^(video|motion)(_|$)","models":{}}`)
	}
	return (&kling.Adapter{}).PricingFile()
}

func (k klingAdapter) Submit(ctx context.Context, directory string, request, state *toolrt.Dict, timeout time.Duration) (mediaapi.SubmitResult, error) {
	adapter, err := k.client()
	if err != nil {
		// Профиль ещё не найден: провайдер и его платный вызов не создавались.
		return mediaapi.SubmitResult{}, &mediaapi.NotSubmitted{Message: err.Error()}
	}
	answer, err := adapter.Submit(ctx, directory, request, state, timeout)
	if err != nil {
		return mediaapi.SubmitResult{}, failure(err)
	}
	id, _ := answer.Value("generation_id").(string)
	return mediaapi.SubmitResult{GenerationID: id, CreditsConsumed: answer.Value("credits_consumed")}, nil
}

func (k klingAdapter) Poll(ctx context.Context, directory string, request, state *toolrt.Dict, timeout time.Duration) (mediaapi.PollResult, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.PollResult{}, err
	}
	answer, err := adapter.Poll(ctx, directory, request, state, timeout)
	if err != nil {
		return mediaapi.PollResult{}, err
	}
	status, _ := answer.Value("status").(string)
	result := mediaapi.PollResult{Status: status, ServiceStatus: answer.Value("service_status")}
	result.Draft, _ = answer.Value("draft").(*toolrt.Dict)
	if items, ok := answer.Value("outputs").([]any); ok {
		for _, item := range items {
			if url, ok := item.(string); ok {
				result.Outputs = append(result.Outputs, url)
			}
		}
	}
	return result, nil
}

func (k klingAdapter) Fetch(ctx context.Context, output, destination string) error {
	adapter, err := k.client()
	if err != nil {
		return err
	}
	return adapter.Fetch(ctx, output, destination)
}

func (k klingAdapter) Capabilities(ctx context.Context, kind string, timeout time.Duration) (*toolrt.Dict, error) {
	adapter, err := k.client()
	if err != nil {
		return nil, err
	}
	return adapter.Capabilities(ctx, kind, timeout)
}

// Connection получает обезличенную привязку заказа без данных профиля.
func (k klingAdapter) Connection(ctx context.Context, timeout time.Duration) (mediaapi.OrderConnection, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.OrderConnection{}, err
	}
	return adapter.Connection(ctx, timeout)
}

func (k klingAdapter) Account(ctx context.Context, timeout time.Duration) (mediaapi.Account, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.Account{}, err
	}
	answer, err := adapter.Account(ctx, timeout)
	if err != nil {
		return mediaapi.Account{}, err
	}
	result := mediaapi.Account{}
	result.Membership, _ = answer.Value("membership").(string)
	result.Source, _ = answer.Value("source").(string)
	switch balance := answer.Value("balance").(type) {
	case float64:
		result.Balance = &balance
	case toolrt.Int:
		if value, err := balance.Float(); err == nil {
			result.Balance = &value
		}
	}
	return result, nil
}

// NormalizeInputs раскрывает короткие флаги входов спецификации в слоты на месте.
func (k klingAdapter) NormalizeInputs(ctx context.Context, spec *toolrt.Dict, timeout time.Duration) error {
	adapter, err := k.client()
	if err != nil {
		return err
	}
	_, err = adapter.NormalizeInputs(ctx, spec, timeout)
	return err
}

func (k klingAdapter) Login(ctx context.Context, login mediaapi.LoginOptions) mediaapi.LoginResult {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.LoginResult{Message: err.Error()}
	}
	options := mcp.LoginOptions{Timeout: login.Timeout, Report: login.Report}
	if login.OpenBrowser {
		options.OpenBrowser = LoginBrowser
	}
	answer := adapter.Login(ctx, options)
	ok, _ := answer.Value("ok").(bool)
	message, _ := answer.Value("message").(string)
	return mediaapi.LoginResult{OK: ok, Message: message}
}

func (k klingAdapter) AuthStatus(ctx context.Context, timeout time.Duration) mediaapi.AuthStatus {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.AuthStatus{Status: "error", Message: err.Error()}
	}
	answer := adapter.AuthStatus(ctx, timeout)
	status, _ := answer.Value("status").(string)
	message, _ := answer.Value("message").(string)
	return mediaapi.AuthStatus{Status: status, Message: message}
}

// Appearance — способ передачи облика модели Kling по объявлению who_am_i.
func (klingAdapter) Appearance(kind, command string, arguments json.RawMessage) *mediaapi.Appearance {
	return kling.ModelAppearance(kind, command, arguments)
}

// SavedLookRules — ограничения элемента Kling.
func (klingAdapter) SavedLookRules() mediaapi.SavedLookRules { return kling.LookRules() }

// ListSavedLooks — аккаунт Kling и его элементы.
func (k klingAdapter) ListSavedLooks(ctx context.Context, timeout time.Duration) (mediaapi.SavedLookLibrary, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.SavedLookLibrary{}, err
	}
	return adapter.ListLooks(ctx, timeout)
}

// GetSavedLook — элемент аккаунта Kling целиком.
func (k klingAdapter) GetSavedLook(ctx context.Context, id string, timeout time.Duration) (mediaapi.SavedLookDetails, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.SavedLookDetails{}, err
	}
	return adapter.GetLook(ctx, id, timeout)
}

// CreateSavedLook — новый элемент Kling из снимков референса.
func (k klingAdapter) CreateSavedLook(ctx context.Context, draft mediaapi.SavedLookDraft, timeout time.Duration) (mediaapi.SavedLook, error) {
	adapter, err := k.client()
	if err != nil {
		return mediaapi.SavedLook{}, err
	}
	return adapter.CreateLook(ctx, draft, timeout)
}

// SavedLookMention — разметка элемента в промпте Kling.
func (klingAdapter) SavedLookMention(id string) string { return kling.LookMention(id) }

// SavedLookArgument — аргумент elements запроса видео Kling.
func (klingAdapter) SavedLookArgument(uses []mediaapi.SavedLookUse) (string, any) {
	return kling.LookArgument(uses)
}

// DeleteSavedLook — удаление элемента Kling; вызывается только после подтверждения пользователя.
func (k klingAdapter) DeleteSavedLook(ctx context.Context, id string, timeout time.Duration) error {
	adapter, err := k.client()
	if err != nil {
		return err
	}
	return adapter.DeleteLook(ctx, id, timeout)
}

// SnapshotWarnings — модельные предупреждения снимка принятого комплекта (lint_registry).
func (klingAdapter) SnapshotWarnings(snapshot *toolrt.Dict) ([]Warning, error) {
	items, err := kling.SnapshotWarnings(snapshot)
	if err != nil {
		return nil, err
	}
	result := make([]Warning, len(items))
	for index, item := range items {
		result[index] = Warning{Where: item[0], Message: item[1]}
	}
	return result, nil
}

// CheckFinal проверяет выбранную работу без отправки платного запроса.
func (k klingAdapter) CheckFinal(ctx context.Context, request *toolrt.Dict) error {
	a, err := k.client()
	if err != nil {
		return err
	}
	return a.CheckFinal(ctx, request)
}
