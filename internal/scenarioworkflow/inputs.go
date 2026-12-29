package scenarioworkflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/scenario"
	"songframe/internal/schemes"
	"songframe/internal/sourceinputs"
	"songframe/internal/timing"
)

// Входы сценарного прохода: опись исходников, разметка и документы проекта
// с проверками готовности и SHA-256 всех файлов, от которых зависит предложение. Снимок хешей
// запоминается при запуске агента и сверяется перед применением: любое изменение входа делает
// предложение устаревшим.

// hashes — путь файла проекта → SHA-256 (nil — файла нет). Порядок ключей — порядок добавления
// путей: он сохраняется в записи прохода и зафиксирован эталонами.
type hashes struct {
	keys   []string
	values map[string]*string
}

func newHashes() *hashes { return &hashes{values: map[string]*string{}} }

// set добавляет или заменяет хеш пути.
func (h *hashes) set(path string, value *string) {
	if _, ok := h.values[path]; !ok {
		h.keys = append(h.keys, path)
	}
	h.values[path] = value
}

// get — хеш пути и признак его наличия в снимке.
func (h *hashes) get(path string) (*string, bool) {
	value, ok := h.values[path]
	return value, ok
}

// matches — одинаковые наборы путей и хешей (порядок не важен).
func (h *hashes) matches(other *hashes) bool {
	if other == nil || len(h.keys) != len(other.keys) {
		return false
	}
	for _, key := range h.keys {
		value, ok := other.values[key]
		if !ok || !sameDigest(h.values[key], value) {
			return false
		}
	}
	return true
}

// object — снимок как объект JSON (null для отсутствующего файла).
func (h *hashes) object() *dynvalue.Object {
	result := dynvalue.NewObject()
	for _, key := range h.keys {
		if value := h.values[key]; value != nil {
			result.Set(key, *value)
		} else {
			result.Set(key, nil)
		}
	}
	return result
}

// changedCategories — виды входов утверждения, чьи хеши в current отличаются хотя бы от одного
// снимка: "sources" (любой файл source/*, включая добавленные и удалённые), "timing", "cast",
// "treatment" (части сценария, partsKey) в этом порядке.
func changedCategories(current *hashes, snapshots ...*hashes) []string {
	found := map[string]bool{}
	mark := func(path string) {
		switch {
		case strings.HasPrefix(path, "source/"):
			found["sources"] = true
		case path == "plan/audio/timing.json":
			found["timing"] = true
		case path == "plan/cast.json":
			found["cast"] = true
		case path == partsKey:
			found["treatment"] = true
		}
	}
	for _, snapshot := range snapshots {
		for _, key := range current.keys {
			if value, ok := snapshot.get(key); !ok || !sameDigest(current.values[key], value) {
				mark(key)
			}
		}
		for _, key := range snapshot.keys {
			if _, ok := current.get(key); !ok {
				mark(key)
			}
		}
	}
	return orderedCategories(found)
}

// inputCategories — виды входов утверждения в порядке показа.
var inputCategories = []string{"sources", "timing", "cast", "treatment"}

// orderedCategories — отмеченные виды в порядке inputCategories; неизвестные отбрасываются.
func orderedCategories(found map[string]bool) []string {
	result := []string{}
	for _, category := range inputCategories {
		if found[category] {
			result = append(result, category)
		}
	}
	return result
}

// mergeCategories — объединение списков видов входов в порядке inputCategories.
func mergeCategories(lists ...[]string) []string {
	found := map[string]bool{}
	for _, list := range lists {
		for _, category := range list {
			found[category] = true
		}
	}
	return orderedCategories(found)
}

// hashesFrom — снимок из проверенной записи прохода (checkHashes).
func hashesFrom(value any) *hashes {
	result := newHashes()
	record, _ := dynvalue.AsObject(value)
	if record == nil {
		return result
	}
	for _, key := range record.Keys() {
		if text, ok := record.Value(key).(string); ok {
			result.set(key, &text)
		} else {
			result.set(key, nil)
		}
	}
	return result
}

