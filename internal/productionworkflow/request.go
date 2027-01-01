package productionworkflow

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"songframe/internal/agents"
	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers"
	"songframe/internal/savedlooks"
)

// Запрос видео собирает приложение, без агента. Всё содержимое запроса следует из утверждённого:
// опоры по порядку плана — в слоты кадров адаптера, срез речи — в его звуковой слот, длительность —
// requestSeconds описания с дополнительной секундой для листа, разрешение и пропорции — настройки проекта, остальные параметры —
// значения единого плана из правил адаптера (mediaapi.VideoRules). Модель выбирает общий селектор
// платного адаптера: предпочтение проекта, затем модели адаптера, затем остальные модели команды;
// у каждой модели свои объявленные параметры. Пользователь может изменить модель и параметры
// (RequestChange): тогда пробуется только выбранная модель, и её отказ показывается как есть.

// RequestChange — изменение запроса пользователем на вопросе request_choice: модель и значения
// параметров из её объявлений (RequestOptions).
type RequestChange struct {
	Resolution string         `json:"resolution,omitempty"`
	Model      string         `json:"model"`
	Parameters map[string]any `json:"parameters"`
}

// RequestOptions — productionWorkflow.requestOptions: модели команды видео и параметры, которые
// пользователь выбирает сам, с текущими моделью и параметрами запроса попытки.
type RequestOptions struct {
	Resolution string         `json:"resolution,omitempty"`
	Models     []RequestModel `json:"models"`
	// Model и Parameters — текущий запрос попытки; Parameters — только выбираемые параметры.
	Model      string         `json:"model"`
	Parameters map[string]any `json:"parameters"`
	// Marked — в видеопромпте есть метки героев: запрос можно собрать заново и без изменений, чтобы
	// он получил образы, привязанные после сборки (пересозданный образ — новый ID).
	Marked bool `json:"marked"`
}

// RequestModel — модель команды видео и её выбираемые параметры. Unavailable — почему модель не
// подходит плану (опоры, длительность, срез речи, настройки проекта) с её значениями по
// умолчанию: такую модель окно показывает выключенной. Looks — что эта модель сделает с метками
// героев видеопромпта: какие герои потеряют облик или почему сборка остановится; модель при этом
// доступна.
type RequestModel struct {
	Resolutions []string           `json:"resolutions,omitempty"`
	ID          string             `json:"id"`
	Parameters  []RequestParameter `json:"parameters"`
	Unavailable string             `json:"unavailable,omitempty"`
	Looks       string             `json:"looks,omitempty"`
}

// RequestParameter — параметр с перечнем допустимых значений (JSON-значения: true, 5, "pro").
type RequestParameter struct {
	Name   string `json:"name"`
	Values []any  `json:"values"`
}

// Роли входов запроса — подписи файлов в request.json и на странице.
const (
	roleFirstFrame  = "Первый кадр"
	roleMiddleFrame = "Промежуточный кадр"
	roleLastFrame   = "Последний кадр"
	roleSpeech      = "Срез речи"
	// roleStartReference — референс попытки по референсам: кадр предшественника, с которого
	// начинается план; rolePlaceReference — картинка места. Остальные подписаны именем сущности.
	roleStartReference = "Начало"
	rolePlaceReference = "Место"
	// roleEditSource и roleEditImage — входы запроса правки: исходное видео и картинка того, что
	// добавляется; те же подписи получают входы своего видео (acceptshot roleLabels).
	roleEditSource = mediaapi.EditSourceRole
	roleEditImage  = "Референс"
)

// PrepareRequest — productionWorkflow.prepareRequest: приложение готовит запрос видео попытки
// packageDir (новая папка request-NN, неизменяемый request.json без отправки) и задаёт вопрос
// request_choice. Без change — следующий шаг после утверждённого видеопромпта; с change — ответ
// «Изменить» на открытом вопросе request_choice: прежний запрос остаётся историей попытки, вопрос
// задаётся о новом. Отправка — только после отдельного согласования.
func (w *Workflow) PrepareRequest(ctx context.Context, project, shot, packageDir string, change *RequestChange) (View, error) {
	w.mu.Lock()
	c, err := w.checkRequest(project, shot, packageDir, change)
	if err != nil {
		w.mu.Unlock()
		return View{}, err
	}
	// Подготовка ходит к провайдеру за доступом, объявлениями моделей и ценой и может идти дольше
	// срока ожидания интерфейса. Как Start и Apply, она идёт без мьютекса: план отмечен busy, поэтому
	// другие действия с ним отказывают «Дождитесь…», а вид плана и список предложений не ждут.
	planKey := key(c.Project, shot)
	w.busy[planKey] = true
	w.mu.Unlock()
	err = w.prepareRequest(ctx, c, change)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.busy, planKey)
	if err != nil {
		return View{}, err
	}
	return w.view(c.Project, shot, c.PackageDir)
}

