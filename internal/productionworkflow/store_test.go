package productionworkflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaproviders"
	"songframe/internal/mediatest"
	"songframe/internal/providers"
	"songframe/internal/tools"
)

// Задание может завершиться между показом плана и отказом от предложения.
// До Discard не вызываем View, иначе статус обновит сам просмотр.
func TestDiscardAfterJobFailureWithoutView(t *testing.T) {
	run := ownRun(t)
	if _, err := run.workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M02", Action: "prepare"}); err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	code := 1
	job.Status, job.ExitCode = "failed", &code
	stored := run.workflow.store.Read(run.project, "M02")
	if stored == nil || stored.Status() != "running" {
		t.Fatal("до отклонения ожидалась запись выполняющегося задания")
	}
	if _, err := run.workflow.Discard(run.project, "M02", "", stored.ID()); err != nil {
		t.Fatal(err)
	}
	if run.workflow.store.Read(run.project, "M02") != nil {
		t.Fatal("отклонённое предложение всё ещё доступно")
	}
}

// TestProposalSurvivesProjectCopy проверяет перенос предложения без истории заданий.
// Описание сохраняется сразу, но применить его можно только после сверки модели.
// Импортированные опоры живут в проекте до применения или отклонения даже без исходных файлов.
func TestProposalSurvivesProjectCopy(t *testing.T) {
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image, mediaproviders.Video},
		Paid: true, DefaultImageResolution: "2k", LipSync: &mediaproviders.LipSync{Min: 5, Max: 30}}))
	t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
	t.Cleanup(mediaadapters.Register(mediatest.ID, testRules{Service: &mediatest.Service{Dir: t.TempDir()}}))
	var file struct {
		Blobs     map[string]string `json:"blobs"`
		Scenarios []struct {
			Name  string      `json:"name"`
			Steps []applyStep `json:"steps"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(golden.ReadFile(t, "production-workflow-apply", "cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	var steps []applyStep
	for _, scenario := range file.Scenarios {
		if scenario.Name == "apply-chain" {
			steps = scenario.Steps
		}
	}
	// Настройки проекта, подготовка описания M01 и ответ агента — первые шаги сценария apply-chain.
	if len(steps) < 3 || steps[0].Op != "write" || steps[1].Op != "start" || steps[2].Op != "finish" {
		t.Fatal("сценарий apply-chain эталона изменился")
	}
	original := &applyRun{goldenRun: newRun(t, filepath.Join(root, "checks-base", "project"), file.Blobs), config: applyConfig{ScenarioApproved: true}}
	original.goldenRun.workflow = original.create()
	for _, step := range steps[:3] {
		if _, err := original.execute(t, step); err != nil {
			t.Fatal(err)
		}
	}
	// Ответ задания становится готовым предложением при показе плана на исходной машине.
	id := readyProposal(t, original, "", "description")
	description, _ := dynvalue.Get(mustParse(t, []byte(original.agents.last(t).Result)), "description").(string)
	if id == "" || description == "" {
		t.Fatal("нет идентификатора предложения или исходного описания агента")
	}
	before := treeBytes(t, original.project)
	ctx := context.Background()

	// Сверяем одно и то же предложение без нового задания. Чтение и отказ Apply
	// должны оставить все файлы копии такими же, как перед переносом.
	first := relocate(t, original)
	checkDescription := func(label string, stale bool) {
		t.Helper()
		calls := len(first.calls)
		pending, ok := first.workflow.PendingProposals(first.project)["M01"]
		if !ok {
			t.Fatalf("%s: предложение исчезло из сводки", label)
		}
		view, err := first.workflow.View(first.project, "M01", "")
		if err != nil {
			t.Fatal(err)
		}
		proposal := mustParse(t, view.Proposal)
		for source, value := range map[string]any{"сводка": mustParse(t, pending.Value), "окно": proposal} {
			if dynvalue.Get(value, "stage") != "description" || dynvalue.Get(value, "status") != "ready" ||
				dynvalue.Get(value, "stale") != stale {
				t.Fatalf("%s, %s: ожидалось готовое описание со stale=%t, получено %s", label, source, stale, dynvalue.Stringify(value))
			}
		}
		if dynvalue.Get(proposal, "id") != id || dynvalue.GetPath(proposal, "after", "description") != description {
			t.Fatalf("%s: при переносе изменилось предложение", label)
		}
		if stale {
			if _, err := first.workflow.Apply(ctx, first.project, "M01", "", id); err == nil || err.Error() != TextApplyUnavailable {
				t.Fatalf("%s: ожидался отказ применения, получено %v", label, err)
			}
		}
		if len(first.calls) != calls || len(first.agents.starts) != 0 {
			t.Fatalf("%s: при проверке предложения запущен инструмент или агент", label)
		}
		if !reflect.DeepEqual(before, treeBytes(t, first.project)) {
			t.Fatalf("%s: файлы копии отличаются от исходного проекта", label)
		}
	}
	checkDescription("каталог неизвестен", true)

	// Обновляем локальный каталог обычным чтением. В ответе подставного
	// провайдера меняем только имя модели, затем возвращаем исходное.
	catalog := first.workflow.options.Catalog.(*providers.Catalogs)
	refresh := func() {
		t.Helper()
		if _, err := catalog.Read(ctx, first.project, mediatest.ID, mediaproviders.Video); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	checkDescription("модель совпадает", false)
	catalog.Run = func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		result, err := first.runTool(ctx, project, name, args)
		result.Stdout = strings.ReplaceAll(result.Stdout, `"test-video"`, `"other-video"`)
		return result, err
	}
	refresh()
	checkDescription("модель изменилась", true)
	catalog.Run = first.runTool
	refresh()
	if readyProposal(t, first, "", "description") != id {
		t.Fatal("после возврата исходной модели сменилось предложение")
	}
	if _, err := first.workflow.Apply(ctx, first.project, "M01", "", id); err != nil {
		t.Fatal(err)
	}
	packageDir := filepath.Join(first.project, "plan", "batches", "M01-attempt-01")
	if data, err := os.ReadFile(filepath.Join(packageDir, "description.md")); err != nil || string(data) != description+"\n" {
		t.Fatalf("в попытке нет исходного описания: %v, %q", err, data)
	}
	if stored := (Store{}).Read(first.project, "M01"); stored == nil || stored.ID() != id || stored.Status() != "applied" {
		t.Fatal("перенесённое описание не отмечено применённым")
	}
	if len(first.agents.starts) != 0 {
		t.Fatal("применение описания повторно запустило агента")
	}
	runTool(t, first.project, "shot_workflow", "decide", "--dir", packageDir, "--verdict", "approve")

	// Опоры импортируются из файлов вне проекта и копируются в него.
	incoming := t.TempDir()
	boat, err := os.ReadFile(filepath.Join(first.project, "source", "vehicles", "boat.png"))
	if err != nil {
		t.Fatal(err)
	}
	images := []FrameCandidate{{ID: "K01", Path: filepath.Join(incoming, "first.png")}, {ID: "K02", Path: filepath.Join(incoming, "last.PNG")}}
	for _, image := range images {
		if err := os.WriteFile(image.Path, boat, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := first.workflow.ImportFrames(first.project, "M01", packageDir, images); err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile(Store{}.Path(first.project, "M01"))
	if err != nil {
		t.Fatal(err)
	}
	for _, foreign := range []string{first.project, incoming, `"project"`} {
		if strings.Contains(string(record), foreign) {
			t.Fatalf("запись зависит от места проекта или исходных файлов (%s):\n%s", foreign, record)
		}
	}
	for _, path := range []string{`"path": "plan/batches/proposals/M01/K01.png"`, `"plan/batches/proposals/M01/K02.png": "`, `"target": "plan/batches/M01-attempt-01"`} {
		if !strings.Contains(string(record), path) {
			t.Fatalf("в записи нет %s:\n%s", path, record)
		}
	}
	if err := os.RemoveAll(incoming); err != nil {
		t.Fatal(err)
	}

	// Готовые опоры видны и применяются во второй копии; копии кандидатов после применения убраны.
	second := relocate(t, first)
	secondPackage := filepath.Join(second.project, "plan", "batches", "M01-attempt-01")
	id = readyProposal(t, second, secondPackage, "frames")
	if _, err := second.workflow.Apply(ctx, second.project, "M01", secondPackage, id); err != nil {
		t.Fatal(err)
	}
	workflow, ok := dynvalue.ReadJSONFile(filepath.Join(secondPackage, "workflow.json"))
	if !ok {
		t.Fatal("нет workflow.json пакета")
	}
	keyframes, _ := dynvalue.AsArray(dynvalue.Get(workflow, "keyframes"))
	if len(keyframes) != 2 || dynvalue.Get(keyframes[0], "path") != "frames/K01.png" || dynvalue.Get(keyframes[1], "path") != "frames/K02.png" {
		t.Fatalf("кандидаты не зарегистрированы в пакете: %s", dynvalue.Stringify(keyframes))
	}
	if dynvalue.Exists(Store{}.CopiesDir(second.project, "M01")) {
		t.Fatal("копии кандидатов остались после применения")
	}
	if stored := (Store{}).Read(second.project, "M01"); stored == nil || stored.Status() != "applied" {
		t.Fatal("запись не отмечена применённой")
	}

	// Отклонение в первой копии тоже убирает копии кандидатов.
	if _, err := first.workflow.Discard(first.project, "M01", packageDir, id); err != nil {
		t.Fatal(err)
	}
	if dynvalue.Exists(Store{}.CopiesDir(first.project, "M01")) {
		t.Fatal("копии кандидатов остались после отклонения")
	}
	if (Store{}).Read(first.project, "M01") != nil {
		t.Fatal("отклонённое предложение читается")
	}
	if !reflect.DeepEqual(before, treeBytes(t, original.project)) {
		t.Fatal("работа с копиями изменила исходный проект")
	}
}

