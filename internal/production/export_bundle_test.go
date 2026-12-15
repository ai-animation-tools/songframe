package production_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"songframe/internal/builtoutput"
	"songframe/internal/dynvalue"
	"songframe/internal/exportbundle"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/production"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// bundleStep — шаг домена export-bundle-job: подготовка, вызов exportBundle или removeBundle,
// ожидаемый исход и наличие путей после него. Пути содержат <tmp>.
type bundleStep struct {
	Label string `json:"label"`
	Setup struct {
		Write          map[string]string `json:"write"`
		Mkdir          []string          `json:"mkdir"`
		RemoveFile     []string          `json:"removeFile"`
		RestoreBatches bool              `json:"restoreBatches"`
		Bundle         string            `json:"bundle"`
		Link           map[string]string `json:"link"`
	} `json:"setup"`
	Status []string `json:"status"`
	Export *struct {
		Target string `json:"target"`
		Copy   bool   `json:"copy"`
	} `json:"export"`
	Remove  *string `json:"remove"`
	Error   string  `json:"error"`
	Removed bool    `json:"removed"`
	Job     *struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Steps []struct {
			Tool  string   `json:"tool"`
			Args  []string `json:"args"`
			Label string   `json:"label"`
		} `json:"steps"`
	} `json:"job"`
	Exists map[string]bool `json:"exists"`
}

// checkFailure различает ошибки с одинаковым текстом. Для ошибок ввода-вывода
// дополнительно проверяем, что пользователю передан путь выбранной папки.
func (step bundleStep) checkFailure(t *testing.T, failure error, target string) {
	t.Helper()
	if failure == nil || failure.Error() == "" {
		t.Fatalf("%s: ожидался отказ %s с пояснением", step.Label, step.Error)
	}
	var want error
	switch step.Error {
	case "notEmpty":
		var folder *production.BundleFolderNotEmptyError
		if !errors.As(failure, &folder) || folder.Path != target || !strings.Contains(failure.Error(), target) {
			t.Fatalf("%s: неверная занятая папка: %v", step.Label, failure)
		}
		want = &production.BundleFolderNotEmptyError{Path: target}
	case "notDirectory":
		var file *dynvalue.FileError
		if !errors.As(failure, &file) || file.Code != "ENOTDIR" || !strings.Contains(failure.Error(), target) {
			t.Fatalf("%s: ожидался ENOTDIR для %s, получено %v", step.Label, target, failure)
		}
		want = dynvalue.FsError("", target, syscall.ENOTDIR)
	default:
		want = map[string]error{
			"absolutePath":   production.ErrBundleAbsolutePathRequired,
			"invalidPath":    production.ErrBundlePathInvalid,
			"busy":           production.ErrBundleBusy,
			"missingBundle":  production.ErrBundleMissing,
			"workPackage":    production.ErrScenePackageNotBundle,
			"absoluteResult": builtoutput.ErrAbsolutePathRequired,
			"outsideBatches": builtoutput.ErrOutsideBatches,
			"missingOrLink":  builtoutput.ErrMissingOrLink,
			"batchesRoot":    exportbundle.ErrBatchesRoot,
		}[step.Error]
		if !errors.Is(failure, want) {
			t.Fatalf("%s: ожидался отказ %s, получено %T: %v", step.Label, step.Error, failure, failure)
		}
		if step.Error == "batchesRoot" && !toolrt.Is(failure, toolrt.ValueError) {
			t.Fatalf("%s: ожидался ValueError, получено %T", step.Label, failure)
		}
	}
	if failure.Error() != want.Error() {
		t.Fatalf("%s: искажено пояснение отказа: %v", step.Label, failure)
	}
}

// gatedRuns разрешает ровно один вызов на объявленный запуск. Каждое задание
// удерживает свою папку, пока тест не передаст код завершения.
type gatedRuns struct {
	t       *testing.T
	pending chan bundleRun
}

// bundleRun связывает ожидаемые аргументы с барьерами запуска и завершения.
type bundleRun struct {
	project, tool string
	args          []string
	started       chan struct{}
	finish        chan int
}

// newGatedRuns оставляет место для одного ожидаемого вызова до старта горутины.
func newGatedRuns(t *testing.T) *gatedRuns {
	return &gatedRuns{t: t, pending: make(chan bundleRun, 1)}
}

// expect вызывается перед ExportBundle, поскольку инструмент может стартовать до возврата метода.
func (g *gatedRuns) expect(project, tool string, args []string) bundleRun {
	call := bundleRun{project, tool, args, make(chan struct{}), make(chan int, 1)}
	g.pending <- call
	return call
}

