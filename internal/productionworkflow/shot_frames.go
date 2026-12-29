package productionworkflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediacmd"
	"songframe/internal/shotworkflow"
)

// Кадры других планов для сверки непрерывности описания. Врезка непрерывности передаёт состояние
// словами, а совпадение планировки, позы и света по словам не проверить: агенту описания нужны
// сами кадры уже принятых планов. Генератору можно передать только выбранные референсы опор.
//
// Нужен ли кадр, по реестру однозначно не определить: state_from — сюжетная связь, а не
// визуальная (жёсткая склейка в другое место тоже имеет предшественника), а упоминание плана в
// continuity бывает и контрастом. Поэтому приложение отбирает кандидатов строгими правилами
// (shotFrames), а решение, использовать ли кадр, принимает агент по тексту continuity.
//
// Кадры берутся из принятого монтажа плана (accepted_edit.video — ровно окно на шкале
// клипа): последний кадр — тот, после которого идёт склейка. Агенту описания уходят уменьшенные
// JPEG-вложения из каталога состояния; в пакет попытки (<пакет>/continuity/<план>-<first|last>.png)
// полноразмерный кадр извлекается только при применении описания, если его назвала опора.

// shotFramesLimit — сколько кадров описание может использовать как референсы.
const shotFramesLimit = 6

// frameTimeout — предел одного запуска FFmpeg на кадр.
const frameTimeout = 2 * time.Minute

// shotMention — ID плана в тексте continuity (производный план — с суффиксом .N).
var shotMention = regexp.MustCompile(`M\d{2}(?:\.\d+)?`)

// shotFrameFile — имя кадра в папке continuity пакета.
var shotFrameFile = shotworkflow.FrameName

// ShotFrame — кадр другого плана: Shot — ID плана, Position — first или last, Reason — откуда
// связь: state_from (сюжетный предшественник) или continuity (план назван в тексте).
type ShotFrame struct {
	Shot     string `json:"shot"`
	Position string `json:"position"`
	Reason   string `json:"reason"`
}

// path — путь кадра от проекта внутри пакета target.
func (f ShotFrame) path(project, target string) string {
	return rel(project, filepath.Join(target, "continuity", f.Shot+"-"+f.Position+".png"))
}

// shotFrameSet — отбор кадров других планов для описания: Frames — кандидаты для референсов,
// Missing — связанные планы без принятого видео, Dropped — кадры принятых планов, не вошедшие в
// предел shotFramesLimit. Выборка движения не расширяет этот список разрешённых файлов.
type shotFrameSet struct {
	// Путь фиксируется при отборе. Пока готовятся вложения, монтаж может смениться.
	videos     map[string]string
	motionShot string // Только принятый предшественник с фазой after.
	Frames     []ShotFrame
	Missing    []string
	Dropped    []ShotFrame
}

// DroppedShotFrames — ProductionDroppedShotFrames вида плана: Frames — кадры принятых планов сверх
// предела Limit для референсов. Просмотр движения не даёт права ссылаться на кадр в опоре.
type DroppedShotFrames struct {
	Limit  int         `json:"limit"`
	Frames []ShotFrame `json:"frames"`
}

