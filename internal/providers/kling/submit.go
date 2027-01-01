package kling

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolrt"
)

// successStatuses и failedStatuses — статусы query_tasks (в нижнем регистре).
var (
	successStatuses = map[string]bool{"completed": true, "partial_completed": true, "succeed": true, "succeeded": true, "success": true}
	failedStatuses  = map[string]bool{"failed": true, "cancelled": true, "canceled": true, "rejected": true, "error": true}
)

// fetchTimeout — таймаут операции сокета при скачивании оригинала.
const fetchTimeout = 60 * time.Second

// argument — значение аргумента MCP: строка как есть, прочее — компактный JSON без NaN.
func argument(value any) (string, error) {
	if text, ok := value.(string); ok {
		return text, nil
	}
	return toolrt.DumpsJSON(value, toolrt.DumpOptions{Compact: true, RejectNaN: true})
}

// slotURL — именованный вход конверта: слот и адрес загруженного файла.
type slotURL struct{ slot, url string }

// envelope — конверт инструмента генерации: модель, промпт первым аргументом, остальные
// аргументы по имени (по возрастанию имени), rationale и именованные входы по URL. У команд без входов
// поля inputs нет.
func envelope(request *toolrt.Dict, prompt string, inputs []slotURL) (*toolrt.Dict, error) {
	parameters, err := toolrt.GetItem(request, "parameters")
	if err != nil {
		return nil, err
	}
	values, ok := parameters.(*toolrt.Dict)
	if !ok {
		return nil, toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(parameters))
	}
	first := toolrt.NewDict()
	first.Set("name", "prompt")
	first.Set("value", prompt)
	arguments := []any{first}
	names := values.Keys()
	sort.Strings(names)
	for _, name := range names {
		text, err := argument(values.Value(name))
		if err != nil {
			return nil, err
		}
		item := toolrt.NewDict()
		item.Set("name", name)
		item.Set("value", text)
		arguments = append(arguments, item)
	}
	model, err := toolrt.GetItem(request, "model")
	if err != nil {
		return nil, err
	}
	result := toolrt.NewDict()
	result.Set("model", model)
	result.Set("arguments", arguments)
	result.Set("rationale", "")
	if len(inputs) > 0 {
		list := make([]any, len(inputs))
		for index, input := range inputs {
			item := toolrt.NewDict()
			item.Set("name", input.slot)
			item.Set("inputType", "URL")
			item.Set("url", input.url)
			list[index] = item
		}
		result.Set("inputs", list)
	}
	return result, nil
}

// inside — inside(directory, name) общего кода попытки: файл подготовленной попытки внутри её
// папки (после разрешения ссылок); иначе ValueError.
func inside(directory string, name any) (string, error) {
	text, ok := name.(string)
	if !ok {
		return "", toolrt.Raise(toolrt.TypeError, "операция «/» неприменима: путь и %s", toolrt.TypeName(name))
	}
	path := toolrt.ResolvePath(toolrt.JoinPath(directory, text))
	if !toolrt.IsRelativeTo(path, toolrt.ResolvePath(directory)) || !toolrt.IsFile(path) {
		return "", valueError(textFileMissing)
	}
	return path, nil
}

// notSubmittedCause — исключения, которые до вызова генерации переводятся в NotSubmitted:
// (KlingError, OSError, ValueError).
func notSubmittedCause(err error) bool {
	return mcp.IsKlingError(err) || toolrt.IsAny(err, toolrt.OSError, toolrt.ValueError)
}

