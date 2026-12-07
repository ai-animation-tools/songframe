// Package scenesave сохраняет сценарий с учётом производства: определяет,
// какие планы меняют отпечаток постановки при сохранении черновика, с какой формальной причиной
// и что с ними станет. Обычное сохранение (production) делает принятые комплекты затронутых планов
// устаревшими само — по несовпадению отпечатков. Режим keep («правка не меняет результат»)
// переносит новый отпечаток в plan/production-status.json и в workflow.json пакетов, подготовленных
// по прежней постановке. Так же устроено сохранение кастинга (cast.go): правка начального
// состояния сущности меняет отпечатки планов, и выбор спрашивается только по планам, где она участвует.
//
// Пакет отделён от scenario, потому что ему нужны принятие (acceptance) и производственный вид
// (production), а те сами зависят от scenario: так нет цикла импортов.
package scenesave

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"unicode/utf16"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
	"songframe/internal/scenario"
)

// Режимы сохранения ScenesSaveMode.
const (
	ModeProduction = "production"
	ModeKeep       = "keep"
)

// Тексты scenarioTexts.main и productionTexts.main.acceptance (frontend/src/shared/texts).
const (
	textImpactNewShot      = "новый план в сценарии"
	textImpactStaging      = "изменена постановка плана"
	textImpactViewpoint    = "изменена только точка съёмки"
	textImpactBounds       = "сдвинуты границы плана"
	textImpactInitialState = "изменилось начальное состояние"
	textImpactGlobalRules  = "изменены общие правила или направление части"
	textInvalidSaveMode    = "Неизвестный режим сохранения сценария."
)

func textImpactInherited(source string) string {
	return "изменилось состояние, унаследованное от " + source
}
func textImpactStateLink(source string) string {
	return "ссылка на состояние перешла к " + source + ", само состояние то же"
}
func textImpactDerived(source string) string {
	return "собирается из материала " + source
}
func textStatusCorrupt(path string) string {
	return path + " повреждён: исправьте файл, чтобы записать принятые отпечатки."
}

// statusPath — plan/production-status.json; в тексте ошибки путь с разделителем ОС, как join().
var statusPath = filepath.Join("plan", "production-status.json")

// ImpactShot — ScenarioImpactShot: план, чей отпечаток изменится, причина и его производство.
type ImpactShot struct {
	ID       string `json:"id"`
	Reason   string `json:"reason"`
	State    string `json:"state"`
	Produced bool   `json:"produced"`
	// Accepted — у плана есть принятый комплект; при Produced без Accepted есть только попытка в работе.
	Accepted bool `json:"accepted"`
}

// Impact — ScenarioSaveImpact, ответ scenario.saveImpact.
type Impact struct {
	Shots []ImpactShot `json:"shots"`
}

// affected — затронутый план и формальная причина.
type affected struct {
	id     string
	reason string
}

// readRegistry — сохранённый plan/scenes.json или nil (нет файла, не разбирается).
func readRegistry(project string) any {
	raw, err := os.ReadFile(filepath.Join(project, "plan", "scenes.json"))
	if err != nil {
		return nil
	}
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(raw)))
	if err != nil {
		return nil
	}
	return value
}

// initialStates — начальное состояние сущностей кастинга проекта (`readCast(project) || null`).
func initialStates(project string) (*dynvalue.Object, error) {
	read := cast.Read(project)
	var value any
	if dynvalue.Truthy(read.Value) {
		value = read.Value
	}
	return cast.InitialStates(value)
}

// fingerprintsAt — отпечатки планов реестра при начальном состоянии кастинга initial: nil, если
// реестра нет, начальное состояние не собралось (initialErr) или отпечатки не вычисляются (цикл
// состояний, неверные изменения и т. п.).
func fingerprintsAt(scenes any, initial *dynvalue.Object, initialErr error) *dynvalue.Object {
	if scenes == nil || initialErr != nil {
		return nil
	}
	fingerprints, err := scenario.SceneFingerprints(scenes, initial)
	if err != nil {
		return nil
	}
	return fingerprints
}

// fingerprintsOf — отпечатки планов реестра по текущему кастингу проекта (как fingerprintsAt).
func fingerprintsOf(project string, scenes any) *dynvalue.Object {
	initial, err := initialStates(project)
	return fingerprintsAt(scenes, initial, err)
}

