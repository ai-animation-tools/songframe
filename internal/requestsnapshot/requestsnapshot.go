// Package requestsnapshot готовит неизменяемый запрос генерации локально, без отправки: снимок
// спецификации, промпта и входов в новой папке попытки и атомарная запись его JSON.
//
// Пакет не отправляет запросы и не выбирает провайдера: допустимую рабочую папку проверяет
// вызывающий (internal/mediarequest), ограничения сервиса — его адаптер. Байты request.json и
// attempt.json, а значит и request_sha256, зафиксированы эталоном request-snapshot: JSON пишется
// моделью значений toolrt (ключи по возрастанию, отступ 2, не-ASCII как есть, без NaN) + "\n".
package requestsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"songframe/internal/mediaapi"
	"songframe/internal/projectfs"
	"songframe/internal/toolrt"
)

// Тексты отказов (ValueError): media_request показывает их пользователю как есть.
const (
	textUnknownSchema    = "Неизвестная схема запроса."
	textNoKind           = "Не указан вид результата."
	textUnknownFields    = "Неизвестные поля запроса."
	textParameters       = "parameters должен быть объектом."
	textOutputs          = "Неверное число результатов."
	textInputsList       = "inputs должен быть списком."
	textInputFields      = "Неизвестные поля входа."
	textSlot             = "slot должен быть непустой строкой."
	textInputSHA         = "У входа нет корректного SHA-256."
	textSelectionFields  = "model_selection должен содержать только preferredModel, selectedModel и reason."
	textPreferredModel   = "preferredModel должен быть идентификатором модели или null."
	textSelectedModel    = "selectedModel должен совпадать с model запроса."
	textSelectionReason  = "reason должен быть непустой строкой с причиной выбора модели."
	textDirectoryExists  = "Нужна новая папка попытки; существующая не перезаписывается."
	textEmptyPrompt      = "Промпт пуст."
	textOwnVideoInputs   = "Входы своего видео плана — только изображения и исходное видео правки."
	textInputHashChanged = "Хеш входа отличается от указанного в запросе."
	textInputChanged     = "Вход изменился при подготовке."
	textSavedLooks       = "saved_looks должен быть непустым списком образов с полями code, entity, look и name."
)

