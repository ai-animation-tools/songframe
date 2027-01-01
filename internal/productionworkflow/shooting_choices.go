package productionworkflow

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
	"songframe/internal/providers"
)

const (
	shootingKeyframes = "keyframes"
	shootingReplace   = "replace"
	shootingMotion    = "motion"
)

// ShootingChoices — варианты съёмки новой попытки по каталогу выбранного подключения.
type ShootingChoices struct {
	Options []ShootingOption `json:"options"`
	Reason  string           `json:"reason"`
}

// ShootingOption — совместимость способа и модели до выбора файлов и утверждения промпта.
type ShootingOption struct {
	ID             string `json:"id"`
	Method         string `json:"method"`
	Model          string `json:"model"`
	KeyframeCounts []int  `json:"keyframeCounts,omitempty"`
	Condition      string `json:"condition"`
	Unavailable    string `json:"unavailable"`
}

// ShootingChoices читает постановку и объявления моделей. Материалы, попытка и агент здесь
// ещё не нужны: окончательные проверки пройдут при подготовке заказа.
func (w *Workflow) ShootingChoices(ctx context.Context, project, shot string) (ShootingChoices, error) {
	c, err := ReadContext(project, shot, "")
	if err != nil {
		return ShootingChoices{Options: []ShootingOption{}}, err
	}
	return w.shootingChoices(ctx, c)
}

func (w *Workflow) shootingChoices(ctx context.Context, c *Context) (ShootingChoices, error) {
	result := ShootingChoices{Options: []ShootingOption{}}
	switch {
	case c.DerivedFrom != "":
		result.Reason = derivedshot.Reason(c.DerivedFrom)
	case c.StaticShot:
		result.Reason = textStaticNoVideoStage
	case len(c.Problems) > 0:
		result.Reason = c.Problems[0]
	case c.SingleFrame:
		result.Reason = textManualKeyframeCount
	case c.Manual:
		result.Reason = textMethodProjectManual
	}
	if result.Reason != "" {
		return result, nil
	}
	media := w.attemptMedia(c)
	if media == nil {
		result.Reason = textChooseVideoProvider()
		return result, nil
	}
	caps := media.Capabilities(ctx, c.Project)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if !caps.Available {
		result.Reason = providers.TextCapabilitiesUnavailableWith(providers.Title(media.Paid.ID, media.Paid.ID), caps.Problems)
		return result, nil
	}
	_, looksSupported := media.SavedLooks()
	forecast := shootingForecast{context: c, paid: media.Paid, caps: caps, looksSupported: looksSupported}
	for _, mode := range forecast.methods() {
		result.Options = append(result.Options, forecast.options(mode)...)
	}
	return result, nil
}

type shootingMethod struct {
	name, command string
	models        []string
	unavailable   string
}

type shootingForecast struct {
	context        *Context
	paid           providers.Paid
	caps           mediaapi.Capabilities
	looksSupported bool
}

func (f shootingForecast) methods() []shootingMethod {
	rules := f.paid.Rules.Video
	modes := []shootingMethod{
		{name: shootingKeyframes, command: rules.Command, models: rules.Models},
		{name: methodReferences, unavailable: textReferencesUnavailable},
		{name: methodSheet, unavailable: "Съёмка по листу недоступна у провайдера видео проекта."},
		{name: shootingReplace, unavailable: textExternalReplaceUnavailable},
		{name: shootingMotion, unavailable: textExternalMotionUnavailable},
	}
	if f.context.Scene.Value("lipsync") == true {
		for i := 1; i < len(modes); i++ {
			modes[i].unavailable = "Этот способ недоступен для речевого плана."
		}
		return modes
	}
	if refs := rules.References; refs != nil {
		modes[1] = shootingMethod{name: methodReferences, command: refs.Command, models: refs.Models}
	}
	if sheet := rules.Sheet; sheet != nil {
		modes[2] = shootingMethod{name: methodSheet, command: rules.Command, models: sheet.Models}
	}
	if edit := rules.Edit; edit != nil {
		modes[3] = shootingMethod{name: shootingReplace, command: edit.Command, models: edit.Models}
	}
	if motion := rules.Motion; motion != nil {
		modes[4] = shootingMethod{name: shootingMotion, command: motion.Command, models: motion.Models}
	}
	return modes
}

