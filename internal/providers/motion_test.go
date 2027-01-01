package providers

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/costcheck"
	"songframe/internal/dynvalue"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// Приложение готовит Motion Control по каталогу подключения, а стоимость обычной
// съёмки той же моделью не применяется к входному видео.
func TestPrepareMotionControl(t *testing.T) {
	const catalog = `{"reports":[{"command":"motion_control","models":{"kling-video-v3_0":{
		"arguments":{"prompt":{"required":true},"motionDirection":{"required":true,"allowed":["image_direction","motion_direction"]},"resolution":{"allowed":["720p","1080p"]},"keepOriginalSound":{"allowed":["true","false"],"default":"true"}},
		"slots":{"image":{"required":true},"video":{"required":false}},"limits":{}
	}}}],"problems":[]}`
	paid, ok := PaidAdapter("kling")
	if !ok {
		t.Fatal("адаптер Kling недоступен")
	}
	media := NewPaidMedia(paid, "video", PaidOptions{Run: func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		switch args[0] {
		case "capabilities":
			code := 0
			return tools.Result{Code: &code, Stdout: catalog}, nil
		case "prepare":
			return tools.RunContext(ctx, project, name, args)
		default:
			t.Errorf("лишний вызов инструмента %s %v", name, args)
			return tools.Result{}, nil
		}
	}})
	project := t.TempDir()
	for _, path := range []string{"hero.png", "reference.mp4"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(path), 0600); err != nil {
			t.Fatal(err)
		}
	}
	caps := media.Capabilities(t.Context(), project)
	for _, direction := range []string{"image_direction", "motion_direction"} {
		t.Run(direction, func(t *testing.T) {
			options := dynvalue.NewObject()
			options.Set("resolution", "1080p")
			params := dynvalue.NewObject()
			params.Set("motionDirection", direction)
			params.Set("keepOriginalSound", false)
			prepared, err := media.Prepare(t.Context(), PaidInput{
				Project: project, WorkDir: "plan/batches/" + direction + "/request", Shot: "M01",
				Kind: "video", Command: "motion_control", Model: "kling-video-v3_0",
				Prompt: "Keep the red coat.", Parameters: params, ProjectOptions: options, Outputs: 1,
				Inputs: []PaidInputItem{
					{Flag: "input", Slot: "image", Path: "hero.png"},
					{Flag: "input", Slot: "video", Path: "reference.mp4"},
				},
			}, caps)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(prepared.RequestDir, "request.json"))
			if err != nil {
				t.Fatal(err)
			}
			value, err := toolrt.LoadsJSON(string(data))
			if err != nil {
				t.Fatal(err)
			}
			request := value.(*toolrt.Dict)
			got := request.Value("parameters").(*toolrt.Dict)
			want := map[string]any{"motionDirection": direction, "keepOriginalSound": false, "resolution": "1080p"}
			if got.Len() != len(want) {
				t.Fatalf("параметры запроса: %s", got)
			}
			for key, expected := range want {
				if got.Value(key) != expected {
					t.Errorf("параметр %s: %v, ожидалось %v", key, got.Value(key), expected)
				}
			}
			table, err := costcheck.PricingFor(request, "", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			estimate, err := costcheck.EstimateCost(table, request)
			if err != nil || estimate.Credits != nil || !slices.Equal(estimate.Missing, []string{"неизвестна оплачиваемая длительность входного материала"}) {
				t.Errorf("оценка переноса движения: %+v, %v", estimate, err)
			}
		})
	}
}