// sceneList — элементы scenes реестра, у которого уже вычислены отпечатки (массив гарантирован).
func sceneList(registry any) []any {
	list, _ := dynvalue.AsArray(dynvalue.Get(registry, "scenes"))
	return list
}

// findScene — первый план с кодом id.
func findScene(registry any, id string) (any, bool) {
	for _, scene := range sceneList(registry) {
		if dynvalue.StrictEqual(dynvalue.Get(scene, "id"), id) {
			return scene, true
		}
	}
	return nil, false
}

// withoutBounds — план без start_frame и end_frame_exclusive для сравнения постановки; extra —
// ещё поля, которые не участвуют в сравнении.
func withoutBounds(scene any, extra ...string) string {
	rest := dynvalue.Spread(scene)
	rest.Delete("start_frame")
	rest.Delete("end_frame_exclusive")
	for _, key := range extra {
		rest.Delete(key)
	}
	return dynvalue.Stringify(rest)
}

// stateJSON — компактный JSON вычисленного состояния плана id; второй результат — значение есть.
func stateJSON(registry any, initial *dynvalue.Object, id string) (string, bool, error) {
	states, err := scenario.ResolveStates(registry, initial)
	if err != nil {
		return "", false, err
	}
	state, ok := states.Value(id).(scenario.ResolvedState)
	if !ok {
		return "", false, nil
	}
	return dynvalue.Stringify(state.Object()), true, nil
}

// reasonOf — формальная причина изменения отпечатка плана: новый план, изменённая постановка,
// сдвиг границ, изменённое унаследованное или начальное состояние, сменившаяся только ссылка
// state_from при прежнем состоянии (объединение планов убрало код, на который она указывала),
// иначе общие правила. Смысловые связи свободного текста не угадываются.
func reasonOf(project string, before, after any, id string) (string, error) {
	initial, err := initialStates(project)
	if err != nil {
		return "", err
	}
	return reasonAt(before, after, initial, id)
}

// reasonAt — reasonOf при начальном состоянии кастинга initial.
func reasonAt(before, after any, initial *dynvalue.Object, id string) (string, error) {
	previous, found := findScene(before, id)
	next, _ := findScene(after, id)
	if !found {
		return textImpactNewShot, nil
	}
	linkOnly := false
	if withoutBounds(previous) != withoutBounds(next) {
		// Точка съёмки описывает, откуда снят план: её правка отдельно названа, чтобы видео,
		// которое уже снято с этой точки, можно было осознанно оставить принятым.
		if withoutBounds(previous, "viewpoint") == withoutBounds(next, "viewpoint") {
			return textImpactViewpoint, nil
		}
		if withoutBounds(previous, "state_from") != withoutBounds(next, "state_from") {
			return textImpactStaging, nil
		}
		linkOnly = true
	}
	if !dynvalue.StrictEqual(dynvalue.Get(previous, "start_frame"), dynvalue.Get(next, "start_frame")) ||
		!dynvalue.StrictEqual(dynvalue.Get(previous, "end_frame_exclusive"), dynvalue.Get(next, "end_frame_exclusive")) {
		return textImpactBounds, nil
	}
	was, wasOK, err := stateJSON(before, initial, id)
	if err != nil {
		return "", err
	}
	now, nowOK, err := stateJSON(after, initial, id)
	if err != nil {
		return "", err
	}
	if was != now || wasOK != nowOK {
		from := dynvalue.Get(next, "state_from")
		source := from
		if _, isString := from.(string); !isString {
			source = dynvalue.Coalesce(dynvalue.Get(from, "scene"), nil)
		}
		if dynvalue.Truthy(source) {
			return textImpactInherited(dynvalue.ToString(source)), nil
		}
		return textImpactInitialState, nil
	}
	if linkOnly {
		return textImpactStateLink(stateSource(next)), nil
	}
	return textImpactGlobalRules, nil
}

// stateSource — код плана, на который ссылается state_from (строка или {scene, phase}); пусто — начальное состояние.
func stateSource(scene any) string {
	from := dynvalue.Get(scene, "state_from")
	if _, isString := from.(string); isString {
		return dynvalue.ToString(from)
	}
	return dynvalue.ToString(dynvalue.Coalesce(dynvalue.Get(from, "scene"), ""))
}

