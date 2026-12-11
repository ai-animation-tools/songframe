package projectviews

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// TestDamagedAnimaticReceiptAllowsViews не подменяет канонические ошибки:
// только производная квитанция считается устаревшей и допускает пересборку видов.
func TestDamagedAnimaticReceiptAllowsViews(t *testing.T) {
	for _, data := range []string{"{", "[]", `{"shots":7}`, `{"shots":[null]}`} {
		t.Run(data, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "plan/animatic/latest/manifest.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			state, err := readAnimatic(NewSources(root), toolrt.NewDict(), toolcli.Record("current_animatic", "plan/animatic/latest/manifest.json"))
			if err != nil || state.fresh || state.approved || len(state.compiled) != 0 {
				t.Fatalf("повреждённая квитанция блокирует виды: %+v %v", state, err)
			}
		})
	}
}

// TestDamagedAnimaticReceiptFieldTypes допускает пересборку JSON-квитанции,
// которая разбирается, но содержит неверные типы внутри сведений о свежести.
func TestDamagedAnimaticReceiptFieldTypes(t *testing.T) {
	root := t.TempDir()
	latest := filepath.Join(root, "plan/animatic/latest")
	if err := os.MkdirAll(latest, 0o755); err != nil {
		t.Fatal(err)
	}
	scenes := []byte(`{"scenes":[]}`)
	if err := os.WriteFile(filepath.Join(root, "plan/scenes.json"), scenes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(latest, "film.mp4"), []byte("синтетическое видео"), 0o644); err != nil {
		t.Fatal(err)
	}
	receipt := toolcli.Record("scene_registry_sha256", sceneregistry.AnimaticDigest(scenes), "video_file", "film.mp4", "shots", []any{}, "source_hashes", toolrt.NewInt(7))
	text, err := toolrt.DumpsJSON(receipt, toolrt.Indented)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(latest, "manifest.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	state, err := readAnimatic(NewSources(root), toolrt.NewDict(), toolcli.Record("current_animatic", "plan/animatic/latest/manifest.json"))
	if err != nil || state.fresh || state.approved {
		t.Fatalf("битые типы блокируют виды: %+v %v", state, err)
	}
}
