package status

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
)

// expectation — expected.json статуса: либо ProjectStatus, либо {"throws": …}.
type expectation struct {
	State  string  `json:"state"`
	Throws *string `json:"throws"`
}

// statusMessages связывает причины с сообщениями владельцев. Состав и порядок кодов задаёт эталон.
func statusMessages() map[string]string {
	ids := []string{"${ids}"}
	return map[string]string{
		"markerMissing":          markerMissing,
		"incompleteSources":      incompleteSources,
		"damagedSources":         damagedSources,
		"timingLinesMissing":     timingLinesMissing,
		"damagedCast":            damagedCast,
		"damagedScenes":          damagedScenes,
		"staleShots":             staleShots(ids),
		"derivedShotsNeedReview": derivedShotsNeedReview(ids),
		"orphanKits":             orphanKits(ids),
		"sceneComparisonFailed.stateChangesInvalid": acceptance.TextSceneComparisonFailed(scenario.TextStateChangesInvalid("${shot}").Error()),
	}
}

// TestComputeMatchesGolden сверяет весь статус и отсутствие частичного ответа при ошибке.
func TestComputeMatchesGolden(t *testing.T) {
	messages := statusMessages()
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			var want expectation
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			result, err := ComputeBase(path)
			if want.Throws != nil {
				golden.AssertTypeError(t, *want.Throws, err)
				if !reflect.DeepEqual(result, ProjectStatus{}) {
					t.Fatalf("при отказе вернулась часть статуса: %+v", result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			item.AssertView(t, messages, result, path)
		})
	}
}

// TestOpenExpectations связывает условия открытия с независимым ожиданием статуса.
// Сам вызов Open и причину отказа проверяет TestProjectServiceOpenMatchesGolden.
func TestOpenExpectations(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			var want expectation
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			var open struct {
				Error        *string `json:"error"`
				SameAsStatus *bool   `json:"sameAsStatus"`
			}
			if err := json.Unmarshal(item.Read(t, "expected-open.json"), &open); err != nil {
				t.Fatal(err)
			}
			path := item.ReadOnlyProject(t)
			marker := ReadMarker(path)
			result, err := ComputeBase(path)
			switch {
			case want.State == StateInvalid:
				if marker != nil || err != nil || result.State != StateInvalid || result.Checks.Marker || result.Path != path || result.Name != filepath.Base(path) {
					t.Fatalf("папка без маркера: %+v, %+v, %v", marker, result, err)
				}
				if open.Error == nil || *open.Error != "missingMarker" || open.SameAsStatus != nil {
					t.Fatalf("ожидался отказ из-за маркера: %+v", open)
				}
			case want.Throws != nil:
				// В образце вместо одного из планов записано число. Маркер исправен.
				golden.AssertTypeError(t, *want.Throws, err)
				if marker == nil || open.Error == nil || *open.Error != *want.Throws || open.SameAsStatus != nil {
					t.Fatalf("ошибка расчёта при открытии: %+v, %T %v", open, err, err)
				}
			default:
				if marker == nil || err != nil || !result.Checks.Marker || result.Name != marker.Name || result.State != want.State || open.Error != nil || open.SameAsStatus == nil || !*open.SameAsStatus {
					t.Fatalf("ожидалось открытие со статусом %q: %+v, %v", want.State, result, err)
				}
			}
		})
	}
}

// TestReviewProblem проверяет постобработку projects.status: без записи сценарного процесса она не
// меняет статус существующих проектов, а для отсутствующей папки добавляет ошибку с её путём.
func TestReviewProblem(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ReadOnlyProject(t)
			base, baseErr := ComputeBase(path)
			full, err := Compute(path)
			if !reflect.DeepEqual(baseErr, err) {
				t.Fatalf("ошибки различаются: %v / %v", baseErr, err)
			}
			if err != nil {
				if !reflect.DeepEqual(full, ProjectStatus{}) {
					t.Fatalf("частичный статус: %+v", full)
				}
				return
			}
			if !item.HasProject() {
				reason := dynvalue.FsError("lstat", path, os.ErrNotExist)
				base.Problems = append(base.Problems, scenarioReviewFailed(reason.Error()))
			}
			golden.AssertJSON(t, mustStatusJSON(t, base), mustStatusJSON(t, full))
		})
	}
}

// TestReviewInputsFailures — отказы сбора входов сценария, выполняемого вне try.
func TestReviewInputsFailures(t *testing.T) {
	project := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plan/project.json", `{"name":"Проверка"}`)
	if problem := reviewProblem(project); problem != "" {
		t.Fatalf("здоровый проект: %q", problem)
	}
	if err := os.MkdirAll(filepath.Join(project, "source", "track.mp3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if problem := reviewProblem(project); problem != scenarioReviewFailed("это каталог") {
		t.Fatalf("каталог на месте входа: %q", problem)
	}
	if err := os.Remove(filepath.Join(project, "source", "track.mp3")); err != nil {
		t.Fatal(err)
	}
	write("assets/shots", "файл")
	if problem := reviewProblem(project); problem != scenarioReviewFailed(shotsDirectoryRequired) {
		t.Fatalf("assets/shots — файл: %q", problem)
	}
	if err := os.Remove(filepath.Join(project, "assets", "shots")); err != nil {
		t.Fatal(err)
	}
	write("assets/shots/M01", "файл")
	if problem := reviewProblem(project); !strings.HasPrefix(problem, scenarioReviewFailed("путь «assets/shots/M01/")) {
		t.Fatalf("файл M01 в assets/shots: %q", problem)
	}
}

// TestDamagedEarlyStory проверяет границу формата при открытии проекта с диска.
// Пустые массивы до разметки допустимы только при корректном разделе story.
func TestDamagedEarlyStory(t *testing.T) {
	root := t.TempDir()
	writeStatusInput(t, root, "plan/project.json", `{"name":"Черновик","fps":25}`)
	for _, story := range []string{`{}`, `{"previousParts":null}`, `{"outline":{}}`, `{"previousParts":[],"outline":null}`} {
		writeStatusInput(t, root, "plan/scenes.json", `{"schema_version":1,"fps":25,"logline":"","sequences":[],"scenes":[],"story":`+story+`}`)
		got, err := ComputeBase(root)
		if err != nil || !strings.Contains(strings.Join(got.Problems, " "), damagedScenes) {
			t.Fatal(story, got, err)
		}
	}
}
