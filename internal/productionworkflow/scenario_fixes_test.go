package productionworkflow

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/providers"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
)

// blockedScenarioFix — подставной отказ агента с правкой одного свойства плана M03.
const blockedScenarioFix = `{"schemaVersion":1,"stage":"blocked","reason":"Состояние расходится с действием.","problems":[{"phase":"before","entity":"boat","property":"dirt","conflict":"Нужна сухая поверхность.","fix":"сухая"}]}`

// scenarioFixFile читает байты конкретного файла, чтобы отличить сохранённую пользователем
// версию от перезаписи или пересериализации при отказе.
func scenarioFixFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestScenarioFixPreservesLateSave завершает обычное сохранение страницы «Сценарий» после
// первичной проверки отказа. Старое исправление не имеет права переписать его результат.
func TestScenarioFixPreservesLateSave(t *testing.T) {
	run := ownRun(t)
	stored := refuse(t, run, "M03", blockedScenarioFix)
	registry := filepath.Join(run.project, "plan", "scenes.json")
	proposal := run.workflow.store.Path(run.project, "M03")
	originalProposal := scenarioFixFile(t, proposal)
	draft := mustParse(t, scenarioFixFile(t, registry))
	scenes, _ := dynvalue.AsArray(dynvalue.Get(draft, "scenes"))
	for _, scene := range scenes {
		if dynvalue.Get(scene, "id") == "M03" {
			scene.(*dynvalue.Object).Set("state_changes", mustParse(t, []byte(`{"before":{"boat":{"dirt":"Свежая правка пользователя"}}}`)))
		}
	}
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(run.local)}
	impact, err := saver.SaveImpact(run.project, draft)
	if err != nil {
		t.Fatal(err)
	}
	var late []byte
	previous := beforeScenarioFixPublish
	t.Cleanup(func() { beforeScenarioFixPublish = previous })
	beforeScenarioFixPublish = func(project string) error {
		if _, err := saver.SaveScenesWithMode(project, draft, scenesave.ModeProduction, impact.ProductionVersion); err != nil {
			return err
		}
		late = scenarioFixFile(t, registry)
		return nil
	}

	_, err = run.workflow.FixScenario(run.project, "M03", "", stored.ID())
	if len(late) == 0 {
		t.Fatalf("позднее сохранение не произошло: %v", err)
	}
	if !bytes.Equal(late, scenarioFixFile(t, registry)) {
		t.Fatalf("исправление затёрло позднее сохранение: %v", err)
	}
	if err == nil || err.Error() != textProposalStale {
		t.Fatalf("ожидался отказ по устаревшему предложению: %v", err)
	}
	if !bytes.Equal(originalProposal, scenarioFixFile(t, proposal)) {
		t.Fatal("устаревший отказ был закрыт")
	}
}

