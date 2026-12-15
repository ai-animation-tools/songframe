package scenario

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
)

// CheckCastReferences проверяет, не исчезнет ли при записи кастинга ключ сохранённой
// карты референсов, указанный в плане или его карточке. Уже отсутствующие ключи
// не мешают восстановлению карты или другой правке кастинга.
func CheckCastReferences(registry, nextCast any) error {
	before, ok := dynvalue.AsObject(dynvalue.Get(registry, "references"))
	if !ok || before.Len() == 0 {
		return nil
	}
	after, err := cast.References(nextCast)
	if err != nil {
		return err
	}
	used := make(map[string][]string)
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
			if before.Has(ref) && !after.Has(ref) && !slices.Contains(used[ref], shot) {
				used[ref] = append(used[ref], shot)
			}
		}
	}
	if len(used) == 0 {
		return nil
	}
	lines := []string{"Кастинг не сохранён. Оставьте или выберите другое изображение для референсов, которые используются в планах."}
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
