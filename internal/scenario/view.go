package scenario

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfile"
	"songframe/internal/sources"
	"songframe/internal/timing"
)

// ExpectedFPS — частота, которой обязан следовать реестр scenes проекта (projectfile.ExpectedFPS).
func ExpectedFPS(project string, scenes any) float64 {
	return projectfile.ExpectedFPS(project, dynvalue.Get(scenes, "fps"))
}

// sceneID — код плана: M01, M23.5.
var sceneID = regexp.MustCompile(`^M\d{2}(\.\d+)?$`)

// View — ScenarioView контракта frontend/src/shared/types.ts, ответ scenario.view. Документы
// проекта передаются как есть: их порядок ключей и неизвестные поля сохраняет редактор.
type View struct {
	// Scenes — plan/scenes.json или null (нет файла, повреждён, ложное значение JSON): логлайн,
	// части песни и планы одним документом.
	Scenes json.RawMessage `json:"scenes"`
	// Cast — кастинг с проекцией описаний (без дополнения словаря) или null.
	Cast json.RawMessage `json:"cast"`
	// Timing — plan/audio/timing.json или null.
	Timing json.RawMessage `json:"timing"`
	// Lyrics — строки source/text.md; пусто без текста.
	Lyrics []timing.LyricsLine `json:"lyrics"`
	// Duration — длительность трека в секундах: duration_decoded разметки, затем опись, затем
	// duration_container; значение берётся как есть (null, если ничего нет).
	Duration json.RawMessage `json:"duration"`
	// TrackPath — абсолютный путь source/track.mp3 или null.
	TrackPath *string `json:"trackPath"`
	// Problems — сообщения чтения и проверки без предупреждения о расхождении карты.
	Problems []string `json:"problems"`
	// ReferencesStale — карта references расходится с кастингом. Страница показывает
	// предупреждение по этому признаку и разрешает сохранить планы без правок, если проверка пройдена.
	ReferencesStale bool `json:"referencesStale"`
	// VideoProvider — generation.video.provider проекта как есть; нет в ответе, если провайдер не
	// выбран или настройки не читаются. По нему редактор планов берёт из реестра провайдеров предел
	// длины одного запроса видео и предупреждает об объединении длиннее него.
	VideoProvider json.RawMessage `json:"videoProvider,omitempty"`
}

// readDocument — чтение документа проекта: (значение, true) или (nil, false) для отсутствующего
// файла; повреждённый файл добавляет проблему. Ложное значение JSON считается отсутствием
// (`value || null`).
func readDocument(project, relative string, problems *[]string) any {
	path := filepath.Join(project, filepath.FromSlash(relative))
	if !dynvalue.Exists(path) {
		return nil
	}
	value, ok := dynvalue.ReadJSONFile(path)
	if !ok {
		*problems = append(*problems, textDamagedDocument(relative))
		return nil
	}
	if !dynvalue.Truthy(value) {
		return nil
	}
	return value
}

// rawOrNull — документ для DTO: nil даёт null.
func rawOrNull(value any) json.RawMessage {
	if value == nil {
		return json.RawMessage("null")
	}
	return dynvalue.Raw(value)
}