// checkRequest — под мьютексом: контекст попытки и причины, по которым запрос сейчас не готовится
// (идёт задание, вопрос не закрыт, непринятое предложение).
func (w *Workflow) checkRequest(project, shot, packageDir string, change *RequestChange) (*Context, error) {
	canonical, err := dynvalue.Realpath(project)
	if err != nil {
		return nil, err
	}
	c, err := ReadContext(canonical, shot, packageDir)
	if err != nil {
		return nil, err
	}
	if w.busy[key(canonical, shot)] || slices.ContainsFunc(w.options.Agents.List(canonical), func(job agents.Job) bool { return job.Status == "running" }) ||
		(c.PackageDir != "" && w.options.IsPackageBusy != nil && w.options.IsPackageBusy(canonical, c.PackageDir)) {
		return nil, errors.New(textWaitForJob)
	}
	if err := requestAllowed(c, change); err != nil {
		return nil, err
	}
	if w.store.Read(canonical, shot).active() {
		return nil, errors.New(textResolveProposalFirstError)
	}
	return c, nil
}

// prepareRequest — без мьютекса, план отмечен busy: папка request-NN, этап request_choice и вопрос
// о запросе.
func (w *Workflow) prepareRequest(ctx context.Context, c *Context, change *RequestChange) error {
	requestName, err := w.buildRequest(ctx, c, change)
	if err != nil {
		return err
	}
	if err := w.run(ctx, c.Project, "shot_workflow", "set-stage", "--dir", c.PackageDir, "request_choice", "--request-dir", requestName); err != nil {
		return err
	}
	return w.run(ctx, c.Project, "shot_workflow", "ask", "--dir", c.PackageDir, "--stage", "request_choice")
}

// requestOriginsError сохраняет различие между изменившимся стыком и отсутствием
// сведений. Оба запрещают запрос, но только первый виден при открытии попытки.
type requestOriginsError struct {
	problems, missing []string
}

// Error перечисляет подтверждённые проблемы перед недостающими сведениями.
func (e *requestOriginsError) Error() string {
	return strings.Join(append(slices.Clone(e.problems), e.missing...), " ")
}

// requestAllowed — причина, по которой запрос попытки сейчас не готовится; nil — можно. Без
// изменения запрос — следующий шаг попытки (StageFor), с изменением — ответ на вопрос
// request_choice.
func requestAllowed(c *Context, change *RequestChange) error {
	switch {
	case c.DerivedFrom != "":
		return errors.New(derivedshot.Reason(c.DerivedFrom))
	case c.StaticShot:
		return errors.New(textStaticNoVideoStage)
	case c.PackageDir == "" || c.Workflow == nil:
		return errors.New(textPackageUnavailable)
	case len(c.Problems) > 0:
		return errors.New(strings.Join(c.Problems, " "))
	case len(c.OriginProblems) > 0 || len(c.OriginMissing) > 0:
		return &requestOriginsError{problems: c.OriginProblems, missing: c.OriginMissing}
	case c.Paid:
		return errors.New(textSentAttemptNeedsRetry)
	case c.Manual:
		return errors.New(textManualNoRequest)
	case c.SceneChanged:
		return errors.New(textResolveSceneChangedPackageFirst(textSceneChangedReason))
	}
	pending := c.workflowValue("pending_decision")
	if change != nil {
		if name, ok := c.workflowValue("request_dir").(string); ok && dynvalue.Truthy(dynvalue.Get(readJSONOrNil(filepath.Join(c.PackageDir, name, "request.json")), "final_source")) {
			return errors.New("Заказ финала использует исходную постановку. Для изменения запроса начните новую съёмку.")
		}
		if dynvalue.Get(pending, "stage") != "request_choice" {
			return errors.New(textRequestChangeUnavailable)
		}
		if dynvalue.Trim(change.Model) == "" {
			return errors.New(textRequestModelRequired)
		}
		return nil
	}
	if dynvalue.Truthy(pending) {
		return errors.New(textResolveQuestionFirst)
	}
	next, err := c.StageFor()
	if err != nil {
		return err
	}
	if next != "request" {
		return errors.New(textStageUnavailable)
	}
	return nil
}