// Submit — загрузка входов и единственный tools/call
// команды генерации. Всё до вызова генерации (нет входа, соединения, сбой initialize или
// загрузки) — NotSubmittedError; isError генерации — RejectedRequestError; HTTP-ошибка, ошибка
// JSON-RPC, таймаут или обрыв после отправки и ответ без generationId — прочая ошибка
// (неизвестный исход), с отладочной записью в DebugFile. Результат — {"generation_id",
// "credits_consumed"?}.
func (a *Adapter) Submit(ctx context.Context, directory string, request, state *toolrt.Dict, timeout time.Duration) (*toolrt.Dict, error) {
	if request.Has("final_source") || request.Value("command") == finalCommand {
		return a.submitFinal(ctx, request, state, timeout)
	}
	inputs, err := toolrt.GetItem(request, "inputs")
	if err != nil {
		return nil, err
	}
	items, err := toolrt.Iter(inputs)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		values, err := asDict(item)
		if err != nil {
			return nil, err
		}
		if !toolrt.Equal(values.Value("flag"), "input") || !toolrt.Truthy(values.Value("slot")) {
			return nil, &NotSubmittedError{textSlotRequired}
		}
	}
	session := a.open(timeout, state.Value("task_trace_id"))
	notSubmitted := func(err error) error {
		if notSubmittedCause(err) {
			return &NotSubmittedError{err.Error() + " " + textUploadFailed}
		}
		return err
	}
	promptInfo, err := toolrt.GetItem(request, "prompt")
	if err != nil {
		return nil, err
	}
	promptName, err := toolrt.GetItem(promptInfo, "path")
	if err != nil {
		return nil, err
	}
	promptPath, err := inside(directory, promptName)
	if err != nil {
		return nil, notSubmitted(err)
	}
	data, err := os.ReadFile(promptPath)
	if err != nil {
		return nil, notSubmitted(toolrt.OSErrorFrom(err, promptPath))
	}
	prompt, err := toolrt.DecodeUTF8(data)
	if err != nil {
		return nil, notSubmitted(err)
	}
	if _, err := session.Initialize(ctx); err != nil {
		return nil, notSubmitted(err)
	}
	if err := a.verifyOrder(ctx, session, state, true); err != nil {
		return nil, &NotSubmittedError{"Не удалось подтвердить аккаунт отправки. Проверьте вход и заново подтвердите стоимость."}
	}
	useSheetWorkflow := false
	if request.Has("sheet") && request.Value("command") == "image_to_video" && request.Value("model") == previewModel {
		tools, err := session.Tools(ctx)
		if err != nil {
			return nil, &NotSubmittedError{"Не удалось проверить команду Kling для съёмки по листу. Повторите проверку позже."}
		}
		useSheetWorkflow = sheetWorkflowSupported(tools, "image_to_video")
	}
	uploaded := []slotURL{}
	for _, item := range items {
		values := item.(*toolrt.Dict)
		slot, err := toolrt.GetItem(values, "slot")
		if err != nil {
			return nil, err
		}
		name, err := toolrt.GetItem(values, "path")
		if err != nil {
			return nil, err
		}
		path, err := inside(directory, name)
		if err != nil {
			return nil, notSubmitted(err)
		}
		url, err := session.Upload(ctx, path, nil)
		if err != nil {
			return nil, notSubmitted(err)
		}
		uploaded = append(uploaded, slotURL{toolrt.Str(slot), url})
	}
	command, err := toolrt.GetItem(request, "command")
	if err != nil {
		return nil, a.submitError(err)
	}
	commandName, _ := command.(string)
	call, err := envelope(request, prompt, uploaded)
	if err != nil {
		return nil, a.submitError(err)
	}
	if useSheetWorkflow {
		call.Set("workflowSource", sheetWorkflow)
	}
	return a.send(ctx, session, commandName, call)
}

// submitError сохраняет диагностику неизвестного исхода без изменения типа ошибки.
func (a *Adapter) submitError(err error) error {
	var status *int
	var text *string
	var transport *mcp.TransportError
	if errors.As(err, &transport) {
		text = &transport.Text
		if transport.Status != 0 {
			status = &transport.Status
		}
	}
	a.Client.Debug("submit", err, status, text)
	return err
}

