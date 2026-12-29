package referenceimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/golden"
	"songframe/internal/scenarioapply"
	"songframe/internal/sourceedit"
	"songframe/internal/texttest"
)

// readInput разбирает input.json случая, подставляя папку входных файлов вместо <inputs>.
func readInput(t *testing.T, item golden.Case) (sourceedit.Input, string) {
	t.Helper()
	inputs := filepath.Join(item.Dir, "inputs")
	quoted, _ := json.Marshal(inputs)
	text := strings.ReplaceAll(string(item.Read(t, "input.json")), "<inputs>", strings.Trim(string(quoted), `"`))
	var input sourceedit.Input
	if err := json.Unmarshal([]byte(text), &input); err != nil {
		t.Fatal(err)
	}
	return input, inputs
}

// digest — sha256 файлов дерева (пути через «/»).
func digest(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(path)
		sum := sha256.Sum256(data)
		rel, _ := filepath.Rel(root, path)
		result[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return result
}

// dirs — каталоги дерева (через «/»), включая пустые.
func dirs(root string) []string {
	result := []string{}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() && path != root {
			rel, _ := filepath.Rel(root, path)
			result = append(result, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(result)
	return result
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var updatedAt = regexp.MustCompile(`"updated_at": ?"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z"`)

// TestSourceSaveTextsMatchFrontend сверяет подстановки имени и пути независимо от проверки
// записи. Одинаковая перестановка в функции сообщения и ожидании иначе была бы незаметна.
func TestSourceSaveTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "cast.ts", "castTexts.main"), map[string]string{
		"structureRequired": cast.TextStructureRequired,
		"imageMissing":      cast.TextImageMissing("${name}", "${image}"),
	})
	texttest.Check(t, texttest.Read(t, "reference-images.ts", "referenceImageTexts"), map[string]string{
		"castInvalid": textCastInvalid,
		"imageInUse":  textImageInUse,
	})
}

// assertCase сверяет результат SaveSources со случаем sources-save-cast: текст ошибки, неизменность
// дерева при отказе до публикации, опись (байты и результат), дерево source/ и точные байты кастинга.
func assertCase(t *testing.T, item golden.Case) {
	t.Helper()
	project := item.CopyProject(t)
	input, _ := readInput(t, item)
	castPath := filepath.Join(project, "plan", "cast.json")
	castBefore, castErr := os.ReadFile(castPath)
	saver := testSourceSaver(t)
	var expected struct {
		Error         golden.Problems `json:"error"`
		Result        json.RawMessage `json:"result"`
		TreeUnchanged bool            `json:"treeUnchanged"`
		CastUnchanged bool            `json:"castUnchanged"`
	}
	if err := json.Unmarshal(item.Expected(t), &expected); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(project, "source")
	if expected.Error != nil {
		if !expected.TreeUnchanged {
			t.Fatal("для отказа до публикации требуется неизменное дерево")
		}
		var err error
		if item.Name == "rollback" {
			// Отсутствие файла сущности обнаруживается при записи кастинга в копию.
			// Рабочее дерево и журнал должны остаться нетронутыми.
			before, folders := digest(t, project), dirs(project)
			var result json.RawMessage
			result, err = saver.SaveSources(context.Background(), project, input, "")
			if result != nil || saver.Journal.Pending(project) {
				t.Fatal("после отказа остались результат или незавершённая публикация")
			}
			if !reflect.DeepEqual(before, digest(t, project)) || !reflect.DeepEqual(folders, dirs(project)) {
				t.Fatal("дерево проекта изменилось при отказе")
			}
		} else {
			err = refusedSourceSave(t, saver, project, input, nil)
		}
		expected.Error.AssertError(t, map[string]string{
			"castInvalid":        textCastInvalid,
			"structureRequired":  cast.TextStructureRequired,
			"imageInUse":         textImageInUse,
			"trackFormatInvalid": sourceedit.TextTrackFormatInvalid,
			"imageMissing":       cast.TextImageMissing("${name}", "${image}"),
		}, err)
	} else {
		result, err := saver.SaveSources(context.Background(), project, input, "")
		if err != nil {
			t.Fatal(err)
		}
		manifest, _ := os.ReadFile(filepath.Join(source, "manifest.json"))
		text := updatedAt.ReplaceAllString(string(manifest), `"updated_at": "<updated_at>"`)
		if want := string(item.Read(t, "expected-manifest.json")); text != want {
			t.Fatalf("source/manifest.json:\n%s\nожидалось:\n%s", text, want)
		}
		got := updatedAt.ReplaceAllString(string(result), `"updated_at":"<updated_at>"`)
		golden.AssertJSON(t, expected.Result, []byte(got))
	}
	castAfter, castAfterErr := os.ReadFile(castPath)
	if unchanged := (castErr == nil) == (castAfterErr == nil) && string(castBefore) == string(castAfter); unchanged != expected.CastUnchanged {
		t.Fatalf("неизменность plan/cast.json: %v, ожидалась %v", unchanged, expected.CastUnchanged)
	}
	if want, err := os.ReadFile(filepath.Join(item.Dir, "expected-cast.json")); err == nil {
		if string(castAfter) != string(want) {
			t.Fatalf("plan/cast.json:\n%s\nожидалось:\n%s", castAfter, want)
		}
	} else if castAfterErr == nil {
		t.Fatal("plan/cast.json есть, хотя эталон его не содержит")
	}
	var tree struct {
		Dirs  []string          `json:"dirs"`
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(item.Read(t, "expected-source.json"), &tree); err != nil {
		t.Fatal(err)
	}
	files := digest(t, source)
	if expected.Error == nil {
		delete(files, "manifest.json")
	}
	golden.AssertValue(t, mustJSON(t, tree.Files), files, "")
	golden.AssertValue(t, mustJSON(t, tree.Dirs), dirs(source), "")
}

// TestSaveSourcesGolden — SaveSources на эталонах обоих доменов: без
// кастинга (sources-save) и с ним (sources-save-cast: новые виды и отказы до публикации).
func TestSaveSourcesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "sources-save-cast") {
		t.Run(item.Name, func(t *testing.T) { assertCase(t, item) })
	}
	// Без кастинга причины проверяет TestSaveGolden в sourceedit. Здесь проверяем передачу
	// полного списка через SaveSources и сохранность живого проекта при отказе.
	for _, item := range golden.Load(t, "sources-save") {
		t.Run("no-cast/"+item.Name, func(t *testing.T) {
			project := item.CopyProject(t)
			input, _ := readInput(t, item)
			var expected struct {
				Error golden.Problems `json:"error"`
			}
			if err := json.Unmarshal(item.Expected(t), &expected); err != nil {
				t.Fatal(err)
			}
			saver := testSourceSaver(t)
			if expected.Error != nil {
				problems, err := sourceedit.Validate(project, input)
				if err != nil || len(problems) != len(expected.Error) {
					t.Fatalf("проблемы исходников: %v, %v", problems, err)
				}
				err = refusedSourceSave(t, saver, project, input, nil)
				if err.Error() != strings.Join(problems, " ") {
					t.Fatalf("отказ не передан целиком: %v, проблемы %v", err, problems)
				}
			} else if _, err := saver.SaveSources(context.Background(), project, input, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(project, "plan", "cast.json")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("сохранение без кастинга создало plan/cast.json")
			}
		})
	}
}

