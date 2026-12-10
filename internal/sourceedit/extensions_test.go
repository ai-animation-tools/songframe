package sourceedit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/sources"
)

// TestSavePreservesExtensions сопоставляет расширения по ID референса и прежнему пути
// изображения даже при перестановке, переносе в другую папку и повторном сохранении.
func TestSavePreservesExtensions(t *testing.T) {
	project := t.TempDir()
	put := func(rel, text string) {
		t.Helper()
		target := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const extension = `{"nested":[null,[],{},false,"заметка"],"empty":[],"null":null}`
	put("source/manifest.json", `{"schema_version":1,"kinds":[{"id":"prop","label":"Предмет","dir":"props","custom":null},{"id":"location","label":"Место","dir":"locations"}],"track":{"path":"track.mp3","custom":[]},"lyrics":{"path":"text.md","custom":null},"idea":{"path":"description.md"},"cover":null,"custom":`+extension+`,"references":[{"id":"beacon","kind":"prop","name":"Маяк","short_name":"Маяк","description":"Опора","prompt":null,"custom":`+extension+`,"files":[{"path":"props/beacon.png","view":"full","custom":`+extension+`},{"path":"props/beacon-2.png","custom":null}]},{"id":"removed","kind":"prop","name":"Удаляемый","custom":"не переносить","files":[]}]}`)
	put("source/text.md", "[Куплет]\nТихо движется свет\n")
	put("source/track.mp3", "подставной трек")
	put("source/description.md", "Прежняя идея\n")
	put("source/props/beacon.png", "первый подставной вид")
	put("source/props/beacon-2.png", "второй подставной вид")
	put("incoming.png", "новый подставной вид")
	first, second, fresh := "props/beacon.png", "props/beacon-2.png", filepath.Join(project, "incoming.png")
	idea, side, description := "Новая идея", "side", "Изменено"
	input := Input{Idea: &TextInput{Text: &idea}, References: []ReferenceInput{
		{ID: "beacon", Kind: "location", Name: "Маяк", Description: &description, Files: []FileInput{{ExistingPath: &second}, {ExistingPath: &first, View: &side, Note: " правка "}, {SourcePath: &fresh}}},
		{ID: "new_ref", Kind: "prop", Name: "Новый", Files: []FileInput{{SourcePath: &fresh}}},
	}}
	before := digest(t, project)
	refusal := errors.New("подставной отказ до записи")
	if _, _, err := SaveManifest(context.Background(), project, input, "", SaveOptions{BeforeWrite: func() error { return refusal }}); !errors.Is(err, refusal) {
		t.Fatalf("отказ: %v", err)
	}
	if !reflect.DeepEqual(before, digest(t, project)) {
		t.Fatal("отказ изменил дерево")
	}
	for round := 0; round < 2; round++ {
		document, _, err := SaveManifest(context.Background(), project, input, "", SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		golden.AssertJSON(t, []byte(extension), dynvalue.Raw(document.Value("custom")))
		if document.Value("absent") != dynvalue.Undefined {
			t.Fatal("отсутствующее поле появилось")
		}
		refs, _ := dynvalue.AsArray(document.Value("references"))
		if len(refs) != 2 {
			t.Fatal("удалённый референс восстановился")
		}
		golden.AssertJSON(t, []byte(extension), dynvalue.Raw(dynvalue.Get(refs[0], "custom")))
		if dynvalue.Get(refs[1], "custom") != dynvalue.Undefined {
			t.Fatal("новый референс унаследовал расширение")
		}
		files, _ := dynvalue.AsArray(dynvalue.Get(refs[0], "files"))
		if dynvalue.Get(files[0], "custom") != nil {
			t.Fatal("null изображения потерян")
		}
		golden.AssertJSON(t, []byte(extension), dynvalue.Raw(dynvalue.Get(files[1], "custom")))
		if dynvalue.Get(files[1], "view") != "side" || dynvalue.Get(files[1], "note") != "правка" {
			t.Fatal("правка полей изображения потеряна")
		}
		if dynvalue.Get(files[2], "custom") != dynvalue.Undefined {
			t.Fatal("новый файл унаследовал расширение")
		}
		if dynvalue.Get(refs[0], "description") != "Изменено" {
			t.Fatal("правка описания потеряна")
		}
		golden.AssertJSON(t, []byte(`[]`), dynvalue.Raw(dynvalue.GetPath(document, "track", "custom")))
		if dynvalue.GetPath(document, "lyrics", "custom") != nil {
			t.Fatal("null нетронутого описателя потерян")
		}
		read := sources.ReadManifest(project)
		golden.AssertJSON(t, dynvalue.Raw(document), dynvalue.Raw(read))
		snapshot := digest(t, project)
		if _, err := ViewProject(project); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(snapshot, digest(t, project)) {
			t.Fatal("чтение изменило дерево")
		}
		// Второй проход получает сохранённые пути, как форма после ответа Save.
		for i, file := range files {
			p := dynvalue.Get(file, "path").(string)
			input.References[0].Files[i].ExistingPath = &p
			input.References[0].Files[i].SourcePath = nil
		}
		newFiles, _ := dynvalue.AsArray(dynvalue.Get(refs[1], "files"))
		newPath := dynvalue.Get(newFiles[0], "path").(string)
		input.References[1].Files = []FileInput{{ExistingPath: &newPath}}
		input.Idea = nil
	}
}