func sameDigest(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

// digestText — SHA-256 байтов в шестнадцатеричной записи.
func digestText(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// partsKey — ключ снимка для частей сценария: логлайна и списка частей plan/scenes.json без
// планов. Утверждение пары «кастинг и части» опирается на него, а не на хеш всего сценария:
// правка планов не отменяет утверждение частей.
const partsKey = "plan/scenes.json#parts"

// schemesKey — вход постановки планов: проекция schemes.AgentView без цвета редактора.
// Отсутствие схем тоже запоминается, чтобы появление первой схемы меняло снимок.
const schemesKey = "plan/schemes.json"

// partsDigest — SHA-256 проекции частей (scenario.TreatmentOf) сценария data в записи Encode;
// nil, если сценарий не читается как объект JSON (тогда частей нет).
func partsDigest(data []byte) *string {
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
	if err != nil || !dynvalue.IsRecord(value) {
		return nil
	}
	text := digestText(scenario.Encode(scenario.TreatmentOf(value)))
	return &text
}

// fileHash — для source/manifest.json — отпечаток входов, для partsKey — отпечаток частей
// сценария, для schemesKey — проекция схем для агента без цвета, для остальных путей —
// SHA-256 байтов; nil — файла или схем для агента нет. Схемы следуют контракту AgentView:
// нечитаемый документ не попадает в контекст и даёт nil. Для остальных файлов ошибка чтения
// существующего файла возвращается ошибкой, а не «нет файла».
//
// SHA-256 байтов берётся из кэша filedigest: вид прохода опрашивается при каждом обновлении
// страницы производства, а неизменные исходники (изображения и аудио) иначе перечитывались бы
// целиком каждый раз. Если кэш файл не отдал (нет пути, не файл, ошибка чтения), путь проходит
// прежнее чтение, чтобы различить «нет файла» и ошибку.
func fileHash(project, relative string) (*string, error) {
	if relative == schemesKey {
		view, ok := schemes.AgentView(project)
		if !ok {
			return nil, nil
		}
		text := digestText([]byte(dynvalue.Stringify(view)))
		return &text, nil
	}
	file := relative
	if relative == partsKey {
		file = "plan/scenes.json"
	}
	if relative != partsKey && relative != "source/manifest.json" {
		if digest, ok := filedigest.File(filepath.Join(project, filepath.FromSlash(file))); ok {
			return &digest, nil
		}
	}
	data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(file)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, dynvalue.FsError("open", filepath.Join(project, filepath.FromSlash(file)), err)
	}
	if relative == partsKey {
		return partsDigest(data), nil
	}
	var text string
	if relative == "source/manifest.json" {
		text = sourceinputs.DigestBytes(data)
	} else {
		text = digestText(data)
	}
	return &text, nil
}

// snapshotMatches — все пути снимка имеют прежние хеши.
func snapshotMatches(project string, expected *hashes) (bool, error) {
	for _, key := range expected.keys {
		current, err := fileHash(project, key)
		if err != nil {
			return false, err
		}
		if !sameDigest(current, expected.values[key]) {
			return false, nil
		}
	}
	return true, nil
}

// readJSON — документ проекта: null для отсутствующего файла, иначе разбор текста UTF-8 в дерево
// dynvalue. Ошибка разбора — текст разборщика dynvalue.
func readJSON(project, relative string) (any, error) {
	path := filepath.Join(project, filepath.FromSlash(relative))
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, dynvalue.FsError("open", path, err)
	}
	return dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
}

var (
	shotFolder = regexp.MustCompile(`^M\d{2}(?:\.\d+)?$`)
)

// lstat — lstat без ошибки для отсутствующего пути.
func lstat(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

// fixedViews — производные виды с постоянными путями.
var fixedViews = []string{
	"ROADMAP.md",
	"plan/edit-list.md",
	"plan/storyboard.md",
	"plan/context/characters.md",
	"plan/audio/timing.md",
	"assets/shots/manifest.json",
	"plan/animatic/cards/manifest.json",
}

// scenarioOutputPaths — известные производные виды проекта, включая
// отсутствующие фиксированные, существующие PNG карточек и README комплектов. Входят в снимок
// предложения до запуска агента, чтобы появление нового производного файла делало его устаревшим.
func scenarioOutputPaths(project string) ([]string, error) {
	outputs := map[string]bool{}
	for _, path := range fixedViews {
		outputs[path] = true
	}
	cards := filepath.Join(project, "plan", "animatic", "cards")
	info, err := lstat(cards)
	if err != nil {
		return nil, err
	}
	if info != nil {
		if !info.IsDir() {
			return nil, errors.New(textCardsDirectoryRequired)
		}
		entries, err := os.ReadDir(cards)
		if err != nil {
			return nil, dynvalue.FsError("scandir", cards, err)
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".png") {
				outputs["plan/animatic/cards/"+entry.Name()] = true
			}
		}
	}
	shots := filepath.Join(project, "assets", "shots")
	info, err = lstat(shots)
	if err != nil {
		return nil, err
	}
	if info != nil {
		if !info.IsDir() {
			return nil, errors.New(textShotsDirectoryRequired)
		}
		entries, err := os.ReadDir(shots)
		if err != nil {
			return nil, dynvalue.FsError("scandir", shots, err)
		}
		for _, entry := range entries {
			if shotFolder.MatchString(entry.Name()) {
				if readme, _ := lstat(filepath.Join(shots, entry.Name(), "README.md")); readme != nil {
					outputs["assets/shots/"+entry.Name()+"/README.md"] = true
				}
			}
		}
	}
	result := make([]string, 0, len(outputs))
	for path := range outputs {
		result = append(result, path)
	}
	// Сортировка путей по кодовым единицам UTF-16.
	sort.Slice(result, func(i, j int) bool { return dynvalue.LessUTF16(result[i], result[j]) })
	return result, nil
}

