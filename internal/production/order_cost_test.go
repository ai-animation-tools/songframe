package production_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/app"
	"songframe/internal/costcheck"
	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/spend"
	"songframe/internal/tools"
)

// Повтор обеими командами должен дойти до нового вопроса даже без данных о счёте.
func TestRepeatPreparesWithoutAccount(t *testing.T) {
	for _, variant := range []string{"menu", "result", "damaged"} {
		t.Run(variant, func(t *testing.T) {
			e := newEnv(t, "test-video")
			selected := ""
			if variant == "result" {
				submitted(t, e, e.quote())
				selected = e.pkg
				if err := e.prod.Decide(e.project, e.pkg, "retry", "", e.view().DecisionToken, ""); err != nil {
					t.Fatal(err)
				}
			}
			if variant == "damaged" {
				root, _ := tools.LocalDir()
				p, err := costcheck.ObservationsPath(root, "test")
				if err != nil {
					t.Fatal(err)
				}
				if err = os.MkdirAll(filepath.Dir(p), 0755); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(p, []byte("{"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			n, paid := len(e.service.Calls("account")), e.paid()
			api := app.NewProductionService(e.prod, nil, nil, nil)
			j, err := api.Regenerate(e.project, "M03", selected)
			if err != nil {
				t.Fatal(err)
			}
			done := e.wait(j)
			e.pkg = filepath.Join(filepath.Dir(e.pkg), "M03-attempt-02")
			if e.view().Pending() == nil || e.paid() != paid {
				t.Fatal("нет вопроса или была отправка")
			}
			if diff := len(e.service.Calls("account")) - n; diff != 0 || done.Status != jobs.StatusDone {
				t.Errorf("вопрос уже готов, запросов остатка %d, итог %s", diff, done.Status)
			}
		})
	}
}

// После отказа тот же проект открывают в другом профиле, где нет наблюдений о цене.
func TestRejectedQuoteReplaced(t *testing.T) {
	e := newEnv(t, "test-video-fast")
	configure(t, e.service, `{"submit":{"credits_consumed":47}}`)
	q := e.quote()
	if q.Credits != nil {
		t.Fatal("ожидалась неизвестная цена")
	}
	j, err := e.submit(q, q.Token)
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal("не получено наблюдение", err)
	}
	j, err = e.prod.Regenerate(e.project, "M03", "")
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal("ошибка повтора", err)
	}
	e.pkg = filepath.Join(filepath.Dir(e.pkg), "M03-attempt-02")
	configure(t, e.service, `{"submit":{"reject":"Отказ без заказа"}}`)
	q = e.quote()
	if q.Credits == nil || *q.Credits != 47 || !q.FromObservedCharge {
		t.Fatal("не подтвердилась цена из наблюдения")
	}
	j, err = e.submit(q, "")
	if err != nil || e.wait(j).Status != jobs.StatusFailed {
		t.Fatal("нет отказа", err)
	}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until) && e.view().Pending() == nil; {
		time.Sleep(10 * time.Millisecond)
	}
	if e.view().Pending() == nil || *e.view().Request.AttemptStatus != "prepared" {
		t.Fatal("нет нового вопроса")
	}
	if req := e.view().Request; req.PriceInfo != "" || req.QuotedCredits != nil {
		t.Fatal("после отказа видна прежняя оценка")
	}
	// Открываем тот же проект в чистом профиле без наблюдений первой машины.
	profile := t.TempDir()
	tools.LocalDir = func() (string, error) { return profile, nil }
	e.prod = production.New(production.Options{Jobs: e.jobs, PricingFile: e.pricing})
	configure(t, e.service, `{"submit":{"generation_id":"accepted"}}`)
	q = e.quote()
	if q.Credits != nil || q.Verdict != production.VerdictUnknown {
		t.Fatal("ожидалась неизвестная цена")
	}
	j, err = e.submit(q, q.Token)
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal("ошибка отправки", err)
	}
	rows, err := spend.Entries(e.project)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.GenerationID != nil && *r.GenerationID == "accepted" {
			if r.Amount != nil || r.Estimated || r.Quoted != nil {
				t.Errorf("последняя цена неизвестна, в расходе прежняя оценка %v, estimated=%v", attempt(t, e.pkg)["quoted_credits"], r.Estimated)
			}
			return
		}
	}
	t.Fatal("нет расхода принятого заказа")
}

// Точное списание сохраняет силу даже при отсутствии модели в таблице тарифов.
func TestObservedWithoutModelRate(t *testing.T) {
	e := newEnv(t, "test-video-fast")
	if err := os.WriteFile(e.pricing, []byte(`{"schema_version":1,"models":{},"observed":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	configure(t, e.service, `{"submit":{"credits_consumed":47}}`)
	q := e.quote()
	if q.Credits != nil {
		t.Fatal("до первой отправки цена неизвестна")
	}
	j, err := e.submit(q, q.Token)
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal("ошибка заказа", err)
	}
	dir, _ := tools.LocalDir()
	list, err := costcheck.LoadObservations(dir, "test")
	if err != nil || len(list) != 1 {
		t.Fatal("нет наблюдения", err)
	}
	j, err = e.prod.Regenerate(e.project, "M03", "")
	if err != nil || e.wait(j).Status != jobs.StatusDone {
		t.Fatal("ошибка повтора", err)
	}
	e.pkg = filepath.Join(filepath.Dir(e.pkg), "M03-attempt-02")
	q = e.quote()
	if q.Credits == nil || *q.Credits != 47 || !q.FromObservedCharge {
		t.Errorf("точное наблюдение 47 пропущено: %v", q.Reasons)
	}
}

// Повреждение истории не должно превращать нехватку средств в неизвестную цену.
func TestTariffWithoutObservations(t *testing.T) {
	e := newEnv(t, "test-video")
	configure(t, e.service, `{"balance":10}`)
	root, _ := tools.LocalDir()
	p, err := costcheck.ObservationsPath(root, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	q := e.quote()
	if q.Credits == nil || *q.Credits != 37 || q.Verdict != production.VerdictInsufficientBalance {
		t.Fatalf("ожидалась нехватка средств при тарифе 37, получено %s", q.Verdict)
	}
	if _, err := e.submit(q, q.Token); err == nil {
		t.Fatal("нехватка средств не остановила заказ")
	}
	if e.paid() != 0 {
		t.Errorf("тариф 37, остаток 10, отправок %d", e.paid())
	}
}