// affectedShots — планы, чей отпечаток различается у сохранённого реестра и черновика, плюс
// производные от них планы, с формальной причиной reasonOf. Начальное состояние кастинга одно
// для обеих сторон: сценарий его не меняет. Без прежнего реестра или при невычислимых отпечатках — пусто.
func affectedShots(project string, before, after any) ([]affected, error) {
	initial, _ := initialStates(project)
	return changedShots(before, after, fingerprintsOf(project, before), fingerprintsOf(project, after),
		func(id string) (string, error) { return reasonAt(before, after, initial, id) })
}

// changedShots — планы after, чей отпечаток в next отличается от previous, с причиной reason, плюс
// производные (derived_from.shot) от планов с непустой причиной: им достаётся причина «собирается
// из материала». Пустая причина означает «отпечаток сменился, но правка плана не касается» — её
// дают только при сохранении кастинга; производный план с такой причиной получает причину своего
// источника. Порядок — порядок планов after; повтор кода повторяется и в ответе. Без прежнего
// реестра или отпечатков (previous или next — nil) — пусто.
func changedShots(before, after any, previous, next *dynvalue.Object, reason func(id string) (string, error)) ([]affected, error) {
	if before == nil || previous == nil || next == nil {
		return nil, nil
	}
	changed := map[string]string{}
	for _, scene := range sceneList(after) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		if !dynvalue.StrictEqual(previous.Value(id), next.Value(id)) {
			text, err := reason(id)
			if err != nil {
				return nil, err
			}
			changed[id] = text
		}
	}
	for _, scene := range sceneList(after) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		source, isString := dynvalue.GetPath(scene, "derived_from", "shot").(string)
		if isString && source != "" && changed[source] != "" {
			if changed[id] == "" {
				changed[id] = textImpactDerived(source)
			}
		}
	}
	result := []affected{}
	for _, scene := range sceneList(after) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		if text, ok := changed[id]; ok {
			result = append(result, affected{id: id, reason: text})
		}
	}
	return result, nil
}

// SaveImpact — scenario.saveImpact (scenesSaveImpact): что затронет сохранение черновика.
// Состояние и наличие производства берутся из производственного вида сохранённого реестра — того
// же, что на страницах планов; план вне сохранённого реестра — planned без производства. Ничего не пишет.
func SaveImpact(project string, draft any) (Impact, error) {
	shots, err := affectedShots(project, readRegistry(project), draft)
	if err != nil {
		return Impact{}, err
	}
	return impactOf(project, shots)
}

// writableStatus — текущий plan/production-status.json для записи, nil без файла;
// повреждённый файл (не объект) — ошибка, чтобы keep не оставил полусохранение.
func writableStatus(project string) (*dynvalue.Object, error) {
	path := filepath.Join(project, statusPath)
	if !dynvalue.Exists(path) {
		return nil, nil
	}
	value, _ := dynvalue.ReadJSONFile(path)
	if !dynvalue.IsRecord(value) {
		return nil, errors.New(textStatusCorrupt(statusPath))
	}
	return value.(*dynvalue.Object), nil
}

// acceptedFingerprints — отпечатки, по которым приняты комплекты (shots.*.scene_sha256).
func acceptedFingerprints(project string) map[string]string {
	result := map[string]string{}
	status, _ := dynvalue.ReadJSONFile(filepath.Join(project, statusPath))
	shots, ok := dynvalue.AsObject(dynvalue.Get(status, "shots"))
	if !dynvalue.IsRecord(status) || !ok {
		return result
	}
	for _, id := range shots.Keys() {
		entry := shots.Value(id)
		if sha, isString := dynvalue.Get(entry, "scene_sha256").(string); isString && dynvalue.IsRecord(entry) {
			result[id] = sha
		}
	}
	return result
}

// writeFile — замена файла проекта: существующий файл сохраняет свои права, новый получает
// 0666 с umask.
// Переменная — точка подмены в тестах сбоя.
var writeFile = func(path string, data []byte) error {
	perm := os.FileMode(0o666)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return projectfs.WriteFile(path, data, perm)
}

