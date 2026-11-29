// Klingprobe — инструмент разработчика для проб сервиса генерации вне производства приложения:
// объявления моделей, остаток кредитов, загрузка файлов, отправка одного запроса по файлу пробы и
// ожидание результата со скачиванием. Работает на встроенном клиенте MCP провайдера и том же входе,
// что приложение (providers/kling/credentials.json в профиле, SONGFRAME_LOCAL_DIR учитывается), поэтому
// отдельной авторизации не требует. В поставку не входит; запуск из корня модуля:
//
//	go run ./internal/providers/kling/cmd/klingprobe <команда> [аргументы]
//
// Платная граница: бесплатные команды сервиса вызываются только из явного списка freeTools,
// любая другая команда идёт через submit и уходит в сервис лишь с флагом --send. Без флага submit
// показывает конверт запроса и ничего не загружает и не отправляет.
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

// pollInterval — пауза между опросами задания в wait.
const pollInterval = 10 * time.Second

// usage — справка по командам.
const usage = `klingprobe — пробы генерации вне приложения (вход — как у приложения)

  whoami [файл]             объявления моделей (who_am_i) без блока user
  credits                   тариф и остаток кредитов
  tools [файл]              объявления команд (tools/list)
  call <команда> [JSON]     бесплатная команда: ` + "who_am_i, query_membership_and_credits, query_tasks, element_list, element_get, motion_library_list" + `
  upload <файл>             загрузка файла, печатает адрес
  submit <probe.json> [--send]
                            без --send — только конверт запроса; с --send — загрузка входов,
                            request.json, отправка, response.json рядом с файлом пробы
  wait <папка пробы | generationId> [папка]
                            опрос до завершения, query.json и результаты result-N.<расширение>

Файл пробы (пути — от его папки):
  {"tool": "omni_ref_video", "model": "kling-video-v3_0_omni", "prompt_file": "prompt.txt",
   "arguments": {"resolution": "720p"}, "inputs": {"video_1": "source.mp4", "image_1": "ref.png"}}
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

// run — выполнение одной команды с новым сеансом MCP.
func run(ctx context.Context, command string, args []string) error {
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
	case "submit":
		if len(args) < 1 {
			return errors.New("нужен файл пробы")
		}
		return submit(ctx, session, args[0], hasFlag(args[1:], "--send"))
	case "wait":
		if len(args) < 1 {
			return errors.New("нужна папка пробы или generationId")
		}
		return wait(ctx, adapter, session, args[0], optional(args, 1))
	}
	return fmt.Errorf("неизвестная команда %q\n\n%s", command, usage)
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

// probe — разобранный файл пробы: команда, модель, промпт, аргументы и входы с путями от папки пробы.
type probe struct {
	dir       string
	tool      string
	model     string
	prompt    string
	arguments *toolrt.Dict
	inputs    [][2]string // слот и локальный путь или https-адрес, по возрастанию слота
}

// loadProbe читает файл пробы; промпт берётся из prompt_file (обязателен), чтобы рядом всегда
// лежал отправленный текст.
func loadProbe(path string) (*probe, error) {
	value, err := toolrt.LoadJSONFile(path)
	if err != nil {
		return nil, err
	}
	values, ok := value.(*toolrt.Dict)
	if !ok {
		return nil, errors.New("файл пробы — JSON-объект")
	}
	text := func(key string) string {
		item, _ := values.Value(key).(string)
		return item
	}
	result := &probe{dir: filepath.Dir(path), tool: text("tool"), model: text("model"), arguments: toolrt.NewDict()}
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
	result.prompt = strings.TrimSpace(string(data))
	if arguments, ok := values.Value("arguments").(*toolrt.Dict); ok {
		result.arguments = arguments
	}
	if inputs, ok := values.Value("inputs").(*toolrt.Dict); ok {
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
	}
	return result, nil
}

// envelope — конверт команды генерации в форме адаптера приложения: промпт первым аргументом,
// остальные по возрастанию имени строками (не строки — компактным JSON), rationale и входы по URL.
// urls — адреса входов в порядке p.inputs.
func (p *probe) envelope(urls []string) (*toolrt.Dict, error) {
	first := toolrt.NewDict()
	first.Set("name", "prompt")
	first.Set("value", p.prompt)
	arguments := []any{first}
	names := p.arguments.Keys()
	sort.Strings(names)
	for _, name := range names {
		value := p.arguments.Value(name)
		text, ok := value.(string)
		if !ok {
			var err error
			if text, err = toolrt.DumpsJSON(value, toolrt.DumpOptions{Compact: true, RejectNaN: true}); err != nil {
				return nil, err
			}
		}
		item := toolrt.NewDict()
		item.Set("name", name)
		item.Set("value", text)
		arguments = append(arguments, item)
	}
	result := toolrt.NewDict()
	result.Set("model", p.model)
	result.Set("arguments", arguments)
	result.Set("rationale", "")
	if len(p.inputs) > 0 {
		list := make([]any, len(p.inputs))
		for index, input := range p.inputs {
			item := toolrt.NewDict()
			item.Set("name", input[0])
			item.Set("inputType", "URL")
			item.Set("url", urls[index])
			list[index] = item
		}
		result.Set("inputs", list)
	}
	return result, nil
}

// submit — без send печатает конверт с локальными путями и выходит; с send загружает локальные
// входы, сохраняет точный конверт в request.json до вызова, отправляет и пишет response.json
// с generationId и остатком кредитов до отправки (для расчёта цены в wait).
func submit(ctx context.Context, session *mcp.Session, path string, send bool) error {
	p, err := loadProbe(path)
	if err != nil {
		return err
	}
	if !send {
		sources := make([]string, len(p.inputs))
		for index, input := range p.inputs {
			sources[index] = input[1]
		}
		call, err := p.envelope(sources)
		if err != nil {
			return err
		}
		if err := output(record("tool", p.tool, "envelope", call), ""); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Не отправлено: платная отправка — только с --send.")
		return nil
	}
	if _, err := session.Initialize(ctx); err != nil {
		return err
	}
	before, err := remainCredits(ctx, session)
	if err != nil {
		return err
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
	call, err := p.envelope(urls)
	if err != nil {
		return err
	}
	request := record("tool", p.tool, "envelope", call)
	if err := output(request, filepath.Join(p.dir, "request.json")); err != nil {
		return err
	}
	body, err := session.Call(ctx, p.tool, call, mcp.SubmitTimeout, nil)
	if err != nil {
		return err
	}
	response := record("body", body, "credits_before", before)
	return output(response, filepath.Join(p.dir, "response.json"))
}

// remainCredits — остаток кредитов аккаунта (availableRemainCredits).
func remainCredits(ctx context.Context, session *mcp.Session) (any, error) {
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

// wait — опрос query_tasks до завершённого или неудачного статуса. Цель — папка пробы с
// response.json (результаты и query.json кладутся туда же, в выводе — списание по остатку) или
// generationId (тогда нужна папка для результатов вторым аргументом, иначе только печать).
func wait(ctx context.Context, adapter *kling.Adapter, session *mcp.Session, target, outDir string) error {
	generationID := target
	var before any
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		outDir = target
		value, err := toolrt.LoadJSONFile(filepath.Join(target, "response.json"))
		if err != nil {
			return err
		}
		response, _ := value.(*toolrt.Dict)
		body, _ := response.Value("body").(*toolrt.Dict)
		if body == nil {
			return errors.New("в response.json нет ответа сервиса")
		}
		generationID, _ = body.Value("generationId").(string)
		before = response.Value("credits_before")
	}
	if generationID == "" {
		return errors.New("нет generationId")
	}
	if _, err := session.Initialize(ctx); err != nil {
		return err
	}
	arguments := toolrt.NewDict()
	arguments.Set("generationId", generationID)
	for {
		body, err := session.Call(ctx, "query_tasks", arguments, 0, nil)
		if err != nil {
			return err
		}
		values, _ := body.(*toolrt.Dict)
		if values == nil {
			return errors.New("query_tasks вернул неверный ответ")
		}
		status := strings.ToLower(toolrt.Str(values.Value("status")))
		fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05"), "статус:", status)
		if done, failed := finished(status); done || failed {
			if outDir != "" {
				if err := output(body, filepath.Join(outDir, "query.json")); err != nil {
					return err
				}
			}
			if failed {
				return output(body, "")
			}
			if err := download(ctx, adapter, values, outDir); err != nil {
				return err
			}
			after, err := remainCredits(ctx, session)
			if err != nil {
				return err
			}
			fmt.Printf("Остаток кредитов: %v", after)
			if spent, ok := difference(before, after); ok {
				fmt.Printf(", списано: %v", spent)
			}
			fmt.Println()
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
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

// download — скачивание каждого результата (адрес без логотипа, иначе обычный) в outDir как
// result-N с расширением адреса; без outDir адреса только печатаются.
func download(ctx context.Context, adapter *kling.Adapter, body *toolrt.Dict, outDir string) error {
	works, _ := body.Value("works").([]any)
	for index, item := range works {
		work, _ := item.(*toolrt.Dict)
		if work == nil {
			continue
		}
		url, _ := work.Value("urlWithoutWatermark").(string)
		if url == "" {
			url, _ = work.Value("url").(string)
		}
		if url == "" {
			continue
		}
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
		fmt.Println(destination)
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
