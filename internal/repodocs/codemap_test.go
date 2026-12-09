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
		if err == nil || !strings.Contains(err.Error(), "файл "+missing+" не назван") {
			t.Fatalf("карта без %s в Paths должна давать ошибку покрытия, получено: %v", missing, err)
		}
	}
}
