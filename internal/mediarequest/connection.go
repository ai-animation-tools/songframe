package mediarequest

import (
	"context"
	"time"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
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