// run сверяет вызов до ожидания, чтобы повтор или неверная цель не заблокировали тест.
func (g *gatedRuns) run(ctx context.Context, project, name string, args []string) (tools.Result, error) {
	select {
	case call := <-g.pending:
		if project != call.project || name != call.tool || !slices.Equal(args, call.args) {
			g.t.Errorf("неверный вызов %s %s %q, ожидался %s %s %q", project, name, args, call.project, call.tool, call.args)
		}
		if entries, err := os.ReadDir(call.args[1]); err != nil || len(entries) != 0 {
			g.t.Errorf("к запуску нужна пустая папка %s: %v, %v", call.args[1], entries, err)
		}
		close(call.started)
		select {
		case code := <-call.finish:
			return tools.Result{Code: &code}, nil
		case <-ctx.Done():
			return tools.Result{}, ctx.Err()
		}
	default:
		g.t.Errorf("лишний вызов %s %s %q", project, name, args)
		return tools.Result{Code: new(1)}, nil
	}
}

// waitStart дожидается вызова в горутине задания без опроса по времени.
func (call bundleRun) waitStart(t *testing.T) {
	t.Helper()
	select {
	case <-call.started:
	case <-time.After(time.Minute):
		t.Fatalf("инструмент не запущен для %q", call.args)
	}
}