// buildRequest проверяет утверждения и срез речи, собирает черновик и готовит его платным
// адаптером видео проекта в новой папке request-NN пакета. Недописанная папка удаляется.
// Возвращает имя папки запроса.
func (w *Workflow) buildRequest(ctx context.Context, c *Context, change *RequestChange) (string, error) {
	prompt, err := c.PromptApproved()
	if err != nil {
		return "", err
	}
	frames, err := c.FramesApproved()
	if err != nil {
		return "", err
	}
	if !prompt || !frames {
		return "", errors.New(textFrameOrPromptApprovalStale)
	}
	lipSync := dynvalue.Truthy(c.Scene.Value("lipsync"))
	if lipSync && c.Speech == nil {
		return "", errors.New(textSpeechInputRequired)
	}
	if w.options.RequireVideoAccess != nil {
		if err := w.options.RequireVideoAccess(ctx, c.Project); err != nil {
			return "", err
		}
	}
	media, settings, err := w.videoMedia(c)
	if err != nil {
		return "", err
	}
	rules := media.Paid.Rules.Video
	if rules == nil {
		return "", errors.New(textChooseVideoProvider())
	}
	if c.SheetMethod && rules.Sheet != nil && rules.Sheet.ValidatePNG != nil {
		data, err := os.ReadFile(filepath.Join(c.Project, c.Sheet.Path))
		if err != nil {
			return "", errors.New(textSheetMissing)
		}
		if err := rules.Sheet.ValidatePNG(data, dynvalue.ToString(settings.Value("aspect_ratio"))); err != nil {
			return "", err
		}
	}
	caps := media.Capabilities(ctx, c.Project)
	_, looksSupported := media.SavedLooks()
	draft, err := requestDraft(c, media.Paid, settings, caps, change, looksSupported)
	if err != nil {
		return "", err
	}
	if draft.Model == rules.DraftModel && draft.Parameters.Value("resolution") == "480p" && len(savedlooks.Codes(draft.Prompt)) > looksLimit(modelAppearance(caps, draft.Command, draft.Model), looksSupported) {
		return "", errors.New("Для черновика не хватает мест для образов героев. Выберите совместимую модель для прямой съёмки.")
	}
	if err := applySavedLooks(ctx, c, media, caps, &draft); err != nil {
		return "", err
	}
	number := 1
	for dynvalue.Exists(filepath.Join(c.PackageDir, "request-"+twoDigits(number))) {
		number++
	}
	requestName := "request-" + twoDigits(number)
	draft.WorkDir = filepath.Join(c.PackageDir, requestName)
	if _, err := media.Prepare(ctx, draft, caps); err != nil {
		// Папку создал этот вызов, и на неё ещё ничто не ссылается.
		_ = os.RemoveAll(draft.WorkDir)
		return "", err
	}
	return requestName, nil
}

// requestDraft — черновик запроса попытки без записи: текст утверждённого промпта, входы, модель и
// параметры по снимку caps. У речевого плана длительность покрывает весь срез. looksSupported —
// адаптер видео работает с сохранёнными образами (выбор модели с образами, lookModelDraft).
func requestDraft(c *Context, paid providers.Paid, settings *dynvalue.Object, caps mediaapi.Capabilities, change *RequestChange, looksSupported bool) (providers.PaidInput, error) {
	input, ordered, candidate, err := requestSelection(c, paid, settings, caps, change)
	if err != nil {
		return providers.PaidInput{}, err
	}
	var draft providers.PaidInput
	if c.ShootingModel != "" && change == nil {
		// Выбор режиссёра не заменяется эвристикой поиска модели с образами. Если
		// модель принимает образы, но мест меньше, общий селектор объяснит её отказ.
		lookCount := len(savedlooks.Codes(input.Prompt))
		draft, err = providers.SelectCheckedPaidRequest(paid, input, ordered, func(item mediaapi.Model) (*dynvalue.Object, error) {
			if limit := looksLimit(item.Appearance, looksSupported); limit > 0 && lookCount > limit {
				return nil, errors.New(textLooksOverLimit(item.ID, limit, lookCount))
			}
			return candidate(item), nil
		})
	} else {
		var found bool
		draft, found = lookModelDraft(c, paid, input, ordered, candidate, change, looksSupported)
		if !found {
			draft, err = providers.SelectPaidRequest(paid, input, ordered, candidate)
		}
	}
	// В «Изменить» доступность уже объяснена для каждой модели. При первой сборке
	// вопроса ещё нет, и все причины автор видит только в сообщении об отказе.
	var selection *providers.ModelSelectionError
	if change == nil && errors.As(err, &selection) && len(selection.Failures) > 0 {
		return providers.PaidInput{}, videoSelectionProblem(paid.ID, selection, input.Inputs)
	}
	if err != nil {
		return providers.PaidInput{}, err
	}
	if dynvalue.Truthy(c.Scene.Value("lipsync")) {
		// Видео короче среза оборвало бы речь: длительность запроса покрывает весь WAV.
		if length := c.Speech.length(); dynvalue.ToNumber(draft.Parameters.Value("duration")) < length-1e-6 {
			return providers.PaidInput{}, errors.New(textRequestShorterThanSpeech(dynvalue.ToFixed(length, 2)))
		}
	}
	return draft, nil
}

