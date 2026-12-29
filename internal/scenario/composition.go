package scenario

import "songframe/internal/dynvalue"

// CastComposition отделяет утверждённые роли, описания и состояния от выбора
// файлов. Для предложений и проверки материалов нужен полный снимок.
func CastComposition(cards any) any {
	if dynvalue.IsNullish(cards) {
		return nil
	}
	result := dynvalue.DeepClone(cards)
	entities, _ := dynvalue.AsArray(dynvalue.Get(result, "entities"))
	for _, entity := range entities {
		entity.(*dynvalue.Object).Delete("images")
	}
	return result
}

// StorySources оставляет содержательные источники постановки. Описание
// привязанного референса уже учтено в карточке соответствующей сущности.
func StorySources(manifest *dynvalue.Object) *dynvalue.Object {
	result := dynvalue.NewObject()
	if manifest != nil {
		for _, key := range []string{"track", "lyrics", "idea"} {
			result.Set(key, manifest.Value(key))
		}
	}
	return result
}
