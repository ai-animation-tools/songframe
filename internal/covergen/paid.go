package covergen

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"songframe/internal/costcheck"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediarequest"
	"songframe/internal/promptlog"
	"songframe/internal/providers"
	"songframe/internal/providers/agentexec"
	"songframe/internal/spend"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// watchTimeout — предел ожидания результата отправленной попытки (media_request watch).
const watchTimeout = 15 * time.Minute

// Runner — запуск инструмента платной попытки (media_request, cost_check) с отменой.
type Runner func(ctx context.Context, project, name string, args []string) (tools.Result, error)

// PaidOptions — зависимости платной обложки.
type PaidOptions struct {
	// Media — общий платный адаптер провайдера для изображений (возможности, подготовка,
	// отправка через владельца согласования, сбор оригиналов).
	Media *providers.PaidMedia
	// Run — запуск инструментов; nil — tools.RunContext.
	Run Runner
	// PricingArgs — аргументы таблицы цен cost_check; nil — PricingArgs.
	PricingArgs func() []string
}

// PricingArgs — аргументы цены: SONGFRAME_PRICING_FILE подменяет базовую таблицу цен в
// тестовых прогонах; наблюдения расхода cost_check learn пишет в каталог состояния.
func PricingArgs() []string {
	if file := os.Getenv("SONGFRAME_PRICING_FILE"); file != "" {
		return []string{"--pricing", file}
	}
	return []string{}
}

// paidAttempt — состояние подготовленной платной попытки: зафиксированный запрос, цена подготовки
// и признак единственного запуска.
type paidAttempt struct {
	options    PaidOptions
	texts      texts
	title      string
	project    string
	prepared   providers.PreparedRequest
	connection mediaapi.OrderConnection
	quote      Quote
	used       bool
	// place — страница проекта для журнала отправок: обложка — «Проект», референс — «Кастинг».
	place *promptlog.Place
	// spendNote — подпись генерации референса в журнале расходов (начало описания); пусто у
	// обложки: её расход журнал не ведёт.
	spendNote string
}

// stopped — отказ после отмены: до отправки — «отправка не выполнялась», после начала отправки —
// предупреждение, что запрос мог быть оплачен.
func (p *paidAttempt) stopped(ctx context.Context, submitted bool) error {
	if ctx.Err() == nil {
		return nil
	}
	if submitted {
		return errors.New(p.texts.stoppedAfterSubmit(p.title))
	}
	return errors.New(p.texts.stoppedBeforeSubmit)
}

// aliasNames — синонимы имени из правил запроса изображений; без записи — само имя.
func aliasNames(rules mediaapi.RequestRules, name string) []string {
	for _, alias := range rules.Aliases[mediaproviders.Image] {
		if alias.Name == name {
			return alias.Names
		}
	}
	return []string{name}
}

// parametersForModel — параметры обложки для модели. Пропорции и число результатов сцены к ней не
// относятся: обложка — одно квадратное изображение, референс — одно изображение с пропорциями
// проекта. Пропорции проекта — generation.image.aspect_ratio (его пишет страница «Проект», по нему
// же строятся опоры) или provider-параметр options; явная настройка ставится поверх options, как у
// опор, и конфликт синонима выявит общий валидатор. Без пропорций проекта референс — 1:1. Явное
// generation.image.resolution заменяет синонимы с тем же значением (иное значение — конфликт), без
// явного разрешения подставляется разрешение провайдера по умолчанию, если модель объявляет
// параметр. Включённая серия изображений — отказ, объявленная серия выключается.
func parametersForModel(rules mediaapi.RequestRules, defaultResolution string, model mediaapi.Model, options *dynvalue.Object, resolution, aspectRatio any, t texts, reference bool) (*dynvalue.Object, error) {
	parameters := dynvalue.NewObject()
	if options != nil {
		parameters = options.Clone()
	}
	arguments, _ := dynvalue.Parse(model.Arguments)
	declared := func(name string) bool {
		object, ok := arguments.(*dynvalue.Object)
		return ok && object.Has(name)
	}
	for _, key := range rules.OutputCount {
		parameters.Delete(key)
	}
	aspect := aliasNames(rules, "aspect_ratio")
	if !reference {
		for _, key := range aspect {
			parameters.Delete(key)
		}
		parameters.Set("aspect_ratio", "1:1")
	} else if dynvalue.Truthy(aspectRatio) {
		parameters.Set("aspect_ratio", aspectRatio)
	} else if !anyKey(parameters, aspect) {
		parameters.Set("aspect_ratio", "1:1")
	}
	resolutionKeys := aliasNames(rules, "resolution")
	supplied := []string{}
	for _, key := range resolutionKeys {
		if parameters.Has(key) {
			supplied = append(supplied, key)
		}
	}
	if resolution != dynvalue.Undefined {
		for _, key := range supplied {
			if !dynvalue.StrictEqual(parameters.Value(key), resolution) {
				return nil, errors.New(t.resolutionConflict)
			}
			parameters.Delete(key)
		}
		parameters.Set("resolution", resolution)
	} else if len(supplied) == 0 && anyDeclared(declared, resolutionKeys) {
		var value any = dynvalue.Undefined
		if defaultResolution != "" {
			value = defaultResolution
		}
		parameters.Set("resolution", value)
	}
	if series := rules.Image.Series; series != nil {
		for _, name := range series.Names {
			if value := parameters.Value(name); value == true || value == "true" {
				return nil, errors.New(t.seriesUnsupported(series.Names[0]))
			}
		}
		for _, key := range series.Names {
			if declared(key) {
				if !anyKey(parameters, series.Names) {
					parameters.Set(key, series.Off)
				}
				break
			}
		}
	}
	return parameters, nil
}

