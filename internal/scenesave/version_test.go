package scenesave

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
)

// testSaveVersion получает свежую версию без оценки: эталоны отдельно проверяют raw Impact
// и ошибки невалидного сохранения, которое интерфейс обычно останавливает ещё до подтверждения.
func testSaveVersion(t *testing.T, project string, input any, kind string) string {
	t.Helper()
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	paths, err := saveVersionPaths(project, kind)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := projectfs.SnapshotProjectIncluding(project, paths.includes)
	if err != nil {
		t.Fatal(err)
	}
	return saveVersion(snapshot, paths, kind, input)
}

// versionDraft меняет действие первого плана, сохраняя уже валидные границы частей
// синтетического mini-state-keep. Черновик пригоден и для оценки, и для свежего повтора.
func versionDraft(t *testing.T, project string) any {
	t.Helper()
	registry := readScenes(t, project)
	first := registry["scenes"].([]any)[0].(map[string]any)
	first["action"] = first["action"].(string) + " Правка."
	return castInput(t, registry)
}

// versionSaver подключает временный журнал для транспортных регрессий сохранения.
func versionSaver(t *testing.T) Saver {
	t.Helper()
	return Saver{Journal: scenarioapply.NewStore(t.TempDir())}
}

// versionPut меняет один синтетический вход. Тесты сверяют дерево уже после внешней правки:
// отказ старого подтверждения не должен отменять новое производство.
func versionPut(t *testing.T, project, name, data string) {
	t.Helper()
	file := filepath.Join(project, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertVersionRefused требует именно отказ просроченного решения без изменений проекта.
func assertVersionRefused(t *testing.T, project string, before map[string][]byte, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "выбор по планам нужно подтвердить заново") {
		t.Fatalf("ожидался отказ версии: %v", err)
	}
	assertPublicationTree(t, project, before)
}

// TestSaveVersionEmptyOrOtherInput требует явную версию и связывает её с видом редактора
// и черновиком, а не только со списком затронутых планов.
func TestSaveVersionEmptyOrOtherInput(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if impact.ProductionVersion == "" {
		t.Fatal("оценка не выдала версию")
	}
	before := treeFiles(t, project)
	_, err = saver.SaveScenesKeeping(project, draft, nil, "")
	assertVersionRefused(t, project, before, err)
	other := dynvalue.DeepClone(draft)
	list, _ := dynvalue.AsArray(dynvalue.Get(other, "scenes"))
	list[0].(*dynvalue.Object).Set("action", "Другая правка.")
	_, err = saver.SaveScenesKeeping(project, other, nil, impact.ProductionVersion)
	assertVersionRefused(t, project, before, err)
	castDraft := castInput(t, readCastDocument(t, project))
	_, err = saver.SaveCastKeeping(project, castDraft, nil, impact.ProductionVersion)
	assertVersionRefused(t, project, before, err)
}

// TestSaveVersionWorkflowChanges охватывает появление, исчезновение и изменение пакета
// после оценки. Старая версия отклоняется прежде переноса приёмки или подготовки stage.
func TestSaveVersionWorkflowChanges(t *testing.T) {
	cases := map[string]func(*testing.T, string){
		"добавлен": func(t *testing.T, root string) {
			versionPut(t, root, "plan/batches/new-attempt/workflow.json", `{"shot":"M01","stage":"prompt_review","keyframes":[]}`)
		},
		"удалён": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "plan/batches/M02-attempt-01/workflow.json")); err != nil {
				t.Fatal(err)
			}
		},
		"изменён": func(t *testing.T, root string) {
			versionPut(t, root, "plan/awaiting/M03-attempt-01/workflow.json", `{"shot":"M03","stage":"accepted","keyframes":[]}`)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			project := castCase(t)
			saver := versionSaver(t)
			draft := versionDraft(t, project)
			impact, err := saver.SaveImpact(project, draft)
			if err != nil {
				t.Fatal(err)
			}
			change(t, project)
			before := treeFiles(t, project)
			_, err = saver.SaveScenesKeeping(project, draft, []string{"M01"}, impact.ProductionVersion)
			assertVersionRefused(t, project, before, err)
		})
	}
}