// shotFrames — кадры других планов для описания плана shot. Правила отбора:
//   - сюжетный предшественник state_from (без поля — предыдущий план реестра, null — нет):
//     фаза after — последний кадр, before — первый, same — оба;
//   - планы, названные в continuity, только более ранние на шкале (ссылки вперёд описывают то, чего
//     ещё нет): первый и последний кадры;
//   - только принятые планы, без повторов, не больше shotFramesLimit, предшественник первым;
//     кадры сверх предела — в Dropped в том же порядке, чтобы отбор не был молчаливым.
func shotFrames(project, shot string) (shotFrameSet, error) {
	set := shotFrameSet{videos: make(map[string]string), Frames: []ShotFrame{}, Missing: []string{}, Dropped: []ShotFrame{}}
	scenes, err := readJSON(filepath.Join(project, "plan", "scenes.json"))
	if err != nil {
		return set, err
	}
	list, _ := dynvalue.AsArray(dynvalue.Get(scenes, "scenes"))
	index := slices.IndexFunc(list, func(item any) bool { return dynvalue.Get(item, "id") == shot })
	if index < 0 {
		return set, nil
	}
	scene := list[index]
	start := map[string]float64{}
	for _, item := range list {
		if id, ok := dynvalue.Get(item, "id").(string); ok {
			start[id] = dynvalue.ToNumber(dynvalue.Get(item, "start_frame"))
		}
	}
	add := func(source, reason string, positions ...string) {
		if _, known := start[source]; !known || source == shot {
			return
		}
		video := acceptance.ReadAcceptedVideo(project, source)
		if video == nil {
			if !slices.Contains(set.Missing, source) {
				set.Missing = append(set.Missing, source)
			}
			return
		}
		set.videos[source] = video.VideoPath
		for _, position := range positions {
			frame := ShotFrame{Shot: source, Position: position, Reason: reason}
			same := func(item ShotFrame) bool { return item.Shot == frame.Shot && item.Position == frame.Position }
			switch {
			case slices.ContainsFunc(set.Frames, same) || slices.ContainsFunc(set.Dropped, same):
			case len(set.Frames) < shotFramesLimit:
				set.Frames = append(set.Frames, frame)
			default:
				set.Dropped = append(set.Dropped, frame)
			}
		}
	}
	after := func(source string) {
		add(source, "state_from", "last")
		if set.videos[source] != "" {
			set.motionShot = source
		}
	}
	from := dynvalue.Get(scene, "state_from")
	switch {
	case from == dynvalue.Undefined:
		if index > 0 {
			if previous, ok := dynvalue.Get(list[index-1], "id").(string); ok {
				after(previous)
			}
		}
	case dynvalue.IsRecord(from):
		source, _ := dynvalue.Get(from, "scene").(string)
		switch dynvalue.Get(from, "phase") {
		case "before":
			add(source, "state_from", "first")
		case "same":
			add(source, "state_from", "first", "last")
		default:
			after(source)
		}
	default:
		if source, ok := from.(string); ok {
			after(source)
		}
	}
	if text, ok := dynvalue.Get(scene, "continuity").(string); ok {
		for _, bounds := range shotMention.FindAllStringIndex(text, -1) {
			// Следующая цифра означает другой, более длинный номер, а не упоминание плана.
			if bounds[1] < len(text) && text[bounds[1]] >= '0' && text[bounds[1]] <= '9' {
				continue
			}
			source := text[bounds[0]:bounds[1]]
			if begin, known := start[source]; known && begin < start[shot] {
				add(source, "continuity", "first", "last")
			}
		}
	}
	return set, nil
}

// extractFrame — кадр position принятого монтажа video в файл target (формат по расширению: PNG
// без потерь или JPEG). side > 0 — уменьшение до этой наибольшей стороны без увеличения.
// Последний кадр берётся с конца файла: FFmpeg перезаписывает target каждым кадром последней
// секунды, и остаётся последний. Иное position — время кадра в секундах («2.5»): поиск до входа
// берёт ближайший кадр к этому времени.
func extractFrame(ctx context.Context, video, position, target string, side int) error {
	args := []string{"-v", "error", "-nostdin", "-y"}
	switch position {
	case "first":
	case "last":
		args = append(args, "-sseof", "-1")
	default:
		args = append(args, "-ss", position)
	}
	args = append(args, "-i", video)
	if side > 0 {
		box := dynvalue.ToString(float64(side))
		args = append(args, "-vf", "scale="+box+":"+box+":force_original_aspect_ratio=decrease")
	}
	if position == "last" {
		args = append(args, "-update", "1")
	} else {
		args = append(args, "-frames:v", "1")
	}
	if strings.HasSuffix(target, ".jpg") {
		args = append(args, "-q:v", "3")
	}
	args = append(args, target)
	ctx, cancel := context.WithTimeout(ctx, frameTimeout)
	defer cancel()
	result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), args...)
	if err != nil {
		return err
	}
	if result.Code != 0 || !dynvalue.Exists(target) {
		return errors.New(dynvalue.Trim(mediacmd.Tail(result.Stderr, 600)))
	}
	return nil
}

// attachmentsDir — папка вложений кадров задания описания плана shot в каталоге состояния.
// Одна на план: у плана одновременно не больше одного предложения, а агент читает вложения по
// пути, пока работает (Codex получает пути, а не байты).
func (w *Workflow) attachmentsDir(project, shot string) (string, error) {
	directory := w.attachmentsPath(project, shot)
	if err := os.RemoveAll(directory); err != nil {
		return "", err
	}
	return directory, os.MkdirAll(directory, 0o777)
}