func (f shootingForecast) options(mode shootingMethod) []ShootingOption {
	if mode.unavailable != "" {
		return []ShootingOption{{ID: mode.name + ":", Method: mode.name, Unavailable: mode.unavailable}}
	}
	var result []ShootingOption
	if mode.name == shootingKeyframes {
		models := slices.Clone(mode.models)
		if preferred, _ := f.context.Settings.Value("model").(string); dynvalue.Trim(preferred) != "" {
			models = append([]string{dynvalue.Trim(preferred)}, models...)
		}
		catalog := slices.DeleteFunc(slices.Clone(f.caps.Models), func(item mediaapi.Model) bool { return item.Command != mode.command })
		slices.SortStableFunc(catalog, func(a, b mediaapi.Model) int { return modelRank(models, a.ID) - modelRank(models, b.ID) })
		for _, item := range catalog {
			result = append(result, f.option(mode.name, item))
		}
	} else {
		for _, id := range mode.models {
			index := slices.IndexFunc(f.caps.Models, func(item mediaapi.Model) bool { return item.Command == mode.command && item.ID == id })
			if index < 0 {
				result = append(result, ShootingOption{ID: mode.name + ":" + id, Method: mode.name, Model: id, Unavailable: f.missingModel(mode.command)})
				continue
			}
			result = append(result, f.option(mode.name, f.caps.Models[index]))
		}
	}
	if len(result) == 0 {
		result = append(result, ShootingOption{ID: mode.name + ":", Method: mode.name, Unavailable: f.missingModel(mode.command)})
	}
	return result
}

func (f shootingForecast) missingModel(command string) string {
	for _, problem := range f.caps.Problems {
		if reason, found := strings.CutPrefix(problem, command+": "); found {
			return reason
		}
	}
	return "Модель для этого способа недоступна в каталоге текущего подключения."
}

func (f shootingForecast) option(method string, item mediaapi.Model) ShootingOption {
	result := ShootingOption{ID: method + ":" + item.ID, Method: method, Model: item.ID}
	required := dynvalue.NewObject()
	required.Set("resolution", f.context.Settings.Value("resolution"))
	options, _ := f.context.Settings.Value("options").(*dynvalue.Object)
	input := providers.PaidInput{
		Project: f.context.Project, Shot: f.context.Shot, Kind: mediaproviders.Video, Command: item.Command,
		RequiredParameters: required, ProjectOptions: options, Outputs: 1,
	}
	switch method {
	case shootingReplace:
		result.Condition, result.Unavailable = f.replace(item, input)
	case shootingMotion:
		result.Condition, result.Unavailable = f.motion(item, input)
	default:
		required.Set("aspect_ratio", f.context.Settings.Value("aspect_ratio"))
		result.Condition, result.Unavailable, result.KeyframeCounts = f.timed(method, item, input)
	}
	return result
}