// ViewProject — сценарий, кастинг и разметка для страницы «Сценарий» с проблемами проверки
// сценария. Ничего не пишет. Ошибка — документ другой формы.
func ViewProject(project string) (View, error) {
	problems := []string{}
	stale := false
	scenes := readDocument(project, "plan/scenes.json", &problems)
	timingDocument := readDocument(project, "plan/audio/timing.json", &problems)
	read := cast.Read(project)
	var castValue any
	if read.Damaged {
		problems = append(problems, textDamagedCast)
	} else if !read.Missing {
		castValue = read.Value
	}
	manifest := sources.ReadManifest(project)
	lyrics := []timing.LyricsLine{}
	if text, err := os.ReadFile(filepath.Join(project, "source", "text.md")); err == nil {
		lyrics = timing.ParseLyricsLines(dynvalue.DecodeUTF8(text))
	}
	duration := dynvalue.Coalesce(dynvalue.Get(timingDocument, "duration_decoded"),
		dynvalue.Coalesce(dynvalue.GetPath(manifest, "track", "duration_seconds"),
			dynvalue.Coalesce(dynvalue.Get(timingDocument, "duration_container"), nil)))
	if scenes != nil {
		found, err := validateScenes(scenes, castValue, ExpectedFPS(project, scenes), duration, AwaitingDistribution(scenes))
		if err != nil {
			return View{}, err
		}
		problems = append(problems, found...)
		// Карта references нужна планам: у сценария из одних частей её нет, как и при сохранении.
		plans, _ := dynvalue.AsArray(dynvalue.Get(scenes, "scenes"))
		if dynvalue.Truthy(castValue) && (len(plans) > 0 || dynvalue.Get(scenes, "references") != dynvalue.Undefined) {
			references, err := cast.References(castValue)
			if err != nil {
				return View{}, err
			}
			stale = dynvalue.Stringify(dynvalue.Get(scenes, "references")) != dynvalue.Stringify(references)
		}
	}
	var videoProvider json.RawMessage
	if settings, err := projectfile.ReadSettings(project); err == nil {
		if generation, err := dynvalue.Parse(settings.Generation); err == nil {
			if value := dynvalue.Get(dynvalue.Get(generation, "video"), "provider"); value != dynvalue.Undefined {
				videoProvider = dynvalue.Raw(value)
			}
		}
	}
	var trackPath *string
	if track := filepath.Join(project, "source", "track.mp3"); dynvalue.Exists(track) {
		trackPath = &track
	}
	return View{
		Scenes:    rawOrNull(scenes),
		Cast:      rawOrNull(castValue),
		Timing:    rawOrNull(timingDocument),
		Lyrics:    lyrics,
		Duration:  rawOrNull(duration),
		TrackPath: trackPath,
		Problems:  problems,

		ReferencesStale: stale,
		VideoProvider:   videoProvider,
	}, nil
}

// ValidateScenes — проверка сценария с сообщениями для редактора: части песни (структура —
// одной проблемой, затем ValidateTreatment по длительности duration) и, если планы уже есть,
// планы, как sceneregistry.Validate. Сценарий без планов — допустимое состояние между первым
// проходом и построением планов. castValue — кастинг проекта (его начальное состояние входит в
// проверку наследования) или nil; fps — частота, которой обязан следовать сценарий (ExpectedFPS),
// 0 — неизвестна. Ошибка — сценарий другой формы (камера не строка и т. п.); исключение
// вычисления состояния, напротив, становится проблемой.
func ValidateScenes(data, castValue any, fps float64, duration any) ([]string, error) {
	return validateScenes(data, castValue, fps, duration, false)
}

