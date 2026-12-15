package sceneregistry

import (
	"crypto/sha256"
	"encoding/hex"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/toolrt"
)

// Сообщения проверок и их параметры используются также в эталонах инструментов.
const (
	textDelta         = "%s: изменения состояния должны быть объектом."
	textEntity        = "%s: неверный объект состояния."
	textProperty      = "%s: неверное свойство состояния."
	textCycle         = "Цикл state_from: %s"
	textUnknownSource = "%s: неизвестный источник state_from."
	textStateFields   = "%s: нужны state_from и state_changes."
	textStateLink     = "%s: неверная ссылка state_from."
	textStatePhase    = "%s: неверный источник или фаза state_from."
	textChangeKeys    = "%s: state_changes допускает только before и after."
	textSameChanges   = "%s: повтор same не допускает своих state_changes."
)

// apply — изменения состояния delta поверх state (копия): null удаляет факт, который больше не
// установлен (а не делает героя «чистым»), строка задаёт значение; сущность без фактов исчезает.
func apply(state any, delta any, sid any) (*toolrt.Dict, error) {
	result := toolrt.DeepCopy(state).(*toolrt.Dict)
	changes, ok := delta.(*toolrt.Dict)
	if !ok {
		return nil, valueError(textDelta, toolrt.Str(sid))
	}
	for _, entity := range changes.Keys() {
		attributes, ok := changes.Value(entity).(*toolrt.Dict)
		if !slug.MatchString(entity) || !ok {
			return nil, valueError(textEntity, toolrt.Str(sid))
		}
		for _, key := range attributes.Keys() {
			value := attributes.Value(key)
			text, isString := value.(string)
			if !slug.MatchString(key) || value != nil && (!isString || toolrt.Strip(text) == "") {
				return nil, valueError(textProperty, toolrt.Str(sid))
			}
			if value == nil {
				if facts, ok := result.Value(entity).(*toolrt.Dict); ok {
					facts.Delete(key)
				}
			} else {
				facts, ok := result.Value(entity).(*toolrt.Dict)
				if !ok {
					facts = toolrt.NewDict()
					result.Set(entity, facts)
				}
				facts.Set(key, value)
			}
		}
		if facts, ok := result.Get(entity); ok && !toolrt.Truthy(facts) {
			result.Delete(entity)
		}
	}
	return result, nil
}

// resolver — состояние обхода ResolveStates: разрешённые планы и текущая цепочка state_from.
type resolver struct {
	base     *toolrt.Dict
	scenes   *keyed
	resolved *keyed
	visiting []any
}

// phases — допустимые фазы ссылки state_from.
var phases = []any{"before", "after", "same"}

