package productionworkflow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"songframe/internal/acceptance"
	"songframe/internal/agents"
	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/jobs"
	"songframe/internal/mediaapi"
	"songframe/internal/mediacmd"
	"songframe/internal/mediafile"
	"songframe/internal/mediaproviders"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/providers"
	"songframe/internal/savedlooks"
	"songframe/internal/toolrt"
)

// Правка готового видео — третий способ попытки рядом с опорами и референсами (generation_method
// "edit" в workflow.json). Исходник — уже полученный ролик: оригинал результата попытки или
// оригинал либо принятый ролик принятого комплекта плана. Сервис меняет в нём то, что названо в
// просьбе пользователя, а героев, движение и камеру оставляет. Описания, опор и среза речи нет:
// путь попытки — «Правка» → «Видеопромпт» → «Запрос» → «Генерация» → «Результат», дальше приёмка,
// эффекты и монтаж обычные.
//
// Попытку создаёт окно «Исправить деталь» одним вызовом (CreateEdit): участок исходника вырезается
// в edit/source.mp4 попытки по кадровой сетке источника без смены скорости, картинки того, что
// добавляется, копируются в references/ (R01…) и сразу утверждены, герои с образом записываются
// выбором saved_looks. Просьба пользователя по-русски хранится в записи edit; видеопромпт по ней
// пишет агент по правилам правки (references/video-edit.md скилла) или сам пользователь. В тексте
// промпта исходник — метка [#V01], картинки — [#R01]…, герои — [@код]; сборка запроса заменяет их
// обозначениями провайдера. Режим объявляет адаптер (mediaapi.EditRules); без него правка не
// предлагается. Отпечаток постановки и тайминг — от источника: правка не меняет постановку.

// methodEdit — значение generation_method попытки правки.
const methodEdit = "edit"

// Источник и видео правки: попытка с полученным результатом или принятый комплект плана; у
// комплекта — его оригинал или принятый ролик (со скоростью и удержаниями приёмки).
const (
	editFromAttempt  = "attempt"
	editFromKit      = "kit"
	editFromExternal = "external"
	editOriginal     = "original"
	editAccepted     = "accepted"
	editSourceFile   = "edit/source.mp4"
	editVideoMark    = "V01"
	editCutTimeout   = 10 * time.Minute
	editProbeTimeout = time.Minute
)

// editMark — метка исходного видео в видеопромпте; editMarkAny — метка видео с любым номером.
var (
	editMark    = regexp.MustCompile(`\[#V01\]`)
	editMarkAny = regexp.MustCompile(`\[#(V\d{2})\]`)
)

// Тексты правки готового видео.
const (
	textEditUnavailable      = "Правка видео недоступна: провайдер видео проекта не правит готовые ролики."
	textEditPlanKind         = "Правка видео не подходит речевому плану, плану из опор и производному плану."
	textEditRequestRequired  = "Напишите, что исправить в видео."
	textEditVideoRequired    = "Выберите, какое видео исправлять: участок оригинала или принятый ролик."
	textEditVideoAttempt     = "У результата попытки исправляется её оригинал: выбирать видео не нужно."
	textEditNoResult         = "У попытки нет полученного видео: исправить нечего."
	textEditNoKit            = "У плана нет принятого видео из генерации или своего видео: исправить нечего."
	textEditSourceMissing    = "Файла исходного видео нет или он изменён."
	textEditSegmentInvalid   = "Участок исходного видео задан неверно: начало раньше конца, в пределах ролика."
	textEditImageInvalid     = "Картинка правки — изображение PNG, JPEG или WebP по абсолютному пути."
	textEditImageEntity      = "Картинка правки названа сущностью, которой нет в кадре плана."
	textEditLookUnknown      = "Герой с образом должен быть в кадре плана и выбран один раз."
	textEditNoDescription    = "У попытки правки нет описания и опор: другую правку начните «Исправить деталь», новый план — новой попыткой."
	textEditManualNotAllow   = "Правку видео делает провайдер проекта: ручного пакета у неё нет."
	textEditKeyframes        = "У попытки правки нет опор: число опор не выбирается."
	textEditSourceChanged    = "Исходное видео правки изменено или удалено: начните правку заново."
	textEditRetryUnavailable = "У попытки правки нет опор: повторить её с опорами нельзя."
)

func textEditSegmentLength(seconds, minimum, maximum float64) string {
	return fmt.Sprintf("Участок для правки — %s с, а сервис правит ролики от %s до %s с: измените начало или конец.",
		dynvalue.ToFixed(seconds, 2), dynvalue.NumberToString(minimum), dynvalue.NumberToString(maximum))
}

func textEditInputsOver(count, limit int) string {
	return fmt.Sprintf("Картинок и образов выбрано %d, а сервис примет вместе с видео не больше %d.", count, limit)
}

func textEditMarkUnknown(code string) string {
	return "Метка [#" + code + "] в видеопромпте не называет видео: исходник правки — [#V01]."
}

// EditImage — картинка правки из окна: абсолютный путь файла и, если это изображение сущности
// кастинга плана, её код (подпись входа); Entity "" — свой файл или взятый кадр.
type EditImage struct {
	Path   string `json:"path"`
	Entity string `json:"entity,omitempty"`
}

