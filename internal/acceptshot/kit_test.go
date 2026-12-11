package acceptshot

import (
	"os"
	"path/filepath"
	"testing"
)

// TestKitExists — комплектом считается только непустая папка плана в assets; пустая (след отката клипа)
// удаляется и приёмку не останавливает.
func TestKitExists(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "M01")
	if exists, err := kitExists(missing); exists || err != nil {
		t.Fatalf("нет папки: %v %v", exists, err)
	}
	empty := filepath.Join(root, "M02")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if exists, err := kitExists(empty); exists || err != nil {
		t.Fatalf("пустая папка: %v %v", exists, err)
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatalf("пустая папка не удалена: %v", err)
	}
	kit := filepath.Join(root, "M03")
	if err := os.MkdirAll(kit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kit, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if exists, err := kitExists(kit); !exists || err != nil {
		t.Fatalf("комплект: %v %v", exists, err)
	}
}

// TestLocalKitInspection отличает данные от пустого назначения общей проверкой без очистки.
// Сборка из опор использует её до журнальной публикации и не удаляет папку при чтении.
func TestLocalKitInspection(t *testing.T) {
	root := t.TempDir()
	for _, kind := range []string{"нет", "пустая", "данные", "файл"} {
		target := filepath.Join(root, kind)
		if kind == "пустая" || kind == "данные" {
			if err := os.Mkdir(target, 0755); err != nil {
				t.Fatal(err)
			}
		}
		if kind == "данные" {
			if err := os.WriteFile(filepath.Join(target, "заметка.txt"), []byte("сохранить"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if kind == "файл" {
			if err := os.WriteFile(target, []byte("сохранить"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		exists, err := KitExists(target)
		if kind == "файл" {
			if err == nil {
				t.Fatal("файл принят за пустую папку")
			}
			continue
		}
		if err != nil || exists != (kind == "данные") {
			t.Fatalf("%s: %v %v", kind, exists, err)
		}
		if kind == "пустая" {
			if _, err := os.Stat(target); err != nil {
				t.Fatal("проверка удалила папку")
			}
		}
	}
}
