package kling

import (
	"context"
	"strconv"
	"time"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolregex"
	"songframe/internal/toolrt"
)

var (
	balanceKey       = toolregex.MustCompile(`credit|balance|remain|point`, toolregex.IgnoreCase)
	preferredBalance = toolregex.MustCompile(`remain|available|balance|left`, toolregex.IgnoreCase)
)

// BalanceField — числовое поле остатка в ответе аккаунта: путь вида «credits.remaining» и
// значение как float.
type BalanceField struct {
	Name  string
	Value float64
}

// FindBalance — числовые поля, имя которых похоже на остаток
// (credit, balance, remain, point), при обходе в глубину; сам ответ не сохраняется. Ошибка —
// OverflowError для целого вне float.
func FindBalance(value any, path string) ([]BalanceField, error) {
	found := []BalanceField{}
	switch item := value.(type) {
	case *toolrt.Dict:
		for _, key := range item.Keys() {
			name := key
			if path != "" {
				name = path + "." + key
			}
			field := item.Value(key)
			_, isBool := field.(bool)
			_, matched := balanceKey.Search(key)
			if toolrt.IsNumber(field) && !isBool && matched {
				number, err := toolrt.Float(field)
				if err != nil {
					return nil, err
				}
				found = append(found, BalanceField{name, number})
				continue
			}
			nested, err := FindBalance(field, name)
			if err != nil {
				return nil, err
			}
			found = append(found, nested...)
		}
	case []any:
		for index, element := range item {
			nested, err := FindBalance(element, path+"["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			found = append(found, nested...)
		}
	}
	return found, nil
}

// accountResult — {"balance", "source"} account().
func accountResult(balance any, source string) *toolrt.Dict {
	result := toolrt.NewDict()
	result.Set("balance", balance)
	result.Set("source", source)
	return result
}

// Account — остаток кредитов из query_membership_and_credits — тип подписки, число и
// имя поля (предпочтительно remain/available/balance/left). Нет входа, нет ответа или нет числа —
// balance nil с пояснением в source. Ошибка — только непредвиденное исключение.
func (a *Adapter) Account(ctx context.Context, timeout time.Duration) (*toolrt.Dict, error) {
	body, err := a.open(timeout, nil).Call(ctx, "query_membership_and_credits", nil, 0, nil)
	if err != nil {
		if mcp.IsAuthRequired(err) {
			return accountResult(nil, err.Error()), nil
		}
		if notSubmittedCause(err) {
			return accountResult(nil, textAccountUnavailable), nil
		}
		return nil, err
	}
	result, err := balanceOf(body)
	if err == nil {
		values, _ := body.(*toolrt.Dict)
		if membership, ok := values.Value("membershipType").(string); ok && membership != "" {
			result.Set("membership", membership)
		}
	}
	return result, err
}

// balanceOf — выбор поля остатка из ответа аккаунта.
func balanceOf(body any) (*toolrt.Dict, error) {
	found, err := FindBalance(body, "")
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return accountResult(nil, textBalanceMissing), nil
	}
	for _, field := range found {
		if field.Name == "availableRemainCredits" {
			return accountResult(field.Value, field.Name), nil
		}
	}
	choice := found[0]
	for _, field := range found {
		if _, ok := preferredBalance.Search(field.Name); ok {
			choice = field
			break
		}
	}
	return accountResult(choice.Value, choice.Name), nil
}

// loginIncomplete и loginCancelled — тексты для входа, завершённого непредвиденным сбоем или
// отменённого кнопкой.
var (
	loginIncomplete = "Вход в " + mcp.Title + " не завершён. Подтвердите вход в браузере и повторите при необходимости."
	loginCancelled  = "Вход в " + mcp.Title + " отменён."
	authCheckFailed = "Не удалось проверить вход в " + mcp.Title + ". Проверьте соединение и повторите проверку."
)

// loginResult — {"ok", "message"} login().
func loginResult(ok bool, message string) *toolrt.Dict {
	result := toolrt.NewDict()
	result.Set("ok", ok)
	result.Set("message", message)
	return result
}

// Login — вход в браузере без исключений наружу: {"ok": true,
// "message": "Вход в Kling выполнен, авторизация сохранена."} или {"ok": false, "message":
// "Вход в Kling не завершён: <причина>"}. Адрес авторизации приходит в options.Report строкой
// «AUTHORIZE_URL <адрес>». Отмена ctx — «Вход в Kling отменён.», непредвиденная ошибка — общий
// текст незавершённого входа (loginIncomplete).
func (a *Adapter) Login(ctx context.Context, options mcp.LoginOptions) *toolrt.Dict {
	login := a.Client.Login
	if a.clientLogin != nil {
		login = a.clientLogin
	}
	_, err := login(ctx, options)
	switch {
	case err == nil:
		return loginResult(true, textLoginSucceeded)
	case ctx.Err() != nil || mcp.IsCancelled(err):
		return loginResult(false, loginCancelled)
	case notSubmittedCause(err):
		return loginResult(false, textLoginFailed(err.Error()))
	}
	return loginResult(false, loginIncomplete)
}

// authResult — {"status"[, "message"]} состояния входа.
func authResult(status, message string) *toolrt.Dict {
	result := toolrt.NewDict()
	result.Set("status", status)
	if message != "" {
		result.Set("message", message)
	}
	return result
}

// AuthStatus — authenticated только после успешного бесплатного who_am_i;
// без сохранённого входа или с отвергнутым токеном — unauthenticated; без сети или при ошибке
// сервера — unknown. Непредвиденная ошибка — unknown с общим текстом.
func (a *Adapter) AuthStatus(ctx context.Context, timeout time.Duration) *toolrt.Dict {
	if a.Client.ReadCredentials() == nil {
		return authResult("unauthenticated", mcp.LoginRequired)
	}
	_, err := a.open(timeout, nil).Call(ctx, "who_am_i", nil, 0, nil)
	switch {
	case err == nil:
		return authResult("authenticated", "")
	case mcp.IsAuthRequired(err):
		return authResult("unauthenticated", err.Error())
	case mcp.IsNotSent(err):
		return authResult("unknown", textAuthOffline)
	case notSubmittedCause(err):
		return authResult("unknown", textAuthUnconfirmed)
	}
	return authResult("unknown", authCheckFailed)
}

func textLoginFailed(reason string) string {
	return "Вход в " + mcp.Title + " не завершён: " + reason
}

const (
	textAccountUnavailable = "ответ query_membership_and_credits не получен или не разобран"
	textBalanceMissing     = "в ответе query_membership_and_credits нет числового поля остатка"
	textLoginSucceeded     = "Вход в " + mcp.Title + " выполнен, авторизация сохранена."
	textAuthOffline        = "Нет соединения с " + mcp.Title + ". Проверьте сеть и повторите проверку."
	textAuthUnconfirmed    = mcp.Title + " не подтвердил вход. Повторите проверку позже."
)
