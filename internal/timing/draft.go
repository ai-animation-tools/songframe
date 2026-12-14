package timing

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Сборка черновика plan/audio/timing.json после автоматической разметки (результат
// зафиксирован эталоном testdata/golden/timing-draft): подтверждённые строки прежней разметки
// переносятся без изменений при совпадении входов, если не выбран пересчёт всех строк.
// Сомнительные пути становятся кандидатами. Новые границы не публикуются,
// если они пересекаются между собой или с подтверждёнными строками.
//
// Акустику (выделение вокала и CTC) выполняет internal/songml; сюда приходит готовый Recognition.
// Значения прежнего файла читаются с различием целых и дробных (draftjson.go), чтобы перенесённые строки и
// числа записывались байт в байт в формате черновика.

// AlignmentModel — подпись акустической модели в recognition.alignment и в статусе черновика:
// распознавания слов нет, границы даёт CTC-модель.
const AlignmentModel = "wav2vec2-large-xlsr-53-russian ONNX CTC"

// ctcNote — заметка новой строки, найденной акустическим выравниванием.
const ctcNote = "Границы уточнены по выделенному вокалу и исходному тексту; " + unverified + "."

const (
	unverified  = "сверка на слух не выполнена"
	minLength   = 0.3
	timeEpsilon = 1e-9
	sourceTrack = "source/track.mp3"
	clockText   = "Секунды от начала декодированного звука, не SMPTE"
	gapMinimum  = 2.0
)

// Сообщения автоматической разметки; текст показывается в причине задания без изменений.
var (
	errNoLyrics   = errors.New("В source/text.md нет строк песни.")
	errDuration   = errors.New("Неверная длительность трека или результата выравнивания по вокалу.")
	errCandidate  = errors.New("В сомнительном кандидате есть неверные границы, оценка или причина сомнения.")
	errNoMatch    = errors.New("Не удалось сопоставить ни одной строки с аудио. Прежняя разметка сохранена; задайте границы вручную или выберите другую модель.")
	errConflict   = errors.New("Новые границы конфликтуют между собой или с подтверждёнными строками. Прежняя разметка сохранена; исправьте границы вручную.")
	errNotNumeric = errors.New("В разметке есть нечисловые значения. Прежний JSON сохранён.")
	// errPrevious — прежний файл с неожиданной структурой: разметка не записывается, причина
	// объясняет, как продолжить.
	errPrevious = errors.New("Прежняя разметка имеет неожиданную структуру. Исправьте её вручную или запустите разметку заново без сохранения подтверждённых строк.")
)

// Segment — строка, принятая акустическим выравниванием (сегмент recognition).
// Start/End — секунды декодированного вокала без округления.
type Segment struct {
	SourceLine int
	Start, End float64
}

// Candidate — сомнительный акустический путь для ручной проверки (candidates recognition).
type Candidate struct {
	SourceLine    int
	Start, End    float64
	Reason        string
	AcousticScore float64
}

// Recognition — итог акустического выравнивания для сборки черновика.
type Recognition struct {
	Segments   []Segment
	Candidates []Candidate
	// DecodedDuration — длительность декодированного вокала (отсчёты 16 кГц / 16000).
	DecodedDuration float64
}

// isDraftSpace — пробельный символ черновика: пробелы Unicode и разделители \x1c–\x1f.
func isDraftSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

// stripDraft — текст без крайних пробельных символов isDraftSpace.
func stripDraft(text string) string { return strings.TrimFunc(text, isDraftSpace) }

// splitDraftLines — строки текста: перевод строки — \n, \r, \r\n (как один), \v, \f, \x1c–\x1e,
// U+0085, U+2028 и U+2029; пустого хвоста после последнего перевода нет.
func splitDraftLines(text string) []string {
	var lines []string
	start := 0
	for index := 0; index < len(text); {
		r, size := utf8.DecodeRuneInString(text[index:])
		switch r {
		case '\n', '\v', '\f', '\x1c', '\x1d', '\x1e', '\u0085', ' ', ' ':
			lines = append(lines, text[start:index])
			start = index + size
		case '\r':
			lines = append(lines, text[start:index])
			if strings.HasPrefix(text[index+size:], "\n") {
				size++
			}
			start = index + size
		}
		index += size
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// Регулярные выражения разбора текста для черновика; пробелы и цифры — Unicode-классы
// (\p{Z}, \p{Nd}), а не ASCII-классы RE2.
var (
	draftHeader       = regexp.MustCompile(`^\[([^\[\]]+)\]$`)
	draftMarkdown     = regexp.MustCompile(`^(?:#{1,6}[\s\p{Z}\x1c-\x1f\x85]|[-*+][\s\p{Z}\x1c-\x1f\x85]|\p{Nd}+[.)][\s\p{Z}\x1c-\x1f\x85]|` + "```" + `|~~~)`)
	draftSectionTitle = regexp.MustCompile(`(?i)^(?:[а-яёa-z]+[\s\p{Z}\x1c-\x1f\x85]+){0,2}(?:припев|куплет|бридж|интро|вступление|аутро|проигрыш|кода|финал|запев)(?:[\s\p{Z}\x1c-\x1f\x85]+(?:[а-яёa-z]+|\p{Nd}+)){0,2}[:.]?$`)
	draftAutoNote     = regexp.MustCompile(`^(?:(?:Совпало [0-9]+ из [0-9]+ слов|Совпали все [0-9]+ слов|Слова не распознаны, оценка по соседним строкам|Границы уточнены по выделенному вокалу и исходному тексту); ` + regexp.QuoteMeta(unverified) + `\.)$`)
	draftLinesNote    = regexp.MustCompile(`^(?:строки [1-9]\p{Nd}*–[1-9]\p{Nd}*)$`)
	draftInterlude    = regexp.MustCompile(`^(?:Проигрыш после «.+»)$`)
)

// LyricLine — строка песни для разметки: физический номер (1-based) и текст без крайних пробелов.
type LyricLine struct {
	Number int
	Text   string
}

// При автоматической разметке это сообщение относится и к названиям секций без скобок.
const draftMarkdownMessage = "Строка %s: слова песни пишутся обычным текстом, секции — как [Припев], без Markdown и нумерации."

// LyricLines — строки песни без пустых и заголовков; ошибка формата
// заголовка или Markdown останавливает разметку до долгого вычисления.
func LyricLines(text string) ([]LyricLine, error) {
	var lines []LyricLine
	for index, raw := range splitDraftLines(strings.TrimLeft(text, "\ufeff")) {
		number := index + 1
		line := stripDraft(raw)
		section := draftHeader.FindStringSubmatch(line)
		if strings.ContainsAny(line, "[]") && (section == nil || stripDraft(section[1]) == "") {
			return nil, fmt.Errorf(lyricsInvalidHeader, strconv.Itoa(number))
		}
		if draftMarkdown.MatchString(line) || draftSectionTitle.MatchString(line) {
			return nil, fmt.Errorf(draftMarkdownMessage, strconv.Itoa(number))
		}
		if line != "" && section == nil {
			lines = append(lines, LyricLine{number, line})
		}
	}
	return lines, nil
}

// textPart — часть песни по заголовку: имя и номера первой и последней строки.
type textPart struct {
	name        string
	first, last int
}

// textSections — части песни по заголовкам: строки до первого заголовка идут в «Без названия».
func textSections(text string) []textPart {
	var parts []*textPart
	var current *textPart
	for index, raw := range splitDraftLines(strings.TrimLeft(text, "\ufeff")) {
		line := stripDraft(raw)
		if header := draftHeader.FindStringSubmatch(line); header != nil {
			current = &textPart{name: stripDraft(header[1])}
			parts = append(parts, current)
		} else if line != "" {
			if current == nil {
				current = &textPart{name: "Без названия"}
				parts = append(parts, current)
			}
			if current.first == 0 {
				current.first = index + 1
			}
			current.last = index + 1
		}
	}
	result := []textPart{}
	for _, part := range parts {
		if part.first != 0 {
			result = append(result, *part)
		}
	}
	return result
}

// valueKey — ключ значения для сравнения по равенству: равные числа (3, 3.0, true и 1) дают один ключ.
// ok=false — значение не сравнивается как ключ (список или объект): структура прежнего файла неверна.
func valueKey(value any) (string, bool) {
	switch item := value.(type) {
	case nil:
		return "n", true
	case bool:
		if item {
			return "1", true
		}
		return "0", true
	case exactInt:
		return item.text, true
	case float64:
		if !math.IsInf(item, 0) && !math.IsNaN(item) && item == math.Trunc(item) {
			return strconv.FormatFloat(item, 'f', -1, 64), true
		}
		text, _ := formatDraftFloat(item)
		return "f:" + text, true
	case string:
		return "s:" + item, true
	}
	return "", false
}

// lineKey — ключ номера строки исходного текста.
func lineKey(number int) string { return strconv.Itoa(number) }

// asObject — элемент как объект; иное значение означает неожиданную структуру прежнего файла.
func asObject(value any) (*draftObject, error) {
	object, ok := value.(*draftObject)
	if !ok {
		return nil, errPrevious
	}
	return object, nil
}

// previousList — список прежнего файла по ключу: нет файла или ключа — пустой список, иное не-список — ошибка.
func previousList(previous *draftObject, key string) ([]any, error) {
	if previous == nil {
		return nil, nil
	}
	value, ok := previous.get(key)
	if !ok {
		return nil, nil
	}
	items, isList := value.([]any)
	if !isList {
		return nil, errPrevious
	}
	return items, nil
}

// CheckDraftSource допускает перенос только после сверки исходников. Вызывается до расчёта
// акустики и при сборке, в том числе если исполнитель передаёт готовые синтетические границы.
func CheckDraftSource(previous any, sha256, lyricsSHA string, reset bool) error {
	if previous == nil || reset {
		return nil
	}
	old, ok := previous.(*draftObject)
	if !ok {
		return errPrevious
	}
	if _, known := old.get("sha256"); !known {
		return errPrevious
	}
	trackMatch, lyricsMatch := draftSourceMatch(old, sha256, lyricsSHA)
	if !trackMatch {
		return errors.New(trackRecalculate)
	}
	if _, known := old.get(lyricsFingerprintKey); !known {
		return errors.New(lyricsUnbound)
	}
	if !lyricsMatch {
		return errors.New(lyricsRecalculate)
	}
	return nil
}

// draftSourceMatch проверяет пригодность независимых данных ручного редактора для пересчёта.
func draftSourceMatch(old *draftObject, sha256, lyricsSHA string) (track, lyrics bool) {
	if old == nil {
		return false, false
	}
	oldTrack, _ := old.get("sha256")
	oldLyrics, _ := old.get(lyricsFingerprintKey)
	return sha256 != "" && oldTrack == sha256, oldLyrics == lyricsSHA
}

// BuildDraft собирает черновик разметки по акустическому выравниванию. previous — прежний
// timing.json в модели draftjson.go (nil — файла нет, damagedPrevious — файл непригоден). duration — длительность
// контейнера по ffprobe, округлённая до миллисекунд. sha256 — SHA исходного трека.
//
// reset — пересчёт всех строк: подтверждения прежнего файла снимаются и границы всех строк
// пересчитываются. Ручные заметки и очередь требуют того же текста, ручные части — того же
// трека. Дополнительные поля пригодного корня сохраняются. При сбросе непригодная
// структура прежних данных не останавливает разметку: черновик строится без прежнего файла.
func BuildDraft(text string, recognition Recognition, duration float64, previous any, sha256 string, reset bool) (*draftObject, error) {
	draft, err := buildDraft(text, recognition, duration, previous, sha256, reset)
	if reset && previous != nil && errors.Is(err, errPrevious) {
		return buildDraft(text, recognition, duration, nil, sha256, reset)
	}
	return draft, err
}

// buildDraft — сборка черновика BuildDraft для одного прежнего файла; ошибки его структуры
// возвращаются как errPrevious.
func buildDraft(text string, recognition Recognition, duration float64, previous any, sha256 string, reset bool) (*draftObject, error) {
	decoded := recognition.DecodedDuration
	for _, value := range []float64{duration, decoded} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			return nil, errDuration
		}
	}
	lines, err := LyricLines(text)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, errNoLyrics
	}
	old, ok := previous.(*draftObject)
	if previous != nil && !ok {
		return nil, errPrevious
	}
	lyricsSHA := LyricsFingerprint(text)
	if err := CheckDraftSource(previous, sha256, lyricsSHA, reset); err != nil {
		return nil, err
	}
	sameTrack, sameLyrics := draftSourceMatch(old, sha256, lyricsSHA)
	var oldLyrics, oldSections *draftObject
	if sameLyrics {
		oldLyrics = old
	}
	if sameTrack {
		oldSections = old
	}
	segments := map[int]Segment{}
	for _, segment := range recognition.Segments {
		segments[segment.SourceLine] = segment
	}

	// Обычный пересчёт уже подтвердил оба входа. Полный снимает все подтверждения.
	kept := map[string]*draftObject{}
	if !reset {
		if kept, err = verifiedLines(old); err != nil {
			return nil, err
		}
	}
	retained, err := retainedNotes(oldLyrics)
	if err != nil {
		return nil, err
	}

	resultLines := []*draftObject{}
	for index, line := range lines {
		if previousLine, ok := kept[lineKey(line.Number)]; ok {
			copied := previousLine.clone()
			copied.set("id", newExactInt(index+1))
			resultLines = append(resultLines, copied)
			continue
		}
		segment, ok := segments[line.Number]
		if !ok {
			continue
		}
		note := ctcNote
		if value, ok := retained[lineKey(line.Number)]; ok {
			note = timingVerificationNote(value, false)
		}
		entry := newDraftObject()
		entry.set("id", newExactInt(index+1))
		entry.set("source_line", newExactInt(line.Number))
		entry.set("start", roundMillis(segment.Start))
		entry.set("end", roundMillis(segment.End))
		entry.set("verified", false)
		entry.set("note", note)
		resultLines = append(resultLines, entry)
	}

	assigned := map[string]bool{}
	for _, line := range resultLines {
		key, hashable := valueKey(line.values["source_line"])
		if !hashable {
			return nil, errPrevious
		}
		assigned[key] = true
	}
	numbers := map[int]int{}
	for index, line := range lines {
		numbers[line.Number] = index + 1
	}
	candidates := []*draftObject{}
	seen := map[int]bool{}
	for _, item := range recognition.Candidates {
		if _, known := numbers[item.SourceLine]; !known || seen[item.SourceLine] {
			return nil, errors.New("Неверный или повторный source_line сомнительного кандидата.")
		}
		seen[item.SourceLine] = true
		if !finite(item.Start) || !finite(item.End) || item.Start < 0 || item.End <= item.Start || item.End > duration+0.5 ||
			stripDraft(item.Reason) == "" || !finite(item.AcousticScore) || item.AcousticScore < 0 || item.AcousticScore > 1 {
			return nil, errCandidate
		}
		if assigned[lineKey(item.SourceLine)] {
			continue
		}
		entry := newDraftObject()
		entry.set("source_line", newExactInt(item.SourceLine))
		entry.set("start", item.Start)
		entry.set("end", item.End)
		entry.set("reason", item.Reason)
		entry.set("acoustic_score", item.AcousticScore)
		if note, ok := retained[lineKey(item.SourceLine)]; ok {
			entry.set("note", timingVerificationNote(note, false))
		}
		candidates = append(candidates, entry)
	}
	if len(resultLines) == 0 && len(candidates) == 0 {
		return nil, errNoMatch
	}
	// После пропусков номера плотные, физические source_line не меняются.
	members := map[string]*draftObject{}
	for index, line := range resultLines {
		line.set("id", newExactInt(index+1))
		key, _ := valueKey(line.values["source_line"])
		members[key] = line
	}
	for _, candidate := range candidates {
		number, _ := candidate.values["source_line"].(exactInt).int()
		member := candidate.clone()
		member.set("id", newExactInt(numbers[number]))
		members[lineKey(number)] = member
	}
	previousSections, err := sectionsOf(oldSections)
	if err != nil {
		return nil, err
	}
	sections, err := resolveDraftSections(previousSections, textSections(text), members, duration, len(candidates) > 0 || len(resultLines) < len(lines))
	if err != nil {
		return nil, err
	}
	if err := checkLines(resultLines, duration); err != nil {
		return nil, err
	}

	verified := 0
	for _, line := range resultLines {
		if value, _ := line.get("verified"); truthy(value) {
			verified++
		}
	}
	missing := len(lines) - len(resultLines) - len(candidates)
	status := "Разметка подтверждена на слух."
	if verified != len(resultLines) || missing != 0 || len(candidates) > 0 {
		status = fmt.Sprintf("Автоматическая разметка по вокалу (%s); подтверждено на слух %d из %d строк.", AlignmentModel, verified, len(lines))
	}
	if len(candidates) > 0 {
		status += fmt.Sprintf(" Предложений для ручной проверки: %d.", len(candidates))
	}
	if missing != 0 {
		status += fmt.Sprintf(" Не найдено строк: %d; укажите их границы вручную.", missing)
	}
	order, err := lineOrder(lines, oldLyrics)
	if err != nil {
		return nil, err
	}
	result := newDraftObject()
	result.set("version", newExactInt(2))
	result.set("status", status)
	result.set("source", sourceTrack)
	result.set("sha256", sha256)
	result.set(lyricsFingerprintKey, lyricsSHA)
	result.set("duration_decoded", decoded)
	result.set("duration_container", duration)
	result.set("clock", clockText)
	result.set("lines", objectList(resultLines))
	result.set("candidates", objectList(candidates))
	result.set("line_order", order)
	result.set("sections", sections)
	// Пересчёт владеет штатными полями; расширения пригодного корня остаются и при reset.
	// Используем модель черновика напрямую, чтобы не потерять точные целые в метаданных.
	if old != nil {
		for _, key := range old.keys {
			if _, present := result.get(key); !present {
				result.set(key, old.values[key])
			}
		}
	}
	// Ручная карта тоже входит в публикацию: нечисловые значения не портят прежний файл.
	if _, err := encodeDraftJSON(result); err != nil {
		return nil, errNotNumeric
	}
	return result, nil
}