// validateScenes разделяет проверку для редактора и запись черновика. Для раннего сюжета и записи черновика
// разрешены части с замечаниями к содержанию, когда планов ещё нет.
func validateScenes(data, castValue any, fps float64, duration any, allowDraft bool) ([]string, error) {
	scenes, isArray := dynvalue.AsArray(dynvalue.Get(data, "scenes"))
	if !dynvalue.StrictEqual(dynvalue.Get(data, "schema_version"), 1.0) || !dynvalue.StrictEqual(dynvalue.Get(data, "fps"), fps) || !isArray {
		return []string{textRegistryRequiresScenes(fps)}, nil
	}
	treatment, err := NormalizeTreatmentDraft(TreatmentOf(data))
	if err != nil {
		return []string{err.Error()}, nil
	}
	problems, err := ValidateTreatment(treatment, duration, fps)
	if err != nil {
		return nil, err
	}
	// Структура уже проверена, расчёт завершён без ошибки. Остались только замечания к частям.
	if len(scenes) == 0 {
		if allowDraft {
			return nil, nil
		}
		return problems, nil
	}
	sequences, ok := dynvalue.AsArray(dynvalue.Get(data, "sequences"))
	if !ok {
		return nil, &dynvalue.TypeError{Message: "data.sequences: ожидается список"}
	}
	groups := &valueSet{}
	for _, sequence := range sequences {
		id, err := dynvalue.Prop(sequence, "id")
		if err != nil {
			return nil, err
		}
		groups.add(id)
	}
	references := dynvalue.Get(data, "references")
	if !dynvalue.IsNullish(castValue) {
		references = participants(castValue)
	}
	locations := castLocations(castValue)
	vehicles := castVehicles(castValue)
	seen := &valueSet{}
	end := 0.0
	for _, scene := range scenes {
		rawID, err := dynvalue.Prop(scene, "id")
		if err != nil {
			return nil, err
		}
		sid := dynvalue.ToString(rawID)
		if !sceneID.MatchString(sid) {
			problems = append(problems, textShotCodeInvalid(sid))
		}
		if seen.has(rawID) {
			problems = append(problems, textDuplicateShotCode(sid))
		}
		seen.add(rawID)
		start := dynvalue.Get(scene, "start_frame")
		finish := dynvalue.Get(scene, "end_frame_exclusive")
		if !dynvalue.IsInteger(start) || !dynvalue.IsInteger(finish) {
			problems = append(problems, textShotFramesInteger(sid))
		} else {
			if start.(float64) != end {
				problems = append(problems, textShotStartMismatch(sid, dynvalue.NumberToString(start.(float64)), dynvalue.NumberToString(end)))
			}
			if finish.(float64) <= start.(float64) {
				problems = append(problems, textShotEndsBeforeStart(sid))
			}
			end = finish.(float64)
		}
		part := dynvalue.Get(scene, "sequence")
		if !groups.has(part) {
			problems = append(problems, textShotUnknownPart(sid, dynvalue.ToString(part)))
		}
		for _, field := range []struct {
			key     string
			problem func(string) string
		}{{"camera", TextShotCameraMissing}, {"action", textShotActionMissing}} {
			// Отсутствие или null — пустое поле; иное нестроковое значение — TypeError обрезки.
			value := dynvalue.Get(scene, field.key)
			if dynvalue.IsNullish(value) {
				problems = append(problems, field.problem(sid))
				continue
			}
			text, err := trimmedText(value, "scene."+field.key)
			if err != nil {
				return nil, err
			}
			if text == "" {
				problems = append(problems, field.problem(sid))
			}
		}
		list, err := dynvalue.Iterate(dynvalue.Get(scene, "references"))
		if err != nil {
			return nil, err
		}
		for _, ref := range list {
			if dynvalue.StrictEqual(ref, "—") {
				continue
			}
			known, err := referenceKnown(references, ref)
			if err != nil {
				return nil, err
			}
			if !known {
				problems = append(problems, TextShotUnknownReference(sid, dynvalue.ToString(ref)))
			}
		}
		primary := dynvalue.GetPath(scene, "card", "primary_reference")
		if primary != "" && primary != "—" {
			known, err := referenceKnown(references, primary)
			if err != nil {
				return nil, err
			}
			if !known {
				problems = append(problems, TextShotPrimaryReferenceMissing(sid))
			}
		}
		problems = append(problems, viewpointProblems(sid, dynvalue.Get(scene, "viewpoint"), locations, vehicles, shotReferences(scene))...)
		problems = append(problems, staticShotProblems(sid, scene)...)
	}
	derived, err := DerivedFromProblems(scenes)
	if err != nil {
		return nil, err
	}
	problems = append(problems, derived...)
	audio := dynvalue.Get(data, "audio")
	endSeconds := dynvalue.ToNumber(dynvalue.Get(audio, "end_seconds"))
	if math.IsNaN(endSeconds) || math.IsInf(endSeconds, 0) || math.Abs(end/fps-endSeconds) >= 1.0/fps {
		problems = append(problems, textRegistryDurationMismatch(dynvalue.ToFixed(end/fps, 3), dynvalue.ToString(dynvalue.Get(audio, "end_seconds"))))
	}
	if initial, err := cast.InitialStates(castValue); err != nil {
		problems = append(problems, err.Error())
	} else if _, err := ResolveStates(data, initial); err != nil {
		problems = append(problems, err.Error())
	}
	return problems, nil
}

