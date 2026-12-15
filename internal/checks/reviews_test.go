package checks

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"songframe/internal/builtoutput"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// Эталон build-review/checks: сценарий checks.buildReview/listReviews/removeReview с ожидаемыми
// исходами шагов и заданиями сборки. Менеджер заданий настоящий: задание сборки сверяется по
// виду, названию, проекту, подписи шага и строке «$ подпись аргументы» журнала; «ещё собирается»
// воспроизводится ожиданием внутри шага до команды сценария.

// reviewStep — шаг сценария: действие и ожидаемый исход.
type reviewStep struct {
	Op      string            `json:"op"`
	Path    string            `json:"path"`
	Text    string            `json:"text"`
	Target  string            `json:"target"`
	Seconds float64           `json:"seconds"`
	Suffix  string            `json:"suffix"`
	Job     int               `json:"job"`
	Status  string            `json:"status"`
	Options ReviewOptions     `json:"options"`
	Result  json.RawMessage   `json:"result"`
	Error   string            `json:"error"`
	Invalid []string          `json:"invalid"`
	Tree    map[string]string `json:"tree"`
	Started *struct {
		Kind       string `json:"kind"`
		TitleShots string `json:"titleShots"`
		Project    string `json:"project"`
		Steps      []struct {
			Tool  string   `json:"tool"`
			Args  []string `json:"args"`
			Label string   `json:"label"`
		} `json:"steps"`
	} `json:"started"`
}

var reviewStamp = regexp.MustCompile(`-\d{8}-\d{6}`)

