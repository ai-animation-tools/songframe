// Package scenesave сохраняет сценарий с учётом производства: определяет,
// какие планы меняют отпечаток постановки при сохранении черновика или возврате
// сценария к точке Git, почему и как это повлияет на приёмку. Для списка предыдущих клипов готовит адресную замену без нормализации постановки.
// Обычное сохранение (production) делает принятые комплекты затронутых планов
// устаревшими само — по несовпадению отпечатков. Режим keep («правка не меняет результат»)
// переносит новый отпечаток в plan/production-status.json и в workflow.json пакетов, подготовленных
// по прежней постановке. Так же устроено сохранение кастинга (cast.go): правка начального
// состояния сущности меняет отпечатки планов, и выбор спрашивается только по планам, где она участвует.
//
// Обычные сохранения страниц выполняет Saver: оценка и выбор связаны версией производства,
// а каноника и перенос публикуются одним журналом. Функции без Saver готовят отдельную копию.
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
	"strings"
	"unicode/utf16"

	"songframe/internal/acceptance"
	"songframe/internal/cast"
	"songframe/internal/derivedshot"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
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
	textImpactNewShot          = "новый план в сценарии"
	textImpactStaging          = "изменена постановка плана"
	textImpactViewpoint        = "изменена только точка съёмки"
	textImpactViewpointMixed   = "изменена точка съёмки"
	textImpactBounds           = "сдвинуты границы плана"
	textImpactInitialState     = "изменилось начальное состояние"
	textImpactGlobalRules      = "изменены общие правила или направление части"
	textImpactVisual           = "изменены общие визуальные правила"
	textImpactDirection        = "изменено направление части"
	textImpactStateLinkChanged = "изменена ссылка на состояние"
	textInvalidSaveMode        = "Неизвестный режим сохранения сценария."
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
	// NothingToKeep — производство есть, но перенос (keepFingerprints) ничего не сохранит: принятый
	// комплект устарел или несовместим с будущим окном/источником, а непринятых пакетов по прежней постановке нет. Окно выбора
	// такому плану не предлагает. Поле есть только при true.
	NothingToKeep bool `json:"nothingToKeep,omitempty"`
	// AcceptanceLost — у плана есть принятый комплект, но он устарел или несовместим с будущей постановкой, а перенос
	// продолжит только попытку по прежней постановке: окно подписывает выбор как выбор о попытке,
	// а не о принятом видео. Поле есть только при true.
	AcceptanceLost bool `json:"acceptanceLost,omitempty"`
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

// stagingJSON сравнивает прочие поля постановки по тем же правилам, что отпечаток.
func stagingJSON(scene any) string {
	rest := dynvalue.Spread(scene)
	for _, key := range []string{"start_frame", "end_frame_exclusive", "viewpoint", "state_from"} {
		rest.Delete(key)
	}
	return scenario.CanonicalJSON(rest)
}

// fieldChanged сохраняет различие отсутствующего поля и явного null внутри входа отпечатка.
func fieldChanged(before, after any, key string) bool {
	left, right := dynvalue.Get(before, key), dynvalue.Get(after, key)
	return (left == dynvalue.Undefined) != (right == dynvalue.Undefined) || scenario.CanonicalJSON(left) != scenario.CanonicalJSON(right)
}

