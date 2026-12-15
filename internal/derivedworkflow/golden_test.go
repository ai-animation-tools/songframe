package derivedworkflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/montage"
)

// goldenStep — шаг эталона: вход (write/append/remove/rmtree/copy), управление окружением или
// действие Workflow с исходом result/error, изменением дерева и запущенными заданиями.
type goldenStep struct {
	Op            string            `json:"op"`
	Path          string            `json:"path"`
	Text          string            `json:"text"`
	From          string            `json:"from"`
	To            string            `json:"to"`
	Index         int               `json:"index"`
	Status        string            `json:"status"`
	Available     bool              `json:"available"`
	Shot          string            `json:"shot"`
	Project       *string           `json:"project"`
	Recipe        json.RawMessage   `json:"recipe"`
	ID            string            `json:"id"`
	Token         string            `json:"token"`
	TargetVersion string            `json:"targetVersion"`
	Replace       bool              `json:"replace"`
	Result        map[string]any    `json:"result"`
	Error         map[string]any    `json:"error"`
	Changed       map[string]string `json:"changed"`
	Removed       []string          `json:"removed"`
	Started       []any             `json:"started"`
	Tree          map[string]string `json:"tree"`
}

// goldenFile — сценарии эталона testdata/golden/derived-workflow/cases.json.
type goldenFile struct {
	Scenarios []struct {
		Name  string       `json:"name"`
		Base  string       `json:"base"`
		Steps []goldenStep `json:"steps"`
	} `json:"scenarios"`
}

// fakeJobs — подставной менеджер: задания сразу running, статус меняет шаг эталона job.
type fakeJobs struct {
	stored  []*jobs.Info
	started []map[string]any
}

func (f *fakeJobs) Start(spec jobs.Spec) (jobs.Info, error) {
	steps := []map[string]any{}
	info := jobs.Info{ID: fmt.Sprintf("job-%d", len(f.stored)), Kind: spec.Kind, Title: spec.Title, Status: jobs.StatusRunning, Project: &spec.Project}
	for _, step := range spec.Steps {
		steps = append(steps, map[string]any{"tool": step.Tool, "args": step.Args, "label": step.Label})
		info.Steps = append(info.Steps, jobs.StepInfo{Tool: step.Tool, Label: step.Label, Status: jobs.StepRunning})
	}
	f.started = append(f.started, map[string]any{"kind": spec.Kind, "title": spec.Title, "project": spec.Project, "steps": steps})
	f.stored = append(f.stored, &info)
	return info, nil
}

func (f *fakeJobs) List() []jobs.Info {
	result := []jobs.Info{}
	for _, job := range f.stored {
		result = append(result, *job)
	}
	return result
}

func (f *fakeJobs) Get(id string) (jobs.Info, bool) {
	for _, job := range f.stored {
		if job.ID == id {
			return *job, true
		}
	}
	return jobs.Info{}, false
}

// Маркеры соответствуют только ID, выданным подставным генератором.
// Посторонний UUID в результате не должен стать первым ожидаемым ID.
type normalizer struct {
	project func() string
	ids     []string
}

func (n *normalizer) newID() string {
	id := fmt.Sprintf("d0000000-0000-4000-8000-%012d", len(n.ids)+1)
	n.ids = append(n.ids, id)
	return id
}

func (n *normalizer) text(value string) string {
	for index, id := range n.ids {
		value = strings.ReplaceAll(value, id, fmt.Sprintf("<uuid%d>", index+1))
	}
	return strings.ReplaceAll(value, n.project(), "<project>")
}

func (n *normalizer) back(value string) string {
	for index, id := range n.ids {
		value = strings.ReplaceAll(value, fmt.Sprintf("<uuid%d>", index+1), id)
	}
	return strings.ReplaceAll(value, "<project>", n.project())
}

// copyProject — копия образца в папку сценария.
func copyProject(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(from, path)
		target := filepath.Join(to, name)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// applyInput выполняет входную операцию шага над проектом.
func applyInput(t *testing.T, project string, step goldenStep, back func(string) string) {
	t.Helper()
	name := step.Path
	if step.Op == "copy" {
		name = step.To
	}
	target := filepath.Join(project, filepath.FromSlash(back(name)))
	var err error
	switch step.Op {
	case "write":
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
			err = os.WriteFile(target, []byte(back(step.Text)), 0o644)
		}
	case "append":
		var file *os.File
		if file, err = os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0); err == nil {
			_, err = file.WriteString(back(step.Text))
			file.Close()
		}
	case "remove":
		err = os.Remove(target)
	case "rmtree":
		err = os.RemoveAll(target)
	case "copy":
		var data []byte
		if data, err = os.ReadFile(filepath.Join(project, filepath.FromSlash(back(step.From)))); err == nil {
			if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
				err = os.WriteFile(target, data, 0o644)
			}
		}
	}
	if err != nil {
		t.Fatalf("%+v: %v", step, err)
	}
}

