package animatic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
)

// TestSetStatusRebuildsRoadmap — принятие и возврат на просмотр перестраивают ROADMAP.md: строка про полную
// сборку следует за production-status.json.
func TestSetStatusRebuildsRoadmap(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	// Образец checks-base: свежая сборка на проверке, ROADMAP.md с «ожидает просмотра».
	project := filepath.Join(t.TempDir(), "project")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(root, "checks-base", "project"))); err != nil {
		t.Fatal(err)
	}
	// MP4 в образце нет (в Git не хранится): кладём свой файл и записываем его хеш в манифест.
	latest := filepath.Join(project, "plan", "animatic", "latest")
	if err := os.WriteFile(filepath.Join(latest, "sample-animatic.mp4"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(latest, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("video"))
	manifest = bytes.Replace(manifest, []byte("09b89cbad11d1aa93f3e6f252ace8cf8c5828954c148e6bf4b458d5ecaaf556c"), []byte(hex.EncodeToString(sum[:])), 1)
	if err := os.WriteFile(filepath.Join(latest, "manifest.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	roadmap := filepath.Join(project, "ROADMAP.md")
	for _, step := range []struct{ status, want, notWant string }{
		{"approved", "Полная сборка принята.", "ожидает просмотра"},
		{"review", "Полная сборка ожидает просмотра.", "Полная сборка принята."},
	} {
		if _, err := SetStatus(project, step.status); err != nil {
			t.Fatalf("%s: %v", step.status, err)
		}
		data, err := os.ReadFile(roadmap)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(data); !strings.Contains(text, step.want) || strings.Contains(text, step.notWant) {
			t.Fatalf("%s: ROADMAP.md:\n%s", step.status, text)
		}
	}
}
