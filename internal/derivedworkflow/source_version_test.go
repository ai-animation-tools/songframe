package derivedworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSourceVideoVersion — новое содержимое по прежнему пути меняет версию из проверенного
// снимка. Неверный отпечаток не оставляет в DTO адрес старого источника; кодеки не запускаются.
func TestSourceVideoVersion(t *testing.T) {
	root := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plan/project.json", []byte(`{"schema_version":1,"fps":30}`))
	write("plan/scenes.json", []byte(`{"schema_version":1,"fps":30,"sequences":[],"scenes":[{"id":"M01","start_frame":0,"end_frame_exclusive":90},{"id":"M02","derived_from":{"shot":"M01"},"start_frame":90,"end_frame_exclusive":180}]}`))
	previous := mediaReady
	mediaReady = func() bool { return false }
	t.Cleanup(func() { mediaReady = previous })
	flow := New(&fakeJobs{})
	for _, content := range []string{"первый синтетический ролик", "второй синтетический ролик"} {
		write("assets/shots/M01/video.mp4", []byte(content))
		manifest := map[string]any{"schema_version": 1, "shot": "M01", "accepted_edit": map[string]any{"fps": "30/1", "frames": 90, "video": map[string]any{"path": "video.mp4", "sha256": sha(content)}}}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		write("assets/shots/M01/manifest.json", data)
		view, err := flow.View(root, "M02")
		if err != nil {
			t.Fatal(err)
		}
		if view.SourceVersion != sha(content) || view.SourcePath == nil || *view.SourcePath != filepath.Join(root, "assets", "shots", "M01", "video.mp4") {
			t.Fatalf("версия источника: %+v", view)
		}
	}
	write("assets/shots/M01/video.mp4", []byte("неподтверждённая замена"))
	view, err := flow.View(root, "M02")
	if err != nil {
		t.Fatal(err)
	}
	if view.SourcePath != nil || view.SourceVersion != "" {
		t.Fatalf("непроверенный источник: %+v", view)
	}
}
