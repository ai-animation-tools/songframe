package production

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/shotstatus"
)

// TestAcceptedAssetVersion — версия плеера следует отпечатку принятого видео в манифесте,
// даже когда путь прежний. Текстовая заглушка и опора не запускают декодирование видео.
func TestAcceptedAssetVersion(t *testing.T) {
	project, dir, _ := cardEnv(t, "", []map[string]any{input("first.png", "first_image", "Первый кадр", "image-version")}, "first-version")
	for _, version := range []string{"first-version", "second-version"} {
		manifest := map[string]any{
			"generation":    map[string]any{"inputs": []any{input("first.png", "first_image", "Первый кадр", "image-version")}},
			"accepted_edit": map[string]any{"video": map[string]any{"path": "video.mp4", "sha256": version}},
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		shot, err := shotProduction(project, map[string]any{"id": "M01"}, "M01", nil, nil, 30, acceptance.Result{}, "", shotstatus.ShotState{State: StateStale})
		if err != nil {
			t.Fatal(err)
		}
		if shot.Asset == nil || shot.Asset.Version != version || shot.Asset.Video == nil || *shot.Asset.Video != filepath.Join(dir, "video.mp4") {
			t.Fatalf("версия и путь принятого видео: %+v", shot.Asset)
		}
	}
}
