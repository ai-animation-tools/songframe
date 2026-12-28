package kling

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/toolrt"
)

// Connection использует тот же идентификатор who_am_i, что и библиотека образов.
// Область привязки — подключение. Повторный вход Global может сменить путь OAuth.
func (a *Adapter) Connection(ctx context.Context, timeout time.Duration) (mediaapi.OrderConnection, error) {
	return a.identify(ctx, a.Client.NewSession(timeout, nil))
}

func (a *Adapter) identify(ctx context.Context, call session) (mediaapi.OrderConnection, error) {
	account, err := lookAccount(ctx, call)
	if err != nil {
		return mediaapi.OrderConnection{}, err
	}
	digest := sha256.Sum256([]byte(a.Client.Provider() + "\x00" + account))
	return mediaapi.OrderConnection{Route: call.Resource(), Owner: hex.EncodeToString(digest[:])}, nil
}

// verifyOrder сверяет владельца в сеансе самого вызова. При получении после
// нового входа токен используется только на его собственном ресурсе.
// Для заказов без привязки достаточно номера, владельца им не назначаем.
func (a *Adapter) verifyOrder(ctx context.Context, call session, state *toolrt.Dict, sending bool) error {
	if !state.Has("order_owner") && !state.Has("order_route") {
		return nil
	}
	current, err := a.identify(ctx, call)
	if err != nil {
		return err
	}
	if current.Owner != state.Value("order_owner") || (sending && current.Route != state.Value("order_route")) {
		return mediaapi.ErrOrderOwner
	}
	return nil
}
