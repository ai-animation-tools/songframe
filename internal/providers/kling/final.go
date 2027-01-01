package kling

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
)

const (
	previewModel     = "kling-video-v4_5_preview"
	finalCommand     = "draft_to_final_video"
	unconfirmedDraft = "Не удалось подтвердить возможность перевода черновика. Повторите проверку позже."
)

// draftInfo оставляет только сведения для показа. Ссылки на файл и workRef живут один опрос.
// У действующего черновика 4.5 сервис может вернуть только expireTip и isExpired.
func draftInfo(work *toolrt.Dict) *toolrt.Dict {
	result := toolrt.NewDict()
	info, _ := work.Value("sampleInfo").(*toolrt.Dict)
	tip, _ := info.Value("expireTip").(string)
	if tip == "" {
		if expiry := info.Value("expireTime"); toolrt.Truthy(expiry) {
			tip = "Перевод доступен до " + toolrt.Str(expiry)
		} else if days := info.Value("ttlDays"); toolrt.IsNumber(days) {
			tip = "Срок перевода в днях: " + toolrt.Str(days)
		}
	}
	if tip != "" && len(tip) <= 1024 && !strings.Contains(tip, "://") {
		result.Set("expire_tip", tip)
	}
	ref, _ := work.Value("workRef").(string)
	switch {
	case info.Value("isExpired") == true:
		result.Set("problem", "Срок перевода черновика истёк. Скачанное видео остаётся доступным.")
	case info.Value("isExpired") != false || (info.Has("isSample") && info.Value("isSample") != true) ||
		!successStatuses[strings.ToLower(toolrt.Str(work.Value("status")))] || work.Value("contentType") != "video":
		result.Set("problem", unconfirmedDraft)
	case work.Value("canUpscaleFinal") == false:
		result.Set("problem", "Сервис не разрешает перевод этого черновика в 1080p.")
	case work.Value("canUpscaleFinal") != true || strings.TrimSpace(ref) == "":
		result.Set("problem", unconfirmedDraft)
	}
	return result
}

// FinalWorkRef запрашивает свежую ссылку для перевода. Без загрузчика и отпечатка
// выбранного оригинала допускается только заказ с единственной работой.
func FinalWorkRef(ctx context.Context, s Caller, id string, fetcher mediaapi.Fetcher, digest string) (string, error) {
	if id == "" {
		return "", valueError(unconfirmedDraft)
	}
	args := toolrt.NewDict()
	args.Set("generationId", id)
	raw, err := s.Call(ctx, "query_tasks", args, 0, nil)
	if err != nil {
		return "", valueError(unconfirmedDraft)
	}
	task, _ := raw.(*toolrt.Dict)
	works, _ := task.Value("works").([]any)
	if task.Value("generationId") != id || !successStatuses[strings.ToLower(toolrt.Str(task.Value("status")))] {
		return "", valueError(unconfirmedDraft)
	}
	work, err := selectedWork(ctx, works, fetcher, digest)
	if err != nil {
		return "", err
	}
	if problem, ok := draftInfo(work).Value("problem").(string); ok {
		return "", valueError(problem)
	}
	return work.Value("workRef").(string), nil
}