// verifiedLines — подтверждённые строки прежнего файла по номеру строки текста; они переносятся
// в черновик без изменений.
func verifiedLines(previous *draftObject) (map[string]*draftObject, error) {
	previousLines, err := previousList(previous, "lines")
	if err != nil {
		return nil, err
	}
	kept := map[string]*draftObject{}
	for _, value := range previousLines {
		line, err := asObject(value)
		if err != nil {
			return nil, err
		}
		verified, _ := line.get("verified")
		number, _ := line.get("source_line")
		if truthy(verified) && isIntegerValue(number) {
			key, _ := valueKey(number)
			kept[key] = line
		}
	}
	return kept, nil
}

// retainedNotes — ручные заметки прежнего файла по номеру строки текста. Заметка кандидата —
// ручная правка текста; непустая заметка прежней строки важнее, а автоматическая (draftAutoNote)
// не переносится: новая строка получает свежую автоматическую заметку.
func retainedNotes(previous *draftObject) (map[string]string, error) {
	retained := map[string]string{}
	previousCandidates, err := previousList(previous, "candidates")
	if err != nil {
		return nil, err
	}
	for _, value := range previousCandidates {
		item, err := asObject(value)
		if err != nil {
			return nil, err
		}
		if note, ok := item.values["note"].(string); ok {
			number, exists := item.get("source_line")
			key, hashable := valueKey(number)
			if !exists || !hashable {
				return nil, errPrevious
			}
			retained[key] = note
		}
	}
	previousLines, err := previousList(previous, "lines")
	if err != nil {
		return nil, err
	}
	for _, value := range previousLines {
		item, err := asObject(value)
		if err != nil {
			return nil, err
		}
		if note, ok := item.values["note"].(string); ok && stripDraft(note) != "" && !draftAutoNote.MatchString(note) {
			number, exists := item.get("source_line")
			key, hashable := valueKey(number)
			if !exists || !hashable {
				return nil, errPrevious
			}
			retained[key] = note
		}
	}
	return retained, nil
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func objectList(items []*draftObject) []any {
	result := make([]any, len(items))
	for index, item := range items {
		result[index] = item
	}
	return result
}

// checkLines — итоговая проверка align_lyrics: конечные границы в пределах трека, длина не
// меньше 300 мс (допуск только на двоичную погрешность) и отсутствие пересечений.
func checkLines(lines []*draftObject, duration float64) error {
	type bounds struct{ start, end float64 }
	ordered := make([]bounds, 0, len(lines))
	for _, line := range lines {
		start, okStart := line.get("start")
		end, okEnd := line.get("end")
		if !okStart || !okEnd {
			return errPrevious
		}
		startValue, isNumber := numberOf(start)
		endValue, isEndNumber := numberOf(end)
		if !isNumber || !isEndNumber {
			return errPrevious
		}
		ordered = append(ordered, bounds{startValue, endValue})
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].start < ordered[j].start })
	for index, line := range ordered {
		if !finite(line.start) || !finite(line.end) || line.start < 0 || line.end > duration+0.5 || line.end-line.start < minLength-timeEpsilon {
			return errConflict
		}
		if index > 0 && line.start < ordered[index-1].end-0.001 {
			return errConflict
		}
	}
	return nil
}

