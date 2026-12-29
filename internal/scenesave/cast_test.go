package scenesave

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/scenario"
)

// stateKeepProject копирует проект с принятыми M01 и M02 и попытками M02 и M03.
func stateKeepProject(t *testing.T) string {
	t.Helper()
	for _, item := range golden.Load(t, "scenario-scenes") {
		if item.Name == "mini-state-keep" {
			return item.CopyProject(t)
		}
	}
	t.Fatal("нет случая mini-state-keep")
	return ""
}

// castCase добавляет к сценарию изображения, наличие которых проверяет запись кастинга.
func castCase(t *testing.T) string {
	t.Helper()
	project := stateKeepProject(t)
	for _, image := range []string{"source/heroes/mira.png", "source/vehicles/boat.png"} {
		versionPut(t, project, image, "png")
	}
	return project
}

// readCastDocument читает plan/cast.json как обычные значения JSON для правки в тесте.
func readCastDocument(t *testing.T, project string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(project, "plan", "cast.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

// castInput — документ кастинга для записи.
func castInput(t *testing.T, document map[string]any) any {
	t.Helper()
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// setInitialState задаёт начальное состояние сущности id.
func setInitialState(t *testing.T, document map[string]any, id string, state map[string]any) {
	t.Helper()
	for _, entity := range document["entities"].([]any) {
		if entity.(map[string]any)["id"] == id {
			entity.(map[string]any)["initial_state"] = state
			return
		}
	}
	t.Fatalf("нет сущности %s", id)
}

// addLamp добавляет сущность, которой нет ни в одном плане реестра.
func addLamp(document map[string]any, state map[string]any) {
	document["entities"] = append(document["entities"].([]any), map[string]any{
		"id": "lamp", "kind": "prop", "name": "Фонарь", "short_name": "Фонарь", "role": "", "appearance": "",
		"images": []any{}, "initial_state": state,
	})
}

// impactIDs — коды планов оценки и их причины.
func impactIDs(t *testing.T, project string, input any) ([]string, map[string]string) {
	t.Helper()
	impact, err := CastSaveImpact(project, dynvalue.DeepClone(input))
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	reasons := map[string]string{}
	for _, shot := range impact.Shots {
		ids = append(ids, shot.ID)
		reasons[shot.ID] = shot.Reason
	}
	return ids, reasons
}

// current — отпечаток плана по сохранённым реестру и кастингу.
func current(t *testing.T, project, id string) string {
	t.Helper()
	value, _ := fingerprintsOf(project, readRegistry(project)).Value(id).(string)
	if value == "" {
		t.Fatalf("нет отпечатка %s", id)
	}
	return value
}

// packageFingerprint — scene_sha256 из workflow.json пакета.
func packageFingerprint(t *testing.T, project, folder string) string {
	t.Helper()
	workflow, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", filepath.FromSlash(folder), "workflow.json"))
	if !ok {
		t.Fatalf("%s: workflow.json не читается", folder)
	}
	return dynvalue.ToString(dynvalue.Get(workflow, "scene_sha256"))
}

// TestCastSaveKeepsShotsWithoutEntity: начальное состояние сущности, которой нет ни в одном плане,
// не попадает в выбор, а сохранение переносит принятие и пакеты всех планов на новые отпечатки.
func TestCastSaveKeepsShotsWithoutEntity(t *testing.T) {
	project := castCase(t)
	acceptedBefore := acceptedFingerprints(project)
	if acceptedBefore["M02"] != current(t, project, "M02") || acceptedBefore["M01"] != current(t, project, "M01") {
		t.Fatal("M01 и M02 должны быть приняты по текущей постановке")
	}
	packageBefore := packageFingerprint(t, project, "batches/M02-attempt-01")
	document := readCastDocument(t, project)
	addLamp(document, map[string]any{"condition": "горит"})
	input := castInput(t, document)
	if ids, _ := impactIDs(t, project, input); len(ids) != 0 {
		t.Fatalf("затронуты планы без сущности: %v", ids)
	}
	if _, err := SaveCastKeeping(project, input, nil); err != nil {
		t.Fatal(err)
	}
	accepted := acceptedFingerprints(project)
	for _, id := range []string{"M01", "M02"} {
		if now := current(t, project, id); accepted[id] != now || now == acceptedBefore[id] {
			t.Fatalf("%s: принят %q, текущий %q, прежний %q", id, accepted[id], now, acceptedBefore[id])
		}
	}
	if packageBefore != acceptedBefore["M02"] {
		t.Fatal("пакет M02 должен быть подготовлен по принятой постановке")
	}
	if got := packageFingerprint(t, project, "batches/M02-attempt-01"); got != current(t, project, "M02") {
		t.Fatalf("пакет M02 не перештампован: %q", got)
	}
	states, err := production.ShotStates(project)
	if err != nil {
		t.Fatal(err)
	}
	if !states["M02"].Accepted || states["M02"].State != production.StateCompleted {
		t.Fatalf("M02 после сохранения: %+v", states["M02"])
	}
}

// TestCastSaveChoiceForShotEntity: правка начального состояния сущности плана даёт выбор с её
// именем; без keep план получает «Постановка изменена», с keep остаётся принятым. План без
// сущности (M03 — производный от M01, где она есть) идёт в выбор с причиной своего источника.
func TestCastSaveChoiceForShotEntity(t *testing.T) {
	for _, keep := range [][]string{nil, {"M02"}} {
		project := castCase(t)
		document := readCastDocument(t, project)
		setInitialState(t, document, "boat", map[string]any{"position": "у берега"})
		input := castInput(t, document)
		ids, reasons := impactIDs(t, project, input)
		if !slices.Equal(ids, []string{"M01", "M02", "M03"}) {
			t.Fatalf("затронуты %v", ids)
		}
		if reasons["M02"] != textImpactCastState("Лодка «Чайка»") || reasons["M03"] != textImpactDerived("M01") {
			t.Fatalf("причины %v", reasons)
		}
		if _, err := SaveCastKeeping(project, input, keep); err != nil {
			t.Fatal(err)
		}
		states, err := production.ShotStates(project)
		if err != nil {
			t.Fatal(err)
		}
		if states["M01"].State != production.StateStale {
			t.Fatalf("M01 без keep: %+v", states["M01"])
		}
		want := production.StateStale
		if keep != nil {
			want = production.StateCompleted
		}
		if states["M02"].State != want {
			t.Fatalf("keep %v: M02 %+v", keep, states["M02"])
		}
	}
}

// TestCastSaveWorldAlwaysChoice: сущность вида world относится к каждому плану.
func TestCastSaveWorldAlwaysChoice(t *testing.T) {
	for _, rename := range []bool{false, true} {
		project := castCase(t)
		document := readCastDocument(t, project)
		setInitialState(t, document, "world", map[string]any{"time_of_day": "вечер", "weather": "дождь"})
		// В причину должно попасть полное имя из черновика, даже если у мира
		// поменяли название, а код и короткое имя остались прежними.
		world := document["entities"].([]any)[0].(map[string]any)
		if rename {
			world["name"] = "Общий свет — 夕方"
		}
		name := world["name"].(string)
		checkWorldChoice(t, project, castInput(t, document), name)
	}
}

// checkWorldChoice сверяет доступные действия и их последствия на одной оценке.
func checkWorldChoice(t *testing.T, project string, input any, name string) {
	t.Helper()
	saver := versionSaver(t)
	before := golden.TreeFiles(t, project)
	impact, err := saver.CastSaveImpact(project, input)
	if err != nil || impact.ProductionVersion == "" {
		t.Fatalf("оценка выбора: %v", err)
	}
	assertPublicationTree(t, project, before)
	want := []ImpactShot{
		{ID: "M01", State: production.StateCompleted, Produced: true, Accepted: true},
		{ID: "M02", State: production.StateCompleted, Produced: true, Accepted: true},
		{ID: "M03", State: production.StateProgress, Produced: true},
	}
	for i := range want {
		want[i].Reason = textImpactCastState(name)
	}
	if !slices.Equal(impact.Shots, want) || strings.Count(impact.Shots[0].Reason, name) != 1 {
		t.Fatalf("выбор при изменении мира: %+v", impact.Shots)
	}
	// Оставляем только M02 и попытку M03. M01 должен потребовать пересъёмки.
	if _, err := saver.SaveCastKeeping(project, input, []string{"M02", "M03"}, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	states, err := production.ShotStates(project)
	if err != nil || states["M01"].State != production.StateStale || states["M02"].State != production.StateCompleted ||
		states["M03"].State != production.StateProgress || saver.Journal.Pending(project) {
		t.Fatalf("итог выбора: %+v, %v", states, err)
	}
	for id, folder := range map[string]string{"M02": "batches/M02-attempt-01", "M03": "awaiting/M03-attempt-01"} {
		if packageFingerprint(t, project, folder) != current(t, project, id) {
			t.Fatalf("пакет %s не перенесён", id)
		}
	}
	golden.AssertFiles(t, map[string]string{
		"plan/cast.json": "changed", "plan/production-status.json": "changed",
		"plan/batches/M02-attempt-01/workflow.json":  "changed",
		"plan/awaiting/M03-attempt-01/workflow.json": "changed",
	}, golden.Changes(before, golden.TreeFiles(t, project)))
}

// TestCastSaveKeepsStaleShotStale: ранее устаревший план остаётся устаревшим и при правке
// сущности, которой в нём нет.
func TestCastSaveKeepsStaleShotStale(t *testing.T) {
	project := castCase(t)
	if err := writeAcceptedFingerprints(project, []string{"M02"}, map[string]string{"M02": strings.Repeat("0", 64)}, nil); err != nil {
		t.Fatal(err)
	}
	document := readCastDocument(t, project)
	addLamp(document, map[string]any{"condition": "горит"})
	if _, err := SaveCastKeeping(project, castInput(t, document), nil); err != nil {
		t.Fatal(err)
	}
	if got := acceptedFingerprints(project)["M02"]; got != strings.Repeat("0", 64) {
		t.Fatalf("устаревший M02 перенесён: %q", got)
	}
	if got := acceptedFingerprints(project)["M01"]; got != current(t, project, "M01") {
		t.Fatalf("M01 не перенесён: %q", got)
	}
}

// TestCastSaveCorruptStatus: повреждённый production-status при переносе — ошибка до записи кастинга.
func TestCastSaveCorruptStatus(t *testing.T) {
	project := castCase(t)
	path := filepath.Join(project, "plan", "production-status.json")
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	castPath := filepath.Join(project, "plan", "cast.json")
	before, err := os.ReadFile(castPath)
	if err != nil {
		t.Fatal(err)
	}
	document := readCastDocument(t, project)
	addLamp(document, map[string]any{"condition": "горит"})
	if _, err := SaveCastKeeping(project, castInput(t, document), nil); err == nil || err.Error() != textStatusCorrupt(statusPath) {
		t.Fatalf("ошибка %v", err)
	}
	if after, _ := os.ReadFile(castPath); string(after) != string(before) {
		t.Fatal("кастинг записан несмотря на ошибку")
	}
}

// TestCastSaveWithoutStateChange: правка без смены начальных состояний ничего не переносит.
func TestCastSaveWithoutStateChange(t *testing.T) {
	project := castCase(t)
	statusBefore, err := os.ReadFile(filepath.Join(project, "plan", "production-status.json"))
	if err != nil {
		t.Fatal(err)
	}
	document := readCastDocument(t, project)
	document["entities"].([]any)[1].(map[string]any)["role"] = "Певица"
	input := castInput(t, document)
	if ids, _ := impactIDs(t, project, input); len(ids) != 0 {
		t.Fatalf("затронуты %v", ids)
	}
	if _, err := SaveCastKeeping(project, input, nil); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(project, "plan", "production-status.json")); string(after) != string(statusBefore) {
		t.Fatal("production-status изменён")
	}
}

// TestCastSavePreservesSceneReferences проходит оценку, отказ записи и повтор
// с заменой картинки. M02 ссылается на героя только из карточки, M01 и M03 — из плана.
func TestCastSavePreservesSceneReferences(t *testing.T) {
	project := derivedCase(t, "mini-complete")
	registry := readScenes(t, project)
	m02 := registry["scenes"].([]any)[1].(map[string]any)
	m02["references"] = []any{}
	writeSyntheticJSON(t, project, "plan/scenes.json", castInput(t, registry))
	const replacement = "heroes/mira-other.png"
	versionPut(t, project, "source/"+replacement, "другое изображение")
	document := readCastDocument(t, project)
	hero := document["entities"].([]any)[1].(map[string]any)
	hero["images"] = []any{}
	draft := castInput(t, document)
	encoded := dynvalue.Stringify(draft)
	saver := versionSaver(t)
	before := golden.TreeFiles(t, project)
	impact, impactErr := saver.CastSaveImpact(project, draft)
	assertPublicationTree(t, project, before)
	version := testSaveVersion(t, project, draft, "cast")
	saveErr := checkRefusedSave(t, project, saver, nil, func() error {
		saved, err := saver.SaveCastKeeping(project, draft, nil, version)
		if saved != nil {
			t.Fatal("отказ вернул сохранённый кастинг")
		}
		return err
	})
	for _, err := range []error{impactErr, saveErr} {
		if err == nil || !strings.Contains(err.Error(), "«Мира» (mira). Планы M01, M02, M03.") {
			t.Fatalf("ожидался отказ со ссылками на все планы: %v", err)
		}
	}
	if impact.ProductionVersion != "" || dynvalue.Stringify(draft) != encoded {
		t.Fatal("отказ выдал версию записи или изменил черновик")
	}
	if view, err := production.ViewProduction(project); err != nil || len(view.Shots) != 3 {
		t.Fatalf("после отказа производство не читается: %v", err)
	}

	hero["images"] = []any{replacement}
	draft = castInput(t, document)
	impact, err := saver.CastSaveImpact(project, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveCastKeeping(project, draft, nil, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	after := readScenes(t, project)
	refs := after["references"].(map[string]any)
	if path := refs["mira"].(map[string]any)["path"]; path != "source/"+replacement || saver.Journal.Pending(project) {
		t.Fatalf("замена опубликована не полностью: %v", path)
	}
	if dynvalue.Stringify(dynvalue.Get(castInput(t, after), "scenes")) != dynvalue.Stringify(dynvalue.Get(castInput(t, registry), "scenes")) {
		t.Fatal("замена картинки изменила постановку планов")
	}
	if view, err := production.ViewProduction(project); err != nil || len(view.Shots) != 3 {
		t.Fatalf("после замены производство не читается: %v", err)
	}
	for _, path := range golden.Changes(before, golden.TreeFiles(t, project)) {
		if strings.HasPrefix(path, "assets/") || strings.HasSuffix(path, ".png") {
			t.Fatalf("замена изменила защищённый файл %s", path)
		}
	}
}

// TestCastSaveAllowsUnusedReferenceRemoval проверяет, что запрет касается планов,
// а последний выбранный референс неучаствующего героя можно отвязать.
func TestCastSaveAllowsUnusedReferenceRemoval(t *testing.T) {
	project := derivedCase(t, "mini-complete")
	const image = "heroes/ivan.png"
	versionPut(t, project, "source/"+image, "референс вне планов")
	document := readCastDocument(t, project)
	other := map[string]any{
		"id": "ivan", "kind": "character", "name": "Иван", "short_name": "Иван",
		"role": "", "appearance": "", "images": []any{image}, "initial_state": map[string]any{},
	}
	document["entities"] = append(document["entities"].([]any), other)
	saver := versionSaver(t)
	save := func() {
		t.Helper()
		draft := castInput(t, document)
		impact, err := saver.CastSaveImpact(project, draft)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := saver.SaveCastKeeping(project, draft, nil, impact.ProductionVersion); err != nil {
			t.Fatal(err)
		}
	}
	save()
	other["images"] = []any{}
	save()
	if refs := readScenes(t, project)["references"].(map[string]any); refs["ivan"] != nil || refs["mira"] == nil {
		t.Fatalf("неверная карта после отвязки: %v", refs)
	}
	if data := string(readBytes(t, project, "source/"+image)); data != "референс вне планов" {
		t.Fatal("отвязка изменила исходное изображение")
	}
	if view, err := production.ViewProduction(project); err != nil || len(view.Shots) != 3 || saver.Journal.Pending(project) {
		t.Fatalf("после отвязки производство не читается или остался журнал: %v", err)
	}
}

// TestCastSaveRejectsNewViewpointProblems сверяет оценку и реальную публикацию на синтетике.
// Отказ не меняет ни одного файла проекта и сам черновик; прежние нарушения и пригодная
// смена типа не мешают записи. Копии эталона используются только как готовая структура проекта.
func TestCastSaveRejectsNewViewpointProblems(t *testing.T) {
	for _, name := range []string{"тип локации", "код локации", "код героя", "транспорт с позой", "новая ошибка рядом со старой", "прежняя ошибка", "исправление ошибки", "транспорт без позы", "название", "неиспользуемая сущность", "без точки"} {
		t.Run(name, func(t *testing.T) {
			project := castCase(t)
			document := readCastDocument(t, project)
			room := map[string]any{"id": "test_room", "kind": "location", "name": "Комната", "short_name": "Комната", "role": "", "appearance": "", "images": []any{}, "initial_state": map[string]any{}}
			subject := map[string]any{"id": "test_subject", "kind": "character", "name": "Герой", "short_name": "Герой", "role": "", "appearance": "", "images": []any{}, "initial_state": map[string]any{}}
			document["entities"] = append(document["entities"].([]any), room, subject)
			registry := readScenes(t, project)
			for index, value := range registry["scenes"].([]any) {
				scene := value.(map[string]any)
				if index > 1 {
					continue
				}
				scene["references"] = append(scene["references"].([]any), "test_subject")
				pointSubject := map[string]any{"entity": "test_subject", "start": []any{0.0, 0.0}, "pose": map[string]any{"start": "sitting"}}
				point := map[string]any{"location": "test_room", "side": "south", "size": "wide", "subjects": []any{pointSubject}}
				scene["viewpoint"] = point
				switch name {
				case "прежняя ошибка", "исправление ошибки":
					room["kind"] = "prop"
				case "новая ошибка рядом со старой":
					point["side"] = "ошибочная сторона"
				case "транспорт без позы":
					delete(pointSubject, "pose")
				case "без точки":
					delete(scene, "viewpoint")
				}
			}
			// Подготавливаем основу один раз; дальше сравнивается всё дерево, включая приёмку и пакеты.
			writeSyntheticJSON(t, project, "plan/cast.json", castInput(t, document))
			writeSyntheticJSON(t, project, "plan/scenes.json", castInput(t, registry))
			// Приёмка относится именно к подготовленной постановке, а не к прежней точке эталона.
			ids := []string{"M01", "M02"}
			if err := writeAcceptedFingerprints(project, ids, map[string]string{"M01": current(t, project, "M01"), "M02": current(t, project, "M02")}, nil); err != nil {
				t.Fatal(err)
			}
			for _, id := range ids {
				if acceptanceOf(t, project).Accepted[id] != acceptance.Completed {
					t.Fatalf("основа %s не принята", id)
				}
			}
			var kind scenario.CastViewpointKind
			entity := "test_subject"
			switch name {
			case "тип локации", "новая ошибка рядом со старой":
				room["kind"] = "prop"
				kind, entity = scenario.ViewpointLocation, "test_room"
			case "код локации":
				room["id"] = "test_room_new"
				kind, entity = scenario.ViewpointLocation, "test_room"
			case "код героя":
				subject["id"] = "test_subject_new"
				kind = scenario.ViewpointMissingSubject
			case "транспорт с позой":
				subject["kind"] = "vehicle"
				kind = scenario.ViewpointVehiclePose
			case "исправление ошибки":
				room["kind"] = "location"
			case "транспорт без позы":
				subject["kind"] = "vehicle"
			case "неиспользуемая сущность":
				addLamp(document, map[string]any{})
			case "без точки":
				room["kind"] = "prop"
			default:
				room["name"] = "Другая комната"
			}
			input := castInput(t, document)
			draftBefore := dynvalue.Stringify(input)
			before := golden.TreeFiles(t, project)
			saver := versionSaver(t)
			impact, impactErr := saver.CastSaveImpact(project, input)
			if diff := golden.Changes(before, golden.TreeFiles(t, project)); len(diff) != 0 {
				t.Fatalf("оценка изменила проект: %v", diff)
			}
			// Свежая версия без оценки доказывает, что прямая запись тоже не обходит отказ.
			version := testSaveVersion(t, project, input, "cast")
			keep := []string{"M01", "M02"}
			if kind != 0 {
				if impact.ProductionVersion != "" || len(impact.Shots) != 0 {
					t.Fatal("оценка разрешила выбор при нарушении точки съёмки")
				}
				saveErr := checkRefusedSave(t, project, saver, nil, func() error {
					saved, err := saver.SaveCastKeeping(project, input, keep, version)
					if saved != nil {
						t.Fatal("отказ вернул сохранённый кастинг")
					}
					return err
				})
				want := []scenario.CastViewpointProblem{
					{Kind: kind, Shot: "M01", Entity: entity},
					{Kind: kind, Shot: "M02", Entity: entity},
				}
				for _, err := range []error{impactErr, saveErr} {
					var issues *castViewpointError
					if !errors.As(err, &issues) || !slices.Equal(issues.problems, want) {
						t.Fatalf("ожидались только новые нарушения %+v, ошибка %v", want, err)
					}
					if raw, jsonErr := json.Marshal(err); jsonErr != nil || string(raw) != "{}" {
						t.Fatal("внутренние данные отказа попали в JSON")
					}
					if err.Error() != textCastViewpoint+"\n"+want[0].Message()+"\n"+want[1].Message() {
						t.Fatalf("неверное объяснение отказа: %v", err)
					}
				}
			} else {
				_, saveErr := saver.SaveCastKeeping(project, input, keep, version)
				if impactErr != nil || saveErr != nil {
					t.Fatalf("пригодная правка: %v / %v", impactErr, saveErr)
				}
				if impact.ProductionVersion == "" {
					t.Fatal("нет версии пригодной оценки")
				}
				got := readCastDocument(t, project)["entities"].([]any)
				if len(got) != len(document["entities"].([]any)) || saver.Journal.Pending(project) {
					t.Fatal("кастинг не опубликован полностью")
				}
				for i, entity := range []map[string]any{room, subject} {
					for _, field := range []string{"id", "kind", "name"} {
						if got[3+i].(map[string]any)[field] != entity[field] {
							t.Fatalf("не записано поле %s у %s", field, entity["id"])
						}
					}
				}
			}
			if dynvalue.Stringify(input) != draftBefore {
				t.Fatal("сохранение изменило черновик")
			}
		})
	}
}

// TestCastViewChangeKeepsProduction проверяет смену первого вида для принятого
// плана, у которого также есть незавершённая попытка. Перенос отпечатков не нужен.
func TestCastViewChangeKeepsProduction(t *testing.T) {
	project := castCase(t)
	const other = "heroes/other.png"
	versionPut(t, project, "source/"+other, "другой вид")
	document := readCastDocument(t, project)
	hero := document["entities"].([]any)[1].(map[string]any)
	hero["images"] = []any{other, "heroes/mira.png"}
	before := golden.TreeFiles(t, project)
	if acceptedFingerprints(project)["M02"] != current(t, project, "M02") || packageFingerprint(t, project, "batches/M02-attempt-01") != current(t, project, "M02") {
		t.Fatal("нужны актуальная попытка и приёмка M02")
	}
	saver := versionSaver(t)
	input := castInput(t, document)
	impact, err := saver.CastSaveImpact(project, input)
	if err != nil || len(impact.Shots) != 0 {
		t.Fatal(impact.Shots, err)
	}
	if _, err := saver.SaveCastKeeping(project, input, nil, impact.ProductionVersion); err != nil {
		t.Fatal(err)
	}
	after := golden.TreeFiles(t, project)
	for path := range golden.Changes(before, after) {
		if path != "plan/scenes.json" && path != "plan/cast.json" {
			t.Fatalf("изменён %s", path)
		}
	}
	if acceptedFingerprints(project)["M02"] != current(t, project, "M02") || packageFingerprint(t, project, "batches/M02-attempt-01") != current(t, project, "M02") {
		t.Fatal("замена вида изменила постановку")
	}
}
