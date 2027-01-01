package mediaapi

import (
	"context"
	"encoding/json"
	"regexp"
	"time"
)

// Здесь — часть контракта адаптера, которую использует слой провайдеров приложения
// (internal/providers): правила нормализации зафиксированного запроса, строки страницы «Инструменты»
// и DTO возможностей. Конкретный провайдер объявляет их методами своей строки таблицы
// internal/mediaadapters (RulesProvider, EnvironmentProvider), поэтому добавление провайдера —
// одна строка таблицы и папка его пакета, без второй таблицы адаптеров.

// Alias — синонимы одного параметра у провайдера: каноническое имя и все его написания.
// Порядок групп важен: первая группа, содержащая имя, задаёт синонимы.
type Alias struct {
	Name  string
	Names []string
}

// InputFlag — короткий флаг входа (image, tailImage, …) и шаблон объявленных слотов, в которые он
// раскрывается до фиксации SHA. Порядок флагов виден в тексте ошибки «Не смешивайте именованные
// входы с короткими флагами image/tailImage/…».
type InputFlag struct {
	Flag    string
	Pattern *regexp.Regexp
}

// Enforced — значение, которое приложение задаёт всегда, если модель объявляет параметр; явное
// значение из Rejected — ошибка с текстом Message (например, запрет логотипа).
type Enforced struct {
	Name     string
	Value    any
	Rejected []any
	Message  string
}

// ImageSeries — параметр серии изображений: для одной опоры и обложки серия выключается Off.
type ImageSeries struct {
	Names []string
	Off   any
}

// ImageRules — запрос одного изображения (опора или обложка).
type ImageRules struct {
	// Command — команда по числу переданных референсов.
	Command func(references int) string
	// ReferenceSlot — именованный слот N-го переданного референса (с нуля).
	ReferenceSlot func(index int) string
	// Series — nil, если у провайдера нет серии изображений.
	Series *ImageSeries
}

// VideoRules — сборка запроса видео плана приложением по утверждённым опорам, без агента. Общий
// код (internal/productionworkflow) знает о провайдере только эти правила: имена слотов, моделей и
// параметров принадлежат адаптеру.
type VideoRules struct {
	// DraftModel допускает выбор черновика и прямого заказа в одной попытке.
	// Команда перевода применяется только к сохранённому результату этой модели.
	DraftModel, FinalCommand string
	// Command — команда видео по опорам: настоящие кадры плана в заданные моменты.
	Command string
	// FrameSlots — именованные слоты count утверждённых опор по порядку плана (count ≥ 1): первая
	// опора — начальный кадр, последняя — конечный, остальные — промежуточные.
	FrameSlots func(count int) []string
	// SpeechSlot — слот точного WAV речевого плана; "" — звуковой вход не передаётся.
	SpeechSlot string
	// Models — модели, которые пробуются после предпочтения проекта и до остальных моделей
	// команды в порядке каталога: при равной пригодности первой стоит более дешёвая.
	Models []string
	// Defaults — значения параметров единого плана: объявленный моделью параметр получает
	// первое из Values, которое допускает объявление (без списка допустимых — первое).
	Defaults []ParameterDefault
	// Sheet — лист вместо обычного начального кадра. nil — провайдер не поддерживает листы.
	Sheet *SheetRules
	// References — режим видео по референсам без опор: картинки места, героев и кадр
	// предшественника в запросе вместе с сохранёнными образами; nil — способа «По референсам»
	// у провайдера нет.
	References *ReferenceRules
	// Edit — режим правки готового ролика: исходное видео плана меняется по промпту, герои,
	// движение и камера исходника сохраняются; nil — правки видео у провайдера нет.
	Edit *EditRules
	// Motion — съёмка с переносом движения из видео на героя с изображения.
	// nil — провайдер не поддерживает перенос движения.
	Motion *MotionRules
}

// MotionRules — запрос нового видео с изображением героя и эталоном движения.
// Длительность выхода определяется видеоэталоном.
type MotionRules struct {
	Command              string
	Models               []string
	ImageSlot, VideoSlot string
	// DirectionParameter и его значения для ориентации по видео или по изображению.
	DirectionParameter             string
	VideoDirection, ImageDirection string
	// MinSeconds и MaxSeconds — границы длины эталона; у ориентации по изображению
	// свой верхний предел.
	MinSeconds, MaxSeconds, ImageDirectionMaxSeconds float64
	MinShortEdge, MaxLongEdge                        int
	SDROnly                                          bool
	// SoundParameters — переключатели звука, которые остаются выключенными в попытке.
	SoundParameters []string
	// Defaults — значения параметров режима, как VideoRules.Defaults.
	Defaults []ParameterDefault
}

