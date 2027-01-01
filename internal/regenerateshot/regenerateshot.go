// Package regenerateshot повторяет генерацию плана по сохранённому запросу без нового
// согласования (инструмент regenerate_shot). У результата берёт запрос только выбранной попытки.
// Для плана берёт последний запрос в plan/batches или plan/awaiting, иначе снимок принятого
// комплекта assets/shots/Mxx/generation-request.json. Создаёт новый пакет с попыткой retry_of и
// вопросом отправки для приложения, печатает request_sha256 и оценку стоимости. Отправку выполняет
// приложение после ответа send. Данных запроса нет или они в чужом формате — код 3.
//
// Инструмент работает в процессе приложения: шаги shot_workflow выполняет shotworkflow.Run,
// подготовку попытки — mediarequest.Prepare (подключённый адаптер) или requestsnapshot.Prepare,
// оценку — costcheck. Коды, stdout и тексты ошибок зафиксированы эталоном
// testdata/golden/production-tools.
package regenerateshot

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"songframe/internal/assetpackage"
	"songframe/internal/costcheck"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediarequest"
	"songframe/internal/projectfs"
	"songframe/internal/requestsnapshot"
	"songframe/internal/sceneregistry"
	"songframe/internal/shotworkflow"
	"songframe/internal/spend"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// noData — код завершения «нет данных запроса».
const noData = 3

// lookupError — класс исключения «нет данных или они в чужом формате»; Run завершает его кодом noData.
const lookupError = "LookupError"

// packageRoots — папки рабочих попыток.
var packageRoots = []string{"plan/batches", "plan/awaiting"}

// Parser — аргументы инструмента regenerate_shot (toolrt.ArgParser).
var Parser = toolrt.ArgParser{
	Prog:        "regenerate_shot",
	Description: "Повтор генерации плана по сохранённому запросу.",
	Flags: []toolrt.Flag{
		{Name: "--source", Value: true, Choices: []string{"auto", "package", "asset"}},
		{Name: "--package-dir", Value: true, Help: "Повторить только запрос указанной попытки плана"},
		{Name: "--work-dir", Value: true, Help: "Папка нового пакета; по умолчанию plan/batches/Mxx-attempt-NN"},
		{Name: "--prepare-only", Help: "Только создать попытку без отчёта о цене и остатке"},
		{Name: "--no-account", Help: "Не запрашивать остаток у аккаунта"},
		{Name: "--pricing", Value: true, Help: "Файл тарифов вместо таблицы адаптера провайдера (прогоны без расхода)"},
		{Name: "--json"},
	},
	Positionals: []toolrt.Positional{{Name: "shot"}},
}

// lookup — LookupError с текстом.
func lookup(message string) error { return toolrt.New(lookupError, message) }

// SceneOriginError отличает непригодный отпечаток постановки от отсутствия
// самого запроса. Инструмент сохраняет общий класс LookupError и код выхода.
type SceneOriginError struct {
	*toolrt.Exception
	Shot, Path string `json:"-"`
}

func (e *SceneOriginError) Unwrap() error { return e.Exception }

// inputNormalizer — необязательная возможность адаптера: снимок с короткими флагами входов
// приводится к объявленным слотам до проверки. Адаптер без неё получает спецификацию как есть.
type inputNormalizer interface {
	NormalizeInputs(ctx context.Context, spec *toolrt.Dict, timeout time.Duration) error
}

// dict — значение как словарь либо nil.
func dict(value any) *toolrt.Dict {
	result, _ := value.(*toolrt.Dict)
	return result
}

// nonEmpty — непустая после strip строка.
func nonEmpty(value any) bool {
	text, ok := value.(string)
	return ok && toolrt.Strip(text) != ""
}

// findPackageRequest ищет среди рабочих попыток. У результата важна
// конкретная попытка, у команды плана — время подготовки запроса.
func findPackageRequest(root, shot, selected string) (string, string) {
	type candidate struct {
		mtime               float64
		packageDir, request string
	}
	var candidates []candidate
	for _, base := range packageRoots {
		folder := toolrt.JoinPath(root, base)
		if !toolrt.IsDir(folder) {
			continue
		}
		for _, path := range toolrt.Glob(folder, "*/workflow.json") {
			if selected != "" && filepath.Dir(path) != selected {
				continue
			}
			data, _ := toolrt.ReadJSON(path)
			workflow := dict(data)
			if workflow == nil || !toolrt.Equal(workflow.Value("shot"), shot) || !toolrt.Truthy(workflow.Value("request_dir")) {
				continue
			}
			directory, ok := workflow.Value("request_dir").(string)
			if !ok {
				continue
			}
			request := toolrt.JoinPath(filepath.Dir(path), directory, "request.json")
			if info, err := os.Stat(request); err == nil && info.Mode().IsRegular() {
				candidates = append(candidates, candidate{float64(info.ModTime().UnixNano()) / 1e9, filepath.Dir(path), request})
			}
		}
	}
	if len(candidates) == 0 {
		return "", ""
	}
	// Порядок по (mtime, пакет, запрос): при равном времени решает путь.
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].mtime != candidates[j].mtime {
			return candidates[i].mtime < candidates[j].mtime
		}
		if candidates[i].packageDir != candidates[j].packageDir {
			return candidates[i].packageDir < candidates[j].packageDir
		}
		return candidates[i].request < candidates[j].request
	})
	last := candidates[len(candidates)-1]
	return last.packageDir, last.request
}

