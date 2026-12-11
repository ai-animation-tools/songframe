package animatic

import (
	"math"
	"os"
	"path/filepath"

	"songframe/internal/dynvalue"
	"songframe/internal/sceneregistry"
)

// View — AnimaticView контракта (frontend/src/shared/types.ts): сборка latest, её планы для
// плеера, свежесть карточек и проблемы. Самостоятельная проба не читает и не пишет
// решения о готовности проекта и планов.
type View struct {
	Built      *Built   `json:"built"`
	Shots      []Shot   `json:"shots"`
	CardsFresh bool     `json:"cardsFresh"`
	Problems   []string `json:"problems"`
}

// Built — сведения о собранном аниматике. Пути абсолютные (текущий сеанс, не формат хранения).
type Built struct {
	VideoPath    *string `json:"videoPath"`
	ManifestPath string  `json:"manifestPath"`
	VideoSha256  *string `json:"videoSha256"`
	Duration     float64 `json:"duration"`
	TotalFrames  float64 `json:"totalFrames"`
	// BuiltAt — время изменения манифеста в ISO 8601 (UTC, миллисекунды, суффикс Z).
	BuiltAt string `json:"builtAt"`
	// Fresh — сборка сделана по текущему plan/scenes.json и фактическим входам.
	Fresh  bool   `json:"fresh"`
	Counts Counts `json:"counts"`
}

// Counts — число планов по виду входа.
type Counts struct {
	Video     int `json:"video"`
	Cards     int `json:"cards"`
	Keyframes int `json:"keyframes"`
}

// Shot — AnimaticShot: план собранного аниматика (глава плеера) с путями карточек.
type Shot struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Original      string  `json:"original"`
	Sequence      string  `json:"sequence"`
	SequenceTitle string  `json:"sequenceTitle"`
	Start         float64 `json:"start"`
	End           float64 `json:"end"`
	Frames        float64 `json:"frames"`
	Action        string  `json:"action"`
	Camera        string  `json:"camera"`
	Lipsync       bool    `json:"lipsync"`
	Media         string  `json:"media"`
	// CardPath — абсолютный путь карточки для планов без клипа.
	CardPath     *string `json:"cardPath"`
	LastCardPath *string `json:"lastCardPath"`
}

// text — строковое поле DTO из значения манифеста. Контракт строгий: повреждённый манифест не
// должен передать в renderer число или отсутствующее значение, поэтому null и отсутствие дают
// «», остальные значения — их строковый вид dynvalue.ToString.
func text(value any) string {
	if dynvalue.IsNullish(value) {
		return ""
	}
	return dynvalue.ToString(value)
}

// textPointer — строковое поле string | null контракта.
func textPointer(value any) *string {
	if dynvalue.IsNullish(value) {
		return nil
	}
	result := dynvalue.ToString(value)
	return &result
}

// number — числовое значение поля (dynvalue.ToNumber, отсутствие и null — 0). JSON Wails не
// переносит NaN и бесконечности, поэтому для повреждённого значения отдаётся 0.
func number(value any) float64 {
	result := dynvalue.ToNumber(dynvalue.Coalesce(value, 0.0))
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return 0
	}
	return result
}

// ViewAnimatic читает latest, проверяет свежесть по реестру и фактическим входам
// (inputProblems), собирает список планов для плеера и состояние принятия. Ничего не пишет;
// ошибка — повреждённый манифест (например, план null или нестроковый путь карточки).
func ViewAnimatic(project string) (View, error) {
	result, _, err := inspect(project)
	return result, err
}