// EditRules — запрос правки готового видео: исходный ролик в своём слоте и картинки-образцы того,
// что в него добавляется. Сюда входят только модели, которые правят сам исходник; модели, которые
// берут видео образцом для новой генерации, правкой не считаются.
type EditRules struct {
	// Command — команда режима.
	Command string
	// Models — модели правки по порядку выбора; другие модели команды автоматическая сборка не
	// берёт.
	Models []string
	// VideoSlot — слот исходного видео; VideoMention — его обозначение в тексте промпта.
	VideoSlot    string
	VideoMention string
	// ImageSlot и Mention — слот и обозначение index-й картинки (с 0).
	ImageSlot func(index int) string
	Mention   func(index int) string
	// MinSeconds и MaxSeconds — допустимая длина исходника в секундах.
	MinSeconds float64
	MaxSeconds float64
	// Ограничения прямого видеовхода применяются к внешнему ролику для новой попытки.
	SDROnly        bool
	MinFPS, MaxFPS float64
	MaxBytes       int64
	// MaxInputs — сколько картинок и сохранённых образов вместе принимает модель рядом с видео.
	MaxInputs int
	// SoundParameters — переключатели звука, которые остаются выключенными у внешнего видео.
	SoundParameters []string
	// Defaults — значения параметров режима, как VideoRules.Defaults; пропорции правки задаёт
	// исходник, поэтому настройка проекта к ним не применяется.
	Defaults []ParameterDefault
}

// ReferenceRules — запрос видео по референсам: картинки идут не кадрами плана, а образцами, на
// которые промпт ссылается обозначением провайдера. Сколько картинок принимает модель, говорят
// её слоты в объявлении.
type ReferenceRules struct {
	// Command — команда режима.
	Command string
	// Models — модели режима по порядку выбора; другие модели команды автоматическая сборка не
	// берёт (выбрать их можно в «Изменить»).
	Models []string
	// ImageSlot — слот index-й картинки (с 0).
	ImageSlot func(index int) string
	// Mention — обозначение index-й картинки (с 0) в тексте промпта.
	Mention func(index int) string
	// Defaults — значения параметров режима, как VideoRules.Defaults.
	Defaults []ParameterDefault
}

// ParameterDefault — предпочтительные значения параметра Name по порядку.
type ParameterDefault struct {
	Name   string
	Values []any
}

// FrameDefined — параметры, которые при переданном начальном кадре (слот по шаблону Slots)
// задаёт сам кадр: их можно не передавать, а настройка проекта сверяется по размерам изображения.
type FrameDefined struct {
	Slots      *regexp.Regexp
	Parameters []string
}

// EditSourceRole отличает исходное видео правки от образца в той же команде провайдера.
const EditSourceRole = "Исходное видео правки"

// RequestRules — правила нормализации зафиксированного запроса, которые общий платный адаптер
// (internal/providers) получает из конфигурации провайдера. Значения параметров — значения
// internal/dynvalue: от их сравнения и печати зависят тексты ошибок, проверяемые эталонами.
type RequestRules struct {
	// Aliases — синонимы параметров по виду медиа.
	Aliases map[string][]Alias
	// OutputCount — имена параметра числа результатов; модель без него даёт ровно один результат.
	OutputCount []string
	InputFlags  []InputFlag
	Enforced    []Enforced
	Image       ImageRules
	// DraftVideoCommands — команды видео, которые агент видит при описании плана без липсинка
	// (длительности моделей для requestSeconds); nil — все команды вида.
	DraftVideoCommands []string
	// FrameDefined — nil, если кадр ничего не задаёт.
	FrameDefined *FrameDefined
	// Video — nil, если запрос видео приложение не собирает (провайдер без платной отправки видео).
	Video *VideoRules
}

// RulesProvider — платный провайдер с правилами запроса для общего платного адаптера
// приложения. Только такие строки таблицы internal/mediaadapters слой провайдеров считает
// платными адаптерами.
type RulesProvider interface {
	RequestRules() RequestRules
}

// EnvironmentCheck — EnvironmentCheck контракта (frontend/src/shared/types.ts): строка страницы
// «Инструменты». Необязательные поля опускаются из JSON.
type EnvironmentCheck struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	OK             bool   `json:"ok"`
	Detail         string `json:"detail"`
	Hint           string `json:"hint"`
	ProductionOnly bool   `json:"productionOnly"`
	// ElapsedMs — время фактической проверки; nil — не измерялось.
	ElapsedMs *int `json:"elapsedMs,omitempty"`
	// Status — pending, running или done; "" — поле отсутствует.
	Status        string `json:"status,omitempty"`
	Bundled       *bool  `json:"bundled,omitempty"`
	External      *bool  `json:"external,omitempty"`
	LoginProvider string `json:"loginProvider,omitempty"`
}

