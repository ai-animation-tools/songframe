package productionworkflow

import (
	"os"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers"
	"songframe/resources"
)

// promptContract — инструкция и JSON-контракт задания агента производства после текста скилла.
// Владелец промпта — этот проход; текст входит в SHA задания агента и зафиксирован эталоном
// testdata/golden/production-workflow.
const promptContract = "" +
	"Форма: description={\"schemaVersion\":1,\"stage\":\"description\",\"description\":\"текст\",\"requestSeconds\":целое,\"keyframes\":[{\"id\":\"K01\",\"role\":\"first\",\"timeSeconds\":0,\"prompt\":\"полный промпт изображения\",\"referencePaths\":[\"source/...\"]},...,{\"id\":\"KNN\",\"role\":\"last\",\"timeSeconds\":requestSeconds,\"prompt\":\"...\",\"referencePaths\":[]}]}; " +
	"prompt={\"schemaVersion\":1,\"stage\":\"prompt\",\"prompt\":\"полный видеопромпт на языке указаний провайдера\",\"translation\":\"тот же промпт по-русски\"}. " +
	"Никаких других полей, кроме необязательного copyOf опоры. ID опор K01,K02,... подряд, first на 0 и last на requestSeconds, middle строго между. " +
	"Копия — только первая опора плана, продолжающего кадр принятого плана без смены точки: {\"id\":\"K01\",\"role\":\"first\",\"timeSeconds\":0,\"prompt\":\"\",\"referencePaths\":[],\"copyOf\":\"path кадра из continuityFrames\"}; приложение не создаёт такую опору, а берёт сам кадр. Двух одинаковых опор в плане не делай: удержание кадра делает приёмка. Сохраняй утверждённую постановку, внешность и непрерывность. " +
	"Запрос видео (модель, параметры, входы) по утверждённым опорам и видеопромпту собирает приложение; settings.model — предпочтение модели для него. " +
	"Соблюдай settings.duration_rule и выбери ближайшую длительность, которую по capabilities поддерживает модель, принимающая все опоры плана. Не выдумывай возможности моделей, путь WAV и цену. На этапах description и prompt speech может ещё отсутствовать: приложение режет WAV в блоке «Речь» после описания, длиной requestSeconds от начала окна; не прерывайся из-за этого. Для речевого плана requestSeconds выбирай в пределах lipSync.min..lipSync.max (длина звука, которую принимает провайдер) и по правилу длительности; запас после окна уходит в монтаж обрезкой. Пути только из allowedPaths. " +
	"Если manualGeneration=true, видео плана создаёт пользователь вне приложения в форме сайта провайдера по одной опоре, звуку среза и видеопромпту. На этапе description — ровно одна опора K01 с role first и timeSeconds 0, без last. На этапе prompt не используй обозначения входов (图片1, 音频1 и подобные): пиши «изображение» и «аудио» — «Изображение задаёт внешность…», «используй изображение как визуальный референс», «движения губ точно совпадают с исполнением в аудио». Запроса к сервису нет: правила lipSync и capabilities к такому плану не относятся, и отсутствие в capabilities режима lip sync или звукового слота — не причина отказа. requestSeconds — наименьшее целое число, удовлетворяющее settings.duration_rule относительно окна, без сетки длительностей моделей: такой длины приложение режет срез речи, который пользователь загрузит на сайт. " +
	"Если manualVideo=true, для этой попытки пользователь выбрал создать видео вне приложения в форме сайта сервиса по утверждённым опорам и видеопромпту. На этапе prompt не используй обозначения входов (图片1 и подобные): называй опоры словами — «первое изображение», «последнее изображение», «промежуточное изображение». " +
	"Длина видеопромпта — не больше promptMaxChars символов (предел провайдера видео); если promptMaxChars нет, предела нет. " +
	"Если передан keyframeCount, число опор выбрал пользователь: на этапе description верни ровно keyframeCount опор; при keyframeCount=1 — одна опора K01 с role first и timeSeconds 0, без last; при 2 — first и last; больше — first, last и middle между ними. Без keyframeCount число опор выбирай сам. " +
	"Если scene.static_shot=true, план — «Сборка из опор»: видео не генерируется, приложение собирает его сменой изображений опор и само добавляет медленный наезд или отъезд, этапа prompt нет. На этапе description K01 — role first на 0, каждая следующая опора — состояние с role middle и временем начала строго внутри windowSeconds, last нет; если постановка не называет смен состояния, опора одна — K01. requestSeconds — windowSeconds, округлённое вверх до целого. Наезд, отъезд или неподвижная камера в постановке этому не противоречат: все опоры одного ракурса и крупности, наезд и отъезд делает сборка. С keyframeCount — ровно столько опор с теми же ролями. " +
	"На этапе description противоречие сценария, из-за которого непротиворечивые опоры не подготовить, — не текст, а отказ blocked={\"schemaVersion\":1,\"stage\":\"blocked\",\"reason\":\"итог одной фразой\",\"problems\":[{\"phase\":\"before|after\",\"entity\":\"ID сущности\",\"property\":\"ключ свойства\",\"conflict\":\"текущее значение и его источник из stateSources, с чем и почему оно расходится\",\"fix\":\"новое значение свойства или null\"},{\"field\":\"action|camera|continuity|references|viewpoint\",\"conflict\":\"...\"}]} по разделу «Противоречия сценария»."