func TestReviewsGolden(t *testing.T) {
	data := golden.ReadFile(t, "build-review", "checks/cases.json")
	var domain struct {
		Steps []reviewStep `json:"steps"`
	}
	if err := json.Unmarshal(data, &domain); err != nil {
		t.Fatal(err)
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(work, "project")
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := New(manager)
	mark := func(text string) string {
		return reviewStamp.ReplaceAllString(strings.ReplaceAll(text, project, "<project>"), "-<stamp>")
	}
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец теста") })
	reasons := map[string]error{
		"shotsRequired":  errReviewShotsRequired,
		"absolutePath":   builtoutput.ErrAbsolutePathRequired,
		"outsideBatches": builtoutput.ErrOutsideBatches,
		"missingOrLink":  builtoutput.ErrMissingOrLink,
		"stillBuilding":  errReviewStillBuilding,
		"notFound":       errReviewNotFound,
	}
	checkError := func(index int, step reviewStep, err error) {
		t.Helper()
		if step.Error == "invalidShots" {
			var bad *invalidReviewShotsError
			if !errors.As(err, &bad) || !slices.Equal(bad.shots, step.Invalid) || err.Error() != textInvalidReviewShots(step.Invalid) {
				t.Fatalf("шаг %d: отклонённые коды %v, ожидались %v", index, err, step.Invalid)
			}
			return
		}
		want := reasons[step.Error]
		if step.Error != "" && want == nil {
			t.Fatalf("шаг %d: неизвестная причина %q", index, step.Error)
		}
		if !errors.Is(err, want) || err != nil && err.Error() != want.Error() {
			t.Fatalf("шаг %d %s: ошибка %v, ожидалось %q", index, step.Op, err, step.Error)
		}
	}
	// Только задания с явным завершением получают результат от сценария.
	// Остальные вызывают настоящий инструмент на папке без сценария клипа.
	release := map[int]chan struct{}{}
	for _, step := range domain.Steps {
		if step.Op == "status" {
			release[step.Job] = make(chan struct{})
		}
	}
	var calls atomic.Int32
	started := make(chan []string, 1)
	service.reviews.run = func(ctx context.Context, root, tool string, args []string) (tools.Result, error) {
		job := int(calls.Add(1)) - 1
		if root != project || tool != "build_review" {
			t.Errorf("неверный вызов %s %s %v", root, tool, args)
		}
		select {
		case started <- slices.Clone(args):
		default:
			return tools.Result{}, errors.New("лишний вызов пробы")
		}
		gate := release[job]
		if gate == nil {
			return tools.RunContext(ctx, root, tool, args)
		}
		select {
		case <-gate:
			code := 0
			return tools.Result{Code: &code}, nil
		case <-ctx.Done():
			return tools.Result{}, ctx.Err()
		}
	}
	type reviewJob struct{ id, output, command string }
	var builds []reviewJob
	finish := func(job int, status jobs.Status, code int) {
		t.Helper()
		info := guardWait(t, manager, builds[job].id)
		log := mark(manager.ReadLog(info.ID, 1<<20))
		if info.Status != status || info.Code == nil || *info.Code != code || !strings.Contains(log, builds[job].command+"\n") {
			t.Fatalf("задание %d: %+v, журнал %q, ожидались %s, код %d и команда %q", job, info, log, status, code, builds[job].command)
		}
	}
	for index, step := range domain.Steps {
		target := filepath.Join(project, filepath.FromSlash(step.Path))
		var before map[string]golden.TreeEntry
		switch step.Op {
		case "list", "build", "remove", "removeOutput":
			before = golden.BundleTree(t, project)
		}
		switch step.Op {
		case "list":
			list, err := ListReviews(project)
			checkError(index, step, err)
			encoded, _ := json.Marshal(list)
			var got, want any
			_ = json.Unmarshal([]byte(mark(string(encoded))), &got)
			_ = json.Unmarshal(step.Result, &want)
			// Нечисловой total_frames записан в эталоне как totalFrames null; ReviewInfo.TotalFrames —
			// число, поэтому список отдаёт для него 0.
			for _, item := range want.([]any) {
				if entry := item.(map[string]any); entry["totalFrames"] == nil {
					entry["totalFrames"] = 0.0
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("шаг %d list:\n%v\nожидалось\n%v", index, got, want)
			}
		case "write":
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte(step.Text), 0o644); err != nil {
				t.Fatal(err)
			}
		case "symlink":
			if err := os.Symlink(step.Target, target); err != nil {
				t.Fatal(err)
			}
		case "mtime":
			if _, err := os.Lstat(target); err != nil {
				if err := os.WriteFile(target, []byte("video"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			whole, fraction := math.Modf(step.Seconds)
			moment := time.Unix(int64(whole), int64(fraction*1e9))
			if err := os.Chtimes(target, moment, moment); err != nil {
				t.Fatal(err)
			}
		case "build":
			job := len(builds)
			info, err := service.BuildReview(project, step.Options)
			checkError(index, step, err)
			want := step.Started
			if want == nil {
				if info.ID != "" {
					t.Fatalf("шаг %d: отказ вернул задание %s", index, info.ID)
				}
				break
			}
			var args []string
			select {
			case args = <-started:
			case <-time.After(5 * time.Second):
				t.Fatalf("шаг %d: инструмент не вызван", index)
			}
			expected := want.Steps[0]
			title := textReviewTitlePrefix + want.TitleShots
			label := textBuildReviewStep
			if expected.Label == "check" {
				label = textCheckReviewStep
				title += textReviewPlanOnlySuffix
			} else if expected.Label != "build" {
				t.Fatalf("неизвестный режим %q", expected.Label)
			}
			if string(info.Kind) != want.Kind || info.Title != title || info.Project == nil || mark(*info.Project) != want.Project ||
				len(info.Steps) != 1 || info.Steps[0].Tool != expected.Tool || info.Steps[0].Label != label ||
				!slices.EqualFunc(args, expected.Args, func(got, want string) bool { return mark(got) == want }) {
				t.Fatalf("шаг %d: задание %+v, вызов %v, ожидалось %+v", index, info, args, want)
			}
			builds = append(builds, reviewJob{
				id:      info.ID,
				output:  args[slices.Index(args, "--output")+1],
				command: "$ " + label + " " + strings.Join(expected.Args, " "),
			})
			if release[job] == nil {
				finish(job, jobs.StatusFailed, 1)
			}
		case "remove", "removeOutput":
			path := strings.ReplaceAll(step.Path, "<project>", project)
			if step.Op == "removeOutput" {
				path = builds[step.Job].output
			}
			checkError(index, step, service.RemoveReview(project, path))
			if step.Error == "" {
				relative, err := filepath.Rel(project, path)
				if err != nil {
					t.Fatal(err)
				}
				video := filepath.ToSlash(relative)
				delete(before, video)
				delete(before, strings.TrimSuffix(video, ".mp4")+".json")
				dir := filepath.ToSlash(filepath.Dir(relative))
				if _, keep := step.Tree[strings.TrimPrefix(mark(dir), "plan/batches/")]; !keep {
					delete(before, dir)
				}
			}
		case "writeOutput":
			path := strings.TrimSuffix(builds[step.Job].output, ".mp4")
			if step.Suffix == "" {
				path += ".mp4"
			} else {
				path += step.Suffix
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(step.Text), 0o644); err != nil {
				t.Fatal(err)
			}
			moment := time.Unix(1_800_000_200, 0)
			if err := os.Chtimes(path, moment, moment); err != nil {
				t.Fatal(err)
			}
		case "status":
			close(release[step.Job])
			finish(step.Job, jobs.Status(step.Status), 0)
		default:
			t.Fatalf("шаг %d: неизвестная операция %s", index, step.Op)
		}
		if len(manager.List()) != len(builds) || int(calls.Load()) != len(builds) {
			t.Fatalf("шаг %d: заданий %d, вызовов %d, ожидалось %d", index, len(manager.List()), calls.Load(), len(builds))
		}
		if before != nil && !maps.Equal(before, golden.BundleTree(t, project)) {
			t.Fatalf("шаг %d %s: изменены посторонние файлы проекта", index, step.Op)
		}
		if step.Tree != nil {
			if got := reviewsTree(t, filepath.Join(project, "plan", "batches"), mark); !maps.Equal(got, step.Tree) {
				t.Fatalf("шаг %d %s: дерево\n%v\nожидалось\n%v", index, step.Op, got, step.Tree)
			}
		}
	}
}

// reviewsTree — представление снимка для эталона списка файлов пробы.
func reviewsTree(t *testing.T, folder string, mark func(string) string) map[string]string {
	t.Helper()
	result := map[string]string{}
	for name, entry := range golden.BundleTree(t, folder) {
		value := entry.Content
		switch entry.Type {
		case os.ModeSymlink:
			value = "symlink"
		case os.ModeDir:
			value = "dir"
		}
		result[mark(name)] = value
	}
	return result
}
