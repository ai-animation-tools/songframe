package repodocs

import (
	"errors"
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

// requireUncoveredPath различает пропуск владельца и прочие ошибки того же файла.
// Из сообщения разработчику нужны сам путь, поле и файл для исправления карты.
func requireUncoveredPath(t *testing.T, err error, missing string) {
	t.Helper()
	if !errors.Is(err, uncoveredPath{missing}) {
		t.Fatalf("в списке ошибок нет uncoveredPath для %s, получено: %v", missing, err)
	}
	for _, part := range []string{missing, "Paths", "internal/repodocs/areas.go"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("в подсказке о пропуске %s нет %q: %v", missing, part, err)
		}
	}
}

// TestCodeMapRequiresCoveredFiles убирает из копии реальной карты по одному
// файлу сервиса и общего модуля сразу во всех областях, где он указан.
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
		requireUncoveredPath(t, err, missing)
	}
}

// TestCodeMapRequiresPathOwners проверяет один и несколько пропусков в маленьком
// репозитории. Владелец пакета не заменяет упоминание файла сервиса в Paths.
func TestCodeMapRequiresPathOwners(t *testing.T) {
	root := t.TempDir()
	const (
		service     = "internal/app/service.go"
		nested      = "frontend/src/shared/feature/rules/value.ts"
		flat        = "frontend/src/shared/value.ts"
		texts       = "frontend/src/shared/texts"
		testSupport = "frontend/src/shared/testing"
	)
	if err := os.MkdirAll(filepath.Join(root, pagesDir), 0o755); err != nil {
		t.Fatal(err)
	}
	const module = "export const value = 1;\n"
	for name, content := range map[string]string{
		service:                        "// Package app содержит сервис.\npackage app\n",
		"internal/app/service_test.go": "package app\n",
		nested:                         module,
		flat:                           module,
		texts + "/labels.ts":           module,
		testSupport + "/helpers.ts":    module,
		"frontend/src/shared/feature/rules/value.test.ts": module,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	saved := Areas
	t.Cleanup(func() { Areas = saved })
	paths := []string{service, nested, flat, texts, testSupport}
	Areas = []Area{{Title: "Сервисы и модули", Packages: []string{"internal/app"}, Paths: paths}}
	got, err := RenderCodeMap(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if !strings.Contains(got, "[`"+path+"`](../"+path+")") {
			t.Errorf("в карте нет ссылки на %s", path)
		}
	}
	for _, missing := range paths {
		t.Run(missing, func(t *testing.T) {
			Areas[0].Paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return path == missing })
			_, err := RenderCodeMap(root)
			requireUncoveredPath(t, err, missing)
		})
	}
	Areas[0].Paths = nil
	_, err = RenderCodeMap(root)
	for _, missing := range paths {
		requireUncoveredPath(t, err, missing)
	}
}
