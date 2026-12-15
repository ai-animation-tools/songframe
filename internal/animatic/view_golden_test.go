package animatic

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/jobs"
)

// viewStep — шаг сценария эталона animatic-view: запись/удаление файла, fixture или вызов
// view / build с ожидаемым исходом.
type viewStep struct {
	Op       string          `json:"op"`
	Path     string          `json:"path"`
	Text     string          `json:"text"`
	PlanOnly bool            `json:"planOnly"`
	Result   json.RawMessage `json:"result"`
	Error    string          `json:"error"`
	Start    json.RawMessage `json:"start"`
}

type viewScenario struct {
	Name  string     `json:"name"`
	Base  *string    `json:"base"`
	Steps []viewStep `json:"steps"`
}

// viewCases — cases.json домена: общий вход проверок свежести и сценарии.
type viewCases struct {
	Fixture   []viewStep     `json:"fixture"`
	Scenarios []viewScenario `json:"scenarios"`
}

// decodeJSON сохраняет числа без округления и отличает null от пустого массива.
func decodeJSON(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("JSON %s: %v", data, err)
	}
	return value
}

// Порядок и параметры проблем задаёт эталон, формулировки — владельцы диагностики.
var viewMessages = map[string]string{
	"scenarioRequired":       scenarioRequired,
	"registryChanged":        registryChanged,
	"manifestCorrupt":        manifestCorrupt,
	"videoMissing":           videoMissing("${filename}"),
	"videoUnnamed":           videoMissing(nil),
	"projectInputsMissing":   animaticfresh.TextProjectInputsMissing,
	"projectInputsChanged":   animaticfresh.TextProjectInputsChanged,
	"inputHashMissing":       animaticfresh.TextInputHashMissing("${name}"),
	"inputChanged":           animaticfresh.TextInputChanged("${name}"),
	"shotInputMissing":       animaticfresh.TextShotInputMissing("${shot}"),
	"acceptedEditChanged":    animaticfresh.TextAcceptedEditChanged("${shot}"),
	"acceptedEditAdded":      animaticfresh.TextAcceptedEditAdded("${shot}"),
	"keyframesChanged":       animaticfresh.TextKeyframesChanged("${shot}"),
	"keyframeSourcesMissing": animaticfresh.TextKeyframeSourcesMissing("${shot}"),
	"referencePathMissing":   animaticfresh.TextReferencePathMissing("${shot}", "${id}"),
	"updateViewsStep":        textUpdateViewsStep,
	"checkInputsStep":        textCheckInputsStep,
	"buildStep":              textBuildStep,
	"checkTitle":             textCheckTitle,
	"buildTitle":             textBuildTitle,
}

// checkViewError отличает отсутствие сценария от двух повреждений манифеста.
func checkViewError(t *testing.T, key string, err error) {
	t.Helper()
	switch key {
	case "":
		if err != nil {
			t.Fatal(err)
		}
	case "scenarioRequired":
		if !errors.Is(err, ErrScenarioRequired) || strings.TrimSpace(err.Error()) == "" || err.Error() != scenarioRequired {
			t.Fatalf("ожидался отказ без сценария, получено %v", err)
		}
	case "nonStringPath":
		golden.AssertTypeError(t, key, err)
	case "nullShot":
		_, want := dynvalue.Prop(nil, "id")
		var cause *dynvalue.TypeError
		if !errors.As(err, &cause) || cause.Reason != dynvalue.NullReceiver || cause.Name != "id" || strings.TrimSpace(err.Error()) == "" || err.Error() != want.Error() {
			t.Fatalf("ожидалась ошибка чтения id у null, получено %v", err)
		}
	default:
		t.Fatalf("неизвестная причина %q", key)
	}
}

