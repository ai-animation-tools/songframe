package referenceimage

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/sourceedit"
	"songframe/internal/sources"
)

// TestFirstReferenceDescription проверяет перенос внешности до проекции, явный новый текст
// и очистку, а затем повторную запись без описания и очистку уже существующего референса.
func TestFirstReferenceDescription(t *testing.T) {
	for _, mode := range []string{"inherit", "replace", "clear"} {
		t.Run(mode, func(t *testing.T) {
			item := caseByName(t, "sources-save-cast", "unchanged")
			project := item.CopyProject(t)
			input, inputs := readInput(t, item)
			image := filepath.Join(inputs, "lamp.png")
			kinds := append([]sourceedit.Kind{}, sourceedit.DefaultKinds...)
			input.Kinds = &kinds
			ref := sourceedit.ReferenceInput{ID: "lamp", Kind: "prop", Name: "Фонарь", Files: []sourceedit.FileInput{{SourcePath: &image}}}
			want := "Свой фонарь"
			if mode != "inherit" {
				want = "Новый текст"
				if mode == "clear" {
					want = ""
				}
				ref.Description = &want
			}
			input.References = append(input.References, ref)
			before := digest(t, project)
			if got := EntityDescriptions(project)["lamp"]; got != "Свой фонарь" {
				t.Fatalf("подсказка: %q", got)
			}
			if !reflect.DeepEqual(before, digest(t, project)) {
				t.Fatal("чтение подсказки изменило проект")
			}
			check := func(want string) {
				t.Helper()
				refs, _ := dynvalue.AsArray(dynvalue.Get(sources.ReadManifest(project), "references"))
				entities, _ := dynvalue.AsArray(dynvalue.Get(cast.Read(project).Value, "entities"))
				if dynvalue.Get(findByID(refs, "lamp"), "description") != want || dynvalue.Get(findByID(entities, "lamp"), "appearance") != want {
					t.Fatalf("общее описание не совпадает с %q", want)
				}
			}
			if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
				t.Fatal(err)
			}
			check(want)
			if input.References[len(input.References)-1].Description != ref.Description {
				t.Fatal("изменён ввод вызывающего кода")
			}
			// Повторная форма больше не передаёт новый файл и описание: сохранённый общий текст остаётся.
			path := "props/lamp.png"
			last := &input.References[len(input.References)-1]
			last.Files = []sourceedit.FileInput{{ExistingPath: &path}}
			last.Description = nil
			if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
				t.Fatal(err)
			}
			check(want)
			empty := ""
			last.Description = &empty
			if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
				t.Fatal(err)
			}
			check("")
		})
	}
}

// TestDescriptionWithoutCast проверяет ту же семантику поля при сохранении исходников без кастинга.
func TestDescriptionWithoutCast(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "unchanged")
	project := item.CopyProject(t)
	if err := os.Remove(filepath.Join(project, "plan", "cast.json")); err != nil {
		t.Fatal(err)
	}
	input, _ := readInput(t, item)
	refs, _ := dynvalue.AsArray(dynvalue.Get(sources.ReadManifest(project), "references"))
	want := dynvalue.Get(refs[0], "description")
	input.References[0].Description = nil
	if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
		t.Fatal(err)
	}
	refs, _ = dynvalue.AsArray(dynvalue.Get(sources.ReadManifest(project), "references"))
	if dynvalue.Get(refs[0], "description") != want {
		t.Fatal("отсутствие ввода очистило описание без кастинга")
	}
	empty := ""
	input.References[0].Description = &empty
	if _, err := testSourceSaver(t).SaveSources(context.Background(), project, input, ""); err != nil {
		t.Fatal(err)
	}
	refs, _ = dynvalue.AsArray(dynvalue.Get(sources.ReadManifest(project), "references"))
	if dynvalue.Get(refs[0], "description") != "" {
		t.Fatal("явная очистка без кастинга не записалась")
	}
}
