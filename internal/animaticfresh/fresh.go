// Package animaticfresh проверяет фактические входы аниматика без заданий и записи проекта.
// Общие условия используются страницей аниматика и производными представлениями.
package animaticfresh

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/projectfile"
	"songframe/internal/sceneregistry"
	"songframe/internal/shoteffects"
	"songframe/internal/toolrt"
)

var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Диагностика снимка проекта различает отсутствие и расхождение данных.
const (
	TextProjectInputsMissing = "В манифесте аниматика отсутствует обязательное поле project_inputs; пересоберите аниматик."
	TextProjectInputsChanged = "Значимые поля plan/project.json изменены или snapshot project_inputs повреждён; нужна пересборка аниматика."
)

// TextInputHashMissing отмечает отсутствие пригодного отпечатка файла в сборке.
func TextInputHashMissing(name string) string {
	return "Нет сохранённого хеша входа " + name + ": пересоберите аниматик для проверки свежести."
}

// TextInputChanged указывает путь изменённого или недоступного файла.
func TextInputChanged(name string) string {
	return "Вход аниматика изменён или отсутствует: " + name + ". Нужна пересборка."
}

// TextShotInputMissing отмечает план без пути материала в манифесте.
func TextShotInputMissing(shot any) string {
	return dynvalue.ToString(shot) + ": в манифесте нет входного файла; нужна пересборка."
}

// TextAcceptedEditChanged указывает на расхождение выбранного монтажа с собранным.
func TextAcceptedEditChanged(shot any) string {
	return dynvalue.ToString(shot) + ": выбранный принятый монтаж изменился после сборки; нужна пересборка."
}

// TextAcceptedEditAdded отмечает замену карточки принятым монтажом.
func TextAcceptedEditAdded(shot any) string {
	return dynvalue.ToString(shot) + ": вместо карточки появился принятый монтаж; нужна пересборка."
}

// TextKeyframesChanged сообщает о смене выбранных опор с момента сборки.
func TextKeyframesChanged(shot any) string {
	return dynvalue.ToString(shot) + ": выбор принятых опор изменился после сборки; нужна пересборка."
}

// TextKeyframeSourcesMissing отличает отсутствие сведений об опорах от смены выбора.
func TextKeyframeSourcesMissing(shot any) string {
	return dynvalue.ToString(shot) + ": нет сведений об исходных опорах старой сборки; пересоберите аниматик."
}

// TextReferencePathMissing указывает план и референс без пути в сценарии.
func TextReferencePathMissing(shot, id any) string {
	return dynvalue.ToString(shot) + ": нет пути референса " + dynvalue.ToString(id) + "; нужна пересборка."
}

// Fresh проверяет тот же сохранённый реестр, итоговый MP4 и входы, что страница аниматика.
// Отсутствие итогового файла считается устареванием, даже если его отпечаток остался в манифесте.
func Fresh(project string, manifest *dynvalue.Object) (bool, error) {
	saved := manifest.Value("scene_registry_sha256")
	current, err := sceneregistry.AnimaticDigestFile(filepath.Join(project, "plan", "scenes.json"))
	if err != nil || !dynvalue.StrictEqual(saved, current) {
		return false, nil
	}
	video := manifest.Value("video_file")
	if !dynvalue.Truthy(video) {
		return false, nil
	}
	name, err := dynvalue.PathArg("path", video)
	if err != nil {
		return false, err
	}
	if !dynvalue.Exists(filepath.Join(project, "plan", "animatic", "latest", name)) {
		return false, nil
	}
	problems, err := InputProblems(project, manifest)
	return len(problems) == 0 && err == nil, err
}

// readJSON читает вход без изменения проекта; повреждённый или отсутствующий документ даёт nil.
func readJSON(path string) any {
	value, _ := dynvalue.ReadJSONFile(path)
	return value
}

