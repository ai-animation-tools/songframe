package montage

import (
	"errors"
	"strings"

	"songframe/internal/dynvalue"
)

// checkedDraft — черновик после validate: сам объект, имя, музыка и участки по порядку.
type checkedDraft struct {
	object *dynvalue.Object
	name   string
	audio  *dynvalue.Object
	clips  []*dynvalue.Object
}

// validate проверяет форму и кадровые окна черновика без присвоения новых метаданных.
// Редактируемый режим сохраняет окна даже при противоречивой старой длине: они исправляются
// в редакторе. Полный режим требует версии всех источников, доступные файлы, известные планы,
// пригодные длины и музыкальный диапазон; фактические байты затем сверяет draftSources.
func validate(project string, value any, complete bool, view *View, checkFiles bool) (checkedDraft, error) {
	object, ok := dynvalue.AsObject(value)
	if !ok {
		return checkedDraft{}, errInvalidDraft
	}
	name, nameOK := object.Value("name").(string)
	audio, audioOK := dynvalue.AsObject(object.Value("audio"))
	clips, clipsOK := dynvalue.AsArray(object.Value("clips"))
	if !dynvalue.StrictEqual(object.Value("schema_version"), 1.0) || !nameOK || !audioOK || !clipsOK {
		return checkedDraft{}, errInvalidDraft
	}
	scenesSha, shaOK := object.Value("base_scenes_sha256").(string)
	snapshot, snapshotOK := dynvalue.AsObject(object.Value("base_manifest_sha256"))
	if !shaOK || !sha256Pattern.MatchString(scenesSha) || !snapshotOK {
		return checkedDraft{}, errSnapshotMissing
	}
	for _, scene := range snapshot.Keys() {
		sha, ok := snapshot.Value(scene).(string)
		if !shotPattern.MatchString(scene) || !ok || !sha256Pattern.MatchString(sha) {
			return checkedDraft{}, errors.New(textInvalidManifestSnapshot(scene))
		}
	}
	if _, err := projectPath(project, audio.Value("path"), checkFiles); err != nil {
		return checkedDraft{}, err
	}
	if _, err := sourceVersion(audio, complete); err != nil {
		return checkedDraft{}, err
	}
	start, end := audio.Value("start_frame"), audio.Value("end_frame_exclusive")
	if !isFrame(start) || !isFrame(end) || end.(float64) < start.(float64) {
		return checkedDraft{}, errInvalidAudioBounds
	}
	result := checkedDraft{object: object, name: name, audio: audio}
	scenes, ids := map[string]bool{}, map[string]bool{}
	total := 0.0
	for _, item := range clips {
		clip, ok := dynvalue.AsObject(item)
		var id, scene string
		if ok {
			id, _ = clip.Value("id").(string)
			scene, _ = clip.Value("scene").(string)
		}
		_, idString := dynvalue.Get(item, "id").(string)
		_, sceneString := dynvalue.Get(item, "scene").(string)
		if !ok || !idString || id == "" || ids[id] || !sceneString || !shotPattern.MatchString(scene) || scenes[scene] {
			return checkedDraft{}, errDuplicateClip
		}
		ids[id], scenes[scene] = true, true
		kind := clip.Value("kind")
		if !dynvalue.StrictEqual(kind, "video") && !dynvalue.StrictEqual(kind, "card") {
			return checkedDraft{}, errors.New(textUnknownClipKind(scene))
		}
		if _, err := projectPath(project, clip.Value("path"), checkFiles); err != nil {
			return checkedDraft{}, err
		}
		expected, err := sourceVersion(clip, complete)
		if err != nil {
			return checkedDraft{}, err
		}
		first, last := clip.Value("source_start_frame"), clip.Value("source_end_frame_exclusive")
		if !isFrame(first) || !isFrame(last) || last.(float64) <= first.(float64) {
			return checkedDraft{}, errors.New(textInvalidClipBounds(scene))
		}
		frames := clip.Value("source_frames")
		if frames != nil && (!isFrame(frames) || frames.(float64) == 0) {
			return checkedDraft{}, errors.New(textInvalidSourceLength(scene))
		}
		if kind == "card" && first.(float64) != 0 {
			return checkedDraft{}, errors.New(textInvalidCardStart(scene))
		}
		path := clip.Value("path")
		limit := frames
		sourceFound := false
		if view != nil {
			// После переобрезки прежний файл и его версия остаются на диске,
			// но этот участок уже не предлагается для выбора.
			for _, source := range view.Sources {
				if dynvalue.StrictEqual(path, source.Path) && source.Scene == scene && dynvalue.StrictEqual(kind, source.Kind) && strings.EqualFold(expected, source.Sha256) {
					sourceFound = true
					if source.Frames != nil {
						limit = *source.Frames
					}
					break
				}
			}
		}
		// Редактируемый черновик сохраняет собственную длину и версию: текущий манифест
		// не обогащает исчезнувший либо изменённый материал новыми метаданными.
		if bound, ok := number(limit); complete && ok && kind == "video" && last.(float64) > bound {
			return checkedDraft{}, errors.New(textSourceBoundsExceeded(scene))
		}
		if complete {
			found := false
			for _, item := range view.Scenes {
				found = found || item.ID == scene
			}
			if !found {
				return checkedDraft{}, errors.New(textSceneMissing(scene))
			}
			if !sourceFound {
				return checkedDraft{}, sourceChanged(path.(string))
			}
		}
		total += last.(float64) - first.(float64)
		if !dynvalue.IsSafeInteger(total) {
			return checkedDraft{}, errTotalLengthExceeded
		}
		result.clips = append(result.clips, clip)
	}
	if complete {
		if len(clips) == 0 || total != end.(float64)-start.(float64) {
			return checkedDraft{}, errLengthMismatch
		}
		if view.TrackPath == nil || !dynvalue.StrictEqual(audio.Value("path"), *view.TrackPath) {
			return checkedDraft{}, errAudioChanged
		}
		if view.Duration != nil && dynvalue.IsFinite(*view.Duration) && end.(float64) > secondsToFrames(*view.Duration, view.FPS) {
			return checkedDraft{}, errAudioBoundsExceeded
		}
	}
	return result, nil
}