// lineOrder — очередь строк: ручная очередь по физическим номерам и новые строки в конце.
func lineOrder(lines []LyricLine, previous *draftObject) ([]any, error) {
	present := map[int]bool{}
	for _, line := range lines {
		present[line.Number] = true
	}
	result := []any{}
	added := map[int]bool{}
	if previous != nil {
		if value, ok := previous.get("line_order"); ok {
			if items, isList := value.([]any); isList {
				for _, item := range items {
					// Номер — только целое: bool сюда не входит.
					number, isInt := item.(exactInt)
					if !isInt {
						continue
					}
					value, fits := number.int()
					if fits && present[value] && !added[value] {
						added[value] = true
						result = append(result, newExactInt(value))
					}
				}
			}
		}
	}
	for _, line := range lines {
		if !added[line.Number] {
			result = append(result, newExactInt(line.Number))
		}
	}
	return result, nil
}

// sectionsOf — карта частей прежнего файла: ложное значение — нет карты, иной не-список — ошибка.
func sectionsOf(previous *draftObject) ([]any, error) {
	if previous == nil {
		return nil, nil
	}
	value, _ := previous.get("sections")
	if !truthy(value) {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, errPrevious
	}
	return items, nil
}

// isDraftAutoSection — автоматическую часть узнаём по origin или полной системной подписи.
func isDraftAutoSection(section *draftObject, names map[string]bool) (bool, error) {
	if origin, ok := section.get("origin"); ok {
		text, isText := origin.(string)
		return isText && text == "auto", nil
	}
	nameValue, ok := section.get("name")
	if !ok {
		nameValue = ""
	}
	noteValue, ok := section.get("note")
	if !ok {
		noteValue = ""
	}
	name, nameText := nameValue.(string)
	if !nameText {
		// Нестроковое имя — неверная структура прежнего файла.
		return false, errPrevious
	}
	note, noteText := noteValue.(string)
	if names[name] {
		if !noteText {
			return false, errPrevious
		}
		if draftLinesNote.MatchString(note) {
			return true, nil
		}
	}
	if (name == "Вступление" || draftInterlude.MatchString(name)) && noteText && note == "без вокала" {
		return true, nil
	}
	return name == "Финал без вокала" && noteText && note == "до конца трека", nil
}