// reasonAt перечисляет независимые изменения того же входа, который дал новый отпечаток.
// Смысловые связи свободного текста не угадываются, а своя правка состояния входит в постановку.
func reasonAt(previous, next scenario.SceneFingerprintInput) string {
	if previous.Payload == nil {
		return textImpactNewShot
	}
	before, after := previous.Payload.Value("scene"), next.Payload.Value("scene")
	reasons := []string{}
	if stagingJSON(before) != stagingJSON(after) {
		reasons = append(reasons, textImpactStaging)
	} else if fieldChanged(before, after, "viewpoint") {
		reasons = append(reasons, textImpactViewpointMixed)
	}
	if fieldChanged(before, after, "start_frame") || fieldChanged(before, after, "end_frame_exclusive") {
		reasons = append(reasons, textImpactBounds)
	}
	linkChanged := fieldChanged(before, after, "state_from")
	stateChanged := fieldChanged(previous.Payload, next.Payload, "state")
	visualChanged := fieldChanged(previous.Payload, next.Payload, "visual_direction")
	directionChanged := fieldChanged(previous.Payload, next.Payload, "sequence_direction")
	// Если локальная постановка тоже правит состояние, включаем наследование только для
	// изменившихся значений источника, которые не скрыты своими правками в обеих версиях.
	if stateChanged && (!fieldChanged(before, after, "state_changes") || previous.InheritanceChanged(next)) {
		source := stateSource(after)
		if len(reasons) > 0 || visualChanged || directionChanged {
			source = next.InheritedFrom
		}
		if source != "" {
			reasons = append(reasons, textImpactInherited(source))
		} else {
			reasons = append(reasons, textImpactInitialState)
		}
	} else if linkChanged {
		if source := stateSource(after); !stateChanged && source != "" {
			reasons = append(reasons, textImpactStateLink(source))
		} else {
			reasons = append(reasons, textImpactStateLinkChanged)
		}
	}
	if len(reasons) == 0 && visualChanged != directionChanged {
		return textImpactGlobalRules
	}
	if visualChanged {
		reasons = append(reasons, textImpactVisual)
	}
	if directionChanged {
		reasons = append(reasons, textImpactDirection)
	}
	if len(reasons) == 1 && reasons[0] == textImpactViewpointMixed {
		return textImpactViewpoint
	}
	return strings.Join(reasons, ", ")
}

// stateSource — код плана, на который ссылается state_from (строка или {scene, phase}); пусто — начальное состояние.
func stateSource(scene any) string {
	from := dynvalue.Get(scene, "state_from")
	if _, isString := from.(string); isString {
		return dynvalue.ToString(from)
	}
	return dynvalue.ToString(dynvalue.Coalesce(dynvalue.Get(from, "scene"), ""))
}

// affectedShots сравнивает снимки сохранённого сценария и черновика при одном состоянии кастинга.
// Оценка и перенос используют те же отпечатки, что разбор причин. Повреждённый реестр не даёт оценки.
func affectedShots(project string, before, after any) ([]affected, *dynvalue.Object, *dynvalue.Object, error) {
	if before == nil || after == nil {
		return nil, nil, nil, nil
	}
	castValue := projectCast(project)
	initial, err := cast.InitialStates(castValue)
	if err != nil {
		return nil, nil, nil, nil
	}
	previous, wasErr := scenario.SnapshotSceneFingerprints(before, initial)
	next, nowErr := scenario.SnapshotSceneFingerprints(after, initial)
	if wasErr != nil || nowErr != nil {
		return nil, nil, nil, nil
	}
	canKeep := inheritanceKeep(project, before, after, castValue)
	shots, err := changedShots(before, after, previous.Fingerprints, next.Fingerprints, true, func(id string) (string, error) {
		old, newInput := previous.Inputs[id], next.Inputs[id]
		if canKeep(old, newInput) {
			return "", nil
		}
		return reasonAt(old, newInput), nil
	})
	return shots, previous.Fingerprints, next.Fingerprints, err
}

// AffectedSceneIDs возвращает планы с изменёнными отпечатками и производные от них.
// Сценарные предложения публикуют реестр и представления без переноса приёмки. Сравнение
// показывает последствия смены отпечатков, включая последствия для зависимого материала.
func AffectedSceneIDs(before, after any, previous, next *dynvalue.Object) ([]string, error) {
	if before == nil || previous == nil {
		ids := []string{}
		for _, scene := range sceneList(after) {
			ids = append(ids, dynvalue.ToString(dynvalue.Get(scene, "id")))
		}
		return ids, nil
	}
	shots, err := changedShots(before, after, previous, next, false, func(string) (string, error) { return textImpactStaging, nil })
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(shots))
	for _, shot := range shots {
		ids = append(ids, shot.id)
	}
	return ids, nil
}

