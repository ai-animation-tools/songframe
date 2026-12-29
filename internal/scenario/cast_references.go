package scenario

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
)

// participants индексирует карточки для состава кадра, включая ещё не проиллюстрированные.
func participants(document any) *dynvalue.Object {
	result := dynvalue.NewObject()
	cards, _ := dynvalue.AsArray(dynvalue.Get(document, "entities"))
	for _, card := range cards {
		if id, ok := dynvalue.Get(card, "id").(string); ok && dynvalue.Get(card, "kind") != cast.WorldID {
			result.Set(id, card)
		}
	}
	return result
}

// CheckCastReferences защищает и используемые карточки, и уже выбранные
// для них изображения. Отсутствовавшие до правки связи не препятствуют ремонту.
func CheckCastReferences(registry, previousCast, nextCast any) error {
	before := participants(previousCast)
	next := participants(nextCast)
	files, _ := dynvalue.AsObject(dynvalue.Get(registry, "references"))
	if files != nil {
		for _, id := range files.Keys() {
			if !before.Has(id) {
				before.Set(id, files.Value(id))
			}
		}
	}
	after, err := cast.References(nextCast)
	if err != nil {
		return err
	}
	used := make(map[string][]string)
	removed := false
	scenes, _ := dynvalue.AsArray(dynvalue.Get(registry, "scenes"))
	for _, scene := range scenes {
		shot, ok := dynvalue.Get(scene, "id").(string)
		if !ok || shot == "" {
			continue
		}
		references := shotReferences(scene)
		if primary, ok := dynvalue.GetPath(scene, "card", "primary_reference").(string); ok {
			references = append(references, primary)
		}
		for _, ref := range references {
			lostCard := before.Has(ref) && !next.Has(ref)
			lostImage := files != nil && files.Has(ref) && !after.Has(ref)
			if (lostCard || lostImage) && !slices.Contains(used[ref], shot) {
				removed = removed || lostCard
				used[ref] = append(used[ref], shot)
			}
		}
	}
	if len(used) == 0 {
		return nil
	}
	message := "Кастинг не сохранён. Оставьте или выберите другое изображение для референсов, которые используются в планах."
	if removed {
		message = "Кастинг не сохранён. Прежде чем удалить карточку или изменить её код, уберите её из связанных планов или замените другой."
	}
	lines := []string{message}
	for _, id := range before.Keys() {
		if shots := used[id]; len(shots) > 0 {
			label := id
			if name, ok := dynvalue.Get(before.Value(id), "name").(string); ok && name != "" {
				label = fmt.Sprintf("«%s» (%s)", name, id)
			}
			lines = append(lines, fmt.Sprintf("%s. Планы %s.", label, strings.Join(shots, ", ")))
		}
	}
	return errors.New(strings.Join(lines, "\n"))
}