// TestSaveVersionAttemptBecomesAccepted связывает выбор о непринятой попытке с её прежним
// смыслом: принятое после оценки видео нельзя незаметно перенести по тому же keep.
func TestSaveVersionAttemptBecomesAccepted(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	if err := os.RemoveAll(filepath.Join(project, "assets/shots/M01")); err != nil {
		t.Fatal(err)
	}
	versionPut(t, project, "plan/batches/M01-attempt-01/workflow.json", `{"shot":"M01","stage":"prompt_review","keyframes":[]}`)
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	versionPut(t, project, "assets/shots/M01/manifest.json", `{"schema_version":1,"shot":"M01","accepted_edit":{"video":{"path":"video.mp4"}}}`)
	versionPut(t, project, "assets/shots/M01/video.mp4", "новое принятое видео")
	versionPut(t, project, "plan/batches/M01-attempt-01/workflow.json", `{"shot":"M01","stage":"accepted","keyframes":[]}`)
	before := treeFiles(t, project)
	_, err = saver.SaveScenesKeeping(project, draft, []string{"M01"}, impact.ProductionVersion)
	assertVersionRefused(t, project, before, err)
}

// TestSaveVersionReplacedKitWithSameState не сводит версию к State/Accepted: замена байтов
// принятого комплекта при том же completed также требует нового решения.
func TestSaveVersionReplacedKitWithSameState(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	states, err := production.ShotStates(project)
	if err != nil {
		t.Fatal(err)
	}
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	versionPut(t, project, "assets/shots/M01/video.mp4", "другой комплект в том же состоянии")
	after, err := production.ShotStates(project)
	if err != nil {
		t.Fatal(err)
	}
	if states["M01"] != after["M01"] {
		t.Fatalf("тест поменял видимое состояние: %v -> %v", states["M01"], after["M01"])
	}
	before := treeFiles(t, project)
	_, err = saver.SaveScenesKeeping(project, draft, []string{"M01"}, impact.ProductionVersion)
	assertVersionRefused(t, project, before, err)
	fresh, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saver.SaveScenesKeeping(project, draft, []string{"M01"}, fresh.ProductionVersion); err != nil {
		t.Fatalf("свежая оценка не позволила повтор: %v", err)
	}
}

// TestSaveVersionEmptyCastImpactStillProtectsAutomaticKeep связывает автоматический перенос
// неучаствующей сущности с версией производства, даже когда окно не показывает ни одного плана.
func TestSaveVersionEmptyCastImpactStillProtectsAutomaticKeep(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	document := readCastDocument(t, project)
	addLamp(document, map[string]any{"condition": "горит"})
	draft := castInput(t, document)
	impact, err := saver.CastSaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(impact.Shots) != 0 || impact.ProductionVersion == "" {
		t.Fatalf("ожидалась пустая оценка с версией: %+v", impact)
	}
	versionPut(t, project, "plan/batches/M02-attempt-01/workflow.json", `{"shot":"M02","stage":"accepted","keyframes":[]}`)
	before := treeFiles(t, project)
	_, err = saver.SaveCastKeeping(project, draft, nil, impact.ProductionVersion)
	assertVersionRefused(t, project, before, err)
	fresh, err := saver.CastSaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saver.SaveCastKeeping(project, draft, nil, fresh.ProductionVersion); err != nil {
		t.Fatalf("свежий автоматический keep: %v", err)
	}
}

// TestSaveVersionIgnoresUnrelatedViewsAndArchive оставляет версию актуальной при обновлении
// производных карточек, README, логов и архивных материалов, не участвующих в ShotStates/keep.
func TestSaveVersionIgnoresUnrelatedViewsAndArchive(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ROADMAP.md", "plan/storyboard.md", "plan/animatic/cards/M01.png", "assets/shots/M01/README.md", "assets/shots/M01/revisions/old/previous-manifest.json", "plan/batches/proposals/workflow.json", "plan/batches/M02-attempt-01/run.log", "plan/batches/M02-attempt-01/requests/old/request.json", "assets/replaced/old/video.mp4"} {
		versionPut(t, project, name, "не вход оценки")
	}
	fresh, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ProductionVersion != impact.ProductionVersion {
		t.Fatal("производное представление отменило оценку")
	}
	if _, err = saver.SaveScenesKeeping(project, draft, nil, impact.ProductionVersion); err != nil {
		t.Fatalf("посторонний файл запретил сохранение: %v", err)
	}
}

// TestSaveVersionCanonicalInput сохраняет связь с содержанием черновика независимо от
// порядка ключей. Raw Impact при этом остаётся прежним JSON без transport productionVersion.
func TestSaveVersionCanonicalInput(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	var unordered map[string]any
	if err := json.Unmarshal(dynvalue.Raw(draft), &unordered); err != nil {
		t.Fatal(err)
	}
	reordered := castInput(t, unordered)
	fresh, err := saver.SaveImpact(project, reordered)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ProductionVersion != impact.ProductionVersion {
		t.Fatal("порядок ключей отменил версию")
	}
	raw, err := SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "productionVersion") {
		t.Fatal("версия попала во внутренний Impact")
	}
}

