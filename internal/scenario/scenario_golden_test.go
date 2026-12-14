package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/texttest"
)

// viewMessages передаёт в шаблоны имена полей эталона вместо значений из проекта.
func viewMessages() map[string]string {
	const shot = "${shot}"
	return map[string]string{
		"damagedDocument":             textDamagedDocument("${label}"),
		"damagedCast":                 textDamagedCast,
		"registryRequiresScenes":      textRegistryRate("${fps}"),
		"shotCodeInvalid":             textShotCodeInvalid(shot),
		"duplicateShotCode":           textDuplicateShotCode(shot),
		"shotFramesInteger":           textShotFramesInteger(shot),
		"shotEndsBeforeStart":         textShotEndsBeforeStart(shot),
		"shotStartMismatch":           textShotStartMismatch(shot, "${start}", "${previousEnd}"),
		"shotUnknownPart":             textShotUnknownPart(shot, "${part}"),
		"shotCameraMissing":           textShotCameraMissing(shot),
		"shotActionMissing":           textShotActionMissing(shot),
		"shotUnknownReference":        textShotUnknownReference(shot, "${reference}"),
		"shotPrimaryReferenceMissing": textShotPrimaryReferenceMissing(shot),
		"derivedChainedSource":        textDerivedChainedSource(shot, "${source}"),
		"derivedUnknownSource":        textDerivedUnknownSource(shot, "${source}"),
		"derivedSelfReference":        textDerivedSelfReference(shot),
		"derivedInvalidShape":         textDerivedInvalidShape(shot),
		"registryDurationMismatch":    textRegistryDurationMismatch("${end}", "${duration}"),
		"stateCycle":                  stateCycle("${chain}").Error(),
		"stateUnknownSource":          stateUnknownSource(shot).Error(),
	}
}

// TestViewTextsMatchFrontend обнаруживает перестановку параметров внутри шаблона.
func TestViewTextsMatchFrontend(t *testing.T) {
	messages := viewMessages()
	// Повреждение кастинга в TypeScript ссылается на общий словарь.
	delete(messages, "damagedCast")
	texttest.Check(t, texttest.Read(t, "scenario.ts", "scenarioTexts.main"), messages)
}

// TestViewMatchesGolden сверяет весь ответ редактора и независимо от проблем
// содержимого проверяет структурную готовность реестра.
func TestViewMatchesGolden(t *testing.T) {
	messages := viewMessages()
	for _, item := range golden.Load(t, "scenario-view") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			view, err := ViewProject(path)
			if err != nil {
				t.Fatal(err)
			}
			item.AssertView(t, messages, view, path)
			golden.AssertValue(t, item.Read(t, "expected-status.json"), RegistryStatus(path), path)
		})
	}
}

// TestRefreshReferencesOnSave меняет только путь в копии корректного сценария.
// В отличие от пропущенного ключа, старый путь не мешает сохранить планы без правок.
func TestRefreshReferencesOnSave(t *testing.T) {
	var project string
	for _, item := range golden.Load(t, "scenario-view") {
		if item.Name == "mini" {
			project = item.CopyProject(t)
			break
		}
	}
	if project == "" {
		t.Fatal("нет входа scenario-view/mini")
	}
	const file = "plan/scenes.json"
	original := treeFiles(t, project)[file]
	stale := bytes.Replace(original, []byte("source/heroes/mira.png"), []byte("source/heroes/old.png"), 1)
	if bytes.Equal(original, stale) {
		t.Fatal("в сценарии нет исходного пути героини")
	}
	if err := os.WriteFile(filepath.Join(project, file), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	before := treeFiles(t, project)
	view, err := ViewProject(project)
	if err != nil || !view.ReferencesStale || view.Problems == nil || len(view.Problems) != 0 {
		t.Fatalf("ожидалось только расхождение карты: %v, %q, %v", view.ReferencesStale, view.Problems, err)
	}
	input, err := dynvalue.Parse(view.Scenes)
	if err != nil {
		t.Fatal(err)
	}
	if problems, err := ValidateProjectScenes(project, input); err != nil || len(problems) != 0 {
		t.Fatalf("проверка блокирует сохранение: %q, %v", problems, err)
	}
	assertFiles(t, nil, changes(before, treeFiles(t, project)))

	// После отказа записи тот же черновик должен оставаться пригодным для повтора.
	originalWrite := writeFile
	t.Cleanup(func() { writeFile = originalWrite })
	writeFile = func(string, []byte) error { return os.ErrPermission }
	if _, err := SaveScenes(project, input); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("ожидался отказ записи, получено %v", err)
	}
	assertFiles(t, nil, changes(before, treeFiles(t, project)))
	writeFile = originalWrite
	saved, err := SaveScenes(project, input)
	if err != nil {
		t.Fatal(err)
	}
	after := treeFiles(t, project)
	assertFiles(t, map[string]string{file: "changed"}, changes(before, after))
	golden.AssertJSON(t, original, dynvalue.Raw(saved))
	golden.AssertJSON(t, original, after[file])
	fresh, err := ViewProject(project)
	if err != nil || fresh.ReferencesStale || len(fresh.Problems) != 0 {
		t.Fatalf("после записи карта должна совпадать: %v, %q, %v", fresh.ReferencesStale, fresh.Problems, err)
	}
	assertFiles(t, nil, changes(after, treeFiles(t, project)))
}

