package scenarioworkflow

import (
	"slices"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// taskFields строит проекцию для чтения. Вложенные значения принадлежат
// снимку, поэтому при сокращении списков заменяем их только в новом объекте.
func taskFields(value any, keys ...string) *dynvalue.Object {
	out := dynvalue.NewObject()
	for _, key := range keys {
		if field := dynvalue.Get(value, key); field != dynvalue.Undefined {
			out.Set(key, field)
		}
	}
	return out
}

// taskRows сохраняет порядок и различает пустой список и отсутствующее поле.
func taskRows(dst *dynvalue.Object, source any, key string, row func(int, any) any) {
	list, ok := dynvalue.AsArray(dynvalue.Get(source, key))
	if !ok {
		return
	}
	items := make([]any, len(list))
	for i, value := range list {
		items[i] = row(i, value)
	}
	dst.Set(key, &dynvalue.Array{Items: items})
}

// storyFields оставляет связи внутри клипа. Вложенный список прошлых частей,
// включая служебные отпечатки, не является ещё одним источником истории.
func storyFields(doc any, fields ...string) *dynvalue.Object {
	out := taskFields(doc, fields...)
	if story := dynvalue.Get(doc, "story"); !dynvalue.IsNullish(story) {
		out.Set("story", taskFields(story, "outline", "bindings"))
	}
	return out
}

// historyScenes сохраняет адрес события даже без изложения и связей эпизодов.
// Между проектами нет проверенных ссылок. Для воспоминания оставляем исходные
// действия и ветви состояний всех частей, не угадывая эпизод по имени героя.
func historyScenes(doc any, pass string) *dynvalue.Object {
	out := storyFields(doc, "logline")
	linked := map[string]bool{}
	taskRows(out, doc, "sequences", func(_ int, row any) any {
		linked[optionalString(dynvalue.Get(row, "id"))] = len(arrayItems(dynvalue.Get(row, "episodeIds"))) > 0
		return taskFields(row, "id", "title", "occurrence", "episodeIds", "direction", "entities")
	})
	last := len(arrayItems(dynvalue.Get(doc, "scenes"))) - 1
	outlined := len(arrayItems(dynvalue.GetPath(doc, "story", "outline", "episodes"))) > 0
	taskRows(out, doc, "scenes", func(i int, shot any) any {
		row := taskFields(shot, "id", "sequence", "references", "state_from", "state_changes", "derived_from")
		// Для сопоставления ролей достаточно событий эпизодов и последствий.
		// Стык уточняет действие даже при наличии общего изложения.
		if pass != "cast" || !outlined || !linked[optionalString(row.Value("sequence"))] || i == last {
			row.Set("action", dynvalue.Get(shot, "action"))
		}
		if i == last || pass == "scenes" || pass == "check" || pass == "revise" {
			row.Set("continuity", dynvalue.Get(shot, "continuity"))
		}
		return row
	})
	return out
}

// historyParts сохраняет собственную область имён каждой папки. Отпечатки
// предложения по-прежнему считаются по полным материалам, включая файлы.
func (b *proposalBasis) historyParts() *dynvalue.Array {
	parts := &dynvalue.Array{Items: []any{}}
	for _, source := range b.story.previous {
		part := dynvalue.NewObject()
		part.Set("id", source.Part.ID)
		part.Set("title", source.Part.Title)
		cards := source.Materials.Value("cast")
		if !dynvalue.IsNullish(cards) {
			roles := dynvalue.NewObject()
			taskRows(roles, cards, "entities", func(_ int, entity any) any {
				return taskFields(entity, "id", "kind", "name", "role", "appearance", "initial_state")
			})
			part.Set("cast", roles)
		}
		if doc, ok := source.Materials.Get("scenes"); ok {
			part.Set("scenes", historyScenes(doc, b.pass))
			addEnding(part, doc, cards)
		}
		if schemes, ok := source.Materials.Get("schemes"); ok && (b.pass == "scenes" || b.pass == "revise" || b.pass == "check") {
			part.Set("schemes", schemes)
		}
		parts.Items = append(parts.Items, part)
	}
	return parts
}

// addEnding связывает возможный стык с последним планом. Даже отсутствующий
// в кадре предмет мог сменить положение несколькими планами раньше.
func addEnding(part *dynvalue.Object, doc, cards any) {
	shots := arrayItems(dynvalue.Get(doc, "scenes"))
	if len(shots) == 0 {
		return
	}
	id := optionalString(dynvalue.Get(shots[len(shots)-1], "id"))
	initial, err := cast.InitialStates(cards)
	if err == nil {
		details, resolveErr := scenario.ResolveDetailed(doc, initial)
		if end, ok := details[id]; resolveErr == nil && ok {
			ending := dynvalue.NewObject()
			ending.Set("shot", id)
			ending.Set("after", end.State.After)
			ending.Set("sources", end.Sources["after"])
			part.Set("ending", ending)
			return
		}
	}
	// Повреждённая цепочка не отменяет доступные эпизоды и действия.
	part.Set("endingProblem", "Не удалось вычислить состояние после плана "+id+".")
}

// revisionContextScenes не меняет порядок монтажа. Выбранные планы, соседи и
// связанные планы нужны целиком. Для остальных сохраняем место на шкале
// и связи, чтобы пропуск не изменил смысл неявного наследования.
func revisionContextScenes(doc any, selected []string) *dynvalue.Object {
	shots := arrayItems(dynvalue.Get(doc, "scenes"))
	full := map[string]bool{}
	for _, id := range selected {
		full[id] = true
	}
	parents, children := map[string][]string{}, map[string][]string{}
	previous := ""
	for _, shot := range shots {
		id := optionalString(dynvalue.Get(shot, "id"))
		from := dynvalue.Get(shot, "state_from")
		source := optionalString(from)
		if from == dynvalue.Undefined {
			source = previous
		} else if dynvalue.IsRecord(from) {
			source = optionalString(dynvalue.Get(from, "scene"))
		}
		for _, parent := range []string{source, optionalString(dynvalue.GetPath(shot, "derived_from", "shot"))} {
			if parent != "" {
				parents[id] = append(parents[id], parent)
				children[parent] = append(children[parent], id)
			}
		}
		if slices.Contains(selected, id) {
			full[previous] = true
		}
		if slices.Contains(selected, previous) {
			full[id] = true
		}
		previous = id
	}
	// Обходы независимы. От предка не идём к другим его потомкам.
	for _, edges := range []map[string][]string{parents, children} {
		queue := slices.Clone(selected)
		seen := map[string]bool{}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if !seen[id] {
				seen[id], full[id] = true, true
				queue = append(queue, edges[id]...)
			}
		}
	}
	out := storyFields(doc, "visual_direction", "logline", "sequences", "references")
	taskRows(out, doc, "scenes", func(_ int, shot any) any {
		if full[optionalString(dynvalue.Get(shot, "id"))] {
			return shot
		}
		return taskFields(shot, "id", "sequence", "state_from", "derived_from")
	})
	return out
}

// boundaryContextScenes оставляет только сведения для изменения длительности.
// Саму постановку при разборе ответа берём из неизменённого снимка.
func boundaryContextScenes(doc any) *dynvalue.Object {
	out := dynvalue.NewObject()
	taskRows(out, doc, "sequences", func(_ int, part any) any {
		return taskFields(part, "id", "title", "occurrence", "start", "end", "direction")
	})
	taskRows(out, doc, "scenes", func(_ int, shot any) any {
		return taskFields(shot, "id", "sequence", "start_frame", "end_frame_exclusive", "original", "action", "camera", "lipsync", "derived_from", "static_shot")
	})
	return out
}

// adviceScenes дополняет рассчитанные появления действием, ракурсом и
// изменениями образа. Кадровая сетка и карта файлов для совета не нужны.
func adviceScenes(doc any) any {
	if dynvalue.IsNullish(doc) {
		return nil
	}
	out := taskFields(doc, "visual_direction", "logline", "sequences")
	taskRows(out, doc, "scenes", func(_ int, shot any) any {
		return taskFields(shot, "id", "sequence", "camera", "action", "viewpoint", "references", "state_from", "state_changes")
	})
	return out
}