// inputs — входы проходов с числовыми границами, проверки сценария и совета.
type inputs struct {
	project   string
	documents Documents
	manifest  *dynvalue.Object
	timing    *dynvalue.Object
	// duration — duration_decoded разметки; nil, если разметка не прошла проверку.
	duration *float64
	hashes   *hashes
	// approval — часть снимка, на которую опирается утверждение пары: исходники, разметка,
	// кастинг и части сценария (partsKey).
	approval *hashes
	// problems — препятствия запуску прохода частей (исходники, разметка); documentProblems —
	// проблемы документов сценария.
	problems, documentProblems []string
	pairValid, scenesValid     bool
	timingProblem              string
	hasCastImage               bool
	// scenesRevisable — общие входы пригодны; пометки выбранных планов исправляет агент.
	scenesRevisable bool
	scenesReady     bool
	// treatmentDraft — части сценария прочитаны черновиком с проблемами ValidateTreatment.
	treatmentDraft bool
}

// sourcePath — путь из описи или кастинга внутри source/ с прямыми слешами.
func sourcePath(project string, value any) (string, error) {
	path, ok := value.(string)
	if !ok || path == "" || dynvalue.IsAbs(path) {
		return "", errors.New(textSourcePathUnreadable)
	}
	base := filepath.Join(project, "source")
	local := dynvalue.Relative(base, dynvalue.Resolve(base, path))
	if strings.HasPrefix(local, "..") || dynvalue.IsAbs(local) {
		return "", errors.New(textSourceOutsideProject)
	}
	return "source/" + strings.ReplaceAll(local, "\\", "/"), nil
}

// orderedSet — множество путей в порядке добавления: порядок попадает в снимок хешей.
type orderedSet struct {
	items []string
	seen  map[string]bool
}

func (s *orderedSet) add(path string) {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if !s.seen[path] {
		s.seen[path] = true
		s.items = append(s.items, path)
	}
}