// Сообщения раскрываем только в полях интерфейса. Названия планов,
// действие из сценария и записанные файлы остаются данными проекта.
func (step goldenStep) expand(t *testing.T, messages map[string]string) {
	t.Helper()
	expand := func(obj map[string]any, field string) {
		if raw := obj[field]; raw != nil {
			obj[field] = golden.Message(t, raw.(map[string]any), messages)
		}
	}
	expand(step.Result, "problem")
	expand(step.Result, "toolsProblem")
	if preview, ok := step.Result["preview"].(map[string]any); ok {
		expand(preview, "problem")
	}
	jobLabels := func(job map[string]any) {
		expand(job, "title")
		for _, raw := range job["steps"].([]any) {
			expand(raw.(map[string]any), "label")
		}
	}
	if job, ok := step.Result["job"].(map[string]any); ok {
		jobLabels(job)
	}
	for _, job := range step.Started {
		jobLabels(job.(map[string]any))
	}
}

// sameJSON нормализует только фактический ответ, сохраняя проверку всех полей.
func (n *normalizer) sameJSON(t *testing.T, label string, want, got any) {
	t.Helper()
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var actual any
	if err := json.Unmarshal([]byte(n.text(string(data))), &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, actual) {
		t.Errorf("%s: получено %v, ожидалось %v", label, actual, want)
	}
}

var workflowErrors = map[string]error{
	"recipeInvalid":       errRecipeInvalid,
	"frameInvalid":        errFrameInvalid,
	"intervalInvalid":     errIntervalInvalid,
	"projectInvalid":      errProjectInvalid,
	"sceneMissing":        errSceneMissing,
	"previewMissing":      errPreviewMissing,
	"busy":                errBusy,
	"replacementRequired": errReplacementRequired,
}

// Для оборванного журнала причина известна из входа «{». Путь и выбор
// сообщения проверяем независимо от чтения файла.
func workflowMessages() map[string]string {
	_, syntax := dynvalue.Parse([]byte("{"))
	return map[string]string{
		"sourceStale":        textSourceStale,
		"sourceUnavailable":  textSourceUnavailable,
		"notDerived":         textNotDerived,
		"invalidSource":      textInvalidSource,
		"lipsyncUnsupported": textLipsyncUnsupported,
		"toolsUnavailable":   textToolsUnavailable,
		"sourceBounds":       textSourceBounds,
		"previewStale":       textPreviewStale,
		"buildTitle":         textBuildTitle("${shot}"),
		"acceptTitle":        textAcceptTitle("${shot}"),
		"buildStep":          textBuildStep,
		"acceptStep":         textAcceptStep,
		"recoveryFailed":     textRecoveryFailed("${path}"),
		"invalidJournal":     montage.TextLocalReadFailed("${path}", syntax.Error()),
		"journalObject":      montage.TextLocalReadFailed("${path}", montage.ObjectExpected),
	}
}

// При изменении комплекта и порче резерва текст одинаков, но только
// в первом случае ошибка указывает план с посторонними изменениями.
func (n *normalizer) checkError(t *testing.T, label string, problem map[string]any, err error, messages map[string]string) {
	t.Helper()
	key := problem["key"].(string)
	if cause := workflowErrors[key]; cause != nil {
		if len(problem) != 1 || !errors.Is(err, cause) || err.Error() != cause.Error() || strings.TrimSpace(err.Error()) == "" {
			t.Fatalf("%s: ожидался отказ %s, получено %v", label, key, err)
		}
		return
	}
	if key == "fileMissing" {
		var file *dynvalue.FileError
		want := dynvalue.FsError("lstat", filepath.Join(n.project(), problem["path"].(string)), os.ErrNotExist)
		if len(problem) != 2 || !errors.As(err, &file) || file.Code != "ENOENT" || err.Error() != want.Error() {
			t.Fatalf("%s: ожидалось %v, получено %v", label, want, err)
		}
		return
	}
	var conflict *KitConflictError
	if errors.As(err, &conflict) != (key == "kitConflict") {
		t.Fatalf("%s: неверный тип отказа %T для %s", label, err, key)
	}
	if conflict != nil {
		if len(problem) != 3 || conflict.Shot != problem["shot"] || n.text(conflict.Journal) != problem["path"] {
			t.Fatalf("%s: неверный план или журнал конфликта", label)
		}
		problem = map[string]any{"key": "recoveryFailed", "path": problem["path"]}
	}
	want := golden.Message(t, problem, messages)
	if err == nil || n.text(err.Error()) != want {
		t.Fatalf("%s: ожидался отказ %s (%s), получено %v", label, key, want, err)
	}
}