// videoMedia — платный адаптер видео провайдера проекта и блок generation.video настроек.
func (w *Workflow) videoMedia(c *Context) (*providers.PaidMedia, *dynvalue.Object, error) {
	settings, err := videoSettings(c.Project)
	if err != nil {
		return nil, nil, err
	}
	provider, _ := settings.Value("provider").(string)
	var media *providers.PaidMedia
	if mediaproviders.Supports(provider, mediaproviders.Video) && w.options.VideoMedia != nil {
		media, _ = w.options.VideoMedia(provider)
	}
	if media == nil {
		return nil, nil, errors.New(textChooseVideoProvider())
	}
	return media, settings, nil
}

// requestInputs — входы запроса: утверждённые опоры по порядку плана в слотах кадров адаптера и,
// у речевого плана, точный WAV пакета в звуковом слоте. Пути — от проекта.
func requestInputs(c *Context, rules *mediaapi.VideoRules, lipSync bool) ([]providers.PaidInputItem, error) {
	if c.SheetMethod {
		if rules.Sheet == nil || lipSync {
			return nil, errors.New("Для этого плана недоступна съёмка по листу.")
		}
		if c.Sheet == nil {
			return nil, errors.New(textSheetMissing)
		}
		return []providers.PaidInputItem{{Flag: "input", Slot: rules.FrameSlots(1)[0], Path: c.Sheet.Path, Role: "Лист"}}, nil
	}
	if c.ReferencesMethod {
		return referenceInputs(c, rules.References)
	}
	if c.EditMethod {
		if editMotionDirection(c) != "" {
			if rules.Motion == nil {
				return nil, errors.New(textExternalMotionUnavailable)
			}
			return editInputs(c, rules.Motion.VideoSlot, func(int) string { return rules.Motion.ImageSlot })
		}
		if rules.Edit == nil {
			return nil, errors.New(textEditUnavailable)
		}
		return editInputs(c, rules.Edit.VideoSlot, rules.Edit.ImageSlot)
	}
	paths := []string{}
	for _, frame := range keyframes(c.Workflow) {
		if !dynvalue.Truthy(dynvalue.Get(frame, "approved")) {
			continue
		}
		full, err := packageFile(c, dynvalue.Get(frame, "path"))
		if err != nil {
			return nil, err
		}
		paths = append(paths, rel(c.Project, full))
	}
	if len(paths) == 0 {
		return nil, errors.New(textFrameOrPromptApprovalStale)
	}
	slots := rules.FrameSlots(len(paths))
	inputs := make([]providers.PaidInputItem, len(paths))
	for index, path := range paths {
		role := roleMiddleFrame
		switch {
		case index == 0:
			role = roleFirstFrame
		case index == len(paths)-1:
			role = roleLastFrame
		}
		inputs[index] = providers.PaidInputItem{Flag: "input", Slot: slots[index], Path: path, Role: role}
	}
	if lipSync {
		if rules.SpeechSlot == "" {
			return nil, errors.New(textSpeechInputRequired)
		}
		inputs = append(inputs, providers.PaidInputItem{Flag: "input", Slot: rules.SpeechSlot, Path: c.Speech.Path, Role: roleSpeech})
	}
	return inputs, nil
}

// referenceInputs — входы запроса по референсам: утверждённые референсы по порядку попытки в
// слотах картинок режима, подписи — «Начало» или имя сущности.
func referenceInputs(c *Context, rules *mediaapi.ReferenceRules) ([]providers.PaidInputItem, error) {
	if rules == nil {
		return nil, errors.New(textReferencesUnavailable)
	}
	items := referenceItems(c.Workflow)
	inputs := make([]providers.PaidInputItem, 0, len(items))
	for index, item := range items {
		if !dynvalue.Truthy(dynvalue.Get(item, "approved")) {
			return nil, errors.New(textReferencesNotApproved)
		}
		full, err := packageFile(c, dynvalue.Get(item, "path"))
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, providers.PaidInputItem{Flag: "input", Slot: rules.ImageSlot(index), Path: rel(c.Project, full), Role: referenceLabel(c, item)})
	}
	if len(inputs) == 0 {
		return nil, errors.New(textReferencesNotApproved)
	}
	return inputs, nil
}

