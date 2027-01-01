package kling

import (
	"fmt"
	"strings"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolregex"
	"songframe/internal/toolrt"
)

const motionCommand = "motion_control"

// KindCommands — команды генерации по видам медиа (порядок — порядок каталога возможностей).
var KindCommands = map[string][]string{
	"image": {"text_to_image", "image_to_image"},
	"video": {"text_to_video", "image_to_video", "omni_ref_video", motionCommand},
}

// commands — COMMANDS: все команды.
var commands = map[string]bool{}

func init() {
	for _, items := range KindCommands {
		for _, command := range items {
			commands[command] = true
		}
	}
}

// reserved — RESERVED: флаги входов и служебные имена, недопустимые среди parameters.
var reserved = map[string]bool{
	"source_work": true, "input": true, "image": true, "tailImage": true, "audio": true, "video": true,
	"model": true, "prompt": true, "rationale": true, "taskTraceId": true, "poll": true,
	"base-url": true, "credentials": true, "token": true,
}

// secretWords — подстроки имён, похожих на авторизацию.
var secretWords = []string{"token", "credential", "password", "base_url"}

// explicitResolutionModels — у v4_0 разрешение по умолчанию 720p, что ниже настроек проекта:
// требуется явное значение.
var explicitResolutionModels = map[string]bool{"kling-video-v4_0": true}

// PromptWarningChars — предел видеопромпта Kling в приложении. Документация API Kling 3.0
// называет 3072 символа максимумом (2500 — рекомендацией), а MCP-сервер предел не объявляет; запас
// до 3072 оставлен, пока поведение сервера на длинных промптах не проверено. Приложение не
// утверждает видеопромпт длиннее предела (mediaadapters.PromptLimit), подготовка запроса лишь
// предупреждает (ValidatePrompt).
const PromptWarningChars = 3000