// send выполняет единственный платный вызов. С этого места обрыв ответа может означать списание.
func (a *Adapter) send(ctx context.Context, session session, commandName string, call *toolrt.Dict) (*toolrt.Dict, error) {
	submitTimeout := a.SubmitTimeout
	if submitTimeout <= 0 {
		submitTimeout = mcp.SubmitTimeout
	}
	body, err := session.Call(ctx, commandName, call, submitTimeout, nil)
	switch {
	case err == nil:
	case mcp.IsAuthRequired(err), mcp.IsNotSent(err):
		return nil, &NotSubmittedError{err.Error() + " " + textNotSubmitted}
	case mcp.IsToolError(err):
		// isError — явный ответ сервера без созданного задания.
		return nil, &RejectedRequestError{err.Error()}
	default:
		return nil, a.submitError(err)
	}
	values, _ := body.(*toolrt.Dict)
	var generation any
	if values != nil {
		generation, _ = toolrt.DictGet(values, "generationId", values.Value("generation_id"))
	}
	generationID, ok := generation.(string)
	if !ok || generationID == "" {
		failure := valueError(textGenerationMissing)
		status := 200
		dumped, _ := toolrt.DumpsJSON(body, toolrt.DumpOptions{})
		a.Client.Debug("submit", failure, &status, &dumped)
		return nil, failure
	}
	answer := toolrt.NewDict()
	answer.Set("generation_id", generationID)
	switch credits := values.Value("creditsConsumed").(type) {
	case toolrt.Int:
		if _, err := credits.Float(); err != nil {
			return nil, err
		}
		answer.Set("credits_consumed", credits)
	case float64:
		if !math.IsInf(credits, 0) && !math.IsNaN(credits) {
			answer.Set("credits_consumed", credits)
		}
	}
	return answer, nil
}

// Poll — состояние задания state.generation_id через
// query_tasks. Результат — {"service_status", "status"[, "outputs"]}: failed, running,
// outputs_pending, watermark_free_pending или completed с адресами оригиналов. Для каждого
// результата предпочитается адрес без логотипа, при его отсутствии используется обычный url.
// Адреса в журнал попытки не попадают — это забота общего кода.
func (a *Adapter) Poll(ctx context.Context, directory string, request, state *toolrt.Dict, timeout time.Duration) (*toolrt.Dict, error) {
	session := a.open(timeout, state.Value("task_trace_id"))
	generationID, err := toolrt.GetItem(state, "generation_id")
	if err != nil {
		return nil, err
	}
	arguments := toolrt.NewDict()
	arguments.Set("generationId", generationID)
	if err := a.verifyOrder(ctx, session, state, false); err != nil {
		return nil, err
	}
	value, err := session.Call(ctx, "query_tasks", arguments, 0, nil)
	if err != nil {
		return nil, err
	}
	return pollAnswer(value, request, generationID)
}

// pollAnswer — разбор ответа query_tasks (часть poll после вызова).
func pollAnswer(value any, request *toolrt.Dict, generationID any) (*toolrt.Dict, error) {
	body, ok := value.(*toolrt.Dict)
	if !ok {
		return nil, valueError(textPollInvalid)
	}
	reported, found := body.Get("generationId")
	if !found {
		reported, found = body.Get("generation_id")
		if !found {
			reported = generationID
		}
	}
	if !toolrt.Equal(reported, generationID) {
		return nil, valueError(textTaskMismatch)
	}
	status, found := body.Get("status")
	if !found {
		status = "unknown"
	}
	serviceStatus := strings.ToLower(toolrt.Str(status))
	answer := toolrt.NewDict()
	answer.Set("service_status", serviceStatus)
	if failedStatuses[serviceStatus] {
		answer.Set("status", "failed")
		return answer, nil
	}
	if !successStatuses[serviceStatus] {
		answer.Set("status", "running")
		return answer, nil
	}
	kind, err := toolrt.GetItem(request, "kind")
	if err != nil {
		return nil, err
	}
	worksValue, _ := toolrt.DictGet(body, "works", []any{})
	all, err := toolrt.Iter(worksValue)
	if err != nil {
		return nil, err
	}
	works := []*toolrt.Dict{}
	for _, item := range all {
		work, ok := item.(*toolrt.Dict)
		if !ok {
			continue
		}
		workStatus, found := work.Get("status")
		if !found {
			workStatus = "completed"
		}
		contentType, found := work.Get("contentType")
		if !found {
			contentType, found = work.Get("content_type")
			if !found {
				contentType = kind
			}
		}
		if successStatuses[strings.ToLower(toolrt.Str(workStatus))] && toolrt.Equal(contentType, kind) {
			works = append(works, work)
		}
	}
	outputs, err := toolrt.GetItem(request, "outputs")
	if err != nil {
		return nil, err
	}
	// Конечное задание уже не создаст недостающие варианты: забираем весь готовый
	// набор в пределах заказа. Пустой и избыточный итоги завершаются ошибкой.
	tooMany, err := toolrt.Less(outputs, toolrt.NewInt(int64(len(works))))
	if err != nil {
		return nil, err
	}
	if len(works) == 0 || tooMany {
		answer.Set("status", "failed")
		return answer, nil
	}
	if request.Value("draft") == true && len(works) == 1 {
		answer.Set("draft", draftInfo(works[0]))
	}
	urls := make([]any, 0, len(works))
	for _, work := range works {
		url, err := originalURL(work)
		if err != nil {
			return nil, err
		}
		if url == "" {
			if toolrt.Equal(kind, "video") {
				answer.Set("status", "watermark_free_pending")
			} else {
				answer.Set("status", "outputs_pending")
			}
			return answer, nil
		}
		urls = append(urls, url)
	}
	answer.Set("status", "completed")
	answer.Set("outputs", urls)
	return answer, nil
}