// resolveDraftSections — карта частей черновика: полностью ручная карта остаётся как есть, у смешанной
// пересчитываются только автоматические части; ручные имеют приоритет по имени.
func resolveDraftSections(previous []any, parts []textPart, members map[string]*draftObject, duration float64, uncertain bool) ([]any, error) {
	names := map[string]bool{}
	for _, part := range parts {
		names[part.name] = true
	}
	var manual []*draftObject
	for _, value := range previous {
		section, err := asObject(value)
		if err != nil {
			return nil, err
		}
		auto, err := isDraftAutoSection(section, names)
		if err != nil {
			return nil, err
		}
		if !auto {
			// Проверяем переносимые секции до раннего возврата полностью ручной карты.
			// Форма совпадает с usableTiming: новый черновик должен открыться в редакторе.
			name, _ := section.get("name")
			_, nameOK := name.(string)
			start, _ := section.get("start")
			end, _ := section.get("end")
			startValue, startOK := numberOf(start)
			endValue, endOK := numberOf(end)
			_, startBool := start.(bool)
			_, endBool := end.(bool)
			origin, hasOrigin := section.get("origin")
			if !nameOK || !startOK || !endOK || startBool || endBool ||
				!finite(startValue) || !finite(endValue) || (hasOrigin && origin != "manual") {
				return nil, errPrevious
			}
			manual = append(manual, section)
		}
	}
	if len(previous) > 0 && len(manual) == len(previous) {
		return previous, nil
	}
	generated := buildDraftSections(parts, members, duration, uncertain)
	manualNames := map[string]bool{}
	for _, section := range manual {
		name, exists := section.get("name")
		key, hashable := valueKey(name)
		if !exists || !hashable {
			return nil, errPrevious
		}
		manualNames[key] = true
	}
	combined := append([]*draftObject{}, manual...)
	for _, section := range generated {
		key, _ := valueKey(section.values["name"])
		if !manualNames[key] {
			combined = append(combined, section)
		}
	}
	starts := make([]float64, len(combined))
	for index, section := range combined {
		value, exists := section.get("start")
		number, isNumber := numberOf(value)
		if !exists || !isNumber {
			return nil, errPrevious
		}
		starts[index] = number
	}
	indexes := make([]int, len(combined))
	for index := range indexes {
		indexes[index] = index
	}
	sort.SliceStable(indexes, func(i, j int) bool { return starts[indexes[i]] < starts[indexes[j]] })
	result := make([]any, len(combined))
	for position, index := range indexes {
		result[position] = combined[index]
	}
	return result, nil
}

