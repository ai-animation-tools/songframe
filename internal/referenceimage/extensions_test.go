package referenceimage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/sources"
)

// TestAttachPreservesExtensions проверяет дополнение существующего референса без потери
// расширений у описи, изображений, кастинга и нетронутых сущностей, а также откат и retry.
func TestAttachPreservesExtensions(t *testing.T) {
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
	put("source/manifest.json", `{"schema_version":1,"custom":`+extra+`,"kinds":[{"id":"prop","label":"Предмет","dir":"props","custom":null}],"references":[{"id":"beacon","kind":"prop","name":"Маяк","short_name":"Маяк","description":"Опора","prompt":null,"custom":`+extra+`,"files":[{"path":"props/beacon.png","view":"full","custom":`+extra+`}]}]}`)
	put("plan/cast.json", `{"schema_version":1,"custom":`+extra+`,"entities":[{"id":"world","kind":"world","name":"Мир","short_name":"Мир","role":"Обстановка","appearance":"Свет","images":[],"initial_state":{},"custom":null},{"id":"beacon","kind":"prop","name":"Маяк","short_name":"Маяк","role":"Опора","appearance":"Опора","images":["props/beacon.png"],"initial_state":{},"custom":`+extra+`}],"properties":{"world":[],"prop":[]}}`)
	put("source/props/beacon.png", "прежний подставной вид")
	put("plan/reference-images/test/result.png", "\x89PNG\r\n\x1a\nподставной оригинал")
	result := Result{ID: "test", Path: filepath.Join(project, "plan/reference-images/test/result.png"), Prompt: "Точный промпт"}
	oldSave := saveAttachedCast
	t.Cleanup(func() { saveAttachedCast = oldSave })
	refusal := errors.New("подставной отказ после описи")
	saveAttachedCast = func(string, any) error { return refusal }
	before := digest(t, project)
	if err := Attach(project, "beacon", result, "side"); !errors.Is(err, refusal) {
		t.Fatalf("отказ: %v", err)
	}
	if !reflect.DeepEqual(before, digest(t, project)) {
		t.Fatal("отказ изменил дерево")
	}
	saveAttachedCast = oldSave
	if err := Attach(project, "beacon", result, "side"); err != nil {
		t.Fatal(err)
	}
	document := cast.Read(project).Value
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(document, "custom")))
	entities, _ := dynvalue.AsArray(dynvalue.Get(document, "entities"))
	if dynvalue.Get(entities[0], "custom") != nil {
		t.Fatal("null нетронутой сущности потерян")
	}
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(entities[1], "custom")))
	images, _ := dynvalue.AsArray(dynvalue.Get(entities[1], "images"))
	if !reflect.DeepEqual(images, []any{"props/beacon.png", "props/beacon-generated-test.png"}) {
		t.Fatalf("выбор изображений: %v", images)
	}
	manifest := sources.ReadManifest(project)
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(manifest, "custom")))
	refs, _ := dynvalue.AsArray(dynvalue.Get(manifest, "references"))
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(refs[0], "custom")))
	files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
	if len(files) != 2 {
		t.Fatal("не добавлено изображение")
	}
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(files[0], "custom")))
	if dynvalue.Get(files[1], "custom") != dynvalue.Undefined {
		t.Fatal("новое изображение унаследовало расширение")
	}
	before = digest(t, project)
	if err := Attach(project, "beacon", result, "side"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, digest(t, project)) {
		t.Fatal("повторный Attach изменил дерево")
	}
	if _, err := cast.ViewProject(project); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, digest(t, project)) {
		t.Fatal("чтение изменило дерево")
	}
}