// referencePrompt — видеопромпт попытки по референсам для запроса: метки картинок [#R01]
// заменены обозначением провайдера по месту картинки в запросе.
func referencePrompt(c *Context, rules *mediaapi.ReferenceRules, prompt string) (string, error) {
	if err := checkReferenceMarks(c, prompt); err != nil {
		return "", err
	}
	order := []string{}
	for _, item := range referenceItems(c.Workflow) {
		order = append(order, dynvalue.ToString(dynvalue.Get(item, "id")))
	}
	return replaceReferenceMarks(prompt, order, rules.Mention), nil
}

// requestSelection — запрос попытки до выбора модели: текст утверждённого промпта, входы, правило
// длительности и настройки проекта, кандидаты в порядке выбора и параметры каждой модели
// (videoParameters). С изменением пользователя кандидат один — его модель с его значениями. Той же
// заготовкой RequestOptions проверяет каждую модель, поэтому окно «Изменить» и сборка не
// расходятся.
func requestSelection(c *Context, paid providers.Paid, settings *dynvalue.Object, caps mediaapi.Capabilities, change *RequestChange) (providers.PaidInput, mediaapi.Capabilities, providers.CandidateParameters, error) {
	promptPath, _ := dynvalue.Get(c.workflowValue("prompt"), "path").(string)
	prompt, err := readText(filepath.Join(c.PackageDir, promptPath))
	if err != nil {
		return providers.PaidInput{}, caps, nil, err
	}
	inputs, err := requestInputs(c, paid.Rules.Video, dynvalue.Truthy(c.Scene.Value("lipsync")))
	if err != nil {
		return providers.PaidInput{}, caps, nil, err
	}
	rules := paid.Rules.Video
	command, models := rules.Command, rules.Models
	defaults := rules.Defaults
	preferred := ""
	if model, isString := settings.Value("model").(string); isString {
		preferred = dynvalue.Trim(model)
	}
	if c.SheetMethod {
		models, preferred = rules.Sheet.Models, ""
		if _, reason := sheetCatalogModel(rules, caps); reason != "" {
			return providers.PaidInput{}, caps, nil, errors.New(reason)
		}
	}
	if c.ReferencesMethod {
		// Модель проекта выбрана для запроса по опорам; по референсам автоматическая сборка берёт
		// только модели режима, остальные модели команды — выбор пользователя в «Изменить».
		command, models, preferred = rules.References.Command, rules.References.Models, ""
		defaults = rules.References.Defaults
		if prompt, err = referencePrompt(c, rules.References, prompt); err != nil {
			return providers.PaidInput{}, caps, nil, err
		}
	}
	motionDirection := editMotionDirection(c)
	directionValue := ""
	if motionDirection != "" {
		motion := rules.Motion
		command, models, preferred = motion.Command, motion.Models, ""
		if err := checkEditMarks(c, prompt); err != nil {
			return providers.PaidInput{}, caps, nil, err
		}
		switch motionDirection {
		case motionFromVideo:
			directionValue = motion.VideoDirection
		case motionFromImage:
			directionValue = motion.ImageDirection
		default:
			return providers.PaidInput{}, caps, nil, errors.New(textExternalMotionDirection)
		}
	} else if c.EditMethod {
		// Правку делает модель режима правки; модель проекта выбрана для запроса по опорам.
		command, models, preferred = rules.Edit.Command, rules.Edit.Models, ""
		defaults = rules.Edit.Defaults
		if prompt, err = editPrompt(c, rules.Edit, prompt); err != nil {
			return providers.PaidInput{}, caps, nil, err
		}
	}
	if c.ShootingModel != "" {
		preferred = c.ShootingModel
	}
	if change != nil {
		for name := range change.Parameters {
			if lockedExternalEditParameter(c, rules, name) {
				return providers.PaidInput{}, caps, nil, errors.New("Ориентацию героя выбирают вместе с участком видео-эталона. Запрос по эталону отправляется с выключенным звуком.")
			}
		}
		preferred = dynvalue.Trim(change.Model)
		if change.Resolution != "" {
			if preferred != rules.DraftModel || command != rules.Command || (change.Resolution != "480p" && change.Resolution != "1080p") {
				return providers.PaidInput{}, caps, nil, errors.New("Такой вариант съёмки недоступен для этой модели.")
			}
			settings = dynvalue.DeepClone(settings).(*dynvalue.Object)
			settings.Set("resolution", change.Resolution)
		}
	}
	// Модели адаптера пробуются раньше остальных моделей каталога: порядок кандидатов селектора —
	// предпочтение, затем модели в порядке переданного снимка.
	ordered := caps
	ordered.Models = []mediaapi.Model{}
	for _, item := range caps.Models {
		// У листа и правки даже ручной выбор ограничен моделями режима.
		if change != nil && item.ID != preferred {
			continue
		}
		if (c.SheetMethod || c.EditMethod || (c.ReferencesMethod && change == nil)) && !slices.Contains(models, item.ID) {
			continue
		}
		ordered.Models = append(ordered.Models, item)
	}
	slices.SortStableFunc(ordered.Models, func(a, b mediaapi.Model) int { return modelRank(models, a.ID) - modelRank(models, b.ID) })
	constraint := videoDurationConstraint(c)
	required := dynvalue.NewObject()
	required.Set("resolution", settings.Value("resolution"))
	options, _ := settings.Value("options").(*dynvalue.Object)
	requestSeconds := dynvalue.Get(c.workflowValue("timing"), "request_seconds")
	// Описание хранит расчёт по правилу проекта. Запас добавляем только при
	// сборке нового заказа, поэтому смена разрешения не накапливает секунды,
	// а повтор сохранённого запроса и перевод черновика сохраняют его длину.
	if c.SheetMethod {
		constraint.ExtraSeconds = 1
		requestSeconds = dynvalue.ToNumber(requestSeconds) + constraint.ExtraSeconds
	}
	if c.EditMethod {
		// Обычная правка сохраняет длину исходника. Для внешнего эталона нельзя
		// пересобрать прежнюю попытку с произвольным участком под видом нового заказа.
		if isExternalEdit(c) && math.Abs(editSeconds(c)-c.Window) > 1e-6 {
			return providers.PaidInput{}, caps, nil, errors.New(textGuideWindowChanged)
		}
		constraint = nil
		if motionDirection != "" {
			required.Set(rules.Motion.DirectionParameter, directionValue)
		} else if isExternalEdit(c) {
			requestSeconds = guideDuration(c.Window)
		} else {
			requestSeconds = editDuration(editSeconds(c), rules.Edit)
		}
	} else {
		required.Set("aspect_ratio", settings.Value("aspect_ratio"))
	}
	input := providers.PaidInput{
		Project: c.Project, Shot: c.Shot, Kind: mediaproviders.Video, Command: command, PreferredModel: &preferred,
		DurationConstraint: constraint, RequiredParameters: required, ProjectOptions: options, Inputs: inputs, Outputs: 1, Prompt: prompt,
	}
	if c.SheetMethod {
		input.Sheet, _ = c.workflowValue("sheet").(*dynvalue.Object)
	}
	return input, ordered, func(item mediaapi.Model) *dynvalue.Object {
		var parameters *dynvalue.Object
		if motionDirection != "" {
			parameters = motionRequestParameters(paid.Rules, item, settings, input, directionValue)
		} else {
			parameters = videoParameters(paid.Rules, defaults, item, settings, requestSeconds, input)
		}
		for _, sound := range externalEditSoundParameters(c, rules) {
			if name := providers.ArgumentName(modelArguments(item), sound); name != "" {
				parameters.Set(name, false)
			}
		}
		if change != nil {
			for name, value := range change.Parameters {
				parameters.Set(name, fromJSON(value))
			}
		}
		return parameters
	}, nil
}