// relocate — копия проекта прогона в новой папке с пустым каталогом состояния, новым менеджером
// агентов без истории и новым проходом (другая машина или перенесённая папка проекта).
func relocate(t *testing.T, from *applyRun) *applyRun {
	t.Helper()
	run := &applyRun{goldenRun: newRun(t, from.project, from.blobs), config: applyConfig{ScenarioApproved: true}}
	run.goldenRun.workflow = run.create()
	return run
}

// readyProposal — ID готового неустаревшего предложения этапа stage в виде плана M01.
func readyProposal(t *testing.T, run *applyRun, packageDir, stage string) string {
	t.Helper()
	view, err := run.workflow.View(run.project, "M01", packageDir)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := dynvalue.Parse(view.Proposal)
	if err != nil {
		t.Fatal(err)
	}
	if dynvalue.Get(proposal, "status") != "ready" || dynvalue.Get(proposal, "stale") != false || dynvalue.Get(proposal, "stage") != stage {
		t.Fatalf("предложение в копии проекта: %s", view.Proposal)
	}
	images, _ := dynvalue.AsArray(dynvalue.GetPath(proposal, "after", "images"))
	for _, image := range images {
		if path, _ := dynvalue.Get(image, "path").(string); !strings.HasPrefix(path, Store{}.CopiesDir(run.project, "M01")+string(filepath.Separator)) {
			t.Fatalf("кандидат вне папки копий проекта: %s", path)
		}
	}
	id, _ := dynvalue.Get(proposal, "id").(string)
	return id
}