func (f shootingForecast) timed(method string, item mediaapi.Model, input providers.PaidInput) (string, string, []int) {
	c, rules := f.context, f.paid.Rules.Video
	constraint := videoDurationConstraint(c)
	withSpeech := c.Scene.Value("lipsync") == true
	defaults, limit := rules.Defaults, mediaproviders.KeyframeLimit(f.paid.ID)
	switch method {
	case methodReferences:
		slots, _ := dynvalue.Parse(item.Slots)
		if object, ok := slots.(*dynvalue.Object); ok {
			limit = len(object.Keys())
		}
		defaults = rules.References.Defaults
	case methodSheet:
		constraint.ExtraSeconds, limit = 1, 1
		// В videoParameters наличие листа определяет явную передачу пропорций.
		input.Sheet = dynvalue.NewObject()
	}
	seconds, ok := providers.VideoDuration(item, *constraint)
	if !ok {
		return "", fmt.Sprintf("Для окна %s с модель не объявляет длительность по правилу проекта.", dynvalue.NumberToString(c.Window)), nil
	}
	input.DurationConstraint = constraint
	var allowed []int
	var failure string
	for count := 1; count <= limit; count++ {
		input.Inputs = plannedVisualInputs(rules, method, count)
		if withSpeech {
			if rules.SpeechSlot == "" {
				return "", textSpeechInputRequired, nil
			}
			input.Inputs = append(input.Inputs, plannedInput(rules.SpeechSlot, roleSpeech))
		}
		if problem := f.timedProblem(item, input, defaults, seconds); problem == "" {
			allowed = append(allowed, count)
		} else if failure == "" {
			failure = problem
		}
	}
	if len(allowed) == 0 {
		if failure == "" {
			failure = "Модель не объявляет нужные входы."
		}
		return "", failure, nil
	}
	var counts []int
	material := "Число опор " + shootingCounts(allowed) + "."
	switch method {
	case shootingKeyframes:
		counts = allowed
	case methodSheet:
		material = "Один лист в первом кадре."
	case methodReferences:
		material = "Нужна картинка места. Число отдельных изображений " + shootingCounts(allowed) + "."
	}
	condition := material + " Заказ на " + dynvalue.NumberToString(seconds) + " с."
	if withSpeech {
		return condition + " Нужен WAV с речью.", "", counts
	}
	if frame := f.paid.Rules.FrameDefined; method == shootingKeyframes && frame != nil && slices.Contains(frame.Parameters, "aspect_ratio") {
		condition += " Пропорции первого кадра должны совпадать с проектом."
	}
	return condition + f.looksCondition(item), "", counts
}

func videoDurationConstraint(c *Context) *providers.DurationConstraint {
	constraint := &providers.DurationConstraint{WindowSeconds: c.Window, Rule: dynvalue.ToString(c.DurationRule)}
	if provider, ok := videoProvider(c.Settings); ok && c.Scene.Value("lipsync") == true && provider.LipSync != nil {
		minimum := provider.LipSync.Min
		constraint.MinSeconds = &minimum
	}
	return constraint
}

func plannedInput(slot, role string) providers.PaidInputItem {
	return providers.PaidInputItem{Flag: "input", Slot: slot, Role: role}
}

func plannedVisualInputs(rules *mediaapi.VideoRules, method string, count int) []providers.PaidInputItem {
	inputs := make([]providers.PaidInputItem, 0, count)
	if method == methodReferences {
		for index := range count {
			inputs = append(inputs, plannedInput(rules.References.ImageSlot(index), ""))
		}
		return inputs
	}
	for index, slot := range rules.FrameSlots(count) {
		role := roleMiddleFrame
		switch {
		case method == methodSheet:
			role = "Лист"
		case index == 0:
			role = roleFirstFrame
		case index == count-1:
			role = roleLastFrame
		}
		inputs = append(inputs, plannedInput(slot, role))
	}
	return inputs
}

func shootingCounts(counts []int) string {
	first, last := counts[0], counts[len(counts)-1]
	switch {
	case first == last:
		return strconv.Itoa(first)
	case len(counts) == last-first+1:
		return fmt.Sprintf("%d–%d", first, last)
	default:
		values := make([]string, len(counts))
		for index, count := range counts {
			values[index] = strconv.Itoa(count)
		}
		return strings.Join(values, ", ")
	}
}

func (f shootingForecast) timedProblem(item mediaapi.Model, input providers.PaidInput, defaults []mediaapi.ParameterDefault, seconds float64) string {
	parameters := func(item mediaapi.Model) *dynvalue.Object {
		return videoParameters(f.paid.Rules, defaults, item, f.context.Settings, seconds, input)
	}
	if err := providers.PaidModelForecast(f.paid, input, f.caps, item, parameters); err != nil {
		return modelProblem(err, input.Inputs)
	}
	return ""
}

func (f shootingForecast) looksCondition(item mediaapi.Model) string {
	if limit := looksLimit(item.Appearance, f.looksSupported); limit > 0 {
		return fmt.Sprintf(" До %d сохранённых образов. Совместимость зависит от выбранных материалов.", limit)
	}
	return " Облик задают изображения и текст."
}