// selectedWork при нескольких результатах сверяет те же версии оригиналов, что скачивает Poll,
// с уже просмотренным файлом. Одинаковые байты двух работ не доказывают,
// какая из них выбрана. Оборванная сверка также не разрешает списание.
func selectedWork(ctx context.Context, works []any, fetcher mediaapi.Fetcher, digest string) (*toolrt.Dict, error) {
	if len(works) == 1 {
		work, _ := works[0].(*toolrt.Dict)
		return work, nil
	}
	ambiguous := valueError("Не удалось однозначно определить выбранную работу в заказе. Оплата остановлена.")
	if len(works) == 0 || digest == "" || fetcher == nil {
		return nil, ambiguous
	}
	tmp, err := os.MkdirTemp("", "draft-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "original.mp4")
	var match *toolrt.Dict
	for _, item := range works {
		work, _ := item.(*toolrt.Dict)
		status := strings.ToLower(toolrt.Str(work.Value("status")))
		if failedStatuses[status] {
			continue
		}
		if !successStatuses[status] || work.Value("contentType") != "video" {
			return nil, ambiguous
		}
		url, err := originalURL(work)
		if err != nil || url == "" || fetcher.Fetch(ctx, url, path) != nil {
			return nil, ambiguous
		}
		got, err := requestsnapshot.FileSHA(path)
		if err != nil {
			return nil, err
		}
		if got == digest {
			if match != nil {
				return nil, ambiguous
			}
			match = work
		}
	}
	if match == nil {
		return nil, ambiguous
	}
	return match, nil
}

// resolveFinal сверяет подключение и объявление команды в сеансе вызова.
// В оценке ссылка отбрасывается, перед отправкой всегда запрашивается новая.
func (a *Adapter) resolveFinal(ctx context.Context, s session, request *toolrt.Dict) (*toolrt.Dict, error) {
	source, _ := request.Value("final_source").(*toolrt.Dict)
	if request.Value("command") != finalCommand || request.Value("model") != previewModel || request.Value("kind") != "video" || !toolrt.Equal(request.Value("outputs"), toolrt.NewInt(1)) || !toolrt.Truthy(source.Value("order_owner")) {
		return nil, valueError(unconfirmedDraft)
	}
	if err := a.verifyOrder(ctx, s, source, false); err != nil {
		return nil, err
	}
	snapshot, err := catalogFor(ctx, s, []string{finalCommand})
	if err != nil {
		return nil, err
	}
	report, err := commandCapabilities(finalCommand, previewModel, snapshot)
	if err != nil {
		return nil, valueError("Для этого подключения недоступен перевод черновика в 1080p.")
	}
	models, _ := report.Value("models").(*toolrt.Dict)
	model, _ := models.Value(previewModel).(*toolrt.Dict)
	args, _ := model.Value("arguments").(*toolrt.Dict)
	if !args.Has("source_work") {
		return nil, valueError(unconfirmedDraft)
	}
	inputs, _ := request.Value("inputs").([]any)
	digest := ""
	for _, raw := range inputs {
		item, _ := raw.(*toolrt.Dict)
		if item.Value("slot") == mediaapi.DraftSlot {
			digest, _ = item.Value("sha256").(string)
		}
	}
	id, _ := source.Value("generation_id").(string)
	ref, err := FinalWorkRef(ctx, s, id, a, digest)
	if err != nil {
		return nil, err
	}
	call := FinalEnvelope(ref)
	if request.Has("sheet") && snapshot.finalWorkflow {
		call.Set("workflowSource", sheetWorkflow)
	}
	return call, nil
}

// CheckFinal выполняет только бесплатные проверки до запроса согласия.
func (a *Adapter) CheckFinal(ctx context.Context, request *toolrt.Dict) error {
	_, err := a.resolveFinal(ctx, a.open(30*time.Second, nil), request)
	return err
}

// submitFinal отправляет только свежую ссылку. Локальные копии материалов и параметры
// расчёта стоимости нужны для приёмки и учёта, повторно в сервис они не уходят.
func (a *Adapter) submitFinal(ctx context.Context, request, state *toolrt.Dict, timeout time.Duration) (*toolrt.Dict, error) {
	s := a.open(timeout, state.Value("task_trace_id"))
	if err := a.verifyOrder(ctx, s, state, true); err != nil {
		return nil, &NotSubmittedError{err.Error()}
	}
	call, err := a.resolveFinal(ctx, s, request)
	if err != nil {
		return nil, &NotSubmittedError{err.Error()}
	}
	raw, err := s.Call(ctx, "query_membership_and_credits", toolrt.NewDict(), 0, nil)
	account, _ := raw.(*toolrt.Dict)
	if err != nil || account == nil || !state.Has("membership") || account.Value("membershipType") != state.Value("membership") {
		return nil, &NotSubmittedError{mediaapi.ErrMembershipChanged.Error()}
	}
	if price := state.Value("quoted_credits"); price != nil {
		balance, err := balanceOf(account)
		if err != nil || !toolrt.IsNumber(balance.Value("balance")) {
			return nil, &NotSubmittedError{"Не удалось подтвердить остаток кредитов."}
		}
		less, err := toolrt.Less(balance.Value("balance"), price)
		if err != nil || less {
			return nil, &NotSubmittedError{"Недостаточно кредитов для перевода."}
		}
	}
	return a.send(ctx, s, finalCommand, call)
}

// FinalEnvelope формирует запрос без промпта и входов. Их восстанавливает Kling.
func FinalEnvelope(ref string) *toolrt.Dict {
	arg := toolrt.NewDict()
	arg.Set("name", "source_work")
	arg.Set("value", ref)
	call := toolrt.NewDict()
	call.Set("model", previewModel)
	call.Set("arguments", []any{arg})
	return call
}