var sha256Text = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

// checkedPrompt — сверяет обязательный SHA-256 с точными байтами сохранённого промпта.
func checkedPrompt(path string, expected any, label string) (string, error) {
	text, ok := expected.(string)
	if !ok || !sha256Text.MatchString(text) {
		return "", lookup(label + ": у промпта нет корректного SHA-256.")
	}
	if !toolrt.IsFile(path) {
		return "", lookup(label + ": нет файла промпта " + toolrt.PathName(path) + ".")
	}
	digest, err := requestsnapshot.FileSHA(path)
	if err != nil {
		return "", err
	}
	if digest != strings.ToLower(text) {
		return "", lookup(label + ": хеш промпта отличается от сохранённого.")
	}
	return toolrt.ResolvePath(path), nil
}

// В повторе комплект и старая попытка могут исчезнуть. Рабочая копия
// листа всегда принадлежит новой попытке, как и при первом заказе.
const inheritedSheet = "references/sheet.png"

// savedSpec — переносит в спецификацию prepare только явно перечисленные поля.
func savedSpec(data *toolrt.Dict, shot string, kind any, inputs []any, promptFile string) (*toolrt.Dict, error) {
	if data.Has("final_source") {
		return nil, lookup("Чтобы заказать финал, выберите исходный черновик.")
	}
	spec := toolrt.NewDict()
	for _, key := range []string{"provider", "command", "model", "parameters", "outputs"} {
		value, err := toolrt.Item(data, key)
		if err != nil {
			return nil, err
		}
		spec.Set(key, value)
	}
	spec.Set("schema_version", toolrt.NewInt(1))
	spec.Set("shot", shot)
	spec.Set("kind", kind)
	spec.Set("inputs", inputs)
	spec.Set("prompt_file", promptFile)
	if value, ok := data.Get("model_selection"); ok {
		spec.Set("model_selection", value)
	}
	if sheet := dict(data.Value("sheet")); sheet != nil {
		copy := sheet.Clone()
		copy.Set("path", inheritedSheet)
		spec.Set("sheet", copy)
	}
	// Образы сущностей уходят и в повторе: промпт и параметры уже содержат их разметку и ID.
	if value, ok := data.Get("saved_looks"); ok {
		spec.Set("saved_looks", value)
	}
	return spec, nil
}

// entryFields — {key: item[key] for key in ("slot", "role", "sha256") if key in item}.
func entryFields(item *toolrt.Dict) *toolrt.Dict {
	entry := toolrt.NewDict()
	for _, key := range []string{"slot", "role", "sha256"} {
		if value, ok := item.Get(key); ok {
			entry.Set(key, value)
		}
	}
	return entry
}

// damaged — повреждение данных (KeyError, OSError, ValueError, TypeError) как LookupError с
// префиксом; прочие ошибки проходят как есть.
func damaged(prefix string, err error) error {
	if toolrt.IsAny(err, toolrt.KeyError, toolrt.OSError, toolrt.ValueError, toolrt.TypeError) {
		return lookup(prefix + err.Error())
	}
	return err
}

