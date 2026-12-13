package scenarioworkflow

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/timing"
)

// sceneBasis готовит неизменяемые факты для агента. Пустой список планов намеренно
// не задаёт ни их количество, ни равные окна: постановка и нарезка появляются вместе.
func sceneBasis(before Documents, duration, fps float64) (*dynvalue.Object, error) {
	treatment, ok := dynvalue.AsObject(before.Treatment)
	if !ok {
		return nil, errors.New(textApplyPairRequired)
	}
	basis := scenario.WithTreatment(dynvalue.DeepClone(before.Scenes), treatment, fps)
	basis.Set("schema_version", 1.0)
	basis.Set("fps", fps)
	audio := dynvalue.Spread(dynvalue.Get(before.Scenes, "audio"))
	if !isString(audio.Value("path")) {
		audio.Set("path", "source/track.mp3")
	}
	audio.Set("end_seconds", dynvalue.NumberToString(duration))
	basis.Set("audio", audio)
	refs, err := cast.References(before.Cast)
	if err != nil {
		return nil, err
	}
	basis.Set("references", refs)
	if !isString(basis.Value("visual_direction")) {
		basis.Set("visual_direction", "")
	}
	basis.Set("scenes", &dynvalue.Array{Items: []any{}})
	return basis, nil
}

// checkPartWindows связывает предложенные планы с кадровыми окнами утверждённых частей.
// Общий валидатор реестра отдельно проверяет непрерывность и состояния; здесь нельзя
// присвоить план соседней части или потерять целую часть, сохранив общую длину песни.
func checkPartWindows(scenes any, duration, fps float64) error {
	// Порядок хранения частей сохраняется; окна считаются по их времени, как при утверждении.
	parts := append([]any(nil), arrayItems(dynvalue.Get(scenes, "sequences"))...)
	sort.SliceStable(parts, func(i, j int) bool {
		return dynvalue.ToNumber(dynvalue.Get(parts[i], "start")) < dynvalue.ToNumber(dynvalue.Get(parts[j], "start"))
	})
	windows := map[string][2]float64{}
	seen := map[string]bool{}
	for i, part := range parts {
		stop := duration
		if i+1 < len(parts) {
			stop = dynvalue.ToNumber(dynvalue.Get(parts[i+1], "start"))
		}
		finish := math.RoundToEven(stop * fps)
		// Реестр допускает конец видео с обеих сторон от секунд песни менее чем на кадр.
		if i == len(parts)-1 {
			finish = math.Ceil(stop * fps)
		}
		windows[dynvalue.ToString(dynvalue.Get(part, "id"))] = [2]float64{math.RoundToEven(dynvalue.ToNumber(dynvalue.Get(part, "start")) * fps), finish}
	}
	for _, shot := range arrayItems(dynvalue.Get(scenes, "scenes")) {
		part := dynvalue.ToString(dynvalue.Get(shot, "sequence"))
		window, ok := windows[part]
		if !ok || dynvalue.ToNumber(dynvalue.Get(shot, "start_frame")) < window[0] || dynvalue.ToNumber(dynvalue.Get(shot, "end_frame_exclusive")) > window[1] {
			return fmt.Errorf("План %s выходит за границы своей части. Выберите окна внутри утверждённых частей.", dynvalue.ToString(dynvalue.Get(shot, "id")))
		}
		seen[part] = true
	}
	for _, part := range parts {
		if !seen[dynvalue.ToString(dynvalue.Get(part, "id"))] {
			return errors.New("В предложении пропущена часть песни: каждой части нужны планы.")
		}
	}
	return nil
}

// boundaryDecline хранит объяснение агента при явном отказе от нарезки.
// Синтаксическая ошибка ответа такого объяснения не даёт.
type boundaryDecline struct{ explanation string }

func (e boundaryDecline) Error() string {
	return fmt.Sprintf("Границы не предложены: %s", e.explanation)
}

// Потеря привязки и неоднозначный перенос требуют разных исправлений.
// В сохранённое предложение уходит только сообщение выбранной причины.
var (
	errLyricAssignment = errors.New("Предложение границ потеряло строку песни или перенесло её в другую часть. Сохраните привязку строк либо используйте «Создать сценарий».")
	errRepeatedLyric   = errors.New("Повторяющуюся строку нельзя однозначно связать с новым окном. Сохраните прежние границы или используйте «Создать сценарий».")
)

