// Klingprobe — инструмент разработчика для проб сервиса генерации вне производства приложения:
// объявления моделей, остаток кредитов, загрузка файлов, отправка одного запроса по файлу пробы
// (изображение, видео или перевод черновика в финал), ожидание результата со скачиванием и лист сравнения картинок. Работает на встроенном клиенте MCP провайдера и том же входе,
// что приложение (providers/kling/credentials.json в профиле, SONGFRAME_LOCAL_DIR учитывается), поэтому
// отдельной авторизации не требует. В поставку не входит; запуск из корня модуля:
//
//	go run ./internal/providers/kling/cmd/klingprobe <команда> [аргументы]
//
// Платная граница: бесплатные команды сервиса вызываются только из явного списка freeTools,
// образ для пробы создаёт отдельная команда look-create (создание кредитов не тратит, удаление
// инструмент не делает — оно необратимо и идёт через окно образа или сайт провайдера),
// любая другая команда идёт через submit и уходит в сервис лишь с флагом --send. Без флага submit
// показывает конверт запроса и ничего не загружает и не отправляет; с --check — бесплатно делает
// всё, что --send делает до загрузки входов: сверяет файл пробы с объявлением модели (who_am_i),
// папку пробы — с прежними отправками, локальные входы — с типами загрузки, и называет остаток.
// Одна папка — одна платная отправка, исход каждой отправки записывается до и после вызова.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/providers/kling"
	"songframe/internal/providers/kling/mcp"
	"songframe/internal/store"
	"songframe/internal/toolrt"
)

// freeTools — команды сервиса без списания кредитов и без изменения аккаунта: только их
// принимает call. Генерация, создание и удаление образов сюда не входят.
var freeTools = map[string]bool{
	"who_am_i":                     true,
	"query_membership_and_credits": true,
	"query_tasks":                  true,
	"element_list":                 true,
	"element_get":                  true,
	"motion_library_list":          true,
}

// Исходы отправки в response.json. notSent и rejected — задание не создано, папку можно
// отправить снова; unknown — запрос мог создать оплаченное задание, повтор запрещён.
const (
	outcomeSubmitted = "submitted"
	outcomeNotSent   = "not_sent"
	outcomeRejected  = "rejected"
	outcomeUnknown   = "unknown"
)

// Ожидание в wait: пауза между опросами, общий предел и число подряд идущих сбоев опроса,
// после которого wait сдаётся (повторный запуск wait безопасен: он ничего не оплачивает).
const (
	pollInterval    = 10 * time.Second
	waitLimit       = 40 * time.Minute
	pollFailuresMax = 5
)

// lookTimeout — предел создания образа: загрузка снимков и element_create.
const lookTimeout = 3 * time.Minute

// probeKeys — допустимые ключи файла пробы: опечатка в ключе иначе молча дала бы запрос с
// умолчаниями сервера.
var probeKeys = map[string]bool{"tool": true, "model": true, "prompt_file": true, "arguments": true, "inputs": true, "draft_generation_id": true}