// TestBriefMatchesGolden сверяет buildBrief для всех пар план/фаза эталонов scenario-brief.
func TestBriefMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "scenario-brief") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ProjectPath()
			var spec struct {
				Briefs [][2]string `json:"briefs"`
			}
			if err := json.Unmarshal(item.Read(t, "case.json"), &spec); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(item.Dir, "scenes-input.json"))
			if err != nil {
				raw = item.Read(t, "project/plan/scenes.json")
			}
			data, err := dynvalue.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			pairs := spec.Briefs
			if pairs == nil {
				scenes, _ := dynvalue.AsArray(dynvalue.Get(data, "scenes"))
				for _, scene := range scenes {
					id := dynvalue.ToString(dynvalue.Get(scene, "id"))
					pairs = append(pairs, [2]string{id, "before"}, [2]string{id, "after"})
				}
			}
			type entry struct {
				Shot   string  `json:"shot"`
				Phase  string  `json:"phase"`
				Result *Brief  `json:"result,omitempty"`
				Error  *string `json:"error,omitempty"`
			}
			got := []entry{}
			for _, pair := range pairs {
				brief, err := BuildBrief(dynvalue.DeepClone(data), readCastValue(path), pair[0], pair[1])
				if err != nil {
					message := err.Error()
					got = append(got, entry{Shot: pair[0], Phase: pair[1], Error: &message})
				} else {
					got = append(got, entry{Shot: pair[0], Phase: pair[1], Result: &brief})
				}
			}
			golden.AssertValue(t, item.Expected(t), got, path)
		})
	}
}

// writeExpectation — expected.json записывающих доменов (см. README эталонов).
type writeExpectation struct {
	Error  *string           `json:"error"`
	Result json.RawMessage   `json:"result"`
	Files  map[string]string `json:"files"`
	Resave *struct {
		Error      *string           `json:"error"`
		SameResult bool              `json:"sameResult"`
		Files      map[string]string `json:"files"`
	} `json:"resave"`
}

// partsExpectation — expected.json scenario-parts: общий формат записи и strictError — текст
// отказа строгой проверки для случаев, которые сохраняются черновиком (см. README эталонов).
type partsExpectation struct {
	writeExpectation
	StrictError *string `json:"strictError"`
}