// numberLess — a < b для чисел модели (целые, дробные и bool сравниваются по значению).
func numberLess(a, b any) bool {
	left, _ := numberOf(a)
	right, _ := numberOf(b)
	return left < right
}

// buildDraftSections — части песни по строкам и кандидатам; промежутки от 2 с без вокала
// называются только при полной карте, иначе — «Не размечено». Сохраняется тип чисел модели
// (min/max возвращают сам элемент, округление целого остаётся целым).
func buildDraftSections(parts []textPart, members map[string]*draftObject, duration float64, uncertain bool) []*draftObject {
	type named struct {
		name, note string
		start, end any
	}
	var groups []named
	for _, part := range parts {
		var list []*draftObject
		for number := part.first; number <= part.last; number++ {
			if member, ok := members[lineKey(number)]; ok {
				list = append(list, member)
			}
		}
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool { return numberLess(list[i].values["start"], list[j].values["start"]) })
		start, end := list[0].values["start"], list[0].values["end"]
		for _, member := range list[1:] {
			if numberLess(member.values["start"], start) {
				start = member.values["start"]
			}
			if numberLess(end, member.values["end"]) {
				end = member.values["end"]
			}
		}
		first, _ := list[0].values["id"].(exactInt)
		last, _ := list[len(list)-1].values["id"].(exactInt)
		groups = append(groups, named{part.name, "строки " + first.text + "–" + last.text, start, end})
	}
	sections := []*draftObject{}
	gap := func(name, note string, start, end any) *draftObject {
		if uncertain {
			name, note = "Не размечено", "границы вокала не подтверждены"
		}
		section := newDraftObject()
		section.set("name", name)
		section.set("start", roundMillis(start))
		section.set("end", roundMillis(end))
		section.set("note", note)
		section.set("origin", "auto")
		return section
	}
	var cursor any = 0.0
	for index, group := range groups {
		startValue, _ := numberOf(group.start)
		cursorValue, _ := numberOf(cursor)
		if startValue-cursorValue >= gapMinimum {
			name := "Вступление"
			if index > 0 {
				name = "Проигрыш после «" + groups[index-1].name + "»"
			}
			sections = append(sections, gap(name, "без вокала", cursor, group.start))
		}
		section := newDraftObject()
		section.set("name", group.name)
		section.set("start", roundMillis(group.start))
		section.set("end", roundMillis(group.end))
		section.set("note", group.note)
		section.set("origin", "auto")
		sections = append(sections, section)
		if numberLess(cursor, group.end) {
			cursor = group.end
		}
	}
	cursorValue, _ := numberOf(cursor)
	if duration != 0 && duration-cursorValue >= gapMinimum {
		sections = append(sections, gap("Финал без вокала", "до конца трека", cursor, duration))
	}
	return sections
}