// attachmentsPath — путь папки вложений плана shot без каких-либо изменений на диске: чтение вида
// не должно очищать вложения, которые ещё читает агент.
func (w *Workflow) attachmentsPath(project, shot string) string {
	base := w.options.LocalDir
	if base == "" {
		base = os.TempDir()
	}
	sum := sha256.Sum256([]byte(project + "\x00" + shot))
	return filepath.Join(base, "production-shot-frames", hex.EncodeToString(sum[:8]))
}

// withReferencePreviews — копия предложения описания «По референсам», где каждой картинке
// after.references добавлен preview: абсолютный путь файла для миниатюры или "", если файла
// нет. Хранимая запись не меняется: пути машины в неё не попадают. Обычная картинка — файл
// проекта; кадр другого плана — файл пакета, если он уже извлечён (применение описания), иначе
// уменьшенный JPEG из вложений задания описания. Остальные предложения возвращаются как есть.
func (w *Workflow) withReferencePreviews(project, shot string, proposal *dynvalue.Object) *dynvalue.Object {
	references, ok := dynvalue.AsArray(dynvalue.GetPath(proposal, "after", "references"))
	if proposal == nil || !ok || len(references) == 0 {
		return proposal
	}
	clone := proposal.Clone()
	after, _ := dynvalue.DeepClone(clone.Value("after")).(*dynvalue.Object)
	items, _ := dynvalue.AsArray(after.Value("references"))
	for _, item := range items {
		reference, isObject := item.(*dynvalue.Object)
		if !isObject {
			continue
		}
		path, _ := reference.Value("path").(string)
		reference.Set("preview", w.referencePreview(project, shot, path))
	}
	clone.Set("after", after)
	return clone
}

// referencePreview — абсолютный путь изображения для миниатюры референса path (от проекта); ""
// — файла нет нигде.
func (w *Workflow) referencePreview(project, shot, path string) string {
	file := filepath.Join(project, filepath.FromSlash(path))
	if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
		return file
	}
	if !isShotFramePath(path) {
		return ""
	}
	match := shotFrameFile.FindStringSubmatch(filepath.Base(filepath.FromSlash(path)))
	attachment := filepath.Join(w.attachmentsPath(project, shot), match[1]+"-"+match[2]+".jpg")
	if info, err := os.Stat(attachment); err == nil && info.Mode().IsRegular() {
		return attachment
	}
	return ""
}

// videoSample задаёт позицию для FFmpeg и время для агента. Последний кадр
// извлекается с конца файла, поскольку сама граница длительности уже за ним.
type videoSample struct {
	position, seek string
	seconds        float64
}

const videoSampleCount = 4

// videoSamples одинаково делит исходник правки и монтаж предшественника на три интервала.
func videoSamples(seconds float64) [videoSampleCount]videoSample {
	var samples [videoSampleCount]videoSample
	for i := range samples {
		share := float64(i) / float64(videoSampleCount-1)
		at := math.Round(seconds*share*100) / 100
		position, seek := "middle", dynvalue.ToFixed(at, 2)
		switch i {
		case 0:
			position, seek = "first", "first"
		case videoSampleCount - 1:
			position, seek = "last", "last"
		}
		samples[i] = videoSample{position, seek, at}
	}
	return samples
}