// specFromFrozen — спецификация из request.json попытки в общем зафиксированном формате.
func specFromFrozen(requestPath, shot string) (*toolrt.Dict, error) {
	value, _ := toolrt.ReadJSON(requestPath)
	data := dict(value)
	if data == nil || !toolrt.Equal(data.Value("schema_version"), toolrt.NewInt(1)) {
		return nil, lookup(requestPath + ": это не замороженный запрос попытки.")
	}
	spec, err := func() (*toolrt.Dict, error) {
		prompt, err := toolrt.Item(data, "prompt")
		if err != nil {
			return nil, err
		}
		promptDict := dict(prompt)
		if promptDict == nil || !nonEmpty(promptDict.Value("path")) {
			return nil, toolrt.New(toolrt.ValueError, "Промпт должен содержать path и sha256.")
		}
		rawInputs, err := toolrt.Item(data, "inputs")
		if err != nil {
			return nil, err
		}
		list, ok := rawInputs.([]any)
		if !ok {
			return nil, toolrt.New(toolrt.ValueError, "inputs должен быть списком.")
		}
		inputs := []any{}
		for _, raw := range list {
			item := dict(raw)
			if item == nil || !nonEmpty(item.Value("path")) {
				return nil, toolrt.New(toolrt.ValueError, "У входа нет непустого path.")
			}
			entry := entryFields(item)
			flag, err := toolrt.Item(item, "flag")
			if err != nil {
				return nil, err
			}
			entry.Set("flag", flag)
			entry.Set("path", toolrt.ResolvePath(toolrt.JoinPath(filepath.Dir(requestPath), item.Value("path").(string))))
			inputs = append(inputs, entry)
		}
		sha, err := toolrt.Item(promptDict, "sha256")
		if err != nil {
			return nil, err
		}
		promptFile, err := checkedPrompt(toolrt.JoinPath(filepath.Dir(requestPath), promptDict.Value("path").(string)), sha, requestPath)
		if err != nil {
			return nil, err
		}
		kind, err := toolrt.Item(data, "kind")
		if err != nil {
			return nil, err
		}
		return savedSpec(data, shot, kind, inputs, promptFile)
	}()
	if err != nil {
		return nil, damaged(requestPath+": повреждён замороженный запрос: ", err)
	}
	return spec, nil
}

// specFromAsset — снимок принятого комплекта по контракту accept_shot.
func specFromAsset(root, shot, asset string, data *toolrt.Dict) (*toolrt.Dict, error) {
	if data == nil {
		return nil, lookup("У плана " + shot + " нет снимка запроса в принятом комплекте.")
	}
	if provider := data.Value("provider"); !nonEmpty(provider) {
		return nil, lookup(shot + ": провайдер снимка " + toolrt.Repr(provider) + "; нужна непустая строка provider.")
	}
	if !toolrt.Equal(data.Value("schema_version"), toolrt.NewInt(1)) || !toolrt.Equal(data.Value("path_base"), "asset_directory") {
		return nil, lookup(shot + ": нужны schema_version=1 и path_base=asset_directory.")
	}
	if toolrt.Truthy(data.Value("elements")) || toolrt.Truthy(data.Value("audio_inputs")) {
		return nil, lookup(shot + ": дополнительные elements/audio_inputs не описаны в inputs; повтор невозможен.")
	}
	spec, err := func() (*toolrt.Dict, error) {
		prompt, err := toolrt.Item(data, "prompt")
		if err != nil {
			return nil, err
		}
		if !nonEmpty(prompt) {
			return nil, toolrt.New(toolrt.ValueError, "Промпт должен быть непустым именем файла.")
		}
		rawInputs, err := toolrt.Item(data, "inputs")
		if err != nil {
			return nil, err
		}
		list, ok := rawInputs.([]any)
		if !ok {
			return nil, toolrt.New(toolrt.ValueError, "inputs должен быть списком.")
		}
		inputs := []any{}
		for _, raw := range list {
			item := dict(raw)
			if item == nil || !nonEmpty(item.Value("path")) {
				return nil, toolrt.New(toolrt.ValueError, "У входа нет непустого path.")
			}
			// Именованный слот комплекта — вход input. Другие флаги должны быть сохранены явно.
			entry := entryFields(item)
			flag, _ := toolrt.DictGet(item, "flag", "input")
			entry.Set("flag", flag)
			path, err := assetpackage.DescriptorFile(asset, item, root)
			if err != nil {
				return nil, err
			}
			entry.Set("path", path)
			inputs = append(inputs, entry)
		}
		promptPath, err := assetpackage.DescriptorFile(asset, toolcli.Record("path", prompt), root)
		if err != nil {
			return nil, err
		}
		sha, err := toolrt.Item(data, "prompt_sha256")
		if err != nil {
			return nil, err
		}
		promptFile, err := checkedPrompt(promptPath, sha, shot)
		if err != nil {
			return nil, err
		}
		kind, _ := toolrt.DictGet(data, "kind", "video")
		return savedSpec(data, shot, kind, inputs, promptFile)
	}()
	if err != nil {
		return nil, damaged(shot+": повреждён снимок запроса: ", err)
	}
	return spec, nil
}

