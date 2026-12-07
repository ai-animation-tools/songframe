package productionworkflow

import (
	"errors"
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
// Обязательные картинки — прежний вариант этого кадра, утверждённые опоры, база и схема композиции:
// они всегда идут в задание. Референсы занимают остаток. limit 0 — предела нет, остаток не считается.
type frameImageBudget struct {
	limit     int
	mandatory int
	// parts — состав обязательных картинок для текста ошибки.
	parts []string
}

// imageBudget считает обязательные картинки кадра frame по входу задания. Обязательных больше
// предела — ошибка до запуска агента: ни одним отброшенным референсом это не поправить.
func imageBudget(input mediaapi.ImagesInput, frame mediaapi.FramePrompt, provider string) (frameImageBudget, error) {
	budget := frameImageBudget{limit: agents.Providers[provider].ImageGenerationInputLimit}
	add := func(count int, title string) {
		if count > 0 {
			budget.mandatory += count
			budget.parts = append(budget.parts, title+" — "+strconv.Itoa(count))
		}
	}
	for _, previous := range input.PreviousFrames {
		if previous.ID == frame.ID && frameID.MatchString(previous.ID) && mediafile.IsImage(previous.Path) {
			add(1, "прежний вариант")
		}
	}
	if input.ApprovedFrames != nil {
		add(len(*input.ApprovedFrames), "утверждённые опоры")
	}
	if base := input.StateBase; base != nil && frameID.MatchString(base.ID) && mediafile.IsImage(base.Path) {
		add(1, "базовая опора")
	}
	if snapshot := input.Composition; snapshot != nil && frameID.MatchString(snapshot.ID) && mediafile.IsImage(snapshot.Path) {
		add(1, "схема композиции")
	}
	if budget.limit > 0 && budget.mandatory > budget.limit {
		return budget, errors.New(textImagesMandatoryOverLimit(frame.ID, budget.mandatory, budget.limit, agents.Title(provider), budget.parts))
	}
	return budget, nil
}

// referenceRoom — сколько разных референсов ещё помещается; без предела — сколько угодно.
func (b frameImageBudget) referenceRoom() int {
	if b.limit <= 0 {
		return -1
	}
	return b.limit - b.mandatory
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
	// обязательные картинки (прежний вариант, утверждённые опоры, база, схема композиции).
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

// frameReferences — FrameReferences следующей опоры пакета контекста c; nil — провайдер изображений
// проекта не агент, у генератора нет предела, опоры создавать нечем или все референсы входят.
// Обязательных картинок больше предела — тоже nil: задание откажет до запуска со своей причиной.
// Включённая, но устаревшая схема композиции считается: интерфейс снимет её перед созданием.
func frameReferences(c *Context, generation any, composition *CompositionView) *FrameReferences {
	id, _ := mediaproviders.Normalize(dynvalue.Get(dynvalue.Get(generation, "image"), "provider"))
	info, ok := mediaproviders.Lookup(id)
	if !ok || info.Executor == "" || c.PackageDir == "" || c.FramePrompts == nil {
		return nil
	}
	next := c.NextFrame()
	var prompt any
	for _, item := range c.FramePrompts.Items {
		if dynvalue.Get(item, "id") == next {
			prompt = item
		}
	}
	frame := framePrompt(prompt)
	if prompt == nil || dynvalue.Trim(frame.Prompt) == "" || len(frame.ReferencePaths) == 0 {
		return nil
	}
	approved, err := approvedFrames(c)
	if err != nil {
		return nil
	}
	input := agentFrameInput(c, frame, approved)
	budget, err := imageBudget(input, frame, info.Executor)
	if err != nil || budget.limit <= 0 {
		return nil
	}
	if _, enabled, stale := compositionFor(composition, frame.Role); enabled || stale != nil {
		budget.mandatory++
	}
	if budget.mandatory > budget.limit {
		return nil
	}
	kept, dropped := budget.keptReferences(c.Project, frame.ReferencePaths)
	result := &FrameReferences{Frame: frame.ID, Limit: budget.limit, Mandatory: budget.mandatory, Total: len(kept), Dropped: []FrameReference{}}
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
		return nil
	}
	return result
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

func textImagesMandatoryOverLimit(frame string, count, limit int, agent string, parts []string) string {
	return "Для опоры " + frame + " нужно " + strconv.Itoa(count) + " обязательных картинок (" + strings.Join(parts, ", ") +
		"), а генератор изображений " + agent + " принимает не больше " + strconv.Itoa(limit) +
		". Уменьшите число утверждённых опор попытки или отключите схему композиции и создайте опору заново."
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