// projectPath — путь входа внутри проекта или "" для абсолютного и выходящего за проект.
func projectPath(project string, name any) (string, error) {
	text, err := dynvalue.PathArg("paths[1]", name)
	if err != nil {
		return "", err
	}
	// Разделители сохранённой квитанции не зависят от ОС, на которой читают проект.
	text = strings.ReplaceAll(text, `\`, "/")
	path := dynvalue.Resolve(project, text)
	local := dynvalue.Relative(project, path)
	if dynvalue.IsAbs(text) || local == ".." || strings.HasPrefix(local, ".."+string(filepath.Separator)) {
		return "", nil
	}
	return path, nil
}

// digestOf — кэшированный SHA-256 файла (filedigest.File) как значение JSON: строка или null.
func digestOf(path string) any {
	if digest, ok := filedigest.File(path); ok {
		return digest
	}
	return nil
}

// toSlash — `.split(sep).join('/')`.
func toSlash(path string) string {
	return strings.ReplaceAll(path, string(filepath.Separator), "/")
}

// InputProblems — animaticInputProblems: сверка source_hashes, project_inputs, принятых монтажей,
// выбранных опор и референсов карточек. Результат без повторов, в порядке первого появления.
func InputProblems(project string, manifest *dynvalue.Object) ([]string, error) {
	var problems []string
	sources := dynvalue.Coalesce(manifest.Value("source_hashes"), dynvalue.NewObject())
	checkWith := func(name, digest any, read func(string) (string, bool)) error {
		path, err := projectPath(project, name)
		if err != nil {
			return err
		}
		text, isString := digest.(string)
		label := dynvalue.ToString(name)
		if !isString || !sha256Pattern.MatchString(text) {
			problems = append(problems, TextInputHashMissing(label))
			return nil
		}
		if path == "" {
			problems = append(problems, TextInputChanged(label))
			return nil
		}
		if actual, ok := read(path); !ok || actual != text {
			problems = append(problems, TextInputChanged(label))
		}
		return nil
	}
	check := func(name, digest any) error { return checkWith(name, digest, filedigest.File) }
	in := func(key any) (bool, error) { return dynvalue.HasProperty(sources, key) }
	currentProject := readJSON(filepath.Join(project, "plan", "project.json"))
	if !manifest.Has("project_inputs") {
		problems = append(problems, TextProjectInputsMissing)
	} else if !projectInputsMatch(manifest.Value("project_inputs"), currentProject) {
		problems = append(problems, TextProjectInputsChanged)
	}
	entries, err := dynvalue.Entries(sources)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if err := check(entry.Key, entry.Value); err != nil {
			return nil, err
		}
	}
	audio := manifest.Value("source_audio")
	name := dynvalue.Coalesce(audio, "source/track.mp3")
	found, err := in(name)
	if err != nil {
		return nil, err
	}
	if !found {
		var digest any = dynvalue.Undefined
		if dynvalue.StrictEqual(name, audio) {
			digest = manifest.Value("source_audio_sha256")
		}
		if err := check(name, digest); err != nil {
			return nil, err
		}
	}
	receipt := readJSON(filepath.Join(project, "plan", "animatic", "cards", "manifest.json"))
	registry := readJSON(filepath.Join(project, "plan", "scenes.json"))
	// Список участников нужен только при отсутствии записи в карте файлов.
	castForCards := sync.OnceValues(func() (sceneregistry.CastContext, error) { return sceneregistry.CastFor(project) })
	// fps — частота проекта; неизвестная (повреждённый plan/project.json уже отмечен выше) не
	// даёт ложных расхождений принятого монтажа.
	fps := projectfile.FPS(project)
	shots, _ := dynvalue.AsArray(manifest.Value("shots"))
	for _, shot := range shots {
		shotID := dynvalue.Get(shot, "id")
		path := dynvalue.Get(shot, "path")
		if !dynvalue.Truthy(path) {
			problems = append(problems, TextShotInputMissing(shotID))
			continue
		}
		if found, err := in(path); err != nil {
			return nil, err
		} else if !found {
			if err := check(path, dynvalue.Get(shot, "sha256")); err != nil {
				return nil, err
			}
		}
		last := dynvalue.Get(shot, "path_last")
		if dynvalue.Truthy(last) {
			if found, err := in(last); err != nil {
				return nil, err
			} else if !found {
				if err := check(last, dynvalue.Get(shot, "sha256_last")); err != nil {
					return nil, err
				}
			}
		}
		id, err := dynvalue.PathArg("path", shotID)
		if err != nil {
			return nil, err
		}
		assetPath := filepath.Join(project, "assets", "shots", id, "manifest.json")
		asset := readJSON(assetPath)
		if dynvalue.StrictEqual(dynvalue.Get(shot, "media"), "video") {
			edit := dynvalue.Get(asset, "accepted_edit")
			var selected any = nil
			if videoPath := dynvalue.GetPath(edit, "video", "path"); dynvalue.Truthy(videoPath) {
				text, err := dynvalue.PathArg("paths[1]", videoPath)
				if err != nil {
					return nil, err
				}
				selected = toSlash(dynvalue.Relative(project, dynvalue.Resolve(filepath.Dir(assetPath), text)))
			}
			digest := dynvalue.GetPath(edit, "video", "sha256")
			// Свежий эффект плана заменяет в монтаже принятое видео (shoteffects.MontageVideo).
			if id, ok := shotID.(string); ok {
				if video, err := shoteffects.MontageVideo(project, id); err == nil && video.Effect {
					selected, digest = video.Path, video.SHA256
				}
			}
			expected := dynvalue.Coalesce(dynvalue.GetKey(sources, path), dynvalue.Get(shot, "sha256"))
			if !dynvalue.StrictEqual(dynvalue.Get(asset, "shot"), shotID) || !dynvalue.StrictEqual(selected, path) ||
				!dynvalue.StrictEqual(digest, expected) ||
				(fps != 0 && !dynvalue.StrictEqual(dynvalue.Get(edit, "fps"), fps)) || !dynvalue.StrictEqual(dynvalue.Get(edit, "frames"), dynvalue.Get(shot, "frames")) {
				problems = append(problems, TextAcceptedEditChanged(shotID))
			}
			continue
		}
		if dynvalue.Exists(assetPath) {
			problems = append(problems, TextAcceptedEditAdded(shotID))
			continue
		}
		selectedFrames, err := selectFrames(project, id)
		if err != nil {
			return nil, err
		}
		entry := dynvalue.GetKey(dynvalue.Get(receipt, "cards"), shotID)
		receiptMatches := dynvalue.StrictEqual(dynvalue.Get(receipt, "registry_sha256"), manifest.Value("scene_registry_sha256")) &&
			dynvalue.StrictEqual(dynvalue.Get(entry, "sha256"), dynvalue.Coalesce(dynvalue.GetKey(sources, path), dynvalue.Get(shot, "sha256"))) &&
			(!dynvalue.Truthy(last) || dynvalue.StrictEqual(dynvalue.GetPath(entry, "last", "sha256"),
				dynvalue.Coalesce(dynvalue.GetKey(sources, last), dynvalue.Get(shot, "sha256_last"))))
		var fromReceipt any = dynvalue.Undefined
		if receiptMatches {
			fromReceipt = dynvalue.Get(entry, "keyframes")
		}
		recorded := dynvalue.Coalesce(dynvalue.Coalesce(dynvalue.Get(shot, "keyframes"), fromReceipt), nil)
		left, err := normalizeFrames(selectedFrames)
		if err != nil {
			return nil, err
		}
		right, err := normalizeFrames(recorded)
		if err != nil {
			return nil, err
		}
		if dynvalue.Stringify(left) != dynvalue.Stringify(right) {
			problems = append(problems, TextKeyframesChanged(shotID))
		}
		if dynvalue.StrictEqual(dynvalue.Get(shot, "media"), "keyframes") && !dynvalue.Truthy(recorded) {
			problems = append(problems, TextKeyframeSourcesMissing(shotID))
		}
		frames, _ := dynvalue.AsArray(recorded)
		for _, frame := range frames {
			framePath := dynvalue.Get(frame, "path")
			found, err := in(framePath)
			if err != nil {
				return nil, err
			}
			if !found {
				if err := check(framePath, dynvalue.Get(frame, "sha256")); err != nil {
					return nil, err
				}
			}
		}
		if recorded == nil {
			references, err := shotReferences(shot)
			if err != nil {
				return nil, err
			}
			for _, id := range references {
				reference := dynvalue.GetKey(dynvalue.Get(registry, "references"), id)
				if reference == dynvalue.Undefined {
					cast, err := castForCards()
					if err != nil {
						return nil, err
					}
					entity, _ := cast.Participants.Value(dynvalue.ToString(id)).(*toolrt.Dict)
					if entity != nil && !toolrt.Truthy(entity.Value("images")) {
						continue
					}
				}
				name := dynvalue.Get(reference, "path")
				if !dynvalue.Truthy(name) {
					problems = append(problems, TextReferencePathMissing(shotID, id))
					continue
				}
				found, err := in(name)
				if err != nil {
					return nil, err
				}
				if !found {
					var digest any = dynvalue.Undefined
					if receiptMatches {
						digest = dynvalue.GetKey(dynvalue.Get(receipt, "reference_hashes"), name)
					}
					if err := check(name, digest); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if videoFile := manifest.Value("video_file"); dynvalue.Truthy(videoFile) {
		if err := checkWith("plan/animatic/latest/"+dynvalue.ToString(videoFile), manifest.Value("video_sha256"), filedigest.FileCurrent); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	unique := []string{}
	for _, problem := range problems {
		if !seen[problem] {
			seen[problem] = true
			unique = append(unique, problem)
		}
	}
	return unique, nil
}

// shotReferences — участники кадра без повторов и «—». Отдельное назначение
// главного объекта за пределами кадра не добавляет изображения на карточку.
func shotReferences(shot any) ([]any, error) {
	list := dynvalue.Coalesce(dynvalue.Coalesce(dynvalue.Get(shot, "references"), dynvalue.Get(shot, "refs")), &dynvalue.Array{})
	items, err := dynvalue.Iterate(list)
	if err != nil {
		return nil, err
	}
	seen := map[any]bool{}
	var result []any
	for _, id := range items {
		if !dynvalue.Truthy(id) || dynvalue.StrictEqual(id, "—") || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	return result, nil
}

// normalizeFrames — сравнимый вид списка опор: поля id, role, time_seconds, path, sha256 в этом
// порядке; null остаётся null. Не-массив и пустой элемент списка — TypeError.
func normalizeFrames(frames any) (any, error) {
	if dynvalue.IsNullish(frames) {
		return nil, nil
	}
	items, ok := dynvalue.AsArray(frames)
	if !ok {
		return nil, &dynvalue.TypeError{Message: "frames: ожидается список"}
	}
	result := &dynvalue.Array{Items: make([]any, len(items))}
	for index, frame := range items {
		if dynvalue.IsNullish(frame) {
			if frame == nil {
				return nil, &dynvalue.TypeError{Message: "нет поля 'id': значение null"}
			}
			return nil, &dynvalue.TypeError{Message: "нет поля 'id': значение отсутствует"}
		}
		object := dynvalue.NewObject()
		for _, key := range []string{"id", "role", "time_seconds", "path", "sha256"} {
			value := dynvalue.Get(frame, key)
			// Путь опоры сравнивается одинаково для обеих ОС; остальные поля и неверные типы сохраняются.
			if text, ok := value.(string); key == "path" && ok {
				value = strings.ReplaceAll(text, `\`, "/")
			}
			object.Set(key, value)
		}
		result.Items[index] = object
	}
	return result, nil
}

// selectFrames выбирает опоры плана так же, как approved_keyframes в update_scene_views: первая
// подходящая очередь plan/awaiting/<план>, затем рабочие пакеты plan/batches в порядке имён.
// Подходит workflow текущей постановки этого плана, не принятый, со всеми утверждёнными
// и существующими опорами; неизвестный текущий отпечаток не создаёт дополнительного отказа.
func selectFrames(project, shot string) (any, error) {
	current := acceptance.CurrentShotFingerprint(project, shot)
	batches := filepath.Join(project, "plan", "batches")
	candidates := []string{filepath.Join(project, "plan", "awaiting", shot, "workflow.json")}
	if dynvalue.Exists(batches) {
		entries, err := dynvalue.ReadDir(batches)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		sort.SliceStable(names, func(i, j int) bool { return dynvalue.LessUTF16(names[i], names[j]) })
		for _, name := range names {
			candidates = append(candidates, filepath.Join(batches, name, "workflow.json"))
		}
	}
	for _, path := range candidates {
		workflow := readJSON(path)
		keyframes, isArray := dynvalue.AsArray(dynvalue.Get(workflow, "keyframes"))
		if !dynvalue.StrictEqual(dynvalue.Get(workflow, "shot"), shot) || dynvalue.StrictEqual(dynvalue.Get(workflow, "stage"), "accepted") ||
			!isArray || len(keyframes) == 0 {
			continue
		}
		// Свежесть сравнивает те же опоры, что карточки: согласование прежней постановки
		// не переносится на новую, а неизвестная постановка не меняет прежние правила чтения.
		if current != "" && !dynvalue.StrictEqual(dynvalue.Get(workflow, "scene_sha256"), current) {
			continue
		}
		approved := true
		for _, frame := range keyframes {
			if _, err := dynvalue.Prop(frame, "approved"); err != nil {
				return nil, err
			}
			if !dynvalue.Truthy(dynvalue.Get(frame, "approved")) || !dynvalue.Truthy(dynvalue.Get(frame, "path")) {
				approved = false
				break
			}
			text, err := dynvalue.PathArg("paths[1]", dynvalue.Get(frame, "path"))
			if err != nil {
				return nil, err
			}
			if digestOf(dynvalue.Resolve(filepath.Dir(path), text)) == nil {
				approved = false
				break
			}
		}
		if !approved {
			continue
		}
		result := &dynvalue.Array{}
		for _, frame := range keyframes {
			full := dynvalue.Resolve(filepath.Dir(path), dynvalue.Get(frame, "path").(string))
			object := dynvalue.NewObject()
			object.Set("id", dynvalue.Get(frame, "id"))
			object.Set("role", dynvalue.Get(frame, "role"))
			object.Set("time_seconds", dynvalue.Get(frame, "time_seconds"))
			object.Set("path", toSlash(dynvalue.Relative(project, full)))
			object.Set("sha256", digestOf(full))
			result.Items = append(result.Items, object)
		}
		return result, nil
	}
	return nil, nil
}

// projectInputsMatch — animaticProjectInputsMatch: снимок project_inputs содержит ровно строковые
// name и animatic_video текущего plan/project.json.
func projectInputsMatch(snapshot, project any) bool {
	name, nameOK := dynvalue.Get(project, "name").(string)
	video, videoOK := dynvalue.Get(project, "animatic_video").(string)
	object, ok := dynvalue.AsObject(snapshot)
	if !dynvalue.IsRecord(project) || !nameOK || !videoOK || !ok || object.Len() != 2 {
		return false
	}
	return dynvalue.StrictEqual(object.Value("name"), name) && dynvalue.StrictEqual(object.Value("animatic_video"), video)
}
