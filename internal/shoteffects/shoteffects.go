// Package shoteffects — эффекты поверх принятого плана (свет, зерно, наезд и реверс из internal/effects):
// рецепт и производный ролик плана рядом с комплектом и единственная точка выбора видео плана для
// монтажа.
//
// Файлы плана Mxx — в assets/effects/Mxx/. recipe.json хранит три группы сведений:
//   - источник: путь и SHA-256 принятого видео комплекта;
//   - цепочку эффектов: заданные пользователем значения, версию эффекта
//     и полные значения параметров, с которыми сделан ролик;
//   - результат: частоту, число кадров, версию FFmpeg, путь и SHA-256 ролика video-<начало SHA>.mp4.
//
// У каждого ролика своё имя: новый результат не заменяет файл, который сейчас отдаёт плеер (в
// Windows открытый файл не заменить).
//
// Комплект assets/shots/Mxx, его платный оригинал и принятое video.mp4 эффект не меняет. Рецепт
// пишется только вместе с готовым роликом.
//
// Эффект свеж, пока совпадают:
//   - принятое видео комплекта;
//   - версии эффектов и полные параметры, пересчитанные по текущим значениям по умолчанию;
//   - сам ролик.
//
// Устаревший эффект в монтаж не идёт: MontageVideo тогда отдаёт чистое видео комплекта, а страница
// эффектов объясняет причину.
//
// Эффекты клипа общих настроек не имеют: у каждого плана своя цепочка, единство соседних планов
// достигается копированием параметров.
package shoteffects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/effects"
	"songframe/internal/filedigest"
	"songframe/internal/projectfs"
)

// SchemaVersion — версия формата recipe.json.
const SchemaVersion = 1

// Кадр принятого монтажа всегда 1920×1080 (приёмка приводит к нему любой оригинал).
const (
	Width  = 1920
	Height = 1080
)

const (
	recipeName   = "recipe.json"
	outputPrefix = "video-"
	// temporaryPattern — незаконченный ролик рендера: у каждого рендера своё имя, поэтому два
	// рендера одного плана не пишут в один файл и не публикуют чужой недописанный ролик.
	temporaryPattern = "render-*.tmp.mp4"
)

// Внешние операции отделены от публикации: её отказы проверяются на синтетических
// источниках без запуска декодера и кодировщика.
var (
	ffmpegVersion   = effects.FFmpegVersion
	renderVideo     = effects.Render
	openVideoSource = openSource
)

// Step — эффект цепочки, как его задаёт пользователь: идентификатор и заданные значения (остальные —
// по умолчанию).
type Step struct {
	Effect string             `json:"effect"`
	Given  map[string]float64 `json:"given"`
}

// AppliedStep — шаг рецепта после применения: версия эффекта и полные значения параметров.
type AppliedStep struct {
	Step
	Version int                `json:"version"`
	Params  map[string]float64 `json:"params"`
}

// File — файл проекта: путь от корня проекта (через /) и SHA-256.
type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Recipe — assets/effects/Mxx/recipe.json.
type Recipe struct {
	SchemaVersion int           `json:"schema_version"`
	Shot          string        `json:"shot"`
	Source        File          `json:"source"`
	Steps         []AppliedStep `json:"steps"`
	FPS           int64         `json:"fps"`
	Frames        int           `json:"frames"`
	FFmpeg        string        `json:"ffmpeg_version"`
	Output        File          `json:"output"`
}

// Video — видео плана для монтажа: путь от корня проекта, абсолютный путь, SHA-256 и взят ли ролик
// с эффектом.
type Video struct {
	Path     string
	Absolute string
	SHA256   string
	Effect   bool
}

// kit — принятое видео комплекта плана.
type kit struct {
	video  File
	fps    int64
	frames int
}

// checkShot отвергает идентификатор, который не годится именем папки.
func checkShot(shot string) error {
	if shot == "" || shot == "." || shot == ".." || strings.ContainsAny(shot, `/\:`) {
		return errors.New(textShotInvalid(shot))
	}
	return nil
}

