package status

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// expectation — expected.json статуса: либо ProjectStatus, либо {"throws": …}.
type expectation struct {
	State  string  `json:"state"`
	Throws *string `json:"throws"`
}

// TestComputeMatchesGolden сверяет ComputeBase с каждым эталоном testdata/golden/status и проверяет, что
// вычисление ничего не пишет во входной проект.
func TestComputeMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ProjectPath()
			before := digestIfExists(t, path)
			result, err := ComputeBase(path)
			var want expectation
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			if want.Throws != nil {
				if err == nil {
					t.Fatalf("эталон бросает %q, Go вернул %+v", *want.Throws, result)
				}
			} else {
				if err != nil {
					t.Fatalf("ошибка: %v", err)
				}
				golden.AssertValue(t, item.Expected(t), result, path)
			}
			if after := digestIfExists(t, path); after != before {
				t.Fatal("вычисление статуса изменило файлы проекта")
			}
		})
	}
}

// TestOpenExpectations связывает условия открытия с независимым ожиданием статуса.
// Сам вызов Open и точный текст отказа проверяет TestProjectServiceOpenMatchesGolden.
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
			path := item.CopyProject(t)
			root := filepath.Dir(path)
			before := digestIfExists(t, root)
			marker := ReadMarker(path)
			result, err := ComputeBase(path)
			if digestIfExists(t, root) != before {
				t.Fatal("чтение маркера или статуса изменило проект")
			}
			switch {
			case want.State == StateInvalid:
				if marker != nil || err != nil || result.State != StateInvalid || result.Checks.Marker || result.Path != path || result.Name != filepath.Base(path) {
					t.Fatalf("папка без маркера: %+v, %+v, %v", marker, result, err)
				}
				if open.Error == nil || strings.Count(*open.Error, golden.ProjectMarker) != 1 || open.SameAsStatus != nil {
					t.Fatalf("ожидался отказ с путём проекта: %+v", open)
				}
			case want.Throws != nil:
				// В образце вместо одного из планов записано число. Маркер исправен.
				var invalidID *dynvalue.TypeError
				if marker == nil || !errors.As(err, &invalidID) || open.Error == nil || *open.Error != *want.Throws || open.SameAsStatus != nil {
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
// меняет статус существующих проектов, а несуществующий путь даёт файловую ошибку «нет такого
// файла или каталога».
func TestReviewProblem(t *testing.T) {
	for _, item := range golden.Load(t, "status") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.ProjectPath()
			base, baseErr := ComputeBase(path)
			full, err := Compute(path)
			if (baseErr == nil) != (err == nil) {
				t.Fatalf("ошибки различаются: %v / %v", baseErr, err)
			}
			if err != nil {
				return
			}
			if !item.HasProject() {
				want := scenarioReviewFailed("нет такого файла или каталога: '" + path + "'")
				if len(full.Problems) != 2 || full.Problems[1] != want {
					t.Fatalf("проблема несуществующего пути: %+v", full.Problems)
				}
				return
			}
			left, _ := json.Marshal(base)
			right, _ := json.Marshal(full)
			if string(left) != string(right) {
				t.Fatalf("reviewProblem изменил статус:\n%s\n%s", left, right)
			}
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

// digestIfExists — дайджест дерева входа или пустая строка для несуществующего пути.
func digestIfExists(t *testing.T, path string) string {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	digest, err := golden.TreeDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}
