package cast

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
)

// TestInitPreservesDamagedDocument отличает отсутствие от повреждения и проверяет,
// что отказ обычного создания не меняет ни кастинг, ни соседние файлы проекта.
func TestInitPreservesDamagedDocument(t *testing.T) {
	for _, data := range []string{`{"schema_version":1,"entities":[{"role":"Сохранить роль"}],`, `{"entities":[null]}`} {
		t.Run(data, func(t *testing.T) {
			root := t.TempDir()
			for path, value := range map[string]string{
				"source/manifest.json": `{"schema_version":1,"references":[]}`,
				"plan/cast.json":       data,
				"plan/scenes.json":     `{"references":{"prop":"Сохранить связь"}}`,
			} {
				full := filepath.Join(root, path)
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := golden.TreeFiles(t, root)
			for range 2 {
				if _, err := Init(root); err == nil || !strings.Contains(err.Error(), textFileDamaged) {
					t.Fatalf("ожидался понятный отказ повреждённого кастинга, получено %v", err)
				}
				assertSameTree(t, before, golden.TreeFiles(t, root))
			}
		})
	}
}
