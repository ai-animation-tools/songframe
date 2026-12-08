package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/providers/kling/mcp"
	"songframe/internal/toolrt"
)

// TestFreeCallRejectsPaid — call принимает только бесплатные команды: генерация и изменение
// образов отклоняются до сети.
func TestFreeCallRejectsPaid(t *testing.T) {
	for _, name := range []string{"omni_ref_video", "image_to_video", "element_create", "element_delete", "file_upload"} {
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