// visit — состояние {before, after} плана sid с разворачиванием источника (рекурсивно, включая
// будущие планы вступления); цикл, неизвестный источник и неверная форма — ValueError.
func (r *resolver) visit(sid any) (*toolrt.Dict, error) {
	if value, ok, err := r.resolved.get(sid); err != nil || ok {
		if err != nil {
			return nil, err
		}
		return value.(*toolrt.Dict), nil
	}
	for _, item := range r.visiting {
		if toolrt.Equal(item, sid) {
			return nil, valueError(textCycle, joinShots(append(append([]any{}, r.visiting...), sid)))
		}
	}
	found, ok, err := r.scenes.get(sid)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, valueError(textUnknownSource, toolrt.Str(sid))
	}
	r.visiting = append(r.visiting, sid)
	scene, isDict := found.(*toolrt.Dict)
	if !isDict {
		return nil, toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(found))
	}
	if !scene.Has("state_from") || !scene.Has("state_changes") {
		return nil, valueError(textStateFields, toolrt.Str(sid))
	}
	source := scene.Value("state_from")
	var phase any = "after"
	if link, ok := source.(*toolrt.Dict); ok {
		if link.Len() != 2 || !link.Has("scene") || !link.Has("phase") {
			return nil, valueError(textStateLink, toolrt.Str(sid))
		}
		source, phase = link.Value("scene"), link.Value("phase")
	}
	_, sourceIsString := source.(string)
	knownPhase := false
	for _, item := range phases {
		knownPhase = knownPhase || toolrt.Equal(phase, item)
	}
	if source != nil && !sourceIsString || !knownPhase || source == nil && !toolrt.Equal(phase, "after") {
		return nil, valueError(textStatePhase, toolrt.Str(sid))
	}
	changeValue, _ := toolrt.DictGet(scene, "state_changes", toolrt.NewDict())
	changes, ok := changeValue.(*toolrt.Dict)
	if ok {
		for _, key := range changes.Keys() {
			if key != "before" && key != "after" {
				ok = false
			}
		}
	}
	if !ok {
		return nil, valueError(textChangeKeys, toolrt.Str(sid))
	}
	var incoming *toolrt.Dict
	if source != nil {
		if incoming, err = r.visit(source); err != nil {
			return nil, err
		}
	} else {
		incoming = toolrt.NewDict()
		incoming.Set("before", toolrt.DeepCopy(r.base))
		incoming.Set("after", toolrt.DeepCopy(r.base))
	}
	var value *toolrt.Dict
	if toolrt.Equal(phase, "same") {
		// Повтор во вступлении использует обе границы исходного события, не копируя его изменения
		// и не создавая второго события в сюжете.
		if changes.Len() > 0 {
			return nil, valueError(textSameChanges, toolrt.Str(sid))
		}
		value = toolrt.DeepCopy(incoming).(*toolrt.Dict)
	} else {
		beforeDelta, _ := toolrt.DictGet(changes, "before", toolrt.NewDict())
		before, err := apply(incoming.Value(phase.(string)), beforeDelta, sid)
		if err != nil {
			return nil, err
		}
		afterDelta, _ := toolrt.DictGet(changes, "after", toolrt.NewDict())
		after, err := apply(before, afterDelta, sid)
		if err != nil {
			return nil, err
		}
		value = toolrt.NewDict()
		value.Set("before", before)
		value.Set("after", after)
	}
	r.visiting = r.visiting[:len(r.visiting)-1]
	if err := r.resolved.set(sid, value); err != nil {
		return nil, err
	}
	return value, nil
}

// ResolveStates — сводка {before, after} каждого плана по
// сюжетным зависимостям state_from/state_changes, ключ — код плана. initial — состояние сущностей
// до первого события (начальное состояние кастинга, nil — пустое): источник `state_from: null`
// стартует с него. Каждый план обязан иметь state_from и state_changes. Реестр не меняется;
// data — значение toolrt (не-объект и отсутствие scenes дают исключения).
func ResolveStates(data any, initial *toolrt.Dict) (*toolrt.Dict, error) {
	if initial == nil {
		initial = toolrt.NewDict()
	}
	r := &resolver{base: toolrt.DeepCopy(initial).(*toolrt.Dict), scenes: newKeyed(), resolved: newKeyed()}
	list, err := toolrt.Item(data, "scenes")
	if err != nil {
		return nil, err
	}
	scenes, err := toolrt.Iter(list)
	if err != nil {
		return nil, err
	}
	for _, scene := range scenes {
		id, err := toolrt.GetItem(scene, "id")
		if err != nil {
			return nil, err
		}
		if err := r.scenes.set(id, scene); err != nil {
			return nil, err
		}
	}
	for _, sid := range r.scenes.order {
		if _, err := r.visit(sid); err != nil {
			return nil, err
		}
	}
	// Порядок результата — порядок завершения обхода: план, от которого
	// зависит более ранний (вступление по будущему плану), оказывается раньше него.
	result := toolrt.NewDict()
	for index, sid := range r.resolved.order {
		result.Set(toolrt.Str(sid), r.resolved.values[index])
	}
	return result, nil
}

// SceneState — независимая копия сводки до/после плана без
// записи в реестр; реестр предварительно проверяется Validate.
func SceneState(data any, sid string, initial *toolrt.Dict) (*toolrt.Dict, error) {
	document, err := Validate(data, initial)
	if err != nil {
		return nil, err
	}
	states, err := ResolveStates(document, initial)
	if err != nil {
		return nil, err
	}
	state, ok := states.Get(sid)
	if !ok {
		return nil, valueError("%s: плана нет в сценарии.", sid)
	}
	return toolrt.DeepCopy(state).(*toolrt.Dict), nil
}

