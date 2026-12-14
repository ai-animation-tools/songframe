package spend

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"songframe/internal/projectfs"
)

// Источники записей журнала без плана (Entry.Source). Записи планов источника не имеют.
const (
	// SourceCasting — платная генерация референса на странице «Кастинг»: план у неё нет, папка
	// попытки — запрос в архиве референса plan/reference-images/<ID>.
	SourceCasting = "casting"
	// SourceOutside — расход вне приложения, внесённый пользователем строкой (пробы и правки на
	// сайте сервиса): дата, сумма, единица и примечание; правится и удаляется по ID.
	SourceOutside = "outside"
)

// Тексты отказов записей вне плана.
const (
	textDateInvalid     = "Дата — день в формате ГГГГ-ММ-ДД."
	textNoteRequired    = "Напишите примечание: на что ушёл расход."
	textKindInvalid     = "Вид расхода — видео или изображение."
	textOutsideAmount   = "Сумма — целое число больше 0."
	textProviderInvalid = "Для кредитов укажите сервис: у разных сервисов свои кредиты."
	textOutsideMissing  = "Строка расхода не найдена: обновите страницу."
	textDateKnown       = "У записи уже есть дата."
)

// Устаревший ID при правке и удалении означает один и тот же отказ до записи.
var errOutsideMissing = errors.New(textOutsideMissing)

// noteLimit — длина подписи генерации кастинга в символах: начало описания, по которому её узнают.
const noteLimit = 80

// RecordCasting записывает в журнал платную генерацию референса «Кастинга» по её папке запроса
// requestDir внутри проекта (request.json и attempt.json, как у отправок планов). Вызывается после
// отправки: одна генерация — одна запись (правило same), повторный вызов обновляет её списание,
// дата ставится один раз. Неотправленный запрос и папка вне проекта ничего не пишут. prompt —
// описание генерации: его начало становится подписью строки.
func RecordCasting(root, requestDir, prompt string) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	relative, err := filepath.Rel(root, requestDir)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return nil
	}
	item, ok := readRequest(requestDir, filepath.ToSlash(relative))
	if !ok || !item.sent {
		return nil
	}
	entry := item.entry
	entry.Shot, entry.Source, entry.Note = "", SourceCasting, shortNote(prompt)
	entries, err := readJournal(root)
	if err != nil {
		return err
	}
	next := merge(entries, []live{{entry: entry, sent: true}})
	stampNew(entries, next, now())
	return write(root, next)
}

// shortNote — первая строка текста не длиннее noteLimit символов.
func shortNote(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) <= noteLimit {
		return line
	}
	return strings.TrimSpace(string([]rune(line)[:noteLimit])) + "…"
}

// Outside — строка расхода вне приложения, как её вводит пользователь.
type Outside struct {
	// Date — день расхода ГГГГ-ММ-ДД.
	Date string `json:"date"`
	// Kind — video или image.
	Kind   string  `json:"kind"`
	Amount float64 `json:"amount"`
	// Unit — credits, RUB или USD.
	Unit string `json:"unit"`
	// Provider — сервис, чьи это кредиты; обязателен для credits, иначе может быть пустым.
	Provider string `json:"provider"`
	Note     string `json:"note"`
}

// checkOutside — проверенная строка: дата RFC 3339 начала дня UTC и обрезанное примечание.
func checkOutside(value Outside) (Outside, string, error) {
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(value.Date))
	if err != nil {
		return value, "", errors.New(textDateInvalid)
	}
	if value.Kind != "video" && value.Kind != "image" {
		return value, "", errors.New(textKindInvalid)
	}
	if value.Amount <= 0 || value.Amount != float64(int64(value.Amount)) {
		return value, "", errors.New(textOutsideAmount)
	}
	if !slices.Contains(Units, value.Unit) {
		return value, "", errors.New(textUnitInvalid)
	}
	value.Provider = strings.TrimSpace(value.Provider)
	if value.Unit == "credits" && value.Provider == "" {
		return value, "", errors.New(textProviderInvalid)
	}
	value.Note = strings.TrimSpace(value.Note)
	if value.Note == "" {
		return value, "", errors.New(textNoteRequired)
	}
	return value, day.UTC().Format(time.RFC3339), nil
}

// outsideEntry — запись журнала строки вне приложения.
func outsideEntry(id string, value Outside, at string) Entry {
	amount, unit := value.Amount, value.Unit
	return Entry{ID: id, Source: SourceOutside, Kind: value.Kind, Provider: value.Provider, Status: StatusManual, Amount: &amount, Unit: &unit,
		Note: value.Note, At: at, UserAmount: true}
}

// AddOutside добавляет строку расхода вне приложения и возвращает её ID.
func AddOutside(root string, value Outside) (string, error) {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	value, at, err := checkOutside(value)
	if err != nil {
		return "", err
	}
	entries, err := readJournal(root)
	if err != nil {
		return "", err
	}
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	id := hex.EncodeToString(bytes)
	return id, write(root, append(entries, outsideEntry(id, value, at)))
}

// UpdateOutside заменяет строку вне приложения с ID id.
func UpdateOutside(root, id string, value Outside) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	value, at, err := checkOutside(value)
	if err != nil {
		return err
	}
	entries, err := readJournal(root)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(entries, func(entry Entry) bool { return entry.Source == SourceOutside && entry.ID == id })
	if id == "" || index < 0 {
		return errOutsideMissing
	}
	entries[index] = outsideEntry(id, value, at)
	return write(root, entries)
}

// DeleteOutside удаляет строку вне приложения с ID id. Другие записи так не удаляются: отправки
// оплачены, а материал плана убирается вместе с попыткой.
func DeleteOutside(root, id string) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	entries, err := readJournal(root)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(entries, func(entry Entry) bool { return entry.Source == SourceOutside && entry.ID == id })
	if id == "" || index < 0 {
		return errOutsideMissing
	}
	return write(root, slices.Delete(entries, index, index+1))
}

// write — журнал целиком, атомарно.
func write(root string, entries []Entry) error {
	if err := projectfs.CheckWrite(root); err != nil {
		return err
	}
	return projectfs.WriteJSON(filepath.Join(root, filepath.FromSlash(File)), journal{SchemaVersion: 1, Entries: entries})
}

// SetDate указывает день записи ref, у которой даты нет (запись старше даты в журнале). Дату,
// поставленную приложением, так не меняют: она записана в момент расхода. Живые запросы сначала
// переносятся в журнал; файлы попыток не меняются.
func SetDate(root string, ref Ref, date string) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(date))
	if err != nil {
		return errors.New(textDateInvalid)
	}
	if err := syncDiscarding(root, ""); err != nil {
		return err
	}
	entries, err := readJournal(root)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(entries, func(entry Entry) bool {
		return entry.Source != SourceOutside && ref.matches(entry)
	})
	if index < 0 {
		return errors.New(textEntryMissing)
	}
	if entries[index].At != "" {
		return errors.New(textDateKnown)
	}
	entries[index].At = day.UTC().Format(time.RFC3339)
	return write(root, entries)
}
