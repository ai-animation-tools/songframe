// Package acceptshot принимает результат плана в комплект assets/shots/Mxx по контракту assets
// (инструмент accept_shot), меняет участок уже принятого плана (Recut) и даёт общие шаги приёмки
// плану из опор (internal/staticshot). Режим --full копирует скачанный оригинал, уже
// совпадающий с окном плана и частотой кадров проекта, побайтово; --cut НАЧАЛО:КОНЕЦ и --review
// (рецепт пробы build_review) с --speed, --hold-first и --hold-last рендерят участок FFmpeg по
// фильтру, который считает buildreview.Prepare для одного плана. Рядом сохраняются входы, промпт,
// снимок запроса, индекс подготовки и манифест с параметрами обработки; затем записывается
// отпечаток приёмки, комплект проверяется assetpackage.ValidatePackage, наблюдается расход, обновляются
// представления и (с --clean) удаляются рабочие пакеты плана и использованная проба.
//
// ffprobe и ffmpeg ищутся через internal/mediacmd (пара компонентов приложения или имена в PATH);
// без них приёмка завершается общей ошибкой медиа (FileNotFoundError). Опция --preparation есть
// только в справке: приложение её не передаёт, и разбор её не поддерживает.
package acceptshot

import (
	"context"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"songframe/internal/assetpackage"
	"songframe/internal/buildreview"
	"songframe/internal/checkworkspace"
	"songframe/internal/costcheck"
	"songframe/internal/mediaapi"
	"songframe/internal/mediacmd"
	"songframe/internal/plural"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// Now — время UTC для имени папки прежнего комплекта (подменяется в тестах).
var Now = func() time.Time { return time.Now().UTC() }

// Тексты отказов и примечаний манифеста; их видит пользователь, формулировки зафиксированы
// эталоном testdata/golden/production-tools.
const (
	audioPolicy = "Звук генератора сохранён в оригинале; в монтаже используется непрерывная исходная песня."
	rebuildNote = "Принятые байты восстанавливаются копированием video; повтор фильтров сохраняет монтаж, " +
		"но не обещает побайтово одинаковое перекодирование."
	textHidden     = "Ошибка файлов попытки или медиа; сырой вывод скрыт."
	textSourceMiss = "Укажите пакет (--package) или папку попытки (--work-dir)."
	textCutFormat  = "Участок задаётся как НАЧАЛО:КОНЕЦ."
	textBadEdit    = "Принятый монтаж имеет неверный формат или число кадров."
)

// textCutMissing — отказ без участка: --cut задаётся кадрами сетки частоты проекта fps.
func textCutMissing(fps int64) string {
	return "Укажите участок: --review или --cut НАЧАЛО:КОНЕЦ на сетке " +
		strconv.FormatInt(fps, 10) + " " + plural.Word(int(fps), "кадр", "кадра", "кадров") + "/с."
}

// roleLabels — подписи ролей входов (опорные кадры, референсы, исходное видео правки) в манифесте комплекта.
var roleLabels = map[string]string{"first": "Первый кадр", "last": "Последний кадр", "middle": "Промежуточный кадр",
	"reference": "Референс", "edit_source": mediaapi.EditSourceRole}

// SupportRoleLabels — подписи ролей входов-опор (первый, промежуточный и последний кадр) в
// манифесте комплекта. Ими приложение отличает опору от референса и исходного видео правки,
// когда слот входа не говорит об этом (у провайдеров с одним слотом image).
func SupportRoleLabels() []string {
	return []string{roleLabels["first"], roleLabels["middle"], roleLabels["last"]}
}

// Parser — разбор аргументов accept_shot общим toolrt.ArgParser. Он знает одну
// необязательную группу: ею служит группа режима (--review | --cut | --full); группа источника,
// обязательность обеих групп и type=int удержаний проверяются в Run, usage и справка заданы
// готовым текстом. --preparation приложение не передаёт, и он не разбирается.
var Parser = toolrt.ArgParser{
	Prog:        "accept_shot",
	Description: "Перенос принятой генерации в комплект assets по контракту; @link README.md",
	Flags: []toolrt.Flag{
		{Name: "--package", Value: true, Help: "Папка пакета shot_workflow с workflow.json"},
		{Name: "--work-dir", Value: true, Help: "Папка попытки media_request с request.json и attempt.json"},
		{Name: "--review", Value: true, Help: "JSON рецепта пробы build_review с этим планом"},
		{Name: "--cut", Value: true, Metavar: "НАЧАЛО:КОНЕЦ", Help: "Участок оригинала на кадровой сетке проекта, конец исключительно"},
		{Name: "--full", Help: "Оригинал уже совпадает с окном и FPS: побайтовая копия"},
		{Name: "--speed", Value: true},
		{Name: "--speed-parts", Value: true, Metavar: "ЧАСТИ"},
		{Name: "--hold-first", Value: true},
		{Name: "--hold-last", Value: true},
		{Name: "--audio", Value: true, Help: "speech.wav для речевого плана"},
		{Name: "--audio-recipe", Value: true, Help: "audio-recipe.json к WAV"},
		{Name: "--clean", Help: "После проверки удалить все пакеты плана в plan/batches, переданный пакет очереди, пробу и пустые папки проб"},
		{Name: "--no-views", Help: "Не обновлять представления"},
		{Name: "--replace", Help: "Заменить уже принятый комплект: прежний переезжает в assets/replaced/Mxx/<время>"},
	},
	Positionals: []toolrt.Positional{{Name: "shot"}},
	Exclusive:   []string{"--review", "--cut", "--full"},
}

// usage и help — готовые тексты строки использования и справки (обязательные группы в круглых
// скобках и --preparation), зафиксированные эталоном testdata/golden/production-tools: общий
// ArgParser такие группы не печатает.
const usage = "использование: accept_shot [-h] (--package PACKAGE | --work-dir WORK_DIR)\n" +
	"                           (--review REVIEW | --cut НАЧАЛО:КОНЕЦ | --full)\n" +
	"                           [--speed SPEED] [--speed-parts ЧАСТИ]\n" +
	"                           [--hold-first HOLD_FIRST] [--hold-last HOLD_LAST]\n" +
	"                           [--audio AUDIO] [--audio-recipe AUDIO_RECIPE]\n" +
	"                           [--preparation [PREPARATION ...]] [--clean]\n" +
	"                           [--no-views] [--replace]\n" +
	"                           shot\n"

const help = usage + `
Перенос принятой генерации в комплект assets по контракту; @link README.md

аргументы:
  shot

параметры:
  -h, --help            показать справку и выйти
  --package PACKAGE     Папка пакета shot_workflow с workflow.json
  --work-dir WORK_DIR   Папка попытки media_request с request.json и
                        attempt.json
  --review REVIEW       JSON рецепта пробы build_review с этим планом
  --cut НАЧАЛО:КОНЕЦ    Участок оригинала на кадровой сетке проекта, конец
                        исключительно
  --full                Оригинал уже совпадает с окном и FPS: побайтовая копия
  --speed SPEED
  --speed-parts ЧАСТИ   Скорость по частям участка вместо --speed:
                        КОНЕЦ:СКОРОСТЬ через запятую, концы — кадры сетки
                        проекта, последний — конец участка
  --hold-first HOLD_FIRST
  --hold-last HOLD_LAST
  --audio AUDIO         speech.wav для речевого плана
  --audio-recipe AUDIO_RECIPE
                        audio-recipe.json к WAV
  --preparation [PREPARATION ...]
                        Дополнительные файлы подготовки: промпты кадров,
                        промежуточные изображения
  --clean               После проверки удалить все пакеты плана в
                        plan/batches, переданный пакет очереди, пробу и пустые
                        папки проб
  --no-views            Не обновлять представления
  --replace             Заменить уже принятый комплект: прежний переезжает в
                        assets/replaced/Mxx/<время>
`

// argError — отказ разбора аргументов: строка использования, «accept_shot: ошибка: …» и код 2.
func argError(message string) toolcli.Output {
	return toolcli.Output{Code: 2, Stderr: toolrt.TextMode(usage + "accept_shot: ошибка: " + message + "\n")}
}

func valueError(message string) error { return toolrt.New(toolrt.ValueError, message) }

func dict(value any) *toolrt.Dict {
	result, _ := value.(*toolrt.Dict)
	return result
}

// descriptor — {"path", "sha256", "bytes"} файла name в папке directory.
func descriptor(directory, name string) (*toolrt.Dict, error) {
	path := toolrt.JoinPath(directory, name)
	digest, err := assetpackage.FileSHA256(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, toolrt.OSErrorFrom(err, path)
	}
	return toolcli.Record("path", name, "sha256", digest, "bytes", toolrt.NewInt(info.Size())), nil
}

// copyFile копирует содержимое файла source в target (права 0644, без метаданных).
func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return toolrt.OSErrorFrom(err, source)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return toolrt.OSErrorFrom(err, target)
	}
	return nil
}

