package builtoutput

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCheckedBundlePaths проверяет новые границы вложенных экспортных пакетов на обычных
// временных файлах. Фиксированная глубина проб остаётся прежней, общий каталог не удаляется.
func TestCheckedBundlePaths(t *testing.T) {
	project := t.TempDir()
	for _, folder := range []string{"plan/batches/пакет", "plan/batches/архив/пакет", "plan/batches/архив/год/пакет", "plan/batches-x/пакет"} {
		directory := filepath.Join(project, filepath.FromSlash(folder))
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "bundle.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(project, "plan", "batches", "bundle.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		path string
		kind Kind
		want bool
	}{
		{"пакет первого уровня", "plan/batches/пакет", BundleDirectory, true},
		{"вложенный пакет", "plan/batches/архив/пакет", BundleDirectory, true},
		{"глубоко вложенный пакет", "plan/batches/архив/год/пакет", BundleDirectory, true},
		{"файл первого уровня", "plan/batches/пакет/bundle.json", BundleFile, true},
		{"файл вложенного пакета", "plan/batches/архив/год/пакет/bundle.json", BundleFile, true},
		{"общая папка", "plan/batches", BundleDirectory, false},
		{"файл в общей папке", "plan/batches/bundle.json", BundleFile, false},
		{"соседняя папка", "plan/batches-x/пакет", BundleDirectory, false},
		{"проект", ".", BundleDirectory, false},
		{"отсутствующий пакет", "plan/batches/нет/пакет", BundleDirectory, false},
		{"файл вместо папки", "plan/batches/пакет/bundle.json", BundleDirectory, false},
		{"папка вместо файла", "plan/batches/архив/пакет", BundleFile, false},
		{"проба первого уровня", "plan/batches/пакет", Directory, true},
		{"файл пробы первого уровня", "plan/batches/пакет/bundle.json", File, true},
		{"вложенность запрещена пробе", "plan/batches/архив/пакет", Directory, false},
		{"вложенность запрещена файлу пробы", "plan/batches/архив/пакет/bundle.json", File, false},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			path := filepath.Join(project, filepath.FromSlash(item.path))
			got, err := Checked(project, path, item.kind)
			if (err == nil) != item.want {
				t.Fatalf("Checked(%q, %q): путь %q, ошибка %v", item.path, item.kind, got, err)
			}
			if item.want && got != path {
				t.Fatalf("получен путь %q, нужен %q", got, path)
			}
		})
	}
	if _, err := Checked(project, "plan/batches/пакет", BundleDirectory); err == nil {
		t.Fatal("относительный путь принят")
	}
}

// TestCheckedBundleRejectsLinks проверяет каждый проектный компонент пути: вложенность не
// должна разрешать удаление через ссылку на общий каталог, папку пакета или его файл.
func TestCheckedBundleRejectsLinks(t *testing.T) {
	for _, component := range []string{"plan", "plan/batches", "plan/batches/архив", "plan/batches/архив/пакет", "plan/batches/архив/пакет/bundle.json"} {
		t.Run(component, func(t *testing.T) {
			project := t.TempDir()
			target := filepath.Join(project, "plan", "batches", "архив", "пакет")
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := filepath.Join(target, "bundle.json")
			if err := os.WriteFile(manifest, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(project, filepath.FromSlash(component))
			original := filepath.Join(t.TempDir(), "исходный-компонент")
			if err := os.Rename(link, original); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(original, link); err != nil {
				t.Fatal(err)
			}
			if _, err := Checked(project, manifest, BundleFile); err == nil {
				t.Fatal("файл по пути со ссылкой принят")
			}
			if component != "plan/batches/архив/пакет/bundle.json" {
				if _, err := Checked(project, target, BundleDirectory); err == nil {
					t.Fatal("папка по пути со ссылкой принята")
				}
			}
		})
	}
}
