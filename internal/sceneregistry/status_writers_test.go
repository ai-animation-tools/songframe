package sceneregistry_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/projectfs"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// TestAcceptedFingerprintsInsidePublication позволяет публикации комплекта обновить статус
// под своим замком, сохранив принятие аниматика, соседнего плана и дополнительные поля.
func TestAcceptedFingerprintsInsidePublication(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(sceneregistry.ProductionStatus))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	status := toolcli.Record("current_animatic_status", "approved", "extra", toolcli.Record("keep", true), "shots", toolcli.Record(
		"M01", toolcli.Record("scene_sha256", strings.Repeat("a", 64), "source_review", toolcli.Record("keep", true)),
		"M02", toolcli.Record("scene_sha256", strings.Repeat("b", 64)),
	))
	if err := toolrt.WriteJSONAtomic(path, status); err != nil {
		t.Fatal(err)
	}
	lock := projectfs.LockProject(root)
	err := sceneregistry.WriteAcceptedFingerprintsLocked(root, toolcli.Record("M01", strings.Repeat("c", 64)), true)
	lock.Changed()
	lock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	result, err := sceneregistry.ReadProductionStatus(root)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := sceneregistry.AcceptedFingerprints(result)
	if err != nil || accepted.Value("M01") != strings.Repeat("c", 64) || accepted.Value("M02") != strings.Repeat("b", 64) || result.Value("current_animatic_status") != "approved" || !result.Has("extra") {
		t.Fatalf("публикация потеряла соседние данные: %v, %v", result, err)
	}
	entry := result.Value("shots").(*toolrt.Dict).Value("M01").(*toolrt.Dict)
	if entry.Has("source_review") {
		t.Fatal("новая приёмка сохранила прежнюю сверку источника")
	}
}
