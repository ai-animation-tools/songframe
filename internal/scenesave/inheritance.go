package scenesave

import (
	"strings"
	"unicode"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/schemes"
	"songframe/internal/viewframe"
)

// inheritanceKeep готовит правило для правки сценария. Перенос возможен, когда в плане
// изменилось только унаследованное состояние известных сущностей вне входов производства.
// Кадры по state_from берутся из принятого видео: при той же ссылке сохранение меняет
// состояние, но не байты кадров. Явное указание непрерывности оставляет предупреждение.
func inheritanceKeep(project string, before, after, castValue any) func(scenario.SceneFingerprintInput, scenario.SceneFingerprintInput) bool {
	entities, _ := dynvalue.AsArray(dynvalue.Get(castValue, "entities"))
	known := make(map[string]any, len(entities))
	for _, entity := range entities {
		if id, ok := dynvalue.Get(entity, "id").(string); ok {
			known[id] = entity
		}
	}
	schemeDocument, _, schemeErr := schemes.Read(project)
	return func(old, next scenario.SceneFingerprintInput) bool {
		if len(known) == 0 || old.Payload == nil || old.InheritedFrom != next.InheritedFrom ||
			fieldChanged(old.Payload, next.Payload, "scene") ||
			fieldChanged(old.Payload, next.Payload, "visual_direction") ||
			fieldChanged(old.Payload, next.Payload, "sequence_direction") ||
			fieldChanged(before, after, "fps") || fieldChanged(before, after, "audio") {
			return false
		}
		scene := next.Payload.Value("scene")
		if continuity := dynvalue.Get(scene, "continuity"); !dynvalue.IsNullish(continuity) && dynvalue.Trim(dynvalue.ToString(continuity)) != "" {
			return false
		}
		// Врезки и stateSources используют отбор PlanEntities. Точка съёмки и схема
		// могут назвать сущность, которой нет во врезках, но которую получит агент.
		scope := sceneEntities(scene)
		for id := range scenario.PlanEntities(scene, castValue) {
			scope[id] = true
		}
		if primary, ok := dynvalue.GetPath(scene, "card", "primary_reference").(string); ok {
			scope[primary] = true
		}
		if location, ok := dynvalue.GetPath(scene, "viewpoint", "location").(string); ok {
			if schemeErr != nil {
				return false
			}
			if scheme := viewframe.LocationScheme(schemeDocument, location); scheme != nil {
				for _, object := range scheme.Objects {
					scope[object.Entity] = true
				}
			}
		}
		for id := range scope {
			if fieldChanged(dynvalue.Get(before, "references"), dynvalue.Get(after, "references"), id) {
				return false
			}
		}
		changed := old.ChangedStateEntities(next)
		for id := range changed {
			entity, found := known[id]
			if !found || scope[id] || sceneNamesEntity(scene, entity, id) {
				return false
			}
		}
		return len(changed) > 0
	}
}

// sceneNamesEntity сохраняет предупреждение при прямом упоминании сущности в постановке.
// Сопоставляются целые слова имени или кода. Смысл текста по ним не выводится.
func sceneNamesEntity(scene, entity any, id string) bool {
	words := func(text string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_'
		}), " ")
	}
	for _, key := range []string{"action", "camera", "title"} {
		value, _ := dynvalue.Get(scene, key).(string)
		text := " " + words(value) + " "
		for _, label := range []any{id, dynvalue.Get(entity, "name"), dynvalue.Get(entity, "short_name")} {
			if name, ok := label.(string); ok {
				if mention := words(name); mention != "" && strings.Contains(text, " "+mention+" ") {
					return true
				}
			}
		}
	}
	return false
}