// EnvironmentUpdate — изменение строки проверки среды по её id (Partial<EnvironmentCheck>):
// заполненные поля заменяют прежние.
type EnvironmentUpdate struct {
	Status    string
	OK        *bool
	Detail    *string
	ElapsedMs *int
}

// Environment — начальные строки страницы «Инструменты» в порядке
// показа и проверка, которая сообщает результаты через update.
type Environment struct {
	Checks []EnvironmentCheck
	Run    func(ctx context.Context, update func(id string, patch EnvironmentUpdate))
}

// EnvironmentProvider — платный провайдер со строками страницы «Инструменты».
type EnvironmentProvider interface {
	Environment() Environment
}

// LoginOptions — параметры входа к провайдеру.
type LoginOptions struct {
	// OpenBrowser — открыть адрес авторизации самому; false — как --no-browser: адрес
	// открывает вызывающий по строке AUTHORIZE_URL.
	OpenBrowser bool
	// Timeout — ожидание подтверждения в браузере; 0 — предел адаптера.
	Timeout time.Duration
	// Report получает строки «AUTHORIZE_URL <адрес>» и «BROWSER_NOT_OPENED», которые CLI входа
	// печатает в stderr. nil — не сообщать.
	Report func(line string)
}

// Model — MediaModel контракта: модель одной команды. Arguments и Slots — объекты объявлений
// MediaArgument (required, default, allowed, max_items и прочие поля сервиса), Limits — лимиты
// модели; все три хранятся JSON как есть, в порядке ключей ответа сервиса. Appearance — способ
// передачи облика сущности по объявлению адаптера (AppearanceDescriber); nil — никак, поле
// опускается из JSON. Choices — параметры, которые выбирает пользователь (providers.Choices);
// пусто — выбирать нечего, поле опускается из JSON.
type Model struct {
	ID         string          `json:"id"`
	Command    string          `json:"command"`
	Arguments  json.RawMessage `json:"arguments"`
	Slots      json.RawMessage `json:"slots"`
	Limits     json.RawMessage `json:"limits"`
	Appearance *Appearance     `json:"appearance,omitempty"`
	Choices    []Choice        `json:"choices,omitempty"`
}

// Choice — MediaChoice контракта: параметр модели с перечнем допустимых значений, которые
// выбирает пользователь, а не задают проект и приложение. Values — JSON-значения в том виде, в
// каком они пишутся в запрос (true, 5, "high"); Default — значение сервиса по объявлению, nil —
// не объявлено.
type Choice struct {
	Name    string `json:"name"`
	Values  []any  `json:"values"`
	Default any    `json:"default,omitempty"`
}

// Capabilities — MediaCapabilities контракта: объявления моделей провайдера вида медиа.
// GenerationVerified всегда false: наличие объявлений не доказывает работу генератора аккаунта.
type Capabilities struct {
	Provider           string   `json:"provider"`
	Kind               string   `json:"kind"`
	Available          bool     `json:"available"`
	CheckedAt          string   `json:"checkedAt"`
	Models             []Model  `json:"models"`
	Problems           []string `json:"problems"`
	GenerationVerified bool     `json:"generationVerified"`
}

// Общие тексты строк провайдеров на странице «Инструменты»: их подставляют адаптеры разных
// провайдеров.
const (
	TextEnvironmentWaiting = "Ожидание проверки"
	TextBundledClient      = "Клиент SongFrame входит в поставку"
)

// FramePrompt — ProductionFramePrompt контракта: описание одной опоры плана.
type FramePrompt struct {
	ID string `json:"id"`
	// Role — first, middle или last.
	Role           string   `json:"role"`
	TimeSeconds    float64  `json:"timeSeconds"`
	Prompt         string   `json:"prompt"`
	ReferencePaths []string `json:"referencePaths"`
}

// ApprovedFrame — утверждённая опора пакета: референс согласованности следующих кадров.
type ApprovedFrame struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Path string `json:"path"`
}

// CompositionSnapshot — снимок вида из камеры для опоры ID (Role — кадр точки съёмки start или end) и что на
// нём стоит: Characters — фигур персонажей (цилиндры), Vehicles — фигур транспорта (коробки). По ним задание
// агента описывает болванку только тем, что на ней есть.
type CompositionSnapshot struct {
	ApprovedFrame
	Characters int
	Vehicles   int
}

