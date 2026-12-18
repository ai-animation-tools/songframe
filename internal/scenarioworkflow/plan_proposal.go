package scenarioworkflow

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/timing"
)

// planScaffold фиксирует адрес каждого вхождения до отправки. Разметка
// вокала может оставлять паузы. Окно длится до следующего вступления,
// последнее до конца звука. Границы разметки не сдвигаем.
func (p *scenesInputs) planScaffold(lyrics string) (*dynvalue.Object, error) {
	duration, fps := *p.duration, float64(p.fps)
	base, err := sceneBasis(p.documents, duration, fps)
	if err != nil {
		return nil, err
	}
	parts, err := p.planParts(lyrics)
	if err != nil {
		return nil, err
	}
	base.Set("logline", dynvalue.Get(p.documents.Scenes, "logline"))
	base.Set("sequences", parts)
	return base, nil
}

// planParts проверяет окна одинаково для кнопки и задания. При опросе страницы
// не копируем весь сценарий и не собираем референсы ради проверки разметки.
func (p *scenesInputs) planParts(lyrics string) (*dynvalue.Array, error) {
	duration, fps := *p.duration, float64(p.fps)
	sections := slices.Clone(arrayItems(dynvalue.Get(p.timing, "sections")))
	if len(sections) == 0 {
		sections = timing.VerifiedSections(lyrics, arrayItems(dynvalue.Get(p.timing, "lines")), duration)
	}
	start := func(i int) float64 { return dynvalue.ToNumber(dynvalue.Get(sections[i], "start")) }
	sort.SliceStable(sections, func(i, j int) bool { return start(i) < start(j) })
	counts := map[string]int{}
	parts := &dynvalue.Array{Items: []any{}}
	var windows []scenario.PartWindow
	// При повторной постановке тот же интервал сохраняет код и расширения.
	// Новые коды не должны присваивать себе поля исчезнувших частей.
	old := map[[2]float64]string{}
	used := map[string]bool{}
	if p.pairValid {
		for _, part := range arrayItems(dynvalue.Get(p.documents.Scenes, "sequences")) {
			key := [2]float64{dynvalue.ToNumber(dynvalue.Get(part, "start")), dynvalue.ToNumber(dynvalue.Get(part, "end"))}
			id := optionalString(dynvalue.Get(part, "id"))
			old[key] = id
			used[id] = true
		}
	}
	next := 1
	for i, s := range sections {
		name := dynvalue.Trim(optionalString(dynvalue.Get(s, "name")))
		end := duration
		if i+1 < len(sections) {
			end = start(i + 1)
		}
		from := start(i)
		stop := dynvalue.ToNumber(dynvalue.Get(s, "end"))
		if name == "" || from < 0 || from >= duration || stop <= from || stop > duration+0.001 {
			return nil, fmt.Errorf("Проверьте название, начало и конец части №%d в разметке.", i+1)
		}

		counts[name]++
		id := old[[2]float64{from, end}]
		for id == "" {
			candidate := fmt.Sprintf("part_%02d", next)
			next++
			if !used[candidate] {
				id = candidate
			}
		}
		part := dynvalue.NewObject()
		part.Set("id", id)
		part.Set("title", name)
		part.Set("occurrence", float64(counts[name]))
		part.Set("start", from)
		part.Set("end", end)
		parts.Items = append(parts.Items, part)
		windows = append(windows, scenario.PartWindow{ID: id, Start: from, End: end})
	}
	if len(windows) == 0 {
		return nil, errors.New("В разметке нет музыкальных частей.")
	}
	if problems := scenario.PartFrameProblems(windows, duration, fps); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, " "))
	}
	return parts, nil
}

// mergePlanRows оставляет расширения автора у строк с тем же адресом.
// Ответ агента не может присвоить себе поля за пределами постановки.
func mergePlanRows(old, rows any, allowed []string) error {
	byID := map[string]*dynvalue.Object{}
	for _, v := range arrayItems(old) {
		if r, ok := dynvalue.AsObject(v); ok {
			byID[optionalString(r.Value("id"))] = r
		}
	}
	for _, v := range arrayItems(rows) {
		row, ok := dynvalue.AsObject(v)
		if !ok {
			return errors.New(textProposalInvalidDocument)
		}
		prior := byID[optionalString(row.Value("id"))]
		for _, key := range row.Keys() {
			if !slices.Contains(allowed, key) && (prior == nil || !deepEqual(row.Value(key), prior.Value(key))) {
				return fmt.Errorf("Предложение меняет дополнительное поле %q.", key)
			}
		}
		if prior != nil {
			for _, key := range prior.Keys() {
				if !slices.Contains(allowed, key) {
					row.Set(key, prior.Value(key))
				}
			}
		}
	}
	return nil
}

