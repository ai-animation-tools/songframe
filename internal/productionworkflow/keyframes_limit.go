package productionworkflow

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
)

// frameImageBudget — сколько референсов кадра frame помещается во вход генератора опор агента.
// Прежний вариант, утверждённые опоры и схема композиции обязательны. База состояния уже входит
// в утверждённые опоры. Референсы занимают остаток. limit 0 — предела нет, остаток не считается.
type frameImageBudget struct {
	limit       int
	previous    int
	approved    int
	composition int
}

// mandatory не включает референсы: их можно отбросить, остальные входы нужны целиком.
func (b frameImageBudget) mandatory() int {
	return b.previous + b.approved + b.composition
}

// frameImageLimitError блокирует только генерацию. Импорту этот предел не мешает,
// отключение схемы помогает лишь тогда, когда она одна заняла лишнее место.
type frameImageLimitError struct {
	frame, provider       string
	budget                frameImageBudget
	canDisableComposition bool
}

// Error использует тот же совет для карточки и отказа исполнителя.
func (e *frameImageLimitError) Error() string {
	return textImagesMandatoryOverLimit(e.frame, agents.Title(e.provider), e.budget, e.canDisableComposition)
}

// imageBudget считает обязательные картинки кадра frame по входу задания. Обязательных больше
// предела — ошибка до запуска агента: ни одним отброшенным референсом это не поправить.
func imageBudget(input mediaapi.ImagesInput, frame mediaapi.FramePrompt, provider string, withComposition bool) (frameImageBudget, error) {
	budget := frameImageBudget{limit: agents.Providers[provider].ImageGenerationInputLimit}
	for _, previous := range input.PreviousFrames {
		if previous.ID == frame.ID && frameID.MatchString(previous.ID) && mediafile.IsImage(previous.Path) {
			budget.previous++
		}
	}
	if input.ApprovedFrames != nil {
		budget.approved = len(*input.ApprovedFrames)
	}
	if withComposition {
		budget.composition = 1
	}
	if budget.limit > 0 && budget.mandatory() > budget.limit {
		return budget, &frameImageLimitError{
			frame: frame.ID, provider: provider, budget: budget,
			canDisableComposition: withComposition && budget.mandatory()-1 == budget.limit,
		}
	}
	return budget, nil
}

// referenceRoom — сколько разных референсов ещё помещается; без предела — сколько угодно.
func (b frameImageBudget) referenceRoom() int {
	if b.limit <= 0 {
		return -1
	}
	return b.limit - b.mandatory()
}

// keptReferences отбирает референсы кадра по порядку referencePaths: один файл считается один раз,
// лишние с конца отбрасываются. Второй результат — отброшенные пути в исходном написании.
func (b frameImageBudget) keptReferences(project string, paths []string) (kept map[string]bool, dropped []string) {
	room := b.referenceRoom()
	kept = map[string]bool{}
	for _, path := range paths {
		source := dynvalue.Resolve(project, path)
		switch {
		case kept[source]:
		case room < 0 || len(kept) < room:
			kept[source] = true
		default:
			dropped = append(dropped, path)
		}
	}
	return kept, dropped
}

// FrameReferences — ProductionFrameReferences: референсы следующей опоры (View.NextFrame), которые
// задание опор провайдера-агента не передаст генератору изображений из-за предела его входа.
// Считается по тому же входу, что и задание (agentFrameInput, imageBudget), до создания опоры: пока
// кандидат ждёт решения, это вход его пересоздания после замечания (с прежним вариантом).
type FrameReferences struct {
	// Frame — ID опоры.
	Frame string `json:"frame"`
	// Limit — сколько картинок принимает генератор агента; Mandatory — сколько из них занимают
	// обязательные картинки (прежний вариант, утверждённые опоры, схема композиции).
	Limit     int `json:"limit"`
	Mandatory int `json:"mandatory"`
	// Total — разных референсов опоры; войдут Total − len(Dropped).
	Total int `json:"total"`
	// Dropped — не вошедшие референсы в порядке referencePaths, каждый файл один раз.
	Dropped []FrameReference `json:"dropped"`
}