// readInputs — входы прохода для проекта. Ошибка — только исключение до сбора проблем (нет папки
// проекта, повреждённая папка карточек); остальное — проблемы вида.
func readInputs(path string) (*inputs, error) {
	project, err := dynvalue.Realpath(path)
	if err != nil {
		return nil, err
	}
	result := &inputs{project: project, problems: []string{}, documentProblems: []string{}}
	paths := &orderedSet{}
	for _, item := range []string{"plan/project.json", "plan/production-status.json", "source/manifest.json", "source/track.mp3", "source/text.md",
		"source/description.md", "plan/audio/timing.json", "plan/cast.json", "plan/scenes.json", schemesKey} {
		paths.add(item)
	}
	outputs, err := scenarioOutputPaths(project)
	if err != nil {
		return nil, err
	}
	for _, item := range outputs {
		paths.add(item)
	}
	if err := readSources(result, paths); err != nil {
		result.problems = append(result.problems, err.Error())
	}
	readDocuments(result)
	castImagesValid := true
	if result.documents.Cast != nil {
		for _, entity := range arrayItems(dynvalue.Get(result.documents.Cast, "entities")) {
			for _, image := range arrayItems(dynvalue.Get(entity, "images")) {
				result.hasCastImage = true
				relative, err := sourcePath(project, image)
				if err == nil {
					paths.add(relative)
					if !dynvalue.Exists(filepath.Join(project, filepath.FromSlash(relative))) {
						err = errors.New(textCastImageMissing(dynvalue.ToString(dynvalue.Get(entity, "name")), relative))
					}
				}
				if err != nil {
					castImagesValid = false
					result.documentProblems = append(result.documentProblems, err.Error())
				}
			}
		}
	}
	if result.documents.Cast != nil && result.documents.Treatment != nil && castImagesValid && !result.treatmentDraft {
		if err := checkTreatmentCast(result.documents.Cast, result.documents.Treatment); err != nil {
			result.documentProblems = append(result.documentProblems, err.Error())
		} else {
			result.pairValid = true
		}
	}
	if result.documents.Scenes != nil {
		sceneProblems, err := scenario.ValidateScenes(result.documents.Scenes, result.documents.Cast, scenario.ExpectedFPS(project, result.documents.Scenes), durationValue(result.duration))
		if err != nil {
			return nil, err
		}
		// Проблемы частей уже добавлены при чтении документов (scenes.json: …); здесь — только
		// проблемы планов. Сценарий из одних частей планов ещё не имеет.
		if len(arrayItems(dynvalue.Get(result.documents.Scenes, "scenes"))) > 0 {
			result.documentProblems = append(result.documentProblems, sceneProblems...)
			result.scenesValid = len(sceneProblems) == 0
		}
		if result.scenesValid && result.documents.Cast != nil && result.duration != nil {
			result.scenesRevisable = checkScenesReadiness(result.documents.Scenes, result.documents.Cast, *result.duration, scenario.ExpectedFPS(project, result.documents.Scenes), []string{}) == nil
			if err := checkReadyScenes(result.documents.Scenes, result.documents.Cast, *result.duration, scenario.ExpectedFPS(project, result.documents.Scenes)); err != nil {
				result.documentProblems = append(result.documentProblems, strings.Split(err.Error(), "\n")...)
			} else {
				result.scenesReady = true
			}
		}
	}
	result.hashes = newHashes()
	result.approval = newHashes()
	for _, item := range paths.items {
		value, err := fileHash(project, item)
		if err != nil {
			return nil, err
		}
		result.hashes.set(item, value)
		// Решение автора относится к постановке. Ожидающее предложение
		// по-прежнему сверяется с полным набором файлов в hashes.
		switch item {
		case "source/track.mp3", "source/text.md", "source/description.md", "plan/audio/timing.json":
			result.approval.set(item, value)
		case "source/manifest.json":
			result.approval.set(item, documentDigest(scenario.StorySources(result.manifest)))
		case "plan/cast.json":
			result.approval.set(item, documentDigest(scenario.CastComposition(result.documents.Cast)))
		}
	}
	parts, err := fileHash(project, partsKey)
	if err != nil {
		return nil, err
	}
	result.approval.set(partsKey, parts)
	return result, nil
}

// materialHashes включает фактические файлы для проверок и для сверки
// решений, в которых автор утвердил весь комплект вместе с постановкой.
func (i *inputs) materialHashes() *hashes {
	result := newHashes()
	for _, key := range i.hashes.keys {
		if strings.HasPrefix(key, "source/") || key == "plan/audio/timing.json" || key == "plan/cast.json" {
			result.set(key, i.hashes.values[key])
		}
	}
	result.set(partsKey, i.approval.values[partsKey])
	return result
}

// matchesApproval принимает решение по полному комплекту только при точном
// совпадении. Отделить смену вида от смены роли по одному хешу файла нельзя.
func (i *inputs) matchesApproval(saved any) bool {
	h := hashesFrom(saved)
	return h.matches(i.approval) || h.matches(i.materialHashes())
}

// sourceChanged — ошибка несовпадения SHA-256 файла исходников: указатель Git LFS вместо
// содержимого (клип склонирован без git lfs pull) получает отдельный понятный текст, остальное —
// текст changed вызывающего.
func sourceChanged(project, relative string, changed func(string) string) error {
	if text, ok := filedigest.LFSPointerProblem(filepath.Join(project, filepath.FromSlash(relative)), relative); ok {
		return errors.New(text)
	}
	return errors.New(changed(relative))
}

// sourceRecord возвращает путь и контрольную сумму обязательного исходника.
// Набор обязательных файлов и способ чтения зависят от прохода.
func sourceRecord(project string, record any, required string) (string, string, error) {
	expected, ok := dynvalue.Get(record, "sha256").(string)
	if !ok {
		return "", "", errors.New(required)
	}
	relative, err := sourcePath(project, dynvalue.Get(record, "path"))
	return relative, expected, err
}

