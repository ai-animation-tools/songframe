package scenesave

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/scenarioapply"
)

// castCase — копия проекта эталона mini-state-keep: принятые M01 и M02, пакет M02 в работе и
// производный от M01 план M03 с пакетом в awaiting.
func castCase(t *testing.T) string {
	t.Helper()
	for _, item := range golden.Load(t, "scenario-scenes") {
		if item.Name == "mini-state-keep" {
			project := item.CopyProject(t)
			// Запись кастинга проверяет наличие изображений, а эталон сценария их не содержит.
			for _, image := range []string{"heroes/mira.png", "vehicles/boat.png"} {
				path := filepath.Join(project, "source", filepath.FromSlash(image))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return project
		}
	}
	t.Fatal("нет случая mini-state-keep")
	return ""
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
	project := castCase(t)
	document := readCastDocument(t, project)
	setInitialState(t, document, "world", map[string]any{"time_of_day": "вечер", "weather": "дождь"})
	ids, reasons := impactIDs(t, project, castInput(t, document))
	if !slices.Equal(ids, []string{"M01", "M02", "M03"}) {
		t.Fatalf("затронуты %v", ids)
	}
	for id, reason := range reasons {
		if !strings.Contains(reason, "Мир сцены") {
			t.Fatalf("%s: причина %q", id, reason)
		}
	}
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
			wantReason := ""
			switch name {
			case "тип локации", "новая ошибка рядом со старой":
				room["kind"] = "prop"
				wantReason = "не локация кастинга"
			case "код локации":
				room["id"] = "test_room_new"
				wantReason = "не локация кастинга"
			case "код героя":
				subject["id"] = "test_subject_new"
				wantReason = "отсутствует в кастинге"
			case "транспорт с позой":
				subject["kind"] = "vehicle"
				wantReason = "нет позы"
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
			before := treeFiles(t, project)
			saver := Saver{Journal: scenarioapply.NewStore(t.TempDir())}
			impact, impactErr := saver.CastSaveImpact(project, input)
			if diff := changes(before, treeFiles(t, project)); len(diff) != 0 {
				t.Fatalf("оценка изменила проект: %v", diff)
			}
			// Свежая версия без оценки доказывает, что прямая запись тоже не обходит отказ.
			version := testSaveVersion(t, project, input, "cast")
			_, saveErr := saver.SaveCastKeeping(project, input, []string{"M01", "M02"}, version)
			if wantReason != "" {
				if impactErr == nil || saveErr == nil || impactErr.Error() != saveErr.Error() {
					t.Fatalf("оценка/запись: %v / %v", impactErr, saveErr)
				}
				for _, fragment := range []string{"M01:", "M02:", wantReason} {
					if !strings.Contains(saveErr.Error(), fragment) {
						t.Fatalf("нет плана или причины %q: %v", fragment, saveErr)
					}
				}
				if strings.Contains(saveErr.Error(), "ошибочная сторона") {
					t.Fatalf("показана прежняя ошибка: %v", saveErr)
				}
				if diff := changes(before, treeFiles(t, project)); len(diff) != 0 {
					t.Fatalf("отказ изменил проект: %v", diff)
				}
				if saver.Journal.Pending(project) {
					t.Fatal("отказ оставил незавершённую публикацию")
				}
			} else {
				if impactErr != nil || saveErr != nil {
					t.Fatalf("пригодная правка: %v / %v", impactErr, saveErr)
				}
				if impact.ProductionVersion == "" {
					t.Fatal("нет версии пригодной оценки")
				}
				if got := readCastDocument(t, project); got["entities"].([]any)[3].(map[string]any)["kind"] != room["kind"] {
					t.Fatal("кастинг не записан")
				}
			}
			if dynvalue.Stringify(input) != draftBefore {
				t.Fatal("сохранение изменило черновик")
			}
		})
	}
}