// ImagesInput — ProductionImagesInput контракта: запрос опор провайдеру-агенту или одной опоры
// платному провайдеру (ему ApprovedFrames уходят входами после референсов описания). Notes и
// ApprovedFrames — nil, если поля нет; пустой список и отсутствие различаются, потому
// что входят в SHA запроса.
type ImagesInput struct {
	Project        string           `json:"project"`
	Shot           string           `json:"shot"`
	PackageDir     string           `json:"packageDir"`
	Frames         []FramePrompt    `json:"frames"`
	Notes          *[]string        `json:"notes,omitempty"`
	ApprovedFrames *[]ApprovedFrame `json:"approvedFrames,omitempty"`
	// ReferenceEntities — сущность кастинга каждого референса по пути от проекта, как в
	// ReferencePaths: задание агента подписывает копии, чтобы он не угадывал, какой файл чей
	// (замечание «референс "Пекарня"» указывает на файл этой сущности). Путь без сущности
	// остаётся без подписи.
	ReferenceEntities map[string]ReferenceEntity `json:"referenceEntities,omitempty"`
	// PreviousFrames — прежние варианты переделываемых опор: после замечания кандидат снимается,
	// а его файл остаётся в пакете. Без него агент не видит, что и где исправлять, и точечная
	// правка («исправь только часы») невозможна. Только для задания провайдера-агента, в контракт
	// window.api не входит.
	PreviousFrames []ApprovedFrame `json:"-"`
	// StateBase — утверждённая базовая опора плана из опор (K01): опора-состояние — правка этого
	// изображения, где меняется только состояние предмета или света. nil — план не собирается из опор или
	// создаётся сама K01. Только для задания провайдера-агента, в контракт window.api не входит.
	StateBase *ApprovedFrame `json:"-"`
	// EditBase — утверждённая опора, правкой которой создаётся опора плана с неподвижной камерой: ближайшая по
	// времени из ApprovedFrames. Фон, ракурс и крупность у таких опор одинаковые, и новый кадр с чуть сдвинутым
	// фоном модель видео ведёт как движение. nil — камера движется или неизвестна, утверждённых нет или это план
	// из опор (у него StateBase). Только для задания провайдера-агента, в контракт window.api не входит.
	EditBase *ApprovedFrame `json:"-"`
	// Composition — снимок вида из камеры создаваемой опоры: серая болванка схемы локации из точки камеры,
	// схема композиции для генератора. nil — снимка нет или он выключен. Только для задания провайдера-агента,
	// в контракт window.api не входит.
	Composition *CompositionSnapshot `json:"-"`
	// Frame и Scheme — факты кадра точки съёмки плана и схема её локации без цвета (значения JSON);
	// nil — у плана нет точки съёмки или схемы. Агент изображений передаёт по ним генератору ракурс
	// видимыми признаками и форму ориентиров и сверяет с ними результат: градусы наклона из промпта
	// генератор не переводит в перспективу. Только для задания провайдера-агента, в контракт и SHA
	// запроса не входят.
	Frame  any `json:"-"`
	Scheme any `json:"-"`
	// CameraMoves — камера точки съёмки плана движется или поворачивается за план: утверждённые опоры сняты с
	// другой точки, и задание агента велит брать из них только облик героев, предметов и свет, а фон и горизонт
	// рисовать с точки создаваемой опоры. Только для задания провайдера-агента, в контракт и SHA запроса не входит.
	CameraMoves bool `json:"-"`
	// BeforeStart сохраняет предложение с ID задания до запуска агента изображений.
	// Служебная функция Go: в JSON, контракт window.api и SHA запроса не входит.
	BeforeStart func(jobID string) error `json:"-"`
}

// ReferenceEntity — сущность кастинга, которой принадлежит изображение референса.
type ReferenceEntity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// FrameCandidate — ProductionFrameCandidate контракта: кандидат опоры id в файле path.
type FrameCandidate struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Artifact — результат генерации (оригинал платного провайдера или
// кандидат опоры провайдера-агента) с номером, SHA-256 и размерами изображения.
type Artifact struct {
	Path    string `json:"path"`
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	SHA256  string `json:"sha256"`
	FrameID string `json:"frameId,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

// AgentExecutionRef — AgentMediaExecutionRef контракта: задание опор провайдера-агента.
type AgentExecutionRef struct {
	Provider   string `json:"provider"`
	Kind       string `json:"kind"`
	RequestSha string `json:"requestSha"`
	AgentJobID string `json:"agentJobId"`
}

// PaidExecutionRef — PaidMediaExecutionRef контракта: зафиксированная попытка платного провайдера.
type PaidExecutionRef struct {
	Provider   string `json:"provider"`
	Kind       string `json:"kind"`
	RequestSha string `json:"requestSha"`
	RequestDir string `json:"requestDir"`
}

// ReferenceImage — GenerationReferenceImage контракта: закреплённая копия опоры запроса
// изображения (обложка, референс) с подписью, SHA-256 и размером в байтах.
type ReferenceImage struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
