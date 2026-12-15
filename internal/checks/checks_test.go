package checks_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/checks"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/toolrt"
)

// sample — вход и ожидаемый вывод эталонного случая домена проверок.
func sample(t *testing.T, domain, name string) (golden.Case, string, string) {
	t.Helper()
	for _, c := range golden.Load(t, domain) {
		if c.Name == name {
			expected := c.ReadValue(t, "expected.json")
			return c, golden.ValueString(t, expected, "stdout"), golden.ValueString(t, expected, "stderr")
		}
	}
	t.Fatalf("нет случая %s/%s", domain, name)
	return golden.Case{}, "", ""
}

// waiter — ожидание завершения задания, запущенного вызовом сервиса (info, err).
func waiter(t *testing.T, manager *jobs.Manager) func(jobs.Info, error) jobs.Info {
	return func(info jobs.Info, err error) jobs.Info {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		done, err := manager.Wait(ctx, info.ID)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
}

// TestListMatchesGolden — список проверок: порядок, инструменты и тексты.
func TestListMatchesGolden(t *testing.T) {
	list := checks.List()
	want := []struct{ id, label, tool string }{
		{"lint", "Данные планов", "lint_registry"},
		{"views", "Карточки и списки", "update_scene_views"},
		{"assets", "Комплекты планов", "check_assets"},
		{"workspace", "Порядок в папке проекта", "check_workspace"},
		{"status", "Статусы планов", "shot_status"},
	}
	if len(list) != len(want) {
		t.Fatalf("проверок %d", len(list))
	}
	for index, item := range want {
		got := list[index]
		if string(got.ID) != item.id || got.Label != item.label || got.Tool != item.tool || !got.NeedsScenes || got.Description == "" {
			t.Errorf("%d: %+v", index, got)
		}
	}
}

// TestRunAllJournal — «Все проверки»: на образце все пять шагов по порядку, журнал «$ подпись аргументы» +
// вывод инструмента. На образце, где один герой не участвует в планах, strict делает lint неудачным, но
// остальные шаги выполняются, а причина задания — вывод первого неудачного шага.
func TestRunAllJournal(t *testing.T) {
	lintCase, lint, _ := sample(t, "lint-registry", "sample")
	strictCase, strictLint, _ := sample(t, "lint-registry", "strict")
	_, assets, _ := sample(t, "check-assets", "sample")
	_, workspace, _ := sample(t, "check-workspace", "sample")
	_, status, _ := sample(t, "shot-status", "sample")
	const views = "Представления актуальны.\n"
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := checks.New(manager)

	finish := waiter(t, manager)
	project := lintCase.BuildProject(t)
	golden.ExpectUnchanged(t, project)
	const viewsHeader = "\n$ Карточки и списки --check\n"
	const lintHeader = "\n$ Данные планов \n"
	tail := "\n$ Комплекты планов \n" + assets + "\n$ Порядок в папке проекта \n" + workspace + "\n$ Статусы планов \n" + status
	done := finish(service.RunAll(project, checks.Options{}))
	wantLog := lintHeader + lint + viewsHeader + views + tail
	if done.Status != jobs.StatusDone || done.Code == nil || *done.Code != 0 || done.Error != nil ||
		done.Title != "Все проверки" || done.Kind != jobs.KindCheck || done.Log != wantLog {
		t.Fatalf("задание %+v\n--- журнал\n%s", done, done.Log)
	}
	checkAllSteps(t, done, [5]int{})

	t.Run("storyboard-damaged", func(t *testing.T) {
		project := lintCase.BuildProject(t)
		path := filepath.Join(project, "plan", "storyboard.md")
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(original, []byte("\nЧужая правка раскадровки.\n")...), 0o644); err != nil {
			t.Fatal(err)
		}
		golden.ExpectUnchanged(t, project)
		const reason = "Устарели представления: plan/storyboard.md"
		done := waiter(t, manager)(service.RunAll(project, checks.Options{}))
		wantLog := lintHeader + lint + viewsHeader + reason + "\n\nШаг «Карточки и списки» завершился с кодом 1.\n" + tail
		if done.Status != jobs.StatusFailed || done.Code == nil || *done.Code != 1 ||
			done.Error == nil || *done.Error != reason || done.Log != wantLog {
			t.Fatalf("задание %+v\n--- журнал\n%s", done, done.Log)
		}
		checkAllSteps(t, done, [5]int{0, 1})
	})

	// Замена сценария для strict также делает представления устаревшими.
	// Причиной задания остаётся отказ lint, остальные проверки доходят до конца.
	strictProject := strictCase.BuildProject(t)
	golden.ExpectUnchanged(t, strictProject)
	done = finish(service.RunAll(strictProject, checks.Options{Strict: true, Next: true}))
	if done.Status != jobs.StatusFailed || done.Code == nil || *done.Code != 1 || done.Error == nil || *done.Error != strings.TrimSpace(strictLint) {
		t.Fatalf("strict: %+v", done)
	}
	if !strings.HasPrefix(done.Log, "\n$ Данные планов --strict\n"+strictLint+"\nШаг «Данные планов» завершился с кодом 1.\n") {
		t.Fatalf("журнал strict:\n%s", done.Log)
	}
	rest := done.Log
	for _, header := range []string{"\n$ Карточки и списки --check\n", "\n$ Комплекты планов \n", "\n$ Порядок в папке проекта \n", "\n$ Статусы планов --next\n"} {
		index := strings.Index(rest, header)
		if index < 0 {
			t.Fatalf("журнал strict без шага %q:\n%s", header, done.Log)
		}
		rest = rest[index+len(header):]
	}
	checkAllSteps(t, done, [5]int{1, 1})
}