// descriptionGeometryInstruction применяется вместе со сверкой переданной геометрии описания.
const descriptionGeometryInstruction = "\n\nГеометрию схем локаций бери только из переданных frame и scheme. Не открывай plan/schemes.json и не используй схемы других локаций. Если этих полей нет, опирайся на постановку и переданные материалы."

// editContract — дополнение контракта задания попытки правки готового видео (editVideo в
// контексте). Пишется только в такие задания: промпты остальных попыток и их эталоны не меняются.
const editContract = " " +
	"Если передан editVideo, попытка исправляет готовый ролик плана по просьбе editVideo.request: описания, опор, длительности и выбора модели нет, этап только prompt. " +
	"Верни prompt и translation по правилам «Правка готового видео»: исходник — метка [#V01], картинки — метки [#R01] с ID из attachedReferences, герои с образом — метки из savedLooks; обозначения провайдера не пиши, приложение заменит метки по месту входа в запросе."

const externalReplaceContract = " " +
	"Если editVideo.source=external и editVideo.motion_direction отсутствует, замени героя, указанного в editVideo.request, героем с приложенного фото. Сохрани действие, темп, камеру, фон и остальных участников исходного ролика. " +
	"Верни prompt и translation. Укажи ролик меткой [#V01], а фото героя меткой [#R01] из attachedReferences. Обозначения провайдера подставит приложение."

const externalMotionContract = " " +
	"Если передан editVideo.motion_direction, опиши сцену и героя с приложенного изображения по просьбе editVideo.request. Движение бери из видео. Сохранение его фона и камеры не требуется. " +
	"Верни prompt и translation обычным текстом без меток входов и образов."

// referencesContract — дополнение контракта задания попытки по референсам (referencesVideo в
// контексте). Пишется только в такие задания: промпты и эталоны попыток по опорам не меняются.
const referencesContract = " " +
	"Если передан referencesVideo, попытка делается по референсам без опор: на этапе description вместо keyframes верни references — description={\"schemaVersion\":1,\"stage\":\"description\",\"description\":\"текст\",\"requestSeconds\":целое,\"references\":[{\"id\":\"R01\",\"role\":\"start\",\"path\":\"path кадра из continuityFrames\"},{\"id\":\"R02\",\"role\":\"place\",\"entity\":\"ID локации\",\"path\":\"source/...\"},{\"id\":\"R03\",\"role\":\"entity\",\"entity\":\"ID сущности кастинга\",\"path\":\"source/...\"}]}. " +
	"ID R01,R02,... подряд; role start — только первая картинка, кадр принятого плана из continuityFrames, без entity; role place — картинка места: изображение сущности плана из allowedPaths с её ID или кадр принятого плана из continuityFrames без entity; role entity — изображение сущности плана из allowedPaths с её ID; среди картинок обязательно есть start или place; картинок от одной до referencesVideo.maxImages, одна картинка — один раз. keyframes и copyOf в таком ответе не пиши. " +
	"requestSeconds выбирай по settings.duration_rule и длительностям модели режима из capabilities. На этапе prompt ссылайся на картинку меткой [#R01] с её ID из attachedReferences, а не обозначением провайдера: приложение заменит метку обозначением по месту картинки в запросе."