// referenceKnown — истинна ли запись references[ref]; references, равное null или отсутствующее, — TypeError.
func referenceKnown(references, key any) (bool, error) {
	if dynvalue.IsNullish(references) {
		_, err := dynvalue.Prop(references, dynvalue.ToString(key))
		return false, err
	}
	return dynvalue.Truthy(dynvalue.GetKey(references, key)), nil
}

// trimmedText — строка без крайних пробелов; не-строка — TypeError.
func trimmedText(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", &dynvalue.TypeError{Message: name + ": ожидается строка"}
	}
	return dynvalue.Trim(text), nil
}

// DerivedFromProblems — проверка derived_from (то же правило, что sceneregistry.DerivedFromProblems): производный план
// ссылается объектом {"shot": "Mxx"} на существующий план с собственной генерацией. Отсутствующее
// поле означает обычный план.
func DerivedFromProblems(scenes []any) ([]string, error) {
	// Поиск плана по коду: при повторе кода побеждает последний план.
	find := func(id any) (any, bool) {
		for index := len(scenes) - 1; index >= 0; index-- {
			if dynvalue.StrictEqual(dynvalue.Get(scenes[index], "id"), id) {
				return scenes[index], true
			}
		}
		return nil, false
	}
	problems := []string{}
	for _, scene := range scenes {
		value := dynvalue.Get(scene, "derived_from")
		if value == dynvalue.Undefined {
			continue
		}
		sid := dynvalue.ToString(dynvalue.Get(scene, "id"))
		var source any
		if object, ok := dynvalue.AsObject(value); ok {
			keys := object.Keys()
			if len(keys) == 1 && keys[0] == "shot" {
				source = object.Value("shot")
			}
		}
		text, isString := source.(string)
		switch {
		case !isString || !sceneID.MatchString(text):
			problems = append(problems, textDerivedInvalidShape(sid))
		case dynvalue.StrictEqual(source, dynvalue.Get(scene, "id")):
			problems = append(problems, TextDerivedSelfReference(sid))
		default:
			origin, found := find(source)
			if !found {
				problems = append(problems, textDerivedUnknownSource(sid, text))
			} else if dynvalue.Get(origin, "derived_from") != dynvalue.Undefined {
				problems = append(problems, textDerivedChainedSource(sid, text))
			}
		}
	}
	return problems, nil
}

// staticShotProblems — проверка необязательного static_shot. План «Сборка из опор» собирается из опор-
// состояний без генерации видео, поэтому он несовместим с липсинком (нужна генерация с голосом) и с
// производным планом (тот собирается из клипа другого плана). Отсутствующее поле — обычный план.
func staticShotProblems(sid string, scene any) []string {
	value := dynvalue.Get(scene, "static_shot")
	if value == dynvalue.Undefined {
		return nil
	}
	static, ok := value.(bool)
	switch {
	case !ok:
		return []string{textStaticShotInvalid(sid)}
	case !static:
		return nil
	case dynvalue.Get(scene, "lipsync") == true:
		return []string{textStaticShotLipsync(sid)}
	case dynvalue.Get(scene, "derived_from") != dynvalue.Undefined:
		return []string{textStaticShotDerived(sid)}
	}
	return nil
}

// valueSet — множество значений из JSON (сравнение SameValueZero; NaN в JSON не встречается).
type valueSet struct{ items []any }

func (s *valueSet) has(value any) bool {
	for _, item := range s.items {
		if dynvalue.StrictEqual(item, value) {
			return true
		}
	}
	return false
}
func (s *valueSet) add(value any) {
	if !s.has(value) {
		s.items = append(s.items, value)
	}
}
