package mediarequest

import (
	"context"
	"time"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/toolrt"
)

// Connection фиксирует владельца оценки отдельно от неизменяемого request.json.
// У провайдеров без привязки к аккаунту остаётся нулевое значение.
func Connection(ctx context.Context, provider string) (mediaapi.OrderConnection, error) {
	adapter, _ := mediaadapters.Get(provider)
	reader, ok := adapter.(mediaapi.ConnectionReader)
	if !ok {
		return mediaapi.OrderConnection{}, nil
	}
	return reader.Connection(ctx, 30*time.Second)
}

type connectionKey struct{}

// WithConnection передаёт согласованное подключение в фоновое задание.
// Для этого не нужны аргумент команды или изменение контракта окна.
func WithConnection(ctx context.Context, connection mediaapi.OrderConnection) context.Context {
	return context.WithValue(ctx, connectionKey{}, connection)
}

// QuoteOwner возвращает привязку, уже проверенную перед вызовом cost_check.
func QuoteOwner(ctx context.Context) (string, bool) {
	connection, confirmed := ctx.Value(connectionKey{}).(mediaapi.OrderConnection)
	return connection.Owner, confirmed
}

type priceKey struct{}
type priceApproval struct{ info, membership string }

// WithPrice связывает основание показанной оценки с отправкой. В аргументы
// провайдера эти сведения не входят, даже если цена была неизвестна.
func WithPrice(ctx context.Context, info, membership string) context.Context {
	return context.WithValue(ctx, priceKey{}, priceApproval{info, membership})
}

// DraftRules отличает специальный режим съёмки от произвольного видео того же размера.
func DraftRules(request *toolrt.Dict) *mediaapi.VideoRules {
	a, _ := mediaadapters.Get(request.Value("provider"))
	provider, ok := a.(mediaapi.RulesProvider)
	if !ok {
		return nil
	}
	r := provider.RequestRules().Video
	p, _ := request.Value("parameters").(*toolrt.Dict)
	if r == nil || r.DraftModel == "" || request.Value("kind") != "video" || request.Value("model") != r.DraftModel || request.Value("command") != r.Command || p.Value("resolution") != "480p" {
		return nil
	}
	return r
}

// CheckFinal проверяет возможность перевода у владельца исходной работы до показа цены.
func CheckFinal(ctx context.Context, directory string) error {
	req, _, err := LoadAttempt(directory, true)
	if err != nil {
		return err
	}
	a, _ := mediaadapters.Get(req.Value("provider"))
	checker, ok := a.(mediaapi.FinalChecker)
	if !ok {
		return valueError("Сервис не поддерживает перевод черновика.")
	}
	return checker.CheckFinal(ctx, req)
}