// anyKey — хотя бы один из ключей есть в объекте (key in parameters).
func anyKey(object *dynvalue.Object, keys []string) bool {
	for _, key := range keys {
		if object.Has(key) {
			return true
		}
	}
	return false
}

// anyDeclared — хотя бы один из ключей объявлен моделью.
func anyDeclared(declared func(string) bool, keys []string) bool {
	for _, key := range keys {
		if declared(key) {
			return true
		}
	}
	return false
}

// PreparePaid готовит отдельную попытку платного провайдера в
// <WorkDir>/request и показывает цену, ничего не отправляя. Проект должен выбрать этого же
// провайдера; модель выбирает общий селектор (предпочтение проекта не ограничивает совместимый
// выбор), опоры передаются именованными слотами с нейтральными подписями. Сбой проверки цены
// становится неизвестной ценой: он сам по себе отправку не разрешает.
func PreparePaid(ctx context.Context, input CandidateInput, options PaidOptions) (*Candidate, error) {
	if options.Run == nil {
		options.Run = tools.RunContext
	}
	if options.PricingArgs == nil {
		options.PricingArgs = PricingArgs
	}
	reference := input.Purpose == agentexec.PurposeReference
	paid := options.Media.Paid
	info, _ := mediaproviders.Lookup(paid.ID)
	place := promptlog.Place(input.JournalPlace())
	attempt := &paidAttempt{options: options, texts: textsFor(reference), title: info.Title, project: input.Project, place: &place}
	if reference {
		// Пустого описания нет: его отклоняет создание сессии.
		attempt.spendNote = input.Prompt
	}
	t := attempt.texts
	if err := attempt.stopped(ctx, false); err != nil {
		return nil, err
	}
	settings, err := imageSettings(input.Project)
	if err != nil {
		return nil, err
	}
	object, isObject := settings.(*dynvalue.Object)
	provider, _ := dynvalue.Get(settings, "provider").(string)
	if !isObject || !sameMediaProvider(provider, paid.ID) {
		return nil, errors.New(t.providerRequired(info.Title))
	}
	caps := options.Media.Capabilities(ctx, input.Project)
	if err := attempt.stopped(ctx, false); err != nil {
		return nil, err
	}
	references, err := mediafile.CheckedReferences(input.References)
	if err != nil {
		return nil, err
	}
	model, err := trimmedModel(object)
	if err != nil {
		return nil, err
	}
	preferred := model
	inputs := make([]providers.PaidInputItem, len(references))
	for index, image := range references {
		inputs[index] = providers.PaidInputItem{Flag: "input", Slot: paid.Rules.Image.ReferenceSlot(index), Role: image.Label, Path: image.Path}
	}
	request := providers.PaidInput{
		Project: input.Project, WorkDir: filepath.Join(input.WorkDir, "request"), Shot: "M00", Kind: mediaproviders.Image,
		Command: paid.Rules.Image.Command(len(references)), Model: model, PreferredModel: &preferred, Prompt: input.Prompt,
		Parameters: dynvalue.NewObject(), Inputs: inputs, Outputs: 1,
	}
	projectOptions, _ := object.Value("options").(*dynvalue.Object)
	resolution := object.Value("resolution")
	aspectRatio := object.Value("aspect_ratio")
	selected, err := providers.SelectCheckedPaidRequest(paid, request, caps, func(item mediaapi.Model) (*dynvalue.Object, error) {
		return parametersForModel(paid.Rules, info.DefaultImageResolution, item, projectOptions, resolution, aspectRatio, t, reference)
	})
	if err != nil {
		return nil, err
	}
	prepared, err := options.Media.Prepare(ctx, selected, caps)
	if err != nil {
		return nil, err
	}
	if err := attempt.stopped(ctx, false); err != nil {
		return nil, err
	}
	attempt.prepared = prepared
	attempt.connection, err = mediarequest.Connection(ctx, paid.ID)
	if err != nil {
		return nil, err
	}
	quote, err := attempt.price(ctx)
	if err != nil {
		return nil, err
	}
	attempt.quote = quote
	selectedModel := selected.Model
	frozen := quote
	parameters, err := preparedParameters(prepared.RequestDir)
	if err != nil {
		return nil, err
	}
	return &Candidate{Provider: paid.ID, Model: &selectedModel, RequestSha: prepared.RequestSha, Parameters: parameters, Quote: &frozen, Generate: attempt.generate}, nil
}