func checkAllSteps(t *testing.T, done jobs.Info, codes [5]int) {
	t.Helper()
	want := checks.List()
	if len(done.Steps) != len(codes) || len(want) != len(codes) {
		t.Fatalf("шаги %+v", done.Steps)
	}
	for i, step := range done.Steps {
		status, code := jobs.StepDone, codes[i]
		if code != 0 {
			status = jobs.StepFailed
		}
		if step.Label != want[i].Label || step.Tool != want[i].Tool ||
			step.Status != status || step.Code == nil || *step.Code != code {
			t.Errorf("шаг %d: %+v, ожидалось %s, код %d", i+1, step, status, code)
		}
	}
}

// TestRunFailure — одна проверка с отказом: задание «Проверка: …» остановлено, причина — stderr.
func TestRunFailure(t *testing.T) {
	c, _, stderr := sample(t, "shot-status", "no-scenes")
	project := c.BuildProject(t)
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	done := waiter(t, manager)(checks.New(manager).Run(project, checks.Status, checks.Options{}))
	stderr = strings.ReplaceAll(stderr, golden.ProjectMarker, project)
	if done.Title != "Проверка: Статусы планов" || done.Status != jobs.StatusFailed || done.Error == nil || *done.Error != strings.TrimSpace(stderr) {
		t.Fatalf("задание %+v", done)
	}
	if want := "\n$ Статусы планов \n" + stderr + "\nШаг «Статусы планов» завершился с кодом 1; задание остановлено.\n"; done.Log != want {
		t.Fatalf("журнал:\n%q\n%q", done.Log, want)
	}
	if code := toolrt.NewInt(int64(*done.Code)).String(); code != "1" {
		t.Fatalf("код %s", code)
	}
}

// TestUpdateViews — checks.updateViews: задание вида tool «Обновление карточек и списков» с одним
// шагом update_scene_views без --check; на актуальном образце ничего не перезаписывается.
func TestUpdateViews(t *testing.T) {
	c, _, _ := sample(t, "lint-registry", "sample")
	project := c.BuildProject(t)
	before, err := golden.TreeDigest(project)
	if err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	done := waiter(t, manager)(checks.New(manager).UpdateViews(project))
	if done.Kind != jobs.KindTool || done.Title != "Обновление карточек и списков" || done.Status != jobs.StatusDone ||
		len(done.Steps) != 1 || done.Steps[0].Tool != "update_scene_views" || done.Log != "\n$ Обновление карточек и списков \nОбновлено представлений: 0.\n" {
		t.Fatalf("задание %+v\n%q", done, done.Log)
	}
	if after, err := golden.TreeDigest(project); err != nil || after != before {
		t.Fatalf("актуальный образец изменён: %v", err)
	}
}
