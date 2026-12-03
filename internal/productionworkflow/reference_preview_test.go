package productionworkflow

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
)

// TestReferencePreviews — миниатюра референса: файл проекта, кадр в пакете, JPEG из вложений и
// «нигде нет»; хранимое предложение не меняется.
func TestReferencePreviews(t *testing.T) {
	project := t.TempDir()
	local := t.TempDir()
	workflow := &Workflow{options: Options{LocalDir: local}}
	write := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	place := write(filepath.Join(project, "assets", "locations", "place.png"))
	inPackage := write(filepath.Join(project, "plan", "batches", "M02-attempt-01", "continuity", "M01-last.png"))
	attachment := write(filepath.Join(workflow.attachmentsPath(project, "M02"), "M00-last.jpg"))
	const text = `{"id":"p","after":{"stage":"description","references":[` +
		`{"id":"R01","role":"start","path":"plan/batches/M02-attempt-01/continuity/M00-last.png"},` +
		`{"id":"R02","role":"place","entity":"garden","path":"assets/locations/place.png"},` +
		`{"id":"R03","role":"place","path":"plan/batches/M02-attempt-01/continuity/M01-last.png"},` +
		`{"id":"R04","role":"entity","entity":"hero","path":"assets/heroes/missing.png"},` +
		`{"id":"R05","role":"place","path":"plan/batches/M02-attempt-01/continuity/M05-first.png"}]}}`
	value, err := dynvalue.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	proposal := value.(*dynvalue.Object)
	preview := workflow.withReferencePreviews(project, "M02", proposal)
	items, _ := dynvalue.AsArray(dynvalue.GetPath(preview, "after", "references"))
	want := []string{attachment, place, inPackage, "", ""}
	for index, item := range items {
		if got := dynvalue.Get(item, "preview"); got != want[index] {
			t.Errorf("R%02d: preview %q, нужен %q", index+1, got, want[index])
		}
	}
	original, _ := dynvalue.Parse([]byte(text))
	if dynvalue.Stringify(proposal) != dynvalue.Stringify(original) {
		t.Error("хранимое предложение изменено")
	}
	if got := workflow.withReferencePreviews(project, "M02", dynvalue.NewObject()); got == nil {
		t.Error("предложение без референсов должно вернуться как есть")
	}
}
