package timing

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// TestDraftPreservesUnusablePrevious подставляет готовые акустические границы вместо ML.
// Обычный пересчёт отказывает до записи, полный даёт читаемый документ без битых ручных данных.
func TestDraftPreservesUnusablePrevious(t *testing.T) {
	cases := []string{`false`, `0`, `""`, `[]`, `{"lines":`, `null`, "", "\xff", `{} {}`,
		`{"lines":[],"sections":[{"name":"Особая часть","origin":"manual","start":"ошибка","end":10}]}`,
		`{"lines":[],"sections":[{"name":"Особая часть","start":0}]}`,
		`{"lines":[],"sections":[{"name":"Особая часть","start":false,"end":10}]}`,
		`{"lines":[],"sections":[{"name":7,"start":0,"end":10}]}`,
		`{"lines":[],"sections":[{"name":"Особая часть","start":0,"end":1e999}]}`,
		`{"lines":[],"sections":[{"name":"Особая часть","origin":[],"start":0,"end":10}]}`,
		`{"lines":[],"sections":[{"name":"Особая часть","start":0,"end":"ошибка"},{"name":"Часть","origin":"auto","start":5,"end":7}]}`,
	}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "Проект с разметкой")
			path := filepath.Join(root, TimingPath)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			before := digestIfExists(t, root)
			view, err := ViewProject(root)
			if err != nil || !view.Unreadable {
				t.Fatalf("повреждение не показано: %+v, %v", view, err)
			}
			// Ошибка может возникнуть и после открытия редактора, до нажатия «Сохранить».
			if _, err := SaveProject(root, decodeBinding(t, []byte(`{"lines":[]}`))); err == nil || err.Error() != TextUnreadableTiming {
				t.Fatalf("ручная запись поверх повреждённого файла: %v", err)
			}
			if digestIfExists(t, root) != before {
				t.Fatal("ручная запись изменила повреждённый файл")
			}
			recognition := Recognition{DecodedDuration: 12, Segments: []Segment{{SourceLine: 2, Start: 5, End: 7}}}
			for range 2 {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := BuildDraft("[Часть]\nСвет ложится на стекло\n", recognition, 12, ParsePrevious(data), "test-track", false); !errors.Is(err, errPrevious) {
					t.Fatalf("ожидался отказ прежней структуры: %v", err)
				}
				if digestIfExists(t, root) != before {
					t.Fatal("отказ изменил дерево проекта")
				}
			}
			draft, err := BuildDraft("[Часть]\nСвет ложится на стекло\n", recognition, 12, ParsePrevious([]byte(raw)), "test-track", true)
			if err != nil {
				t.Fatal(err)
			}
			data, err := EncodeDraft(draft)
			if err != nil {
				t.Fatal(err)
			}
			value, err := dynvalue.Parse(data)
			if err != nil || !usableTiming(value) {
				t.Fatalf("непригодный полный пересчёт: %v", err)
			}
			for _, section := range dynvalue.Get(value, "sections").(*dynvalue.Array).Items {
				if dynvalue.Get(section, "origin") != "auto" {
					t.Fatal("перенесена прежняя ручная секция")
				}
			}
			if err := projectfs.WriteFile(path, data, 0); err != nil {
				t.Fatal(err)
			}
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := BuildDraft("[Часть]\nСвет ложится на стекло\n", recognition, 12, ParsePrevious(stored), "test-track", false); err != nil {
				t.Fatal(err)
			}
		})
	}
}