// FrameReference — референс опоры: Path — путь от проекта, как в referencePaths; Name — подпись для
// человека (имя сущности кастинга и файл, кадр другого плана или просто имя файла).
type FrameReference struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// frameReferences различает предупреждение о лишних референсах и причину отказа
// создать опору. Свой файл не использует ни промпт, ни входы генератора.
func frameReferences(c *Context, generation any, composition *CompositionView) (*FrameReferences, *string) {
	if len(c.OriginMissing) > 0 {
		return nil, optional(c.OriginMissing[0])
	}
	next := c.NextFrame()
	frame := framePrompt(c.promptForFrame(next))
	if dynvalue.Trim(frame.Prompt) == "" {
		return nil, optional(textFramePromptMissing(next))
	}
	id, _ := dynvalue.Get(dynvalue.Get(generation, "image"), "provider").(string)
	if !mediaproviders.Supports(id, mediaproviders.Image) {
		return nil, optional(textImageProviderRequired(providerTitles(mediaproviders.Image)))
	}
	info, _ := mediaproviders.Lookup(id)
	if info.Executor == "" {
		return nil, nil
	}
	approved, err := approvedFrames(c)
	if err != nil {
		return nil, optional(err.Error())
	}
	input := agentFrameInput(c, frame, approved)
	// Включённый снимок занимает место и до обновления. Обязательные картинки
	// могут превысить предел даже у опоры без единого референса.
	budget, err := imageBudget(input, frame, info.Executor, composition != nil && composition.Enabled)
	if err != nil {
		return nil, optional(err.Error())
	}
	if budget.limit <= 0 || len(frame.ReferencePaths) == 0 {
		return nil, nil
	}
	kept, dropped := budget.keptReferences(c.Project, frame.ReferencePaths)
	result := &FrameReferences{Frame: frame.ID, Limit: budget.limit, Mandatory: budget.mandatory(), Total: len(kept), Dropped: []FrameReference{}}
	seen := map[string]bool{}
	for _, reference := range dropped {
		source := dynvalue.Resolve(c.Project, reference)
		if seen[source] {
			continue
		}
		seen[source] = true
		result.Total++
		result.Dropped = append(result.Dropped, FrameReference{Path: reference, Name: referenceName(input.ReferenceEntities, reference)})
	}
	if len(result.Dropped) == 0 {
		return nil, nil
	}
	return result, nil
}

// referenceName — подпись референса reference для человека: кадр другого плана — его название,
// изображение сущности кастинга — «имя — файл», иначе имя файла.
func referenceName(entities map[string]mediaapi.ReferenceEntity, reference string) string {
	file := path.Base(filepath.ToSlash(reference))
	entity, known := entities[reference]
	if !known {
		entity, known = entities[path.Clean(filepath.ToSlash(reference))]
	}
	switch {
	case !known:
		return file
	case entity.Kind == shotFrameKind:
		return entity.Name
	case entity.Name != "":
		return entity.Name + " — " + file
	}
	return file
}

// textImagesMandatoryOverLimit оформляет состав и уже выбранные способы продолжить работу.
func textImagesMandatoryOverLimit(frame, agent string, budget frameImageBudget, canDisableComposition bool) string {
	var parts []string
	add := func(count int, title string) {
		if count > 0 {
			parts = append(parts, title+" — "+strconv.Itoa(count))
		}
	}
	// Каждый подходящий прежний файл указывается отдельно, как и во входе задания.
	for range budget.previous {
		add(1, "прежний вариант")
	}
	add(budget.approved, "утверждённые опоры")
	add(budget.composition, "схема композиции")
	advice := "Загрузите опору кнопкой «Свой файл»."
	if canDisableComposition {
		advice = "Отключите схему композиции или загрузите опору кнопкой «Свой файл»."
	}
	return "Для опоры " + frame + " нужно " + strconv.Itoa(budget.mandatory()) + " обязательных картинок (" + strings.Join(parts, ", ") +
		"), а генератор изображений " + agent + " принимает не больше " + strconv.Itoa(budget.limit) +
		". " + advice
}

// textImagesDroppedReferences — пометка задания опор: референсы кадра, не вошедшие в предел входа.
func textImagesDroppedReferences(frame string, limit int, dropped []string) string {
	names := make([]string, len(dropped))
	for index, path := range dropped {
		names[index] = filepath.Base(path)
	}
	return frame + ": без референсов из-за предела генератора в " + strconv.Itoa(limit) + " картинок — " + strings.Join(names, ", ")
}

// textImagesDroppedSuffix — хвост названия задания опор с пометками об отброшенных референсах.
func textImagesDroppedSuffix(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return " · " + strings.Join(notes, "; ")
}