// TestRollbackWithCopies проверяет отказ и успех при подготовке копий без жёстких ссылок.
func TestRollbackWithCopies(t *testing.T) {
	link = func(string, string) error { return errors.New("ссылки недоступны") }
	t.Cleanup(func() { link = os.Link })
	for _, item := range golden.Load(t, "sources-save-cast") {
		if item.Name == "rollback" || item.Name == "new-images" {
			t.Run(item.Name, func(t *testing.T) { assertCase(t, item) })
		}
	}
}

// TestSnapshotRemoved — после успеха и отказа временная копия удалена.
func TestSnapshotRemoved(t *testing.T) {
	type run struct {
		name    string
		project string
		input   sourceedit.Input
	}
	var runs []run
	for _, item := range golden.Load(t, "sources-save-cast") {
		if item.Name == "rollback" || item.Name == "new-images" {
			input, _ := readInput(t, item)
			runs = append(runs, run{item.Name, item.CopyProject(t), input})
		}
	}
	// Временная папка подменяется после копий проектов: в ней должна появляться только рабочая копия.
	saver := testSourceSaver(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	for _, item := range runs {
		_, _ = saver.SaveSources(context.Background(), item.project, item.input, "")
		if entries, _ := os.ReadDir(temp); len(entries) > 0 {
			t.Fatalf("%s: осталась временная копия %s", item.name, entries[0].Name())
		}
	}
	if len(runs) != 2 {
		t.Fatalf("случаев %d", len(runs))
	}
}

// TestSourcePreparationFailurePreservesLiveTree проверяет отказ синхронизации кастинга:
// он происходит на копии, поэтому рабочему дереву не нужен откат из временного резерва.
func TestSourcePreparationFailurePreservesLiveTree(t *testing.T) {
	item := caseByName(t, "sources-save-cast", "new-images")
	project := item.CopyProject(t)
	input, _ := readInput(t, item)
	before := digest(t, project)
	saver := testSourceSaver(t)
	saveCast = func(string, any) error { return errors.New("сбой записи кастинга") }
	t.Cleanup(func() { saveCast = saveCastDefault })
	if _, err := saver.SaveSources(context.Background(), project, input, ""); err == nil {
		t.Fatal("ожидался отказ")
	}
	golden.AssertValue(t, mustJSON(t, before), digest(t, project), "")
	// После восстановления доступа автор повторяет сохранение той же формы.
	saveCast = saveCastDefault
	if _, err := saver.SaveSources(t.Context(), project, input, ""); err != nil || saver.Journal.Pending(project) {
		t.Fatal("повтор сохранения", err)
	}
}

// testSourceSaver изолирует постоянный журнал от временной папки подготовки.
func testSourceSaver(t *testing.T) SourceSaver {
	t.Helper()
	return SourceSaver{Journal: scenarioapply.NewStore(t.TempDir())}
}

// saveCastDefault — исходная запись кастинга для восстановления точки подмены после теста.
var saveCastDefault = saveCast