// readManifest проверяет общую часть описи. Состав референсов проверяют
// только проходы, которым нужны изображения.
func readManifest(project string) (*dynvalue.Object, error) {
	raw, err := readJSON(project, sourceinputs.ManifestPath)
	if err != nil {
		return nil, err
	}
	manifest, ok := dynvalue.AsObject(raw)
	if !ok || !dynvalue.StrictEqual(manifest.Value("schema_version"), 1.0) {
		return nil, errors.New(textSourcesMissing)
	}
	return manifest, nil
}

// readSources проверяет исходники проходов с числовыми границами.
// Первая ошибка прерывает проверку, в том числе при расхождении разметки с треком или текстом.
func readSources(result *inputs, paths *orderedSet) error {
	project := result.project
	if !dynvalue.Exists(filepath.Join(project, "plan", "project.json")) {
		return errors.New(textProjectSettingsUnreadable)
	}
	manifest, err := readManifest(project)
	if err != nil {
		return err
	}
	if !dynvalue.IsArray(manifest.Value("references")) {
		return errors.New(textSourcesMissing)
	}
	// Совет использует опись и её пути даже без готового трека или при неверном изображении.
	// Строгая проверка прохода ниже по-прежнему возвращает первую проблему исходников.
	result.manifest = manifest
	records := []any{manifest.Value("track"), manifest.Value("lyrics"), manifest.Value("idea")}
	for _, reference := range arrayItems(manifest.Value("references")) {
		records = append(records, arrayItems(dynvalue.Get(reference, "files"))...)
	}
	for _, record := range records {
		if relative, err := sourcePath(project, dynvalue.Get(record, "path")); err == nil {
			paths.add(relative)
		}
	}
	// Все распознанные пути уже в снимке, даже если проверка прервётся.
	verify := func(record any, required string, changed func(string) string) error {
		relative, expected, err := sourceRecord(project, record, required)
		if err != nil {
			return err
		}
		current, err := fileHash(project, relative)
		if err != nil {
			return err
		}
		if current == nil || *current != expected {
			return sourceChanged(project, relative, changed)
		}
		return nil
	}
	for _, key := range []string{"track", "lyrics", "idea"} {
		if err := verify(manifest.Value(key), textScenarioSourcesRequired, textSourceFileChanged); err != nil {
			return err
		}
	}
	for _, item := range arrayItems(manifest.Value("references")) {
		reference, ok := dynvalue.AsObject(item)
		valid := ok && dynvalue.IsArray(reference.Value("files"))
		for _, key := range []string{"id", "kind", "name", "short_name", "description"} {
			valid = valid && isString(reference.Value(key))
		}
		if !valid {
			return errors.New(textSourceReferenceInvalid)
		}
		for _, file := range arrayItems(reference.Value("files")) {
			if err := verify(file, textSourceImageInvalid, textSourceImageChanged); err != nil {
				return err
			}
		}
	}
	err = readPlanTiming(result, manifest)
	if err != nil {
		result.timingProblem = err.Error()
	}
	return err
}

// readPlanTiming отделяет ошибки разметки от ошибок исходников для перехода к нужному редактору.
func readPlanTiming(result *inputs, manifest *dynvalue.Object) error {
	project := result.project
	rawTiming, err := readJSON(project, "plan/audio/timing.json")
	if err != nil {
		return err
	}
	timingDocument, ok := dynvalue.AsObject(rawTiming)
	if !ok || !validTiming(timingDocument) {
		return errors.New(textScenarioTimingRequired)
	}
	result.timing = timingDocument
	duration := timingDocument.Value("duration_decoded").(float64)
	result.duration = &duration
	text, err := os.ReadFile(filepath.Join(project, "source", "text.md"))
	if err != nil {
		return dynvalue.FsError("open", filepath.Join(project, "source", "text.md"), err)
	}
	lyricsText := dynvalue.DecodeUTF8(text)
	lyrics := timing.ParseLyricsLines(lyricsText)
	problems, err := timing.Validate(timingDocument, lyrics, &duration)
	if err != nil {
		return err
	}
	if !dynvalue.StrictEqual(timingDocument.Value("sha256"), dynvalue.GetPath(manifest, "track", "sha256")) {
		problems = append(problems, textTimingTrackMismatch)
	}
	if timing.LyricsSourceChanged(timingDocument, timing.LyricsFingerprint(lyricsText)) {
		problems = append(problems, textTimingLyricsMismatch)
	}
	covered := map[float64]bool{}
	unverified := false
	for _, line := range arrayItems(timingDocument.Value("lines")) {
		if dynvalue.Get(line, "verified") != true {
			unverified = true
		}
		covered[dynvalue.Get(line, "source_line").(float64)] = true
	}
	if unverified {
		problems = append(problems, textTimingUnverified)
	}
	for _, line := range lyrics {
		if !line.Header && dynvalue.Trim(line.Text) != "" && !covered[float64(line.Number)] {
			problems = append(problems, textTimingIncomplete)
			break
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, " "))
	}
	return nil
}

