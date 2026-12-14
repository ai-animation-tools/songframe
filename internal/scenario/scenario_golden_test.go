package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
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
		"shotCameraMissing":           TextShotCameraMissing(shot),
		"shotActionMissing":           textShotActionMissing(shot),
		"shotUnknownReference":        TextShotUnknownReference(shot, "${reference}"),
		"shotPrimaryReferenceMissing": TextShotPrimaryReferenceMissing(shot),
		"derivedChainedSource":        textDerivedChainedSource(shot, "${source}"),
		"derivedUnknownSource":        textDerivedUnknownSource(shot, "${source}"),
		"derivedSelfReference":        TextDerivedSelfReference(shot),
		"derivedInvalidShape":         textDerivedInvalidShape(shot),
		"registryDurationMismatch":    textRegistryDurationMismatch("${end}", "${duration}"),
		"statePropertyInvalid":        StatePropertyInvalid(shot, "${entity}", "${property}").Error(),
		"briefShotMissing":            textBriefShotMissing(shot),
		"stateCycle":                  stateCycle("${chain}").Error(),
		"stateUnknownSource":          stateUnknownSource(shot).Error(),
	}
}

// TestViewTextsMatchFrontend обнаруживает перестановку параметров внутри шаблона.
func TestViewTextsMatchFrontend(t *testing.T) {
	messages := viewMessages()
	maps.Copy(messages, partMessages())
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
	original := golden.TreeFiles(t, project)[file]
	stale := bytes.Replace(original, []byte("source/heroes/mira.png"), []byte("source/heroes/old.png"), 1)
	if bytes.Equal(original, stale) {
		t.Fatal("в сценарии нет исходного пути героини")
	}
	if err := os.WriteFile(filepath.Join(project, file), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	before := golden.TreeFiles(t, project)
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
	golden.AssertFiles(t, nil, golden.Changes(before, golden.TreeFiles(t, project)))

	// После отказа записи тот же черновик должен оставаться пригодным для повтора.
	originalWrite := writeFile
	t.Cleanup(func() { writeFile = originalWrite })
	writeFile = func(string, []byte) error { return os.ErrPermission }
	if _, err := SaveScenes(project, input); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("ожидался отказ записи, получено %v", err)
	}
	golden.AssertFiles(t, nil, golden.Changes(before, golden.TreeFiles(t, project)))
	writeFile = originalWrite
	saved, err := SaveScenes(project, input)
	if err != nil {
		t.Fatal(err)
	}
	after := golden.TreeFiles(t, project)
	golden.AssertFiles(t, map[string]string{file: "changed"}, golden.Changes(before, after))
	golden.AssertJSON(t, original, dynvalue.Raw(saved))
	golden.AssertJSON(t, original, after[file])
	fresh, err := ViewProject(project)
	if err != nil || fresh.ReferencesStale || len(fresh.Problems) != 0 {
		t.Fatalf("после записи карта должна совпадать: %v, %q, %v", fresh.ReferencesStale, fresh.Problems, err)
	}
	golden.AssertFiles(t, nil, golden.Changes(after, golden.TreeFiles(t, project)))
}

// TestBriefMatchesGolden сверяет ProjectBrief для всех пар план/фаза эталонов scenario-brief.
func TestBriefMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "scenario-brief") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			var spec struct {
				Briefs [][2]string `json:"briefs"`
			}
			if err := json.Unmarshal(item.Read(t, "case.json"), &spec); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(item.Dir, "scenes-input.json"))
			if errors.Is(err, os.ErrNotExist) {
				raw = item.Read(t, "project/plan/scenes.json")
			} else if err != nil {
				t.Fatal(err)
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
				brief, err := ProjectBrief(path, dynvalue.DeepClone(data), pair[0], pair[1])
				if err != nil {
					if !reflect.DeepEqual(brief, Brief{}) {
						t.Fatalf("при отказе для %s/%s вернулась часть описания", pair[0], pair[1])
					}
					message := err.Error()
					got = append(got, entry{Shot: pair[0], Phase: pair[1], Error: &message})
				} else {
					got = append(got, entry{Shot: pair[0], Phase: pair[1], Result: &brief})
				}
			}
			want := golden.ExpandMessages(t, item.Expected(t), "", "error", viewMessages())
			golden.AssertValue(t, want, got, path)
		})
	}
}

// partMessages связывает проблемы черновика и строгой проверки с одними шаблонами.
func partMessages() map[string]string {
	return map[string]string{
		"treatmentInvalidDocument":  textPartsInvalidDoc,
		"treatmentInvalidPart":      textPartsInvalidPart,
		"treatmentRequiresParts":    textPartsRequired,
		"partCodeLatin":             textPartCodeLatin("${title}"),
		"duplicatePartCode":         textDuplicatePartCode("${id}"),
		"partTitleMissing":          textPartTitleMissing("${id}"),
		"partStartMismatch":         textPartStartMismatch("${id}", "${start}", "${previousEnd}"),
		"partEndsBeforeStart":       textPartEndsBeforeStart("${id}"),
		"treatmentDurationMismatch": textPartsDurationMismatch("${end}", "${duration}"),
	}
}

// partsInput отличает нарушение структуры от замечаний, допустимых только для черновика.
func partsInput(t *testing.T, item golden.Case) (any, golden.WriteExpectation, golden.Problems) {
	t.Helper()
	input, err := dynvalue.Parse(item.Read(t, "scenes-input.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		golden.WriteExpectation
		StrictError golden.Problems `json:"strictError"`
	}
	if err := json.Unmarshal(item.Expected(t), &want); err != nil {
		t.Fatal(err)
	}
	problems := want.Error
	if problems == nil {
		problems = want.StrictError
	}
	if problems == nil {
		problems = golden.Problems{}
	}
	return input, want.WriteExpectation, problems
}

// TestSavePartsMatchesGolden сверяет список замечаний и отдельно решение о записи черновика.
func TestSavePartsMatchesGolden(t *testing.T) {
	messages := partMessages()
	for _, item := range golden.Load(t, "scenario-parts") {
		t.Run(item.Name, func(t *testing.T) {
			input, want, issues := partsInput(t, item)
			t.Run("validate", func(t *testing.T) {
				project := item.ReadOnlyProject(t)
				problems, err := ValidateProjectScenes(project, dynvalue.DeepClone(input))
				if err != nil {
					t.Fatal(err)
				}
				issues.Assert(t, messages, problems, project)
			})
			project := item.CopyProject(t)
			item.AssertWrite(t, project, want, messages, input, func(value any) (*dynvalue.Object, error) { return SaveScenes(project, value) })
		})
	}
}

// TestNormalizeTreatmentRejectsProblems отклоняет ответ агента с проблемными частями.
func TestNormalizeTreatmentRejectsProblems(t *testing.T) {
	for _, item := range golden.Load(t, "scenario-parts") {
		t.Run(item.Name, func(t *testing.T) {
			input, _, issues := partsInput(t, item)
			path := item.ReadOnlyProject(t)
			result, err := NormalizeTreatment(TreatmentOf(input), ProjectDuration(path), ExpectedFPS(path, input))
			if len(issues) != 0 {
				issues.AssertError(t, partMessages(), err)
				if result != nil {
					t.Fatal("при строгом отказе вернулись части")
				}
			} else if err != nil || result == nil {
				t.Fatalf("ожидались готовые части, получено %v, %v", result, err)
			}
		})
	}
}