// folder — папка эффектов плана.
func folder(root, shot string) string { return filepath.Join(root, "assets", "effects", shot) }

// readKit — принятое видео из assets/shots/Mxx/manifest.json. Байты видео здесь не сверяются:
// это делают потребители и freshness по SHA-256 из манифеста.
func readKit(root, shot string) (kit, error) {
	if err := checkShot(shot); err != nil {
		return kit{}, err
	}
	data, err := os.ReadFile(filepath.Join(root, "assets", "shots", shot, "manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		return kit{}, errors.New(textNoKit(shot))
	}
	if err != nil {
		return kit{}, err
	}
	var manifest struct {
		Shot         string `json:"shot"`
		AcceptedEdit *struct {
			Video *struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
			} `json:"video"`
			FPS    int64 `json:"fps"`
			Frames int   `json:"frames"`
		} `json:"accepted_edit"`
	}
	if json.Unmarshal(data, &manifest) != nil || manifest.Shot != shot || manifest.AcceptedEdit == nil ||
		manifest.AcceptedEdit.Video == nil || manifest.AcceptedEdit.FPS <= 0 || manifest.AcceptedEdit.Frames <= 0 ||
		!filepath.IsLocal(filepath.FromSlash(manifest.AcceptedEdit.Video.Path)) || manifest.AcceptedEdit.Video.SHA256 == "" {
		return kit{}, errors.New(textKitBroken(shot))
	}
	edit := manifest.AcceptedEdit
	return kit{
		video:  File{Path: "assets/shots/" + shot + "/" + filepath.ToSlash(filepath.Clean(filepath.FromSlash(edit.Video.Path))), SHA256: edit.Video.SHA256},
		fps:    edit.FPS,
		frames: edit.Frames,
	}, nil
}

// Apply — шаги с полными значениями параметров: заданные значения проверяются схемой эффекта.
// Результат зависит только от шагов и версий эффектов, не от проекта и плана.
func Apply(steps []Step) ([]AppliedStep, error) {
	if len(steps) == 0 {
		return nil, errors.New(textNoSteps)
	}
	result := make([]AppliedStep, 0, len(steps))
	for _, step := range steps {
		kind, found := effects.Lookup(step.Effect)
		if !found {
			return nil, errors.New(textUnknownEffect(step.Effect))
		}
		params, err := effects.Resolve(kind.Params, step.Given)
		if err != nil {
			return nil, errors.New(textEffectFailed(kind.Title, err))
		}
		result = append(result, AppliedStep{Step: step, Version: kind.Version, Params: params})
	}
	return result, nil
}

// sameParams — дают ли сохранённые значения рецепта тот же результат, что текущие полные значения
// шага. Параметр, которого в рецепте нет, совпадает, если у шага он по умолчанию: новый параметр
// эффекта добавляется со значением, которое повторяет прежний результат (иначе меняется версия
// эффекта), поэтому рецепт, сделанный до него, остаётся свежим.
func sameParams(step AppliedStep, stored map[string]float64) bool {
	kind, ok := effects.Lookup(step.Effect)
	if !ok {
		return false
	}
	defaults := make(map[string]float64, len(kind.Params))
	for _, spec := range kind.Params {
		defaults[spec.Name] = spec.Default
	}
	for name := range stored {
		if _, known := step.Params[name]; !known {
			return false
		}
	}
	for name, value := range step.Params {
		saved, found := stored[name]
		if !found {
			saved, found = defaults[name]
		}
		if !found || saved != value {
			return false
		}
	}
	return true
}

// AcceptedVideo — принятое видео комплекта плана без эффекта: абсолютный путь, частота и число
// кадров из accepted_edit манифеста. Нужен там, где эффект плана попасть не должен: кадры принятого
// видео для референсов и опор соседних планов.
func AcceptedVideo(root, shot string) (string, int64, int, error) {
	current, err := readKit(root, shot)
	if err != nil {
		return "", 0, 0, err
	}
	return filepath.Join(root, filepath.FromSlash(current.video.Path)), current.fps, current.frames, nil
}