// EditInput — ProductionEditInput: новая попытка правки плана Shot. PackageDir — попытка с
// полученным результатом (исходник — её оригинал, Video пусто); "" — принятый комплект плана,
// тогда Video обязательно: original (участок оригинала) или accepted (принятый ролик). Start и End
// — участок исходника в секундах; Request — что исправить, по-русски; Images — картинки по
// порядку; Looks — коды героев, чей облик держит сохранённый образ. При ExternalPath выбирается
// один внешний ролик и одно фото героя. End должен совпадать с концом окна от Start. MotionDirection задаёт
// ориентацию героя при переносе движения; пустое значение выбирает замену в исходном видео.
type EditInput struct {
	Project         string      `json:"project"`
	Shot            string      `json:"shot"`
	PackageDir      string      `json:"packageDir,omitempty"`
	Video           string      `json:"video,omitempty"`
	ExternalPath    string      `json:"externalPath,omitempty"`
	MotionDirection string      `json:"motionDirection,omitempty"`
	ShootingModel   string      `json:"shootingModel,omitempty"`
	Start           float64     `json:"start"`
	End             float64     `json:"end"`
	Request         string      `json:"request"`
	Images          []EditImage `json:"images"`
	Looks           []string    `json:"looks"`
}

// EditOptions — ProductionEditOptions: пределы режима правки и исходники, которые можно
// исправить. У результата попытки исходник один — её оригинал; у комплекта — оригинал (с
// принятым участком) и принятый ролик, выбор за пользователем.
type EditOptions struct {
	MinSeconds float64            `json:"minSeconds"`
	MaxSeconds float64            `json:"maxSeconds"`
	MaxInputs  int                `json:"maxInputs"`
	Sources    []EditSourceOption `json:"sources"`
	// Heroes — сущности «В кадре» плана: окно предлагает их изображения из кастинга картинками
	// правки и не зависит от того, хранит ли провайдер образы.
	Heroes []EditHero `json:"heroes"`
}

// EditHero — сущность «В кадре» плана для окна правки: код кастинга и имя.
type EditHero struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// EditSourceOption — исходник правки: Video original или accepted, абсолютный путь файла для
// просмотра, длина и частота кадров по ffprobe. AcceptedStart и AcceptedEnd — принятый участок
// оригинала комплекта в секундах оригинала; nil — нет (оригинал попытки, принятый ролик).
type EditSourceOption struct {
	Video         string   `json:"video"`
	Path          string   `json:"path"`
	Seconds       float64  `json:"seconds"`
	FrameRate     string   `json:"frameRate"`
	AcceptedStart *float64 `json:"acceptedStart,omitempty"`
	AcceptedEnd   *float64 `json:"acceptedEnd,omitempty"`
}

// EditProbe — параметры исходного видео: длина в секундах, частота кадров (r_frame_rate как есть и
// числом) и число кадров.
type EditProbe struct {
	Seconds   float64
	FrameRate string
	FPS       float64
	Frames    int
	Width     int
	Height    int
	HDR       bool
}

// videoModeRules — режимы провайдера видео проекта; nil — адаптера видео нет.
func (w *Workflow) videoModeRules(c *Context) *mediaapi.VideoRules {
	provider, _ := c.Settings.Value("provider").(string)
	if !mediaproviders.Supports(provider, mediaproviders.Video) || w.options.VideoMedia == nil {
		return nil
	}
	media, ok := w.options.VideoMedia(provider)
	if !ok || media == nil || media.Paid.Rules.Video == nil {
		return nil
	}
	return media.Paid.Rules.Video
}

func (w *Workflow) editRules(c *Context) *mediaapi.EditRules {
	if rules := w.videoModeRules(c); rules != nil {
		return rules.Edit
	}
	return nil
}

// editReason — почему плану c правка видео недоступна по его виду и провайдеру; "" — доступна.
func (w *Workflow) editReason(c *Context) string {
	switch {
	case c.DerivedFrom != "" || c.StaticShot || c.Scene.Value("lipsync") == true:
		return textEditPlanKind
	case w.editRules(c) == nil:
		return textEditUnavailable
	}
	return ""
}

// editRecord — запись workflow.edit попытки правки; nil — попытка не правка.
func editRecord(c *Context) *dynvalue.Object {
	record, _ := c.workflowValue("edit").(*dynvalue.Object)
	return record
}

// editApproved — исходник правки на месте и не изменился, все картинки утверждены и совпадают с
// файлами: у попытки правки это место утверждённых опор.
func (c *Context) editApproved() (bool, error) {
	record := editRecord(c)
	if record == nil {
		return false, nil
	}
	full, err := packageFile(c, record.Value("path"))
	if err != nil {
		return false, err
	}
	if !matchesDigest(full, record.Value("sha256")) {
		return false, nil
	}
	for _, item := range referenceItems(c.Workflow) {
		if !dynvalue.Truthy(dynvalue.Get(item, "approved")) {
			return false, nil
		}
		file, err := packageFile(c, dynvalue.Get(item, "path"))
		if err != nil {
			return false, err
		}
		if !matchesDigest(file, dynvalue.Get(item, "sha256")) {
			return false, nil
		}
	}
	return true, nil
}

// editSeconds — длина исходника правки попытки в секундах (0 — записи нет).
func editSeconds(c *Context) float64 {
	return dynvalue.ToNumber(dynvalue.Get(editRecord(c), "seconds"))
}

// editDuration — длительность запроса правки: длина исходника, округлённая до целых секунд в
// пределах режима. Сервис делает ролик по длине исходника; параметр нужен, потому что модель его
// объявляет.
func editDuration(seconds float64, rules *mediaapi.EditRules) float64 {
	value := math.Round(seconds)
	if rules != nil {
		value = math.Max(value, math.Ceil(rules.MinSeconds))
		value = math.Min(value, math.Floor(rules.MaxSeconds))
	}
	return value
}

// EditOptionsFor — productionWorkflow.editOptions: пределы режима и исходники правки плана shot.
// packageDir — попытка с полученным результатом; "" — принятый комплект плана. Длину и частоту
// исходника сообщает ffprobe.
func (w *Workflow) EditOptionsFor(ctx context.Context, project, shot, packageDir string) (EditOptions, error) {
	var options EditOptions
	err := w.localMedia(ctx, project, "Чтение исходников правки "+shot, "edit_options", func(ctx context.Context) error {
		var err error
		options, err = w.editOptionsFor(ctx, project, shot, packageDir)
		return err
	})
	return options, err
}