// writeJSON записывает JSON с отступом 2, без экранирования не-ASCII и с переводом строки в конце.
func writeJSON(path string, value any) error {
	text, err := toolrt.DumpsJSON(value, toolrt.Indented)
	if err != nil {
		return err
	}
	data, err := toolrt.EncodeUTF8(text + "\n")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return toolrt.OSErrorFrom(err, path)
	}
	return nil
}

// loadJSON читает и разбирает JSON-файл общим toolrt.LoadJSONFile.
func loadJSON(path string) (any, error) { return toolrt.LoadJSONFile(path) }

// mediaRun и mediaProbe позволяют проверять публикацию на подставных исполнителях,
// сохраняя единственный штатный запуск кодеков в mediacmd.
var mediaRun = mediacmd.AnimaticRun
var mediaProbe = mediacmd.AnimaticProbe

// run — run(args) build_animatic (общий mediacmd.AnimaticRun).
func run(ctx context.Context, program string, args ...string) ([]byte, error) {
	return mediaRun(ctx, program, args...)
}

// probe — probe(path) build_animatic (общий mediacmd.AnimaticProbe).
func probe(ctx context.Context, path string) (*toolrt.Dict, error) {
	return mediaProbe(ctx, path)
}

// attemptData — разрешённый источник приёмки: пакет, папка попытки, запрос, состояние и workflow.
type attemptData struct {
	packageDir, workDir string
	request, attempt    *toolrt.Dict
	workflow            *toolrt.Dict
}

// absolute — путь относительно корня проекта, разрешённый до реального.
func absolute(root, path string) string {
	if !filepath.IsAbs(path) {
		path = toolrt.JoinPath(root, path)
	}
	return toolrt.ResolvePath(path)
}

// resolvePackage — папка попытки с request.json и attempt.json; из пакета shot_workflow
// берётся request_dir.
func resolvePackage(packageDir, workDir, root string) (attemptData, error) {
	result := attemptData{}
	if packageDir != "" {
		result.packageDir = absolute(root, packageDir)
		value, err := loadJSON(toolrt.JoinPath(result.packageDir, "workflow.json"))
		if err != nil {
			return result, err
		}
		result.workflow = dict(value)
		if result.workflow == nil {
			return result, toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(value))
		}
		directory, _ := toolrt.DictGet(result.workflow, "request_dir", "request")
		name, ok := directory.(string)
		if !ok {
			return result, toolrt.Raise(toolrt.TypeError, "операция «/» неприменима: путь и %s", toolrt.TypeName(directory))
		}
		workDir = toolrt.JoinPath(result.packageDir, name)
	}
	if workDir == "" {
		return result, valueError(textSourceMiss)
	}
	result.workDir = absolute(root, workDir)
	request, err := loadJSON(toolrt.JoinPath(result.workDir, "request.json"))
	if err != nil {
		return result, err
	}
	attempt, err := loadJSON(toolrt.JoinPath(result.workDir, "attempt.json"))
	if err != nil {
		return result, err
	}
	result.attempt = dict(attempt)
	if result.attempt == nil {
		return result, toolrt.Raise(toolrt.AttributeError, "ожидается объект, получено: %s", toolrt.TypeName(attempt))
	}
	if !toolrt.Equal(result.attempt.Value("status"), "downloaded") || !toolrt.Truthy(result.attempt.Value("downloads")) {
		return result, valueError("Попытка не в состоянии downloaded: принимать нечего.")
	}
	result.request = dict(request)
	if result.request.Value("draft") == true {
		return result, valueError("Черновик доступен для пробы стыков. Для приёмки закажите финал.")
	}
	if result.request == nil {
		return result, valueError("request.json должен быть объектом.")
	}
	return result, nil
}

// nonEmpty — непустая после strip строка.
func nonEmpty(value any) bool {
	text, ok := value.(string)
	return ok && toolrt.Strip(text) != ""
}