// boundaryScenes строит новый документ только из разрешённых полей ответа. Агент
// не получает права заменить постановку/состояние вместе с границами; дополнительные
// поля исходного документа сохраняются в копии, включая настройки частей.
func boundaryScenes(value *dynvalue.Object, before Documents, duration, fps float64) (*dynvalue.Object, error) {
	updates, ok := dynvalue.AsArray(value.Value("boundaries"))
	shots := arrayItems(dynvalue.Get(before.Scenes, "scenes"))
	explanation, explained := value.Value("explanation").(string)
	// Явный отказ хранит причину агента и не создаёт частичного предложения.
	if value.Value("boundaries") == nil && explained && strings.TrimSpace(explanation) != "" {
		return nil, boundaryDecline{strings.TrimSpace(explanation)}
	}
	if !ok || len(shots) == 0 || len(updates) != len(shots) || !explained || strings.TrimSpace(explanation) == "" {
		return nil, errors.New("Для предложения границ нужны все существующие планы в прежнем порядке и объяснение. Для изменения состава используйте «Создать сценарий».")
	}
	next := dynvalue.Spread(dynvalue.DeepClone(before.Scenes))
	replaced := make([]any, len(shots))
	for i, raw := range updates {
		patch, ok := dynvalue.AsObject(raw)
		if !ok || !dynvalue.StrictEqual(patch.Value("id"), dynvalue.Get(shots[i], "id")) || !dynvalue.IsInteger(patch.Value("start_frame")) || !dynvalue.IsInteger(patch.Value("end_frame_exclusive")) || !isString(patch.Value("original")) {
			return nil, errors.New("Предложение границ изменило состав планов или содержит неверные поля окна.")
		}
		for _, key := range patch.Keys() {
			if key != "id" && key != "start_frame" && key != "end_frame_exclusive" && key != "original" {
				return nil, errors.New("Предложение границ может менять только границы и подписи строк песни; постановка и состояния сохраняются.")
			}
		}
		shot := dynvalue.Spread(dynvalue.DeepClone(shots[i]))
		for _, key := range []string{"start_frame", "end_frame_exclusive", "original"} {
			shot.Set(key, patch.Value(key))
		}
		replaced[i] = shot
	}
	next.Set("scenes", &dynvalue.Array{Items: replaced})
	audio := dynvalue.Spread(dynvalue.Get(next, "audio"))
	audio.Set("end_seconds", dynvalue.NumberToString(duration))
	next.Set("audio", audio)
	if err := checkScenesShape(next); err != nil {
		return nil, err
	}
	if err := checkPartWindows(next, duration, fps); err != nil {
		return nil, err
	}
	return next, nil
}

// checkBoundaryAlignment запрещает неоднозначную перепривязку повторяющегося текста.
// Номера строк разметки различают повторы, но существующий original хранит текст:
// при перемещении такого окна нельзя молча выбрать первое текстовое совпадение.
func checkBoundaryAlignment(input *inputs, before, after Documents) error {
	data, err := os.ReadFile(filepath.Join(input.project, "source/text.md"))
	if err != nil {
		return err
	}
	counts := map[string]int{}
	numbers := map[int]string{}
	for _, line := range timing.ParseLyricsLines(string(data)) {
		if !line.Header {
			counts[strings.TrimSpace(line.Text)]++
			numbers[line.Number] = strings.TrimSpace(line.Text)
		}
	}
	midpoints := map[string]float64{}
	for _, line := range arrayItems(dynvalue.Get(input.timing, "lines")) {
		text := numbers[int(dynvalue.ToNumber(dynvalue.Get(line, "source_line")))]
		if text != "" {
			midpoints[text] = (dynvalue.ToNumber(dynvalue.Get(line, "start")) + dynvalue.ToNumber(dynvalue.Get(line, "end"))) / 2
		}
	}
	fps := scenario.ExpectedFPS(input.project, after.Scenes)
	old := arrayItems(dynvalue.Get(before.Scenes, "scenes"))
	// Изменение подписи не должно выбросить строку песни или отдать её другой части.
	assignments := func(shots []any) map[string]int {
		result := map[string]int{}
		for _, shot := range shots {
			for _, piece := range strings.Split(dynvalue.ToString(dynvalue.Get(shot, "original")), " / ") {
				text := strings.TrimSpace(piece)
				if counts[text] > 0 {
					result[dynvalue.ToString(dynvalue.Get(shot, "sequence"))+"\x00"+text]++
				}
			}
		}
		return result
	}
	beforeLines := assignments(old)
	afterLines := assignments(arrayItems(dynvalue.Get(after.Scenes, "scenes")))
	for key, count := range beforeLines {
		if afterLines[key] != count {
			return errLyricAssignment
		}
	}
	for i, shot := range arrayItems(dynvalue.Get(after.Scenes, "scenes")) {
		unchanged := true
		for _, key := range []string{"original", "start_frame", "end_frame_exclusive"} {
			unchanged = unchanged && dynvalue.StrictEqual(dynvalue.Get(shot, key), dynvalue.Get(old[i], key))
		}
		if unchanged {
			continue
		}
		for _, piece := range strings.Split(dynvalue.ToString(dynvalue.Get(shot, "original")), " / ") {
			text := strings.TrimSpace(piece)
			if moment, known := midpoints[text]; known && counts[text] == 1 {
				frame := math.RoundToEven(moment * fps)
				if frame < dynvalue.ToNumber(dynvalue.Get(shot, "start_frame")) || frame >= dynvalue.ToNumber(dynvalue.Get(shot, "end_frame_exclusive")) {
					return errors.New("Строка песни выходит за предложенное окно своего плана. Исправьте границы или используйте «Создать сценарий».")
				}
			}
		}
		for _, original := range []any{dynvalue.Get(old[i], "original"), dynvalue.Get(shot, "original")} {
			for _, piece := range strings.Split(dynvalue.ToString(original), " / ") {
				if counts[strings.TrimSpace(piece)] > 1 {
					return errRepeatedLyric
				}
			}
		}
	}
	return nil
}