// skillText — скилл ai-clip-scene и указания провайдеров, выбранных в проекте: SKILL.md,
// references/app-proposal.md, references/prompt-template.md, на этапе prompt — примеры принятых
// видеопромптов (описанию они не нужны и только удлинили бы его задание), раздел «Указания агенту»
// документа провайдера видео и изображений, у попытки по референсам — references/references-video.md,
// у попытки правки — references/video-edit.md вместо примеров (они о новой генерации, а не о
// правке). Пустые части пропускаются, части разделены пустой
// строкой. Файлы встроены в бинарник вместо чтения из корня комплекса.
func skillText(stage string, videoProvider, imageProvider any, method string) string {
	parts := []string{}
	files := []string{"SKILL.md", "references/app-proposal.md", "references/prompt-template.md"}
	if stage == "prompt" && method != methodEdit {
		files = append(files, "references/video-prompt-examples.md")
	}
	// Правила попытки по референсам и попытки правки — отдельной частью только для них.
	switch method {
	case methodReferences:
		files = append(files, "references/references-video.md")
	case methodEdit:
		files = append(files, "references/video-edit.md")
	}
	for _, file := range files {
		if text, err := resources.SkillFile(resources.SkillScene, file); err == nil && text != "" {
			parts = append(parts, text)
		}
	}
	// Особенности сервисов приходят из документов провайдеров, выбранных в проекте.
	if guide, ok := providers.Guide(mediaproviders.Video, videoProvider); ok && guide != "" {
		parts = append(parts, guide)
	}
	if guide, ok := providers.Guide(mediaproviders.Image, imageProvider); ok && guide != "" {
		parts = append(parts, guide)
	}
	return strings.Join(parts, "\n\n")
}

// agentPrompt — промпт задания этапа stage: скилл и режим приложения output=proposal; у попытки
// по референсам и попытки правки (method) — с их частью скилла и контракта.
func agentPrompt(stage string, videoProvider, imageProvider any, c *Context) string {
	method := c.method()
	if method == methodSheet {
		instructions, _ := resources.SkillFile(resources.SkillScene, "references/sheet-video.md")
		guide, _ := providers.SheetGuide(videoProvider)
		return instructions + "\n\n" + guide + "\n\nРежим приложения: output=proposal, stage=" + stage + "."
	}
	text := skillText(stage, videoProvider, imageProvider, method) + "\n\nРежим приложения: output=proposal, stage=" + stage +
		". Верни ровно один JSON без Markdown. Файлы не записывай; материалы клипа по путям из контекста можно открывать и смотреть. " + promptContract
	switch method {
	case methodReferences:
		text += referencesContract
	case methodEdit:
		switch {
		case editMotionDirection(c) != "":
			text += externalMotionContract
		case isExternalEdit(c):
			text += externalReplaceContract
		default:
			text += editContract
		}
	}
	return text
}

// readText — содержимое файла или "" без файла; ошибка чтения возвращается.
func readText(path string) (string, error) {
	if !dynvalue.Exists(path) {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", dynvalue.FsError("open", path, err)
	}
	return dynvalue.DecodeUTF8(data), nil
}

// contextInput — сведения задания, которых нет в Context: этап, врезки непрерывности, объявления
// моделей и замечание.
type contextInput struct {
	stage               string
	briefs              *dynvalue.Object
	description, prompt any
	lipSync             *mediaproviders.LipSync
	manual              bool
	// manualVideo — попытка с выбранным способом «Вручную вне приложения» (не речевой план без
	// липсинка, у того manual).
	manualVideo         bool
	capabilities        *dynvalue.Array
	capabilitiesProblem string
	note                any
	// promptMaxChars — предел длины видеопромпта провайдера для этапа prompt; 0 — ключ не пишется.
	promptMaxChars int
	// keyframeCount — число опор, выбранное пользователем для этапа description; 0 — ключ не пишется.
	keyframeCount int
	// shotFrames — кадры других планов этапа description (shotFramesTree); nil — ключ не пишется.
	shotFrames *dynvalue.Object
	// stateSources — источники значений врезок этапа description (stateSourcesTree); nil — ключ
	// не пишется.
	stateSources *dynvalue.Object
	// attachedFrames и materials — опоры, приложенные к заданию prompt, и пути к материалам клипа
	// (promptAttachments); nil — ключ не пишется.
	attachedFrames *dynvalue.Array
	materials      *dynvalue.Object
	// savedLooks — герои с сохранёнными образами этапов description и prompt (agentLooks.tree);
	// nil — ключ не пишется.
	savedLooks *dynvalue.Object
	// referencesVideo — попытка по референсам (referencesVideoTree); attachedReferences —
	// утверждённые референсы этапа prompt (referenceAttachments). nil — ключ не пишется.
	referencesVideo    *dynvalue.Object
	attachedReferences *dynvalue.Array
	// editVideo — попытка правки: просьба, длина и кадры исходника (editVideoTree); nil — ключ не
	// пишется.
	editVideo *dynvalue.Object
}