// Пояснение короткого интервала дополняет замечание акустической модели.
const textShortInterval = "Акустический интервал слишком короткий; укажите границы вручную."

// FromAlignment переводит строки CTC-выравнивания в принятые сегменты и сомнительных кандидатов
// по правилам отбора: строка без пути не попадает никуда (её размечают вручную),
// строка с отметкой проверки или короче 300 мс — кандидат, если средняя вероятность не ниже 0,45,
// остальные — принятые неподтверждённые строки.
func FromAlignment(lines []AlignedLine, decodedDuration float64) Recognition {
	result := Recognition{Segments: []Segment{}, Candidates: []Candidate{}, DecodedDuration: decodedDuration}
	for _, line := range lines {
		if line.Start == nil || line.End == nil {
			continue
		}
		start, end := *line.Start, *line.End
		// Потеря пояснения не должна превращать предложение в строку разметки.
		// Неполного кандидата отклонит BuildDraft до записи файла.
		short := end-start < minLength-timeEpsilon
		if !line.ReviewRequired && !short {
			result.Segments = append(result.Segments, Segment{line.SourceLine, start, end})
			continue
		}
		reason := ""
		if line.ReviewRequired {
			reason = line.Reason
		}
		if short {
			reason = stripDraft(reason + " " + textShortInterval)
		}
		if line.AcousticScore >= 0.45 && end > start {
			result.Candidates = append(result.Candidates, Candidate{line.SourceLine, start, end, reason, line.AcousticScore})
		}
	}
	return result
}

