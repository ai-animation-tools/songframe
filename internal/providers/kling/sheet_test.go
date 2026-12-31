package kling

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"songframe/internal/toolrt"
)

func TestSheetPNG(t *testing.T) {
	rules := RequestRules().Video.Sheet
	if rules == nil || !slices.Equal(rules.Models, []string{previewModel}) {
		t.Fatalf("Модели листа %+v", rules)
	}
	encode := func(img image.Image) []byte {
		t.Helper()
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	valid := encode(image.NewGray(image.Rect(0, 0, 640, 360)))
	for _, tc := range []struct {
		name            string
		data            []byte
		aspect, problem string
	}{
		{"обычный", valid, "16:9", ""},
		{"одна панель может быть меньше 256", encode(image.NewGray(image.Rect(0, 0, 300, 300))), "1:1", ""},
		{"проект", valid, "9:16", "9:16"},
		{"прозрачность", encode(image.NewNRGBA(image.Rect(0, 0, 640, 360))), "16:9", "альфа"},
		{"граница модели", encode(image.NewGray(image.Rect(0, 0, 751, 300))), "auto", "5:2"},
		{"мало пикселей", encode(image.NewGray(image.Rect(0, 0, 299, 299))), "1:1", "300"},
		{"много пикселей", encode(image.NewGray(image.Rect(0, 0, 4097, 300))), "auto", "4096"},
		{"вес", make([]byte, 30*1024*1024+1), "16:9", "30 МБ"},
		{"оборванный файл", valid[:len(valid)-12], "16:9", "PNG"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := rules.ValidatePNG(tc.data, tc.aspect)
			if tc.problem == "" && err != nil || tc.problem != "" && (err == nil || !strings.Contains(err.Error(), tc.problem)) {
				t.Fatalf("Ожидалось %q, результат %v", tc.problem, err)
			}
		})
	}
}

type sheetSession struct {
	*lookSession
	supported bool
}

func (s sheetSession) Tools(context.Context) ([]any, error) {
	props := toolrt.NewDict()
	if s.supported {
		props.Set("workflowSource", toolrt.NewDict())
	}
	schema := toolrt.NewDict()
	schema.Set("properties", props)
	tool := toolrt.NewDict()
	tool.Set("name", "image_to_video")
	tool.Set("inputSchema", schema)
	return []any{tool}, nil
}

// Сеанс подставляет URL вместо загрузки. У обычной опоры той же модели
// и у команды без поля идентификатора инструкции быть не должно.
func TestSheetWorkflowSource(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{"prompt.txt", "sheet.png"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ sheet, supported bool }{{true, true}, {false, true}, {true, false}} {
		base := &lookSession{answers: map[string]string{"image_to_video": `{"generationId":"local-test"}`}}
		a := lookAdapter(base)
		a.newSession = func(time.Duration, any) session { return sheetSession{base, tc.supported} }
		raw, err := toolrt.LoadsJSON(`{"command":"image_to_video","model":"kling-video-v4_5_preview","parameters":{},"inputs":[{"flag":"input","slot":"first_image","path":"sheet.png"}],"prompt":{"path":"prompt.txt"}}`)
		if err != nil {
			t.Fatal(err)
		}
		request := raw.(*toolrt.Dict)
		if tc.sheet {
			request.Set("sheet", toolrt.NewDict())
		}
		if _, err := a.Submit(t.Context(), dir, request, toolrt.NewDict(), time.Second); err != nil {
			t.Fatal(err)
		}
		call := base.calls["image_to_video"]
		source, found := call.Get("workflowSource")
		if found != (tc.sheet && tc.supported) || found && source != "kling-45-preview-multi-image-ref-video-m-kling" {
			t.Fatalf("Настройки %+v, источник %v", tc, source)
		}
		entries := call.Value("inputs").([]any)
		if len(entries) != 1 || field(entries[0], "name") != "first_image" || field(entries[0], "url") != "https://files.test/sheet.png" || len(call.Value("arguments").([]any)) != 1 || call.Has("sheet") {
			t.Fatalf("Состав вызова %s", dumps(t, call))
		}
	}
}