// preparedParameters — параметры замороженного запроса из request.json папки подготовки в порядке
// ключей файла: их окно генерации показывает перед оплатой. Нет объекта parameters — пустой объект.
func preparedParameters(requestDir string) (json.RawMessage, error) {
	path := filepath.Join(requestDir, "request.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, dynvalue.FsError("open", path, err)
	}
	request, err := dynvalue.Parse(data)
	if err != nil {
		return nil, err
	}
	if parameters, ok := dynvalue.Get(request, "parameters").(*dynvalue.Object); ok {
		return dynvalue.Raw(parameters), nil
	}
	return json.RawMessage("{}"), nil
}

// finiteNumber — значение, если это конечное число JSON; иначе nil.
func finiteNumber(value any) *float64 {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil
	}
	return &number
}

// price — cost_check check: стоимость и остаток подготовленной попытки. Непонятный или
// противоречивый ответ и сбой запуска — неизвестная цена с текстом сбоя; отмена — отказ.
func (p *paidAttempt) price(ctx context.Context) (Quote, error) {
	if err := p.stopped(ctx, false); err != nil {
		return Quote{}, err
	}
	quote, ok := func() (Quote, bool) {
		args := append([]string{"check", "--work-dir", p.prepared.RequestDir, "--json"}, p.options.PricingArgs()...)
		result, err := p.options.Run(mediarequest.WithConnection(ctx, p.connection), p.project, "cost_check", args)
		if err != nil || ctx.Err() != nil {
			return Quote{}, false
		}
		parsed, err := dynvalue.Parse([]byte(result.Stdout))
		value, isObject := parsed.(*dynvalue.Object)
		if err != nil || !isObject {
			return Quote{}, false
		}
		code := -1
		if result.Code != nil {
			code = *result.Code
		}
		verdict := dynvalue.ToString(value.Value("verdict"))
		if (code != 0 && code != 2) || (verdict != VerdictOK && verdict != VerdictInsufficientBalance && verdict != VerdictCostOrBalanceUnknown) {
			return Quote{}, false
		}
		credits, balance := finiteNumber(value.Value("estimate_credits")), finiteNumber(value.Value("balance_credits"))
		if (credits != nil && *credits < 0) || (balance != nil && *balance < 0) {
			return Quote{}, false
		}
		if verdict == VerdictOK && (code != 0 || credits == nil || balance == nil || *balance < *credits) {
			return Quote{}, false
		}
		reasons := []string{}
		if list, ok := value.Value("reasons").(*dynvalue.Array); ok {
			for _, item := range list.Items {
				if text, ok := item.(string); ok {
					reasons = append(reasons, text)
				}
			}
		}
		info, _ := value.Value("price_info").(string)
		membership, _ := value.Value("membership").(string)
		return Quote{PriceInfo: info, membership: membership, Credits: credits, Balance: balance, Verdict: verdict, Message: strings.Join(reasons, " "),
			FromObservedCharge: credits != nil && costcheck.IsObservedSource(dynvalue.ToString(value.Value("estimate_source")))}, true
	}()
	if err := p.stopped(ctx, false); err != nil {
		return Quote{}, err
	}
	if !ok {
		// Сбой проверки цены оставляет пользователю явный выбор; сам по себе он не разрешает отправку.
		return Quote{Verdict: VerdictCostOrBalanceUnknown, Message: p.texts.priceFailed}, nil
	}
	return quote, nil
}