// AlignedLine — строка итога songml.Align, нужная черновику (без зависимости timing от ORT).
type AlignedLine struct {
	SourceLine     int
	Start, End     *float64
	AcousticScore  float64
	ReviewRequired bool
	Reason         string
}

// EncodeDraft — байты timing.json в формате черновика (encodeDraftJSON: отступ два пробела, перевод строки в конце).
func EncodeDraft(draft *draftObject) ([]byte, error) {
	data, err := encodeDraftJSON(draft)
	if err != nil {
		return nil, errNotNumeric
	}
	return data, nil
}

// damagedPrevious отличает непригодные байты от отсутствующего файла (nil) в BuildDraft.
// Маркер сохраняет ошибку разбора до выбора обычного или явно полного пересчёта.
type damagedPrevious struct{}

// ParsePrevious читает существующий timing.json для переноса подтверждённых строк.
// Повреждённый или не-объектный файл возвращает маркер отказа, а не отсутствие данных.
func ParsePrevious(data []byte) any {
	if !utf8.Valid(data) {
		return damagedPrevious{}
	}
	value, err := parseDraftJSON(data)
	if err != nil {
		return damagedPrevious{}
	}
	if _, ok := value.(*draftObject); !ok {
		return damagedPrevious{}
	}
	return value
}