// TestScenarioFixRollsBackWhenDiscardFails запрещает создать временный файл только в каталоге
// предложения. Записанные ранее в этой публикации сцены восстанавливаются, отказ можно повторить.
func TestScenarioFixRollsBackWhenDiscardFails(t *testing.T) {
	run := ownRun(t)
	// В соседнем плане лодки нет. Как в редакторе, оставляем его принятым
	// после смены состава и начинаем новую попытку с этой постановкой.
	draft := mustParse(t, scenarioFixFile(t, filepath.Join(run.project, "plan/scenes.json")))
	neighbor := dynvalue.GetPath(draft, "scenes", "1").(*dynvalue.Object)
	neighbor.Set("references", mustParse(t, []byte(`["mira","lev"]`)))
	neighbor.Set("continuity", "")
	neighbor.Set("state_changes", dynvalue.NewObject())
	neighbor.Value("card").(*dynvalue.Object).Set("primary_reference", "mira")
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(run.local)}
	impact, err := saver.SaveImpact(run.project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saver.SaveScenesWithMode(run.project, draft, scenesave.ModeKeep, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	c, err := ReadContext(run.project, "M02", "")
	if err != nil {
		t.Fatal(err)
	}
	seconds := math.Floor(c.Window) + 1
	if _, err = run.workflow.SaveOwn(t.Context(), OwnInput{Project: run.project, Shot: "M02", Stage: "description", Description: "Мира и Лев.", RequestSeconds: seconds, Keyframes: ownFrames(1, seconds)}); err != nil {
		t.Fatal(err)
	}
	checkNeighbor := func() {
		t.Helper()
		scenes := mustParse(t, scenarioFixFile(t, filepath.Join(run.project, "plan/scenes.json")))
		state, err := acceptance.Compute(run.project, scenes)
		if err != nil || state.Accepted["M02"] != acceptance.Completed {
			t.Fatalf("приёмка M02: %v, %v", state.Accepted["M02"], err)
		}
		active, err := ReadContext(run.project, "M02", filepath.Join(run.project, "plan/batches/M02-attempt-01"))
		if err != nil || active.SceneChanged {
			t.Fatalf("устарела попытка M02: %v", err)
		}
	}
	checkNeighbor()
	stored := refuse(t, run, "M01", `{"schemaVersion":1,"stage":"blocked","reason":"Лодка грязная.","problems":[{"phase":"after","entity":"boat","property":"dirt","conflict":"Лодка в конце в иле.","fix":"в иле"}]}`)
	before := treeBytes(t, run.project)
	registry := filepath.Join(run.project, "plan", "scenes.json")
	proposal := run.workflow.store.Path(run.project, "M01")
	originalScenes := scenarioFixFile(t, registry)
	originalProposal := scenarioFixFile(t, proposal)
	dir := filepath.Dir(proposal)
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	probe, err := os.CreateTemp(dir, ".permission-probe-")
	if err == nil {
		probe.Close()
		os.Remove(probe.Name())
		t.Skip("файловая система разрешает запись в каталог без права записи")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("не удалось ограничить запись в каталог отказа: %v", err)
	}

	_, err = run.workflow.FixScenario(run.project, "M01", "", stored.ID())
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("ожидался отказ записи отметки: %v", err)
	}
	if !bytes.Equal(originalProposal, scenarioFixFile(t, proposal)) {
		t.Fatal("при сбое изменилась запись отказа")
	}
	if !bytes.Equal(originalScenes, scenarioFixFile(t, registry)) {
		t.Fatal("сценарий изменён после сбоя записи отметки")
	}
	if !reflect.DeepEqual(before, treeBytes(t, run.project)) {
		t.Fatal("не восстановлены документы и попытки после ошибки записи отказа")
	}
	if scenarioapply.NewStore(run.local).Pending(run.project) {
		t.Fatal("успешный откат оставил незавершённый журнал")
	}

	if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if _, err := run.workflow.FixScenario(run.project, "M01", "", stored.ID()); err != nil {
		t.Fatalf("повтор после исправления доступа: %v", err)
	}
	if bytes.Equal(originalScenes, scenarioFixFile(t, registry)) || run.workflow.store.Read(run.project, "M01") != nil {
		t.Fatal("повтор не опубликовал сценарий и закрытие отказа")
	}
	checkNeighbor()
}

// refuse запускает описание плана shot и завершает задание ответом result; возвращает запись.
func refuse(t *testing.T, run *goldenRun, shot, result string) *Stored {
	t.Helper()
	if _, err := run.workflow.Start(context.Background(), StartInput{Project: run.project, Shot: shot, Action: "prepare"}); err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	job.Result, job.Status = result, "completed"
	code := 0
	job.ExitCode = &code
	if _, err := run.workflow.View(run.project, shot, ""); err != nil {
		t.Fatal(err)
	}
	return run.workflow.store.Read(run.project, shot)
}

// TestScenarioFixesRejectsChangedInputs сохраняет отказ и свежие данные при прямом вызове
// исправления по старому снимку. Локальный каталог также участвует в проверке без запроса к сервису.
func TestScenarioFixesRejectsChangedInputs(t *testing.T) {
	for _, change := range []string{"scenario", "catalogue", "catalogue-unavailable"} {
		t.Run(change, func(t *testing.T) {
			run := ownRun(t)
			blocked := `{"schemaVersion":1,"stage":"blocked","reason":"Состояние расходится с действием.","problems":[{"phase":"before","entity":"boat","property":"dirt","conflict":"Нужна сухая поверхность.","fix":"сухая"}]}`
			stored := refuse(t, run, "M03", blocked)
			wantError := textProposalStale
			switch change {
			case "scenario":
				registry, err := readJSON(filepath.Join(run.project, "plan", "scenes.json"))
				if err != nil {
					t.Fatal(err)
				}
				scenes, _ := dynvalue.AsArray(dynvalue.Get(registry, "scenes"))
				for _, scene := range scenes {
					if dynvalue.Get(scene, "id") == "M03" {
						scene.(*dynvalue.Object).Set("state_changes", mustParse(t, []byte(`{"before":{"boat":{"dirt":"свежая правка пользователя"}}}`)))
					}
				}
				if err := writeProjectJSON(filepath.Join(run.project, "plan", "scenes.json"), registry); err != nil {
					t.Fatal(err)
				}
			case "catalogue":
				for _, command := range videoCmds {
					run.config.CapabilityProblems = append(run.config.CapabilityProblems, providers.CatalogProblem{Command: command, Message: "Модель недоступна."})
				}
				if _, err := run.workflow.options.Catalog.Read(context.Background(), run.project, "test", "video"); err != nil {
					t.Fatal(err)
				}
			case "catalogue-unavailable":
				run.workflow.options.Catalog = &providers.Catalogs{}
				wantError = "Локальные объявления модели пока неизвестны: обновите возможности провайдера."
			}
			before, localBefore := treeBytes(t, run.project), treeBytes(t, run.local)
			if _, err := run.workflow.FixScenario(run.project, "M03", "", stored.ID()); err == nil || err.Error() != wantError {
				t.Fatalf("исправление по изменённому входу: %v", err)
			}
			if !reflect.DeepEqual(before, treeBytes(t, run.project)) || !reflect.DeepEqual(localBefore, treeBytes(t, run.local)) {
				t.Fatal("отказ изменил проект или сохранённое предложение")
			}
		})
	}
}