// fingerprint — SHA-256 канонического JSON контекста плана: план, направление части, общее
// визуальное направление и вычисленное состояние. Канонический текст печатает scenario.CanonicalJSON,
// как и отпечатки страниц приложения (scenario.SceneFingerprints): отпечаток, записанный
// инструментом в пакет и статус принятия, сверяется с отпечатком страниц, поэтому одна и та же
// постановка обязана давать один SHA. Контекст переводится в модель dynvalue через JSON-текст:
// числа читаются как числа JSON, и 3.0 совпадает с 3, ключи упорядочены по кодовым единицам UTF-16.
func fingerprint(scene, direction, visual, state any) (string, error) {
	context := toolrt.NewDict()
	context.Set("scene", scene)
	context.Set("sequence_direction", direction)
	context.Set("visual_direction", visual)
	context.Set("state", state)
	text, err := toolrt.DumpsJSON(context, toolrt.DumpOptions{SortKeys: true, Compact: true, RejectNaN: true})
	if err != nil {
		return "", err
	}
	// Одиночный суррогат в тексте плана в UTF-8 не записывается: ошибка, как у записи файлов.
	data, err := toolrt.EncodeUTF8(text)
	if err != nil {
		return "", err
	}
	value, err := dynvalue.Parse(data)
	if err != nil {
		return "", valueError("отпечаток постановки: %s", err.Error())
	}
	digest := sha256.Sum256([]byte(scenario.CanonicalJSON(value)))
	return hex.EncodeToString(digest[:]), nil
}

// SceneFingerprint — отпечаток постановки плана. Отложенный
// запрос зависит и от унаследованных условий, не только от самого плана: в контекст входят план,
// направление его части (первой с таким id), общее визуальное направление и вычисленное состояние.
func SceneFingerprint(data any, sid string, initial *toolrt.Dict) (string, error) {
	state, err := SceneState(data, sid, initial)
	if err != nil {
		return "", err
	}
	document := data.(*toolrt.Dict)
	scenes, _ := toolrt.Iter(document.Value("scenes"))
	var scene any
	for _, item := range scenes {
		if id, _ := toolrt.GetItem(item, "id"); toolrt.Equal(id, sid) {
			scene = item
			break
		}
	}
	sequences, err := toolrt.Iter(document.Value("sequences"))
	if err != nil {
		return "", err
	}
	var direction any
	for _, item := range sequences {
		id, err := toolrt.GetItem(item, "id")
		if err != nil {
			return "", err
		}
		if toolrt.Equal(id, scene.(*toolrt.Dict).Value("sequence")) {
			if direction, err = toolrt.DictGet(item, "direction", ""); err != nil {
				return "", err
			}
			break
		}
	}
	visual, _ := toolrt.DictGet(document, "visual_direction", "")
	return fingerprint(scene, direction, visual, state)
}

// SceneFingerprints — отпечатки всех планов за одно вычисление
// состояния, в порядке планов (код → hex). Значения совпадают с SceneFingerprint, кроме повтора id
// части: здесь берётся направление последней такой части (запись словаря перезаписывается), там — первой.
func SceneFingerprints(data any, initial *toolrt.Dict) (*toolrt.Dict, error) {
	document, err := Validate(data, initial)
	if err != nil {
		return nil, err
	}
	states, err := ResolveStates(document, initial)
	if err != nil {
		return nil, err
	}
	sequences, err := toolrt.Iter(document.Value("sequences"))
	if err != nil {
		return nil, err
	}
	directions := newKeyed()
	for _, item := range sequences {
		id, err := toolrt.GetItem(item, "id")
		if err != nil {
			return nil, err
		}
		direction, err := toolrt.DictGet(item, "direction", "")
		if err != nil {
			return nil, err
		}
		if err := directions.set(id, direction); err != nil {
			return nil, err
		}
	}
	visual, _ := toolrt.DictGet(document, "visual_direction", "")
	scenes, _ := toolrt.Iter(document.Value("scenes"))
	result := toolrt.NewDict()
	for _, item := range scenes {
		scene := item.(*toolrt.Dict)
		direction, _, _ := directions.get(scene.Value("sequence"))
		id := scene.Value("id").(string)
		digest, err := fingerprint(scene, direction, visual, states.Value(id))
		if err != nil {
			return nil, err
		}
		result.Set(id, digest)
	}
	return result, nil
}
