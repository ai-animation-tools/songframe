package animatic

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
)

const manifestFile = "plan/animatic/latest/manifest.json"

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

// TestManifestTypeErrors проверяет, где останавливается чтение повреждённой сборки.
// Ни список планов, ни признаки свежести не должны возвращаться частично.
func TestManifestTypeErrors(t *testing.T) {
	for _, tc := range []struct {
		name, manifest string
		reason         dynvalue.TypeErrorReason
		field          string
	}{
		{"null", `{"shots":[{"id":"T01"},null]}`, dynvalue.NullReceiver, "id"},
		{"card", `{"shots":[{"id":"T01","path":5}]}`, dynvalue.NonStringPath, "path"},
		{"missing-id", `{"shots":[{"path":"card.png"}]}`, dynvalue.NonStringPath, "path"},
		{"audio", `{"shots":[],"source_audio":5}`, dynvalue.NonStringPath, "paths[1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := statusProject(t)
			if err := os.WriteFile(filepath.Join(root, manifestFile), []byte(tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			projectfs.SetWriteCheck(t.Name(), func(string) []string {
				t.Fatal("чтение сборки дошло до записи")
				return nil
			})
			defer projectfs.SetWriteCheck(t.Name(), nil)
			check := func(operation string, err error) {
				t.Helper()
				var failure *dynvalue.TypeError
				if !errors.As(err, &failure) || failure == nil || failure.Reason != tc.reason || failure.Name != tc.field {
					t.Fatalf("%s: ожидался отказ для %q, получено %T %#v", operation, tc.field, err, err)
				}
				if after, err := golden.TreeDigest(root); err != nil || after != before {
					t.Fatalf("%s: не подтверждена сохранность файлов проекта, ошибка %v", operation, err)
				}
			}
			view, err := ViewAnimatic(root)
			check("ViewAnimatic", err)
			state, err := Inspect(root)
			check("Inspect", err)
			if !reflect.DeepEqual(view, View{}) || !reflect.DeepEqual(state, State{}) {
				t.Fatalf("частичный результат: %+v, %+v", view, state)
			}
		})
	}
}

// TestAnimaticRefreshReadsRestoredVideo проверяет повторное чтение в одном сеансе.
// Замена синтетического MP4 оставляет прежние размер и mtime.
func TestAnimaticRefreshReadsRestoredVideo(t *testing.T) {
	root := statusProject(t)
	before, err := ViewAnimatic(root)
	if err != nil || before.Built == nil || !before.Built.Fresh {
		t.Fatalf("исходный аниматик должен быть свежим: %+v, %v", before, err)
	}
	video := *before.Built.VideoPath
	info, err := os.Stat(video)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	data[0] ^= 1
	if err := os.WriteFile(video, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(video, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	restored, err := os.Stat(video)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Size() != info.Size() || !restored.ModTime().Equal(info.ModTime()) {
		t.Fatal("у восстановленного файла изменились размер или mtime")
	}
	after, err := ViewAnimatic(root)
	want := "Вход аниматика изменён или отсутствует: plan/animatic/latest/sample.mp4. Нужна пересборка."
	if err != nil || after.Built == nil || after.Built.Fresh || !slices.Equal(after.Problems, []string{want}) {
		t.Fatalf("восстановленный аниматик должен устареть: %+v, %v", after, err)
	}
}

// TestAnimaticIgnoresProductionDecision проверяет read-only вид самостоятельной пробы:
// любое содержимое решения о производстве не меняет пробу и сохраняется побайтно.
func TestAnimaticIgnoresProductionDecision(t *testing.T) {
	for _, decision := range []string{`{"current_animatic_status":"approved","approved_animatic":{"keep":true},"shots":{"M01":{"scene_sha256":"сохранить"}},"extra":42}`, `{"shots":`, `null`} {
		t.Run(decision, func(t *testing.T) {
			root := statusProject(t)
			before, err := ViewAnimatic(root)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "plan/production-status.json")
			if err := os.WriteFile(path, []byte(decision), 0600); err != nil {
				t.Fatal(err)
			}
			after, err := ViewAnimatic(root)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(before)
			b, _ := json.Marshal(after)
			if string(a) != string(b) {
				t.Fatal("решение производства изменило самостоятельную пробу")
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != decision {
				t.Fatal("чтение изменило статус производства", err)
			}
			var fields map[string]any
			if err := json.Unmarshal(b, &fields); err != nil {
				t.Fatal(err)
			}
			if _, exists := fields["approval"]; exists {
				t.Fatal("DTO всё ещё содержит принятие")
			}
		})
	}
}
