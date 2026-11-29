package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// TestProbeEnvelope — конверт пробы: промпт первым, аргументы по имени строками, входы по
// слотам с переданными адресами; бесплатная команда в файле пробы отклоняется.
func TestProbeEnvelope(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("prompt.txt", "  Edit 视频1.\n")
	write("source.mp4", "x")
	write("probe.json", `{"tool": "omni_ref_video", "model": "m", "prompt_file": "prompt.txt",
		"arguments": {"resolution": "720p", "duration": 6},
		"inputs": {"video_1": "source.mp4", "image_1": "https://example.test/ref.png"}}`)
	p, err := loadProbe(filepath.Join(dir, "probe.json"))
	if err != nil {
		t.Fatal(err)
	}
	call, err := p.envelope([]string{"https://a/ref.png", "https://a/source.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := toolrt.DumpsJSON(call, toolrt.DumpOptions{Compact: true})
	want := `{"model":"m","arguments":[{"name":"prompt","value":"Edit 视频1."},{"name":"duration","value":"6"},{"name":"resolution","value":"720p"}],"rationale":"","inputs":[{"name":"image_1","inputType":"URL","url":"https://a/ref.png"},{"name":"video_1","inputType":"URL","url":"https://a/source.mp4"}]}`
	if text != want {
		t.Fatalf("конверт\n%s\nожидалось\n%s", text, want)
	}
	write("free.json", `{"tool": "query_tasks", "model": "m", "prompt_file": "prompt.txt"}`)
	if _, err := loadProbe(filepath.Join(dir, "free.json")); err == nil || !strings.Contains(err.Error(), "call") {
		t.Fatalf("бесплатная команда в пробе: %v", err)
	}
}