// readRecipe — recipe.json плана; found=false — эффекта нет.
func readRecipe(root, shot string) (Recipe, bool, error) {
	data, err := os.ReadFile(filepath.Join(folder(root, shot), recipeName))
	if errors.Is(err, os.ErrNotExist) {
		return Recipe{}, false, nil
	}
	if err != nil {
		return Recipe{}, false, err
	}
	var recipe Recipe
	if json.Unmarshal(data, &recipe) != nil || recipe.SchemaVersion != SchemaVersion || recipe.Shot != shot || len(recipe.Steps) == 0 {
		return Recipe{}, true, errors.New(textRecipeBroken)
	}
	return recipe, true, nil
}

// stale — почему эффект плана не годится для монтажа; "" — свеж.
func stale(root string, recipe Recipe, current kit) string {
	if recipe.Source != current.video || recipe.FPS != current.fps || recipe.Frames != current.frames {
		return textSourceChanged
	}
	steps := make([]Step, 0, len(recipe.Steps))
	for _, step := range recipe.Steps {
		steps = append(steps, step.Step)
	}
	applied, err := Apply(steps)
	if err != nil {
		return err.Error()
	}
	for index, step := range applied {
		if step.Version != recipe.Steps[index].Version || !sameParams(step, recipe.Steps[index].Params) {
			return textParamsChanged
		}
	}
	name := filepath.FromSlash(recipe.Output.Path)
	expected := filepath.ToSlash(filepath.Join("assets", "effects", recipe.Shot)) + "/" + outputPrefix
	if !strings.HasPrefix(recipe.Output.Path, expected) || !filepath.IsLocal(name) {
		return textRecipeBroken
	}
	if digest, ok := filedigest.File(filepath.Join(root, name)); !ok || digest != recipe.Output.SHA256 {
		return textOutputChanged
	}
	return ""
}

// MontageVideo — видео плана для монтажа (аниматик, пробы стыков, выгрузка монтажёру): свежий
// ролик с эффектом или чистое принятое видео комплекта. Кадры для опор соседних планов и ручной
// монтаж берут чистое видео комплекта сами: эффект — последний слой поверх принятого плана.
// Сверку чистого видео с комплектом (SHA-256, частота, кадры) потребители делают сами до вызова;
// ошибка здесь (нет или повреждён комплект) для них значит лишь, что эффекта в монтаже нет.
func MontageVideo(root, shot string) (Video, error) {
	current, err := readKit(root, shot)
	if err != nil {
		return Video{}, err
	}
	clean := Video{Path: current.video.Path, Absolute: filepath.Join(root, filepath.FromSlash(current.video.Path)), SHA256: current.video.SHA256}
	recipe, found, err := readRecipe(root, shot)
	if !found || err != nil || stale(root, recipe, current) != "" {
		return clean, nil
	}
	return Video{Path: recipe.Output.Path, Absolute: filepath.Join(root, filepath.FromSlash(recipe.Output.Path)), SHA256: recipe.Output.SHA256, Effect: true}, nil
}

// State — эффект плана для показа: шаги применённого рецепта, путь ролика с эффектом (абсолютный,
// для медиасервера) и почему он устарел ("" — свеж и идёт в монтаж). Applied=false — эффекта нет.
type State struct {
	Shot    string        `json:"shot"`
	FPS     int64         `json:"fps"`
	Frames  int           `json:"frames"`
	Source  string        `json:"source"`
	Applied bool          `json:"applied"`
	Steps   []AppliedStep `json:"steps"`
	Output  string        `json:"output"`
	Version string        `json:"version"`
	Stale   string        `json:"stale"`
}