// shotNumber — числовое значение кода плана без первого символа (dynvalue.ToNumber: «M07» → 7,
// нечисловой остаток — NaN) для порядка планов в production-status.json.
func shotNumber(id string) float64 {
	units := utf16.Encode([]rune(id))
	if len(units) == 0 {
		return 0
	}
	return dynvalue.ToNumber(string(utf16.Decode(units[1:])))
}

// writeAcceptedFingerprints — атомарно записывает новые отпечатки принятых планов, сохраняя прочие
// поля файла и записей. Записи shots упорядочиваются по номеру плана (устойчиво; нечисловые
// номера сохраняют взаимный порядок).
func writeAcceptedFingerprints(project string, ids []string, updates map[string]string) error {
	if len(ids) == 0 {
		return nil
	}
	current, err := writableStatus(project)
	if err != nil {
		return err
	}
	status := current
	if status == nil {
		status = dynvalue.NewObject()
		status.Set("schema_version", 1.0)
		status.Set("current_animatic", nil)
		status.Set("current_animatic_status", "none")
	}
	shots := dynvalue.NewObject()
	if existing, ok := dynvalue.AsObject(status.Value("shots")); ok {
		shots = dynvalue.Spread(existing)
	}
	for _, id := range ids {
		entry := dynvalue.NewObject()
		if previous, ok := dynvalue.AsObject(shots.Value(id)); ok {
			entry = dynvalue.Spread(previous)
		}
		entry.Set("scene_sha256", updates[id])
		shots.Set(id, entry)
	}
	keys := shots.Keys()
	sort.SliceStable(keys, func(i, j int) bool {
		difference := shotNumber(keys[i]) - shotNumber(keys[j])
		return !math.IsNaN(difference) && difference < 0
	})
	sorted := dynvalue.NewObject()
	for _, key := range keys {
		sorted.Set(key, shots.Value(key))
	}
	status.Set("shots", sorted)
	return writeFile(filepath.Join(project, statusPath), scenario.Encode(status))
}

// unicodeSpace — пробельные символы Unicode и BOM, допустимые вокруг «:» в workflow.json
// (\s RE2 понимает только ASCII).
const unicodeSpace = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// restampPackage — в тексте workflow.json заменяется только первое
// значение "scene_sha256": "<from>", остальной файл (форматирование, порядок полей) не меняется.
// false — значения нет, файл не трогается.
func restampPackage(directory, from, to string) (bool, error) {
	path := filepath.Join(directory, "workflow.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, dynvalue.FsError("open", path, err)
	}
	text := dynvalue.DecodeUTF8(raw)
	pattern := regexp.MustCompile(`("scene_sha256"` + unicodeSpace + `*:` + unicodeSpace + `*)"` + regexp.QuoteMeta(from) + `"`)
	match := pattern.FindStringSubmatchIndex(text)
	if match == nil {
		return false, nil
	}
	replaced := text[:match[0]] + text[match[2]:match[3]] + `"` + to + `"` + text[match[1]:]
	return true, writeFile(path, []byte(replaced))
}

// restampPackages — пакеты plan/batches и plan/awaiting затронутых планов, не принятые и
// подготовленные по прежнему отпечатку, получают новый. Нечитаемый workflow.json пропускается.
func restampPackages(project string, shots map[string]bool, previous, next *dynvalue.Object) error {
	for _, base := range []string{"batches", "awaiting"} {
		folder := filepath.Join(project, "plan", base)
		if !dynvalue.Exists(folder) {
			continue
		}
		entries, err := dynvalue.ReadDir(folder)
		if err != nil {
			return err
		}
		names := []string{}
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			workflow, ok := dynvalue.ReadJSONFile(filepath.Join(folder, name, "workflow.json"))
			if !ok {
				continue
			}
			shot, _ := dynvalue.Get(workflow, "shot").(string)
			from, hasFrom := previous.Value(shot).(string)
			if !shots[shot] || dynvalue.StrictEqual(dynvalue.Get(workflow, "stage"), "accepted") ||
				!hasFrom || !dynvalue.StrictEqual(dynvalue.Get(workflow, "scene_sha256"), from) {
				continue
			}
			if _, err := restampPackage(filepath.Join(folder, name), from, dynvalue.ToString(next.Value(shot))); err != nil {
				return err
			}
		}
	}
	return nil
}