// editOptionsFor читает параметры обоих исходников в отменяемом задании общего менеджера.
func (w *Workflow) editOptionsFor(ctx context.Context, project, shot, packageDir string) (EditOptions, error) {
	c, err := ReadContext(project, shot, packageDir)
	if err != nil {
		return EditOptions{}, err
	}
	if reason := w.editReason(c); reason != "" {
		return EditOptions{}, errors.New(reason)
	}
	rules := w.editRules(c)
	options := EditOptions{MinSeconds: rules.MinSeconds, MaxSeconds: rules.MaxSeconds, MaxInputs: rules.MaxInputs, Sources: []EditSourceOption{}, Heroes: []EditHero{}}
	for _, entity := range shotEntities(c) {
		options.Heroes = append(options.Heroes, EditHero{Code: entity.Code, Name: entity.Name})
	}
	videos := []string{editOriginal}
	if packageDir == "" {
		videos = []string{editOriginal, editAccepted}
	}
	for _, video := range videos {
		path, err := editSourcePath(c, packageDir == "", video)
		if err != nil {
			return EditOptions{}, err
		}
		probe, err := w.probeVideo(ctx, path)
		if err != nil {
			return EditOptions{}, err
		}
		option := EditSourceOption{Video: video, Path: path, Seconds: probe.Seconds, FrameRate: probe.FrameRate}
		if packageDir == "" && video == editOriginal {
			if start, end, ok := acceptedInterval(c.Project, shot); ok {
				option.AcceptedStart, option.AcceptedEnd = &start, &end
			}
		}
		options.Sources = append(options.Sources, option)
	}
	return options, nil
}

// editSourcePath — файл исходника правки: у попытки (kit false) — первый скачанный оригинал её
// результата, у комплекта — original.mp4 или принятый ролик accepted_edit.video по манифесту.
func editSourcePath(c *Context, kit bool, video string) (string, error) {
	if !kit {
		if c.PackageDir == "" {
			return "", errors.New(textEditNoResult)
		}
		view, err := production.ReadPackage(c.Project, c.PackageDir)
		if err != nil {
			return "", err
		}
		if view == nil || view.Request == nil || view.Request.Draft != nil || len(view.Request.Downloads) == 0 {
			return "", errors.New(textEditNoResult)
		}
		return view.Request.Downloads[0], nil
	}
	manifest, ok := dynvalue.ReadJSONFile(filepath.Join(c.Project, "assets", "shots", c.Shot, "manifest.json"))
	if !ok || dynvalue.Get(manifest, "kind") != "generated_video" {
		return "", errors.New(textEditNoKit)
	}
	if video == editAccepted {
		snapshot := acceptance.ReadAcceptedVideo(c.Project, c.Shot)
		if snapshot == nil {
			return "", errors.New(textEditNoKit)
		}
		return snapshot.VideoPath, nil
	}
	original := filepath.Join(c.Project, "assets", "shots", c.Shot, "original.mp4")
	if info, err := os.Stat(original); err != nil || !info.Mode().IsRegular() {
		return "", errors.New(textEditNoKit)
	}
	return original, nil
}

// acceptedInterval — принятый участок оригинала комплекта плана в секундах оригинала
// (accepted_edit.source_interval_seconds); false — записи нет.
func acceptedInterval(project, shot string) (float64, float64, bool) {
	manifest, ok := dynvalue.ReadJSONFile(filepath.Join(project, "assets", "shots", shot, "manifest.json"))
	if !ok {
		return 0, 0, false
	}
	interval, ok := dynvalue.AsArray(dynvalue.GetPath(manifest, "accepted_edit", "source_interval_seconds"))
	if !ok || len(interval) != 2 {
		return 0, 0, false
	}
	start, startOK := interval[0].(float64)
	end, endOK := interval[1].(float64)
	return start, end, startOK && endOK && end > start
}

// probeVideo — параметры видео path: Options.ProbeVideo или ffprobe.
func (w *Workflow) probeVideo(ctx context.Context, path string) (EditProbe, error) {
	if w.options.ProbeVideo != nil {
		return w.options.ProbeVideo(ctx, path)
	}
	return probeVideo(ctx, path)
}

// probeVideo — длина, частота и число кадров видеопотока по ffprobe. Число кадров без nb_frames —
// длина на частоту с округлением.
func probeVideo(ctx context.Context, path string) (EditProbe, error) {
	ctx, cancel := context.WithTimeout(ctx, editProbeTimeout)
	defer cancel()
	probed, err := mediacmd.AnimaticProbe(ctx, path)
	if err != nil {
		return EditProbe{}, err
	}
	streams, _ := probed.Value("streams").([]any)
	for _, raw := range streams {
		stream, _ := raw.(*toolrt.Dict)
		if stream == nil || !toolrt.Equal(stream.Value("codec_type"), "video") {
			continue
		}
		number := func(key string) float64 {
			value, ok := stream.Get(key)
			if !ok {
				return 0
			}
			parsed, _ := strconv.ParseFloat(toolrt.Str(value), 64)
			return parsed
		}
		rate := toolrt.Str(stream.Value("r_frame_rate"))
		fps := frameRate(rate)
		result := EditProbe{
			Seconds: number("duration"), FrameRate: rate, FPS: fps, Frames: int(number("nb_frames")),
			Width: int(number("width")), Height: int(number("height")),
			HDR: toolrt.Equal(stream.Value("color_transfer"), "smpte2084") || toolrt.Equal(stream.Value("color_transfer"), "arib-std-b67"),
		}
		// В MKV и WebM длительность часто записана только для контейнера.
		if result.Seconds == 0 {
			if format, _ := probed.Value("format").(*toolrt.Dict); format != nil {
				result.Seconds, _ = strconv.ParseFloat(toolrt.Str(format.Value("duration")), 64)
			}
		}
		if result.Frames == 0 && fps > 0 {
			result.Frames = int(math.Round(result.Seconds * fps))
		}
		if !positiveFinite(result.Seconds) || !positiveFinite(fps) {
			break
		}
		return result, nil
	}
	return EditProbe{}, errors.New(textEditSourceMissing)
}