// Read — эффект плана shot. Комплект обязателен: эффект бывает только у принятого плана.
func Read(root, shot string) (State, error) {
	current, err := readKit(root, shot)
	if err != nil {
		return State{}, err
	}
	state := State{Shot: shot, FPS: current.fps, Frames: current.frames, Source: filepath.Join(root, filepath.FromSlash(current.video.Path)), Steps: []AppliedStep{}}
	recipe, found, err := readRecipe(root, shot)
	if !found {
		return state, nil
	}
	state.Applied = true
	if err != nil {
		state.Stale = err.Error()
		return state, nil
	}
	state.Steps = recipe.Steps
	state.Output = filepath.Join(root, filepath.FromSlash(recipe.Output.Path))
	state.Version = recipe.Output.SHA256
	state.Stale = stale(root, recipe, current)
	return state, nil
}

// pinSource под общей границей проекта закрепляет отдельную копию принятого видео.
// Копия сохраняет байты и при замене пути, и при перезаписи исходника на месте; повторные
// открытия порций реверса всегда читают одну версию. Её каталог удаляет вызывающий.
func pinSource(root, shot string) (kit, string, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(root); err != nil {
		return kit{}, "", err
	}
	current, err := readKit(root, shot)
	if err != nil {
		return kit{}, "", err
	}
	directory, err := os.MkdirTemp("", "songframe-effect-source-")
	if err != nil {
		return kit{}, "", err
	}
	pinned := filepath.Join(directory, "source.mp4")
	source := filepath.Join(root, filepath.FromSlash(current.video.Path))
	if err := projectfs.CopyVerifiedFile(source, pinned, current.video.SHA256); err != nil {
		_ = os.RemoveAll(directory)
		return kit{}, "", err
	}
	return current, pinned, nil
}

// actualDigest перечитывает байты без кэша по размеру и времени файла: одинаковые
// метаданные не доказывают, что исходник остался прежним после рендера.
func actualDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Render накладывает цепочку steps на закреплённые байты принятого видео вне общей блокировки.
// Перед публикацией под тем же замком повторно сверяются выбор источника и его фактические
// байты: отказ сохраняет прежний рецепт и ролик, убирая временные материалы операции.
// Прежние ролики удаляются только после записи рецепта; log получает строки хода работы.
func Render(ctx context.Context, root, shot string, steps []Step, log func(string)) (State, error) {
	applied, err := Apply(steps)
	if err != nil {
		return State{}, err
	}
	current, source, err := pinSource(root, shot)
	if err != nil {
		return State{}, err
	}
	defer os.RemoveAll(filepath.Dir(source))
	chainSteps := make([]effects.Step, 0, len(applied))
	for _, step := range applied {
		chainSteps = append(chainSteps, effects.Step{ID: step.Effect, Params: step.Params})
	}
	size := effects.Size{Width: Width, Height: Height, Frames: current.frames}
	chain, err := effects.Build(chainSteps, size)
	if err != nil {
		return State{}, err
	}
	version, err := ffmpegVersion(ctx)
	if err != nil {
		return State{}, err
	}
	directory := folder(root, shot)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return State{}, err
	}
	file, err := os.CreateTemp(directory, temporaryPattern)
	if err != nil {
		return State{}, err
	}
	output := file.Name()
	defer os.Remove(output)
	if err := file.Close(); err != nil {
		return State{}, err
	}
	video, err := openVideoSource(ctx, source, size, effects.Reversed(chainSteps))
	if err != nil {
		return State{}, err
	}
	step := max(1, current.frames/10)
	renderErr := renderVideo(ctx, effects.Job{Source: video, Chain: chain, FPS: current.fps, Output: output}, func(done, total int) {
		if log != nil && (done%step == 0 || done == total) {
			log(textProgress(done, total))
		}
	})
	if closeErr := video.Close(); renderErr == nil {
		renderErr = closeErr
	}
	if renderErr != nil {
		return State{}, renderErr
	}
	digest, err := actualDigest(output)
	if err != nil {
		return State{}, err
	}
	// Сверяется только вход этого эффекта: изменения других планов не отменяют готовый
	// результат. Хеш читается заново, чтобы кэш по размеру и времени не скрыл замену байтов.
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	if err := projectfs.CheckWrite(root); err != nil {
		return State{}, err
	}
	latest, err := readKit(root, shot)
	if err != nil {
		return State{}, err
	}
	if latest != current {
		return State{}, errors.New(textSourceChanged)
	}
	liveSource := filepath.Join(root, filepath.FromSlash(current.video.Path))
	if actual, err := actualDigest(liveSource); err != nil || actual != current.video.SHA256 {
		return State{}, errors.New(textKitVideoChanged(shot))
	}
	lock.Changed()
	name := outputPrefix + digest[:12] + ".mp4"
	target := filepath.Join(directory, name)
	_, targetErr := os.Stat(target)
	if targetErr != nil && !errors.Is(targetErr, os.ErrNotExist) {
		return State{}, targetErr
	}
	if existing, err := actualDigest(target); err == nil && existing == digest {
		_ = os.Remove(output)
	} else if err := os.Rename(output, target); err != nil {
		return State{}, err
	}
	recipe := Recipe{
		SchemaVersion: SchemaVersion, Shot: shot, Source: current.video, Steps: applied,
		FPS: current.fps, Frames: current.frames, FFmpeg: version,
		Output: File{Path: "assets/effects/" + shot + "/" + name, SHA256: digest},
	}
	data, _ := json.MarshalIndent(recipe, "", "  ")
	if err := projectfs.WriteFile(filepath.Join(directory, recipeName), append(data, '\n'), 0o644); err != nil {
		// Новый ролик пока никому не принадлежит. Файл, существовавший до этой операции,
		// оставляем: его может использовать прежний рецепт или открытый плеер.
		if errors.Is(targetErr, os.ErrNotExist) {
			_ = os.Remove(target)
		}
		return State{}, err
	}
	removeOld(directory, name)
	return Read(root, shot)
}