// validateSavedSpec — совместимость и сохранённые байты до создания нового пакета.
func validateSavedSpec(ctx context.Context, spec *toolrt.Dict, shot string) error {
	err := func() error {
		if err := requestsnapshot.ValidateSpec(spec); err != nil {
			return err
		}
		data, err := os.ReadFile(spec.Value("prompt_file").(string))
		if err != nil {
			return toolrt.OSErrorFrom(err, spec.Value("prompt_file").(string))
		}
		prompt, err := toolrt.DecodeUTF8(data)
		if err != nil {
			return err
		}
		if toolrt.Strip(prompt) == "" {
			return toolrt.New(toolrt.ValueError, "Промпт пуст.")
		}
		// Подготовка общая; ограничения сервиса проверяет только подключённый адаптер провайдера.
		if mediaadapters.Known(spec.Value("provider")) {
			service, err := mediaadapters.Lookup(spec.Value("provider"))
			if err != nil {
				return err
			}
			if normalizer, ok := service.(inputNormalizer); ok {
				if err := normalizer.NormalizeInputs(ctx, spec, 60*time.Second); err != nil {
					return err
				}
			}
			if validator, ok := service.(mediaapi.SpecValidator); ok {
				if err := validator.ValidateSpec(spec); err != nil {
					return err
				}
			}
			if validator, ok := service.(mediaapi.PromptValidator); ok {
				if _, err := validator.ValidatePrompt(prompt); err != nil {
					return err
				}
			}
		}
		for _, raw := range spec.Value("inputs").([]any) {
			item := dict(raw)
			path := toolrt.Str(item.Value("path"))
			if !toolrt.IsFile(path) {
				return toolrt.New(toolrt.ValueError, "Вход запроса отсутствует: "+path+".")
			}
			if expected, ok := item.Get("sha256"); ok {
				digest, err := requestsnapshot.FileSHA(path)
				if err != nil {
					return err
				}
				if !toolrt.Equal(digest, expected) {
					return toolrt.New(toolrt.ValueError, "Хеш входа "+toolrt.PathName(path)+" отличается от сохранённого.")
				}
			}
		}
		return nil
	}()
	if err != nil && toolrt.IsAny(err, toolrt.OSError, toolrt.ValueError, toolrt.TypeError) {
		return lookup(shot + ": сохранённый запрос нельзя повторить: " + err.Error())
	}
	return err
}

// nextAttemptDir — plan/batches/Mxx-attempt-NN со следующим номером после занятых: папок попыток
// и попыток, на которые ссылается журнал расхода (spend.UsedAttempts), — удалённая при приёмке
// попытка оставляет там запись, и новая под тем же именем смешала бы с ней свою.
func nextAttemptDir(root, shot string) string {
	batches := toolrt.JoinPath(root, "plan", "batches")
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(shot) + `-attempt-(\d+)$`)
	names := []string{}
	for _, path := range toolrt.Glob(batches, shot+"-attempt-*") {
		names = append(names, toolrt.PathName(path))
	}
	if used, err := spend.UsedAttempts(root); err == nil {
		for attempt := range used {
			if name, found := strings.CutPrefix(attempt, "plan/batches/"); found && !strings.Contains(name, "/") {
				names = append(names, name)
			}
		}
	}
	next := int64(1)
	for _, name := range names {
		if match := pattern.FindStringSubmatch(name); match != nil {
			number, _ := strconv.ParseInt(match[1], 10, 64)
			next = max(next, number+1)
		}
	}
	return toolrt.JoinPath(batches, shot+"-attempt-"+leftPad(next))
}

// leftPad — число не короче двух цифр (с ведущим нулём).
func leftPad(number int64) string {
	text := strconv.FormatInt(number, 10)
	if len(text) < 2 {
		return "0" + text
	}
	return text
}

// casefold — латинский id без крайних пробелов в нижнем регистре.
func casefold(text string) string { return strings.ToLower(toolrt.Strip(text)) }

// checkSettings — снимок должен соответствовать настройкам генерации проекта: иначе повтор
// молча сменит формат.
func checkSettings(spec, settings *toolrt.Dict, edit bool) ([]string, error) {
	parameters := dict(spec.Value("parameters"))
	if parameters == nil {
		parameters = toolrt.NewDict()
	}
	provider, err := toolrt.Item(settings, "provider")
	if err != nil {
		return nil, err
	}
	problems := []string{}
	if casefold(toolrt.Str(spec.Value("provider"))) != casefold(toolrt.Str(provider)) {
		problems = append(problems, "провайдер запроса "+toolrt.Str(spec.Value("provider"))+" отличается от провайдера проекта "+toolrt.Str(provider))
	}
	if value, ok := parameters.Get("resolution"); ok && mediarequest.DraftRules(spec) == nil && settings.Has("resolution") && !toolrt.Equal(toolrt.Str(value), settings.Value("resolution")) {
		problems = append(problems, "разрешение запроса "+toolrt.Str(value)+" отличается от настроек проекта "+toolrt.Str(settings.Value("resolution")))
	}
	if value, ok := parameters.Get("aspect_ratio"); ok && !(edit && value == "auto") && settings.Has("aspect_ratio") && !toolrt.Equal(toolrt.Str(value), settings.Value("aspect_ratio")) {
		problems = append(problems, "пропорции запроса "+toolrt.Str(value)+" отличаются от "+toolrt.Str(settings.Value("aspect_ratio")))
	}
	return problems, nil
}