// checkTree сверяет байты до подстановки маркеров. У восстановления
// отдельно задан полный список файлов, включая резерв с двоичным содержимым.
func (n *normalizer) checkTree(t *testing.T, label string, step goldenStep, before, after map[string]golden.TreeEntry) {
	t.Helper()
	if len(step.Changed) == 0 && len(step.Removed) == 0 {
		if !maps.Equal(before, after) {
			t.Errorf("%s: неожиданное изменение дерева проекта", label)
		}
		if step.Op != "recover" {
			return
		}
	}
	changed := map[string]string{}
	removed := []string{}
	files := map[string]string{}
	for name, entry := range after {
		if entry.Type.IsDir() {
			continue
		}
		text := entry.Content
		if entry.Type != 0 {
			t.Errorf("%s: неожиданный тип файла %s", label, name)
		}
		if old, ok := before[name]; !ok || old != entry {
			changed[name] = text
		}
		if step.Op == "recover" {
			if strings.HasPrefix(step.Tree[name], "sha256:") {
				text = "sha256:" + sha(text)
			}
			files[name] = text
		}
	}
	for name, entry := range before {
		if _, ok := after[name]; !ok && !entry.Type.IsDir() {
			removed = append(removed, name)
		}
	}
	sort.Strings(removed)
	want := map[string]string{}
	for name, text := range step.Changed {
		want[n.back(name)] = n.back(text)
	}
	golden.AssertFiles(t, want, changed)
	if !reflect.DeepEqual(removed, step.Removed) {
		t.Errorf("%s: удалено %v, ожидалось %v", label, removed, step.Removed)
	}
	if step.Op == "recover" {
		golden.AssertFiles(t, step.Tree, files)
	}
}

// TestDerivedWorkflowGolden проходит все сценарии эталона на копии образца с подставным
// менеджером заданий: результат или причина отказа, изменённые файлы побайтно, запущенные задания и
// дерево после восстановления.
func TestDerivedWorkflowGolden(t *testing.T) {
	var file goldenFile
	if err := json.Unmarshal(golden.ReadFile(t, "derived-workflow", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	messages := workflowMessages()
	for _, item := range file.Scenarios {
		t.Run(item.Name, func(t *testing.T) {
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(parent, "project")
			if item.Base == "sample" {
				copyProject(t, filepath.Join(root, "checks-base", "project"), project)
			} else if err := os.Mkdir(project, 0o755); err != nil {
				t.Fatal(err)
			}
			fake := &fakeJobs{}
			flow := New(fake)
			names := &normalizer{project: func() string { return project }}
			previous, ready := montage.RandomUUID, mediaReady
			available := true
			montage.RandomUUID = names.newID
			mediaReady = func() bool { return available }
			t.Cleanup(func() { montage.RandomUUID, mediaReady = previous, ready })

			for index, step := range item.Steps {
				switch step.Op {
				case "write", "append", "remove", "rmtree", "copy":
					applyInput(t, project, step, names.back)
					continue
				case "job":
					fake.stored[step.Index].Status = jobs.Status(step.Status)
					continue
				case "clearJobs":
					fake.stored = nil
					continue
				case "tools":
					available = step.Available
					continue
				case "moveProject":
					moved := filepath.Join(parent, "moved")
					if err := os.Rename(project, moved); err != nil {
						t.Fatal(err)
					}
					project = moved
					continue
				}
				step.expand(t, messages)
				before := golden.BundleTree(t, project)
				already := len(fake.started)
				path := project
				if step.Project != nil {
					path = names.back(*step.Project)
				}
				id, token := names.back(step.ID), names.back(step.Token)
				var result any
				var failure error
				switch step.Op {
				case "view":
					result, failure = flow.View(path, step.Shot)
				case "save":
					result, failure = flow.Save(path, step.Shot, parseRecipe(t, step.Recipe))
				case "build":
					result, failure = flow.Build(path, step.Shot, parseRecipe(t, step.Recipe))
				case "accept":
					result, failure = flow.Accept(path, step.Shot, id, token, step.TargetVersion, step.Replace)
				case "recover":
					failure = RecoverApplications(project)
				default:
					t.Fatalf("неизвестное действие %s", step.Op)
				}
				label := fmt.Sprintf("шаг %d %s", index, step.Op)
				if step.Error != nil {
					names.checkError(t, label, step.Error, failure, messages)
				} else if failure != nil {
					t.Fatalf("%s: неожиданный отказ %v", label, failure)
				} else if step.Op != "recover" {
					names.sameJSON(t, label, step.Result, result)
				}
				names.checkTree(t, label, step, before, golden.BundleTree(t, project))
				if len(fake.started)-already != len(step.Started) {
					t.Errorf("%s: запущено заданий %d, ожидалось %d", label, len(fake.started)-already, len(step.Started))
				} else if len(step.Started) > 0 {
					names.sameJSON(t, label+" задания", step.Started, fake.started[already:])
				}
			}
		})
	}
}

// parseRecipe — рецепт шага значением renderer.
func parseRecipe(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	value, err := montage.ParseDraft(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
