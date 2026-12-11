package sceneregistry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// TestShotStatusWithoutAnimatic проверяет создание статуса реальной приёмкой плана:
// самостоятельная проба не получает решений, а старые неизвестные поля не очищаются.
func TestShotStatusWithoutAnimatic(t *testing.T) {
	for _, previous := range []string{"", `{"schema_version":1,"current_animatic_status":"approved","approved_animatic":{"note":"оставить"},"shots":{},"extra":42}`} {
		t.Run(previous, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "plan/production-status.json")
			if previous != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(previous), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := WriteAcceptedFingerprints(root, toolcli.Record("M01", strings.Repeat("a", 64)), true); err != nil {
				t.Fatal(err)
			}
			result, err := ReadProductionStatus(root)
			if err != nil {
				t.Fatal(err)
			}
			fingerprints, err := AcceptedFingerprints(result)
			if err != nil || fingerprints.Value("M01") != strings.Repeat("a", 64) {
				t.Fatal("приёмка плана потеряна", err)
			}
			if previous == "" {
				template, err := toolrt.LoadJSONFile("../../resources/templates/project/plan/production-status.json")
				if err != nil {
					t.Fatal(err)
				}
				expected := template.(*toolrt.Dict)
				expected.Set("shots", result.Value("shots"))
				a, _ := toolrt.DumpsJSON(expected, toolrt.DumpOptions{})
				b, _ := toolrt.DumpsJSON(result, toolrt.DumpOptions{})
				if a != b {
					t.Fatal("новая приёмка расходится с шаблоном или добавляет принятие аниматика")
				}
			} else if result.Value("current_animatic_status") != "approved" || !result.Has("approved_animatic") || !toolrt.Equal(result.Value("extra"), toolrt.NewInt(42)) {
				t.Fatal("приёмка плана удалила старые неизвестные решения")
			}
		})
	}
}
