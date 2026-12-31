package mediatest

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// SavedRequest воспроизводит документы прежнего приложения после «Сохранить в очередь».
// У видео менялся этап, у опоры сохранялся image_request_choice. Запрос уже заморожен.
func SavedRequest(t testing.TB, project, dir string, image bool) string {
	t.Helper()
	stage := "request_choice"
	if image {
		stage = "image_request_choice"
	}
	path := filepath.Join(dir, "workflow.json")
	value, err := toolrt.LoadJSONFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w := value.(*toolrt.Dict)
	w.Set("stage", "ready")
	if image {
		w.Set("stage", stage)
		w.Set("request_dir", nil)
	}
	w.Set("wait_reason", "user_saved")
	w.Set("pending_decision", nil)
	w.Set("decision", toolcli.Record("stage", stage, "verdict", "park"))
	if err := toolrt.WriteJSONAtomic(path, w); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(project, "plan", "awaiting", w.Value("shot").(string))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, target); err != nil {
		t.Fatal(err)
	}
	return target
}