// videoSource — кадры принятого видео для рендера; Close останавливает FFmpeg.
type videoSource interface {
	effects.Source
	Close() error
}

// openSource — принятое видео по порядку или задом наперёд, если в цепочке есть «Реверс»: кадры
// переставляются до всех эффектов, и остальные ложатся на развёрнутое видео.
func openSource(ctx context.Context, path string, size effects.Size, reversed bool) (videoSource, error) {
	if reversed {
		return effects.OpenVideoReversed(ctx, path, size)
	}
	return effects.OpenVideo(ctx, path, size)
}

// removeOld удаляет прежние ролики плана, кроме keep; занятый плеером файл остаётся до следующего
// раза.
func removeOld(directory, keep string) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), outputPrefix) && entry.Name() != keep {
			_ = os.Remove(filepath.Join(directory, entry.Name()))
		}
	}
}

// Remove убирает эффект плана: монтаж снова берёт чистое видео комплекта. Сначала удаляется ролик
// рецепта: если его держит плеер (в Windows открытый файл не удалить), эффект остаётся как был и
// возвращается ошибка. Затем рецепт и прежние ролики; папка плана удаляется, когда опустела.
func Remove(root, shot string) error {
	if err := checkShot(shot); err != nil {
		return err
	}
	directory := folder(root, shot)
	if recipe, found, err := readRecipe(root, shot); found && err == nil {
		name := filepath.Base(filepath.FromSlash(recipe.Output.Path))
		if strings.HasPrefix(name, outputPrefix) {
			if err := os.Remove(filepath.Join(directory, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return errors.New(textRemoveBusy)
			}
		}
	}
	if err := os.Remove(filepath.Join(directory, recipeName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	removeOld(directory, "")
	// Незаконченные ролики прерванных рендеров (сбой приложения); идущий рендер плана сервис
	// страницы не даёт совместить со снятием эффекта.
	if leftovers, err := filepath.Glob(filepath.Join(directory, temporaryPattern)); err == nil {
		for _, path := range leftovers {
			_ = os.Remove(path)
		}
	}
	if err := os.Remove(directory); err != nil && !errors.Is(err, os.ErrNotExist) {
		if entries, _ := os.ReadDir(directory); len(entries) > 0 {
			return errors.New(textRemoveBusy)
		}
	}
	return nil
}