// SaveScenesWithMode — scenario.saveScenes с режимом. production: затронутые принятые планы
// становятся устаревшими сами, по несовпадению отпечатков. keep: планы, принятые и подготовленные
// по прежней постановке, получают новый отпечаток; ранее устаревшие остаются устаревшими, чтобы
// правка опечатки не отменяла прежнюю сюжетную правку. Файл принятия в режиме keep проверяется до
// записи реестра. Возвращает записанный реестр.
func SaveScenesWithMode(project string, data any, mode string) (*dynvalue.Object, error) {
	if mode != ModeProduction && mode != ModeKeep {
		return nil, errors.New(textInvalidSaveMode)
	}
	if mode == ModeProduction {
		return saveKeeping(project, data, nil)
	}
	return saveKeeping(project, data, func(string) bool { return true })
}

// SaveScenesKeeping — сохранение с выбором по плану: принятые планы из keep сохраняют принятие, как
// в режиме keep, остальные задетые принятые планы становятся устаревшими, как в режиме production.
// Так исправление проверки сценария переснимает один принятый план и оставляет другой, чьё видео
// уже соответствует исправленным записям. Пустой keep равен режиму production.
func SaveScenesKeeping(project string, data any, keep []string) (*dynvalue.Object, error) {
	if len(keep) == 0 {
		return saveKeeping(project, data, nil)
	}
	return saveKeeping(project, data, func(id string) bool { return slices.Contains(keep, id) })
}

// saveKeeping — запись реестра и перенос отпечатков принятия и пакетов на новые для планов, которые
// keep оставляет принятыми; nil keep — без переноса (production).
//
// Порядок: проверка черновика (scenario.PrepareScenes), перенос, запись файла. Перенос до записи делает сбой
// безопасным для повтора: если упал перенос или запись, реестр на диске прежний, а повтор того же сохранения
// пропускает уже перенесённое (отпечаток в статусе и пакете уже новый) и доделывает остальное. При обратном
// порядке сбой переноса оставлял бы записанный реестр без переноса, и повтор не видел бы разницы.
func saveKeeping(project string, data any, keep func(string) bool) (*dynvalue.Object, error) {
	if keep != nil {
		if _, err := writableStatus(project); err != nil {
			return nil, err
		}
	}
	before := readRegistry(project)
	prepared, err := scenario.PrepareScenes(project, data)
	if err != nil {
		return nil, err
	}
	if keep != nil {
		previous := fingerprintsOf(project, before)
		next := fingerprintsOf(project, prepared)
		if previous != nil && next != nil {
			shots, err := affectedShots(project, before, prepared)
			if err != nil {
				return nil, err
			}
			if err := keepFingerprints(project, shots, previous, next, keep); err != nil {
				return nil, err
			}
		}
	}
	if err := scenario.WriteScenes(project, prepared); err != nil {
		return nil, err
	}
	return prepared, nil
}

// keepFingerprints — перенос на новые отпечатки для затронутых планов, которые keep оставляет
// принятыми: принятие в plan/production-status.json переносится, только если сохранённый отпечаток
// равен прежнему (ранее устаревший план остаётся устаревшим), а непринятые пакеты, подготовленные
// по прежнему отпечатку, перештамповываются. previous и next — отпечатки до и после записи.
func keepFingerprints(project string, shots []affected, previous, next *dynvalue.Object, keep func(string) bool) error {
	stored := acceptedFingerprints(project)
	set := map[string]bool{}
	ids := []string{}
	updates := map[string]string{}
	for _, shot := range shots {
		if set[shot.id] || !keep(shot.id) {
			continue
		}
		set[shot.id] = true
		was, _ := previous.Value(shot.id).(string)
		now, _ := next.Value(shot.id).(string)
		if stored[shot.id] != "" && stored[shot.id] == was && now != "" {
			ids = append(ids, shot.id)
			updates[shot.id] = now
		}
	}
	if err := writeAcceptedFingerprints(project, ids, updates); err != nil {
		return err
	}
	return restampPackages(project, set, previous, next)
}