// referencesVideoTree — ключ referencesVideo контекста: предел картинок модели режима.
func referencesVideoTree(maxImages int) *dynvalue.Object {
	value := dynvalue.NewObject()
	value.Set("maxImages", float64(maxImages))
	return value
}

// agentContext — JSON контекста задания (порядок ключей зафиксирован эталоном): план, кастинг, врезки,
// настройки, текущий пакет, допустимые пути, возможности моделей и замечание.
func agentContext(c *Context, input contextInput) string {
	value := dynvalue.NewObject()
	value.Set("stage", input.stage)
	value.Set("scene", c.Scene)
	value.Set("shot", c.Scene)
	value.Set("cast", c.Cast)
	value.Set("references", c.References)
	// Факты кадра передаются только плану с точкой съёмки: контекст остальных не меняется.
	if c.Frame != nil {
		value.Set("frame", c.Frame)
	}
	// Схема локации — рядом с фактами кадра: по ней агент берёт форму и размеры ориентиров.
	if c.Scheme != nil {
		value.Set("scheme", c.Scheme)
	}
	value.Set("brief", input.briefs)
	settings := c.Settings
	if c.ShootingModel != "" {
		settings = settings.Clone()
		settings.Set("model", c.ShootingModel)
	}
	value.Set("settings", settings)
	if c.Workflow == nil {
		value.Set("existing", nil)
	} else {
		value.Set("existing", c.Workflow)
	}
	value.Set("description", input.description)
	value.Set("prompt", input.prompt)
	if c.SheetMethod && c.Sheet != nil {
		sheet := c.Sheet.Tree()
		sheet.Delete("sha256")
		value.Set("sheet", sheet)
	} else {
		value.Set("keyframes", c.FramePrompts)
	}
	value.Set("speech", c.Speech.tree())
	if input.lipSync == nil {
		value.Set("lipSync", nil)
	} else {
		limits := dynvalue.NewObject()
		limits.Set("min", input.lipSync.Min)
		limits.Set("max", input.lipSync.Max)
		value.Set("lipSync", limits)
	}
	// Признак ручной генерации передаётся только такому плану: контекст остальных не меняется.
	if input.manual {
		value.Set("manualGeneration", true)
	}
	// Выбранный для попытки ручной способ передаётся только ей: контекст остальных не меняется.
	if input.manualVideo {
		value.Set("manualVideo", true)
	}
	value.Set("allowedPaths", stringsArray(c.AllowedPaths))
	value.Set("windowSeconds", c.Window)
	value.Set("capabilities", input.capabilities)
	value.Set("capabilitiesProblem", input.capabilitiesProblem)
	value.Set("note", input.note)
	// Предел передаётся только этапу prompt с известным пределом: контекст остальных не меняется.
	if input.promptMaxChars > 0 {
		value.Set("promptMaxChars", float64(input.promptMaxChars))
	}
	// Выбранное число опор передаётся только при явном выборе: контекст «авто» не меняется.
	if input.keyframeCount > 0 {
		value.Set("keyframeCount", float64(input.keyframeCount))
	}
	// Кадры других планов передаются только описанию плана со связанными планами: контекст
	// остальных не меняется.
	if input.shotFrames != nil {
		value.Set("continuityFrames", input.shotFrames)
	}
	// Источники значений врезок передаются только описанию: по ним агент называет, где задано
	// противоречивое значение. Контекст остальных этапов не меняется.
	if input.stateSources != nil {
		value.Set("stateSources", input.stateSources)
	}
	// Опоры и материалы передаются только этапу prompt: контекст описания не меняется.
	if input.attachedFrames != nil {
		value.Set("attachedFrames", input.attachedFrames)
	}
	if input.materials != nil {
		value.Set("materials", input.materials)
	}
	// Герои с образами передаются только плану, где они есть: контекст остальных не меняется.
	if input.savedLooks != nil {
		value.Set("savedLooks", input.savedLooks)
	}
	// Способ по референсам и его картинки — только у такой попытки: контекст остальных не меняется.
	if input.referencesVideo != nil {
		value.Set("referencesVideo", input.referencesVideo)
	}
	if input.attachedReferences != nil {
		value.Set("attachedReferences", input.attachedReferences)
	}
	// Правка готового видео — только у такой попытки: контекст остальных не меняется.
	if input.editVideo != nil {
		value.Set("editVideo", input.editVideo)
	}
	return dynvalue.Stringify(value)
}

// stringsArray — список строк как массив dynvalue для сериализации входов промпта.
func stringsArray(items []string) *dynvalue.Array {
	values := make([]any, len(items))
	for index, item := range items {
		values[index] = item
	}
	return &dynvalue.Array{Items: values}
}