var (
	identifierPattern = toolregex.MustCompile(`[A-Za-z0-9_.-]+`, 0)
	parameterPattern  = toolregex.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`, 0)
	slotPattern       = toolregex.MustCompile(`[A-Za-z][A-Za-z0-9_]*`, 0)
)

// fullMatch — совпадение pattern со всей строкой value; не строка — TypeError.
func fullMatch(pattern *toolregex.Regexp, value any) (bool, error) {
	text, ok := value.(string)
	if !ok {
		return false, toolrt.Raise(toolrt.TypeError, "ожидается строка, получено: %s", toolrt.TypeName(value))
	}
	_, matched := pattern.FullMatch(text)
	return matched, nil
}

// valueError — ValueError с данным текстом.
func valueError(message string) error { return toolrt.New(toolrt.ValueError, message) }

// FrozenFields сохраняет в запросе намерение получить видео без логотипа.
// Наличие такой версии определяет ответ сервиса.
func (a *Adapter) FrozenFields() *toolrt.Dict {
	fields := toolrt.NewDict()
	fields.Set("video_without_watermark", true)
	return fields
}

// TaskTraceID — true: общий код сохраняет в attempt.json UUID v7 попытки, и он уходит с
// каждым вызовом попытки как taskTraceId.
func (a *Adapter) TaskTraceID() bool { return true }

// ValidateSpec — ограничения Kling поверх общей формы спецификации,
// проверенной request_snapshot. Нарушение — ValueError с текстом для пользователя; данные
// неожиданной формы дают TypeError/KeyError/AttributeError модели toolrt.
func (a *Adapter) ValidateSpec(spec *toolrt.Dict) error {
	command := spec.Value("command")
	if _, err := toolrt.HashKey(command); err != nil {
		return err
	}
	name, ok := command.(string)
	if !ok || !commands[name] {
		return valueError(textUnknownCommand)
	}
	model, _ := toolrt.DictGet(spec, "model", "")
	if matched, err := fullMatch(identifierPattern, model); err != nil {
		return err
	} else if !matched {
		return valueError(textModelRequired)
	}
	expected := "video"
	if strings.HasSuffix(name, "_image") {
		expected = "image"
	}
	kind, err := toolrt.GetItem(spec, "kind")
	if err != nil {
		return err
	}
	if !toolrt.Equal(expected, kind) {
		return valueError(textKindMismatch)
	}
	if spec.Has("model_selection") {
		preferred, err := toolrt.GetItem(spec.Value("model_selection"), "preferredModel")
		if err != nil {
			return err
		}
		if preferred != nil {
			if matched, err := fullMatch(identifierPattern, preferred); err != nil {
				return err
			} else if !matched {
				return valueError(textPreferredModelInvalid)
			}
		}
	}
	parameters, _ := toolrt.DictGet(spec, "parameters", toolrt.NewDict())
	names, err := toolrt.Iter(parameters)
	if err != nil {
		return err
	}
	for _, item := range names {
		matched, err := fullMatch(parameterPattern, item)
		if err != nil {
			return err
		}
		bad := !matched
		if !bad {
			text := item.(string)
			bad = reserved[text]
			for _, word := range secretWords {
				bad = bad || strings.Contains(strings.ToLower(text), word)
			}
		}
		if bad {
			return valueError(textReservedParameter)
		}
	}
	if toolrt.Equal(kind, "video") {
		modelName, _ := model.(string)
		requiresMultiShot := usesMultiShot(name, modelName)
		hasMultiShot, err := toolrt.Contains(parameters, "prefer_multi_shots")
		if err != nil && requiresMultiShot {
			return err
		}
		if requiresMultiShot && !hasMultiShot {
			return valueError(textMultiShotsRequired)
		}
		hasResolution, err := toolrt.Contains(parameters, "resolution")
		if err != nil && explicitResolutionModels[modelName] {
			return err
		}
		if explicitResolutionModels[modelName] && !hasResolution {
			return valueError(textResolutionRequired)
		}
	}
	count, _ := toolrt.DictGet(spec, "outputs", toolrt.NewInt(1))
	inRange, err := toolrt.LessEqual(toolrt.NewInt(1), count)
	if err != nil {
		return err
	}
	if inRange {
		if inRange, err = toolrt.LessEqual(count, toolrt.NewInt(9)); err != nil {
			return err
		}
	}
	if !inRange {
		return valueError(textOutputCountInvalid)
	}
	hasCount, err := toolrt.Contains(parameters, "imageCount")
	if err != nil {
		return err
	}
	if hasCount {
		value, err := toolrt.GetItem(parameters, "imageCount")
		if err != nil {
			return err
		}
		if toolrt.Str(value) != toolrt.Str(count) {
			return valueError(textImageCountMismatch)
		}
	}
	if !strings.HasPrefix(name, "text_to_") && !toolrt.Truthy(spec.Value("inputs")) {
		return valueError(textInputsRequired)
	}
	inputs, _ := toolrt.DictGet(spec, "inputs", []any{})
	items, err := toolrt.Iter(inputs)
	if err != nil {
		return err
	}
	slots := map[string]bool{}
	for _, item := range items {
		// Сервер принимает только именованные входы; короткие флаги приложение раскрывает в слоты
		// до SHA.
		flag, err := toolrt.DictGet(item, "flag", nil)
		if err != nil {
			return err
		}
		bad := !toolrt.Equal(flag, "input")
		if !bad {
			slot, _ := toolrt.DictGet(item, "slot", "")
			matched, err := fullMatch(slotPattern, slot)
			if err != nil {
				return err
			}
			bad = !matched
		}
		if bad {
			return valueError(textNamedSlotRequired)
		}
		slot := item.(*toolrt.Dict).Value("slot").(string)
		if slots[slot] {
			return valueError(textDuplicateSlot)
		}
		slots[slot] = true
		// Загрузка отправляет исходную копию без перекодирования. Проверяем тем же списком до согласия.
		if path, ok := item.(*toolrt.Dict).Value("path").(string); ok && path != "" {
			if _, err := mcp.UploadType(path); err != nil {
				return err
			}
		}
	}
	if spec.Has("sheet") && (name != "image_to_video" || model != previewModel || len(items) != 1 || !slots["first_image"]) {
		return valueError("Для съёмки по листу нужна Kling 4.5 Preview и один лист в первом кадре.")
	}
	return nil
}

// ValidatePrompt — промпт уходит отдельным аргументом prompt без
// изменений; длиннее PromptWarningChars символов — только предупреждение.
func (a *Adapter) ValidatePrompt(prompt string) []string {
	length := toolrt.Len(prompt)
	if length > PromptWarningChars {
		return []string{fmt.Sprintf(textPromptLength, PromptWarningChars, length)}
	}
	return []string{}
}

const (
	textUnknownCommand        = "Неизвестная команда генерации."
	textModelRequired         = "Не указан точный идентификатор модели."
	textKindMismatch          = "Вид результата не соответствует команде."
	textPreferredModelInvalid = "preferredModel должен быть точным идентификатором модели или null."
	textReservedParameter     = "Недопустимый параметр команды; файлы передаются через inputs."
	textMultiShotsRequired    = "Для этой модели укажите prefer_multi_shots явно: для единого плана — false."
	textResolutionRequired    = "Для этой модели укажите resolution явно: по умолчанию сервис даёт 720p."
	textOutputCountInvalid    = "Неверное число результатов."
	textImageCountMismatch    = "outputs и imageCount должны совпадать."
	textInputsRequired        = "Для этой команды нет входов."
	textNamedSlotRequired     = "Вход должен быть именованным слотом: flag=input и slot из объявления модели."
	textDuplicateSlot         = "Один входной слот указан дважды."
	textPromptLength          = "Промпт длиннее %v символов (%v): сервис может обрезать или ослабить хвост текста."
)