// runTool — прямой вызов инструмента комплекса с проверкой кода завершения.
func runTool(t *testing.T, project, name string, args ...string) {
	t.Helper()
	result, err := tools.RunContext(context.Background(), project, name, args)
	if err != nil {
		t.Fatal(err)
	}
	if result.Code == nil || *result.Code != 0 {
		t.Fatalf("%s: %s%s", name, result.Stderr, result.Stdout)
	}
}

// Запись с путём вне проекта не пишется, а запись с абсолютным путём на диске не читается: место
// записи и пути от проекта — единственный формат.
func TestStorePathsStayInsideProject(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "plan", "batches", "M01-attempt-01"), 0o755); err != nil {
		t.Fatal(err)
	}
	stored := &Stored{Tree: dynvalue.NewObject()}
	stored.Tree.Set("proposal", proposalTree("id", "", "frames", "[]"))
	stored.Tree.Set("packageDir", filepath.Join(project, "plan", "batches", "M01-attempt-01"))
	stored.Tree.Set("target", filepath.Join(project, "plan", "batches", "M01-attempt-01"))
	stored.Tree.Set("hashes", dynvalue.NewObject())
	stored.Tree.Set("rules", Rules{Project: project, Stage: "frames"}.Tree())
	outside := dynvalue.NewObject()
	outside.Set(filepath.Join(t.TempDir(), "K01.png"), "0")
	stored.Tree.Set("imageHashes", outside)
	if err := (Store{}).Write(project, "M01", stored); err == nil {
		t.Fatal("записан путь вне проекта")
	}
	stored.Tree.Delete("imageHashes")
	if err := (Store{}).Write(project, "M01", stored); err != nil {
		t.Fatal(err)
	}
	if err := (Store{}).Write(project, "../M01", stored); err == nil {
		t.Fatal("записан файл вне папки предложений")
	}
	read := (Store{}).Read(project, "M01")
	if read == nil || read.Target() != filepath.Join(project, "plan", "batches", "M01-attempt-01") || read.Rules().Project != project {
		t.Fatal("запись не прочитана с абсолютными путями")
	}
	value, _ := dynvalue.ReadJSONFile(Store{}.Path(project, "M01"))
	value.(*dynvalue.Object).Set("target", filepath.Join(project, "plan", "batches", "M01-attempt-01"))
	if err := writeJSON(Store{}.Path(project, "M01"), value); err != nil {
		t.Fatal(err)
	}
	if (Store{}).Read(project, "M01") != nil {
		t.Fatal("прочитана запись с абсолютным путём")
	}
}
