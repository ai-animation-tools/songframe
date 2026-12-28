package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolrt"
)

// TestFreeCallRejectsPaid — call принимает только бесплатные команды: генерация и изменение
// образов отклоняются до сети.
func TestFreeCallRejectsPaid(t *testing.T) {
	for _, name := range []string{"omni_ref_video", "image_to_video", "draft_to_final_video", "element_create", "element_delete", "file_upload"} {
		if _, err := freeCallArguments(name, ""); err == nil {
			t.Fatalf("%s принят как бесплатный", name)
		}
	}
	arguments, err := freeCallArguments("query_tasks", `{"generationId": "g1"}`)
	if err != nil || arguments.Value("generationId") != "g1" {
		t.Fatalf("аргументы %v, ошибка %v", arguments, err)
	}
}

// probeDir — папка пробы с промптом и локальным видео; files дописывает свои файлы.
func probeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{"prompt.txt": "  Edit 视频1.\n", "source.mp4": "x"}
	for name, text := range files {
		all[name] = text
	}
	for name, text := range all {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestProbeEnvelope — конверт пробы: промпт первым, аргументы по имени строками (целое и
// логическое — записью, которую ждёт сервер), входы по слотам с переданными адресами.
func TestProbeEnvelope(t *testing.T) {
	dir := probeDir(t, map[string]string{"probe.json": `{"tool": "omni_ref_video", "model": "m", "prompt_file": "prompt.txt",
		"arguments": {"resolution": "720p", "duration": 6, "enable_audio": false},
		"inputs": {"video_1": "source.mp4", "image_1": "https://example.test/ref.png"}}`})
	p, err := loadProbe(filepath.Join(dir, "probe.json"))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := toolrt.DumpsJSON(p.envelope([]string{"https://a/ref.png", "https://a/source.mp4"}), toolrt.DumpOptions{Compact: true})
	want := `{"model":"m","arguments":[{"name":"prompt","value":"Edit 视频1."},{"name":"duration","value":"6"},{"name":"enable_audio","value":"false"},{"name":"resolution","value":"720p"}],"rationale":"","inputs":[{"name":"image_1","inputType":"URL","url":"https://a/ref.png"},{"name":"video_1","inputType":"URL","url":"https://a/source.mp4"}]}`
	if text != want {
		t.Fatalf("конверт\n%s\nожидалось\n%s", text, want)
	}
}

// TestProbeRejectsMistakes — опечатки и неверные значения файла пробы отклоняются до сети, а не
// превращаются в запрос с умолчаниями сервера.
func TestProbeRejectsMistakes(t *testing.T) {
	cases := map[string]string{
		"бесплатная команда":   `{"tool": "query_tasks", "model": "m", "prompt_file": "prompt.txt"}`,
		"опечатка в ключе":     `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "argument": {"resolution": "720p"}}`,
		"arguments не объект":  `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "arguments": "720p"}`,
		"inputs не объект":     `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "inputs": []}`,
		"дробное число":        `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "arguments": {"duration": 9.0}}`,
		"prompt в arguments":   `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "arguments": {"prompt": "x"}}`,
		"пустой промпт":        `{"tool": "t", "model": "m", "prompt_file": "empty.txt"}`,
		"нет локального входа": `{"tool": "t", "model": "m", "prompt_file": "prompt.txt", "inputs": {"video_1": "missing.mp4"}}`,
		"чужая команда":        `{"tool":"image_to_video","model":"m","prompt_file":"prompt.txt","draft_generation_id":"g"}`,
		"другая модель":        `{"tool":"draft_to_final_video","model":"m","draft_generation_id":"g"}`,
		"пустой номер":         `{"tool":"draft_to_final_video","model":"kling-video-v4_5_preview","draft_generation_id":" "}`,
		"промпт финала":        `{"tool":"draft_to_final_video","model":"kling-video-v4_5_preview","draft_generation_id":"g","prompt_file":"prompt.txt"}`,
		"прежняя ссылка":       `{"tool":"draft_to_final_video","model":"kling-video-v4_5_preview","draft_generation_id":"g","arguments":{"source_work":"old"}}`,
		"вход финала":          `{"tool":"draft_to_final_video","model":"kling-video-v4_5_preview","draft_generation_id":"g","inputs":{"video_1":"source.mp4"}}`,
	}
	for name, text := range cases {
		dir := probeDir(t, map[string]string{"probe.json": text, "empty.txt": " \n"})
		if _, err := loadProbe(filepath.Join(dir, "probe.json")); err == nil {
			t.Fatalf("%s: файл принят", name)
		}
	}
}

// declaration — ответ who_am_i с одной моделью omni_ref_video в форме сервера.
const declaration = `{"availableModels": {"omni_ref_video": {"models": [{"model": "kling-video-v3_0_omni",
	"arguments": [{"name": "prompt", "required": true}, {"name": "duration", "required": false, "allowedValues": ["3", "9", "10"]},
		{"name": "resolution", "required": false, "allowedValues": ["720p", "1080p"]}, {"name": "enable_audio", "required": false, "allowedValues": ["true", "false"]}],
	"inputs": [{"name": "image_1", "required": false}, {"name": "video_1", "required": false}]}]}}}`

// TestCheckDeclaration — сверка с объявлением: верная проба проходит; неизвестная модель,
// аргумент, слот и значение вне допустимых отклоняются.
func TestCheckDeclaration(t *testing.T) {
	whoami, err := toolrt.LoadsJSON(declaration)
	if err != nil {
		t.Fatal(err)
	}
	valid := func() *probe {
		return &probe{tool: "omni_ref_video", model: "kling-video-v3_0_omni", prompt: "p",
			arguments: [][2]string{{"duration", "9"}, {"enable_audio", "false"}, {"resolution", "720p"}},
			inputs:    [][2]string{{"image_1", "a.png"}, {"video_1", "b.mp4"}}}
	}
	if err := checkDeclaration(valid(), whoami); err != nil {
		t.Fatalf("верная проба: %v", err)
	}
	broken := map[string]func(*probe){
		"модель":   func(p *probe) { p.model = "kling-video-v4_0" },
		"команда":  func(p *probe) { p.tool = "image_to_video" },
		"аргумент": func(p *probe) { p.arguments = append(p.arguments, [2]string{"aspect", "auto"}) },
		"значение": func(p *probe) { p.arguments[0][1] = "9.0" },
		"слот":     func(p *probe) { p.inputs = append(p.inputs, [2]string{"video_2", "c.mp4"}) },
	}
	for name, change := range broken {
		p := valid()
		change(p)
		if err := checkDeclaration(p, whoami); err == nil {
			t.Fatalf("%s: неверная проба принята", name)
		}
	}
}

// TestSendAllowed — одна папка пробы — одна платная отправка: повтор разрешён только после
// исхода «не отправлено» или «отклонено».
func TestSendAllowed(t *testing.T) {
	dir := t.TempDir()
	if err := sendAllowed(dir); err != nil {
		t.Fatalf("чистая папка: %v", err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("request.json", `{}`)
	if sendAllowed(dir) == nil {
		t.Fatal("request.json без ответа (исход неизвестен) допускает повтор")
	}
	for outcome, allowed := range map[string]bool{outcomeNotSent: true, outcomeRejected: true, outcomeUnknown: false, outcomeSubmitted: false} {
		write("response.json", `{"outcome": "`+outcome+`"}`)
		if got := sendAllowed(dir) == nil; got != allowed {
			t.Fatalf("исход %s: повтор разрешён=%v", outcome, got)
		}
	}
}

// TestOutcomeOf — исход отправки по ошибке вызова, как у адаптера приложения.
func TestOutcomeOf(t *testing.T) {
	cases := map[error]string{
		&mcp.AuthRequiredError{Message: "x"}: outcomeNotSent,
		&mcp.NotSentError{Message: "x"}:      outcomeNotSent,
		&mcp.ToolError{Message: "x"}:         outcomeRejected,
		&mcp.TransportError{Text: "обрыв"}:   outcomeUnknown,
		&mcp.ProtocolError{Message: "x"}:     outcomeUnknown,
		errors.New("таймаут"):                outcomeUnknown,
	}
	for err, want := range cases {
		if got := outcomeOf(err); got != want {
			t.Fatalf("%T: исход %s, ожидался %s", err, got, want)
		}
	}
}

// TestReadyWorks — видео скачивается только по адресу без логотипа: пока его нет, опрос
// продолжается; у изображения допустим обычный адрес.
func TestReadyWorks(t *testing.T) {
	parse := func(text string) *toolrt.Dict {
		value, err := toolrt.LoadsJSON(text)
		if err != nil {
			t.Fatal(err)
		}
		return value.(*toolrt.Dict)
	}
	if _, ok := readyWorks(parse(`{"works": [{"contentType": "video", "url": "https://a/logo.mp4"}]}`)); ok {
		t.Fatal("видео с логотипом принято к скачиванию")
	}
	if _, ok := readyWorks(parse(`{"works": [{"url": "https://a/logo.mp4"}]}`)); ok {
		t.Fatal("работа без типа и без адреса без логотипа принята")
	}
	if _, ok := readyWorks(parse(`{"works": []}`)); ok {
		t.Fatal("пустой список работ принят")
	}
	urls, ok := readyWorks(parse(`{"works": [{"contentType": "video", "url": "https://a/logo.mp4", "url_without_watermark": "https://a/clean.mp4"}, {"contentType": "image", "url": "https://a/i.png"}]}`))
	if !ok || strings.Join(urls, " ") != "https://a/clean.mp4 https://a/i.png" {
		t.Fatalf("адреса %v, готово %v", urls, ok)
	}
}

// TestGenerationID — идентификатор задания читается в обоих написаниях ключа.
func TestGenerationID(t *testing.T) {
	for _, text := range []string{`{"generationId": "g1"}`, `{"generation_id": "g1"}`} {
		value, _ := toolrt.LoadsJSON(text)
		if got := generationID(value); got != "g1" {
			t.Fatalf("%s: %q", text, got)
		}
	}
	if generationID("текст") != "" {
		t.Fatal("не объект дал идентификатор")
	}
}

func TestLookDraft(t *testing.T) {
	if _, err := lookDraft([]string{"Иван", "character", "описание", "cover.png"}); err == nil {
		t.Fatal("образ без дополнительного снимка должен отклоняться до сети")
	}
	draft, err := lookDraft([]string{"Иван", "character", "описание", "cover.png", "a.png", "b.png"})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Cover != "cover.png" || len(draft.Extra) != 2 || draft.Kind != "character" {
		t.Fatalf("черновик собран неверно: %+v", draft)
	}
}

// interruptedProbe — бесплатные ответы и управляемый исход единственного платного вызова.
// panic имитирует завершение процесса, при котором обработчик ошибки не записывает ответ.
type interruptedProbe struct {
	t    *testing.T
	paid func() (any, error)
}

// Initialize не создаёт соединений: весь сценарий остаётся внутри теста.
func (s interruptedProbe) Initialize(context.Context) (any, error) { return nil, nil }

// Call возвращает объявления и остаток, а отправку передаёт сценарию теста.
func (s interruptedProbe) Call(_ context.Context, name string, _ *toolrt.Dict, _ time.Duration, _ any) (any, error) {
	switch name {
	case "who_am_i":
		return toolrt.LoadsJSON(declaration)
	case "query_membership_and_credits":
		return record("availableRemainCredits", toolrt.NewInt(100)), nil
	case "omni_ref_video":
		return s.paid()
	default:
		s.t.Fatalf("неожиданный вызов %s", name)
		return nil, nil
	}
}

// Upload запрещает случайное добавление загрузки в сценарий без входов.
func (s interruptedProbe) Upload(context.Context, string, any) (string, error) {
	s.t.Fatal("неожиданная загрузка")
	return "", nil
}

// draftProbe имитирует смену ссылки при каждом опросе одного и того же заказа.
type draftProbe struct {
	interruptedProbe
	works     string
	paidCalls int
}

func (s *draftProbe) Call(ctx context.Context, name string, args *toolrt.Dict, timeout time.Duration, trace any) (any, error) {
	switch name {
	case "who_am_i":
		return toolrt.LoadsJSON(`{"availableModels":{"draft_to_final_video":{"models":[{"model":"kling-video-v4_5_preview","arguments":[{"name":"source_work","required":true}]}]}}}`)
	case "query_tasks":
		if args.Value("generationId") != "draft" {
			s.t.Fatal("опрошен другой заказ")
		}
		return toolrt.LoadsJSON(`{"generationId":"draft","status":"COMPLETED","works":[` + s.works + `]}`)
	case "draft_to_final_video":
		s.paidCalls++
		want, _ := toolrt.LoadsJSON(`{"model":"kling-video-v4_5_preview","arguments":[{"name":"source_work","value":"fresh"}]}`)
		if !toolrt.Equal(args, want) {
			s.t.Fatal("неверный запрос финала", args)
		}
		return record("generationId", "final"), nil
	default:
		return s.interruptedProbe.Call(ctx, name, args, timeout, trace)
	}
}

// TestDraftProbe проводит бесплатную проверку и отправку на подставном сеансе.
// После проверки право перевода может исчезнуть, а ссылка меняется даже при успехе.
func TestDraftProbe(t *testing.T) {
	const work = `{"status":"COMPLETED","contentType":"video","workRef":"old","canUpscaleFinal":true,"sampleInfo":{"isExpired":false}}`
	for name, works := range map[string]string{
		"готово":          strings.Replace(work, "old", "fresh", 1),
		"истёк срок":      strings.Replace(work, "false", "true", 1),
		"несколько работ": work + "," + work,
	} {
		t.Run(name, func(t *testing.T) {
			dir := probeDir(t, map[string]string{"probe.json": `{"tool":"draft_to_final_video","model":"kling-video-v4_5_preview","draft_generation_id":"draft"}`})
			path := filepath.Join(dir, "probe.json")
			s := &draftProbe{interruptedProbe: interruptedProbe{t: t}, works: work}
			if err := submitWithSession(t.Context(), s, nil, path, false, true); err != nil || s.paidCalls != 0 {
				t.Fatal("бесплатная проверка", err, s.paidCalls)
			}
			s.works = works
			err := submitWithSession(t.Context(), s, nil, path, true, false)
			if name != "готово" {
				if err == nil || s.paidCalls != 0 {
					t.Fatal("нельзя заказывать финал", err, s.paidCalls)
				}
				return
			}
			if err != nil || s.paidCalls != 1 || sendAllowed(dir) == nil {
				t.Fatal("ожидалась ровно одна отправка", err, s.paidCalls)
			}
		})
	}
}

// TestSubmitInterruptionInvalidatesPreviousOutcome проверяет весь путь отправки: старый
// доказанный отказ разрешает новую попытку, но перестаёт разрешать оплату до её вызова.
func TestSubmitInterruptionInvalidatesPreviousOutcome(t *testing.T) {
	for _, previous := range []string{outcomeNotSent, outcomeRejected} {
		t.Run(previous, func(t *testing.T) {
			dir := probeDir(t, map[string]string{
				"probe.json":    `{"tool":"omni_ref_video","model":"kling-video-v3_0_omni","prompt_file":"prompt.txt"}`,
				"request.json":  `{}`,
				"response.json": `{"outcome":"` + previous + `"}`,
			})
			if err := sendAllowed(dir); err != nil {
				t.Fatal(err)
			}
			calls := 0
			session := interruptedProbe{t: t, paid: func() (any, error) {
				calls++
				if sendAllowed(dir) == nil {
					t.Fatal("во время платного вызова повтор ещё разрешён")
				}
				panic("обрыв процесса")
			}}
			func() {
				defer func() {
					if recover() != "обрыв процесса" {
						t.Fatal("обрыв не достигнут")
					}
				}()
				_ = submitWithSession(context.Background(), session, "trace", filepath.Join(dir, "probe.json"), true, false)
			}()
			if calls != 1 || sendAllowed(dir) == nil {
				t.Fatal("после обрыва разрешена повторная оплата")
			}
			_ = submitWithSession(context.Background(), session, "trace", filepath.Join(dir, "probe.json"), true, false)
			if calls != 1 {
				t.Fatal("повтор дошёл до платного вызова")
			}
		})
	}
}

// TestSubmitOutcomes разрешает повтор только после нового доказанного отказа; известный ID
// и ошибка после возможной отправки сохраняют блокировку. Без --send платных вызовов нет.
func TestSubmitOutcomes(t *testing.T) {
	for _, outcome := range []string{outcomeNotSent, outcomeRejected, outcomeUnknown, outcomeSubmitted} {
		t.Run(outcome, func(t *testing.T) {
			dir := probeDir(t, map[string]string{"probe.json": `{"tool":"omni_ref_video","model":"kling-video-v3_0_omni","prompt_file":"prompt.txt"}`})
			calls := 0
			session := interruptedProbe{t: t, paid: func() (any, error) {
				calls++
				switch outcome {
				case outcomeNotSent:
					return nil, &mcp.NotSentError{Message: "до отправки"}
				case outcomeRejected:
					return nil, &mcp.ToolError{Message: "отказ"}
				case outcomeUnknown:
					return nil, &mcp.TransportError{Text: "обрыв"}
				default:
					return record("generationId", "g1"), nil
				}
			}}
			path := filepath.Join(dir, "probe.json")
			if err := submitWithSession(context.Background(), session, "trace", path, false, false); err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatal("отправлено без --send")
			}
			err := submitWithSession(context.Background(), session, "trace", path, true, false)
			if (err == nil) != (outcome == outcomeSubmitted) || calls != 1 {
				t.Fatalf("исход %s: %v, вызовов %d", outcome, err, calls)
			}
			allowed := outcome == outcomeNotSent || outcome == outcomeRejected
			if (sendAllowed(dir) == nil) != allowed {
				t.Fatalf("неверное разрешение повтора для %s", outcome)
			}
		})
	}
}