func externalEditSoundParameters(c *Context, rules *mediaapi.VideoRules) []string {
	if !isExternalEdit(c) {
		return nil
	}
	if editMotionDirection(c) != "" {
		return rules.Motion.SoundParameters
	}
	return rules.Edit.SoundParameters
}

func lockedExternalEditParameter(c *Context, rules *mediaapi.VideoRules, name string) bool {
	plain := providers.PlainParameterName(name)
	if editMotionDirection(c) != "" && plain == providers.PlainParameterName(rules.Motion.DirectionParameter) {
		return true
	}
	return slices.ContainsFunc(externalEditSoundParameters(c, rules), func(sound string) bool {
		return plain == providers.PlainParameterName(sound)
	})
}

// modelRank — место модели в списке адаптера; модели вне списка — после него.
func modelRank(models []string, id string) int {
	if index := slices.Index(models, id); index >= 0 {
		return index
	}
	return len(models)
}

// videoParameters — параметры запроса для модели item: длительность описания, разрешение и
// пропорции проекта, если модель их объявляет (пропорции, которые задаёт начальный кадр, не
// передаются: с настройкой сверяется сам кадр), и значения единого плана адаптера (defaults —
// режима по опорам или по референсам).
func videoParameters(rules mediaapi.RequestRules, defaults []mediaapi.ParameterDefault, item mediaapi.Model, settings *dynvalue.Object, requestSeconds any, input providers.PaidInput) *dynvalue.Object {
	arguments := modelArguments(item)
	parameters := dynvalue.NewObject()
	if requestSeconds != dynvalue.Undefined {
		parameters.Set("duration", requestSeconds)
	}
	// Для листа инструкция требует явно задать пропорции полотна.
	frame := input.Sheet == nil && rules.FrameDefined != nil && slices.ContainsFunc(input.Inputs, func(entry providers.PaidInputItem) bool { return rules.FrameDefined.Slots.MatchString(entry.Slot) })
	for _, setting := range []string{"resolution", "aspect_ratio"} {
		name := providers.ArgumentName(arguments, setting)
		value := settings.Value(setting)
		if name == "" || !dynvalue.Truthy(value) || (frame && slices.Contains(rules.FrameDefined.Parameters, name)) {
			continue
		}
		parameters.Set(name, value)
	}
	for _, preference := range defaults {
		name := providers.ArgumentName(arguments, preference.Name)
		if name == "" {
			continue
		}
		allowed, limited := dynvalue.AsArray(dynvalue.Get(arguments.Value(name), "allowed"))
		for _, value := range preference.Values {
			if !limited || slices.ContainsFunc(allowed, func(entry any) bool { return dynvalue.ToString(entry) == dynvalue.ToString(value) }) {
				parameters.Set(name, value)
				break
			}
		}
	}
	return parameters
}

