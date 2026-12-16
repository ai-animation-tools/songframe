package referenceimage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/sourceedit"
)

// caseByName — случай эталона домена по имени каталога.
func caseByName(t *testing.T, domain, name string) golden.Case {
	t.Helper()
	for _, item := range golden.Load(t, domain) {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("нет случая %s/%s", domain, name)
	return golden.Case{}
}

// readJSON читает JSON-файл проекта в обычные значения Go.
func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// fileShape — пути изображений и промптов референсов описи: код → [путь, промпт, …] и общий промпт.
func fileShape(manifest map[string]any) map[string][]any {
	result := map[string][]any{}
	for _, item := range manifest["references"].([]any) {
		ref := item.(map[string]any)
		shape := []any{}
		for _, file := range ref["files"].([]any) {
			shape = append(shape, file.(map[string]any)["path"], file.(map[string]any)["prompt"])
		}
		result[ref["id"].(string)] = append(shape, ref["prompt"])
	}
	return result
}

// entityImages — images сущностей кастинга по коду.
func entityImages(cast map[string]any) map[string][]any {
	result := map[string][]any{}
	for _, item := range cast["entities"].([]any) {
		entity := item.(map[string]any)
		result[entity["id"].(string)] = entity["images"].([]any)
	}
	return result
}

// TestKindChangeMovesFiles — смена типа переносит изображения, их промпты и общий промпт в папку
// нового типа (байты те же), опустевшая папка без .gitkeep удаляется, а images кастинга получают
// новые пути без расширения выбора пользователя.
func TestKindChangeMovesFiles(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "unchanged")
	project := item.CopyProject(t)
	source := filepath.Join(project, "source")
	before := digest(t, source)
	input, _ := readInput(t, item)
	input.References[0].Kind = "location"
	input.References[1].Kind = "character"
	if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
		t.Fatal(err)
	}
	after := digest(t, source)
	for from, to := range map[string]string{
		"heroes/mira.png":            "locations/mira.png",
		"heroes/mira-2.png":          "locations/mira-2.png",
		"heroes/mira.png.prompt.txt": "locations/mira.png.prompt.txt",
		"vehicles/boat.png":          "heroes/boat.png",
		"vehicles/boat.prompt.txt":   "heroes/boat.prompt.txt",
	} {
		if _, ok := after[from]; ok {
			t.Errorf("%s остался на прежнем месте", from)
		}
		if after[to] != before[from] {
			t.Errorf("%s: байты не совпадают с %s", to, from)
		}
	}
	if _, err := os.Stat(filepath.Join(source, "vehicles")); !os.IsNotExist(err) {
		t.Error("опустевшая папка vehicles не удалена")
	}
	if _, ok := after["heroes/.gitkeep"]; !ok {
		t.Error("папка шаблона heroes потеряла .gitkeep")
	}
	want := map[string][]any{
		"mira": {"locations/mira.png", "locations/mira.png.prompt.txt", "locations/mira-2.png", nil, nil},
		"boat": {"heroes/boat.png", nil, "heroes/boat.prompt.txt"},
	}
	if got := fileShape(readJSON(t, filepath.Join(source, "manifest.json"))); !reflect.DeepEqual(got, want) {
		t.Errorf("опись: %v, ожидалось %v", got, want)
	}
	images := entityImages(readJSON(t, filepath.Join(project, "plan", "cast.json")))
	if !reflect.DeepEqual(images["mira"], []any{"locations/mira.png"}) || !reflect.DeepEqual(images["boat"], []any{"heroes/boat.png"}) {
		t.Errorf("images кастинга: %v", images)
	}
}

// TestPinnedKindChangeKeepsFiles — у закреплённого референса смена типа меняет только тип в описи:
// файлы и пути остаются прежними.
func TestPinnedKindChangeKeepsFiles(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "unchanged")
	project := item.CopyProject(t)
	source := filepath.Join(project, "source")
	before := digest(t, source)
	input, _ := readInput(t, item)
	input.References[0].Kind = "location"
	_, moves, err := sourceedit.SaveManifest(context.Background(), project, input, "", sourceedit.SaveOptions{Pinned: map[string]bool{"mira": true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 0 {
		t.Fatalf("закреплённый референс перенесён: %v", moves)
	}
	after := digest(t, source)
	delete(before, "manifest.json")
	delete(after, "manifest.json")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("файлы изменились: было %v, стало %v", before, after)
	}
}

// TestPinnedReferences проверяет прямую ссылку, ссылку только из карточки и защиту
// исходников, когда повреждённый реестр не позволяет вычислить наличие материалов.
func TestPinnedReferences(t *testing.T) {
	item := caseByName(t, "scenario-scenes", "mini-bounds")
	t.Run("повреждённый реестр", func(t *testing.T) {
		project := item.CopyProject(t)
		path := filepath.Join(project, "plan", "scenes.json")
		registry := readJSON(t, path)
		// Без источника состояния M02 производство не может проверить комплекты.
		delete(registry["scenes"].([]any)[1].(map[string]any), "state_from")
		dependencyJSON(t, path, registry)
		golden.ExpectUnchanged(t, project)
		want := map[string][]string{"mira": {}, "boat": {}}
		if got := PinnedReferences(project); !reflect.DeepEqual(got, want) {
			t.Fatalf("закрепление при отказе чтения: %v, ожидалось %v", got, want)
		}
	})
	t.Run("принятые планы и пакеты", func(t *testing.T) {
		project := item.CopyProject(t)
		path := filepath.Join(project, "plan", "scenes.json")
		registry := readJSON(t, path)
		m02 := registry["scenes"].([]any)[1].(map[string]any)
		// Оставляем лодку только в карточке, чтобы проверить оба пути закрепления.
		m02["references"] = []string{"mira"}
		m02["card"].(map[string]any)["primary_reference"] = "boat"
		dependencyJSON(t, path, registry)
		before := golden.TreeFiles(t, project)
		want := map[string][]string{"mira": {"M01", "M02", "M03"}, "boat": {"M02"}}
		if got := PinnedReferences(project); !reflect.DeepEqual(got, want) {
			t.Fatalf("закрепление планов: %v, ожидалось %v", got, want)
		}
		wantKinds := map[string]string{"mira": "character", "boat": "vehicle", "world": "world"}
		if kinds := EntityKinds(project); !reflect.DeepEqual(kinds, wantKinds) {
			t.Fatalf("типы сущностей: %v", kinds)
		}
		if changed := golden.Changes(before, golden.TreeFiles(t, project)); len(changed) != 0 {
			t.Fatalf("чтение изменило проект: %v", changed)
		}

		// У M03 есть только пакет в ожидании. План и его ссылки сохраняются
		// после удаления пакета, но закреплять референс за M03 больше нечему.
		if err := os.RemoveAll(filepath.Join(project, "plan", "awaiting", "M03-attempt-01")); err != nil {
			t.Fatal(err)
		}
		golden.ExpectUnchanged(t, project)
		want["mira"] = []string{"M01", "M02"}
		if got := PinnedReferences(project); !reflect.DeepEqual(got, want) {
			t.Fatalf("закрепление без пакета M03: %v, ожидалось %v", got, want)
		}
	})
}
