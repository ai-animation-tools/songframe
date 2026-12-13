package production_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/production"
	"songframe/internal/regenerateshot"
	"songframe/internal/requestsnapshot"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// TestSavedRetryKeepsSceneOrigin использует только подставной сервис newEnv: сохранённый
// запрос повторяется из пакета и принятого комплекта, без запуска медиапрограмм и отправки.
func TestSavedRetryKeepsSceneOrigin(t *testing.T) {
	for _, source := range []string{"package", "asset"} {
		for _, fingerprint := range []string{strings.Repeat("a", 64), "current", "", "повреждён"} {
			t.Run(source+"/"+fingerprint[:min(len(fingerprint), 4)], func(t *testing.T) {
				e := newEnv(t, "test-video")
				stale := fingerprint != "current"
				if fingerprint == "current" {
					data, err := os.ReadFile(filepath.Join(e.pkg, "workflow.json"))
					if err != nil {
						t.Fatal(err)
					}
					var document map[string]any
					if err := json.Unmarshal(data, &document); err != nil {
						t.Fatal(err)
					}
					fingerprint = document["scene_sha256"].(string)
				}
				write := func(path string, value any) {
					t.Helper()
					data, err := json.Marshal(value)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, data, 0644); err != nil {
						t.Fatal(err)
					}
				}
				sourceDir := e.pkg
				path := filepath.Join(e.pkg, "workflow.json")
				if source == "package" {
					data, _ := os.ReadFile(path)
					var document map[string]any
					if err := json.Unmarshal(data, &document); err != nil {
						t.Fatal(err)
					}
					document["scene_sha256"] = fingerprint
					write(path, document)
				} else {
					asset := filepath.Join(e.project, "assets", "shots", "M03")
					sourceDir = asset
					path = filepath.Join(e.project, "plan", "production-status.json")
					copyTree(t, filepath.Join(e.pkg, "request"), asset)
					if err := os.WriteFile(filepath.Join(asset, "original.mp4"), []byte("оригинал комплекта"), 0644); err != nil {
						t.Fatal(err)
					}
					prompt := filepath.Join(asset, "prompt.txt")
					if err := os.WriteFile(prompt, []byte("Прежний запрос."), 0644); err != nil {
						t.Fatal(err)
					}
					digest, err := requestsnapshot.FileSHA(prompt)
					if err != nil {
						t.Fatal(err)
					}
					// Снимок принятого комплекта задаётся входом теста, не снимается с исправляемой реализации.
					write(filepath.Join(asset, "generation-request.json"), map[string]any{
						"schema_version": 1, "path_base": "asset_directory", "provider": "test", "command": "image_to_video", "kind": "video", "model": "test-video", "parameters": map[string]any{"duration": 5, "resolution": "1080p"}, "outputs": 1,
						"prompt": "prompt.txt", "prompt_sha256": digest, "inputs": []any{map[string]any{"path": "inputs/01-frame.png", "slot": "first_image", "role": "first"}},
					})
					// Файл опоры отдельно закрепляется без предположений об именовании requestsnapshot.
					if err := os.MkdirAll(filepath.Join(asset, "inputs"), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(asset, "inputs", "01-frame.png"), captureFrame, 0644); err != nil {
						t.Fatal(err)
					}
					write(path, map[string]any{"schema_version": 1, "shots": map[string]any{"M03": map[string]any{"scene_sha256": fingerprint}}})
				}
				target := filepath.Join(e.project, "plan", "batches", "M03-repeat")
				args := []string{"M03", "--source", source, "--work-dir", target, "--pricing", e.pricing, "--no-account"}
				if fingerprint == "" || fingerprint == "повреждён" {
					checkRetryRefusal(t, e, source, target, path, args)
					return
				}
				before := bundleProjectTree(t, sourceDir)
				calls := len(e.service.Calls(""))
				result, err := tools.Run(e.project, "regenerate_shot", args)
				if err != nil {
					t.Fatal(err)
				}
				if result.Code == nil || *result.Code != 0 {
					t.Fatalf("повтор: %+v", result)
				}
				data, err := os.ReadFile(filepath.Join(target, "workflow.json"))
				if err != nil {
					t.Fatal(err)
				}
				var document map[string]any
				if err := json.Unmarshal(data, &document); err != nil {
					t.Fatal(err)
				}
				if document["scene_sha256"] != fingerprint {
					t.Fatal("повтор присвоил текущую постановку")
				}
				view, err := production.ReadPackage(e.project, target)
				if err != nil || view == nil || view.SceneChanged != stale {
					t.Fatalf("неверное устаревание повтора: %+v / %v", view, err)
				}
				if view.Stage != "request_choice" || view.Pending() == nil || view.Request == nil || view.Request.AttemptStatus == nil || *view.Request.AttemptStatus != "prepared" {
					t.Fatal("повтор не остановился на вопросе отправки")
				}
				if !maps.Equal(before, bundleProjectTree(t, sourceDir)) || len(e.service.Calls("")) != calls {
					t.Fatal("повтор изменил исходные материалы или обратился к провайдеру")
				}
			})
		}
	}
}

// checkRetryRefusal различает источники отказа с общим кодом 3. Проверяем
// причину у владельца и передачу именно её объяснения через команду.
func checkRetryRefusal(t *testing.T, e *env, source, target, path string, args []string) {
	t.Helper()
	check := e.beforeRefusal()
	got, err := regenerateshot.Regenerate(context.Background(), e.project, "M03", regenerateshot.Options{
		Source: source, WorkDir: target, PricingPath: e.pricing,
	})
	check()
	var origin *regenerateshot.SceneOriginError
	if got != nil || !errors.As(err, &origin) || !toolrt.Is(err, "LookupError") || origin.Shot != "M03" || origin.Path != path {
		t.Fatalf("причина отказа повтора: %v", err)
	}
	result, runErr := tools.Run(e.project, "regenerate_shot", args)
	check()
	if runErr != nil || result.Code == nil || *result.Code != 3 || result.Stdout != "" || result.Stderr != toolrt.TextMode(err.Error()+"\n") ||
		!strings.Contains(result.Stderr, origin.Shot) {
		t.Fatalf("передача отказа повтора: %v, %q, %v", result, result.Stderr, runErr)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("при отказе создан пакет: %v", err)
	}
}