// frameRate — частота кадров из записи «30/1», «30000/1001» или числа; 0 — не разобрать.
func frameRate(text string) float64 {
	numerator, denominator, found := strings.Cut(text, "/")
	top, err := strconv.ParseFloat(numerator, 64)
	if err != nil {
		return 0
	}
	if !found {
		return top
	}
	bottom, err := strconv.ParseFloat(denominator, 64)
	if err != nil || bottom == 0 {
		return 0
	}
	return top / bottom
}

// cutVideo — участок source с кадра first до кадра last (не включая) в target: Options.CutVideo или
// FFmpeg.
func (w *Workflow) cutVideo(ctx context.Context, source, target string, first, last int, probe EditProbe, external bool) error {
	if w.options.CutVideo != nil {
		return w.options.CutVideo(ctx, source, target, first, last)
	}
	return cutVideo(ctx, source, target, first, last, probe, external)
}

// cutVideo — участок оригинала по кадровой сетке источника без смены скорости и без звука. Весь
// ролик копируется байт в байт: правке отдаётся тот файл, что получен.
func cutVideo(ctx context.Context, source, target string, first, last int, probe EditProbe, external bool) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return err
	}
	if !external && first == 0 && last >= probe.Frames {
		data, err := os.ReadFile(source)
		if err != nil {
			return dynvalue.FsError("open", source, err)
		}
		return projectfs.WriteFile(target, data, 0)
	}
	ctx, cancel := context.WithTimeout(ctx, editCutTimeout)
	defer cancel()
	filter := "trim=start_frame=" + strconv.Itoa(first) + ":end_frame=" + strconv.Itoa(last) + ",setpts=PTS-STARTPTS"
	if external {
		// Сетка окна относится к времени просмотра. У ролика с телефона интервалы между
		// кадрами могут отличаться, поэтому приводим их к сетке по входным временным меткам.
		filter = "setpts=PTS-STARTPTS,fps=" + strconv.FormatFloat(probe.FPS, 'f', -1, 64) + "," + filter
	}
	args := []string{"-v", "error", "-nostdin", "-y", "-i", source}
	if external {
		args = append(args, "-map", "0:v:0")
	}
	args = append(args, "-vf", filter, "-an", "-c:v", "libx264", "-preset", "slow", "-crf", "12", "-pix_fmt", "yuv420p", "-map_metadata", "-1", target)
	result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), args...)
	if err != nil {
		return err
	}
	if result.Code != 0 || !dynvalue.Exists(target) {
		return errors.New(dynvalue.Trim(mediacmd.Tail(result.Stderr, 600)))
	}
	return nil
}

