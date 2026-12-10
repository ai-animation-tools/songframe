package animatic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
)

// statusProject создаёт свежую синтетическую сборку без запуска сборщика и медиапроцессов.
// Пустой список планов достаточен, чтобы проверить независимые решения общего файла статуса.
func statusProject(t *testing.T) string {
	t.Helper()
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
	registry := []byte(`{"fps":24,"scenes":[],"sequences":[]}`)
	write("plan/scenes.json", registry)
	write("plan/project.json", []byte(`{"name":"Проверка статуса","animatic_video":"sample.mp4"}`))
	write("source/track.mp3", []byte("проверочный звук"))
	write("plan/animatic/latest/sample.mp4", []byte("проверочный ролик"))
	manifest := map[string]any{
		"shots": []any{}, "video_file": "sample.mp4", "video_sha256": digestOf(filepath.Join(root, "plan", "animatic", "latest", "sample.mp4")),
		"scene_registry_sha256": sceneregistry.AnimaticDigest(registry),
		"project_inputs":        map[string]any{"name": "Проверка статуса", "animatic_video": "sample.mp4"},
		"source_hashes":         map[string]any{"source/track.mp3": digestOf(filepath.Join(root, "source", "track.mp3"))},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	write(manifestFile, data)
	return root
}

// TestStatusWritersKeepBothDecisions задерживает первого писателя на шлюзе, пока второй
// пытается записать свой результат. Порядок приёмки плана и возврата аниматика проверяется в обе стороны.
func TestStatusWritersKeepBothDecisions(t *testing.T) {
	for _, shotFirst := range []bool{false, true} {
		name := "сначала аниматик"
		if shotFirst {
			name = "сначала план"
		}
		t.Run(name, func(t *testing.T) {
			root := statusProject(t)
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			defer once.Do(func() { close(release) })
			var calls atomic.Int32
			projectfs.SetWriteCheck("status-writers", func(project string) []string {
				if project == root && calls.Add(1) == 1 {
					close(entered)
					<-release
				}
				return nil
			})
			t.Cleanup(func() { projectfs.SetWriteCheck("status-writers", nil) })
			shot := func() error {
				return sceneregistry.WriteAcceptedFingerprints(root, toolcli.Record("M01", strings.Repeat("a", 64)), true)
			}
			animatic := func() error { _, err := SetStatus(root, "review"); return err }
			first, second := animatic, shot
			if shotFirst {
				first, second = shot, animatic
			}
			firstDone := make(chan error, 1)
			go func() { firstDone <- first() }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("первый писатель не дошёл до шлюза")
			}
			secondDone, started := make(chan error, 1), make(chan struct{})
			go func() { close(started); secondDone <- second() }()
			<-started
			select {
			case err := <-secondDone:
				t.Fatalf("второй писатель пересёк незавершённое обновление: %v", err)
			case <-time.After(40 * time.Millisecond):
			}
			once.Do(func() { close(release) })
			for _, done := range []chan error{firstDone, secondDone} {
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("писатель не завершился после снятия барьера")
				}
			}
			status, err := sceneregistry.ReadProductionStatus(root)
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := sceneregistry.AcceptedFingerprints(status)
			if err != nil || accepted.Value("M01") != strings.Repeat("a", 64) || status.Value("current_animatic_status") != "review" {
				t.Fatalf("решения должны сохраниться вместе: %v, %v", status, err)
			}
		})
	}
}

// TestSetStatusRejectsCorruptRoot сохраняет повреждённые байты, включая корректный JSON
// чужой формы. Отсутствующий файл отдельно допускает принятие свежего аниматика.
func TestSetStatusRejectsCorruptRoot(t *testing.T) {
	for _, input := range []string{`{"shots":{"M01":`, `[]`, `null`, `"статус"`} {
		t.Run(input, func(t *testing.T) {
			root := statusProject(t)
			path := filepath.Join(root, filepath.FromSlash(statusFile))
			if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
				t.Fatal(err)
			}
			view, err := ViewAnimatic(root)
			if err != nil || view.Built == nil || !view.Built.Fresh {
				t.Fatalf("проверяется именно свежая сборка: %+v, %v, %v", view.Built, view.Problems, err)
			}
			for _, status := range []string{"approved", "review"} {
				if _, err := SetStatus(root, status); err == nil {
					t.Fatal("повреждённый статус принят к записи")
				}
				raw, err := os.ReadFile(path)
				if err != nil || string(raw) != input {
					t.Fatalf("повреждённые байты изменились: %q, %v", raw, err)
				}
			}
		})
	}
	t.Run("нет файла", func(t *testing.T) {
		view, err := SetStatus(statusProject(t), "approved")
		if err != nil || !view.Approval.Current {
			t.Fatalf("новый статус не создан: %+v, %v", view.Approval, err)
		}
	})
}
