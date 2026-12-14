package cast

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// TestSavePreservesExtensions проверяет расширения корня, сущностей и свойств при
// обычной правке, повторной записи и подставном отказе публикации после записи описи.
func TestSavePreservesExtensions(t *testing.T) {
	project := t.TempDir()
	put := func(rel, text string) {
		t.Helper()
		p := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const extra = `{"nested":[null,[],{},false,"заметка"],"null":null,"empty":[]}`
	input, err := dynvalue.Parse([]byte(`{"schema_version":1,"custom":` + extra + `,"entities":[{"id":"world","kind":"world","name":"Мир","short_name":"Мир","role":"Обстановка","appearance":"Свет","images":[],"initial_state":{},"custom":null},{"id":"beacon","kind":"prop","name":"Маяк","short_name":"","role":" Изменённая роль ","appearance":"Новое описание","images":[],"initial_state":{"light":" Включён "},"custom":` + extra + `}],"properties":{"world":[],"prop":[{"key":"light","label":"Свет","custom":` + extra + `}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	put("source/manifest.json", `{"schema_version":1,"references":[{"id":"beacon","description":"Прежнее описание","files":[],"custom":null}]}`)
	put("plan/cast.json", dynvalue.Stringify(input))
	beforeInput := dynvalue.Stringify(input)
	oldWrite := writeFile
	t.Cleanup(func() { writeFile = oldWrite })
	refusal := errors.New("подставной отказ кастинга")
	failed := false
	writeFile = func(path string, data []byte) error {
		if filepath.Base(path) == "cast.json" && !failed {
			failed = true
			return refusal
		}
		return oldWrite(path, data)
	}
	before := golden.TreeFiles(t, project)
	if _, err := Save(project, input); !errors.Is(err, refusal) {
		t.Fatalf("отказ: %v", err)
	}
	assertSameTree(t, before, golden.TreeFiles(t, project))
	writeFile = oldWrite
	var previous []byte
	for round := 0; round < 2; round++ {
		result, err := Save(project, input)
		if err != nil {
			t.Fatal(err)
		}
		if dynvalue.Stringify(input) != beforeInput {
			t.Fatal("сохранение изменило входное дерево")
		}
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(result.Value("custom")))
		entities, _ := dynvalue.AsArray(result.Value("entities"))
		if dynvalue.Get(entities[0], "custom") != nil {
			t.Fatal("null сущности потерян")
		}
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(entities[1], "custom")))
		properties, _ := dynvalue.AsArray(dynvalue.GetPath(result, "properties", "prop"))
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(properties[0], "custom")))
		if dynvalue.Get(entities[1], "role") != "Изменённая роль" || dynvalue.GetPath(entities[1], "initial_state", "light") != "Включён" {
			t.Fatal("нормализация известных полей потеряна")
		}
		if result.Value("absent") != dynvalue.Undefined || dynvalue.Get(entities[1], "height") != dynvalue.Undefined {
			t.Fatal("отсутствующее поле появилось")
		}
		actual, err := os.ReadFile(Path(project))
		if err != nil {
			t.Fatal(err)
		}
		if round > 0 && string(actual) != string(previous) {
			t.Fatal("повторная запись изменила байты")
		}
		golden.AssertJSON(t, dynvalue.Raw(result), dynvalue.Raw(Read(project).Value))
		previous = actual
	}
}