// modelArguments — объявления параметров модели; повреждённое объявление — пустой объект.
func modelArguments(item mediaapi.Model) *dynvalue.Object {
	value, err := dynvalue.Parse(item.Arguments)
	if object, ok := value.(*dynvalue.Object); err == nil && ok {
		return object
	}
	return dynvalue.NewObject()
}

// RequestOptions — productionWorkflow.requestOptions: модели команды видео адаптера по свежим
// объявлениям и их выбираемые параметры для диалога «Изменить» вопроса request_choice — общий
// отбор providers.Choices: перечни допустимых значений, кроме того, что задают описание и проект
// (длительность, разрешение, пропорции), обязательных значений провайдера и числа результатов.
func (w *Workflow) RequestOptions(ctx context.Context, project, shot, packageDir string) (RequestOptions, error) {
	canonical, err := dynvalue.Realpath(project)
	if err != nil {
		return RequestOptions{}, err
	}
	c, err := ReadContext(canonical, shot, packageDir)
	if err != nil {
		return RequestOptions{}, err
	}
	if err := requestAllowed(c, &RequestChange{Model: "-"}); err != nil {
		return RequestOptions{}, err
	}
	media, settings, err := w.videoMedia(c)
	if err != nil {
		return RequestOptions{}, err
	}
	rules := media.Paid.Rules
	if rules.Video == nil {
		return RequestOptions{}, errors.New(textChooseVideoProvider())
	}
	result := RequestOptions{Models: []RequestModel{}, Parameters: map[string]any{}}
	caps := media.Capabilities(ctx, canonical)
	input, ordered, candidate, err := requestSelection(c, media.Paid, settings, caps, nil)
	if err != nil {
		return RequestOptions{}, err
	}
	_, looksSupported := media.SavedLooks()
	result.Marked = len(savedlooks.Codes(input.Prompt)) > 0
	// Для отдельных референсов ручной выбор шире автоматического. У листа
	// и правки пользователь видит только модели, поддерживающие способ съёмки.
	if c.SheetMethod || c.EditMethod {
		caps = ordered
	}
	for _, item := range caps.Models {
		if item.Command != input.Command {
			continue
		}
		model := RequestModel{ID: item.ID, Parameters: []RequestParameter{}}
		for _, choice := range providers.Choices(rules, mediaproviders.Video, item.Arguments) {
			if lockedExternalEditParameter(c, rules.Video, choice.Name) {
				continue
			}
			model.Parameters = append(model.Parameters, RequestParameter{Name: choice.Name, Values: choice.Values})
		}
		// Пригодность — той же проверкой, что у сборки запроса этой моделью, без записи и сети.
		if err := providers.PaidModelProblem(media.Paid, input, caps, item, candidate); err != nil {
			model.Unavailable = modelProblem(err, input.Inputs)
		}
		if item.ID == rules.Video.DraftModel && item.Command == rules.Video.Command {
			// Отдельно проверяем обе конфигурации, включая опоры и правило длительности.
			// Разрешение проекта может отсутствовать у модели черновиков.
			for _, resolution := range []string{"1080p", "480p"} {
				if resolution == "480p" && len(savedlooks.Codes(input.Prompt)) > looksLimit(item.Appearance, looksSupported) {
					continue
				}
				change := &RequestChange{Model: item.ID, Resolution: resolution}
				variant, _, params, err := requestSelection(c, media.Paid, settings, caps, change)
				if err != nil {
					return RequestOptions{}, err
				}
				if providers.PaidModelProblem(media.Paid, variant, caps, item, params) == nil {
					model.Resolutions = append(model.Resolutions, resolution)
					model.Unavailable = ""
				}
			}
		}
		model.Looks = looksWarning(c, input.Prompt, item, looksSupported)
		result.Models = append(result.Models, model)
	}
	request, err := readJSON(filepath.Join(c.PackageDir, dynvalue.ToString(c.workflowValue("request_dir")), "request.json"))
	if err != nil {
		return RequestOptions{}, err
	}
	result.Model, _ = dynvalue.Get(request, "model").(string)
	if parameters, ok := dynvalue.Get(request, "parameters").(*dynvalue.Object); ok {
		if slices.ContainsFunc(result.Models, func(m RequestModel) bool { return len(m.Resolutions) > 0 }) {
			result.Resolution, _ = parameters.Value("resolution").(string)
		}
		for _, name := range parameters.Keys() {
			if !providers.FixedParameter(rules, mediaproviders.Video, name) && !lockedExternalEditParameter(c, rules.Video, name) {
				result.Parameters[name] = dynvalue.Raw(parameters.Value(name))
			}
		}
	}
	return result, nil
}