func (f shootingForecast) replace(item mediaapi.Model, input providers.PaidInput) (string, string) {
	edit := f.paid.Rules.Video.Edit
	input.Inputs = []providers.PaidInputItem{plannedInput(edit.VideoSlot, ""), plannedInput(edit.ImageSlot(0), "")}
	if reason := guideWindowProblem(f.context.Window, edit.MinSeconds, edit.MaxSeconds); reason != "" {
		return "", reason
	}
	if problem := f.timedProblem(item, input, edit.Defaults, guideDuration(f.context.Window)); problem != "" {
		return "", problem
	}
	condition := fmt.Sprintf("Участок внешнего видео длиной с план (%s с) и одно изображение героя.", dynvalue.NumberToString(math.Round(f.context.Window*1000)/1000))
	if edit.SDROnly {
		condition += " Видео в SDR."
	}
	if edit.MinFPS > 0 && edit.MaxFPS > 0 {
		condition += fmt.Sprintf(" Частота кадров %s–%s кадр/с.", dynvalue.NumberToString(edit.MinFPS), dynvalue.NumberToString(edit.MaxFPS))
	}
	if edit.MaxBytes > 0 {
		condition += " Размер участка до " + dynvalue.NumberToString(float64(edit.MaxBytes)/1e6) + " МБ."
	}
	return condition, ""
}

func (f shootingForecast) motion(item mediaapi.Model, input providers.PaidInput) (string, string) {
	motion := f.paid.Rules.Video.Motion
	input.Inputs = []providers.PaidInputItem{plannedInput(motion.ImageSlot, ""), plannedInput(motion.VideoSlot, "")}
	var orientations []string
	var failure string
	for _, direction := range []struct {
		value, name string
		maximum     float64
	}{
		{motion.VideoDirection, "видео", motion.MaxSeconds},
		{motion.ImageDirection, "изображению", motion.ImageDirectionMaxSeconds},
	} {
		if reason := guideWindowProblem(f.context.Window, motion.MinSeconds, direction.maximum); reason != "" {
			if failure == "" {
				failure = reason
			}
			continue
		}
		parameters := func(model mediaapi.Model) *dynvalue.Object {
			return motionRequestParameters(f.paid.Rules, model, f.context.Settings, input, direction.value)
		}
		if err := providers.PaidModelForecast(f.paid, input, f.caps, item, parameters); err == nil {
			orientations = append(orientations, fmt.Sprintf("По %s %s–%s с.", direction.name, dynvalue.NumberToString(motion.MinSeconds), dynvalue.NumberToString(direction.maximum)))
		} else if failure == "" {
			failure = modelProblem(err, input.Inputs)
		}
	}
	if len(orientations) == 0 {
		return "", failure
	}
	condition := "Одно изображение героя и участок видео. " + strings.Join(orientations, " ")
	if motion.SDROnly {
		condition += " Видео в SDR."
	}
	if motion.MinShortEdge > 0 && motion.MaxLongEdge > 0 {
		condition += fmt.Sprintf(" Короткая сторона от %d пикселей, длинная до %d пикселей.", motion.MinShortEdge, motion.MaxLongEdge)
	}
	return condition, ""
}

// motionRequestParameters — общие параметры прогноза и запроса. Для направления требуется явное
// значение: если модель не объявила параметр, штатная проверка отклонит её.
func motionRequestParameters(rules mediaapi.RequestRules, model mediaapi.Model, settings *dynvalue.Object, input providers.PaidInput, direction string) *dynvalue.Object {
	mode := rules.Video.Motion
	settings = settings.Clone()
	settings.Delete("aspect_ratio")
	parameters := videoParameters(rules, mode.Defaults, model, settings, dynvalue.Undefined, input)
	name := providers.ArgumentName(modelArguments(model), mode.DirectionParameter)
	if name == "" {
		name = mode.DirectionParameter
	}
	parameters.Set(name, direction)
	return parameters
}
