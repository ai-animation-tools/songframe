package repodocs

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// update перезаписывает docs/code-map.md сгенерированной картой: `wails3 task docs:map`.
var update = flag.Bool("update", false, "перезаписать docs/code-map.md")

// TestCodeMap требует, чтобы карта кода покрывала все пакеты и страницы и совпадала с
// закоммиченной. Падение после добавления пакета или страницы — сигнал внести их в areas.go,
// написать комментарий и выполнить `wails3 task docs:map`.
func TestCodeMap(t *testing.T) {
	got, err := RenderCodeMap(repoRoot)
	if err != nil {
		t.Fatalf("карта кода не собирается:\n%v", err)
	}
	file := filepath.Join(repoRoot, CodeMapFile)
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v: выполните `wails3 task docs:map`", err)
	}
	if string(want) != got {
		t.Fatalf("%s устарела: выполните `wails3 task docs:map` и закоммитьте результат", CodeMapFile)
	}
}

// TestCodeMapRequiresCoveredFiles проверяет инвариант покрытия: файл сервиса internal/app или
// общий модуль frontend/src/shared, не названный в Paths ни одной области, — ошибка карты. Для
// каждого такого файла он убирается из копии Areas, и сборка карты обязана назвать именно его.
func TestCodeMapRequiresCoveredFiles(t *testing.T) {
	files, err := filesToCover(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("нет файлов для проверки покрытия: каталоги coveredFiles пусты или переименованы")
	}
	saved := Areas
	defer func() { Areas = saved }()
	for _, dir := range []string{"internal/app/", "frontend/src/shared/"} {
		i := slices.IndexFunc(files, func(f string) bool { return strings.HasPrefix(f, dir) })
		if i < 0 {
			t.Fatalf("в %s нет файлов для проверки покрытия", dir)
		}
		missing := files[i]
		Areas = make([]Area, len(saved))
		for n, a := range saved {
			a.Paths = slices.DeleteFunc(slices.Clone(a.Paths), func(p string) bool { return p == missing })
			Areas[n] = a
		}
		_, err := RenderCodeMap(repoRoot)
		if err == nil || !strings.Contains(err.Error(), "путь "+missing+" не назван") {
			t.Fatalf("карта без %s в Paths должна давать ошибку покрытия, получено: %v", missing, err)
		}
	}
}

// TestCodeMapRequiresNestedSharedOwner сверяет принятие вложенного модуля с владельцем,
// отказ без него и покрытие двух агрегатов по каталогу. Тестовые модули в карту не попадают.
func TestCodeMapRequiresNestedSharedOwner(t *testing.T) {
	root := t.TempDir()
	const (
		nested      = "frontend/src/shared/feature/rules/value.ts"
		flat        = "frontend/src/shared/value.ts"
		texts       = "frontend/src/shared/texts"
		testSupport = "frontend/src/shared/testing"
	)
	for _, dir := range []string{"internal/app", pagesDir} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{nested, flat, texts + "/labels.ts", testSupport + "/helpers.ts", "frontend/src/shared/feature/rules/value.test.ts"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("export const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	saved := Areas
	t.Cleanup(func() { Areas = saved })
	paths := []string{nested, flat, texts, testSupport}
	for _, missing := range paths {
		t.Run(missing, func(t *testing.T) {
			Areas = []Area{{Title: "Общие модули", Paths: slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return path == missing })}}
			if _, err := RenderCodeMap(root); err == nil || !strings.Contains(err.Error(), missing+" не назван") {
				t.Fatalf("ожидался отказ из-за отсутствия владельца %s, получено: %v", missing, err)
			}
		})
	}
	Areas = []Area{{Title: "Общие модули", Paths: paths}}
	if _, err := RenderCodeMap(root); err != nil {
		t.Fatal(err)
	}
}