// usage — справка по командам.
const usage = `klingprobe — пробы генерации вне приложения (вход — как у приложения)

  whoami [файл]             объявления моделей (who_am_i) без блока user
  credits                   тариф и остаток кредитов
  tools [файл]              объявления команд (tools/list)
  call <команда> [JSON]     бесплатная команда: who_am_i, query_membership_and_credits, query_tasks,
                            element_list, element_get, motion_library_list
  upload <файл>             загрузка файла, печатает адрес
  look-create <имя> <вид> <описание> <главный снимок> <доп. снимок>...
                            образ в аккаунте тем же путём, что окно образа приложения
                            (вид: character, prop, location, costume; 1–3 доп. снимка);
                            бесплатно, печатает ID образа
  submit <probe.json> [--check | --send]
                            без флага — только конверт запроса, без сети; с --check — бесплатная
                            сверка с объявлением модели, типы и размеры входов, остаток кредитов;
                            с --send — та же сверка, загрузка входов, request.json, отправка,
                            response.json. Одна папка пробы — одна отправка
  wait <папка пробы | generationId> [папка]
                            опрос до завершения, query.json, результаты result-N.<расширение>
                            (видео — только без логотипа; у картинки — размер в точках), время
                            генерации и списание по разнице остатков
  sheet <лист.jpg|png> <картинка>... [--crop x,y,ширина,высота] [--height N] [--diff]
                            лист сравнения без сети: картинки в ряд одной высоты (не выше N,
                            по умолчанию 1080); --crop — один и тот же вырез долями кадра из
                            каждой; --diff — под каждой картинкой карта её различий с первой
                            (исходником) и в выводе доля и область изменений

Файл пробы (пути — от его папки; значения аргументов — строки, true/false или целые числа):
  {"tool": "omni_ref_video", "model": "kling-video-v3_0_omni", "prompt_file": "prompt.txt",
   "arguments": {"resolution": "720p"}, "inputs": {"video_1": "source.mp4", "image_1": "ref.png"}}
  {"tool": "image_to_image", "model": "kling-image-v4_0", "prompt_file": "prompt.txt",
   "arguments": {"img_resolution": "2k", "imageCount": 1}, "inputs": {"image_1": "source.png"}}
  {"tool": "draft_to_final_video", "model": "kling-video-v4_5_preview", "draft_generation_id": "номер задания 480p"}
  Для перевода нужен заказ с одной работой. --check и --send каждый раз получают свежую ссылку.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(context.Background(), os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "klingprobe:", err)
		os.Exit(1)
	}
}

// run — выполнение одной команды с новым сеансом MCP; sheet работает с локальными файлами и
// выполняется до обращения к профилю.
func run(ctx context.Context, command string, args []string) error {
	if command == "sheet" {
		return sheet(args)
	}
	stateDir, err := store.NewProfile(os.Getenv("SONGFRAME_LOCAL_DIR")).Path()
	if err != nil {
		return err
	}
	adapter := kling.New(stateDir)
	session := adapter.Client.NewSession(0, nil)
	open := func() error {
		_, err := session.Initialize(ctx)
		return err
	}
	switch command {
	case "whoami":
		if err := open(); err != nil {
			return err
		}
		body, err := session.Call(ctx, "who_am_i", toolrt.NewDict(), 0, nil)
		if err != nil {
			return err
		}
		if values, ok := body.(*toolrt.Dict); ok {
			values.Delete("user")
		}
		return output(body, optional(args, 0))
	case "credits":
		if err := open(); err != nil {
			return err
		}
		body, err := session.Call(ctx, "query_membership_and_credits", toolrt.NewDict(), 0, nil)
		if err != nil {
			return err
		}
		if values, ok := body.(*toolrt.Dict); ok {
			values.Delete("userId")
		}
		return output(body, "")
	case "tools":
		if err := open(); err != nil {
			return err
		}
		tools, err := session.Tools(ctx)
		if err != nil {
			return err
		}
		return output(tools, optional(args, 0))
	case "call":
		if len(args) < 1 {
			return errors.New("нужна команда сервиса")
		}
		arguments, err := freeCallArguments(args[0], optional(args, 1))
		if err != nil {
			return err
		}
		if err := open(); err != nil {
			return err
		}
		body, err := session.Call(ctx, args[0], arguments, 0, nil)
		if err != nil {
			return err
		}
		return output(body, "")
	case "upload":
		if len(args) < 1 {
			return errors.New("нужен файл")
		}
		if err := open(); err != nil {
			return err
		}
		url, err := session.Upload(ctx, args[0], nil)
		if err != nil {
			return err
		}
		fmt.Println(url)
		return nil
	case "look-create":
		draft, err := lookDraft(args)
		if err != nil {
			return err
		}
		look, err := adapter.CreateLook(ctx, draft, lookTimeout)
		if err != nil {
			return err
		}
		return output(record("id", look.ID, "name", look.Name), "")
	case "submit":
		if len(args) < 1 {
			return errors.New("нужен файл пробы")
		}
		send, check := hasFlag(args[1:], "--send"), hasFlag(args[1:], "--check")
		if send && check {
			return errors.New("--check и --send вместе не задаются")
		}
		return submit(ctx, session, args[0], send, check)
	case "wait":
		if len(args) < 1 {
			return errors.New("нужна папка пробы или generationId")
		}
		return wait(ctx, adapter, session, args[0], optional(args, 1))
	}
	return fmt.Errorf("неизвестная команда %q\n\n%s", command, usage)
}

// lookDraft — черновик образа из аргументов look-create; правила провайдера (имя, описание,
// число снимков) проверяет CreateLook до загрузки.
func lookDraft(args []string) (mediaapi.SavedLookDraft, error) {
	if len(args) < 5 {
		return mediaapi.SavedLookDraft{}, errors.New("нужны имя, вид, описание, главный снимок и хотя бы один дополнительный")
	}
	return mediaapi.SavedLookDraft{Name: args[0], Kind: args[1], Description: args[2], Cover: args[3], Extra: args[4:]}, nil
}

// freeCallArguments — аргументы бесплатной команды из JSON-объекта; команда вне freeTools
// отклоняется до сети, чтобы call не стал обходом платной границы.
func freeCallArguments(name, text string) (*toolrt.Dict, error) {
	if !freeTools[name] {
		return nil, fmt.Errorf("команда %q не входит в бесплатные; платные — через submit --send", name)
	}
	if text == "" {
		return toolrt.NewDict(), nil
	}
	value, err := toolrt.LoadsJSON(text)
	if err != nil {
		return nil, err
	}
	values, ok := value.(*toolrt.Dict)
	if !ok {
		return nil, errors.New("аргументы — JSON-объект")
	}
	return values, nil
}

// probe — разобранный файл пробы: команда, модель, промпт, аргументы строками (по возрастанию
// имени) и входы с путями от папки пробы (по возрастанию слота).
type probe struct {
	dir       string
	tool      string
	model     string
	prompt    string
	draftID   string
	arguments [][2]string // имя и значение строкой
	inputs    [][2]string // слот и локальный путь или https-адрес
}

// argumentText — значение аргумента строкой, как его ждёт сервер: строка как есть, логическое —
// true/false, целое — десятичной записью. Дробные числа, списки и объекты отклоняются: сервер
// объявляет допустимые значения строками («9», а не «9.0»).
func argumentText(name string, value any) (string, error) {
	switch item := value.(type) {
	case string:
		return item, nil
	case bool:
		if item {
			return "true", nil
		}
		return "false", nil
	case toolrt.Int:
		return item.String(), nil
	}
	return "", fmt.Errorf("аргумент %s: значение — строка, true/false или целое число", name)
}

// loadProbe проверяет файл пробы. Для перевода вместо промпта, аргументов и входов
// нужен номер заказа. Сохранять в файле ссылку из прежнего опроса нельзя.
func loadProbe(path string) (*probe, error) {
	value, err := toolrt.LoadJSONFile(path)
	if err != nil {
		return nil, err
	}
	values, ok := value.(*toolrt.Dict)
	if !ok {
		return nil, errors.New("файл пробы — JSON-объект")
	}
	for _, key := range values.Keys() {
		if !probeKeys[key] {
			return nil, fmt.Errorf("неизвестный ключ файла пробы %q", key)
		}
	}
	text := func(key string) string {
		item, _ := values.Value(key).(string)
		return item
	}
	result := &probe{dir: filepath.Dir(path), tool: text("tool"), model: text("model")}
	video := kling.RequestRules().Video
	if result.tool == video.FinalCommand {
		result.draftID = strings.TrimSpace(text("draft_generation_id"))
		if result.model != video.DraftModel || result.draftID == "" || values.Has("prompt_file") || values.Has("arguments") || values.Has("inputs") {
			return nil, fmt.Errorf("для перевода нужны только tool, model=%s и draft_generation_id", video.DraftModel)
		}
		result.arguments = [][2]string{{"source_work", "<свежий workRef из query_tasks>"}}
		return result, nil
	}
	if values.Has("draft_generation_id") {
		return nil, errors.New("draft_generation_id допустим только для перевода черновика")
	}
	if result.tool == "" || result.model == "" || text("prompt_file") == "" {
		return nil, errors.New("в файле пробы нужны tool, model и prompt_file")
	}
	if freeTools[result.tool] || result.tool == "file_upload" {
		return nil, fmt.Errorf("%q — не команда генерации; используйте call", result.tool)
	}
	data, err := os.ReadFile(filepath.Join(result.dir, text("prompt_file")))
	if err != nil {
		return nil, err
	}
	if result.prompt = strings.TrimSpace(string(data)); result.prompt == "" {
		return nil, errors.New("пустой промпт")
	}
	object := func(key string) (*toolrt.Dict, error) {
		item, found := values.Get(key)
		if !found {
			return toolrt.NewDict(), nil
		}
		dict, ok := item.(*toolrt.Dict)
		if !ok {
			return nil, fmt.Errorf("%s — JSON-объект", key)
		}
		return dict, nil
	}
	arguments, err := object("arguments")
	if err != nil {
		return nil, err
	}
	names := arguments.Keys()
	sort.Strings(names)
	for _, name := range names {
		if name == "prompt" {
			return nil, errors.New("промпт задаётся prompt_file, а не в arguments")
		}
		text, err := argumentText(name, arguments.Value(name))
		if err != nil {
			return nil, err
		}
		result.arguments = append(result.arguments, [2]string{name, text})
	}
	inputs, err := object("inputs")
	if err != nil {
		return nil, err
	}
	slots := inputs.Keys()
	sort.Strings(slots)
	for _, slot := range slots {
		source, _ := inputs.Value(slot).(string)
		if source == "" {
			return nil, fmt.Errorf("пустой вход %s", slot)
		}
		if !strings.HasPrefix(source, "https://") {
			source = filepath.Join(result.dir, source)
			if _, err := os.Stat(source); err != nil {
				return nil, err
			}
		}
		result.inputs = append(result.inputs, [2]string{slot, source})
	}
	return result, nil
}

// checkDeclaration сверяет пробу с объявлением модели из who_am_i (availableModels.<команда>.models):
// модель объявлена у команды, каждое имя аргумента и слот входа объявлены, значения входят в
// allowedValues, обязательные аргументы, кроме prompt, заданы. Ограничения медиа (длительность,
// размер, число входов) сервер проверяет сам при приёме — они здесь не повторяются.
func checkDeclaration(p *probe, whoami any) error {
	root, _ := whoami.(*toolrt.Dict)
	if root == nil {
		return errors.New("who_am_i вернул неверный ответ")
	}
	available, _ := root.Value("availableModels").(*toolrt.Dict)
	var tool *toolrt.Dict
	if available != nil {
		tool, _ = available.Value(p.tool).(*toolrt.Dict)
	}
	if tool == nil {
		return fmt.Errorf("команда %q не объявлена в who_am_i", p.tool)
	}
	var declared *toolrt.Dict
	models, _ := tool.Value("models").([]any)
	for _, item := range models {
		if model, ok := item.(*toolrt.Dict); ok && model.Value("model") == p.model {
			declared = model
		}
	}
	if declared == nil {
		return fmt.Errorf("модель %q не объявлена у команды %q", p.model, p.tool)
	}
	given := map[string]string{}
	for _, argument := range p.arguments {
		given[argument[0]] = argument[1]
	}
	known := map[string]bool{}
	list, _ := declared.Value("arguments").([]any)
	for _, item := range list {
		argument, _ := item.(*toolrt.Dict)
		if argument == nil {
			continue
		}
		name, _ := argument.Value("name").(string)
		known[name] = true
		value, set := given[name]
		if argument.Value("required") == true && name != "prompt" && !set {
			return fmt.Errorf("обязательный аргумент %s не задан", name)
		}
		if allowed, ok := argument.Value("allowedValues").([]any); ok && set && len(allowed) > 0 {
			match := false
			for _, option := range allowed {
				match = match || option == value
			}
			if !match {
				return fmt.Errorf("аргумент %s=%q не входит в допустимые %v", name, value, allowed)
			}
		}
	}
	for _, argument := range p.arguments {
		if !known[argument[0]] {
			return fmt.Errorf("аргумент %s не объявлен у модели %s", argument[0], p.model)
		}
	}
	slots := map[string]bool{}
	inputs, _ := declared.Value("inputs").([]any)
	for _, item := range inputs {
		if input, ok := item.(*toolrt.Dict); ok {
			name, _ := input.Value("name").(string)
			slots[name] = true
		}
	}
	for _, input := range p.inputs {
		if !slots[input[0]] {
			return fmt.Errorf("вход %s не объявлен у модели %s", input[0], p.model)
		}
	}
	return nil
}

// envelope — конверт команды генерации в форме адаптера приложения: промпт первым аргументом,
// остальные по возрастанию имени строками, rationale и входы по URL. urls — адреса входов в
// порядке p.inputs.
func (p *probe) envelope(urls []string) *toolrt.Dict {
	if p.draftID != "" {
		return kling.FinalEnvelope(p.arguments[0][1])
	}
	first := toolrt.NewDict()
	first.Set("name", "prompt")
	first.Set("value", p.prompt)
	arguments := []any{first}
	for _, argument := range p.arguments {
		arguments = append(arguments, record("name", argument[0], "value", argument[1]))
	}
	result := toolrt.NewDict()
	result.Set("model", p.model)
	result.Set("arguments", arguments)
	result.Set("rationale", "")
	if len(p.inputs) > 0 {
		list := make([]any, len(p.inputs))
		for index, input := range p.inputs {
			list[index] = record("name", input[0], "inputType", "URL", "url", urls[index])
		}
		result.Set("inputs", list)
	}
	return result
}

// sendAllowed — можно ли отправлять из папки пробы: нет прежнего request.json, либо прежняя
// отправка записала исход «не отправлено» или «отклонено» (задание не создано). Любой иной
// случай — успешная или неизвестная отправка — запрещает повтор: новая отправка — новая папка.
func sendAllowed(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "request.json")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	value, err := toolrt.LoadJSONFile(filepath.Join(dir, "response.json"))
	if err == nil {
		if response, ok := value.(*toolrt.Dict); ok {
			switch response.Value("outcome") {
			case outcomeNotSent, outcomeRejected:
				return nil
			}
		}
	}
	return errors.New("из этой папки проба уже отправлялась (или исход неизвестен); новая отправка — новая папка")
}

// outcomeOf — исход отправки по ошибке вызова, как у адаптера приложения: вход или передача не
// начались — not_sent; явный отказ сервера без задания — rejected; иное (таймаут, обрыв, неверный
// ответ после отправки) — unknown.
func outcomeOf(err error) string {
	switch {
	case mcp.IsAuthRequired(err), mcp.IsNotSent(err):
		return outcomeNotSent
	case mcp.IsToolError(err):
		return outcomeRejected
	}
	return outcomeUnknown
}

// generationID — идентификатор задания из ответа сервиса (оба написания ключа, как у адаптера).
func generationID(body any) string {
	values, _ := body.(*toolrt.Dict)
	if values == nil {
		return ""
	}
	for _, key := range []string{"generationId", "generation_id"} {
		if text, ok := values.Value(key).(string); ok && text != "" {
			return text
		}
	}
	return ""
}

// inputNotes — строки о входах пробы для сверки перед отправкой: у локального файла — тип
// загрузки (сервис принимает не всякое расширение) и размер, у картинки ещё и точки; адрес не
// проверяется. Неподходящий тип — ошибка: иначе она всплыла бы посреди загрузки входов.
func inputNotes(p *probe) ([]string, error) {
	notes := make([]string, 0, len(p.inputs))
	for _, input := range p.inputs {
		if strings.HasPrefix(input[1], "https://") {
			notes = append(notes, fmt.Sprintf("%s: адрес, не проверяется", input[0]))
			continue
		}
		if _, err := mcp.UploadType(input[1]); err != nil {
			return nil, fmt.Errorf("вход %s: %w", input[0], err)
		}
		notes = append(notes, fmt.Sprintf("%s: %s — %s", input[0], filepath.Base(input[1]), fileNote(input[1])))
	}
	return notes, nil
}

// probeSession — операции сеанса пробы; подставной сеанс проверяет обрыв платного вызова
// без сети и реального аккаунта. Рабочий путь использует обычный MCP-сеанс.
type probeSession interface {
	kling.Caller
	Initialize(context.Context) (any, error)
	Upload(context.Context, string, any) (string, error)
}

// submit — без флагов печатает конверт с локальными путями и выходит, сети не касаясь. Дальше
// общая для check и send часть: проверка папки на прежние отправки, типов локальных входов,
// сверка с объявлением модели, остаток кредитов. С check на этом всё: печатаются входы и остаток.
// С send: загрузка локальных входов, request.json (конверт, taskTraceId сеанса, остаток до
// отправки) до вызова, один вызов и response.json с исходом при любом результате.
func submit(ctx context.Context, session *mcp.Session, path string, send, check bool) error {
	return submitWithSession(ctx, session, session.TraceID, path, send, check)
}

// submitWithSession — тот же путь отправки с подменяемыми операциями сеанса; TraceID
// передаётся отдельно, чтобы запись запроса сохраняла идентификатор рабочего MCP-сеанса.
func submitWithSession(ctx context.Context, session probeSession, traceID any, path string, send, check bool) error {
	p, err := loadProbe(path)
	if err != nil {
		return err
	}
	if !send {
		sources := make([]string, len(p.inputs))
		for index, input := range p.inputs {
			sources[index] = input[1]
		}
		if err := output(record("tool", p.tool, "envelope", p.envelope(sources)), ""); err != nil {
			return err
		}
		if !check {
			fmt.Fprintln(os.Stderr, "Не отправлено: платная отправка — только с --send.")
			return nil
		}
	}
	if err := sendAllowed(p.dir); err != nil {
		return err
	}
	notes, err := inputNotes(p)
	if err != nil {
		return fmt.Errorf("%w (отправка не начиналась)", err)
	}
	if _, err := session.Initialize(ctx); err != nil {
		return err
	}
	whoami, err := session.Call(ctx, "who_am_i", toolrt.NewDict(), 0, nil)
	if err != nil {
		return err
	}
	if p.draftID != "" {
		ref, err := kling.FinalWorkRef(ctx, session, p.draftID, nil, "")
		if err != nil {
			return err
		}
		p.arguments[0][1] = ref
	}
	if err := checkDeclaration(p, whoami); err != nil {
		return fmt.Errorf("%w (отправка не начиналась)", err)
	}
	before, err := remainCredits(ctx, session)
	if err != nil {
		return err
	}
	if check {
		for _, note := range notes {
			fmt.Println(note)
		}
		fmt.Printf("Сверка с объявлением модели пройдена, остаток кредитов: %v.\n", before)
		fmt.Fprintln(os.Stderr, "Не отправлено: платная отправка — только с --send.")
		return nil
	}
	urls := make([]string, len(p.inputs))
	for index, input := range p.inputs {
		if strings.HasPrefix(input[1], "https://") {
			urls[index] = input[1]
			continue
		}
		if urls[index], err = session.Upload(ctx, input[1], nil); err != nil {
			return fmt.Errorf("загрузка %s: %w (отправка не начиналась)", input[0], err)
		}
	}
	call := p.envelope(urls)
	request := record("tool", p.tool, "envelope", call, "task_trace_id", traceID, "credits_before", before)
	if err := output(request, filepath.Join(p.dir, "request.json")); err != nil {
		return err
	}
	responsePath := filepath.Join(p.dir, "response.json")
	// Прежний отказ не относится к новой отправке: обрыв во время Call должен запрещать
	// повтор, даже если ответ новой отправки ещё не удалось сохранить.
	if err := output(record("outcome", outcomeUnknown, "credits_before", before), responsePath); err != nil {
		return err
	}
	body, callErr := session.Call(ctx, p.tool, call, mcp.SubmitTimeout, nil)
	if callErr != nil {
		outcome := outcomeOf(callErr)
		if err := output(record("outcome", outcome, "error", callErr.Error(), "credits_before", before), responsePath); err != nil {
			fmt.Fprintln(os.Stderr, "не удалось записать response.json:", err)
		}
		if outcome == outcomeUnknown {
			return fmt.Errorf("исход отправки неизвестен: %w. Повтор не отправлять; сверить остаток (credits) с %v и задания на сайте", callErr, before)
		}
		return fmt.Errorf("задание не создано (%s): %w", outcome, callErr)
	}
	if err := output(record("outcome", outcomeSubmitted, "body", body, "credits_before", before), responsePath); err != nil {
		return err
	}
	id := generationID(body)
	if id == "" {
		return errors.New("ответ без generationId: задание могло быть создано, повтор не отправлять; ответ — в response.json")
	}
	fmt.Println("generationId:", id)
	return nil
}

// remainCredits — остаток кредитов аккаунта (availableRemainCredits).
func remainCredits(ctx context.Context, session probeSession) (any, error) {
	body, err := session.Call(ctx, "query_membership_and_credits", toolrt.NewDict(), 0, nil)
	if err != nil {
		return nil, err
	}
	values, _ := body.(*toolrt.Dict)
	if values == nil {
		return nil, errors.New("сервис не вернул остаток кредитов")
	}
	return values.Value("availableRemainCredits"), nil
}

// workURL — адрес результата для скачивания: адрес без логотипа (оба написания ключа); обычный
// адрес допустим только у изображения. Пустая строка — результат ещё не готов к скачиванию:
// у видео адрес без логотипа может появиться позже статуса завершения, адаптер в этом случае ждёт.
func workURL(work *toolrt.Dict) string {
	for _, key := range []string{"urlWithoutWatermark", "url_without_watermark"} {
		if text, ok := work.Value(key).(string); ok && text != "" {
			return text
		}
	}
	kind, _ := work.Value("contentType").(string)
	if kind == "" {
		kind, _ = work.Value("content_type").(string)
	}
	if kind == "image" {
		text, _ := work.Value("url").(string)
		return text
	}
	return ""
}

// readyWorks — работы завершённого задания с адресами для скачивания; ok=false, если хотя бы у
// одной работы адреса ещё нет (опрос продолжается) или работ нет.
func readyWorks(body *toolrt.Dict) (urls []string, ok bool) {
	works, _ := body.Value("works").([]any)
	for _, item := range works {
		work, _ := item.(*toolrt.Dict)
		if work == nil {
			continue
		}
		url := workURL(work)
		if url == "" {
			return nil, false
		}
		urls = append(urls, url)
	}
	return urls, len(urls) > 0
}

// wait — опрос query_tasks до неудачи или завершения с адресами без логотипа, не дольше
// waitLimit. Цель — папка пробы с response.json (результаты и query.json — туда же, в выводе —
// списание по разнице остатков) или generationId (тогда папка результатов — вторым аргументом,
// иначе адреса только печатаются). Неудача задания — ненулевой код и остаток кредитов.
func wait(ctx context.Context, adapter *kling.Adapter, session *mcp.Session, target, outDir string) error {
	id := target
	var before any
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		outDir = target
		value, err := toolrt.LoadJSONFile(filepath.Join(target, "response.json"))
		if err != nil {
			return err
		}
		response, _ := value.(*toolrt.Dict)
		if response == nil {
			return errors.New("response.json — не объект")
		}
		if outcome, _ := response.Value("outcome").(string); outcome != outcomeSubmitted {
			return fmt.Errorf("в response.json исход %q: ждать нечего", outcome)
		}
		id = generationID(response.Value("body"))
		before = response.Value("credits_before")
	}
	if id == "" {
		return errors.New("нет generationId")
	}
	if _, err := session.Initialize(ctx); err != nil {
		return err
	}
	arguments := toolrt.NewDict()
	arguments.Set("generationId", id)
	deadline := time.Now().Add(waitLimit)
	failures := 0
	for {
		body, err := session.Call(ctx, "query_tasks", arguments, 0, nil)
		if err != nil {
			if failures++; failures >= pollFailuresMax {
				return fmt.Errorf("опрос не удался %d раз подряд: %w (повторный wait безопасен)", failures, err)
			}
			fmt.Fprintln(os.Stderr, "сбой опроса:", err)
		} else {
			failures = 0
			values, _ := body.(*toolrt.Dict)
			if values == nil {
				return errors.New("query_tasks вернул неверный ответ")
			}
			status := strings.ToLower(toolrt.Str(values.Value("status")))
			fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05"), "статус:", status)
			done, failed := finished(status)
			if failed {
				saveQuery(body, outDir)
				printCredits(ctx, session, before)
				return fmt.Errorf("задание завершилось неудачей: %s", status)
			}
			if done {
				if urls, ok := readyWorks(values); ok {
					saveQuery(body, outDir)
					if err := download(ctx, adapter, urls, outDir); err != nil {
						return err
					}
					if seconds, ok := generationSeconds(values); ok {
						fmt.Printf("Время генерации: %.0f с\n", seconds)
					}
					printCredits(ctx, session, before)
					return nil
				}
				fmt.Fprintln(os.Stderr, "задание готово, адреса без логотипа ещё нет — жду")
			}
		}
		if time.Now().After(deadline) {
			saveQuery(body, outDir)
			return fmt.Errorf("результат не готов за %v; повторный wait безопасен", waitLimit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// generationSeconds — время работы сервиса над заданием по меткам query_tasks (миллисекунды, оба
// написания ключей): от создания задания до его завершения.
func generationSeconds(body *toolrt.Dict) (float64, bool) {
	stamp := func(keys ...string) any {
		for _, key := range keys {
			if value, found := body.Get(key); found {
				return value
			}
		}
		return nil
	}
	spent, ok := difference(stamp("finishTime", "finish_time"), stamp("createTime", "create_time"))
	return spent / 1000, ok && spent >= 0
}

// saveQuery — последний ответ query_tasks в query.json папки результатов (если она задана).
func saveQuery(body any, outDir string) {
	if outDir == "" || body == nil {
		return
	}
	if err := output(body, filepath.Join(outDir, "query.json")); err != nil {
		fmt.Fprintln(os.Stderr, "не удалось записать query.json:", err)
	}
}

// printCredits — остаток после задания и списание по разнице с остатком до отправки.
func printCredits(ctx context.Context, session *mcp.Session, before any) {
	after, err := remainCredits(ctx, session)
	if err != nil {
		fmt.Fprintln(os.Stderr, "остаток не получен:", err)
		return
	}
	fmt.Printf("Остаток кредитов: %v", after)
	if spent, ok := difference(before, after); ok {
		fmt.Printf(", списано: %v", spent)
	}
	fmt.Println()
}

// finished — завершён ли статус query_tasks успехом или неудачей (те же наборы, что у адаптера).
func finished(status string) (done, failed bool) {
	switch status {
	case "completed", "partial_completed", "succeed", "succeeded", "success":
		return true, false
	case "failed", "cancelled", "canceled", "rejected", "error":
		return false, true
	}
	return false, false
}

// download — скачивание каждого адреса в outDir как result-N с расширением адреса; рядом с путём
// печатается размер файла, у картинки — и в точках. Без outDir адреса только печатаются.
func download(ctx context.Context, adapter *kling.Adapter, urls []string, outDir string) error {
	for index, url := range urls {
		if outDir == "" {
			fmt.Println(url)
			continue
		}
		extension := filepath.Ext(strings.SplitN(url, "?", 2)[0])
		if extension == "" {
			extension = ".bin"
		}
		destination := filepath.Join(outDir, fmt.Sprintf("result-%d%s", index+1, extension))
		if err := adapter.Fetch(ctx, url, destination); err != nil {
			return err
		}
		fmt.Printf("%s (%s)\n", destination, fileNote(destination))
	}
	return nil
}

// difference — списание как разница остатков, если оба числа известны.
func difference(before, after any) (float64, bool) {
	number := func(value any) (float64, bool) {
		switch item := value.(type) {
		case float64:
			return item, true
		case toolrt.Int:
			result, err := item.Float()
			return result, err == nil
		}
		return 0, false
	}
	first, ok1 := number(before)
	second, ok2 := number(after)
	return first - second, ok1 && ok2
}

// output — JSON значения в файл (с переводом строки в конце) или в stdout при пустом пути.
func output(value any, path string) error {
	text, err := toolrt.DumpsJSON(value, toolrt.Indented)
	if err != nil {
		return err
	}
	if path == "" {
		fmt.Println(text)
		return nil
	}
	if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "записано:", path)
	return nil
}

// record — объект toolrt из пар «ключ, значение» в заданном порядке ключей.
func record(pairs ...any) *toolrt.Dict {
	result := toolrt.NewDict()
	for index := 0; index+1 < len(pairs); index += 2 {
		result.Set(pairs[index].(string), pairs[index+1])
	}
	return result
}

// optional — аргумент по номеру или пустая строка.
func optional(args []string, index int) string {
	if index < len(args) {
		return args[index]
	}
	return ""
}

// hasFlag — есть ли флаг среди аргументов.
func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}