// carrySpeech — речевой план: WAV липсинка и его рецепт переходят в новый пакет, если этот WAV уже
// входит в сохранённый запрос. Без них новую попытку нельзя принять, а после отправки WAV уже не
// подготовить заново. Источник — папка audio прежнего пакета или принятый комплект.
func carrySpeech(source, directory string, spec *toolrt.Dict) error {
	value, _ := toolrt.ReadJSON(toolrt.JoinPath(source, "audio-recipe.json"))
	recipe := dict(value)
	var output *toolrt.Dict
	if recipe != nil {
		output = dict(recipe.Value("output"))
	}
	if output == nil {
		return nil
	}
	name, ok := output.Value("path").(string)
	if !ok || toolrt.PathName(name) != name || !toolrt.IsFile(toolrt.JoinPath(source, name)) {
		return nil
	}
	digest, err := requestsnapshot.FileSHA(toolrt.JoinPath(source, name))
	if err != nil {
		return err
	}
	inside := false
	for _, raw := range spec.Value("inputs").([]any) {
		if item := dict(raw); item != nil && toolrt.Equal(item.Value("sha256"), digest) {
			inside = true
		}
	}
	if !toolrt.Equal(output.Value("sha256"), digest) || !inside {
		return nil
	}
	target := toolrt.JoinPath(directory, "audio")
	if err := os.MkdirAll(target, 0o755); err != nil {
		return toolrt.OSErrorFrom(err, target)
	}
	if err := requestsnapshot.CopyFile(toolrt.JoinPath(source, name), toolrt.JoinPath(target, name)); err != nil {
		return err
	}
	return requestsnapshot.CopyFile(toolrt.JoinPath(source, "audio-recipe.json"), toolrt.JoinPath(target, "audio-recipe.json"))
}

// workflow выполняет шаг shot_workflow в процессе; отказ — ValueError с текстом stderr (иначе
// stdout) инструмента.
func workflow(root string, args ...string) error {
	output := shotworkflow.Run(root, args)
	if output.Code == 0 {
		return nil
	}
	message := toolrt.Strip(output.Stderr)
	if message == "" {
		message = toolrt.Strip(output.Stdout)
	}
	return toolrt.New(toolrt.ValueError, message)
}

// Options — параметры Regenerate.
type Options struct {
	Source      string
	PackageDir  string
	WorkDir     string
	UseAccount  bool
	PrepareOnly bool
	PricingPath string
	// LocalDir — каталог состояния для наблюдений цен.
	LocalDir string
}

// savedSource читает запрос и отпечаток его постановки под одной границей проекта.
// Отсутствующий отпечаток нельзя заменить текущим: повтор тогда ложно скроет устаревание.
func savedSource(root, shot, sourceName, selected string) (*toolrt.Dict, string, *toolrt.Dict, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	source := sourceName
	if selected != "" {
		source = "package"
	} else if source == "" {
		source = "auto"
	}
	var spec, snapshot *toolrt.Dict
	packageDir := ""
	errorsList := []string{}
	if source == "auto" || source == "package" {
		found, request := findPackageRequest(root, shot, selected)
		if request != "" {
			packageDir = found
			// Повреждение выбранного запроса нельзя скрывать снимком assets.
			var err error
			if spec, err = specFromFrozen(request, shot); err != nil {
				return nil, "", nil, err
			}
		} else if selected != "" {
			return nil, "", nil, lookup(shot + ": запрос выбранной попытки больше недоступен. Откройте результат заново.")
		} else if source == "package" {
			return nil, "", nil, lookup("У плана " + shot + " нет пакета с подготовленной попыткой.")
		}
	}
	if spec == nil && (source == "auto" || source == "asset") {
		asset := toolrt.JoinPath(root, "assets", "shots", shot)
		raw, _ := toolrt.ReadJSON(toolrt.JoinPath(asset, "generation-request.json"))
		snapshot = dict(raw)
		value, err := specFromAsset(root, shot, asset, snapshot)
		switch {
		case err == nil:
			spec, packageDir = value, ""
		case toolrt.Is(err, lookupError):
			errorsList = append(errorsList, err.Error())
		default:
			return nil, "", nil, err
		}
	}
	if spec == nil {
		message := strings.Join(errorsList, " ")
		if message == "" {
			message = "У плана " + shot + " нет сохранённого запроса."
		}
		return nil, "", nil, lookup(message)
	}

	path := toolrt.JoinPath(packageDir, "workflow.json")
	if packageDir == "" {
		path = toolrt.JoinPath(root, "plan", "production-status.json")
	}
	value, damaged := toolrt.ReadJSON(path)
	document := dict(value)
	if packageDir == "" && document != nil {
		document = dict(document.Value("shots"))
		if document != nil {
			document = dict(document.Value(shot))
		}
	}
	digest := ""
	if document != nil {
		digest, _ = document.Value("scene_sha256").(string)
	}
	if damaged || !sceneregistry.SHA256.MatchString(digest) {
		return nil, "", nil, &SceneOriginError{
			Shot: shot, Path: path,
			Exception: toolrt.New(lookupError, shot+": не удалось прочитать отпечаток исходной постановки. Повтор остановлен; сохранённый запрос и оригинал остаются без изменений."),
		}
	}
	if snapshot != nil {
		snapshot.Set("scene_sha256", digest)
		document = snapshot
	}
	return spec, packageDir, document, nil
}