// inspect — общая диагностика самостоятельной пробы: вид страницы и свежесть её материалов.
func inspect(project string) (View, State, error) {
	view := View{Shots: []Shot{}, Problems: []string{}}
	state := State{}
	manifestPath := filepath.Join(project, "plan", "animatic", "latest", "manifest.json")
	manifest := readJSON(manifestPath)
	registry, hasRegistry := scenesDigest(filepath.Join(project, "plan", "scenes.json"))
	cards := readJSON(filepath.Join(project, "plan", "animatic", "cards", "manifest.json"))
	view.CardsFresh = dynvalue.Truthy(cards) && hasRegistry && dynvalue.StrictEqual(dynvalue.Get(cards, "registry_sha256"), registry)
	if !hasRegistry {
		view.Problems = append(view.Problems, scenarioRequired)
	}
	var videoSha any = nil
	fresh := false
	if shots, ok := dynvalue.AsArray(dynvalue.Get(manifest, "shots")); ok && dynvalue.Truthy(manifest) {
		videoFile := dynvalue.Get(manifest, "video_file")
		var videoPath *string
		if dynvalue.Truthy(videoFile) {
			name, err := dynvalue.PathArg("path", videoFile)
			if err != nil {
				return View{}, State{}, err
			}
			path := filepath.Join(project, "plan", "animatic", "latest", name)
			if dynvalue.Exists(path) {
				videoPath = &path
			}
		}
		if videoPath == nil {
			view.Problems = append(view.Problems, videoMissing(videoFile))
		}
		list, err := shotList(project, shots)
		if err != nil {
			return View{}, State{}, err
		}
		view.Shots = list
		inputs, err := inputProblems(project, manifest.(*dynvalue.Object))
		if err != nil {
			return View{}, State{}, err
		}
		view.Problems = append(view.Problems, inputs...)
		info, err := os.Stat(manifestPath)
		if err != nil {
			return View{}, State{}, dynvalue.FsError("stat", manifestPath, err)
		}
		sceneRegistry := dynvalue.Get(manifest, "scene_registry_sha256")
		fresh = hasRegistry && dynvalue.StrictEqual(sceneRegistry, registry) && videoPath != nil && len(inputs) == 0
		videoSha = dynvalue.Coalesce(dynvalue.Get(manifest, "video_sha256"), nil)
		built := &Built{
			VideoPath: videoPath, ManifestPath: manifestPath, VideoSha256: textPointer(videoSha),
			Duration: number(dynvalue.Get(manifest, "video_duration")), TotalFrames: number(dynvalue.Get(manifest, "total_frames")),
			BuiltAt: info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"), Fresh: fresh,
		}
		for _, shot := range list {
			switch shot.Media {
			case "video":
				built.Counts.Video++
			case "card":
				built.Counts.Cards++
			case "keyframes":
				built.Counts.Keyframes++
			}
		}
		view.Built = built
		state.Built = true
		if !hasRegistry || !dynvalue.StrictEqual(sceneRegistry, registry) {
			view.Problems = append(view.Problems, registryChanged)
		}
	} else if dynvalue.Exists(manifestPath) {
		view.Problems = append(view.Problems, manifestCorrupt)
	}
	state.Fresh = fresh
	state.CardsFresh = view.CardsFresh
	state.Problems = view.Problems
	return view, state, nil
}

// scenesDigest — отпечаток сценария для аниматика (sceneregistry.AnimaticDigestFile); false —
// сценария нет или он не читается.
func scenesDigest(path string) (string, bool) {
	digest, err := sceneregistry.AnimaticDigestFile(path)
	return digest, err == nil
}

// shotList — планы манифеста для плеера: значения по умолчанию, числа через Number и
// абсолютные пути карточек. Ошибки — обращение к id у null и нестроковый путь карточки.
func shotList(project string, shots []any) ([]Shot, error) {
	result := make([]Shot, 0, len(shots))
	for _, item := range shots {
		id, err := dynvalue.Prop(item, "id")
		if err != nil {
			return nil, err
		}
		media := dynvalue.Get(item, "media")
		shot := Shot{
			ID: text(id), Title: text(dynvalue.Coalesce(dynvalue.Get(item, "title"), id)),
			Original: text(dynvalue.Get(item, "original")), Sequence: text(dynvalue.Get(item, "sequence")),
			SequenceTitle: text(dynvalue.Get(item, "sequence_title")),
			Start:         number(dynvalue.Get(item, "start")), End: number(dynvalue.Get(item, "end")),
			Frames: number(dynvalue.Get(item, "frames")), Action: text(dynvalue.Get(item, "action")),
			Camera: text(dynvalue.Get(item, "camera")), Lipsync: dynvalue.Truthy(dynvalue.Get(item, "lipsync")),
			Media: text(dynvalue.Coalesce(media, "card")),
		}
		if path := dynvalue.Get(item, "path"); !dynvalue.StrictEqual(media, "video") && dynvalue.Truthy(path) {
			name, err := dynvalue.PathArg("path", path)
			if err != nil {
				return nil, err
			}
			card := filepath.Join(project, name)
			shot.CardPath = &card
		}
		if last := dynvalue.Get(item, "path_last"); dynvalue.StrictEqual(media, "keyframes") && dynvalue.Truthy(last) {
			name, err := dynvalue.PathArg("path", last)
			if err != nil {
				return nil, err
			}
			card := filepath.Join(project, name)
			shot.LastCardPath = &card
		}
		result = append(result, shot)
	}
	return result, nil
}