// sameNumber — равенство необязательных чисел: два отсутствующих равны, отсутствующее и число — нет.
func sameNumber(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// SpendRecordError сообщает об отказе учёта при уже полученном оригинале.
// Сессия сохраняет готовую картинку и повторяет запись при приёмке без новой отправки.
type SpendRecordError struct{ cause error }

// Error объясняет повтор сохранения расхода без новой отправки.
func (e *SpendRecordError) Error() string {
	return "Не удалось записать расход. Оплаченный оригинал сохранён. Исправьте журнал расходов и повторите приёмку; новая отправка не нужна."
}

// Unwrap сохраняет причину отказа для диагностики владельцем.
func (e *SpendRecordError) Unwrap() error { return e.cause }

// recordSpend сохраняет текущую отправку референса; сохранённые сессии обложки не отправляются приложением.
func (p *paidAttempt) recordSpend() error {
	if p.spendNote == "" {
		return nil
	}
	return spend.RecordCasting(p.project, p.prepared.RequestDir, p.spendNote)
}

// generate — единственная попытка: повторная проверка цены, одна отправка того же SHA через
// владельца согласования, ожидание результата, запоминание фактического списания и сбор одного
// изображения. После начала отправки отмена не разрешает повтор и не обещает возврат кредитов.
func (p *paidAttempt) generate(ctx context.Context, allowUnknownCost bool) (output string, resultErr error) {
	t := p.texts
	if err := p.stopped(ctx, false); err != nil {
		return "", err
	}
	if p.used {
		return "", errors.New(t.attemptUsed)
	}
	p.used = true
	if !priceAllowsGeneration(&p.quote, allowUnknownCost) {
		return "", errors.New(t.priceUnconfirmed)
	}
	connection, err := mediarequest.Connection(ctx, p.prepared.Provider)
	if err != nil {
		return "", err
	}
	if connection != p.connection {
		return "", mediaapi.ErrConnectionChanged
	}
	current, err := p.price(ctx)
	if err != nil {
		return "", err
	}
	// Появившуюся цену пользователь должен увидеть до списания, как и при отправке плана.
	approvedUnknownCost := canAgreeToUnknownCost(&p.quote) && allowUnknownCost
	var approved bool
	if approvedUnknownCost {
		approved = canAgreeToUnknownCost(&current)
	} else {
		approved = current.Verdict == VerdictOK && sameNumber(current.Credits, p.quote.Credits) && sameNumber(current.Balance, p.quote.Balance)
	}
	if current.membership != p.quote.membership {
		return "", mediaapi.ErrMembershipChanged
	}
	if !approved {
		return "", errors.New(t.priceChanged)
	}
	if err := p.stopped(ctx, false); err != nil {
		return "", err
	}
	submitted := false
	// Запись выполняется до ожидания и повторяется после любого исхода. Отказ учёта
	// не выбрасывает оплаченный оригинал и не запускает повторную отправку.
	defer func() {
		if !submitted {
			return
		}
		if err := p.recordSpend(); err != nil {
			if output != "" && resultErr == nil {
				resultErr = &SpendRecordError{cause: err}
			} else {
				resultErr = errors.Join(resultErr, errors.New("Не удалось записать расход отправки; после исправления журнала он восстановится из архива."))
			}
		}
	}()
	path, err := func() (string, error) {
		_, err := p.options.Media.Submit(ctx, p.prepared, func(ctx context.Context, action string, reference providers.PreparedRequest) error {
			if action != "submit" {
				return errors.New(t.submitActionRequired)
			}
			if err := p.stopped(ctx, false); err != nil {
				return err
			}
			// После старта submit исход может быть неизвестен: отмена не разрешает повторный платный запрос.
			submitted = true
			var result tools.Result
			err := promptlog.PaidSubmit(ctx, p.project, reference.RequestDir, p.place, "", func() error {
				var runErr error
				args := []string{"submit", "--work-dir", reference.RequestDir, "--confirm", reference.RequestSha}
				if p.spendNote != "" && p.quote.Credits != nil {
					args = append(args, "--quoted-credits", dynvalue.NumberToString(*p.quote.Credits))
				}
				approval := mediarequest.WithPrice(mediarequest.WithConnection(ctx, p.connection), p.quote.PriceInfo, p.quote.membership)
				result, runErr = p.options.Run(approval, p.project, "media_request", args)
				// attempt.json уже содержит исход submit; расход должен пережить обрыв watch.
				_ = p.recordSpend()
				if runErr == nil && (result.Code == nil || *result.Code != 0) {
					return failure(result.Stderr, t.submitFailed)
				}
				return runErr
			})
			if err != nil {
				return err
			}
			if err := p.stopped(ctx, submitted); err != nil {
				return err
			}
			if result.Code == nil || *result.Code != 0 {
				return failure(result.Stderr, t.submitFailed)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		if err := p.stopped(ctx, submitted); err != nil {
			return "", err
		}
		watchCtx, cancel := context.WithTimeout(ctx, watchTimeout)
		result, err := p.options.Run(watchCtx, p.project, "media_request", []string{"watch", "--work-dir", p.prepared.RequestDir, "--max-minutes", "15"})
		cancel()
		if err != nil {
			return "", err
		}
		if err := p.stopped(ctx, submitted); err != nil {
			return "", err
		}
		if result.Code == nil || *result.Code != 0 {
			return "", failure(result.Stderr, t.watchFailed)
		}
		// Фактическое списание запоминается: если сервис не сообщает цену заранее, такой же запрос в следующий раз покажет цену.
		_, _ = p.options.Run(ctx, p.project, "cost_check", append([]string{"learn", "--work-dir", p.prepared.RequestDir}, p.options.PricingArgs()...))
		artifacts, err := p.options.Media.Collect(p.prepared)
		if err != nil {
			return "", err
		}
		if len(artifacts) != 1 || artifacts[0].Kind != mediaproviders.Image {
			return "", errors.New(t.singleImageRequired(p.title))
		}
		return artifacts[0].Path, nil
	}()
	if err != nil {
		if stopped := p.stopped(ctx, submitted); stopped != nil {
			return "", stopped
		}
		return "", err
	}
	return path, nil
}

// sameMediaProvider — непустые id совпадают без учёта регистра и
// пробелов по краям.
func sameMediaProvider(left, right string) bool {
	left, right = dynvalue.Trim(left), dynvalue.Trim(right)
	return left != "" && right != "" && strings.ToLower(left) == strings.ToLower(right)
}

// failure — stderr без пробелов по краям, а если он пуст — fallback.
func failure(stderr, fallback string) error {
	if text := dynvalue.Trim(stderr); text != "" {
		return errors.New(text)
	}
	return errors.New(fallback)
}

// ResumePaid получает оригинал существующего запроса через общий PaidMedia.Resume.
// Цена, согласие и submit принадлежат прежней отправке и здесь не выполняются повторно.
func ResumePaid(ctx context.Context, reference providers.PreparedRequest, options PaidOptions) (output string, resultErr error) {
	if options.Run == nil {
		options.Run = tools.RunContext
	}
	info, _ := mediaproviders.Lookup(reference.Provider)
	request, state, err := mediarequest.LoadAttempt(reference.RequestDir, true)
	if err != nil {
		return "", err
	}
	promptValue, err := toolrt.Item(request.Value("prompt"), "path")
	if err != nil {
		return "", err
	}
	promptPath, _ := promptValue.(string)
	prompt, err := os.ReadFile(filepath.Join(reference.RequestDir, filepath.FromSlash(promptPath)))
	if err != nil {
		return "", err
	}
	attempt := &paidAttempt{options: options, texts: referenceTexts, title: info.Title, project: reference.Project, prepared: reference, spendNote: string(prompt)}
	defer func() {
		if err := attempt.recordSpend(); err != nil {
			if output != "" && resultErr == nil {
				resultErr = &SpendRecordError{cause: err}
			} else {
				resultErr = errors.Join(resultErr, err)
			}
		}
	}()
	_, err = options.Media.Resume(ctx, reference, func(ctx context.Context, action string, saved providers.PreparedRequest) error {
		if action != "resume" {
			return errors.New("Продолжение получения не разрешает новую отправку.")
		}
		if state.Value("status") == "downloaded" {
			return ctx.Err()
		}
		watchCtx, cancel := context.WithTimeout(ctx, watchTimeout)
		defer cancel()
		result, err := options.Run(watchCtx, reference.Project, "media_request", []string{"watch", "--work-dir", saved.RequestDir, "--max-minutes", "15"})
		if err != nil {
			return err
		}
		if result.Code == nil || *result.Code != 0 {
			return failure(result.Stderr, referenceTexts.watchFailed)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	artifacts, err := options.Media.Collect(reference)
	if err != nil {
		return "", err
	}
	if len(artifacts) != 1 || artifacts[0].Kind != mediaproviders.Image {
		return "", errors.New(referenceTexts.singleImageRequired(info.Title))
	}
	return artifacts[0].Path, nil
}
