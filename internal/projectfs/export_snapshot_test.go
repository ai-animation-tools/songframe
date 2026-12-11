package projectfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExportSnapshotExcludesOwnOutput сохраняет обычный состав проектного снимка,
// но не принимает выход самого задания за новую версию его источников.
func TestExportSnapshotExcludesOwnOutput(t *testing.T) {
	root := t.TempDir()
	write := func(rel, value string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("source/song.wav", "песня")
	lock := LockProject(root)
	defer lock.Unlock()
	snapshot, err := SnapshotProjectExcluding(root, func(name string) bool { return strings.HasPrefix(name, "plan/batches/export/") })
	if err != nil {
		t.Fatal(err)
	}
	write("plan/batches/export/media/card.png", "выход")
	if err := snapshot.Verify(root); err != nil {
		t.Fatal(err)
	}
	write("source/song.wav", "другая песня")
	if err := snapshot.Verify(root); err == nil {
		t.Fatal("смена источника не замечена")
	}
}