// specFields — допустимые поля спецификации запроса; inputFields — допустимые поля входа.
var (
	specFields = map[string]bool{
		"schema_version": true, "shot": true, "provider": true, "kind": true, "command": true, "model": true,
		"model_selection": true, "parameters": true, "outputs": true, "inputs": true, "prompt_file": true,
		"saved_looks": true, "sheet": true,
	}
	// lookFields — поля образа сущности в saved_looks (mediaapi.SavedLookUse).
	lookFields      = []string{"code", "entity", "look", "name"}
	inputFields     = map[string]bool{"flag": true, "slot": true, "role": true, "path": true, "sha256": true}
	selectionFields = []string{"preferredModel", "selectedModel", "reason"}
	sha256Pattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Encoded — байты JSON зафиксированного запроса и журнала попытки. От них
// считается request_sha256, поэтому формат неизменен: ключи по кодовым точкам, отступ 2,
// не-ASCII как есть, NaN/бесконечность и одиночный суррогат — ValueError/UnicodeEncodeError.
func Encoded(value any) ([]byte, error) {
	text, err := toolrt.DumpsJSON(value, toolrt.DumpOptions{Indent: 2, Pretty: true, SortKeys: true, RejectNaN: true})
	if err != nil {
		return nil, err
	}
	return toolrt.EncodeUTF8(text + "\n")
}

// Digest — SHA-256 байтов Encoded(value) в hex: SHA подготовленного запроса.
func Digest(value any) (string, error) {
	data, err := Encoded(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// AtomicJSON заменяет файл через соседний временный файл со сбросом
// на диск. Состояние отправки должно пережить обрыв до получения ID; подписанные адреса и сырые
// ответы сервиса сюда не попадают. Права нового файла 0600 (зафиксированы эталоном).
// Ошибка записи — OSError (в CLI — общее сообщение без пути).
func AtomicJSON(path string, value any) error {
	data, err := Encoded(value)
	if err != nil {
		return err
	}
	if err := projectfs.WriteFile(path, data, 0o600); err != nil {
		return toolrt.OSErrorFrom(err, path)
	}
	return nil
}

// FileSHA — SHA-256 файла потоком. Ошибка — OSError.
func FileSHA(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", toolrt.OSErrorFrom(err, path)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", toolrt.OSErrorFrom(err, path)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// nonEmptyString — value — строка, непустая после обрезки крайних пробелов.
func nonEmptyString(value any) bool {
	text, ok := value.(string)
	return ok && toolrt.Strip(text) != ""
}

// requiredField указывает первое незаполненное поле спецификации.
func requiredField(field string) string {
	return "Поле " + field + " должно быть непустой строкой."
}

// requiredInputField отличает ошибку входа от ошибки самой спецификации.
func requiredInputField(field string) string {
	return "У входа нет непустого " + field + "."
}

// ValidateSpec проверяет общую форму спецификации без предположений о командах и слотах
// провайдера. spec — любое разобранное значение JSON; нарушение — ValueError, сообщение даёт первая
// нарушенная проверка, поэтому порядок проверок зафиксирован эталоном.
func ValidateSpec(value any) error {
	return validateSpec(value, false)
}

func validateSpec(value any, final bool) error {
	spec, ok := value.(*toolrt.Dict)
	if !ok || !toolrt.Equal(spec.Value("schema_version"), toolrt.NewInt(1)) {
		return toolrt.New(toolrt.ValueError, textUnknownSchema)
	}
	for _, field := range []string{"provider", "command", "model", "prompt_file"} {
		if !nonEmptyString(spec.Value(field)) {
			return toolrt.New(toolrt.ValueError, requiredField(field))
		}
	}
	if kind := spec.Value("kind"); !toolrt.Equal(kind, "image") && !toolrt.Equal(kind, "video") {
		return toolrt.New(toolrt.ValueError, textNoKind)
	}
	for _, key := range spec.Keys() {
		if !specFields[key] {
			return toolrt.New(toolrt.ValueError, textUnknownFields)
		}
	}
	parameters, hasParameters := spec.Get("parameters")
	if !hasParameters {
		parameters = toolrt.NewDict()
	}
	if _, ok := parameters.(*toolrt.Dict); !ok {
		return toolrt.New(toolrt.ValueError, textParameters)
	}
	count, hasCount := spec.Get("outputs")
	if !hasCount {
		count = toolrt.NewInt(1)
	}
	if number, ok := count.(toolrt.Int); !ok || number.Sign() < 1 {
		return toolrt.New(toolrt.ValueError, textOutputs)
	}
	inputs, hasInputs := spec.Get("inputs")
	if !hasInputs {
		inputs = []any{}
	}
	list, ok := inputs.([]any)
	if !ok {
		return toolrt.New(toolrt.ValueError, textInputsList)
	}
	for _, element := range list {
		item, ok := element.(*toolrt.Dict)
		if !ok {
			return toolrt.New(toolrt.ValueError, textInputFields)
		}
		for _, key := range item.Keys() {
			if !inputFields[key] {
				return toolrt.New(toolrt.ValueError, textInputFields)
			}
		}
		for _, field := range []string{"flag", "path"} {
			if !nonEmptyString(item.Value(field)) {
				return toolrt.New(toolrt.ValueError, requiredInputField(field))
			}
		}
		if slot, has := item.Get("slot"); has && !nonEmptyString(slot) {
			return toolrt.New(toolrt.ValueError, textSlot)
		}
		if digest, has := item.Get("sha256"); has {
			text, ok := digest.(string)
			if !ok || !sha256Pattern.MatchString(text) {
				return toolrt.New(toolrt.ValueError, textInputSHA)
			}
		}
	}
	if value, has := spec.Get("sheet"); has {
		sheet, _ := value.(*toolrt.Dict)
		// У перевода финала второй файл — сохранённый локально черновик.
		// Новый заказ по листу принимает только один PNG.
		validInputs := len(list) == 1
		if final {
			validInputs = len(list) == 2 && list[1].(*toolrt.Dict).Value("slot") == mediaapi.DraftSlot
		}
		if spec.Value("kind") != "video" || !validInputs || !nonEmptyString(sheet.Value("path")) || !nonEmptyString(sheet.Value("sha256")) {
			return toolrt.New(toolrt.ValueError, "Для съёмки по листу нужен один вход с сохранённым листом.")
		}
	}
	if value, has := spec.Get("model_selection"); has {
		selection, ok := value.(*toolrt.Dict)
		if !ok || selection.Len() != len(selectionFields) || !hasAll(selection, selectionFields) {
			return toolrt.New(toolrt.ValueError, textSelectionFields)
		}
		if preferred := selection.Value("preferredModel"); preferred != nil && !nonEmptyString(preferred) {
			return toolrt.New(toolrt.ValueError, textPreferredModel)
		}
		if !toolrt.Equal(selection.Value("selectedModel"), spec.Value("model")) {
			return toolrt.New(toolrt.ValueError, textSelectedModel)
		}
		if !nonEmptyString(selection.Value("reason")) {
			return toolrt.New(toolrt.ValueError, textSelectionReason)
		}
	}
	if value, has := spec.Get("saved_looks"); has {
		looks, ok := value.([]any)
		if !ok || len(looks) == 0 {
			return toolrt.New(toolrt.ValueError, textSavedLooks)
		}
		for _, element := range looks {
			look, ok := element.(*toolrt.Dict)
			if !ok || look.Len() != len(lookFields) || !hasAll(look, lookFields) {
				return toolrt.New(toolrt.ValueError, textSavedLooks)
			}
			for _, field := range lookFields {
				if _, isString := look.Value(field).(string); !isString {
					return toolrt.New(toolrt.ValueError, textSavedLooks)
				}
			}
			if !nonEmptyString(look.Value("code")) || !nonEmptyString(look.Value("look")) {
				return toolrt.New(toolrt.ValueError, textSavedLooks)
			}
		}
	}
	// Параметры должны кодироваться без NaN и одиночных суррогатов: иначе SHA не посчитать.
	_, err := Encoded(parameters)
	return err
}

// hasAll — все ключи есть в словаре (вместе с проверкой длины — ровно этот набор ключей).
func hasAll(dict *toolrt.Dict, keys []string) bool {
	for _, key := range keys {
		if !dict.Has(key) {
			return false
		}
	}
	return true
}

// Prepare готовит попытку; результат — зафиксированный запрос, дополненный полями
// request_sha256, prompt_text, work_dir и warnings (warnings пуст, его дополняет вызывающий
// предупреждениями адаптера). Читает спецификацию request (пути промпта и входов отсчитываются
// от её папки), проверяет общую форму и создаёт новую
// папку directory с prompt.txt, inputs/, request.json и attempt.json (status prepared).
//
// Папка появляется только целиком: всё собирается во временной .prepare-* рядом и
// переименовывается в конце, поэтому недописанный запрос отправить нельзя. Одинаковые байты
// входов копируются один раз с сохранением всех ролей. extraFields (FrozenFields адаптера)
// входят в запрос и его SHA. Существующая папка не перезаписывается.
func Prepare(request, directory string, extraFields *toolrt.Dict) (*toolrt.Dict, error) {
	request = toolrt.ResolvePath(request)
	directory = toolrt.ResolvePath(directory)
	value, err := toolrt.LoadJSONFile(request)
	if err != nil {
		return nil, err
	}
	if err := validateSpec(value, extraFields.Has("final_source")); err != nil {
		return nil, err
	}
	spec := value.(*toolrt.Dict)
	if toolrt.Exists(directory) {
		return nil, toolrt.New(toolrt.ValueError, textDirectoryExists)
	}
	base := filepath.Dir(request)
	promptSource := toolrt.ResolvePath(toolrt.JoinPath(base, spec.Value("prompt_file").(string)))
	promptBytes, err := os.ReadFile(promptSource)
	if err != nil {
		return nil, toolrt.OSErrorFrom(err, promptSource)
	}
	prompt, err := toolrt.DecodeUTF8(promptBytes)
	if err != nil {
		return nil, err
	}
	if toolrt.Strip(prompt) == "" {
		return nil, toolrt.New(toolrt.ValueError, textEmptyPrompt)
	}
	parent := filepath.Dir(directory)
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return nil, toolrt.OSErrorFrom(err, parent)
	}
	staging, err := os.MkdirTemp(parent, ".prepare-")
	if err != nil {
		return nil, toolrt.OSErrorFrom(err, parent)
	}
	// Временная заготовка: после переименования удалять нечего, при отказе удаляется целиком.
	defer os.RemoveAll(staging)
	frozen, digest, err := freeze(spec, base, staging, promptBytes, extraFields, "prepared")
	if err != nil {
		return nil, err
	}
	if err := os.Rename(staging, directory); err != nil {
		return nil, toolrt.OSErrorFrom(err, staging)
	}
	result := frozen.Clone()
	result.Set("request_sha256", digest)
	result.Set("prompt_text", prompt)
	result.Set("work_dir", directory)
	result.Set("warnings", []any{})
	return result, nil
}

// freeze собирает содержимое попытки в staging и возвращает зафиксированный запрос и его SHA.
// status — начальное состояние attempt.json: prepared для отправки сервису, manual_pending для
// ручной генерации вне приложения.
func freeze(spec *toolrt.Dict, base, staging string, promptBytes []byte, extraFields *toolrt.Dict, status string) (*toolrt.Dict, string, error) {
	if err := os.Mkdir(filepath.Join(staging, "inputs"), 0o777); err != nil {
		return nil, "", toolrt.OSErrorFrom(err, staging)
	}
	promptPath := filepath.Join(staging, "prompt.txt")
	if err := os.WriteFile(promptPath, promptBytes, 0o666); err != nil {
		return nil, "", toolrt.OSErrorFrom(err, promptPath)
	}
	inputs := []any{}
	copies := map[string]string{}
	specInputs, _ := spec.Value("inputs").([]any)
	for index, element := range specInputs {
		item := element.(*toolrt.Dict)
		source := toolrt.ResolvePath(toolrt.JoinPath(base, item.Value("path").(string)))
		digest, err := FileSHA(source)
		if err != nil {
			return nil, "", err
		}
		if declared, has := item.Get("sha256"); has && declared != digest {
			return nil, "", toolrt.New(toolrt.ValueError, textInputHashChanged)
		}
		name, copied := copies[digest]
		if !copied {
			name = "inputs/" + twoDigits(index+1) + strings.ToLower(toolrt.PathSuffix(source))
			target := filepath.Join(staging, filepath.FromSlash(name))
			if err := copyFile(source, target); err != nil {
				return nil, "", err
			}
			if again, err := FileSHA(target); err != nil {
				return nil, "", err
			} else if again != digest {
				return nil, "", toolrt.New(toolrt.ValueError, textInputChanged)
			}
			copies[digest] = name
		}
		info, err := os.Stat(source)
		if err != nil {
			return nil, "", toolrt.OSErrorFrom(err, source)
		}
		entry := toolrt.NewDict()
		for _, key := range []string{"flag", "slot", "role"} {
			if value, has := item.Get(key); has {
				entry.Set(key, value)
			}
		}
		entry.Set("path", name)
		entry.Set("sha256", digest)
		entry.Set("bytes", toolrt.NewInt(info.Size()))
		inputs = append(inputs, entry)
	}
	promptDigest, err := FileSHA(promptPath)
	if err != nil {
		return nil, "", err
	}
	frozen := toolrt.NewDict()
	frozen.Set("schema_version", toolrt.NewInt(1))
	frozen.Set("shot", spec.Value("shot"))
	frozen.Set("provider", spec.Value("provider"))
	frozen.Set("kind", spec.Value("kind"))
	frozen.Set("command", spec.Value("command"))
	frozen.Set("model", spec.Value("model"))
	frozen.Set("parameters", valueOr(spec, "parameters", toolrt.NewDict()))
	frozen.Set("outputs", valueOr(spec, "outputs", toolrt.NewInt(1)))
	frozen.Set("inputs", inputs)
	prompt := toolrt.NewDict()
	prompt.Set("path", "prompt.txt")
	prompt.Set("sha256", promptDigest)
	frozen.Set("prompt", prompt)
	// Метаданные адаптера входят в тот же SHA, но не навязываются другим провайдерам.
	for _, key := range extraFields.Keys() {
		frozen.Set(key, extraFields.Value(key))
	}
	if selection, has := spec.Get("model_selection"); has {
		frozen.Set("model_selection", selection)
	}
	// Образы сущностей запроса: какой образ аккаунта уходит у какого героя. Поле есть только у
	// запросов с образами и входит в SHA, поэтому подтверждение «Отправить» относится и к нему.
	if looks, has := spec.Get("saved_looks"); has {
		frozen.Set("saved_looks", looks)
	}
	// Вход скопирован по его фактическому содержимому. Подтверждение относится к тому же
	// листу, который режиссёр видел при утверждении текста и назначения панелей.
	if sheet, ok := spec.Value("sheet").(*toolrt.Dict); ok {
		if inputs[0].(*toolrt.Dict).Value("sha256") != sheet.Value("sha256") {
			return nil, "", toolrt.New(toolrt.ValueError, textInputHashChanged)
		}
		frozen.Set("sheet", sheet)
	}
	digest, err := Digest(frozen)
	if err != nil {
		return nil, "", err
	}
	if err := AtomicJSON(filepath.Join(staging, "request.json"), frozen); err != nil {
		return nil, "", err
	}
	state := toolrt.NewDict()
	state.Set("schema_version", toolrt.NewInt(1))
	state.Set("request_sha256", digest)
	state.Set("status", status)
	state.Set("downloads", []any{})
	if err := AtomicJSON(filepath.Join(staging, "attempt.json"), state); err != nil {
		return nil, "", err
	}
	return frozen, digest, nil
}

// valueOr — значение ключа или fallback.
func valueOr(dict *toolrt.Dict, key string, fallback any) any {
	if value, has := dict.Get(key); has {
		return value
	}
	return fallback
}

// twoDigits — число не короче двух цифр (с ведущим нулём).
func twoDigits(number int) string {
	text := toolrt.NewInt(int64(number)).String()
	if len(text) < 2 {
		return "0" + text
	}
	return text
}

// CopyFile — копирование байтов source в target без метаданных; цель перезаписывается.
// Ошибка — OSError.
func CopyFile(source, target string) error { return copyFile(source, target) }

func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return toolrt.OSErrorFrom(err, source)
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return toolrt.OSErrorFrom(err, target)
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return toolrt.OSErrorFrom(err, target)
	}
	if err := output.Close(); err != nil {
		return toolrt.OSErrorFrom(err, target)
	}
	return nil
}