// originalURL выбирает один адрес и проверяет схему. Получение и сверка черновика
// перед переводом должны запрашивать одну и ту же версию работы.
func originalURL(work *toolrt.Dict) (string, error) {
	value := work.Value("urlWithoutWatermark")
	if !toolrt.Truthy(value) {
		value = work.Value("url_without_watermark")
	}
	if !toolrt.Truthy(value) {
		value = work.Value("url")
	}
	url, ok := value.(string)
	if !ok || url == "" {
		return "", nil
	}
	scheme, err := mcp.URLScheme(url)
	if err != nil || scheme != "https" {
		return "", err
	}
	return url, nil
}

// fetcher — HTTP-клиент скачивания: прокси окружения и перенаправления.
func (a *Adapter) fetcher() *http.Client {
	a.fetchOnce.Do(func() {
		a.fetchClient = &http.Client{Transport: mcp.NewTransport(a.Client.TLSConfig, true)}
	})
	return a.fetchClient
}

// Для отказов до запроса и после записи части тела тип один и тот же.
// Код и описание HTTP относятся к ответу сервера до открытия файла.
const (
	textFetchURL        = "Сервис вернул недопустимый адрес результата."
	textFetchIncomplete = "Загрузка не завершена."
	textFetchHTTP       = "ошибка HTTP %d: %s"
)

// Fetch — скачивает полный оригинал по HTTPS в destination (создаётся
// или перезаписывается только после ответа сервера) и сверяет размер с Content-Length.
// Публикацию и защиту от перезаписи результата выполняет общий код. Обрыв тела до объявленной
// длины даёт текст «Загрузка не завершена.».
func (a *Adapter) Fetch(ctx context.Context, url, destination string) error {
	scheme, err := mcp.URLScheme(url)
	if err != nil {
		return err
	}
	if scheme != "https" {
		return valueError(textFetchURL)
	}
	request, err := http.NewRequestWithContext(mcp.WithSocketTimeout(ctx, fetchTimeout), "GET", url, nil)
	if err != nil {
		return valueError(err.Error())
	}
	// Без сжатия (Accept-Encoding: identity): сжатие сломало бы сверку с Content-Length.
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "SongFrame")
	response, err := a.fetcher().Do(request)
	if err != nil {
		return toolrt.Raise(toolrt.OSError, "ошибка соединения: %s", mcp.SocketFailure(err, false))
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return toolrt.Raise(toolrt.OSError, textFetchHTTP, response.StatusCode, http.StatusText(response.StatusCode))
	}
	target, err := os.Create(destination)
	if err != nil {
		return toolrt.OSErrorFrom(err, destination)
	}
	written, copyErr := io.Copy(target, response.Body)
	closeErr := target.Close()
	if errors.Is(copyErr, io.ErrUnexpectedEOF) || response.ContentLength >= 0 && written != response.ContentLength {
		return valueError(textFetchIncomplete)
	}
	if copyErr != nil {
		return toolrt.Raise(toolrt.OSError, "%s", copyErr.Error())
	}
	if closeErr != nil {
		return toolrt.OSErrorFrom(closeErr, destination)
	}
	return nil
}

const (
	textFileMissing       = "Нет локального файла подготовленной попытки."
	textSlotRequired      = "Входы запроса передаются только именованными слотами; подготовьте новую попытку."
	textGenerationMissing = "ответ без generationId"
	textPollInvalid       = "query_tasks вернул неверный ответ."
	textTaskMismatch      = "query_tasks вернул состояние другого задания."
	textUploadFailed      = "Загрузка не завершена, отправка не начиналась."
	textNotSubmitted      = "Отправка не начиналась."
)
