package production_test

import (
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediacmd"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// goldenStep — шаг домена production-tools: инструмент, аргументы с маркерами и снимаемые файлы.
type goldenStep struct {
	Label string   `json:"label"`
	Tool  string   `json:"tool"`
	Args  []string `json:"args"`
	Files []string `json:"files"`
}

// goldenOutcome — ожидаемый исход шага из эталона production-tools.
type goldenOutcome struct {
	Label  string             `json:"label"`
	Code   int                `json:"code"`
	Stdout string             `json:"stdout"`
	Stderr string             `json:"stderr"`
	Files  map[string]*string `json:"files"`
}

// captureFrame — кадр опоры эталона production-tools (PNG 1×1): его байты входят в ожидаемые файлы.
var captureFrame, _ = hex.DecodeString("89504e470d0a1a0a0000000d4948445200000001000000010802000000907753de0000000c4944415408d763f8cfc000000301010018dd8db00000000049454e44ae426082")

var goldenTime = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)

// TestToolsGolden — regenerate_shot и accept_shot --full против эталона production-tools на
// тестовом провайдере: шаги подготовки пакета, повтор по пакету и по снимку комплекта, приёмка
// полного оригинала с подставными ffprobe/ffmpeg. Сравниваются код, stdout, stderr и байты файлов
// (пути — маркерами, время — <time>).
func TestToolsGolden(t *testing.T) {
	var steps []goldenStep
	var expected []goldenOutcome
	if err := json.Unmarshal(golden.ReadFile(t, "production-tools", "steps.json"), &steps); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(golden.ReadFile(t, "production-tools", "expected.json"), &expected); err != nil {
		t.Fatal(err)
	}
	var inputs struct {
		Spec, Pricing, Service, Probe json.RawMessage
		Prompt                        string
	}
	if err := json.Unmarshal(golden.ReadFile(t, "production-tools", "inputs.json"), &inputs); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	project, spec, serviceDir, state, bin := filepath.Join(root, "project"), filepath.Join(root, "spec"), filepath.Join(root, "service"), filepath.Join(root, "state"), filepath.Join(root, "bin")
	copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
	if err := os.RemoveAll(filepath.Join(project, "plan", "batches", "M03-attempt-01")); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(project, "plan", "project.json")
	data, _ := os.ReadFile(settings)
	write := func(path string, content []byte, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(settings, []byte(strings.Replace(string(data), `"provider": "test",`, `"provider": "test", "provider_selected": true,`, 1)), 0o644)
	write(filepath.Join(spec, "prompt.txt"), []byte(inputs.Prompt), 0o644)
	write(filepath.Join(spec, "frame.png"), captureFrame, 0o644)
	write(filepath.Join(spec, "pricing.json"), inputs.Pricing, 0o644)
	write(filepath.Join(spec, "spec.json"), inputs.Spec, 0o644)
	const original = "\x00\x00\x00\x18ftypmp42original video bytes"
	write(filepath.Join(serviceDir, "video.mp4"), []byte(original), 0o644)
	write(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nprintf '%s' '"+string(inputs.Probe)+"'\n"), 0o755)
	write(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\necho 'ffmpeg version test-build'\necho 'built with test'\n"), 0o755)
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{"image", "video"}, Paid: true}))
	service, err := mediatest.New(serviceDir, toolrt.NewDict())
	if err != nil {
		t.Fatal(err)
	}
	config, err := toolrt.LoadsJSON(string(inputs.Service))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Configure(config.(*toolrt.Dict)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Register())
	// Инструменты и журнал публикации комплекта должны использовать один временный профиль.
	t.Setenv("SONGFRAME_LOCAL_DIR", state)
	programs := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return filepath.Join(bin, "ffmpeg"), filepath.Join(bin, "ffprobe") }
	t.Cleanup(func() { mediacmd.Programs = programs })

	markers := map[string]string{"<project>": project, "<spec>": spec}
	mark := func(text string) string {
		for marker, path := range markers {
			text = strings.ReplaceAll(text, path, marker)
		}
		return goldenTime.ReplaceAllString(text, "<time>")
	}
	// Повтор готовит запрос и может уточнить баланс. Отправка разрешена только на шаге submit.
	calls := map[string][]string{
		"regenerate-package": {"account"},
		"submit":             {"submit"},
		"watch":              {"poll", "fetch"},
		"regenerate-asset":   {"account"},
	}
	if len(steps) != len(expected) {
		t.Fatalf("шагов %d, ожиданий %d", len(steps), len(expected))
	}
	sha := ""
	for index, step := range steps {
		want := expected[index]
		if step.Label != want.Label {
			t.Fatalf("шаг %d: %s, ожидался %s", index, step.Label, want.Label)
		}
		var before map[string]golden.TreeEntry
		if want.Code != 0 {
			before = golden.BundleTree(t, project)
		}
		count := len(service.Calls(""))
		if step.Label == "submit" {
			var attempt struct {
				RequestSHA string `json:"request_sha256"`
			}
			data, _ := os.ReadFile(filepath.Join(project, "plan", "batches", "M03-attempt-01", "request", "attempt.json"))
			_ = json.Unmarshal(data, &attempt)
			sha = attempt.RequestSHA
		}
		args := make([]string, len(step.Args))
		for position, arg := range step.Args {
			for marker, path := range markers {
				arg = strings.ReplaceAll(arg, marker, path)
			}
			args[position] = strings.ReplaceAll(arg, "<sha>", sha)
		}
		result, err := tools.Run(project, step.Tool, args)
		if err != nil {
			t.Fatalf("%s: %v", step.Label, err)
		}
		if result.Code == nil || *result.Code != want.Code {
			t.Fatalf("%s: код %v, ожидался %d; stderr %q", step.Label, result.Code, want.Code, result.Stderr)
		}
		checkProviderCalls(t, service, count, calls[step.Label])
		if before != nil && !maps.Equal(before, golden.BundleTree(t, project)) {
			t.Fatalf("%s: отказ изменил проект", step.Label)
		}
		if step.Label == "accept" || step.Label == "regenerate-asset" {
			// Оба повтора подготовлены до приёмки. Новая попытка по комплекту
			// должна получить отдельную папку, не меняя ни один из этих запросов.
			for _, name := range []string{"M03-attempt-02", "M03-attempt-03"} {
				if _, _, err := mediarequest.LoadAttempt(filepath.Join(project, "plan", "batches", name, "request"), true); err != nil {
					t.Fatalf("%s: потерян %s: %v", step.Label, name, err)
				}
			}
			for _, name := range []string{"original.mp4", "video.mp4"} {
				data, err := os.ReadFile(filepath.Join(project, "assets/shots/M03", name))
				if err != nil || string(data) != original {
					t.Fatalf("%s: %s не совпадает с оригиналом: %v", step.Label, name, err)
				}
			}
		}
		if got := mark(result.Stdout); got != want.Stdout {
			t.Fatalf("%s: stdout\n%s\nожидался\n%s", step.Label, got, want.Stdout)
		}
		if got := mark(result.Stderr); got != want.Stderr {
			t.Fatalf("%s: stderr %q, ожидался %q", step.Label, got, want.Stderr)
		}
		for name, text := range want.Files {
			data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(name)))
			if text == nil {
				if err == nil {
					t.Fatalf("%s: лишний файл %s", step.Label, name)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s: %s: %v", step.Label, name, err)
			}
			if got := mark(string(data)); got != *text {
				t.Fatalf("%s: %s\n%s\nожидался\n%s", step.Label, name, got, *text)
			}
		}
	}
}