// changedShots — планы after, чей отпечаток в next отличается от previous, с причиной reason, плюс
// производные (derived_from.shot) от них. Пустая причина означает автоматический перенос.
// transferDerived включает перенос подтверждения материала при автоматическом переносе источника
// сценария. При явной правке источника производный план получает предупреждение.
// Порядок — порядок планов after; повтор кода повторяется и в ответе. Без прежнего
// реестра или отпечатков (previous или next — nil) — пусто.
func changedShots(before, after any, previous, next *dynvalue.Object, transferDerived bool, reason func(id string) (string, error)) ([]affected, error) {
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
		source := derivedshot.Source(scene)
		if sourceReason, sourceChanged := changed[source]; source != "" && sourceChanged && changed[id] == "" {
			if sourceReason != "" {
				changed[id] = textImpactDerived(source)
			} else if transferDerived {
				changed[id] = ""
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

// impactDraft выбирает постановку для сравнения до обращения к производству.
// При ошибках сохраняем предварительную оценку по введённым значениям.
func impactDraft(project string, draft any) any {
	if prepared, err := scenario.PrepareScenes(project, draft); err == nil {
		return prepared
	}
	return draft
}

// SaveImpact — scenario.saveImpact (scenesSaveImpact): что затронет сохранение черновика.
// Состояние и наличие производства берутся из производственного вида сохранённого реестра — того
// же, что на страницах планов; план вне сохранённого реестра — planned без производства. Ничего не пишет.
func SaveImpact(project string, draft any) (Impact, error) {
	return RestoreImpact(project, impactDraft(project, draft))
}

// RestoreImpact сравнивает с постановкой, которая попадёт на диск без дальнейшей
// обработки. Возврат точки Git сохраняет даже пробелы в направлении части,
// поэтому нормализация только одной стороны исказила бы отпечатки планов.
func RestoreImpact(project string, registry any) (Impact, error) {
	saved := readRegistry(project)
	shots, previous, next, err := affectedShots(project, saved, registry)
	if err != nil {
		return Impact{}, err
	}
	return impactOf(project, shots, registry, previous, next)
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
// поля файла и записей; reviews — новые подтверждения source_review производных планов из ids
// (sourceReviews), nil — без них. Записи shots упорядочиваются по номеру плана (устойчиво;
// нечисловые номера сохраняют взаимный порядок).
func writeAcceptedFingerprints(project string, ids []string, updates map[string]string, reviews map[string]*dynvalue.Object) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	return writeAcceptedFingerprintsLocked(project, ids, updates, reviews, lock)
}

// writeAcceptedFingerprintsLocked сохраняет соседние решения в статусе под общей блокировкой.
// keepFingerprints включает в ту же границу чтения, по которым решает переносить отпечатки.
func writeAcceptedFingerprintsLocked(project string, ids []string, updates map[string]string, reviews map[string]*dynvalue.Object, lock *projectfs.ProjectLock) error {
	if len(ids) == 0 && len(reviews) == 0 {
		return nil
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	current, err := writableStatus(project)
	if err != nil {
		return err
	}
	status := current
	if status == nil {
		status = dynvalue.NewObject()
		status.Set("schema_version", 1.0)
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
	// Подтверждение может достаться и плану, чьё принятие уже перенесено прежней попыткой
	// сохранения (повтор после сбоя): его запись уже есть и только дополняется.
	reviewed := make([]string, 0, len(reviews))
	for id := range reviews {
		reviewed = append(reviewed, id)
	}
	sort.Strings(reviewed)
	for _, id := range reviewed {
		entry := dynvalue.NewObject()
		if previous, ok := dynvalue.AsObject(shots.Value(id)); ok {
			entry = dynvalue.Spread(previous)
		}
		entry.Set("source_review", reviews[id])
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
	if err := writeFile(filepath.Join(project, statusPath), scenario.Encode(status)); err != nil {
		return err
	}
	lock.Changed()
	return nil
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

// pendingPackage — непринятый пакет плана shot, подготовленный по отпечатку from.
type pendingPackage struct {
	directory string
	shot      string
	from      string
}

// pendingPackages — пакеты plan/batches и plan/awaiting, не принятые и подготовленные по отпечатку
// плана из одного из fingerprints (первый совпавший — from): по прежним отпечаткам их перенос
// перештамповывает (restampPackages), а оценка сохранения по прежним и новым понимает, есть ли у
// попытки что продолжать (keepPlans). Нечитаемый workflow.json пропускается.
func pendingPackages(project string, fingerprints ...*dynvalue.Object) ([]pendingPackage, error) {
	result := []pendingPackage{}
	for _, base := range []string{"batches", "awaiting"} {
		folder := filepath.Join(project, "plan", base)
		if !dynvalue.Exists(folder) {
			continue
		}
		entries, err := dynvalue.ReadDir(folder)
		if err != nil {
			return nil, err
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
			if dynvalue.StrictEqual(dynvalue.Get(workflow, "stage"), "accepted") {
				continue
			}
			for _, fingerprint := range fingerprints {
				from, hasFrom := fingerprint.Value(shot).(string)
				if hasFrom && dynvalue.StrictEqual(dynvalue.Get(workflow, "scene_sha256"), from) {
					result = append(result, pendingPackage{directory: filepath.Join(folder, name), shot: shot, from: from})
					break
				}
			}
		}
	}
	return result, nil
}

// restampPackages — непринятые пакеты затронутых планов shots, подготовленные по прежнему
// отпечатку (pendingPackages), получают новый.
func restampPackages(project string, shots map[string]bool, previous, next *dynvalue.Object) error {
	packages, err := pendingPackages(project, previous)
	if err != nil {
		return err
	}
	for _, item := range packages {
		to := dynvalue.ToString(next.Value(item.shot))
		if !shots[item.shot] || item.from == to {
			continue
		}
		if _, err := restampPackage(item.directory, item.from, to); err != nil {
			return err
		}
	}
	return nil
}

// keepPlan — что перенос keepFingerprints сохранит у плана, если пользователь его оставит:
// принятие комплекта и (или) непринятую попытку.
type keepPlan struct {
	acceptance bool
	attempt    bool
}

// compatibleAcceptance сверяет комплект с будущим окном теми же данными, что читает сборка:
// ID, фактическое видео, FPS и число кадров. Исторический источник производного комплекта
// менять нельзя: source_review подтверждает новый отпечаток прежнего источника, но не его замену.
func compatibleAcceptance(project string, registry, scene any) bool {
	id, _ := dynvalue.Get(scene, "id").(string)
	manifest, ok := dynvalue.ReadJSONFile(filepath.Join(project, "assets", "shots", id, "manifest.json"))
	if !ok || acceptance.ReadAcceptedVideo(project, id) == nil {
		return false
	}
	start, end := dynvalue.Get(scene, "start_frame"), dynvalue.Get(scene, "end_frame_exclusive")
	if !dynvalue.IsInteger(start) || !dynvalue.IsInteger(end) || dynvalue.ToNumber(end) <= dynvalue.ToNumber(start) ||
		!dynvalue.StrictEqual(dynvalue.GetPath(manifest, "accepted_edit", "fps"), dynvalue.Get(registry, "fps")) ||
		!dynvalue.StrictEqual(dynvalue.GetPath(manifest, "accepted_edit", "frames"), dynvalue.ToNumber(end)-dynvalue.ToNumber(start)) {
		return false
	}
	source := dynvalue.GetPath(scene, "derived_from", "shot")
	derived := dynvalue.StrictEqual(dynvalue.Get(manifest, "kind"), "derived_video")
	if dynvalue.Truthy(source) || derived {
		return derived && dynvalue.Truthy(source) && dynvalue.StrictEqual(dynvalue.GetPath(manifest, "generation", "source_shot"), source)
	}
	return true
}

// keepPlans — то же правило, что у самого переноса, для оценки сохранения: окно выбора не должно
// обещать перенос, который ничего не даст. Принятие сохраняется, если комплект свеж до правки
// (state — состояние плана по сохранённому реестру, у производного плана — и по источнику) или
// уже перенесён на новый отпечаток прежней попыткой этого сохранения (повтор после сбоя записи).
// Производный план теряет принятие вместе с источником из того же списка, чьё принятие не
// сохраняется. Попытка продолжается, если есть непринятый пакет по прежнему или уже новому
// отпечатку. registry — реестр после правки; previous и next — отпечатки до и после неё.
func keepPlans(project string, shots []affected, states map[string]production.ShotState, registry any, previous, next *dynvalue.Object) (map[string]keepPlan, error) {
	result := map[string]keepPlan{}
	if previous == nil || next == nil {
		return result, nil
	}
	stored := acceptedFingerprints(project)
	listed := map[string]bool{}
	for _, shot := range shots {
		listed[shot.id] = true
		state := states[shot.id]
		was, _ := previous.Value(shot.id).(string)
		now, _ := next.Value(shot.id).(string)
		plan := result[shot.id]
		scene, _ := findScene(registry, shot.id)
		plan.acceptance = compatibleAcceptance(project, registry, scene) && state.Accepted &&
			(state.State == production.StateCompleted || now != "" && now != was && stored[shot.id] == now)
		result[shot.id] = plan
	}
	status, _ := dynvalue.ReadJSONFile(filepath.Join(project, statusPath))
	for _, scene := range sceneList(registry) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		source, _ := dynvalue.GetPath(scene, "derived_from", "shot").(string)
		plan, ok := result[id]
		if !ok || source == "" || !listed[source] {
			continue
		}
		// Повтор после сбоя: прежняя попытка перенесла принятие источника и подтверждение этого плана
		// на новый отпечаток источника, а собственный отпечаток плана правка не меняет. До записи
		// реестра план выглядит устаревшим по источнику, но сохранение вернёт его принятым.
		own, _ := next.Value(id).(string)
		sourceNow, _ := next.Value(source).(string)
		if !plan.acceptance && compatibleAcceptance(project, registry, scene) && states[id].Accepted && own != "" && stored[id] == own && result[source].acceptance &&
			sourceNow != "" && dynvalue.StrictEqual(dynvalue.GetPath(status, "shots", id, "source_review", "source_scene_sha256"), sourceNow) {
			plan.acceptance = true
		}
		if !result[source].acceptance {
			plan.acceptance = false
		}
		result[id] = plan
	}
	packages, err := pendingPackages(project, previous, next)
	if err != nil {
		return nil, err
	}
	for _, item := range packages {
		if plan, ok := result[item.shot]; ok {
			plan.attempt = true
			result[item.shot] = plan
		}
	}
	return result, nil
}

// SaveScenesWithMode — scenario.saveScenes с режимом. production: при нерелевантном наследовании
// принятие переносится автоматически. keep: все затронутые планы, принятые и подготовленные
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
// уже соответствует исправленным записям. При нерелевантном наследовании перенос автоматический.
func SaveScenesKeeping(project string, data any, keep []string) (*dynvalue.Object, error) {
	if len(keep) == 0 {
		return saveKeeping(project, data, nil)
	}
	return saveKeeping(project, data, func(id string) bool { return slices.Contains(keep, id) })
}

// saveKeeping — запись реестра и перенос отпечатков принятия и пакетов для планов с пустой
// причиной или оставленных keep. nil keep означает обычное сохранение с автопереносом.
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
	shots, previous, next, err := affectedShots(project, before, prepared)
	if err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	for _, shot := range shots {
		if shot.reason == "" || keep != nil && keep(shot.id) {
			kept[shot.id] = true
		}
	}
	if len(kept) > 0 {
		if keep == nil {
			if _, err := writableStatus(project); err != nil {
				return nil, err
			}
		}
		if err := keepFingerprints(project, prepared, shots, previous, next, func(id string) bool { return kept[id] }); err != nil {
			return nil, err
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
// по прежнему отпечатку, перештамповываются. Производный план, оставленный принятым вместе со своим
// источником, получает подтверждение source_review на новый отпечаток источника (sourceReviews).
// registry — реестр, который будет записан; previous и next — отпечатки до и после записи.
func keepFingerprints(project string, registry any, shots []affected, previous, next *dynvalue.Object, keep func(string) bool) error {
	lock := projectfs.LockProject(project)
	set, err := keepFingerprintsLocked(project, registry, shots, previous, next, keep, lock)
	lock.Unlock()
	if err != nil {
		return err
	}
	return restampPackages(project, set, previous, next)
}

// keepFingerprintsLocked читает отпечатки и source_review и меняет статус в одной границе.
// Пакеты перештамповываются после её завершения: их перенос сохраняет прежний порядок повтора.
func keepFingerprintsLocked(project string, registry any, shots []affected, previous, next *dynvalue.Object, keep func(string) bool, lock *projectfs.ProjectLock) (map[string]bool, error) {
	if err := projectfs.CheckWrite(project); err != nil {
		return nil, err
	}
	stored := acceptedFingerprints(project)
	states, err := production.ShotStates(project)
	if err != nil {
		return nil, err
	}
	plans, err := keepPlans(project, shots, states, registry, previous, next)
	if err != nil {
		return nil, err
	}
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
		if plans[shot.id].acceptance && stored[shot.id] != "" && stored[shot.id] == was && now != "" {
			ids = append(ids, shot.id)
			updates[shot.id] = now
		}
	}
	// Принятие на новом отпечатке: перенесено сейчас или прежней попыткой этого сохранения,
	// упавшей позже (повтор после сбоя записи, в том числе с другим выбором).
	moved := func(id string) bool {
		was, _ := previous.Value(id).(string)
		now, _ := next.Value(id).(string)
		return updates[id] != "" || plans[id].acceptance && set[id] && now != "" && now != was && stored[id] == now
	}
	reviews := sourceReviews(project, registry, moved, previous, next)
	if err := writeAcceptedFingerprintsLocked(project, ids, updates, reviews, lock); err != nil {
		return nil, err
	}
	return set, nil
}

// sourceReviews — подтверждения source_review для производных планов, чьё принятие переходит на
// новый отпечаток (moved) вместе с принятием их источника, когда отпечаток источника меняется.
// Принятый производный план сверяет отпечаток источника, записанный при приёмке; без подтверждения
// он показал бы «Материал источника изменился», хотя пользователь оставил источник принятым.
// Подтверждение пишется, только если план до правки был свеж по источнику — той же сверкой, что
// acceptance.Compute: действующее source_review (ключ есть) — объект с этим источником, прежним
// отпечатком источника и текущими роликами источника и плана; иначе квитанция generation комплекта
// с прежним отпечатком и текущим роликом источника. Действующее подтверждение получает новый
// отпечаток источника, без него создаётся новое с SHA роликов. Квитанция комплекта не меняется:
// она хранит историческое происхождение. Иначе план остаётся устаревшим, как и был.
func sourceReviews(project string, registry any, moved func(string) bool, previous, next *dynvalue.Object) map[string]*dynvalue.Object {
	result := map[string]*dynvalue.Object{}
	status, _ := dynvalue.ReadJSONFile(filepath.Join(project, statusPath))
	for _, scene := range sceneList(registry) {
		id := dynvalue.ToString(dynvalue.Get(scene, "id"))
		source, _ := dynvalue.GetPath(scene, "derived_from", "shot").(string)
		was, _ := previous.Value(source).(string)
		now, _ := next.Value(source).(string)
		if source == "" || was == "" || now == "" || was == now || !moved(id) || !moved(source) {
			continue
		}
		sourceVideo := acceptance.ReadSourceVideo(project, source)
		own := acceptance.ReadAcceptedVideo(project, id)
		if sourceVideo == nil || own == nil {
			continue
		}
		if entry, ok := dynvalue.AsObject(dynvalue.GetPath(status, "shots", id)); ok && entry.Has("source_review") {
			existing, ok := dynvalue.AsObject(entry.Value("source_review"))
			// Ровно четыре поля, как требует сверка: лишнее делает подтверждение недействительным.
			if ok && existing.Len() == 4 && dynvalue.StrictEqual(existing.Value("source_shot"), source) &&
				dynvalue.StrictEqual(existing.Value("source_scene_sha256"), was) &&
				dynvalue.StrictEqual(existing.Value("source_accepted_video_sha256"), sourceVideo.AcceptedVideoSha256) &&
				dynvalue.StrictEqual(existing.Value("accepted_video_sha256"), own.AcceptedVideoSha256) {
				review := existing.Clone()
				review.Set("source_scene_sha256", now)
				result[id] = review
			}
			continue
		}
		manifest, _ := dynvalue.ReadJSONFile(filepath.Join(project, "assets", "shots", id, "manifest.json"))
		generation := dynvalue.Get(manifest, "generation")
		if !dynvalue.StrictEqual(dynvalue.Get(manifest, "kind"), "derived_video") ||
			!dynvalue.StrictEqual(dynvalue.Get(generation, "source_shot"), source) ||
			!dynvalue.StrictEqual(dynvalue.Get(generation, "source_scene_sha256"), was) ||
			!dynvalue.StrictEqual(dynvalue.Get(generation, "source_accepted_video_sha256"), sourceVideo.AcceptedVideoSha256) {
			continue
		}
		review := dynvalue.NewObject()
		review.Set("source_shot", source)
		review.Set("source_scene_sha256", now)
		review.Set("source_accepted_video_sha256", sourceVideo.AcceptedVideoSha256)
		review.Set("accepted_video_sha256", own.AcceptedVideoSha256)
		result[id] = review
	}
	return result
}