// inheritSource привязывает повтор к исходным байтам до публикации вопроса.
// Участок правки берём из новой копии запроса, а кадры стыков вместе с исходной
// квитанцией переносим отдельно, чтобы не зависеть от срока жизни старой попытки.
func inheritSource(root, directory, previous string, source, edit, frozen *toolrt.Dict) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	if err := projectfs.CheckWrite(root); err != nil {
		return err
	}
	path := toolrt.JoinPath(directory, "workflow.json")
	value, err := toolrt.LoadJSONFile(path)
	if err != nil {
		return err
	}
	document := dict(value)
	if document == nil {
		return lookup("Не удалось прочитать workflow.json новой попытки.")
	}
	document.Set("scene_sha256", source.Value("scene_sha256"))
	if sheet := dict(frozen.Value("sheet")); sheet != nil {
		// Только что зафиксированная копия принадлежит заказу. Проект
		// редактора и внешние изображения могли измениться после отправки.
		first := dict(frozen.Value("inputs").([]any)[0])
		file := filepath.Join(directory, "request", toolrt.Str(first.Value("path")))
		if err := projectfs.CopyVerifiedFile(file, filepath.Join(directory, inheritedSheet), toolrt.Str(sheet.Value("sha256"))); err != nil {
			return err
		}
		document.Set("generation_method", "sheet")
		document.Set("sheet", sheet)
	}
	if edit != nil {
		inputs, _ := frozen.Value("inputs").([]any)
		if len(inputs) == 0 || dict(inputs[0]) == nil || !nonEmpty(edit.Value("sha256")) || dict(inputs[0]).Value("sha256") != edit.Value("sha256") {
			return lookup("Участок правки не совпадает с исходным видео запроса.")
		}
		edit.Set("path", "request/"+toolrt.Str(dict(inputs[0]).Value("path")))
		document.Set("generation_method", "edit")
		document.Set("edit", edit)
	}
	if previous != "" {
		// Используем только связи из сохранённого пакета, без поиска нового источника.
		data, err := toolrt.DumpsJSON(source, toolrt.DumpOptions{})
		if err != nil {
			return err
		}
		origin, err := dynvalue.Parse([]byte(data))
		if err != nil {
			return err
		}
		names := shotworkflow.UsedFrameOrigins(root, previous, origin)
		if len(names) > 0 {
			target := filepath.Join(directory, "continuity")
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			paths := make([]any, len(names))
			for i, name := range names {
				paths[i] = name
			}
			document.Set("retry_frame_origins", paths)
			for _, name := range append(names, shotworkflow.FrameOriginsFile) {
				// Отсутствие квитанции или кадра покажет обычная проверка перед оплатой.
				from := filepath.Join(previous, "continuity", name)
				if _, err := os.Stat(from); os.IsNotExist(err) {
					continue
				}
				if err := requestsnapshot.CopyFile(from, filepath.Join(target, name)); err != nil {
					return err
				}
			}
		}
	}
	if err := toolrt.WriteJSONAtomic(path, document); err != nil {
		return err
	}
	lock.Changed()
	return nil
}