// TestSaveVersionRealInputs охватывает другие канонические и производственные входы,
// включая timing, метаданные приёмки, выбранный revision и материалы активного запроса.
func TestSaveVersionRealInputs(t *testing.T) {
	for _, name := range []string{"plan/project.json", "plan/scenes.json", "plan/cast.json", "source/manifest.json", "plan/audio/timing.json", "plan/production-status.json", "assets/shots/M02/manifest.json", "assets/shots/M01/revisions/current/video.mp4", "plan/batches/M02-attempt-01/video-prompt.txt", "plan/batches/M02-attempt-01/requests/current/attempt.json", "plan/batches/M02-attempt-01/requests/current/original.mp4"} {
		t.Run(name, func(t *testing.T) {
			project := castCase(t)
			saver := versionSaver(t)
			draft := versionDraft(t, project)
			workflow, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan/batches/M02-attempt-01/workflow.json"))
			if !ok {
				t.Fatal("нет workflow")
			}
			workflow.(*dynvalue.Object).Set("request_dir", "requests/current")
			versionPut(t, project, "plan/batches/M02-attempt-01/workflow.json", dynvalue.Stringify(workflow))
			versionPut(t, project, "plan/batches/M02-attempt-01/requests/current/request.json", `{"provider":"test","prompt":"prompt.txt","inputs":[]}`)
			versionPut(t, project, "plan/batches/M02-attempt-01/requests/current/attempt.json", `{"downloads":[]}`)
			manifest, ok := dynvalue.ReadJSONFile(filepath.Join(project, "assets/shots/M01/manifest.json"))
			if !ok {
				t.Fatal("нет manifest")
			}
			dynvalue.GetPath(manifest, "accepted_edit", "video").(*dynvalue.Object).Set("path", "revisions/current/video.mp4")
			versionPut(t, project, "assets/shots/M01/manifest.json", dynvalue.Stringify(manifest))
			versionPut(t, project, "assets/shots/M01/revisions/current/video.mp4", "текущий revision")
			impact, err := saver.SaveImpact(project, draft)
			if err != nil {
				t.Fatal(err)
			}
			versionPut(t, project, name, "новые байты входа")
			before := treeFiles(t, project)
			_, err = saver.SaveScenesKeeping(project, draft, nil, impact.ProductionVersion)
			assertVersionRefused(t, project, before, err)
		})
	}
}

// TestSaveVersionLateOriginalAppears проверяет окончательный Verify: после подготовки
// появляется новый оригинал активного запроса без изменения workflow или attempt.json.
func TestSaveVersionLateOriginalAppears(t *testing.T) {
	project := castCase(t)
	saver := versionSaver(t)
	draft := versionDraft(t, project)
	workflow, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan/batches/M02-attempt-01/workflow.json"))
	if !ok {
		t.Fatal("нет workflow")
	}
	workflow.(*dynvalue.Object).Set("request_dir", "requests/current")
	versionPut(t, project, "plan/batches/M02-attempt-01/workflow.json", dynvalue.Stringify(workflow))
	versionPut(t, project, "plan/batches/M02-attempt-01/requests/current/request.json", `{"provider":"test","prompt":"prompt.txt","inputs":[]}`)
	versionPut(t, project, "plan/batches/M02-attempt-01/requests/current/attempt.json", `{"downloads":[]}`)
	impact, err := saver.SaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	original := beforeSavePublish
	t.Cleanup(func() { beforeSavePublish = original })
	var afterOther map[string][]byte
	beforeSavePublish = func(root string) error {
		lock := projectfs.LockProject(root)
		defer lock.Unlock()
		versionPut(t, root, "plan/batches/M02-attempt-01/requests/current/original-3.mp4", "новый скачанный оригинал")
		lock.Changed()
		afterOther = treeFiles(t, root)
		return nil
	}
	if _, err := saver.SaveScenesKeeping(project, draft, nil, impact.ProductionVersion); err == nil || !strings.Contains(err.Error(), "Проект изменился") {
		t.Fatalf("окончательная сверка пропустила оригинал: %v", err)
	}
	if afterOther == nil {
		t.Fatal("поздняя публикация не выполнена")
	}
	assertPublicationTree(t, project, afterOther)
}
