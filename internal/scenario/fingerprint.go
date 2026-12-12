package scenario

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"

	"songframe/internal/dynvalue"
)

// sortUTF16 сортирует ключи по кодовым единицам UTF-16 (dynvalue.LessUTF16).
func sortUTF16(keys []string) {
	sort.SliceStable(keys, func(i, j int) bool { return dynvalue.LessUTF16(keys[i], keys[j]) })
}

// SceneFingerprints — SHA-256 канонического JSON контекста плана — сам план, направление его
// части, общее визуальное направление и вычисленное состояние. Ключ — строковая запись id. Ошибка
// вычисления состояния делает весь реестр непригодным для сверки.
func SceneFingerprints(data any, initial *dynvalue.Object) (*dynvalue.Object, error) {
	return sceneFingerprints(data, initial, nil)
}

// SceneFingerprintInput описывает данные отпечатка и значения, доставшиеся плану от источника.
type SceneFingerprintInput struct {
	Payload       *dynvalue.Object
	InheritedFrom string
	inherited     ResolvedState
	sources       ResolvedState
}

// ChangedStateEntities возвращает коды сущностей, для которых поменялись значения или их источники
// хотя бы в одной фазе. Источники читает агент описания, хотя в сам отпечаток они не входят.
func (input SceneFingerprintInput) ChangedStateEntities(next SceneFingerprintInput) map[string]bool {
	if input.Payload == nil || next.Payload == nil {
		return nil
	}
	before, beforeOK := input.Payload.Value("state").(ResolvedState)
	after, afterOK := next.Payload.Value("state").(ResolvedState)
	if !beforeOK || !afterOK {
		return nil
	}
	changed := map[string]bool{}
	compare := func(before, after *dynvalue.Object) {
		for _, states := range []*dynvalue.Object{before, after} {
			for _, id := range states.Keys() {
				if dynvalue.Stringify(before.Value(id)) != dynvalue.Stringify(after.Value(id)) {
					changed[id] = true
				}
			}
		}
	}
	compare(before.Before, after.Before)
	compare(before.After, after.After)
	compare(input.sources.Before, next.sources.Before)
	compare(input.sources.After, next.sources.After)
	return changed
}

// InheritanceChanged проверяет значения источника, которые могли попасть в одну из кадровых фаз.
// Локальная запись или удаление свойства скрывает его входное значение в соответствующей фазе.
func (input SceneFingerprintInput) InheritanceChanged(next SceneFingerprintInput) bool {
	oldChanges := dynvalue.GetPath(input.Payload, "scene", "state_changes")
	newChanges := dynvalue.GetPath(next.Payload, "scene", "state_changes")
	changed := func(before, after *dynvalue.Object, left, right any, phase string) bool {
		for _, entity := range before.Keys() {
			attrs, _ := dynvalue.AsObject(before.Value(entity))
			for _, name := range attrs.Keys() {
				if dynvalue.StrictEqual(attrs.Value(name), dynvalue.GetPath(after, entity, name)) {
					continue
				}
				masked := func(changes any) bool {
					return dynvalue.GetPath(changes, "before", entity, name) != dynvalue.Undefined ||
						dynvalue.GetPath(changes, phase, entity, name) != dynvalue.Undefined
				}
				if !masked(left) || !masked(right) {
					return true
				}
			}
		}
		return false
	}
	return changed(input.inherited.Before, next.inherited.Before, oldChanges, newChanges, "before") ||
		changed(next.inherited.Before, input.inherited.Before, newChanges, oldChanges, "before") ||
		changed(input.inherited.After, next.inherited.After, oldChanges, newChanges, "after") ||
		changed(next.inherited.After, input.inherited.After, newChanges, oldChanges, "after")
}

// SceneFingerprintSnapshot даёт отпечатки и их причины из одного разбора реестра, в порядке планов.
type SceneFingerprintSnapshot struct {
	Fingerprints *dynvalue.Object
	Inputs       map[string]SceneFingerprintInput
}

// SnapshotSceneFingerprints вычисляет тот же канонический JSON, который хеширует SceneFingerprints.
// Пригодные к сравнению входы нужны диалогу последствий сохранения, в проект они не записываются.
func SnapshotSceneFingerprints(data any, initial *dynvalue.Object) (SceneFingerprintSnapshot, error) {
	inputs := make(map[string]SceneFingerprintInput)
	fingerprints, err := sceneFingerprints(data, initial, inputs)
	return SceneFingerprintSnapshot{Fingerprints: fingerprints, Inputs: inputs}, err
}

// sceneFingerprints сохраняет объяснимые входы только для оценки сохранения сценария.
func sceneFingerprints(data any, initial *dynvalue.Object, inputs map[string]SceneFingerprintInput) (*dynvalue.Object, error) {
	states, err := resolveTracked(data, initial)
	if err != nil {
		return nil, err
	}
	sequenceList := dynvalue.Coalesce(dynvalue.Get(data, "sequences"), &dynvalue.Array{})
	sequences, ok := dynvalue.AsArray(sequenceList)
	if !ok {
		return nil, &dynvalue.TypeError{Message: "data.sequences: ожидается список"}
	}
	directions := newOrderedMap[any]()
	for _, sequence := range sequences {
		id, err := dynvalue.Prop(sequence, "id")
		if err != nil {
			return nil, err
		}
		directions.set(id, dynvalue.Coalesce(dynvalue.Get(sequence, "direction"), ""))
	}
	scenes, err := dynvalue.Iterate(dynvalue.Get(data, "scenes"))
	if err != nil {
		return nil, err
	}
	visual := dynvalue.Coalesce(dynvalue.Get(data, "visual_direction"), "")
	fingerprints := dynvalue.NewObject()
	for _, scene := range scenes {
		id, err := dynvalue.Prop(scene, "id")
		if err != nil {
			return nil, err
		}
		direction, found := directions.get(dynvalue.Get(scene, "sequence"))
		if !found {
			direction = ""
		}
		context := dynvalue.NewObject()
		context.Set("scene", scene)
		context.Set("sequence_direction", dynvalue.Coalesce(direction, ""))
		context.Set("visual_direction", visual)
		key := dynvalue.ToString(id)
		input := SceneFingerprintInput{Payload: context}
		if value, ok := states.Get(key); ok {
			state := value.(resolved)
			context.Set("state", ResolvedState{Before: state.before.values, After: state.after.values})
			if inputs != nil {
				input.InheritedFrom = state.source
				input.sources = ResolvedState{Before: state.before.sources, After: state.after.sources}
				input.inherited = ResolvedState{Before: state.incoming.values, After: state.incoming.values}
				if dynvalue.StrictEqual(dynvalue.GetPath(scene, "state_from", "phase"), "same") {
					input.inherited = ResolvedState{Before: state.before.values, After: state.after.values}
				}
			}
		}
		digest := sha256.Sum256([]byte(CanonicalJSON(context)))
		fingerprints.Set(key, hex.EncodeToString(digest[:]))
		if inputs != nil {
			inputs[key] = input
		}
	}
	return fingerprints, nil
}
