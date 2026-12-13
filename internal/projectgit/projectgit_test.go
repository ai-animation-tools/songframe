package projectgit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/process"
)

// isolate отделяет тест от настроек Git пользователя: свой HOME без глобального конфига, автор
// задан окружением. Без Git тест пропускается — пакет рассчитан на необязательный Git.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git не установлен")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Тест")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Тест")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	autoErrors = map[string]string{}
}

// git выполняет команду в папке и падает тестом при ошибке.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// write создаёт файл проекта вместе с папками.
func write(t *testing.T, project, path, content string) {
	t.Helper()
	full := filepath.Join(project, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// read — содержимое файла проекта.
func read(t *testing.T, project, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// trackGit выполняет настоящие команды и сверяет запуски с предыдущей проверки.
// При сохранении существенны попытки записи, после смены снимка запрещён любой вызов.
func trackGit(t *testing.T, tracked ...string) func(...string) {
	t.Helper()
	original := gitProcess
	t.Cleanup(func() { gitProcess = original })
	var calls []string
	gitProcess = func(ctx context.Context, command process.Command) (process.Result, error) {
		name := command.Args[2] // После -c core.quotepath=off.
		if len(tracked) == 0 || slices.Contains(tracked, name) {
			calls = append(calls, name)
		}
		return original(ctx, command)
	}
	return func(want ...string) {
		t.Helper()
		if !slices.Equal(calls, want) {
			t.Fatalf("вызовы Git %v, ожидались %v", calls, want)
		}
		calls = nil
	}
}

// Подпись задаёт автор первой точки, её должны дословно вернуть и статус, и история.
const initialMessage = "Начало"

// repo — проект-репозиторий с первой точкой: название и два плана.
func repo(t *testing.T) string {
	t.Helper()
	isolate(t)
	project := t.TempDir()
	git(t, project, "init", "-q")
	write(t, project, "plan/project.json", `{"schema_version":1,"name":"Тест"}`)
	write(t, project, "plan/scenes.json", `{"scenes":[{"id":"M01"},{"id":"M02"}]}`)
	git(t, project, "add", "-A")
	git(t, project, "commit", "-qm", initialMessage)
	return project
}

func TestSectionOf(t *testing.T) {
	cases := map[string]Section{
		"plan/project.json":                   SectionProject,
		"source/track.mp3":                    SectionSources,
		"plan/audio/timing.json":              SectionTiming,
		"plan/audio/timing.md":                SectionViews,
		"plan/cast.json":                      SectionCast,
		"plan/scenes.json":                    SectionScenario,
		"plan/scenario-workflow.json":         SectionScenario,
		"plan/scenario-check.json":            SectionScenario,
		"plan/batches/proposals/M01.json":     SectionProduction,
		"plan/spend.json":                     SectionProduction,
		"assets/shots/M01/original.mp4":       SectionScenes,
		"plan/montage-history/1/montage.json": SectionMontage,
		"plan/animatic/cards/M01.png":         SectionViews,
		"plan/animatic/latest/manifest.json":  SectionAnimatic,
		"ROADMAP.md":                          SectionViews,
		".gitattributes":                      SectionOther,
		"plan/scenes.json.bak":                SectionOther,
	}
	for path, want := range cases {
		if got := SectionOf(path); got != want {
			t.Errorf("%s: раздел %q, ожидался %q", path, got, want)
		}
	}
}

func TestWithoutRepository(t *testing.T) {
	isolate(t)
	project := t.TempDir()
	status, err := GetStatus(context.Background(), project)
	if err != nil || status.Available {
		t.Fatalf("вне репозитория: %+v %v", status, err)
	}
	if err := Checkpoint(context.Background(), project, OperationScenarioApply); err != nil {
		t.Fatalf("автоматическая точка без Git должна молча пропускаться: %v", err)
	}
	// Вложенная папка чужого репозитория — тоже не проект с историей.
	outer := repo(t)
	inner := filepath.Join(outer, "clip")
	write(t, outer, "clip/plan/project.json", `{}`)
	if status, _ := GetStatus(context.Background(), inner); status.Available {
		t.Fatal("папка внутри чужого репозитория не должна считаться репозиторием проекта")
	}
}

// TestStatusSaveHistory сверяет подписи и разделы с вводом, а сами точки с Git.
// Отказ и повтор без правок не должны даже пытаться записать точку.
func TestStatusSaveHistory(t *testing.T) {
	project := repo(t)
	ctx := context.Background()
	first := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	const message = "Тайминги, сценарий"
	const scenes = `{"scenes":[{"id":"M01"}]}`
	const timing = `{}`
	write(t, project, "plan/scenes.json", scenes)
	write(t, project, "plan/audio/timing.json", timing)
	before := castRestoreTree(t, project)
	status, err := GetStatus(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	sections := []Section{SectionTiming, SectionScenario}
	if !status.Available || !slices.Equal(status.Sections, sections) || status.ChangedFiles != 2 {
		t.Fatalf("статус: %+v", status)
	}
	if status.Head == nil || status.Head.ID != first || status.Head.Message != initialMessage {
		t.Fatalf("последняя точка: %+v", status.Head)
	}
	if !t.Run("пустая подпись", func(t *testing.T) {
		checkGit := trackGit(t)
		if _, err := Save(ctx, project, "  "); !errors.Is(err, errMessageRequired) || err.Error() != textMessageRequired || strings.TrimSpace(err.Error()) == "" {
			t.Fatalf("ожидался отказ из-за пустой подписи: %v", err)
		}
		checkGit()
		if !reflect.DeepEqual(before, castRestoreTree(t, project)) || strings.TrimSpace(git(t, project, "rev-parse", "HEAD")) != first {
			t.Fatal("отказ из-за пустой подписи изменил проект или историю")
		}
	}) {
		return
	}
	checkGit := trackGit(t, "var", "add", "commit")
	status, err = Save(ctx, project, message)
	if err != nil {
		t.Fatal(err)
	}
	checkGit("var", "add", "commit")
	saved := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	if !status.Available || len(status.Sections) != 0 || status.ChangedFiles != 0 || status.Head == nil ||
		status.Head.ID != saved || saved == first || status.Head.Message != message {
		t.Fatalf("после сохранения: %+v", status)
	}
	if strings.TrimSpace(git(t, project, "log", "-1", "--format=%s")) != message ||
		git(t, project, "show", "HEAD:plan/scenes.json") != scenes || git(t, project, "show", "HEAD:plan/audio/timing.json") != timing {
		t.Fatal("подпись или файлы в точке отличаются от введённых")
	}
	// Повторное сохранение без изменений коммит не создаёт.
	if _, err := Save(ctx, project, "Пусто"); err != nil {
		t.Fatal(err)
	}
	points, err := History(ctx, project, 10)
	if err != nil {
		t.Fatal(err)
	}
	checkGit()
	if len(points) != 2 || points[0].ID != saved || points[0].Message != message || !slices.Equal(points[0].Sections, sections) {
		t.Fatalf("история: %+v", points)
	}
	if points[1].ID != first || points[1].Message != initialMessage || !slices.Equal(points[1].Sections, []Section{SectionProject, SectionScenario}) {
		t.Fatalf("первая точка: %+v", points[1])
	}
	if !reflect.DeepEqual(before, castRestoreTree(t, project)) {
		t.Fatal("сохранение или повтор изменили файлы проекта")
	}
}

func TestCheckpoint(t *testing.T) {
	project := repo(t)
	ctx := context.Background()
	if err := Checkpoint(ctx, project, OperationScenarioApply); err != nil {
		t.Fatal(err)
	}
	if count := strings.TrimSpace(git(t, project, "rev-list", "--count", "HEAD")); count != "1" {
		t.Fatalf("без изменений точка не нужна, коммитов %s", count)
	}
	write(t, project, "plan/cast.json", `{}`)
	if err := Checkpoint(ctx, project, OperationScenarioApply); err != nil {
		t.Fatal(err)
	}
	subject := strings.TrimSpace(git(t, project, "log", "-1", "--format=%s"))
	if subject != "Автоматическая точка перед применением сценария" {
		t.Fatalf("подпись: %q", subject)
	}
	if err := Checkpoint(ctx, project, "неизвестно"); err == nil {
		t.Fatal("неизвестная операция должна отклоняться")
	}
}

// TestCheckpointFailureIsReported проверяет два исхода сбоя автоточки.
// Монтаж получает предупреждение в статусе, а возврат без пути назад запрещён.
func TestCheckpointFailureIsReported(t *testing.T) {
	project := repo(t)
	ctx := context.Background()
	first := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	// Без автора Git не сможет создать коммит: user.useConfigOnly запрещает угадывать почту.
	git(t, project, "config", "user.useConfigOnly", "true")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	write(t, project, "plan/cast.json", `{}`)
	write(t, project, "plan/scenes.json", `{"scenes":[]}`)
	before := castRestoreTree(t, project)
	checkGit := trackGit(t, "var", "add", "commit", "restore")
	checkFailure := func(operation Operation) {
		t.Helper()
		status, err := GetStatus(ctx, project)
		if err != nil || !status.Available || status.Head == nil || status.Head.ID != first ||
			status.ChangedFiles != 2 || !slices.Equal(status.Sections, []Section{SectionCast, SectionScenario}) {
			t.Fatalf("состояние после сбоя автоточки: %+v, %v", status, err)
		}
		checkGit("var")
		if !reflect.DeepEqual(before, castRestoreTree(t, project)) {
			t.Fatal("сбой проверки автора изменил файлы проекта")
		}
		label := operationTexts[operation]
		if strings.TrimSpace(label) == "" || strings.TrimSpace(textAuthorMissing) == "" ||
			status.AutoError != fmt.Sprintf(textAutoFailed, label, textAuthorMissing) {
			t.Fatalf("ошибка автоматической точки для %s: %q", operation, status.AutoError)
		}
	}
	Before(ctx, project, OperationMontageApply)
	checkFailure(OperationMontageApply)
	if _, err := Restore(ctx, project, first, SectionScenario); !errors.Is(err, errAuthorMissing) || err.Error() != textAuthorMissing {
		t.Fatalf("возврат должен сообщить об отсутствии автора: %v", err)
	}
	checkFailure(OperationRestore)

	// После настройки автора явное сохранение должно убрать последнее предупреждение.
	git(t, project, "config", "user.name", "Тест")
	git(t, project, "config", "user.email", "test@example.invalid")
	status, err := Save(ctx, project, "После настройки автора")
	if err != nil || status.Head == nil || status.Head.ID == first || status.ChangedFiles != 0 || status.AutoError != "" {
		t.Fatalf("после настройки автора: %+v, %v", status, err)
	}
	checkGit("var", "add", "commit")
	if !reflect.DeepEqual(before, castRestoreTree(t, project)) {
		t.Fatal("сохранение после настройки автора изменило файлы проекта")
	}
}

func TestLFSWithoutProgram(t *testing.T) {
	project := repo(t)
	write(t, project, ".gitattributes", "*.mp4 filter=lfs diff=lfs merge=lfs -text\n")
	lookPath = func(name string) (string, error) {
		if name == "git-lfs" {
			return "", exec.ErrNotFound
		}
		return exec.LookPath(name)
	}
	t.Cleanup(func() { lookPath = exec.LookPath })
	if _, err := Save(context.Background(), project, "С LFS"); err == nil || !strings.Contains(err.Error(), "git-lfs") {
		t.Fatalf("ожидалась понятная ошибка про git-lfs: %v", err)
	}
}

func TestRestoreScenario(t *testing.T) {
	project := repo(t)
	ctx := context.Background()
	first := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/scenes.json", `{"scenes":[{"id":"M01"},{"id":"M02"},{"id":"M03"}]}`)
	write(t, project, "plan/scenario-workflow.json", `{}`)
	write(t, project, "assets/shots/M01/original.mp4", "видео")
	if _, err := Save(ctx, project, "Три плана"); err != nil {
		t.Fatal(err)
	}
	// Несохранённая правка должна попасть в автоматическую точку перед возвратом.
	write(t, project, "plan/scenes.json", `{"scenes":[]}`)
	if _, err := Restore(ctx, project, first, SectionSources); err == nil {
		t.Fatal("исходники возвращать нельзя")
	}
	result, err := Restore(ctx, project, first, SectionScenario)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, project, "plan/scenes.json"); got != `{"scenes":[{"id":"M01"},{"id":"M02"}]}` {
		t.Fatalf("сценарий не возвращён: %s", got)
	}
	if _, err := os.Stat(filepath.Join(project, "plan/scenario-workflow.json")); !os.IsNotExist(err) {
		t.Fatal("файл, которого не было в точке, должен удалиться")
	}
	if read(t, project, "assets/shots/M01/original.mp4") != "видео" {
		t.Fatal("медиа не должны меняться")
	}
	subject := strings.TrimSpace(git(t, project, "log", "-1", "--format=%s"))
	if subject != "Автоматическая точка перед возвратом раздела к точке" {
		t.Fatalf("перед возвратом нужна точка с текущим состоянием: %q", subject)
	}
	if strings.Join(result.Status.Sections, ",") != "scenario" {
		t.Fatalf("возврат остаётся несохранённым: %+v", result.Status)
	}
	if _, err := Restore(ctx, project, "нет-такой", SectionScenario); err == nil {
		t.Fatal("несуществующая точка должна отклоняться")
	}
}

func TestCompareScenario(t *testing.T) {
	project := repo(t)
	ctx := context.Background()
	first := strings.TrimSpace(git(t, project, "rev-parse", "HEAD"))
	write(t, project, "plan/scenes.json", `{"scenes":[{"id":"M01"},{"id":"M02"},{"id":"M03"}]}`)
	comparison, err := CompareScenario(ctx, project, first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(comparison.Removed, ",") != "M03" || comparison.Missing {
		t.Fatalf("сравнение: %+v", comparison)
	}
	git(t, project, "rm", "-q", "--cached", "plan/scenes.json")
	git(t, project, "commit", "-qm", "Без сценария")
	comparison, err = CompareScenario(ctx, project, "HEAD")
	if err != nil || !comparison.Missing {
		t.Fatalf("в точке нет сценария: %+v %v", comparison, err)
	}
}