// TestScenarioFixes — отказ описания со списком противоречий: контекст описания несёт источники
// значений врезок; приложение дополняет противоречия текущим значением и источником, «Исправить
// сценарий» пишет предложенное значение в state_changes плана и отклоняет отказ. Правка, задевающая
// принятый план, и неверная форма списка отклоняются.
func TestScenarioFixes(t *testing.T) {
	run := ownRun(t)
	blocked := `{"schemaVersion":1,"stage":"blocked","reason":"Лодка на первом кадре сухая по действию.","problems":[` +
		`{"phase":"before","entity":"boat","property":"dirt","conflict":"«с каплями воды» из M01 против сухой лодки в действии.","fix":"сухая"},` +
		`{"field":"camera","conflict":"Камера не видит лодку."},` +
		`{"field":"viewpoint","conflict":"Причал по точке съёмки под нижним краем кадра."}]}`
	stored := refuse(t, run, "M03", blocked)
	if sources := dynvalue.GetPath(mustParse(t, []byte(run.agents.starts[0].Context)), "stateSources", "before", "boat", "dirt"); sources != "M01.after" {
		t.Fatalf("источник значения в контексте: %v", sources)
	}
	proposal := stored.Proposal()
	problems, _ := dynvalue.AsArray(proposal.Value("problems"))
	if proposal.Value("status") != "invalid" || proposal.Value("refused") != true || len(problems) != 3 ||
		proposal.Value("agentText") != "Лодка на первом кадре сухая по действию." {
		t.Fatalf("отказ: %s", dynvalue.Stringify(proposal))
	}
	first := problems[0]
	if dynvalue.Get(first, "current") != "с каплями воды" || dynvalue.GetPath(first, "source", "shot") != "M01" ||
		dynvalue.GetPath(first, "source", "phase") != "after" || dynvalue.Get(first, "entityName") == "" || dynvalue.Get(first, "propertyLabel") == "" {
		t.Fatalf("противоречие: %s", dynvalue.Stringify(first))
	}
	if _, err := run.workflow.FixScenario(run.project, "M03", "", stored.ID()); err != nil {
		t.Fatal(err)
	}
	registry, err := readJSON(filepath.Join(run.project, "plan", "scenes.json"))
	if err != nil {
		t.Fatal(err)
	}
	scenes, _ := dynvalue.AsArray(dynvalue.Get(registry, "scenes"))
	if got := dynvalue.GetPath(scenes[2], "state_changes", "before", "boat", "dirt"); got != "сухая" {
		t.Fatalf("исправление в сценарии: %v", got)
	}
	if run.workflow.store.Read(run.project, "M03") != nil {
		t.Fatal("отказ не отклонён")
	}
	if _, err := run.workflow.FixScenario(run.project, "M03", "", stored.ID()); err == nil || err.Error() != textFixUnavailable {
		t.Fatalf("повторное исправление: %v", err)
	}

	// Итог M01 наследует принятый M02 (state_from M01): такая правка в производстве не вносится.
	touching := `{"schemaVersion":1,"stage":"blocked","reason":"Лодка грязная.","problems":[` +
		`{"phase":"after","entity":"boat","property":"dirt","conflict":"Лодка в конце в иле.","fix":"в иле"}]}`
	stored = refuse(t, run, "M01", touching)
	if _, err := run.workflow.FixScenario(run.project, "M01", "", stored.ID()); err == nil || err.Error() != textFixTouchesAccepted([]string{"M02"}) {
		t.Fatalf("правка, задевающая принятый план: %v", err)
	}
	if run.workflow.store.Read(run.project, "M01") == nil {
		t.Fatal("отказ отклонён без исправления")
	}

	// Неверная форма: свойство не из словаря кастинга.
	stored = refuse(t, run, "M04", `{"schemaVersion":1,"stage":"blocked","reason":"Нет.","problems":[{"phase":"before","entity":"boat","property":"color","conflict":"x","fix":"y"}]}`)
	if stored.Proposal().Value("message") != textBlockedInvalid || stored.Proposal().Value("refused") == true {
		t.Fatalf("неверная форма: %s", dynvalue.Stringify(stored.Proposal()))
	}
}
