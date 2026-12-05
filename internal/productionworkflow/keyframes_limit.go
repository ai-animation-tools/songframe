package productionworkflow

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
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