// videoSelectionProblem объединяет одинаковые причины в порядке выбора моделей.
// Имена слотов и значения параметров переводятся так же, как в окне «Изменить».
func videoSelectionProblem(provider string, selection *providers.ModelSelectionError, inputs []providers.PaidInputItem) error {
	models := make(map[string][]string)
	var reasons []string
	for _, failure := range selection.Failures {
		reason := modelProblem(failure.Cause, inputs)
		if len(models[reason]) == 0 {
			reasons = append(reasons, reason)
		}
		models[reason] = append(models[reason], failure.Model)
	}
	for i, reason := range reasons {
		reasons[i] = strings.Join(models[reason], ", ") + " — " + reason
	}
	return errors.New(textNoVideoModel(providers.Title(provider, provider), strings.Join(reasons, " ")))
}

// modelProblem — причина отказа модели словами пользователя: вход называется назначением
// («Последний кадр», «Срез речи»), длительность, разрешение и пропорции — значениями плана и
// модели; прочие причины — как есть.
func modelProblem(err error, inputs []providers.PaidInputItem) string {
	var input *providers.InputNotDeclaredError
	if errors.As(err, &input) {
		frames := 0
		role := ""
		for _, entry := range inputs {
			if entry.Role != roleSpeech {
				frames++
			}
			if entry.Slot == input.Name {
				role = entry.Role
			}
		}
		switch role {
		case "":
			return err.Error()
		case roleSpeech:
			return textModelNoSpeech
		default:
			return textModelNoFrame(role, frames)
		}
	}
	var duration *providers.DurationMismatchError
	if errors.As(err, &duration) {
		return textModelDuration(dynvalue.NumberToString(duration.Duration), joinSeconds(duration.Allowed))
	}
	var unsupported *providers.UnsupportedParameterError
	if errors.As(err, &unsupported) {
		value := strings.Trim(unsupported.Value, `"`)
		allowed := strings.Join(unsupported.Allowed, ", ")
		switch providers.PlainParameterName(unsupported.Name) {
		case "duration":
			return textModelDuration(value, allowed)
		case "resolution":
			return textModelResolution(value, allowed)
		case "aspectratio":
			return textModelAspectRatio(value, allowed)
		}
	}
	return err.Error()
}

// joinSeconds — длительности модели через запятую: «5, 10».
func joinSeconds(values []float64) string {
	texts := make([]string, len(values))
	for index, value := range values {
		texts[index] = dynvalue.NumberToString(value)
	}
	return strings.Join(texts, ", ")
}

// fromJSON — значение изменения из JSON интерфейса в значение dynvalue запроса.
func fromJSON(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	parsed, err := dynvalue.Parse(data)
	if err != nil {
		return nil
	}
	return parsed
}