// TestSavePartsMatchesGolden сверяет сохранение сценария из одних частей (SaveScenes): ошибка,
// результат, байты файла и повтор, а также проблемы ValidateProjectScenes того же входа.
// Содержательные проблемы частей черновик не отклоняют; у таких случаев проблемы через пробел
// равны тексту строгого отказа (strictError), у верных частей — пусты, у неверной структуры —
// один текст отказа.
func TestSavePartsMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "scenario-parts") {
		t.Run(item.Name, func(t *testing.T) {
			project := item.CopyProject(t)
			input, err := dynvalue.Parse(item.Read(t, "scenes-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want partsExpectation
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			before := treeFiles(t, project)
			problems, err := ValidateProjectScenes(project, dynvalue.DeepClone(input))
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case want.Error != nil:
				if len(problems) != 1 || problems[0] != *want.Error {
					t.Fatalf("проблемы неверной структуры: %q", problems)
				}
			case want.StrictError != nil:
				if got := strings.Join(problems, " "); got != *want.StrictError {
					t.Fatalf("проблемы черновика\n  получено: %s\n  эталон:   %s", got, *want.StrictError)
				}
			case len(problems) != 0:
				t.Fatalf("эталон принял части, Go нашёл проблемы: %q", problems)
			}
			if diff := changes(before, treeFiles(t, project)); len(diff) > 0 {
				t.Fatalf("проверка черновика изменила файлы: %v", diff)
			}
			result, err := SaveScenes(project, input)
			after := treeFiles(t, project)
			AssertWrite(t, item.Dir, want.Error, want.Result, want.Files, err, result, before, after)
			if want.Resave != nil {
				again, err := SaveScenes(project, dynvalue.DeepClone(result))
				if err != nil || (dynvalue.Stringify(again) == dynvalue.Stringify(result)) != want.Resave.SameResult {
					t.Fatalf("повторное сохранение: %v", err)
				}
				assertFiles(t, want.Resave.Files, changes(after, treeFiles(t, project)))
			}
		})
	}
}

// TestNormalizeTreatmentRejectsProblems — строгая нормализация частей (ответ агента первого
// прохода) отклоняет части с содержательными проблемами текстом strictError эталона.
func TestNormalizeTreatmentRejectsProblems(t *testing.T) {
	for _, item := range golden.Load(t, "scenario-parts") {
		t.Run(item.Name, func(t *testing.T) {
			var want partsExpectation
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			input, err := dynvalue.Parse(item.Read(t, "scenes-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = NormalizeTreatment(TreatmentOf(input), ProjectDuration(item.ProjectPath()), ExpectedFPS(item.ProjectPath(), input))
			expected := want.Error
			if expected == nil {
				expected = want.StrictError
			}
			switch {
			case expected == nil && err != nil:
				t.Fatalf("эталон принял, Go: %v", err)
			case expected != nil && (err == nil || err.Error() != *expected):
				t.Fatalf("ошибка\n  получено: %v\n  эталон:   %s", err, *expected)
			}
		})
	}
}

// AssertWrite — общая сверка записывающего вызова с эталоном: текст ошибки, результат, состав и
// байты изменённых файлов (files/<путь> каталога случая).
func AssertWrite(t *testing.T, dir string, wantError *string, wantResult json.RawMessage, wantFiles map[string]string, err error, result any, before, after map[string][]byte) {
	t.Helper()
	switch {
	case wantError != nil && err == nil:
		t.Fatalf("эталон отказал %q, Go сохранил", *wantError)
	case wantError == nil && err != nil:
		t.Fatalf("эталон сохранил, Go: %v", err)
	case wantError != nil && err.Error() != *wantError:
		t.Fatalf("ошибка\n  получено: %s\n  эталон:   %s", err, *wantError)
	}
	if wantError == nil {
		golden.AssertJSON(t, wantResult, []byte(dynvalue.Stringify(result)))
	}
	got := changes(before, after)
	assertFiles(t, wantFiles, got)
	for path, state := range got {
		if state == "removed" {
			continue
		}
		expected, readErr := os.ReadFile(filepath.Join(dir, "files", filepath.FromSlash(path)))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !bytes.Equal(expected, after[path]) {
			t.Fatalf("%s: байты отличаются\n  получено: %q\n  эталон:   %q", path, after[path], expected)
		}
	}
}

func assertFiles(t *testing.T, want, got map[string]string) {
	t.Helper()
	if want == nil {
		want = map[string]string{}
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if !bytes.Equal(wantJSON, gotJSON) {
		t.Fatalf("изменённые файлы\n  получено: %s\n  эталон:   %s", gotJSON, wantJSON)
	}
}

func treeFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	if _, err := os.Stat(root); err != nil {
		return result
	}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(root, path)
		result[filepath.ToSlash(rel)] = data
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func changes(before, after map[string][]byte) map[string]string {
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