// TestViewGolden проверяет чтение и передачу задания менеджеру без запуска инструментов.
// Каждое действие обязано сохранить все файлы, включая прежнюю сборку и статус проекта.
func TestViewGolden(t *testing.T) {
	var cases viewCases
	if err := json.Unmarshal(golden.ReadFile(t, "animatic-view", "cases.json"), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Scenarios) == 0 {
		t.Fatal("нет сценариев")
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range cases.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			work, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(work, "project")
			if err := os.MkdirAll(project, 0o755); err != nil {
				t.Fatal(err)
			}
			if scenario.Base != nil {
				if err := os.CopyFS(project, os.DirFS(filepath.Join(root, filepath.FromSlash(*scenario.Base)))); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, text string) {
				full := filepath.Join(project, filepath.FromSlash(path))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			for _, step := range scenario.Steps {
				switch step.Op {
				case "fixture":
					for _, item := range cases.Fixture {
						write(item.Path, item.Text)
					}
					continue
				case "write":
					write(step.Path, step.Text)
					continue
				case "remove":
					if err := os.RemoveAll(filepath.Join(project, filepath.FromSlash(step.Path))); err != nil {
						t.Fatal(err)
					}
					continue
				}
				t.Run(step.Op, func(t *testing.T) {
					golden.ExpectUnchanged(t, project)
					switch step.Op {
					case "build":
						checkBuild(t, project, step)
					case "view":
						checkView(t, project, step)
					default:
						t.Fatalf("неизвестный шаг %s", step.Op)
					}
				})
			}
		})
	}
}

// checkBuild сверяет единственное обращение к менеджеру или отказ до запуска.
func checkBuild(t *testing.T, project string, step viewStep) {
	t.Helper()
	var start any
	service := &Service{start: func(spec jobs.Spec) (jobs.Info, error) {
		if start != nil {
			t.Fatal("повторная передача задания менеджеру")
		}
		steps := []any{}
		for _, item := range spec.Steps {
			steps = append(steps, map[string]any{"tool": item.Tool, "args": item.Args, "label": item.Label})
		}
		start = []any{string(spec.Kind), spec.Title, spec.Project, steps}
		return jobs.Info{ID: "job"}, nil
	}}
	job, err := service.Build(project, step.PlanOnly)
	checkViewError(t, step.Error, err)
	want := decodeJSON(t, step.Start)
	if want != nil {
		if job.ID != "job" {
			t.Fatalf("не возвращено задание менеджера: %v", job.ID)
		}
		title := func(key any) string { return golden.Message(t, map[string]any{"key": key}, viewMessages) }
		args := want.([]any)
		args[1] = title(args[1])
		for _, item := range args[3].([]any) {
			step := item.(map[string]any)
			step["label"] = title(step["label"])
		}
	} else if job.ID != "" {
		t.Fatal("при отказе выдано задание")
	}
	assertExpected(t, project, want, start)
}

// checkView сохраняет исходные поля JSON, раскрывая только список проблем.
func checkView(t *testing.T, project string, step viewStep) {
	t.Helper()
	view, err := ViewAnimatic(project)
	checkViewError(t, step.Error, err)
	if err != nil {
		if !reflect.DeepEqual(view, View{}) {
			t.Fatal("частичный результат при ошибке просмотра")
		}
		return
	}
	if view.Built != nil {
		manifestPath := filepath.Join(project, "plan", "animatic", "latest", "manifest.json")
		info, err := os.Stat(manifestPath)
		if err != nil || view.Built.BuiltAt != info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z") {
			t.Fatalf("builtAt %s не mtime манифеста", view.Built.BuiltAt)
		}
		view.Built.BuiltAt = "<mtime>"
	}
	want := decodeJSON(t, step.Result).(map[string]any)
	problems := want["problems"].([]any)
	for i, item := range problems {
		problems[i] = golden.Message(t, item.(map[string]any), viewMessages)
	}
	assertExpected(t, project, want, view)
}

// assertExpected сохраняет строгое сравнение чисел и всех полей после раскрытия ключей.
func assertExpected(t *testing.T, project string, want, actual any) {
	t.Helper()
	data, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	got := decodeJSON(t, []byte(strings.ReplaceAll(string(data), project, golden.ProjectMarker)))
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("получено %+v, ждали %+v", got, want)
	}
}
