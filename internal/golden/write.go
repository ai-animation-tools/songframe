package golden

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
)

// WriteExpectation описывает сохранение кастинга или сценария и повтор на возвращённом документе.
// Files перечисляет только отличия от снимка перед соответствующим вызовом.
type WriteExpectation struct {
	Error  Problems          `json:"error"`
	Result json.RawMessage   `json:"result"`
	Files  map[string]string `json:"files"`
	Resave *struct {
		Error      Problems          `json:"error"`
		SameResult bool              `json:"sameResult"`
		Files      map[string]string `json:"files"`
	} `json:"resave"`
}

// WriteExpectation читает ожидания до вызова, чтобы различать отказ записи и замечания к черновику.
func (c Case) WriteExpectation(t testing.TB) WriteExpectation {
	t.Helper()
	var want WriteExpectation
	if err := json.Unmarshal(c.Expected(t), &want); err != nil {
		t.Fatal(err)
	}
	return want
}

// AssertWrite сверяет решение, весь документ, состав изменений и точные байты файлов.
// При отказе даже замена исходника теми же байтами недопустима. При успешном повторе
// проверяем изменения содержимого, поскольку программа может заново записать тот же документ.
func (c Case) AssertWrite(t testing.TB, project string, want WriteExpectation, messages map[string]string, input any, save func(any) (*dynvalue.Object, error)) {
	t.Helper()
	run := func(data any, refusal Problems, files map[string]string) *dynvalue.Object {
		t.Helper()
		before := TreeFiles(t, project)
		if refusal != nil {
			ExpectUnchanged(t, project)
		}
		result, err := save(data)
		if refusal != nil {
			refusal.AssertError(t, messages, err)
			if result != nil {
				t.Fatal("при отказе вернулся документ")
			}
		} else if err != nil || result == nil {
			t.Fatalf("ожидался сохранённый документ, ошибка: %v", err)
		}
		after := TreeFiles(t, project)
		diff := Changes(before, after)
		AssertFiles(t, files, diff)
		for path, state := range diff {
			if state != "removed" && !bytes.Equal(c.Read(t, "files/"+path), after[path]) {
				t.Fatalf("%s: байты отличаются от эталона", path)
			}
		}
		return result
	}
	result := run(input, want.Error, want.Files)
	if result == nil {
		AssertJSON(t, want.Result, []byte("null"))
		if want.Resave != nil {
			t.Fatal("после отказа нет документа для повтора")
		}
		return
	}
	AssertJSON(t, want.Result, []byte(dynvalue.Stringify(result)))
	if repeat := want.Resave; repeat != nil {
		again := run(dynvalue.DeepClone(result), repeat.Error, repeat.Files)
		if again != nil && (dynvalue.Stringify(again) == dynvalue.Stringify(result)) != repeat.SameResult {
			t.Fatalf("совпадение результата при повторе: ожидалось %v", repeat.SameResult)
		}
	}
}

// AssertFiles проверяет всю карту изменений, включая незапланированные записи и удаления.
func AssertFiles(t testing.TB, want, got map[string]string) {
	t.Helper()
	if !maps.Equal(want, got) {
		t.Fatalf("изменённые файлы: получено %v, ожидалось %v", got, want)
	}
}

// TreeFiles — содержимое дерева по относительному пути через «/».
func TreeFiles(t testing.TB, root string) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// Changes — created/changed/removed по пути, в формате изменений дерева эталона.
func Changes(before, after map[string][]byte) map[string]string {
	result := map[string]string{}
	for path, data := range after {
		previous, ok := before[path]
		switch {
		case !ok:
			result[path] = "created"
		case !bytes.Equal(previous, data):
			result[path] = "changed"
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			result[path] = "removed"
		}
	}
	return result
}

// TreeEntry различает байты файла, пустую папку и ссылку с её исходной целью.
type TreeEntry struct {
	Type    fs.FileMode
	Content string
}

// BundleTree фиксирует рабочую папку экспорта вместе с соседними файлами.
// Ссылки не разыменовываем: при отказе важна сохранность и самой ссылки, и её цели.
func BundleTree(t testing.TB, root string) map[string]TreeEntry {
	t.Helper()
	tree := map[string]TreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		switch {
		case entry.IsDir():
			tree[relative] = TreeEntry{Type: os.ModeDir}
		case entry.Type()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			tree[relative] = TreeEntry{Type: os.ModeSymlink, Content: target}
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			tree[relative] = TreeEntry{Content: string(data)}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}