// У старых комплектов нет границ участка. Роль сохранена в самом запросе,
// а команду и слот сверяем с правилами провайдера, когда они доступны.
func hasEditInput(spec *toolrt.Dict) bool {
	inputs, _ := spec.Value("inputs").([]any)
	if len(inputs) == 0 || dict(inputs[0]) == nil || dict(inputs[0]).Value("role") != mediaapi.EditSourceRole {
		return false
	}
	adapter, _ := mediaadapters.Get(spec.Value("provider"))
	if provider, ok := adapter.(mediaapi.RulesProvider); ok {
		video := provider.RequestRules().Video
		if video == nil {
			return false
		}
		// Оба способа хранят участок первым входом, но используют разные команды и слоты.
		command, slot := spec.Value("command"), dict(inputs[0]).Value("slot")
		return (video.Edit != nil && command == video.Edit.Command && slot == video.Edit.VideoSlot) ||
			(video.Motion != nil && command == video.Motion.Command && slot == video.Motion.VideoSlot)
	}
	return true
}

// Regenerate создаёт новый пакет и подготовленную попытку по сохранённому
// запросу; результат — сведения для таблицы и JSON.
func Regenerate(ctx context.Context, root, shot string, options Options) (*toolrt.Dict, error) {
	spec, packageDir, source, err := savedSource(root, shot, options.Source, options.PackageDir)
	if err != nil {
		return nil, err
	}
	if err := validateSavedSpec(ctx, spec, shot); err != nil {
		return nil, err
	}
	project, err := sceneregistry.LoadProject(root, true)
	if err != nil {
		return nil, err
	}
	settings, err := sceneregistry.GenerationSettings(project, toolrt.Str(spec.Value("kind")))
	if err != nil {
		return nil, err
	}
	var edit *toolrt.Dict
	isEdit := hasEditInput(spec)
	if source.Value("generation_method") == "edit" || (isEdit && source.Has("edit")) {
		edit = dict(source.Value("edit"))
		if edit == nil || !isEdit || !edit.Has("start_seconds") || !edit.Has("end_seconds") || !edit.Has("seconds") {
			return nil, lookup("Нет данных участка правки.")
		}
	}
	mismatches, err := checkSettings(spec, settings, isEdit)
	if err != nil {
		return nil, err
	}
	if len(mismatches) > 0 {
		return nil, lookup(shot + ": " + strings.Join(mismatches, "; ") + ". Повтор остановлен.")
	}
	directory := options.WorkDir
	if directory == "" {
		directory = nextAttemptDir(root, shot)
	} else if !filepath.IsAbs(directory) {
		directory = toolrt.JoinPath(root, directory)
	}
	init := []string{"init", shot, "--dir", directory}
	if packageDir != "" {
		init = append(init, "--retry-of", packageDir)
	}
	if err := workflow(root, init...); err != nil {
		return nil, err
	}
	speechSource := toolrt.JoinPath(root, "assets", "shots", shot)
	if packageDir != "" {
		speechSource = toolrt.JoinPath(packageDir, "audio")
	}
	if err := carrySpeech(speechSource, directory, spec); err != nil {
		return nil, err
	}
	connected := mediaadapters.Known(spec.Value("provider"))
	prepared, err := func() (*toolrt.Dict, error) {
		temporary, err := os.MkdirTemp("", "regenerate-")
		if err != nil {
			return nil, toolrt.OSErrorFrom(err, os.TempDir())
		}
		defer os.RemoveAll(temporary)
		specPath := toolrt.JoinPath(temporary, "request.json")
		text, err := toolrt.DumpsJSON(spec, toolrt.Indented)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(specPath, []byte(text), 0o644); err != nil {
			return nil, toolrt.OSErrorFrom(err, specPath)
		}
		if connected {
			return mediarequest.Prepare(root, specPath, toolrt.JoinPath(directory, "request"))
		}
		return requestsnapshot.Prepare(specPath, toolrt.JoinPath(directory, "request"), nil)
	}()
	if err != nil {
		return nil, err
	}
	frozenValue, _ := toolrt.ReadJSON(toolrt.JoinPath(directory, "request", "request.json"))
	frozen := dict(frozenValue)
	if frozen == nil {
		return nil, toolrt.Raise(toolrt.TypeError, "нельзя обратиться по индексу или ключу: %s", toolrt.TypeName(frozenValue))
	}
	if err := inheritSource(root, directory, packageDir, source, edit, frozen); err != nil {
		return nil, err
	}
	if err := askInherited(root, directory); err != nil {
		return nil, err
	}
	// Приложение получает актуальную оценку отдельно при открытии подтверждения.
	if options.PrepareOnly {
		return toolcli.Record("shot", shot, "package", directory), nil
	}
	var report *toolrt.Dict
	if connected {
		pricing, err := costcheck.PricingFor(frozen, options.PricingPath, options.LocalDir)
		if err != nil {
			return nil, err
		}
		if report, err = costcheck.Check(ctx, frozen, pricing, nil, options.UseAccount, 60); err != nil {
			return nil, err
		}
	} else {
		report = toolrt.NewDict()
		for _, key := range []string{"model", "kind", "command", "parameters", "outputs"} {
			value, err := toolrt.Item(frozen, key)
			if err != nil {
				return nil, err
			}
			report.Set(key, value)
		}
		report.Set("estimate_credits", nil)
		report.Set("estimate_source", nil)
		report.Set("balance_credits", nil)
		report.Set("balance_source", "для провайдера не подключена проверка стоимости и баланса")
		report.Set("verdict", "cost_or_balance_unknown")
		report.Set("verdict_label", costcheck.VerdictLabel("cost_or_balance_unknown"))
		report.Set("reasons", []any{"Для провайдера " + toolrt.Str(spec.Value("provider")) + " не подключена проверка стоимости и баланса."})
	}
	workflowValue, _ := toolrt.ReadJSON(toolrt.JoinPath(directory, "workflow.json"))
	var retryOf any
	if document := dict(workflowValue); document != nil {
		retryOf = document.Value("retry_of")
	}
	promptText := toolrt.Str(prepared.Value("prompt_text"))
	sourceName := "asset"
	if packageDir != "" {
		sourceName = "package"
	}
	return toolcli.Record(
		"shot", shot,
		"package", directory,
		"work_dir", toolrt.JoinPath(directory, "request"),
		"retry_of", retryOf,
		"request_sha256", prepared.Value("request_sha256"),
		"provider", prepared.Value("provider"),
		"model", prepared.Value("model"),
		"parameters", prepared.Value("parameters"),
		"inputs", prepared.Value("inputs"),
		"prompt_chars", toolrt.NewInt(int64(toolrt.Len(promptText))),
		"warnings", prepared.Value("warnings"),
		"cost", report,
		"source", sourceName,
	), nil
}