// frozenRequestFiles — нужные приёмке файлы запроса до staging: промпт и входы внутри папки попытки.
func frozenRequestFiles(request *toolrt.Dict, workDir string) (string, []string, error) {
	prompt := dict(request.Value("prompt"))
	if prompt == nil || !nonEmpty(prompt.Value("path")) || !nonEmpty(prompt.Value("sha256")) {
		return "", nil, valueError("request.json: поле prompt должно быть объектом с path и sha256.")
	}
	inputs, ok := request.Value("inputs").([]any)
	if !ok {
		return "", nil, valueError("request.json: поле inputs должно быть списком объектов с path.")
	}
	local := func(name any, field string) (string, error) {
		text, ok := name.(string)
		if !ok || toolrt.Strip(text) == "" {
			return "", valueError("request.json: поле " + field + " должно содержать непустой относительный путь.")
		}
		outside := valueError("request.json: поле " + field + " должно задавать путь внутри папки попытки.")
		if filepath.IsAbs(text) || strings.HasPrefix(text, `\`) || (len(text) > 1 && text[1] == ':') {
			return "", outside
		}
		for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == '/' || r == '\\' }) {
			if part == ".." {
				return "", outside
			}
		}
		path := toolrt.ResolvePath(toolrt.JoinPath(workDir, text))
		if !toolrt.IsRelativeTo(path, toolrt.ResolvePath(workDir)) {
			return "", outside
		}
		if !toolrt.IsFile(path) {
			return "", valueError("request.json: файл для " + field + " не найден: " + filepath.ToSlash(filepath.Clean(text)) + ".")
		}
		return path, nil
	}
	promptFile, err := local(prompt.Value("path"), "prompt.path")
	if err != nil {
		return "", nil, err
	}
	files := []string{}
	for index, raw := range inputs {
		item := dict(raw)
		if item == nil {
			return "", nil, valueError("request.json: inputs[" + strconv.Itoa(index) + "] должен быть объектом с path.")
		}
		file, err := local(item.Value("path"), "inputs["+strconv.Itoa(index)+"].path")
		if err != nil {
			return "", nil, err
		}
		files = append(files, file)
	}
	return promptFile, files, nil
}

// Options — параметры Accept. Режим — Full либо участок: Review (путь рецепта пробы) или Cut
// (НАЧАЛО и КОНЕЦ — кадры сетки частоты проекта) со Speed (десятичная строка, как --speed; «1» — без
// изменения скорости) и удержаниями.
type Options struct {
	Package, WorkDir string
	Full             bool
	Review           *string
	Cut              *[2]toolrt.Int
	Speed            string
	// SpeedParts — скорость по частям участка Cut вместо Speed: конец каждой части (кадр сетки
	// проекта, исключительно) и её скорость; последняя часть кончается концом участка.
	SpeedParts         []SpeedPart
	HoldFirst          toolrt.Int
	HoldLast           toolrt.Int
	Audio, AudioRecipe string
	Clean, Replace     bool
	UpdateViews        bool
	// LocalDir — каталог состояния для наблюдения расхода.
	LocalDir string
}

// SpeedPart — часть участка со своей скоростью: конец части на кадровой сетке проекта
// (исключительно) и скорость десятичной строкой, как --speed.
type SpeedPart struct {
	End   int64
	Speed string
}

// editPart — часть участка после расчёта: кадры оригинала, скорость и кадры в плане.
type editPart struct {
	start, end, motion *big.Int
	speed              string
}

// editPlan — параметры обработки принятого участка: рецепт одного плана build_review либо
// фиксированный план полной копии.
type editPlan struct {
	filter              string
	frames              toolrt.Int
	start, end, motion  *big.Int
	holdFirst, holdLast *big.Int
	speed               string
	// parts — части скорости; пусто — одна скорость speed.
	parts           []editPart
	intervalSeconds []any
	durationChange  float64
}

// fullPlan — план режима --full: оригинал целиком, без скорости и удержаний.
func fullPlan(frames toolrt.Int, fps int64) editPlan {
	count := frames.Big()
	rate := strconv.FormatInt(fps, 10)
	return editPlan{
		filter: "fps=" + rate + ",trim=start_frame=0:end_frame=" + frames.String() + ",setpts=N/(" + rate + "*TB),setsar=1",
		frames: frames, start: big.NewInt(0), end: count, motion: count, holdFirst: big.NewInt(0), holdLast: big.NewInt(0),
		speed: "1", intervalSeconds: []any{0.0, intFloat(count) / float64(fps)},
	}
}

// intFloat — число кадров как float64 (ближайшее представимое); деление на fps после него даёт
// секунды, зафиксированные эталоном.
func intFloat(value *big.Int) float64 {
	result, _ := new(big.Float).SetInt(value).Float64()
	return result
}

// toInt — целое из значения JSON рецепта или аргумента: целое и bool как есть, float с
// отбрасыванием дробной части (NaN — ValueError, бесконечность — OverflowError), строка — по
// синтаксису десятичного целого toolrt.ParseIntText (иначе ValueError «не целое число: …»),
// прочее — TypeError. Тексты отказов зафиксированы эталоном.
func toInt(value any) (*big.Int, error) {
	switch item := value.(type) {
	case toolrt.Int:
		return item.Big(), nil
	case bool:
		if item {
			return big.NewInt(1), nil
		}
		return big.NewInt(0), nil
	case float64:
		if math.IsNaN(item) {
			return nil, toolrt.Raise(toolrt.ValueError, "NaN нельзя преобразовать в целое число")
		}
		if math.IsInf(item, 0) {
			return nil, toolrt.Raise(toolrt.OverflowError, "бесконечность нельзя преобразовать в целое число")
		}
		result, _ := new(big.Float).SetFloat64(math.Trunc(item)).Int(nil)
		return result, nil
	case string:
		parsed, ok := toolrt.ParseIntText(item)
		if !ok {
			return nil, toolrt.Raise(toolrt.ValueError, "не целое число: %s", toolrt.Repr(item))
		}
		return parsed.Big(), nil
	}
	return nil, toolrt.Raise(toolrt.TypeError, "ожидается число или строка, получено: %s", toolrt.TypeName(value))
}

// planEdit — параметры обрезки из рецепта пробы (того же оригинала) или аргументов; фильтр и длительности
// считает buildreview.Prepare по спецификации из одного плана с явным path оригинала. Участок с
// удержаниями обязан дать ровно окно плана.
func planEdit(ctx context.Context, shot, original string, frames toolrt.Int, fps int64, root string, options Options) (editPlan, error) {
	var cut [2]any
	var speed, holdFirst, holdLast any = options.Speed, options.HoldFirst, options.HoldLast
	var parts any
	if len(options.SpeedParts) > 0 {
		list := make([]any, 0, len(options.SpeedParts))
		for _, part := range options.SpeedParts {
			list = append(list, toolcli.Record("end_frame_exclusive", toolrt.NewInt(part.End), "speed", part.Speed))
		}
		parts = list
	}
	if options.Cut != nil {
		cut = [2]any{options.Cut[0], options.Cut[1]}
	}
	if options.Review != nil {
		document, err := loadJSON(*options.Review)
		if err != nil {
			return editPlan{}, err
		}
		shots, err := toolrt.DictGet(document, "shots", []any{})
		if err != nil {
			return editPlan{}, err
		}
		list, err := toolrt.Iter(shots)
		if err != nil {
			return editPlan{}, err
		}
		var item any
		for _, candidate := range list {
			id, err := toolrt.DictGet(candidate, "id", nil)
			if err != nil {
				return editPlan{}, err
			}
			if toolrt.Equal(id, shot) {
				item = candidate
				break
			}
		}
		if item == nil {
			return editPlan{}, valueError(shot + ": в рецепте пробы нет этого плана.")
		}
		other := valueError(shot + ": проба собрана не из этого оригинала.")
		kind, _ := toolrt.DictGet(item, "kind", nil)
		if !toolrt.Equal(kind, "video") {
			return editPlan{}, other
		}
		pathValue, err := toolrt.Item(item, "path")
		if err != nil {
			return editPlan{}, err
		}
		path, ok := pathValue.(string)
		if !ok {
			return editPlan{}, toolrt.Raise(toolrt.TypeError, "путь должен быть строкой, получено: %s", toolrt.TypeName(pathValue))
		}
		recipeDigest, err := assetpackage.FileSHA256(path)
		if err != nil {
			return editPlan{}, err
		}
		originalDigest, err := assetpackage.FileSHA256(original)
		if err != nil {
			return editPlan{}, err
		}
		if recipeDigest != originalDigest {
			return editPlan{}, other
		}
		for index, key := range []string{"source_start_frame", "source_end_frame_exclusive"} {
			if cut[index], err = toolrt.Item(item, key); err != nil {
				return editPlan{}, err
			}
		}
		speed, _ = toolrt.DictGet(item, "speed", "1")
		// Части скорости пробы — в записи рецепта (кадры оригинала и кадры в плане): участку нужны
		// только конец и скорость каждой части.
		if recorded, _ := toolrt.DictGet(item, "speed_parts", nil); recorded != nil {
			entries, err := toolrt.Iter(recorded)
			if err != nil {
				return editPlan{}, err
			}
			list := make([]any, 0, len(entries))
			for _, entry := range entries {
				end, err := toolrt.Item(entry, "source_end_frame_exclusive")
				if err != nil {
					return editPlan{}, err
				}
				partSpeed, err := toolrt.Item(entry, "speed")
				if err != nil {
					return editPlan{}, err
				}
				list = append(list, toolcli.Record("end_frame_exclusive", end, "speed", partSpeed))
			}
			parts = list
		}
		holdFirst, _ = toolrt.DictGet(item, "hold_first_frames", toolrt.NewInt(0))
		holdLast, _ = toolrt.DictGet(item, "hold_last_frames", toolrt.NewInt(0))
	} else if options.Cut == nil {
		return editPlan{}, valueError(textCutMissing(fps))
	}
	values := make([]*big.Int, 4)
	for index, raw := range []any{cut[0], cut[1], holdFirst, holdLast} {
		value, err := toInt(raw)
		if err != nil {
			return editPlan{}, err
		}
		values[index] = value
	}
	config := toolcli.Record(
		"scene", shot,
		"path", original,
		"kind", "video",
		"source_start_frame", toolrt.IntFromBig(values[0]),
		"source_end_frame_exclusive", toolrt.IntFromBig(values[1]),
		"speed", toolrt.Str(speed),
		"hold_first_frames", toolrt.IntFromBig(values[2]),
		"hold_last_frames", toolrt.IntFromBig(values[3]),
	)
	if parts != nil {
		config.Set("speed_parts", parts)
	}
	spec := toolcli.Record("schema_version", toolrt.NewInt(1), "shots", []any{config})
	prepared, err := buildreview.Prepare(ctx, spec, root)
	if err != nil {
		return editPlan{}, err
	}
	item := prepared.Value("shots").([]any)[0].(*toolrt.Dict)
	count := item.Value("frames").(toolrt.Int)
	if !toolrt.Equal(count, frames) {
		return editPlan{}, valueError("Участок с удержаниями даёт " + count.String() + " кадров, а окно плана — " + frames.String() + ".")
	}
	number := func(key string) *big.Int { return item.Value(key).(toolrt.Int).Big() }
	var planParts []editPart
	if recorded, ok := item.Get("speed_parts"); ok {
		for _, raw := range recorded.([]any) {
			part := raw.(*toolrt.Dict)
			value := func(key string) *big.Int { return part.Value(key).(toolrt.Int).Big() }
			planParts = append(planParts, editPart{
				start: value("source_start_frame"), end: value("source_end_frame_exclusive"),
				motion: value("motion_frames"), speed: part.Value("speed").(string),
			})
		}
	}
	return editPlan{
		parts:  planParts,
		filter: item.Value("filter").(string), frames: count,
		start: number("source_start_frame"), end: number("source_end_frame_exclusive"), motion: number("motion_frames"),
		holdFirst: number("hold_first_frames"), holdLast: number("hold_last_frames"),
		speed: item.Value("speed").(string), intervalSeconds: item.Value("source_interval_seconds").([]any),
		durationChange: item.Value("duration_change_seconds").(float64),
	}, nil
}

// renderEdit — участок оригинала по фильтру плана кодируется параметрами ENCODE build_animatic
// без звука ровно в frames кадров; результат обязан быть 1920×1080 с частотой проекта fps.
func renderEdit(ctx context.Context, original, filter string, frames toolrt.Int, target string, fps int64) error {
	args := append([]string{"-v", "error", "-nostdin", "-n", "-threads", "2", "-i", original, "-map", "0:v:0", "-vf", filter},
		mediacmd.Encode(fps)...)
	args = append(args, "-frames:v", frames.String(), target)
	if _, err := run(ctx, mediacmd.FFmpeg(), args...); err != nil {
		return err
	}
	probed, err := probe(ctx, target)
	if err != nil {
		return err
	}
	streams, _ := probed.Value("streams").([]any)
	for _, raw := range streams {
		stream := dict(raw)
		if stream == nil || !toolrt.Equal(stream.Value("codec_type"), "video") {
			continue
		}
		values := make([]any, 4)
		for index, key := range []string{"width", "height", "r_frame_rate", "nb_frames"} {
			if values[index], err = toolrt.Item(stream, key); err != nil {
				return err
			}
		}
		count, err := toInt(values[3])
		if err != nil {
			return err
		}
		if !toolrt.Equal(values[0], toolrt.NewInt(1920)) || !toolrt.Equal(values[1], toolrt.NewInt(1080)) ||
			!toolrt.Equal(values[2], strconv.FormatInt(fps, 10)+"/1") || count.Cmp(frames.Big()) != 0 {
			return valueError(textBadEdit)
		}
		return nil
	}
	return toolrt.New("StopIteration", "")
}

// CutPreview — параметры предпросмотра участка: кадры сетки проекта, скорость и удержания, как у --cut.
type CutPreview struct {
	Start, End int64
	Speed      string
	// SpeedParts — скорость по частям вместо Speed, как Options.SpeedParts.
	SpeedParts          []SpeedPart
	HoldFirst, HoldLast int64
}

// RenderCut — участок оригинала original так, как его отрендерит приёмка участка (--cut): тот же
// план buildreview (planEdit) и тот же рендер ровно в окно плана shot, без звука. Результат
// пишется во временный файл рядом с target и переименовывается в target: незаконченный рендер
// не выдаётся за готовый. Участок не по окну — та же ошибка, что у приёмки. Нужен предпросмотру
// до приёмки: кадры предпросмотра и принятого видео совпадают.
func RenderCut(ctx context.Context, root, shot, original string, cut CutPreview, target string) error {
	root = toolrt.ResolvePath(root)
	registry, err := sceneregistry.Load(root)
	if err != nil {
		return err
	}
	if err := sceneregistry.SameFPS(root, registry); err != nil {
		return err
	}
	frames, err := windowFrames(registry, shot)
	if err != nil {
		return err
	}
	fps := sceneregistry.FPS(registry.Value("fps"))
	bounds := [2]toolrt.Int{toolrt.NewInt(cut.Start), toolrt.NewInt(cut.End)}
	speed := cut.Speed
	if speed == "" {
		speed = "1"
	}
	options := Options{Cut: &bounds, Speed: speed, SpeedParts: cut.SpeedParts, HoldFirst: toolrt.NewInt(cut.HoldFirst), HoldLast: toolrt.NewInt(cut.HoldLast)}
	plan, err := planEdit(ctx, shot, original, frames, fps, root, options)
	if err != nil {
		return err
	}
	partial := target + ".partial.mp4"
	_ = os.Remove(partial)
	if err := renderEdit(ctx, original, plan.filter, frames, partial, fps); err != nil {
		_ = os.Remove(partial)
		return err
	}
	if err := os.Rename(partial, target); err != nil {
		_ = os.Remove(partial)
		return toolrt.OSErrorFrom(err, target)
	}
	return nil
}

// windowFrames — длина окна плана shot в кадрах: end_frame_exclusive − start_frame.
func windowFrames(registry *toolrt.Dict, shot string) (toolrt.Int, error) {
	var scene *toolrt.Dict
	scenes, _ := registry.Value("scenes").([]any)
	for _, raw := range scenes {
		if item := dict(raw); item != nil && toolrt.Equal(item.Value("id"), shot) {
			scene = item
			break
		}
	}
	if scene == nil {
		return toolrt.Int{}, valueError(shot + ": плана нет в сценарии.")
	}
	end, err := toolrt.Item(scene, "end_frame_exclusive")
	if err != nil {
		return toolrt.Int{}, err
	}
	start, err := toolrt.Item(scene, "start_frame")
	if err != nil {
		return toolrt.Int{}, err
	}
	difference, err := toolrt.Sub(end, start)
	if err != nil {
		return toolrt.Int{}, err
	}
	frames, err := strconv.ParseInt(toolrt.Str(difference), 10, 64)
	if err != nil {
		return toolrt.Int{}, toolrt.Raise(toolrt.TypeError, "число кадров плана должно быть целым")
	}
	return toolrt.NewInt(frames), nil
}

// acceptanceFingerprint — отпечаток постановки, по которой сделан комплект (scene_sha256 пакета),
// и текущий отпечаток плана.
// AcceptanceFingerprint — отпечаток постановки, по которой принимается план (scene_sha256 пакета
// или текущий), и текущий отпечаток; их расхождение — предупреждение «постановка изменилась».
// Общий для всех видов приёмки: план из опор (internal/staticshot) пишет тот же отпечаток.
func AcceptanceFingerprint(registry *toolrt.Dict, shot string, workflow *toolrt.Dict, root string) (string, string, error) {
	return acceptanceFingerprint(registry, shot, workflow, root)
}

func acceptanceFingerprint(registry *toolrt.Dict, shot string, workflow *toolrt.Dict, root string) (string, string, error) {
	castContext, err := sceneregistry.CastFor(root)
	if err != nil {
		return "", "", err
	}
	current, err := sceneregistry.SceneFingerprint(registry, shot, castContext)
	if err != nil {
		return "", "", err
	}
	var saved any
	if workflow != nil {
		saved = workflow.Value("scene_sha256")
	}
	if saved == nil {
		return current, current, nil
	}
	text, ok := saved.(string)
	if !ok || !sceneregistry.SHA256.MatchString(text) {
		return "", "", valueError(shot + ": scene_sha256 в workflow.json пакета должен состоять из 64 hex-символов.")
	}
	return text, current, nil
}

// RetireKit — retireKit для других видов приёмки (план из опор).
func RetireKit(root, shot string) (string, error) { return retireKit(root, shot) }

// retireKit — прежний комплект целиком переезжает в assets/replaced/Mxx/<время>: оплаченные
// оригиналы и манифест не удаляются.
func retireKit(root, shot string) (string, error) {
	current := toolrt.JoinPath(root, "assets", "shots", shot)
	archive := toolrt.JoinPath(root, "assets", "replaced", shot, Now().Format("20060102T150405Z"))
	if toolrt.Exists(archive) {
		relative, _ := toolrt.RelativeTo(archive, root)
		return "", valueError(shot + ": папка " + relative + " уже существует.")
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		return "", toolrt.OSErrorFrom(err, filepath.Dir(archive))
	}
	if err := os.Rename(current, archive); err != nil {
		return "", toolrt.OSErrorFrom(err, current)
	}
	return archive, nil
}

// removableWork — очистка вправе удалить папку: она внутри plan/batches или plan/awaiting (но не они
// сами), существует и не удерживается отправкой, готовым экспортом или ручным монтажом.
func removableWork(folder string, retained map[string]bool, batches, awaiting string) bool {
	for item := range retained {
		if folder == item || toolrt.IsRelativeTo(folder, item) || toolrt.IsRelativeTo(item, folder) {
			return false
		}
	}
	return toolrt.Exists(folder) && !checkworkspace.RetainWork(folder, false) && folder != batches && folder != awaiting &&
		(toolrt.IsRelativeTo(folder, batches) || toolrt.IsRelativeTo(folder, awaiting))
}

// sortedDirs — элементы папки по имени; нет папки — пусто.
func sortedDirs(folder string) []string {
	if !toolrt.IsDir(folder) {
		return nil
	}
	items, _ := toolrt.IterDir(folder)
	sort.Strings(items)
	return items
}

// planFolders — пакеты и пробы plan/batches, которые приёмка плана shot считает его рабочими: все их
// планы приняты (вместе с shot), и среди них shot или имя папки начинается с «shot-». Проба с
// незавершённым соседом сюда не входит. Удерживание монтажом здесь не проверяется: это removableWork.
func planFolders(root, shot, batches string) ([]string, error) {
	accepted := toolrt.NewSet()
	for _, manifest := range toolrt.Glob(toolrt.JoinPath(root, "assets", "shots"), "M*/manifest.json") {
		_ = accepted.Add(toolrt.PathName(filepath.Dir(manifest)))
	}
	_ = accepted.Add(shot)
	result := []string{}
	for _, folder := range sortedDirs(batches) {
		if !toolrt.IsDir(folder) {
			continue
		}
		owners, err := checkworkspace.PackageOwners(folder)
		if err != nil {
			return nil, err
		}
		if owners.Len() > 0 && owners.SubsetOf(accepted) && (owners.Contains(shot) || strings.HasPrefix(toolrt.PathName(folder), shot+"-")) {
			result = append(result, folder)
		}
	}
	return result, nil
}

// CleanupFolders — папки других попыток плана, которые удалит приёмка пакета packageDir с очисткой
// (cleanWork): тот же отбор, без самого пакета и папок внутри него или вокруг него. Пути — от корня
// проекта через «/», по имени. Ничего не удаляет: окно приёмки называет по этому списку оплаченные
// оригиналы, которые пропадут.
func CleanupFolders(root, shot, packageDir string) ([]string, error) {
	root = toolrt.ResolvePath(root)
	retained := checkworkspace.RetainedMontageFolders(root)
	batches := toolrt.ResolvePath(toolrt.JoinPath(root, "plan", "batches"))
	awaiting := toolrt.ResolvePath(toolrt.JoinPath(root, "plan", "awaiting"))
	accepted := toolrt.ResolvePath(packageDir)
	folders, err := planFolders(root, shot, batches)
	if err != nil {
		return nil, err
	}
	result := []string{}
	for _, folder := range folders {
		folder = toolrt.ResolvePath(folder)
		if folder == accepted || toolrt.IsRelativeTo(folder, accepted) || toolrt.IsRelativeTo(accepted, folder) ||
			!removableWork(folder, retained, batches, awaiting) {
			continue
		}
		relative, _ := toolrt.RelativeTo(folder, root)
		result = append(result, filepath.ToSlash(relative))
	}
	return result, nil
}

// CleanWork — cleanWork для других видов приёмки: после переноса комплекта удаляет попытки плана.
// При заданном списке разрешённых соседей повторный отбор может лишь сузить список.
func CleanWork(root, shot, packageDir string, allowed []string) ([]any, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(root); err != nil {
		return nil, err
	}
	lock.Changed()
	return cleanWork(root, shot, packageDir, packageDir, nil, allowed)
}

// cleanWork — после проверки комплекта удаляет переданный пакет, все пакеты плана в plan/batches и
// опустевшие папки проб; assets, очередь других планов и чужие пакеты не трогает.
func cleanWork(root, shot, packageDir, workDir string, review *string, allowed []string) ([]any, error) {
	root = toolrt.ResolvePath(root)
	retained := checkworkspace.RetainedMontageFolders(root)
	batches := toolrt.ResolvePath(toolrt.JoinPath(root, "plan", "batches"))
	awaiting := toolrt.ResolvePath(toolrt.JoinPath(root, "plan", "awaiting"))
	removed := []any{}
	removeDir := func(folder string) (bool, error) {
		folder = toolrt.ResolvePath(folder)
		if removableWork(folder, retained, batches, awaiting) {
			if err := os.RemoveAll(folder); err != nil {
				return false, toolrt.OSErrorFrom(err, folder)
			}
			relative, _ := toolrt.RelativeTo(folder, root)
			removed = append(removed, relative)
			return true, nil
		}
		return false, nil
	}
	for _, folder := range []string{packageDir, workDir} {
		if folder == "" {
			continue
		}
		done, err := removeDir(folder)
		if err != nil {
			return nil, err
		}
		if done {
			break
		}
	}
	// Использованная проба: её MP4 и рецепт внутри plan/batches, если папка не хранится монтажом.
	if review != nil {
		for _, extra := range []string{*review, toolrt.WithSuffix(*review, ".mp4")} {
			resolved := toolrt.ResolvePath(extra)
			kept := false
			for item := range retained {
				kept = kept || toolrt.IsRelativeTo(resolved, item)
			}
			if toolrt.Exists(extra) && toolrt.IsRelativeTo(resolved, batches) && !kept && !checkworkspace.RetainWork(filepath.Dir(resolved), false) {
				if err := os.Remove(extra); err != nil {
					return nil, toolrt.OSErrorFrom(err, extra)
				}
				relative, _ := toolrt.RelativeTo(toolrt.ResolvePath(extra), root)
				removed = append(removed, relative)
			}
		}
	}
	// Остальные пакеты и пробы, все планы которых уже приняты: проба с незавершённым соседом остаётся.
	folders, err := planFolders(root, shot, batches)
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		if allowed != nil {
			relative, _ := toolrt.RelativeTo(toolrt.ResolvePath(folder), root)
			if !slices.Contains(allowed, filepath.ToSlash(relative)) {
				continue
			}
		}
		if _, err := removeDir(folder); err != nil {
			return nil, err
		}
	}
	// Пустые папки проб: файлы уже удалены, папка не нужна.
	for _, folder := range sortedDirs(batches) {
		if !toolrt.IsDir(folder) {
			continue
		}
		if entries, err := os.ReadDir(folder); err == nil && len(entries) == 0 {
			if err := os.Remove(folder); err != nil {
				return nil, toolrt.OSErrorFrom(err, folder)
			}
			relative, _ := toolrt.RelativeTo(folder, root)
			removed = append(removed, relative)
		}
	}
	return removed, nil
}

// Accept собирает комплект assets/shots/<shot> из скачанного оригинала — полной копией
// (Full) или рендером участка (Review/Cut со скоростью и удержаниями).
func Accept(ctx context.Context, root, shot string, options Options) (*toolrt.Dict, error) {
	root = toolrt.ResolvePath(root)
	lock := projectfs.LockProject(root)
	held := true
	defer func() {
		if held {
			lock.Unlock()
		}
	}()
	if err := projectfs.CheckWrite(root); err != nil {
		return nil, err
	}
	data, err := resolvePackage(options.Package, options.WorkDir, root)
	if err != nil {
		return nil, err
	}
	selected := data.packageDir
	if selected == "" {
		selected = data.workDir
	}
	relative, err := filepath.Rel(root, selected)
	if err != nil {
		return nil, err
	}
	prefix := filepath.ToSlash(relative) + "/"
	// В отличие от снимка представлений, приёмке принадлежат также запрос,
	// журнал попытки и оригинал. Копия закрепляет их до освобождения общей границы.
	baseline, err := projectfs.SnapshotProjectIncluding(root, func(name string) bool {
		return strings.HasPrefix(name, prefix) && filepath.Base(name) != ".lock"
	})
	if err != nil {
		return nil, err
	}
	frozen, err := os.MkdirTemp("", "songframe-accept-input-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(frozen)
	if err := CopyKit(data.workDir, frozen); err != nil {
		return nil, err
	}
	lock.Unlock()
	held = false
	registry, err := sceneregistry.Load(root)
	if err != nil {
		return nil, err
	}
	if err := sceneregistry.SameFPS(root, registry); err != nil {
		return nil, err
	}
	var scene *toolrt.Dict
	scenes, _ := registry.Value("scenes").([]any)
	for _, raw := range scenes {
		if item := dict(raw); item != nil && toolrt.Equal(item.Value("id"), shot) {
			scene = item
			break
		}
	}
	if scene == nil {
		return nil, valueError(shot + ": плана нет в сценарии.")
	}
	end, err := toolrt.Item(scene, "end_frame_exclusive")
	if err != nil {
		return nil, err
	}
	start, err := toolrt.Item(scene, "start_frame")
	if err != nil {
		return nil, err
	}
	difference, err := toolrt.Sub(end, start)
	if err != nil {
		return nil, err
	}
	frames64, err := strconv.ParseInt(toolrt.Str(difference), 10, 64)
	if err != nil {
		return nil, toolrt.Raise(toolrt.TypeError, "число кадров плана должно быть целым")
	}
	frames := toolrt.NewInt(frames64)
	promptFile, inputFiles, err := frozenRequestFiles(data.request, frozen)
	if err != nil {
		return nil, err
	}
	request, attempt := data.request, data.attempt
	if !nonEmpty(request.Value("provider")) {
		return nil, valueError("В сохранённом запросе не указан провайдер.")
	}
	if requestShot := request.Value("shot"); (requestShot != nil && !toolrt.Equal(requestShot, shot)) || !toolrt.Equal(request.Value("kind"), "video") {
		return nil, valueError("Пакет относится к другому плану или не является видеозапросом.")
	}
	target := toolrt.JoinPath(root, "assets", "shots", shot)
	exists, err := kitExists(target)
	if err != nil {
		return nil, err
	}
	if exists && !options.Replace {
		return nil, valueError(shot + ": комплект уже есть в assets; замена выбранной версии — отдельное решение (--replace).")
	}
	downloads, _ := attempt.Value("downloads").([]any)
	firstPath, err := toolrt.Item(dict(downloads[0]), "path")
	if err != nil {
		return nil, err
	}
	original := toolrt.JoinPath(frozen, toolrt.Str(firstPath))
	if !toolrt.IsFile(original) {
		return nil, valueError("Скачанный оригинал не найден в попытке.")
	}
	// Своё видео плана сделано вне приложения без среза речи: даже у речевого плана в комплекте нет
	// speech.wav, а generation.lipsync говорит, что видео не получено липсинком по срезу.
	ownVideo := toolrt.Equal(request.Value("own_video"), true)
	lipsync := toolrt.Truthy(scene.Value("lipsync")) && !ownVideo
	if ownVideo {
		options.Audio, options.AudioRecipe = "", ""
	}
	if lipsync && options.Audio == "" {
		return nil, valueError(shot + ": речевой план требует --audio с точным WAV липсинка.")
	}
	sceneDigest, currentDigest, err := acceptanceFingerprint(registry, shot, data.workflow, root)
	if err != nil {
		return nil, err
	}
	// Повреждённый статус производства обнаруживается до переноса: комплект без записи отпечатка был бы устаревшим.
	status, err := sceneregistry.ReadProductionStatus(root)
	if err != nil {
		return nil, err
	}
	if _, err := sceneregistry.AcceptedFingerprints(status); err != nil {
		return nil, err
	}
	staging := toolrt.JoinPath(filepath.Dir(target), ".accept-"+shot)
	if toolrt.Exists(staging) {
		if err := os.RemoveAll(staging); err != nil {
			return nil, toolrt.OSErrorFrom(err, staging)
		}
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return nil, toolrt.OSErrorFrom(err, staging)
	}
	defer os.RemoveAll(staging)
	video, err := buildKit(ctx, root, shot, frames, sceneregistry.FPS(registry.Value("fps")), staging, original, promptFile, inputFiles, data, lipsync, options)
	if err != nil {
		return nil, err
	}
	replaced, err := PublishKit(ctx, root, shot, staging, sceneDigest, options.UpdateViews, true, baseline)
	if err != nil {
		return nil, err
	}
	relativeTarget, _ := toolrt.RelativeTo(target, root)
	var replacedValue any
	if replaced != "" {
		replacedValue, _ = toolrt.RelativeTo(replaced, root)
	}
	warnings := []any{}
	result := toolcli.Record("shot", shot, "target", relativeTarget, "frames", frames, "video_sha256", video.Value("sha256"),
		"scene_sha256", sceneDigest, "replaced", replacedValue, "observed_credits", nil, "cleaned", []any{}, "warnings", warnings)
	if sceneDigest != currentDigest {
		warnings = append(warnings, shot+": постановка плана изменилась после подготовки пакета; комплект принят по прежней постановке "+
			"и требует нового производства.")
	}
	if attempt.Value("credits_consumed") != nil {
		// Комплект уже перенесён: сбой записи наблюдения цены не отменяет приёмку, а возвращается предупреждением.
		learned, err := costcheck.Learn(root, data.workDir, "", options.LocalDir)
		var credits any
		if err == nil {
			credits, err = toolrt.Item(learned, "credits")
		}
		switch {
		case err == nil:
			result.Set("observed_credits", credits)
		case toolrt.IsAny(err, toolrt.ValueError, toolrt.OSError, toolrt.KeyError, toolrt.TypeError):
			// Предупреждение несёт текст ошибки, а не внутренний вид исключения.
			warnings = append(warnings, "Наблюдение расхода не записано: "+err.Error())
		default:
			return nil, err
		}
	}
	result.Set("warnings", warnings)
	if options.Clean {
		cleaned, err := func() ([]any, error) {
			lock := projectfs.LockProject(root)
			defer lock.Unlock()
			if err := projectfs.CheckWrite(root); err != nil {
				return nil, err
			}
			lock.Changed()
			return cleanWork(root, shot, data.packageDir, data.workDir, options.Review, nil)
		}()
		if err != nil {
			return nil, err
		}
		result.Set("cleaned", cleaned)
	}
	return result, nil
}

// buildKit собирает и проверяет медиа в отдельном staging; публикацией владеет PublishKit.
func buildKit(ctx context.Context, root, shot string, frames toolrt.Int, fps int64, staging, original, promptFile string,
	inputFiles []string, data attemptData, lipsync bool, options Options) (*toolrt.Dict, error) {
	request, attempt, workflow := data.request, data.attempt, data.workflow
	count, _ := strconv.ParseInt(frames.String(), 10, 64)
	if err := copyFile(original, toolrt.JoinPath(staging, "original.mp4")); err != nil {
		return nil, err
	}
	probed, err := probe(ctx, toolrt.JoinPath(staging, "original.mp4"))
	if err != nil {
		return nil, err
	}
	var media *toolrt.Dict
	streams, _ := probed.Value("streams").([]any)
	for _, raw := range streams {
		if stream := dict(raw); stream != nil && toolrt.Equal(stream.Value("codec_type"), "video") {
			media = stream
			break
		}
	}
	if media == nil {
		return nil, toolrt.New("StopIteration", "")
	}
	originalMedia := toolrt.NewDict()
	for _, key := range []string{"width", "height", "r_frame_rate", "duration", "nb_frames"} {
		if value, ok := media.Get(key); ok {
			originalMedia.Set(key, value)
		}
	}
	// Одинаковые байты входов хранятся одним файлом с несколькими ролями по контракту assets.
	inputs := []any{}
	names := map[string]string{}
	order := 0
	requestInputs := request.Value("inputs").([]any)
	for index, source := range inputFiles {
		item := dict(requestInputs[index])
		digest, err := assetpackage.FileSHA256(source)
		if err != nil {
			return nil, err
		}
		if _, ok := names[digest]; !ok {
			order++
			names[digest] = "generation-input-" + strconv.Itoa(order) + strings.ToLower(toolrt.PathSuffix(source))
			if err := copyFile(source, toolrt.JoinPath(staging, names[digest])); err != nil {
				return nil, err
			}
		}
		entry, err := descriptor(staging, names[digest])
		if err != nil {
			return nil, err
		}
		slot := item.Value("slot")
		if !toolrt.Truthy(slot) {
			slot = item.Value("flag")
		}
		role := item.Value("role")
		label, known := roleLabels[toolrt.Str(role)]
		_, isString := role.(string)
		switch {
		case known && isString:
			role = label
		case !toolrt.Truthy(role):
			role = "Вход генерации"
		}
		entry.Set("slot", slot)
		entry.Set("role", role)
		inputs = append(inputs, entry)
	}
	if err := copyFile(promptFile, toolrt.JoinPath(staging, "generation-prompt.txt")); err != nil {
		return nil, err
	}
	// Второй вариант видеопромпта попытки (оригинал или перевод, не отправленный в генерацию)
	// сохраняется рядом: пользователь видит в комплекте оба текста.
	counterpart := promptCounterpart(data)
	var counterpartDesc *toolrt.Dict
	if counterpart != nil {
		if err := copyFile(counterpart.source, toolrt.JoinPath(staging, counterpart.name)); err != nil {
			return nil, err
		}
		if counterpartDesc, err = descriptor(staging, counterpart.name); err != nil {
			return nil, err
		}
	}
	var audioEntry any
	if options.Audio != "" {
		if err := copyFile(options.Audio, toolrt.JoinPath(staging, "speech.wav")); err != nil {
			return nil, err
		}
		if audioEntry, err = descriptor(staging, "speech.wav"); err != nil {
			return nil, err
		}
		if options.AudioRecipe != "" {
			if err := copyFile(options.AudioRecipe, toolrt.JoinPath(staging, "audio-recipe.json")); err != nil {
				return nil, err
			}
		}
	}
	// grid — частота шкалы проекта в записи ffprobe (r_frame_rate).
	grid := strconv.FormatInt(fps, 10) + "/1"
	var plan editPlan
	if options.Full {
		nbFrames, _ := strconv.ParseInt(toolrt.Str(originalMedia.Value("nb_frames")), 10, 64)
		if !originalMedia.Has("nb_frames") {
			nbFrames = 0
		}
		// Целиком без перекодирования принимается только ролик в кадре проекта: другой размер
		// (например, видео, созданное вне приложения) приводится к 1920×1080 участком.
		if !toolrt.Equal(originalMedia.Value("r_frame_rate"), grid) || nbFrames != count ||
			!toolrt.Equal(originalMedia.Value("width"), toolrt.NewInt(1920)) || !toolrt.Equal(originalMedia.Value("height"), toolrt.NewInt(1080)) {
			return nil, valueError("Полный оригинал не совпадает с окном, кадром 1920×1080 и FPS; задайте участок.")
		}
		if err := copyFile(toolrt.JoinPath(staging, "original.mp4"), toolrt.JoinPath(staging, "video.mp4")); err != nil {
			return nil, err
		}
		plan = fullPlan(frames, fps)
	} else {
		if plan, err = planEdit(ctx, shot, toolrt.JoinPath(staging, "original.mp4"), frames, fps, root, options); err != nil {
			return nil, err
		}
		if err := renderEdit(ctx, toolrt.JoinPath(staging, "original.mp4"), plan.filter, frames, toolrt.JoinPath(staging, "video.mp4"), fps); err != nil {
			return nil, err
		}
	}
	speed, err := speedRecord(plan, fps)
	if err != nil {
		return nil, err
	}
	video, err := descriptor(staging, "video.mp4")
	if err != nil {
		return nil, err
	}
	originalDesc, err := descriptor(staging, "original.mp4")
	if err != nil {
		return nil, err
	}
	promptDesc, err := descriptor(staging, "generation-prompt.txt")
	if err != nil {
		return nil, err
	}
	snapshotInputs := []any{}
	for _, raw := range inputs {
		item := raw.(*toolrt.Dict)
		snapshotInputs = append(snapshotInputs, toolcli.Record("slot", item.Value("slot"), "role", item.Value("role"), "path", item.Value("path"), "sha256", item.Value("sha256")))
	}
	snapshot := toolrt.NewDict()
	for _, key := range []string{"provider", "command", "model"} {
		value, err := toolrt.Item(request, key)
		if err != nil {
			return nil, err
		}
		if key == "provider" {
			snapshot.Set("schema_version", toolrt.NewInt(1))
			snapshot.Set("shot", shot)
		}
		// Снимок сохраняет исполнителя исходного запроса, чтобы повтор сравнивал его с выбором проекта.
		snapshot.Set(key, value)
	}
	parameters, _ := toolrt.DictGet(request, "parameters", toolrt.NewDict())
	outputs, _ := toolrt.DictGet(request, "outputs", toolrt.NewInt(1))
	snapshot.Set("parameters", parameters)
	snapshot.Set("outputs", outputs)
	if source, ok := request.Value("final_source").(*toolrt.Dict); ok {
		// Привязка аккаунта нужна только при отправке, в принятый комплект не переносится.
		snapshot.Set("final_source", toolcli.Record("generation_id", source.Value("generation_id"), "request_sha256", source.Value("request_sha256")))
	}
	// Образы сущностей запроса — только у запросов с ними: повтор из комплекта перечисляет те же образы.
	if looks, ok := request.Get("saved_looks"); ok {
		snapshot.Set("saved_looks", looks)
	}
	snapshot.Set("request_sha256", attempt.Value("request_sha256"))
	snapshot.Set("inputs", snapshotInputs)
	if sheet := dict(request.Value("sheet")); sheet != nil && len(snapshotInputs) > 0 {
		// После очистки попытки исходником повтора станет копия из комплекта.
		copy := sheet.Clone()
		copy.Set("path", dict(snapshotInputs[0]).Value("path"))
		snapshot.Set("sheet", copy)
	}
	// Участок входа правки отличается от монтажа полученного результата в accepted_edit.
	if workflow != nil && workflow.Value("generation_method") == "edit" && len(snapshotInputs) > 0 {
		input := dict(snapshotInputs[0])
		if edit := dict(workflow.Value("edit")); edit != nil && input.Value("role") == mediaapi.EditSourceRole && edit.Value("sha256") == input.Value("sha256") {
			segment := toolrt.NewDict()
			for _, key := range []string{"from", "video", "start_frame", "end_frame", "frame_rate", "start_seconds", "end_seconds", "seconds", "sha256"} {
				if value, ok := edit.Get(key); ok {
					segment.Set(key, value)
				}
			}
			segment.Set("path", input.Value("path"))
			snapshot.Set("edit", segment)
		}
	}
	snapshot.Set("prompt", "generation-prompt.txt")
	snapshot.Set("prompt_sha256", promptDesc.Value("sha256"))
	snapshot.Set("generation_id", attempt.Value("generation_id"))
	snapshot.Set("service_status", attempt.Value("service_status"))
	snapshot.Set("path_base", "asset_directory")
	if generation, ok := attempt.Value("manual_generation").(*toolrt.Dict); ok {
		// Видео создано вне приложения: снимок хранит, откуда оно и что записал пользователь.
		snapshot.Set("provenance", "Видео создано вне приложения: "+toolrt.Str(generation.Value("source"))+".")
		snapshot.Set("manual_generation", generation)
	} else if toolrt.Truthy(attempt.Value("manual_result")) {
		snapshot.Set("provenance", "Исход отправки остался неизвестен; оригинал загружен пользователем из истории генераций сервиса, "+
			"ID задания неизвестен.")
	}
	if err := writeJSON(toolrt.JoinPath(staging, "generation-request.json"), snapshot); err != nil {
		return nil, err
	}
	generationInputs := []any{}
	for _, raw := range inputs {
		item := raw.(*toolrt.Dict)
		generationInputs = append(generationInputs, toolcli.Record("path", item.Value("path"), "sha256", item.Value("sha256"),
			"bytes", item.Value("bytes"), "slot", item.Value("slot"), "role", "Переданный кадр генерации"))
	}
	notes := []any{}
	if workflow != nil && toolrt.Truthy(workflow.Value("mode")) {
		notes = append(notes, "Режим согласования: "+toolrt.Str(workflow.Value("mode")))
	}
	// Промпты опор, референсы и описание плана — из попытки: по ним видно, как получены кадры.
	frameData, err := collectPreparation(root, data, staging)
	if err != nil {
		return nil, err
	}
	prepPairs := []any{"schema_version", toolrt.NewInt(1), "shot", shot, "path_base", "asset_directory"}
	if frameData.description != "" {
		prepPairs = append(prepPairs, "description", frameData.description)
	}
	prep := toolcli.Record(append(prepPairs,
		"generation_inputs", generationInputs, "frame_prompts", frameData.prompts, "references", frameData.references, "notes", notes,
		"reproduction_note", "Точные байты кадров сохранены. Повтор генерации по промпту не гарантирует тех же пикселей.")...)
	if err := writeJSON(toolrt.JoinPath(staging, "preparation.json"), prep); err != nil {
		return nil, err
	}
	unique := toolrt.NewDict()
	for _, raw := range inputs {
		item := raw.(*toolrt.Dict)
		unique.Set(toolrt.Str(item.Value("path")), toolcli.Record("path", item.Value("path"), "sha256", item.Value("sha256"), "bytes", item.Value("bytes")))
	}
	files := []any{}
	for _, key := range unique.Keys() {
		files = append(files, unique.Value(key))
	}
	files = append(files, promptDesc, originalDesc)
	files = append(files, frameData.files...)
	requestDesc, err := descriptor(staging, "generation-request.json")
	if err != nil {
		return nil, err
	}
	prepDesc, err := descriptor(staging, "preparation.json")
	if err != nil {
		return nil, err
	}
	versionOutput, err := run(ctx, mediacmd.FFmpeg(), "-version")
	if err != nil {
		return nil, err
	}
	versionText, err := toolrt.DecodeUTF8(versionOutput)
	if err != nil {
		return nil, err
	}
	lines := toolrt.SplitLines(versionText)
	if len(lines) == 0 {
		return nil, toolrt.New(toolrt.IndexError, "индекс за пределами списка")
	}
	sourceFPS := originalMedia.Value("r_frame_rate")
	conversion := "Исходная частота кадров совпадает со шкалой."
	if !toolrt.Equal(sourceFPS, grid) {
		conversion = "Выбор кадров без интерполяции движения."
	}
	// Неотправленный вариант видеопромпта стоит в generation сразу после отправленного prompt.
	promptPairs := []any{"source_shot", shot, "original", originalDesc, "original_media", originalMedia, "prompt", promptDesc}
	if counterpartDesc != nil {
		promptPairs = append(promptPairs, counterpart.key, counterpartDesc)
	}
	manifest := toolcli.Record(
		"schema_version", toolrt.NewInt(1),
		"shot", shot,
		"kind", "generated_video",
		"generation", toolcli.Record(append(promptPairs,
			"request", requestDesc,
			"generation_id", attempt.Value("generation_id"),
			"inputs", inputs,
			"lipsync", lipsync,
			"audio", audioEntry,
			"auxiliary_references", []any{},
			"preparation", toolcli.Record("index", prepDesc, "files", files),
		)...),
		"accepted_edit", toolcli.Record(
			"video", video,
			"fps", toolrt.NewInt(fps),
			"frames", frames,
			"duration_seconds", float64(count)/float64(fps),
			"source_interval_seconds", plan.intervalSeconds,
			"source_interval_end_exclusive", true,
			"source_frame_grid_fps", toolrt.NewInt(fps),
			"still_source_time_seconds", nil,
			"speed", speed,
			"hold_first_seconds", intFloat(plan.holdFirst)/float64(fps),
			"hold_last_seconds", intFloat(plan.holdLast)/float64(fps),
			"audio_policy", audioPolicy,
			"montage_source", video,
			"rebuild", toolcli.Record(
				"stages", []any{toolcli.Record("input", "original.mp4", "filter", plan.filter, "frames", frames)},
				"source", originalDesc,
				"ffmpeg_version", lines[0],
				"note", rebuildNote,
			),
			"source_frame_interval_exclusive", []any{toolrt.IntFromBig(plan.start), toolrt.IntFromBig(plan.end)},
			"source_fps", sourceFPS,
			"fps_conversion", conversion,
		),
	)
	// Своё видео плана: входов и промпта у генерации нет, комплект отмечает это явно.
	if toolrt.Equal(request.Value("own_video"), true) {
		manifest.Value("generation").(*toolrt.Dict).Set("own_video", true)
	}
	if err := writeJSON(toolrt.JoinPath(staging, "manifest.json"), manifest); err != nil {
		return nil, err
	}
	return video, nil
}

// speedRecord — accepted_edit.speed участка plan: множитель, точная дробь, длина выбранного
// отрезка оригинала и движения в плане, изменение длительности.
func speedRecord(plan editPlan, fps int64) (*toolrt.Dict, error) {
	speedValue, err := toolrt.NewDecimal(plan.speed)
	if err != nil {
		return nil, err
	}
	selectedValue, err := toolrt.NewDecimal(toolrt.IntFromBig(new(big.Int).Sub(plan.end, plan.start)))
	if err != nil {
		return nil, err
	}
	if selectedValue, err = selectedValue.Div(toolrt.DecimalInt(fps)); err != nil {
		return nil, err
	}
	factor, _ := strconv.ParseFloat(speedValue.FormatF(), 64)
	selected, _ := strconv.ParseFloat(selectedValue.FormatF(), 64)
	ratio, _ := new(big.Rat).SetString(speedValue.FormatF())
	if len(plan.parts) > 0 {
		// У участка из частей общий множитель — средняя скорость: отрезок оригинала к длине в плане.
		ratio = new(big.Rat).SetFrac(new(big.Int).Sub(plan.end, plan.start), plan.motion)
		factor, _ = ratio.Float64()
	}
	record := toolcli.Record(
		"factor", factor,
		"ratio", ratio.RatString(),
		"selected_source_seconds", selected,
		"motion_output_seconds", intFloat(plan.motion)/float64(fps),
		"duration_change_seconds", plan.durationChange,
	)
	if len(plan.parts) > 0 {
		parts := make([]any, 0, len(plan.parts))
		for _, part := range plan.parts {
			partRatio, ok := new(big.Rat).SetString(part.speed)
			if !ok {
				return nil, valueError("Неверная скорость части: " + part.speed)
			}
			partFactor, _ := partRatio.Float64()
			parts = append(parts, toolcli.Record(
				"source_frame_interval_exclusive", []any{toolrt.IntFromBig(part.start), toolrt.IntFromBig(part.end)},
				"factor", partFactor,
				"ratio", partRatio.RatString(),
				"motion_frames", toolrt.IntFromBig(part.motion),
			))
		}
		record.Set("parts", parts)
	}
	return record, nil
}

// sourceOrder — имена опций группы источника (--package, --work-dir) в порядке появления в
// аргументах (с сокращёнными префиксами и «=значение»), для текста конфликта взаимоисключающих опций.
func sourceOrder(args []string) []string {
	order := []string{}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		name, _, _ := strings.Cut(arg, "=")
		if len(name) <= 2 || !strings.HasPrefix(name, "--") {
			continue
		}
		for _, flag := range []string{"--package", "--work-dir"} {
			if strings.HasPrefix(flag, name) {
				order = append(order, flag)
			}
		}
	}
	return order
}

// Run — инструмент accept_shot на разрешённом корне проекта: разбор аргументов с группами
// источника и режима, участок --cut, приёмка и печать итога JSON.
func Run(ctx context.Context, root string, args []string, localDir string) toolcli.Output {
	parsed, exit := Parser.ParseArgs(args)
	if exit != nil {
		if exit.Code == 0 {
			return toolcli.Output{Code: 0, Stdout: toolrt.TextMode(help)}
		}
		return toolcli.Output{Code: exit.Code, Stderr: toolrt.TextMode(strings.Replace(exit.Stderr, Parser.Usage(), usage, 1))}
	}
	value := func(name string) string {
		if values := parsed.Values[name]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	present := func(name string) bool { _, ok := parsed.Values[name]; return ok }
	holds := map[string]toolrt.Int{"--hold-first": toolrt.NewInt(0), "--hold-last": toolrt.NewInt(0)}
	for _, name := range []string{"--hold-first", "--hold-last"} {
		if !present(name) {
			continue
		}
		number, ok := toolrt.ParseIntText(value(name))
		if !ok {
			return argError("аргумент " + name + ": не целое число: " + toolrt.Repr(value(name)))
		}
		holds[name] = number
	}
	if order := sourceOrder(args); present("--package") && present("--work-dir") && len(order) > 1 {
		second := order[len(order)-1]
		first := "--package"
		if second == "--package" {
			first = "--work-dir"
		}
		return argError("аргумент " + second + ": нельзя вместе с " + first)
	}
	if !present("--package") && !present("--work-dir") {
		return argError("нужен один из аргументов: --package --work-dir")
	}
	if !present("--review") && !present("--cut") && !parsed.Bools["--full"] {
		return argError("нужен один из аргументов: --review --cut --full")
	}
	printer := &toolcli.Printer{}
	options := Options{
		Package: value("--package"), WorkDir: value("--work-dir"), Full: parsed.Bools["--full"], Speed: value("--speed"),
		HoldFirst: holds["--hold-first"], HoldLast: holds["--hold-last"], Audio: value("--audio"),
		AudioRecipe: value("--audio-recipe"), Clean: parsed.Bools["--clean"], Replace: parsed.Bools["--replace"],
		UpdateViews: !parsed.Bools["--no-views"], LocalDir: localDir,
	}
	if !present("--speed") {
		options.Speed = "1"
	}
	if present("--speed-parts") {
		if present("--speed") {
			return argError("аргумент --speed-parts: нельзя вместе с --speed")
		}
		if !present("--cut") {
			return argError("аргумент --speed-parts: только вместе с --cut")
		}
		for _, item := range strings.Split(value("--speed-parts"), ",") {
			end, speed, found := strings.Cut(item, ":")
			number, ok := toolrt.ParseIntText(end)
			if !found || !ok || speed == "" {
				return argError("аргумент --speed-parts: ожидается КОНЕЦ:СКОРОСТЬ через запятую: " + toolrt.Repr(value("--speed-parts")))
			}
			end64, err := strconv.ParseInt(number.String(), 10, 64)
			if err != nil {
				return argError("аргумент --speed-parts: слишком большой кадр: " + number.String())
			}
			options.SpeedParts = append(options.SpeedParts, SpeedPart{End: end64, Speed: speed})
		}
	}
	if present("--review") {
		review := value("--review")
		options.Review = &review
	}
	result, err := func() (*toolrt.Dict, error) {
		// Пустой --cut означает отсутствие участка (проверка на истинность, как if args.cut).
		if text := value("--cut"); text != "" {
			parts := strings.Split(text, ":")
			numbers := []toolrt.Int{}
			for _, part := range parts {
				number, ok := toolrt.ParseIntText(part)
				if !ok {
					return nil, toolrt.Raise(toolrt.ValueError, "не целое число: %s", toolrt.Repr(part))
				}
				numbers = append(numbers, number)
			}
			if len(numbers) != 2 {
				return nil, valueError(textCutFormat)
			}
			options.Cut = &[2]toolrt.Int{numbers[0], numbers[1]}
		}
		return Accept(ctx, root, value("shot"), options)
	}()
	if err != nil {
		switch {
		case toolrt.Is(err, toolrt.ValueError) && !toolrt.Is(err, toolrt.JSONDecodeError):
			return printer.Fail(err.Error())
		case toolrt.IsAny(err, toolrt.ValueError, toolrt.OSError, toolrt.KeyError, toolrt.TypeError, "StopIteration"):
			return printer.Fail(textHidden)
		default:
			return printer.Crash(err)
		}
	}
	text, err := toolcli.JSON(result)
	if err != nil {
		return printer.Crash(err)
	}
	if err := printer.Print(text); err != nil {
		return printer.Crash(err)
	}
	return printer.Exit(0)
}

// promptVariant — неотправленный вариант видеопромпта попытки для комплекта: файл пакета source,
// имя name в комплекте и ключ key в manifest.generation.
type promptVariant struct {
	source, name, key string
}

// promptCounterpart — вариант видеопромпта пакета, который не ушёл в генерацию: при отправленном
// переводе (prompt.path = prompt.translation) — оригинал как generation-prompt.original.txt
// (generation.prompt_original), иначе перевод как generation-prompt.translation.txt
// (generation.prompt_translation). nil — пакета нет, у записи prompt нет вариантов или файла
// второго варианта нет.
func promptCounterpart(data attemptData) *promptVariant {
	if data.workflow == nil || data.packageDir == "" {
		return nil
	}
	record := dict(data.workflow.Value("prompt"))
	if record == nil {
		return nil
	}
	original, _ := record.Value("original").(string)
	translation, _ := record.Value("translation").(string)
	if original == "" || translation == "" {
		return nil
	}
	variant := &promptVariant{source: translation, name: "generation-prompt.translation.txt", key: "prompt_translation"}
	if toolrt.Equal(record.Value("path"), translation) {
		variant = &promptVariant{source: original, name: "generation-prompt.original.txt", key: "prompt_original"}
	}
	source := toolrt.ResolvePath(toolrt.JoinPath(data.packageDir, variant.source))
	if !toolrt.IsRelativeTo(source, data.packageDir) || !toolrt.IsFile(source) {
		return nil
	}
	variant.source = source
	return variant
}

// KitExists сообщает, что в target (assets/shots/Mxx) уже лежит принятый комплект. Пустая папка комплектом не
// считается: её оставляют откаты клипа, когда Git убирает файлы, но не каталог.
// Проверка общая для видео и сборки из опор и ничего не удаляет; публикацией владеет PublishKit.
func KitExists(target string) (bool, error) {
	entries, err := os.ReadDir(target)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(entries) > 0 {
		return true, nil
	}
	return false, nil
}

// kitExists сохраняет очистку пустого назначения обычной приёмки. Общая проверка
// KitExists доступна другим путям без записи до журнальной публикации.
func kitExists(target string) (bool, error) {
	exists, err := KitExists(target)
	if err != nil || exists {
		return exists, err
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}
