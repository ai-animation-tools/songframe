package animaticfresh

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/sceneregistry"
)

// freshProject создаёт синтетические байты аудио и MP4: проверке отпечатков не нужен медиакодек.
func freshProject(t *testing.T) (string, *dynvalue.Object) {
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
	audio, video := []byte("проверочный звук"), []byte("проверочный итоговый ролик")
	write("plan/scenes.json", registry)
	write("plan/project.json", []byte(`{"name":"Проверка представлений","animatic_video":"sample.mp4"}`))
	write("source/track.mp3", audio)
	write("plan/animatic/latest/sample.mp4", video)
	value, err := json.Marshal(map[string]any{
		"shots": []any{}, "video_file": "sample.mp4", "video_sha256": digestBytes(video),
		"scene_registry_sha256": sceneregistry.AnimaticDigest(registry),
		"project_inputs":        map[string]any{"name": "Проверка представлений", "animatic_video": "sample.mp4"},
		"source_hashes":         map[string]any{"source/track.mp3": digestBytes(audio)},
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := dynvalue.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return root, manifest.(*dynvalue.Object)
}

// TestFreshRequiresFinalVideoAndAudio проверяет наличие и фактические байты итогового MP4
// независимо от сохранённой приёмки; смена аудио также снимает свежесть без кодирования.
func TestFreshRequiresFinalVideoAndAudio(t *testing.T) {
	for _, name := range []string{"актуальные входы", "нет MP4", "изменён MP4", "изменён трек"} {
		t.Run(name, func(t *testing.T) {
			root, manifest := freshProject(t)
			path := filepath.Join(root, "plan", "animatic", "latest", "sample.mp4")
			switch name {
			case "нет MP4":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "изменён MP4":
				if err := os.WriteFile(path, []byte("другой итоговый ролик"), 0o644); err != nil {
					t.Fatal(err)
				}
			case "изменён трек":
				if err := os.WriteFile(filepath.Join(root, "source", "track.mp3"), []byte("другой звук"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			fresh, err := Fresh(root, manifest)
			if err != nil || fresh != (name == "актуальные входы") {
				t.Fatalf("fresh=%v, ошибка=%v", fresh, err)
			}
		})
	}
}

// TestScenarioReviewDoesNotRequireAbsentApproval сохраняет прежний контракт UI: отсутствие
// записи не требует утверждения задним числом, а явный needsScenesReview снимает свежесть.
func TestScenarioReviewDoesNotRequireAbsentApproval(t *testing.T) {
	root, _ := freshProject(t)
	if review, err := ScenarioNeedsReview(root); err != nil || review {
		t.Fatalf("пустая запись: %v, %v", review, err)
	}
	path := filepath.Join(root, "plan", "scenario-workflow.json")
	for _, data := range []string{`{"schemaVersion":1}`, `{"schemaVersion":1,"needsScenesReview":true}`, `{"schemaVersion":1,"approval":"повреждено","needsScenesReview":true}`} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		review, err := ScenarioNeedsReview(root)
		want := data == `{"schemaVersion":1,"needsScenesReview":true}`
		if err != nil || review != want {
			t.Fatalf("%s: %v, %v", data, review, err)
		}
	}
}