// Run — инструмент regenerate_shot на разрешённом корне проекта: LookupError — код 3, ValueError —
// код 1 с текстом, прочие исключения — необработанная ошибка (toolrt.Unhandled).
func Run(ctx context.Context, root string, args []string, localDir string) toolcli.Output {
	parsed, exit := toolcli.Args(Parser, args)
	if exit != nil {
		return *exit
	}
	value := func(name string) string {
		if values := parsed.Values[name]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	printer := &toolcli.Printer{}
	info, err := Regenerate(ctx, root, value("shot"), Options{
		Source: value("--source"), PackageDir: value("--package-dir"), WorkDir: value("--work-dir"), UseAccount: !parsed.Bools["--no-account"], PrepareOnly: parsed.Bools["--prepare-only"],
		PricingPath: value("--pricing"), LocalDir: localDir,
	})
	if err != nil {
		switch {
		case toolrt.Is(err, lookupError):
			return toolcli.Output{Code: noData, Stderr: toolrt.TextMode(err.Error() + "\n")}
		case toolrt.Is(err, toolrt.ValueError):
			return printer.Fail(err.Error())
		default:
			return printer.Crash(err)
		}
	}
	if parsed.Bools["--json"] || parsed.Bools["--prepare-only"] {
		text, err := toolrt.DumpsJSON(info, toolrt.DumpOptions{})
		if err != nil {
			return printer.Crash(err)
		}
		if err := printer.Print(text); err != nil {
			return printer.Crash(err)
		}
		return printer.Exit(0)
	}
	retry := "принятого комплекта"
	if toolrt.Truthy(info.Value("retry_of")) {
		retry = toolrt.Str(info.Value("retry_of"))
	}
	parameters, err := toolrt.DumpsJSON(info.Value("parameters"), toolrt.DumpOptions{})
	if err != nil {
		return printer.Crash(err)
	}
	inputs, _ := info.Value("inputs").([]any)
	table, err := costcheck.Table(dict(info.Value("cost")))
	if err != nil {
		return printer.Crash(err)
	}
	lines := []string{
		"Пакет " + toolrt.Str(info.Value("package")) + " (повтор " + retry + "), запрос " + toolrt.Str(info.Value("request_sha256")),
		"Модель " + toolrt.Str(info.Value("model")) + ", параметры " + parameters + ", входов " + strconv.Itoa(len(inputs)) +
			", промпт " + toolrt.Str(info.Value("prompt_chars")) + " символов",
		table,
	}
	warnings, _ := info.Value("warnings").([]any)
	for _, warning := range warnings {
		lines = append(lines, "Предупреждение: "+toolrt.Str(warning))
	}
	for _, line := range lines {
		if err := printer.Print(line); err != nil {
			return printer.Crash(err)
		}
	}
	return printer.Exit(0)
}
