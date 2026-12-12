package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestCodexImageModelsFindsAgentExecutable сверяет путь каталога с диагностикой:
// в PATH процесса нет Codex, подделка доступна лишь через дополненное окружение.
func TestCodexImageModelsFindsAgentExecutable(t *testing.T) {
	rules := append(append([]fakeRule{}, codexReady...), fakeRule{
		Args: []string{"app-server", "--listen", "stdio://"},
		RPC: map[string]json.RawMessage{
			"initialize": json.RawMessage(`{}`),
			"model/list": json.RawMessage(`{"data":[{"model":"test-image","displayName":"Подставная модель"}],"nextCursor":null}`),
		},
	})
	for _, platform := range []string{"linux", "win32"} {
		t.Run(platform, func(t *testing.T) {
			dir := fakeDir(t, map[string]fakeScenario{"codex": {Rules: rules}})
			options := fakeOptions(t, t.TempDir())
			options.Platform = platform
			bin := filepath.Join(options.Home, ".local", "bin")
			if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(dir, bin); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(bin, "codex")
			if platform == "win32" {
				if err := os.Rename(path, filepath.Join(bin, "runner.exe")); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(filepath.Join(bin, "codex.json"), filepath.Join(bin, "runner.json")); err != nil {
					t.Fatal(err)
				}
				path += ".cmd"
				writeTestFile(t, path, []byte(`@"%dp0%\runner.exe" %*`))
			}
			config := Settings{Provider: Codex}
			check, err := CheckAgent(context.Background(), config, options)
			if err != nil || check.Availability != Available || check.ExecutablePath != path {
				t.Fatalf("диагностика подставного Codex: %+v, ошибка %v", check, err)
			}
			models, err := CodexImageModels(context.Background(), config, options)
			if err != nil || len(models) != 1 || models[0].Model != "test-image" {
				t.Fatalf("каталог подставного Codex: %+v, ошибка %v", models, err)
			}
		})
	}
}

// TestCodexImageModelsReportsMissingExecutable проверяет, что без подходящего файла каталог
// сообщает ту же причину, что диагностика, и не пытается запустить голое имя.
func TestCodexImageModelsReportsMissingExecutable(t *testing.T) {
	options := fakeOptions(t, t.TempDir())
	config := Settings{Provider: Codex}
	check, err := CheckAgent(context.Background(), config, options)
	if err != nil || check.Availability != NotFound {
		t.Fatalf("диагностика отсутствующей программы: %+v, ошибка %v", check, err)
	}
	models, err := CodexImageModels(context.Background(), config, options)
	if len(models) != 0 || err == nil || err.Error() != check.Message {
		t.Fatalf("каталог без программы: %+v, ошибка %v", models, err)
	}
}