// CreateEdit — productionWorkflow.createEdit: новая попытка правки плана по окну «Исправить
// видео». Проверяет просьбу, выбор видео, участок в пределах режима, картинки и героев с образом
// (вместе не больше предела модели) до создания папки; затем shot_workflow init, вырезка участка,
// копии картинок и запись workflow.json. Попытка начинается с видеопромпта (этап keyframes_review
// без опор: исходник и картинки уже утверждены). Недособранная папка удаляется. Возвращает вид
// новой попытки. Обработка выполняется в общем менеджере с журналом и отменой.
func (w *Workflow) CreateEdit(ctx context.Context, input EditInput) (View, error) {
	request := dynvalue.Trim(input.Request)
	if request == "" || strings.Contains(input.Request, "\x00") {
		return View{}, errors.New(textEditRequestRequired)
	}
	if !isOptionalText(input.ShootingModel) {
		return View{}, errors.New(textShootingModelInvalid)
	}
	kit := input.PackageDir == ""
	external := input.ExternalPath != ""
	switch {
	case external && (input.PackageDir != "" || input.Video != ""):
		return View{}, errors.New(textExternalEditSourceConflict)
	case external && (len(input.Images) != 1 || len(input.Looks) != 0):
		return View{}, errors.New(textExternalEditOneImage)
	case external:
		kit = false
	case input.MotionDirection != "":
		return View{}, errors.New(textExternalEditSourceConflict)
	case kit && input.Video != editOriginal && input.Video != editAccepted:
		return View{}, errors.New(textEditVideoRequired)
	case !kit && input.Video != "" && input.Video != editOriginal:
		return View{}, errors.New(textEditVideoAttempt)
	}
	w.mu.Lock()
	c, err := ReadContext(input.Project, input.Shot, input.PackageDir)
	if err == nil {
		if external {
			if reason := w.externalEditReason(c); reason != "" {
				err = errors.New(reason)
			}
		} else if reason := w.editReason(c); reason != "" {
			err = errors.New(reason)
		}
	}
	if err == nil {
		err = w.editAllowed(c)
	}
	if err != nil {
		w.mu.Unlock()
		return View{}, err
	}
	planKey := key(c.Project, input.Shot)
	w.busy[planKey] = true
	w.mu.Unlock()
	var target string
	err = w.localMedia(ctx, c.Project, "Подготовка правки "+input.Shot, "create_edit", func(ctx context.Context) error {
		var err error
		target, err = w.createEdit(ctx, c, input, request, kit)
		return err
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.busy, planKey)
	if err != nil {
		return View{}, err
	}
	return w.view(c.Project, input.Shot, target)
}

// editAllowed — под мьютексом: план и проект позволяют начать правку сейчас.
func (w *Workflow) editAllowed(c *Context) error {
	switch {
	case w.busy[key(c.Project, c.Shot)] || slices.ContainsFunc(w.options.Agents.List(c.Project), func(job agents.Job) bool { return job.Status == "running" }) ||
		(c.PackageDir != "" && w.options.IsPackageBusy != nil && w.options.IsPackageBusy(c.Project, c.PackageDir)):
		return errors.New(textOperationBusy)
	case w.store.Read(c.Project, c.Shot).active():
		return errors.New(textResolveProposalFirstError)
	case !w.options.IsScenarioApproved(c.Project):
		return errors.New(textApproveScenarioFirst)
	case len(c.Problems) > 0:
		return errors.New(c.Problems[0])
	}
	if c.DerivedFrom != "" {
		return errors.New(derivedshot.Reason(c.DerivedFrom))
	}
	return nil
}

// createEdit — без мьютекса, план отмечен busy: проверки входа, папка попытки и её файлы.
func (w *Workflow) createEdit(ctx context.Context, c *Context, input EditInput, request string, kit bool) (string, error) {
	rules := w.editRules(c)
	external := input.ExternalPath != ""
	video := input.Video
	if external {
		video = editFromExternal
	} else if !kit {
		video = editOriginal
	}
	// Источник закрепляется отдельной копией под общей границей; кодирование её не держит.
	temporary, err := os.MkdirTemp(w.options.LocalDir, "edit-source-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temporary)
	var source, sourceSHA, frozen string
	lock := projectfs.LockProject(c.Project)
	err = projectfs.CheckWrite(c.Project)
	if err == nil {
		current, readErr := ReadContext(c.Project, c.Shot, c.PackageDir)
		if readErr != nil {
			err = readErr
		} else if !dynvalue.DeepStrictEqual(current.Scene, c.Scene) || !dynvalue.DeepStrictEqual(current.Settings, c.Settings) || (current.Workflow == nil) != (c.Workflow == nil) || (current.Workflow != nil && !dynvalue.DeepStrictEqual(current.Workflow, c.Workflow)) || !dynvalue.DeepStrictEqual(current.Cast, c.Cast) {
			err = errors.New("Исходники правки изменились. Повторите действие по текущим данным.")
		}
	}
	// Путь, версия и происхождение выбираются в той же границе, что снимок и копия.
	if err == nil {
		if external {
			source, err = externalEditPath(input.ExternalPath)
		} else {
			source, err = editSourcePath(c, kit, video)
		}
	}
	if err == nil {
		var ok bool
		sourceSHA, ok = filedigest.File(source)
		if !ok {
			err = errors.New(textEditSourceMissing)
		}
		frozen = filepath.Join(temporary, "video", filepath.Base(source))
	}
	var hashes *dynvalue.Object
	if err == nil {
		var allowed []string
		if !external {
			allowed = []string{rel(c.Project, source), acceptance.ProductionStatus, rel(c.Project, filepath.Join(c.Project, "assets", "shots", c.Shot, "manifest.json"))}
		}
		for _, image := range input.Images {
			if relative, e := filepath.Rel(c.Project, image.Path); e == nil && filepath.IsLocal(relative) {
				allowed = append(allowed, filepath.ToSlash(relative))
			}
		}
		hashes, err = snapshotLocked(c.Project, c.PackageDir, c.PackageDir, allowed, schemesSnapshotKey)
	}
	if err == nil {
		err = projectfs.CopyVerifiedFile(source, frozen, sourceSHA)
	}
	frozenImages := make([]string, len(input.Images))
	imageHashes := make(map[string]string, len(input.Images))
	if err == nil {
		for index, image := range input.Images {
			info, statErr := os.Stat(image.Path)
			if !filepath.IsAbs(image.Path) || statErr != nil || !info.Mode().IsRegular() || !mediafile.IsImage(image.Path) {
				err = errors.New(textEditImageInvalid)
				break
			}
			hash, ok := filedigest.File(image.Path)
			if !ok {
				err = errors.New(textEditImageInvalid)
				break
			}
			frozenImages[index] = filepath.Join(temporary, "reference-"+strconv.Itoa(index)+filepath.Ext(image.Path))
			imageHashes[image.Path] = hash
			if err = projectfs.CopyVerifiedFile(image.Path, frozenImages[index], hash); err != nil {
				break
			}
		}
	}
	var fingerprint, timing any
	if err == nil && !external {
		fingerprint, timing, err = editOrigin(c, kit)
	}
	lock.Unlock()
	if err != nil {
		return "", err
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		for path, expected := range imageHashes {
			actual, ok := filedigest.File(path)
			if !ok || actual != expected {
				return errors.New("Изображения правки изменились. Повторите действие по текущим данным.")
			}
		}
		for _, name := range hashes.Keys() {
			value, err := snapshotValue(c.Project, name)
			if err != nil {
				return err
			}
			if !dynvalue.DeepStrictEqual(value, hashes.Value(name)) {
				return errors.New("Исходники правки изменились. Повторите действие по текущим данным.")
			}
		}
		return nil
	}
	probe, err := w.probeVideo(ctx, frozen)
	if err != nil {
		return "", err
	}
	if !positiveFinite(probe.FPS) || !positiveFinite(probe.Seconds) ||
		math.IsNaN(input.Start) || math.IsNaN(input.End) || math.IsInf(input.End, 0) || input.Start < 0 || input.End <= input.Start {
		return "", errors.New(textEditSegmentInvalid)
	}
	if external {
		end := input.Start + c.Window
		if math.Abs(input.End-end) > 1e-6 {
			return "", errors.New(textGuideWindowChanged)
		}
		if end > probe.Seconds+1e-6 {
			return "", errors.New("До конца видео не хватает времени для всего плана. Укажите более раннее начало или выберите другой ролик.")
		}
		if err := w.checkExternalEdit(c, input.MotionDirection, probe); err != nil {
			return "", err
		}
		// 5,8 с при 24 кадрах/с не выражаются целым количеством кадров. FFmpeg
		// пересчитывает частоту по времени без изменения скорости движения.
		probe.FPS = c.fps
		probe.FrameRate = strconv.FormatFloat(c.fps, 'f', -1, 64) + "/1"
		probe.Frames = int(math.Round(probe.Seconds * probe.FPS))
		input.End = end
	}
	first := int(math.Round(input.Start * probe.FPS))
	var last int
	if external {
		// На границе полукадра независимое округление конца из-за погрешности
		// сложения может изменить длину эталона на кадр. Окно задано в кадрах плана.
		last = first + int(math.Round(c.Window*probe.FPS))
	} else {
		last = int(math.Round(input.End * probe.FPS))
	}
	// Конец «весь ролик» у файла с переменной частотой кадров даёт по r_frame_rate номер за последним
	// кадром: в пределах длины ролика он прижимается к числу кадров.
	if last > probe.Frames && input.End <= probe.Seconds+1e-3 {
		last = probe.Frames
	}
	if input.Start < 0 || first < 0 || last <= first || last > probe.Frames {
		return "", errors.New(textEditSegmentInvalid)
	}
	seconds := float64(last-first) / probe.FPS
	if !external && (seconds < rules.MinSeconds-1e-6 || seconds > rules.MaxSeconds+1e-6) {
		return "", errors.New(textEditSegmentLength(seconds, rules.MinSeconds, rules.MaxSeconds))
	}
	entities := shotEntities(c)
	known := func(code string) bool {
		return slices.ContainsFunc(entities, func(entity ShotEntity) bool {
			return entity.Code == code && (!external || entity.Kind == "character")
		})
	}
	for _, image := range input.Images {
		info, err := os.Stat(image.Path)
		if !filepath.IsAbs(image.Path) || err != nil || !info.Mode().IsRegular() || !mediafile.IsImage(image.Path) {
			return "", errors.New(textEditImageInvalid)
		}
		if image.Entity != "" && !known(image.Entity) {
			return "", errors.New(textEditImageEntity)
		}
	}
	for index, code := range input.Looks {
		if !known(code) || slices.Index(input.Looks, code) != index {
			return "", errors.New(textEditLookUnknown)
		}
	}
	if count := len(input.Images) + len(input.Looks); !external && count > rules.MaxInputs {
		return "", errors.New(textEditInputsOver(count, rules.MaxInputs))
	}
	target := nextPackage(c.Project, c.Shot)
	if err := applyPackage(w.options.LocalDir, c.Project, target, func() error {
		return w.writeEdit(ctx, c, target, editSpec{
			input: input, request: request, kit: kit, video: video, source: source, frozen: frozen, frozenImages: frozenImages, check: check, sourceSHA: sourceSHA, probe: probe,
			first: first, last: last, seconds: seconds, fingerprint: fingerprint, timing: timing,
		})
	}); err != nil {
		return "", err
	}
	return target, nil
}

// editOrigin — отпечаток постановки и тайминг источника правки: у попытки — из её workflow.json,
// у комплекта — отпечаток приёмки из plan/production-status.json (тайминг тогда даст init по
// текущему окну плана, nil). Undefined — значения нет.
func editOrigin(c *Context, kit bool) (any, any, error) {
	if !kit {
		return c.workflowValue("scene_sha256"), c.workflowValue("timing"), nil
	}
	status, ok := dynvalue.ReadJSONFile(filepath.Join(c.Project, filepath.FromSlash(acceptance.ProductionStatus)))
	if !ok {
		return dynvalue.Undefined, dynvalue.Undefined, nil
	}
	return dynvalue.GetPath(status, "shots", c.Shot, "scene_sha256"), dynvalue.Undefined, nil
}

// editSpec — проверенный вход новой попытки правки.
type editSpec struct {
	input               EditInput
	request             string
	kit                 bool
	video               string
	source, sourceSHA   string
	frozen              string
	frozenImages        []string
	check               func() error
	probe               EditProbe
	first, last         int
	seconds             float64
	fingerprint, timing any
}

// writeEdit создаёт попытку target: init, участок исходника, копии картинок и запись правки.
func (w *Workflow) writeEdit(ctx context.Context, c *Context, target string, spec editSpec) error {
	if err := w.run(ctx, c.Project, "shot_workflow", "init", c.Shot, "--dir", target, "--mode", "shot"); err != nil {
		return err
	}
	cut := filepath.Join(target, filepath.FromSlash(editSourceFile))
	external := spec.video == editFromExternal
	if err := w.cutVideo(ctx, spec.frozen, cut, spec.first, spec.last, spec.probe, external); err != nil {
		return err
	}
	if external {
		probe, err := w.probeVideo(ctx, cut)
		if err != nil {
			return err
		}
		if math.Abs(probe.Seconds-c.Window) > 1e-6 {
			return errors.New("Не удалось вырезать участок длиной с план. Выберите более раннее начало или другой ролик.")
		}
		if err := w.checkExternalEdit(c, spec.input.MotionDirection, probe); err != nil {
			return err
		}
		if spec.input.MotionDirection == "" {
			if err := checkExternalEditSize(cut, w.editRules(c)); err != nil {
				return err
			}
		}
		spec.seconds = probe.Seconds
	}
	cutSHA, ok := filedigest.File(cut)
	if !ok {
		return errors.New(textEditSourceMissing)
	}
	references := &dynvalue.Array{Items: []any{}}
	for index, image := range spec.input.Images {
		id := "R" + twoDigits(index+1)
		real, err := dynvalue.Realpath(image.Path)
		if err != nil {
			return err
		}
		path, digest, err := placeReference(target, id, spec.frozenImages[index])
		if err != nil {
			return err
		}
		entry := dynvalue.NewObject()
		entry.Set("id", id)
		entry.Set("role", referenceEntity)
		entry.Set("entity", orNull(nonEmpty(image.Entity)))
		if inside, err := filepath.Rel(c.Project, real); err == nil && !strings.HasPrefix(inside, "..") && !filepath.IsAbs(inside) {
			entry.Set("source", filepath.ToSlash(inside))
		}
		entry.Set("path", path)
		entry.Set("sha256", digest)
		entry.Set("approved", true)
		references.Items = append(references.Items, entry)
	}
	workflow, err := packageDocument(target, textWorkflowNotCreated)
	if err != nil {
		return err
	}
	record := dynvalue.NewObject()
	switch {
	case external:
		record.Set("from", editFromExternal)
		record.Set("package", nil)
		if spec.input.MotionDirection != "" {
			record.Set("motion_direction", spec.input.MotionDirection)
		}
	case spec.kit:
		record.Set("from", editFromKit)
		record.Set("package", nil)
	default:
		record.Set("from", editFromAttempt)
		record.Set("package", rel(c.Project, c.PackageDir))
	}
	record.Set("video", spec.video)
	if !external {
		record.Set("source", rel(c.Project, spec.source))
	}
	record.Set("source_sha256", spec.sourceSHA)
	record.Set("frame_rate", spec.probe.FrameRate)
	record.Set("start_frame", float64(spec.first))
	record.Set("end_frame", float64(spec.last))
	record.Set("start_seconds", float64(spec.first)/spec.probe.FPS)
	record.Set("end_seconds", float64(spec.last)/spec.probe.FPS)
	record.Set("path", editSourceFile)
	record.Set("sha256", cutSHA)
	record.Set("seconds", spec.seconds)
	record.Set("request", spec.request)
	// Имена героев с образом — для показа шага «Правка» до сборки запроса; выбор для запроса —
	// saved_looks.
	looked := &dynvalue.Array{Items: []any{}}
	for _, code := range spec.input.Looks {
		for _, entity := range shotEntities(c) {
			if entity.Code == code {
				item := dynvalue.NewObject()
				item.Set("code", code)
				item.Set("name", entity.Name)
				looked.Items = append(looked.Items, item)
			}
		}
	}
	record.Set("looks", looked)
	workflow.Set("generation_method", methodEdit)
	if model := dynvalue.Trim(spec.input.ShootingModel); model != "" {
		workflow.Set(shootingModelKey, model)
	}
	workflow.Set("edit", record)
	workflow.Set("references", references)
	looks := make([]any, len(spec.input.Looks))
	for index, code := range spec.input.Looks {
		looks[index] = code
	}
	workflow.Set("saved_looks", &dynvalue.Array{Items: looks})
	if !external && spec.fingerprint != dynvalue.Undefined {
		workflow.Set("scene_sha256", dynvalue.DeepClone(spec.fingerprint))
	}
	if spec.timing != dynvalue.Undefined && spec.timing != nil {
		workflow.Set("timing", dynvalue.DeepClone(spec.timing))
	}
	// Исходник и картинки утверждены окном: попытка начинается с видеопромпта. Этап пишется сразу —
	// set-stage переводит только на соседний этап вперёд.
	workflow.Set("stage", "keyframes_review")
	// Проверка входов и итоговая запись делят одну короткую границу публикации.
	lock := projectfs.LockProject(c.Project)
	defer lock.Unlock()
	if err := spec.check(); err != nil {
		return err
	}
	if err := projectfs.CheckWrite(c.Project); err != nil {
		return err
	}
	defer lock.Changed()
	return projectfs.WriteFile(filepath.Join(target, "workflow.json"), []byte(dynvalue.StringifyIndent(workflow, "  ")+"\n"), 0o666)
}

// nonEmpty — строка или nil для пустой.
func nonEmpty(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// checkEditMarks — метки видеопромпта попытки правки: видео только [#V01], картинки — референсы
// попытки (checkReferenceMarks).
func checkEditMarks(c *Context, prompt string) error {
	if isExternalEdit(c) {
		looks := len(savedlooks.Codes(prompt)) > 0 || savedlooks.Broken(prompt) != ""
		if editMotionDirection(c) != "" {
			if looks || strings.Contains(prompt, "[#") {
				return errors.New(textExternalMotionMarks)
			}
			return nil
		}
		if looks {
			return errors.New(textExternalEditLookMarks)
		}
	}
	for _, match := range editMarkAny.FindAllStringSubmatch(prompt, -1) {
		if match[1] != editVideoMark {
			return errors.New(textEditMarkUnknown(match[1]))
		}
	}
	return checkReferenceMarks(c, editMark.ReplaceAllString(prompt, ""))
}

// workflowRecord — поле key документа workflow (Undefined без документа).
func workflowRecord(workflow *dynvalue.Object, key string) any {
	if workflow == nil {
		return dynvalue.Undefined
	}
	return workflow.Value(key)
}

// method — способ попытки контекста для выбора модели: "edit", "references" или "" (по опорам).
// У новой попытки по референсам флаг ставит выбор запуска, поэтому значение берётся из флагов, а
// не из workflow.json.
func (c *Context) method() string {
	switch {
	case c.EditMethod:
		return methodEdit
	case c.SheetMethod:
		return methodSheet
	case c.ReferencesMethod:
		return methodReferences
	}
	return ""
}

// editAttachments — вложения и ключи контекста этапа prompt попытки правки: картинки попытки
// (attachedReferences, как у попытки по референсам), четыре кадра исходника правки через
// равные доли длины JPEG до promptFrameSide и ключ editVideo {request, seconds, source, video,
// path, frames, problem}. Ролик целиком агенту не передаётся: кадры показывают место, героев,
// свет и что проходит через кадр, а ход действия между ними задаёт постановка плана. Сбой
// извлечения кадра не останавливает задание: кадр отмечен attached=false, причина — в problem.
func (w *Workflow) editAttachments(ctx context.Context, c *Context, shot string) ([]string, *dynvalue.Object, *dynvalue.Array) {
	directory, dirErr := w.attachmentsDir(c.Project, shot)
	images, references := referenceAttachments(c, directory, dirErr)
	record := editRecord(c)
	problem := ""
	if dirErr != nil {
		problem = textPromptFramesFailed(dirErr.Error())
	}
	frames := &dynvalue.Array{Items: []any{}}
	source, err := packageFile(c, dynvalue.Get(record, "path"))
	seconds := dynvalue.ToNumber(dynvalue.Get(record, "seconds"))
	for index, sample := range videoSamples(seconds) {
		entry := dynvalue.NewObject()
		entry.Set("position", sample.position)
		entry.Set("seconds", sample.seconds)
		ok := false
		if err == nil && dirErr == nil {
			target := filepath.Join(directory, "edit-"+strconv.Itoa(index+1)+".jpg")
			if failure := w.options.ExtractFrame(ctx, source, sample.seek, target, promptFrameSide); failure != nil {
				if problem == "" {
					problem = textPromptFramesFailed(failure.Error())
				}
			} else {
				images = append(images, target)
				ok = true
			}
		}
		entry.Set("attached", ok)
		frames.Items = append(frames.Items, entry)
	}
	value := dynvalue.NewObject()
	value.Set("request", dynvalue.Get(record, "request"))
	value.Set("seconds", dynvalue.Get(record, "seconds"))
	value.Set("source", dynvalue.Get(record, "from"))
	value.Set("video", dynvalue.Get(record, "video"))
	if direction := editMotionDirection(c); direction != "" {
		value.Set("motion_direction", direction)
	}
	if err == nil {
		value.Set("path", rel(c.Project, source))
	} else {
		value.Set("path", nil)
	}
	value.Set("frames", frames)
	value.Set("problem", problem)
	return images, value, references
}

// editInputs — входы запроса правки: исходное видео в слоте видео режима, затем картинки попытки
// по порядку в слотах картинок. Подписи — «Исходное видео правки» и «Референс»: с ними входы
// попадут в принятый комплект.
func editInputs(c *Context, videoSlot string, imageSlot func(int) string) ([]providers.PaidInputItem, error) {
	approved, err := c.editApproved()
	if err != nil {
		return nil, err
	}
	if !approved {
		return nil, errors.New(textEditSourceChanged)
	}
	source, err := packageFile(c, dynvalue.Get(editRecord(c), "path"))
	if err != nil {
		return nil, err
	}
	inputs := []providers.PaidInputItem{{Flag: "input", Slot: videoSlot, Path: rel(c.Project, source), Role: roleEditSource}}
	items := referenceItems(c.Workflow)
	if isExternalEdit(c) && len(items) != 1 {
		return nil, errors.New(textExternalEditOneImage)
	}
	for index, item := range items {
		full, err := packageFile(c, dynvalue.Get(item, "path"))
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, providers.PaidInputItem{Flag: "input", Slot: imageSlot(index), Path: rel(c.Project, full), Role: roleEditImage})
	}
	return inputs, nil
}

// editPrompt — видеопромпт попытки правки для запроса: метка исходника [#V01] становится
// обозначением видео провайдера, метки картинок [#R01] — обозначением картинки по её месту.
func editPrompt(c *Context, rules *mediaapi.EditRules, prompt string) (string, error) {
	if err := checkEditMarks(c, prompt); err != nil {
		return "", err
	}
	order := []string{}
	for _, item := range referenceItems(c.Workflow) {
		order = append(order, dynvalue.ToString(dynvalue.Get(item, "id")))
	}
	// Рядом с видео модель принимает картинки и образы вместе в общем пределе: метки героев сверх
	// выбора окна его превысили бы.
	if count := len(order) + len(savedlooks.Codes(prompt)); count > rules.MaxInputs {
		return "", errors.New(textEditInputsOver(count, rules.MaxInputs))
	}
	prompt = editMark.ReplaceAllLiteralString(prompt, rules.VideoMention)
	return replaceReferenceMarks(prompt, order, rules.Mention), nil
}

// localMedia запускает локальную обработку в общем журнале и ждёт её фактический итог.
// Отмена вызывающего останавливает задание, но ответ ждёт уборки/публикации владельца;
// успешная публикация остаётся успехом при поздней отмене.
func (w *Workflow) localMedia(ctx context.Context, project, title, tool string, run func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.options.Jobs == nil {
		return errors.New("Менеджер локальных заданий недоступен.")
	}
	var runErr error
	info, err := w.options.Jobs.Start(jobs.Spec{Kind: jobs.KindTool, Title: title, Project: project, Steps: []jobs.Step{{Tool: tool, Label: title, Run: func(ctx context.Context, _ *jobs.StepContext) error { runErr = run(ctx); return runErr }}}})
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { w.options.Jobs.Cancel(info.ID, jobs.StoppedMessage) })
	defer stop()
	finished, err := w.options.Jobs.Wait(context.Background(), info.ID)
	if err != nil {
		return err
	}
	if finished.Status != jobs.StatusDone {
		if runErr != nil {
			return runErr
		}
		if finished.Error != nil {
			return errors.New(*finished.Error)
		}
		return errors.New("Локальная обработка не завершена.")
	}
	return nil
}