// TestExportBundleGolden — ExportBundle и RemoveBundle: отказы, вид и шаги задания, создание
// папки, занятость пакета до конца задания и проверки удаления. Шаг batches-prefix: соседняя с
// plan/batches папка отклоняется сервисом до запуска инструмента.
func TestExportBundleGolden(t *testing.T) {
	var document struct {
		Steps []bundleStep `json:"steps"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "export-bundle-job", "steps.json"), &document); err != nil {
		t.Fatal(err)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(base, "w")
	project := filepath.Join(tmp, "project")
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(root, "checks-base", "project")
	copyTree(t, sample, project)
	fill := func(text string) string { return strings.ReplaceAll(text, "<tmp>", tmp) }
	relative := func(path string) string {
		return strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(tmp)+"/")
	}
	t.Chdir(tmp) // Ошибочное создание относительного пути тоже должно попасть в снимок.
	manager := jobs.New(filepath.Join(base, "jobs-state"), jobs.Options{SkipRestore: true})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец теста") })
	runs := newGatedRuns(t)
	service := production.New(production.Options{Jobs: manager, Run: runs.run})
	started := map[string]string{}
	running := map[string]bundleRun{}
	titles := map[string]string{"withMedia": production.BundleTitleWithMedia, "withoutMedia": production.BundleTitleWithoutMedia}

	prepare := func(step bundleStep) {
		t.Helper()
		for path, text := range step.Setup.Write {
			path = fill(path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range step.Setup.Mkdir {
			if err := os.MkdirAll(fill(path), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range step.Setup.RemoveFile {
			path = fill(path)
			if !filepath.IsAbs(path) {
				path = filepath.Join(project, path)
			}
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
		}
		if step.Setup.RestoreBatches {
			copyTree(t, filepath.Join(sample, "plan", "batches"), filepath.Join(project, "plan", "batches"))
		}
		if step.Setup.Bundle != "" {
			result, err := tools.Run(project, "export_edit_bundle", []string{"--out", fill(step.Setup.Bundle)})
			if err != nil || result.Code == nil || *result.Code != 0 {
				t.Fatalf("%s: сборка %v %+v", step.Label, err, result)
			}
		}
		for path, target := range step.Setup.Link {
			if err := os.Symlink(fill(target), fill(path)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, step := range document.Steps {
		prepare(step)
		wantTree := golden.BundleTree(t, tmp)
		if len(step.Status) == 2 {
			target := fill(step.Status[0])
			code := 0
			if step.Status[1] == "failed" {
				code = 1
			}
			call, ok := running[target]
			if !ok {
				t.Fatalf("%s: нет запущенного экспорта %s", step.Label, target)
			}
			call.finish <- code
			final, err := manager.Wait(t.Context(), started[target])
			if err != nil || string(final.Status) != step.Status[1] || final.Code == nil || *final.Code != code {
				t.Fatalf("%s: итог задания %+v, ошибка %v", step.Label, final, err)
			}
			delete(running, target)
		}

		var call bundleRun
		if step.Job != nil {
			if len(step.Job.Steps) != 1 || len(step.Job.Steps[0].Args) < 2 {
				t.Fatalf("%s: ожидался один шаг экспорта с назначением", step.Label)
			}
			expected := step.Job.Steps[0]
			args := slices.Clone(expected.Args)
			for i, arg := range args {
				args[i] = fill(arg)
			}
			call = runs.expect(project, expected.Tool, args)
		}
		var target string
		var failure error
		var info jobs.Info
		if step.Export != nil {
			target = fill(step.Export.Target)
			info, failure = service.ExportBundle(project, target, step.Export.Copy)
		} else {
			target = fill(*step.Remove)
			failure = service.RemoveBundle(project, target)
		}
		switch {
		case step.Error != "":
			step.checkFailure(t, failure, target)
			if info.ID != "" {
				t.Fatalf("%s: при отказе вернулось задание %s", step.Label, info.ID)
			}
		case failure != nil:
			t.Fatalf("%s: %v", step.Label, failure)
		case step.Job != nil:
			expected := step.Job.Steps[0]
			if info.ID == "" || info.Project == nil || *info.Project != project || string(info.Kind) != step.Job.Kind ||
				info.Title == "" || info.Title != titles[step.Job.Title] || len(info.Steps) != 1 {
				t.Fatalf("%s: задание %+v", step.Label, info)
			}
			if info.Steps[0].Tool != expected.Tool || expected.Label != "exportBundle" || info.Steps[0].Label != production.BundleExportStep {
				t.Fatalf("%s: задание %+v", step.Label, info)
			}
			call.waitStart(t)
			dir := call.args[1]
			started[dir] = info.ID
			running[dir] = call
			wantTree[relative(dir)] = golden.TreeEntry{Type: os.ModeDir}
		case step.Removed:
			dir := relative(target)
			maps.DeleteFunc(wantTree, func(path string, _ golden.TreeEntry) bool { return path == dir || strings.HasPrefix(path, dir+"/") })
		default:
			t.Fatalf("%s: не задан исход шага", step.Label)
		}
		if got := len(manager.List()); got != len(started) {
			t.Fatalf("%s: заданий %d, ожидалось %d", step.Label, got, len(started))
		}
		for dir := range running {
			current, ok := manager.Get(started[dir])
			if !ok || current.Status != jobs.StatusRunning {
				t.Fatalf("%s: задание для %s не выполняется", step.Label, dir)
			}
		}
		if !maps.Equal(wantTree, golden.BundleTree(t, tmp)) {
			t.Fatalf("%s: дерево файлов не соответствует действию", step.Label)
		}
		for path, want := range step.Exists {
			if _, err := os.Stat(fill(path)); want && err != nil || !want && !os.IsNotExist(err) {
				t.Errorf("%s: %s, ожидалось наличие=%v, ошибка проверки: %v", step.Label, path, want, err)
			}
		}
	}
}

// TestExportBundleJob — задание с копированием готовит представления внутри инструмента;
// сводка попадает в журнал, пакет виден в списке и удаляется после завершения.
func TestExportBundleJob(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Проект клипа")
	copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
	for _, shot := range []string{"M01", "M02"} {
		if err := os.WriteFile(filepath.Join(project, "plan", "animatic", "cards", shot+".png"), []byte("карточка"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manager := jobs.New(filepath.Join(root, "jobs-state"), jobs.Options{SkipRestore: true})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец теста") })
	service := production.New(production.Options{Jobs: manager, Run: func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		if name != "export_edit_bundle" {
			t.Errorf("экспорт запускает посторонний инструмент: %s", name)
			code := 1
			return tools.Result{Code: &code}, nil
		}
		return tools.RunContext(ctx, project, name, args)
	}})
	target := filepath.Join(project, "plan", "batches", "edit-bundle-1")
	info, err := service.ExportBundle(project, target, true)
	if err != nil {
		t.Fatal(err)
	}
	finished, err := manager.Wait(context.Background(), info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != jobs.StatusDone {
		t.Fatalf("задание %+v", finished)
	}
	if text := manager.ReadLog(info.ID, 1<<20); !strings.Contains(text, `"copied_files":`) || !strings.Contains(text, `"target": `) {
		t.Fatalf("журнал без сводки:\n%s", text)
	}
	bundles, err := production.ListBundles(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 1 || bundles[0].Dir != target || !bundles[0].Copied || bundles[0].Shots != 5 || bundles[0].Videos != 2 {
		t.Fatalf("список %+v", bundles)
	}
	if err := service.RemoveBundle(project, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("пакет не удалён: %v", err)
	}
}
