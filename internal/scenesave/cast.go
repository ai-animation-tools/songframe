package scenesave

import (
	"slices"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/scenario"
)

// Сохранение кастинга с учётом производства. Отпечаток плана включает вычисленное состояние всех
// сущностей кастинга, поэтому правка начального состояния любой сущности меняет отпечатки всех
// планов. По смыслу правка касается только планов, где эта сущность участвует: такие планы
// попадают в выбор «переснять или оставить принятым», как при сохранении сценария, а принятие
// остальных переносится на новый отпечаток без вопроса. Формула отпечатка при этом не меняется.

// textImpactCastState — scenarioTexts.main.impactCastInitialState (frontend/src/shared/texts):
// причина изменения отпечатка при сохранении кастинга, names — имена сущностей плана через запятую.
func textImpactCastState(names string) string {
	return "изменилось начальное состояние: " + names
}

// projectCast — сохранённый кастинг проекта или nil (`readCast(project) || null`).
func projectCast(project string) any {
	read := cast.Read(project)
	if dynvalue.Truthy(read.Value) {
		return read.Value
	}
	return nil
}

// sceneEntities — коды сущностей, которые участвуют в плане: список references, ключи
// state_changes во всех фазах, место и сущности в кадре точки съёмки (viewpoint.location,
// viewpoint.subjects[].entity). Нестандартные значения пропускаются: их покажет проверка реестра.
func sceneEntities(scene any) map[string]bool {
	result := map[string]bool{}
	add := func(value any) {
		if id, ok := value.(string); ok && id != "" {
			result[id] = true
		}
	}
	if references, ok := dynvalue.AsArray(dynvalue.Get(scene, "references")); ok {
		for _, id := range references {
			add(id)
		}
	}
	if phases, ok := dynvalue.AsObject(dynvalue.Get(scene, "state_changes")); ok {
		for _, phase := range phases.Keys() {
			if changes, ok := dynvalue.AsObject(phases.Value(phase)); ok {
				for _, id := range changes.Keys() {
					add(id)
				}
			}
		}
	}
	add(dynvalue.GetPath(scene, "viewpoint", "location"))
	if subjects, ok := dynvalue.AsArray(dynvalue.GetPath(scene, "viewpoint", "subjects")); ok {
		for _, subject := range subjects {
			add(dynvalue.Get(subject, "entity"))
		}
	}
	return result
}

// castEntity — код, вид и имя сущности кастинга для причины.
type castEntity struct {
	id    string
	world bool
	name  string
}

// changedEntities — сущности, чьё начальное состояние различается в previous и next (сравнение
// собранных cast.InitialStates в каноническом JSON отпечатка: пустое состояние равно отсутствию,
// порядок свойств не важен), в порядке нового
// кастинга, затем удалённые — в порядке прежнего. Имя и вид берутся из нового кастинга, для
// удалённой сущности — из прежнего; без имени — код.
func changedEntities(previousCast, nextCast any, previous, next *dynvalue.Object) []castEntity {
	result := []castEntity{}
	seen := map[string]bool{}
	for _, document := range []any{nextCast, previousCast} {
		entities, _ := dynvalue.AsArray(dynvalue.Get(document, "entities"))
		for _, entity := range entities {
			id := dynvalue.ToString(dynvalue.Get(entity, "id"))
			if seen[id] {
				continue
			}
			seen[id] = true
			if scenario.CanonicalJSON(previous.Value(id)) == scenario.CanonicalJSON(next.Value(id)) {
				continue
			}
			name, _ := dynvalue.Get(entity, "name").(string)
			if name == "" {
				name = id
			}
			result = append(result, castEntity{id: id, world: dynvalue.StrictEqual(dynvalue.Get(entity, "kind"), cast.WorldID), name: name})
		}
	}
	return result
}

// castViewpointError сохраняет новые нарушения в порядке планов и для оценки,
// и для записи. В интерфейс передаётся только объяснение с адресами точек.
type castViewpointError struct {
	problems []scenario.CastViewpointProblem
}

const textCastViewpoint = "Кастинг не сохранён: изменения нарушают точки съёмки."

func (e *castViewpointError) Error() string {
	lines := []string{textCastViewpoint}
	for _, problem := range e.problems {
		lines = append(lines, problem.Message())
	}
	return strings.Join(lines, "\n")
}

// castShots — планы сохранённого реестра registry, чей отпечаток меняет замена кастинга
// previousCast на nextCast, и отпечатки до и после. Причина пустая, если ни одна изменённая
// сущность к плану не относится (sceneEntities); сущность вида world относится ко всем планам.
// Иначе причина называет изменённые сущности плана. Новые нарушения точек и потеря
// используемых референсов отклоняются до расчёта переноса, даже если отпечатки совпадают.
func castShots(registry, previousCast, nextCast any) ([]affected, *dynvalue.Object, *dynvalue.Object, error) {
	if problems := scenario.NewCastViewpointProblems(registry, previousCast, nextCast); len(problems) > 0 {
		return nil, nil, nil, &castViewpointError{problems: problems}
	}
	if err := scenario.CheckCastReferences(registry, previousCast, nextCast); err != nil {
		return nil, nil, nil, err
	}
	previousInitial, previousErr := cast.InitialStates(previousCast)
	nextInitial, nextErr := cast.InitialStates(nextCast)
	previous := fingerprintsAt(registry, previousInitial, previousErr)
	next := fingerprintsAt(registry, nextInitial, nextErr)
	if previous == nil || next == nil {
		return nil, previous, next, nil
	}
	entities := changedEntities(previousCast, nextCast, previousInitial, nextInitial)
	reason := func(id string) (string, error) {
		scene, _ := findScene(registry, id)
		own := sceneEntities(scene)
		names := []string{}
		for _, entity := range entities {
			if entity.world || own[entity.id] {
				names = append(names, entity.name)
			}
		}
		if len(names) == 0 {
			return "", nil
		}
		return textImpactCastState(strings.Join(names, ", ")), nil
	}
	shots, err := changedShots(registry, registry, previous, next, false, reason)
	return shots, previous, next, err
}

