package production_test

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"songframe/internal/production"
)

// beforeRefusal фиксирует проект перед действием. Свежая сверка образов
// может запросить список, но не должна дойти до цены, задания или оплаты.
func (e *env) beforeRefusal() func(...string) {
	e.t.Helper()
	before := bundleProjectTree(e.t, e.project)
	calls, tokens := len(e.service.Calls("")), e.tokens
	return func(want ...string) {
		e.t.Helper()
		if !maps.Equal(before, bundleProjectTree(e.t, e.project)) {
			e.t.Fatal("отказ изменил файлы проекта")
		}
		if len(e.jobs.List()) != 0 || e.paid() != 0 || e.tokens != tokens {
			e.t.Fatal("обнаружено задание, отправка или новая оценка при отказе")
		}
		log := e.service.Calls("")
		if len(log) < calls {
			e.t.Fatal("потерян журнал обращений")
		}
		var got []string
		for _, call := range log[calls:] {
			got = append(got, call.Value("action").(string))
		}
		if !slices.Equal(got, want) {
			e.t.Fatalf("обращения при отказе %v, нужны %v", got, want)
		}
	}
}

// rejectedSubmit проверяет отказ на показанном запросе и расходование
// одноразового согласия даже при сбое до оплаты.
func (e *env) rejectedSubmit(quote production.Quote, calls ...string) error {
	e.t.Helper()
	check := e.beforeRefusal()
	info, err := e.submit(quote, "")
	if info.ID != "" || err == nil || strings.TrimSpace(err.Error()) == "" {
		e.t.Fatalf("ожидался отказ без задания: %s, %v", info.ID, err)
	}
	check(calls...)
	if quote.Token != "" {
		check = e.beforeRefusal()
		if retry, repeatErr := e.submit(quote, ""); retry.ID != "" || !errors.Is(repeatErr, production.ErrQuoteRequired) {
			e.t.Fatalf("повтор без новой оценки: %s, %v", retry.ID, repeatErr)
		}
		check()
	}
	return err
}