// planDocument принимает от агента только постановку и распределение эпизодов.
// Повторная проверка при применении использует те же окна, что и просмотр.
func planDocument(reply *dynvalue.Object, before Documents, scaffold any, duration, fps float64) (*dynvalue.Object, error) {
	sent, ok := dynvalue.AsObject(reply.Value("scenes"))
	if !ok {
		return nil, errors.New(textRegistryInvalidDocument)
	}
	base, storyPlans := dynvalue.AsObject(scaffold)
	storyPlans = storyPlans && dynvalue.GetPath(base, "story", "outline") != dynvalue.Undefined
	if !storyPlans {
		var err error
		base, err = sceneBasis(before, duration, fps)
		if err != nil {
			return nil, err
		}
	} else {
		base = base.Clone()
	}
	if story := sent.Value("story"); story != dynvalue.Undefined && !deepEqual(story, base.Value("story")) {
		return nil, errors.New("Предложение планов изменяет сюжет или предыдущие клипы.")
	}
	for _, key := range sent.Keys() {
		if key == "scenes" || key == "visual_direction" || storyPlans && key == "sequences" {
			continue
		}
		if !deepEqual(sent.Value(key), base.Value(key)) {
			return nil, errors.New("Предложение изменяет утверждённые части, частоту, звук или референсы. Создайте новое предложение по текущей основе.")
		}
	}
	if !storyPlans {
		if err := checkScenesShape(sent); err != nil {
			return nil, err
		}
	}
	base.Set("visual_direction", sent.Value("visual_direction"))
	base.Set("scenes", sent.Value("scenes"))
	if err := mergePlanRows(dynvalue.Get(before.Scenes, "scenes"), base.Value("scenes"), append([]string{"id", "original", "sequence", "start_frame", "end_frame_exclusive"}, stagingFields...)); err != nil {
		return nil, err
	}
	partial := storyPlans && dynvalue.Trim(optionalString(reply.Value("castRequired"))) != ""
	if storyPlans {
		if !filled(optionalString(reply.Value("explanation"))) || !dynvalue.IsStringArray(reply.Value("questions")) || reply.Has("castRequired") && !isString(reply.Value("castRequired")) {
			return nil, errors.New(textProposalInvalidDocument)
		}
		windows := arrayItems(base.Value("sequences"))
		rows := sent.Value("sequences")
		if !dynvalue.IsArray(rows) || !isString(base.Value("visual_direction")) {
			return nil, errors.New(textProposalInvalidDocument)
		}
		if err := mergePlanRows(dynvalue.Get(before.Scenes, "sequences"), rows, []string{"id", "title", "start", "end", "occurrence", "episodeIds", "direction", "entities", "lipsync"}); err != nil {
			return nil, err
		}
		if err := checkDistribution(base, windows, arrayItems(rows), partial); err != nil {
			return nil, err
		}
		base.Set("sequences", rows)
		treatment := scenario.TreatmentOf(base)
		if partial {
			if _, err := scenario.NormalizeTreatmentDraft(treatment); err != nil {
				return nil, err
			}
		} else {
			if err := checkTreatmentCast(before.Cast, treatment); err != nil {
				return nil, err
			}
		}
	}
	if err := checkScenesShape(base); err != nil {
		return nil, err
	}
	if !partial {
		if err := checkPartWindows(base, duration, fps); err != nil {
			return nil, err
		}
	}
	return base, nil
}

// checkDistribution не выводит соответствие из заголовка припева.
// Один эпизод может развиваться на протяжении нескольких частей.
func checkDistribution(base *dynvalue.Object, windows, rows []any, partial bool) error {
	episodes := map[string]bool{}
	for _, ep := range arrayItems(dynvalue.GetPath(base, "story", "outline", "episodes")) {
		episodes[optionalString(dynvalue.Get(ep, "id"))] = false
	}
	if !partial && len(rows) != len(windows) {
		return errors.New("Распределите эпизоды по всем частям песни.")
	}
	i := 0
	for _, row := range rows {
		if partial {
			for i < len(windows) && !deepEqual(dynvalue.Get(row, "id"), dynvalue.Get(windows[i], "id")) {
				i++
			}
		}
		if i >= len(windows) {
			return errors.New(textRegistryInvalidParts)
		}
		for _, key := range []string{"id", "title", "occurrence", "start", "end"} {
			if !deepEqual(dynvalue.Get(row, key), dynvalue.Get(windows[i], key)) {
				return fmt.Errorf("Часть №%d не совпадает с вхождением в разметке (%s).", i+1, key)
			}
		}
		ids := dynvalue.Get(row, "episodeIds")
		if !dynvalue.IsStringArray(ids) || len(arrayItems(ids)) == 0 {
			return fmt.Errorf("Часть №%d. Укажите эпизоды сюжета.", i+1)
		}
		for _, id := range stringItems(ids) {
			if _, ok := episodes[id]; !ok {
				return fmt.Errorf("В сюжете нет эпизода %q.", id)
			}
			episodes[id] = true
		}
		i++
	}
	if !partial {
		for id, seen := range episodes {
			if !seen {
				return fmt.Errorf("Не распределён эпизод %q.", id)
			}
		}
	}
	return nil
}