// CastSaveImpact — cast.saveImpact: какие планы по смыслу затронет сохранение кастинга input, без
// записи. Кастинг сравнивается в том виде, в каком его запишет cast.Save (после cast.Normalize);
// ошибка нормализации — та же, что у сохранения. Планы, чей отпечаток сменится без участия
// изменённых сущностей, в ответ не входят: их принятие сохранение перенесёт само.
func CastSaveImpact(project string, input any) (Impact, error) {
	normalized, err := cast.Normalize(dynvalue.DeepClone(input), cast.LoadDefaults())
	if err != nil {
		return Impact{}, err
	}
	registry := readRegistry(project)
	shots, previous, next, err := castShots(registry, projectCast(project), normalized)
	if err != nil {
		return Impact{}, err
	}
	return impactOf(project, related(shots), registry, previous, next)
}

// related — планы с непустой причиной: те, к которым правка относится по смыслу.
func related(shots []affected) []affected {
	result := []affected{}
	for _, shot := range shots {
		if shot.reason != "" {
			result = append(result, shot)
		}
	}
	return result
}

// impactOf — ответ оценки: состояние и наличие производства каждого плана по производственному
// виду сохранённого реестра; план вне реестра — planned без производства. registry, previous и
// next — реестр после правки и отпечатки до и после неё: по ним keepPlans отмечает, что перенос
// сохранит у плана, если его оставить.
func impactOf(project string, shots []affected, registry any, previous, next *dynvalue.Object) (Impact, error) {
	result := Impact{Shots: []ImpactShot{}}
	visible := related(shots)
	if len(visible) == 0 {
		return result, nil
	}
	states, err := production.ShotStates(project)
	if err != nil {
		return Impact{}, err
	}
	plans, err := keepPlans(project, shots, states, registry, previous, next)
	if err != nil {
		return Impact{}, err
	}
	for _, shot := range visible {
		item := ImpactShot{ID: shot.id, Reason: shot.reason, State: production.StatePlanned}
		if state, ok := states[shot.id]; ok {
			item.State, item.Produced, item.Accepted = state.State, state.Produced, state.Accepted
			plan := plans[shot.id]
			item.NothingToKeep = state.Produced && !plan.acceptance && !plan.attempt
			item.AcceptanceLost = state.Accepted && !plan.acceptance && plan.attempt
		}
		result.Shots = append(result.Shots, item)
	}
	return result, nil
}

// SaveCastKeeping — cast.save и cast.saveKeeping: переносит принятие и отпечатки пакетов на новые у планов,
// которых правка не касается по смыслу, и у планов из keep — тем же правилом, что сохранение сценария с выбором
// (keepFingerprints): ранее устаревший план остаётся устаревшим, попытка в работе продолжает текущий пакет, — и
// записывает кастинг. Остальные затронутые планы получают «Постановка изменена» сами, по несовпадению
// отпечатков. Повреждённый plan/production-status.json при необходимости переноса — ошибка до записи.
//
// Порядок — как у сценария (saveKeeping): проверки cast.save (cast.Prepare), перенос, запись кастинга. Новые
// отпечатки считаются до записи: cast.Save меняет в реестре только карту references, а она в отпечаток не
// входит. Сбой переноса или записи оставляет кастинг на диске прежним, и повтор того же сохранения доделывает
// перенос: уже перенесённые планы и пакеты он пропускает.
func SaveCastKeeping(project string, input any, keep []string) (*dynvalue.Object, error) {
	before := readRegistry(project)
	previousCast := projectCast(project)
	prepared, err := cast.Prepare(project, input)
	if err != nil {
		return nil, err
	}
	if err := keepCast(project, before, previousCast, prepared.Cast(), keep); err != nil {
		return nil, err
	}
	return prepared.Publish()
}

// keepCast переносит решения по незатронутым планам и выбор автора
// независимо от того, какая страница записывает карточки.
func keepCast(project string, before, previousCast, nextCast any, keep []string) error {
	shots, previous, next, err := castShots(before, previousCast, nextCast)
	if err != nil {
		return err
	}
	kept := func(shot affected) bool { return shot.reason == "" || slices.Contains(keep, shot.id) }
	if slices.ContainsFunc(shots, kept) {
		if _, err := writableStatus(project); err != nil {
			return err
		}
		reasons := map[string]string{}
		for _, shot := range shots {
			reasons[shot.id] = shot.reason
		}
		if err := keepFingerprints(project, before, shots, previous, next, func(id string) bool {
			return kept(affected{id: id, reason: reasons[id]})
		}); err != nil {
			return err
		}
	}
	return nil
}
