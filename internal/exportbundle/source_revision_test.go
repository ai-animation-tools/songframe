package exportbundle

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestBundleSourceRevision отказывает по отсутствующим или заменённым байтам принятого
// видео в обоих режимах: ссылка и копия обязаны соответствовать описателю пакета.
func TestBundleSourceRevision(t *testing.T) {
	for _, copyMedia := range []bool{false, true} {
		for _, broken := range []string{"missing", "changed"} {
			t.Run(broken+map[bool]string{false: "/links", true: "/copies"}[copyMedia], func(t *testing.T) {
				project := filepath.Join(t.TempDir(), "project")
				copyProject(t, project)
				video := filepath.Join(project, "assets/shots/M01/video.mp4")
				var err error
				if broken == "missing" {
					err = os.Remove(video)
				} else {
					err = os.WriteFile(video, []byte("другая версия принятого видео"), 0o644)
				}
				if err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(t.TempDir(), "bundle")
				if _, err := export(context.Background(), project, target, copyMedia); err == nil {
					t.Fatal("пакет опубликован с непригодным принятым видео")
				}
				if _, err := os.Stat(filepath.Join(target, "bundle.json")); !os.IsNotExist(err) {
					t.Fatalf("после отказа виден готовый пакет: %v", err)
				}
			})
		}
	}
}
