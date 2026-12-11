package golden

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLocalFixtureMtime задаёт время файлов после копии образца и overlay: содержимое и исходный
// файл случая остаются прежними. Используются только синтетический JSON и локальное копирование.
func TestLocalFixtureMtime(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "overlay", "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := []byte("{\"проверка\":true}\n")
	if err := os.WriteFile(filepath.Join(dir, "overlay", "plan", "clock.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "case.json"), []byte(`{
  "base":"checks-base","project":"project",
  "mtime":{"plan/scenes.json":1609459200,"plan/clock.json":1640995200}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := Case{Dir: dir, Domain: "локальная проверка", Name: "явное время"}
	root := fixture.BuildProject(t)
	for name, seconds := range map[string]int64{"plan/scenes.json": 1609459200, "plan/clock.json": 1640995200} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || info.ModTime().Unix() != seconds || info.ModTime().Nanosecond() != 0 {
			t.Fatalf("время %s не задано в Unix-секундах: %v %v", name, info, err)
		}
	}
	for _, path := range []string{filepath.Join(root, "plan", "clock.json"), filepath.Join(dir, "overlay", "plan", "clock.json")} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(data) {
			t.Fatalf("mtime изменил содержимое: %q %v", got, err)
		}
	}
}