// relatedAttachments готовит изображения и их подписи в одном порядке.
// Для описания target задаёт пакет для путей референсов. Видеопромпту
// нужны только кадры стыка, без путей для копирования в пакет.
func (w *Workflow) relatedAttachments(ctx context.Context, directory string, dirErr error, project, target string, set shotFrameSet) ([]string, *dynvalue.Array, string) {
	images := []string{}
	entries := &dynvalue.Array{Items: []any{}}
	var problem string
	attach := func(shot string, sample videoSample, reason string) {
		entry := dynvalue.NewObject()
		entry.Set("shot", shot)
		entry.Set("position", sample.position)
		if sample.position == "middle" {
			entry.Set("seconds", sample.seconds)
		}
		if target != "" {
			entry.Set("reason", reason)
			if reason != "motion" {
				entry.Set("path", (ShotFrame{shot, sample.position, reason}).path(project, target))
			}
		}
		file := filepath.Join(directory, shot+"-"+sample.seek+".jpg")
		err := dirErr
		if err == nil {
			err = w.options.ExtractFrame(ctx, set.videos[shot], sample.seek, file, promptFrameSide)
		}
		if err == nil {
			images = append(images, file)
		} else if problem == "" {
			problem = textShotFramesFailed(err.Error())
		}
		entry.Set("attached", err == nil)
		entries.Items = append(entries.Items, entry)
	}
	motion := set.motionShot
	if motion != "" {
		var probe EditProbe
		err := dirErr
		if err == nil {
			probe, err = w.probeVideo(ctx, set.videos[motion])
		}
		if err != nil {
			// Длительность нужна только двум промежуточным фазам.
			problem = textShotFramesFailed(err.Error())
		}
		for _, sample := range videoSamples(probe.Seconds) {
			if err != nil && sample.position == "middle" {
				continue
			}
			reason := "motion"
			for _, frame := range set.Frames {
				if frame.Shot == motion && frame.Position == sample.position {
					reason = frame.Reason
					break
				}
			}
			attach(motion, sample, reason)
		}
	}
	for _, frame := range set.Frames {
		if frame.Shot == motion {
			continue
		}
		if target == "" && (frame.Reason != "state_from" || frame.Position != "last") {
			continue
		}
		attach(frame.Shot, videoSample{position: frame.Position, seek: frame.Position}, frame.Reason)
	}
	return images, entries, problem
}

// shotFramesTree сохраняет сведения об отсутствии монтажа и лимите референсов
// независимо от того, удалось ли подготовить все вложения.
func shotFramesTree(set shotFrameSet, frames *dynvalue.Array, problem string) *dynvalue.Object {
	value := dynvalue.NewObject()
	value.Set("frames", frames)
	value.Set("missing", stringsArray(set.Missing))
	if len(set.Dropped) > 0 {
		dropped := make([]any, len(set.Dropped))
		for index, frame := range set.Dropped {
			item := dynvalue.NewObject()
			item.Set("shot", frame.Shot)
			item.Set("position", frame.Position)
			item.Set("reason", frame.Reason)
			dropped[index] = item
		}
		value.Set("dropped", &dynvalue.Array{Items: dropped})
	}
	value.Set("problem", problem)
	return value
}

// isShotFramePath — путь кадра другого плана в папке continuity пакета (<пакет>/continuity/
// <план>-<first|last>.png). Какой именно пакет, проверяет allowedPaths задания.
func isShotFramePath(path string) bool {
	folder, name := filepath.Split(filepath.FromSlash(path))
	return filepath.Base(filepath.Clean(folder)) == "continuity" && shotFrameFile.MatchString(name)
}

// placeShotFrames — полноразмерные кадры других планов, которые назвали опоры плана keyframes
// (референсом или источником копии copyOf), в папке continuity пакета target. Файл с теми же
// байтами не перезаписывается. Путь кадра проверен при разборе ответа (allowedPaths задания),
// поэтому здесь разбирается только имя.
func (w *Workflow) placeShotFrames(ctx context.Context, project, target string, keyframes []any) error {
	return w.placeShotFrameOrigins(ctx, project, target, keyframes)
}

// shotFrameKind — вид подписи референса «кадр другого плана» в задании опор провайдера-агента.
const shotFrameKind = "shot_frame"

// addShotFrameEntities — подписи кадров других планов для задания опор провайдера-агента в
// entities (путь от проекта → подпись): ID — план, Name — понятное имя, Kind — shotFrameKind.
// Кадры ищутся среди referencePaths плана опор пакета.
func addShotFrameEntities(c *Context, entities map[string]mediaapi.ReferenceEntity) map[string]mediaapi.ReferenceEntity {
	if c.PackageDir == "" || c.FramePrompts == nil {
		return entities
	}
	folder := rel(c.Project, filepath.Join(c.PackageDir, "continuity")) + "/"
	for _, frame := range c.FramePrompts.Items {
		references, _ := dynvalue.AsArray(dynvalue.Get(frame, "referencePaths"))
		for _, reference := range references {
			text, _ := reference.(string)
			name, inside := strings.CutPrefix(text, folder)
			if match := shotFrameFile.FindStringSubmatch(name); inside && match != nil {
				entities[text] = mediaapi.ReferenceEntity{ID: match[1], Name: textShotFrameName(match[1], match[2]), Kind: shotFrameKind}
			}
		}
	}
	return entities
}
