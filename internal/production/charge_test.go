package production_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/costcheck"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/production"
	"songframe/internal/spend"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// Три самостоятельных заказа через обычный повтор. При возврате цены
// к прежней сумме нехватка средств не должна определяться по второй попытке.
func TestOrderPriceChanges(t *testing.T) {
	for _, model := range []string{"test-video", "test-video-fast"} {
		t.Run(model, func(t *testing.T) {
			e := newEnv(t, model)
			state, _ := tools.LocalDir()
			var second string
			for i, amount := range []int{40, 60, 40} {
				configure(t, e.service, fmt.Sprintf(`{"balance":1000,"submit":{"generation_id":"take-%d","credits_consumed":%d}}`, i, amount))
				quote := e.quote()
				if i == 0 && model == "test-video-fast" {
					if quote.Credits != nil {
						t.Fatal("неизвестную цену подменили")
					}
				} else {
					want := []float64{37, 40, 60}[i]
					if quote.Credits == nil || *quote.Credits != want || quote.FromObservedCharge != (i != 0) || quote.PriceInfo == "" {
						t.Fatalf("оценка %d: %+v", i, quote)
					}
				}
				j, err := e.submit(quote, quote.Token)
				if err != nil || e.wait(j).Status != jobs.StatusDone {
					t.Fatal("заказ", err)
				}
				req := e.view().Request
				if req.CreditsConsumed == nil || *req.CreditsConsumed != float64(amount) || req.PriceInfo != quote.PriceInfo {
					t.Fatal("карточка заказа потеряла основание или списание")
				}
				if i == 1 {
					second = req.Dir
					if req.QuotedCredits == nil || *req.QuotedCredits != 40 {
						t.Fatal("потеряна оценка второй попытки")
					}
				}
				j, err = e.prod.Regenerate(e.project, "M03", "")
				if err != nil || e.wait(j).Status != jobs.StatusDone {
					t.Fatal("повтор", err)
				}
				e.pkg = filepath.Join(filepath.Dir(e.pkg), fmt.Sprintf("M03-attempt-%02d", i+2))
			}
			// Именно этот вызов выполняет приёмка уже оплаченной попытки.
			if _, err := costcheck.Learn(e.project, second, e.pricing, state); err != nil {
				t.Fatal(err)
			}
			rows, err := costcheck.LoadObservations(state, "test")
			if err != nil || len(rows) != 3 {
				t.Fatal("число наблюдений", len(rows), err)
			}
			configure(t, e.service, `{"balance":50}`)
			q := e.quote()
			if q.Credits == nil || *q.Credits != 40 || q.Verdict != production.VerdictOK || !strings.Contains(q.PriceInfo, "от ") {
				t.Fatalf("утрачено последнее списание: %+v", q)
			}
			summary, err := production.SpendFor(e.project, "M03")
			if err != nil || len(summary.Totals) != 1 || summary.Totals[0].Amount != 140 || e.paid() != 3 {
				t.Fatalf("расход %+v, %v", summary, err)
			}
		})
	}
}

// billingAccount позволяет менять подписку при неизменных остатке и владельце.
// Возврат сообщает поставщик результата, вне зависимости от статуса обработки.
type billingAccount struct {
	*testConnection
	membership string
	refunded   float64
}

func (a *billingAccount) Account(ctx context.Context, timeout time.Duration) (mediaapi.Account, error) {
	v, err := a.Service.Account(ctx, timeout)
	v.Membership = a.membership
	return v, err
}

func (a *billingAccount) Poll(ctx context.Context, work string, request, state *toolrt.Dict, timeout time.Duration) (mediaapi.PollResult, error) {
	result, err := a.Service.Poll(ctx, work, request, state, timeout)
	result.RefundedCredits = a.refunded
	return result, err
}

func billingEnv(t *testing.T, model string) (*env, *billingAccount) {
	e := newEnv(t, model)
	a := &billingAccount{testConnection: &testConnection{e.service, mediaapi.OrderConnection{Route: "route", Owner: "one"}}, membership: "basic"}
	t.Cleanup(mediaadapters.Register("test", a))
	return e, a
}

// При смене подписки сгорает и подтверждение обычного заказа, и согласие из очереди.
func TestMembershipChangeBeforePayment(t *testing.T) {
	for _, queued := range []bool{false, true} {
		for _, model := range []string{"test-video", "test-video-fast"} {
			e, a := billingEnv(t, model)
			if queued {
				if err := e.prod.Park(e.project, e.pkg); err != nil {
					t.Fatal(err)
				}
				e.pkg = filepath.Join(e.project, "plan", "awaiting", "M03")
			}
			q := e.quote()
			a.membership = "plus"
			if _, err := e.submit(q, q.Token); err != mediaapi.ErrMembershipChanged || e.paid() != 0 {
				t.Fatal("смена подписки разрешила оплату")
			}
			a.membership = "basic"
			if _, err := e.submit(q, q.Token); err == nil || e.paid() != 0 {
				t.Fatal("согласие использовано второй раз")
			}
		}
	}
}

// У одного подключения цена обучается только на заказах этого аккаунта и его тарифа.
func TestPriceScopeAfterLogin(t *testing.T) {
	e, a := billingEnv(t, "test-video-fast")
	configure(t, e.service, `{"balance":100,"submit":{"credits_consumed":47}}`)
	q := e.quote()
	j, err := e.submit(q, q.Token)
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal(err)
	}
	j, err = e.prod.Regenerate(e.project, "M03", "")
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal(err)
	}
	e.pkg = filepath.Join(filepath.Dir(e.pkg), "M03-attempt-02")
	for _, row := range []struct {
		owner, plan string
		known       bool
	}{{"two", "basic", false}, {"one", "plus", false}, {"one", "basic", true}} {
		a.current.Owner, a.membership = row.owner, row.plan
		q = e.quote()
		if (q.Credits != nil) != row.known || q.Credits != nil && *q.Credits != 47 {
			t.Fatal(row, q)
		}
	}
}

// Повторное получение при обрыве загрузки не умножает возврат по тому же заказу.
func TestConfirmedRefund(t *testing.T) {
	e, a := billingEnv(t, "test-video")
	a.refunded = 7
	configure(t, e.service, `{"balance":100,"submit":{"credits_consumed":45},"fetch_errors":[1]}`)
	j, err := e.submit(e.quote(), "")
	if err != nil || e.wait(j).Status != jobs.StatusFailed {
		t.Fatal(err)
	}
	j, err = e.prod.Resume(e.project, e.pkg)
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal(err)
	}
	if err = spend.Sync(e.project); err != nil {
		t.Fatal(err)
	}
	req := e.view().Request
	if req.CreditsConsumed == nil || *req.CreditsConsumed != 45 || req.RefundedCredits != 7 || e.paid() != 1 {
		t.Fatal("утрачены исходная оплата или возврат")
	}
	page, err := production.SpendPageFor(e.project, nil)
	if err != nil || len(page.Rows) != 1 {
		t.Fatal(err, len(page.Rows))
	}
	r := page.Rows[0]
	if r.Amount == nil || *r.Amount != 38 || r.RefundedCredits != 7 || r.QuotedCredits == nil || *r.QuotedCredits != 37 || r.PriceInfo == "" {
		t.Fatal(r)
	}
	state, _ := tools.LocalDir()
	rows, err := costcheck.LoadObservations(state, "test")
	if err != nil || len(rows) != 1 || rows[0].(*toolrt.Dict).Value("credits") != 45. {
		t.Fatal("возврат изменил цену заказа", err)
	}
}