// validTiming — проверка формы разметки: версия 2, непустые строки с целыми id и
// source_line, числовыми границами и флагом verified, части с конечными границами и
// положительная конечная duration_decoded.
func validTiming(document *dynvalue.Object) bool {
	lines, linesOK := dynvalue.AsArray(document.Value("lines"))
	sections, sectionsOK := dynvalue.AsArray(document.Value("sections"))
	duration, durationOK := document.Value("duration_decoded").(float64)
	if !dynvalue.StrictEqual(document.Value("version"), 2.0) || !linesOK || len(lines) == 0 || !sectionsOK || !durationOK ||
		!dynvalue.IsFinite(duration) || duration <= 0 {
		return false
	}
	for _, item := range lines {
		line, ok := dynvalue.AsObject(item)
		_, startOK := dynvalue.Get(item, "start").(float64)
		_, endOK := dynvalue.Get(item, "end").(float64)
		_, verifiedOK := dynvalue.Get(item, "verified").(bool)
		if !ok || !dynvalue.IsInteger(line.Value("id")) || !dynvalue.IsInteger(line.Value("source_line")) || !startOK || !endOK || !verifiedOK {
			return false
		}
	}
	for _, item := range sections {
		part, ok := dynvalue.AsObject(item)
		start, startOK := dynvalue.Get(item, "start").(float64)
		end, endOK := dynvalue.Get(item, "end").(float64)
		if !ok || !isString(part.Value("name")) || !startOK || !dynvalue.IsFinite(start) || !endOK || !dynvalue.IsFinite(end) {
			return false
		}
	}
	return true
}

// scenarioCast проверяет структуру карточек и берёт канонические описания
// референсов из описи того же клипа, включая предыдущую часть истории.
func scenarioCast(raw, manifest any) (any, error) {
	normalized, err := cast.Normalize(raw, cast.LoadDefaults())
	if err != nil {
		return nil, err
	}
	return cast.ProjectDescriptions(normalized, manifest)
}

// readDocuments — разбор plan/cast.json и plan/scenes.json. Проблема документа — «<имя>.json:
// <текст>», документ тогда считается отсутствующим.
//
// Части сценария (scenario.TreatmentOf) читаются черновиком (структурная нормализация), как их
// сохраняет редактор; проблемы scenario.ValidateTreatment добавляются текстом «scenes.json: …»,
// но черновик остаётся в документах. Так первый проход агентом начинается с черновика
// пользователя, а ручное утверждение пары и проход планов требуют частей без проблем (pairValid).
func readDocuments(result *inputs) {
	for _, key := range []string{"cast", "scenes"} {
		raw, err := readJSON(result.project, "plan/"+key+".json")
		if err == nil && raw != nil {
			switch key {
			case "cast":
				var manifest any
				if result.manifest != nil {
					manifest = result.manifest
				}
				result.documents.Cast, err = scenarioCast(raw, manifest)
			case "scenes":
				var draft *dynvalue.Object
				draft, err = scenario.NormalizeTreatmentDraft(scenario.TreatmentOf(raw))
				if err == nil {
					err = checkScenesShape(raw)
				}
				if err == nil {
					result.documents.Scenes = raw
					result.documents.Treatment = draft
					var problems []string
					problems, err = scenario.ValidateTreatment(draft, durationValue(result.duration), scenario.ExpectedFPS(result.project, raw))
					if err == nil && len(problems) > 0 {
						err = errors.New(strings.Join(problems, " "))
					}
					result.treatmentDraft = err != nil
					if scenario.AwaitingDistribution(raw) {
						// Оставляем пару неутверждаемой, но не требуем создать части до задания.
						err = nil
					}
				}
			}
		}
		if err != nil {
			result.documentProblems = append(result.documentProblems, key+".json: "+err.Error())
		}
	}
}

// durationValue — длительность для validateTreatment: число или null.
func durationValue(duration *float64) any {
	if duration == nil {
		return nil
	}
	return *duration
}
