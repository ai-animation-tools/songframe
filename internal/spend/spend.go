// Package spend ведёт журнал расходов проекта plan/spend.json — платные отправки планов и
// «Кастинга», стоимость материалов, созданных вне приложения, и строки расхода без плана — и
// считает по нему расход плана.
//
// Сведения об отправке живут в attempt.json запроса внутри папки попытки (plan/batches,
// plan/awaiting), а приёмка и «Удалить попытку» эти папки удаляют. Журнал сохраняет отправки до
// удаления: Sync переносит в него текущее состояние всех живых запросов и вызывается после
// отправки, перед приёмкой с очисткой, перед удалением попытки и после «генерация не создана».
// Удаление попытки убирает из журнала её ручные генерации и свои опоры (SyncDiscarding), отправки
// остаются. Расход плана — журнал, дополненный живыми запросами (живое состояние новее).
//
// Кроме отправок журнал хранит стоимость, которую указал пользователь: свои опоры (изображение,
// загруженное файлом, а не созданное провайдером изображений), исправленную цену видео вне приложения, сумму вместо
// неизвестного списания сервиса и цену принятого плана, у которого нет записи (комплект принят до
// появления журнала). Эти суммы живут только в журнале (SetAmount, AddAccepted): живое состояние
// попытки их не знает и при слиянии не стирает. Комплект принятого плана стоимость не хранит: его файлы защищены SHA, а замена
// видео не должна стирать деньги, уже потраченные на прежнее.
//
// Записи без плана (extra.go): платная генерация референса «Кастинга» записывается при отправке
// по её папке запроса (RecordCasting), строки расхода вне приложения ведёт пользователь на
// странице «Расход» (AddOutside, UpdateOutside, DeleteOutside).
//
// Если сервис не сообщил списание принятой отправки, расходом служит стоимость, которую
// пользователь видел и одобрил перед отправкой (quoted_credits попытки): запись помечена Estimated
// и правится как неизвестное списание. Сумма сервиса и сумма пользователя важнее оценки.
//
// У каждой записи есть дата возникновения расхода (At); записи без даты законны — дата неизвестна.
//
// Одна генерация учитывается один раз: запись с номером генерации совпадает с другой по
// провайдеру и номеру, запись без номера — по запросу и папке попытки.
// Поэтому перенос попытки в очередь, повторная приёмка и найденный позже номер генерации не
// удваивают расход, а повтор по сохранённому запросу (тот же SHA, новый номер) учитывается
// отдельно. Неизвестный расход не считается нулём, разные единицы не складываются.
package spend

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediafile"
	"songframe/internal/projectfs"
)

// File — журнал отправок от корня проекта.
const File = "plan/spend.json"

// Статусы записи журнала.
const (
	// StatusSent — сервис принял запрос и вернул номер генерации.
	StatusSent = "sent"
	// StatusUnknown — отправка начата, исход неизвестен: списание возможно, номера нет.
	StatusUnknown = "unknown"
	// StatusManual — материал создан вне приложения: видео ручной генерации или своё видео
	// (стоимость указал пользователь при загрузке или позже), своя опора (Frame) или принятый
	// план без записи (Attempt — папка комплекта assets/shots/Mxx).
	StatusManual = "manual"
)

// KitPrefix — начало Attempt у записи принятого плана без отправки в журнале (AddAccepted).
const KitPrefix = "assets/shots/"

// Entry — одна отправка запроса изображения или видео.
type Entry struct {
	// FinalSource связывает перевод с исходным заказом и после очистки рабочей папки.
	FinalSource string `json:"final_source,omitempty"`
	// Shot — план из request.json.
	Shot string `json:"shot"`
	// Attempt — папка попытки от корня проекта через «/» в момент последней записи.
	Attempt string `json:"attempt"`
	// Kind — image или video.
	Kind string `json:"kind"`
	// Provider — id провайдера запроса.
	Provider string `json:"provider"`
	// RequestSHA256 — SHA-256 замороженного запроса из attempt.json.
	RequestSHA256 string `json:"request_sha256"`
	// GenerationID — номер генерации у сервиса; null до него и у ручной генерации.
	GenerationID *string `json:"generation_id"`
	Status       string  `json:"status"`
	// Amount — фактический расход из ответа сервиса (credits_consumed) или стоимость ручной
	// генерации, указанная пользователем; null — неизвестен.
	Amount *float64 `json:"amount"`
	// Unit — единица расхода: currency таблицы цен провайдера или единица стоимости, указанной
	// пользователем (credits, RUB, USD); null — неизвестна.
	Unit *string `json:"unit"`
	// Frame — опора своей опоры (K01…); у отправок и видео отсутствует.
	Frame string `json:"frame,omitempty"`
	// FileSHA256 — SHA-256 файла своей опоры: заменённая опора — другая запись.
	FileSHA256 string `json:"file_sha256,omitempty"`
	// Quoted — стоимость, одобренная перед отправкой (quoted_credits попытки); nil — цена была
	// неизвестна или отправка не через одобрение.
	Quoted *float64 `json:"quoted,omitempty"`
	// Refunded — подтверждённый возврат. Amount хранит итог, исходное списание равно Amount + Refunded.
	Refunded float64 `json:"refunded_credits,omitempty"`
	// PriceInfo сохраняет основание оценки после очистки принятой попытки.
	PriceInfo string `json:"price_info,omitempty"`
	// Estimated — Amount взят из Quoted: сервис не сообщил списание, а пользователь сумму не указал.
	Estimated bool `json:"estimated,omitempty"`
	// UserAmount — сумму указал или исправил пользователь после загрузки: у материала вне
	// приложения она заменяет стоимость из попытки, у отправки — неизвестное списание (сообщённое
	// сервисом позже её заменяет). Попытка при этом не меняется: её файлы входят в токен результата.
	UserAmount bool `json:"user_amount,omitempty"`
	// At — когда расход возник, RFC 3339 UTC: у видео вне приложения — время загрузки
	// (manual_generation.attached_at попытки), у заказа с оценкой — время начала отправки,
	// у прочих записей — время, когда журнал впервые узнал
	// о записи (Sync идёт сразу после отправки). Ставится один раз: слияние его не стирает и не
	// переписывает. Пусто — дата неизвестна (запись старше даты в журнале); пользователь может её
	// указать (SetDate).
	At string `json:"at,omitempty"`
	// Source — запись без плана: SourceCasting или SourceOutside; пусто у записей планов.
	Source string `json:"source,omitempty"`
	// Note — подпись записи без плана: начало описания генерации кастинга или примечание
	// пользователя к расходу вне приложения.
	Note string `json:"note,omitempty"`
	// ID — ключ строки вне приложения для правки и удаления.
	ID string `json:"id,omitempty"`
	// live — запись взята из живой папки попытки (Entries), а не только из журнала; в файл не пишется.
	live bool
}

// journal — содержимое plan/spend.json.
type journal struct {
	SchemaVersion int     `json:"schema_version"`
	Entries       []Entry `json:"entries"`
}

// live — запрос в живой папке попытки: отправка (Entry) или неотправленный запрос (sent=false).
type live struct {
	entry Entry
	sent  bool
}

// same сопоставляет прежнюю запись с живым запросом. Найденный номер дополняет запись
// только той же попытки; повтор с тем же запросом в другой папке сохраняет отдельную оплату.
// С уже известным номером генерация узнаётся по провайдеру и номеру после переноса пакета.
func same(a, b Entry) bool {
	if a.Frame != "" || b.Frame != "" {
		return a.Frame == b.Frame && a.Attempt == b.Attempt && a.FileSHA256 == b.FileSHA256
	}
	if a.GenerationID != nil && b.GenerationID != nil {
		return a.Provider == b.Provider && *a.GenerationID == *b.GenerationID
	}
	return a.RequestSHA256 != "" && a.RequestSHA256 == b.RequestSHA256 && a.Attempt == b.Attempt &&
		a.Provider == b.Provider && a.Kind == b.Kind && (a.Status == StatusManual) == (b.Status == StatusManual) &&
		(a.GenerationID == nil || b.GenerationID != nil)
}

// ErrDamagedJournal отличает непригодное содержимое журнала от ошибки чтения файла.
var ErrDamagedJournal = errors.New("Журнал расходов " + File + " повреждён; исправьте или удалите его.")

// readJournal — записи журнала; нет файла — пусто, повреждённый файл — ошибка (не перезаписывается).
func readJournal(root string) ([]Entry, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(File)))
	if errors.Is(err, os.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var value journal
	if err := json.Unmarshal(data, &value); err != nil || value.SchemaVersion != 1 {
		return nil, ErrDamagedJournal
	}
	if value.Entries == nil {
		value.Entries = []Entry{}
	}
	return value.Entries, nil
}

// merge — журнал, обновлённый живыми запросами: отправка заменяет свою прежнюю запись, а
// неотправленный запрос (исход «генерация не создана») снимает запись без номера с тем же SHA.
func merge(entries []Entry, current []live) []Entry {
	result := slices.Clone(entries)
	for _, item := range current {
		if !item.sent {
			result = slices.DeleteFunc(result, func(entry Entry) bool {
				return entry.GenerationID == nil && entry.Status == StatusUnknown && same(entry, item.entry)
			})
			continue
		}
		entry := item.entry
		entry.live = true
		// Сумма, которую указал или исправил пользователь, есть только в журнале. У материала вне
		// приложения (ручная генерация, своё видео, своя опора) она заменяет стоимость из попытки,
		// у отправки — только неизвестное списание или оценку: сообщённое сервисом позже важнее.
		for _, stored := range result {
			// Дата записи ставится один раз: живое состояние её не переписывает и не стирает.
			if same(stored, entry) && entry.Note == "" {
				entry.Note = stored.Note
			}
			if same(stored, entry) && stored.At != "" {
				entry.At = stored.At
			}
			if !same(stored, entry) || !stored.UserAmount || (entry.Status != StatusManual && entry.Amount != nil && !entry.Estimated) {
				continue
			}
			entry.Amount, entry.Unit, entry.UserAmount, entry.Estimated = stored.Amount, stored.Unit, true, false
		}
		result = slices.DeleteFunc(result, func(stored Entry) bool { return same(stored, entry) })
		result = append(result, entry)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Shot != result[j].Shot {
			return result[i].Shot < result[j].Shot
		}
		return result[i].Attempt < result[j].Attempt
	})
	return result
}

// Sync переносит в журнал текущее состояние всех живых запросов проекта. Файл пишется атомарно и
// только при изменении; новый проект без отправок файла не получает.
func Sync(root string) error {
	return SyncDiscarding(root, "")
}

// SyncDiscarding — Sync перед удалением попытки attempt (папка от корня проекта через «/»).
// Отправки провайдеру остаются в журнале: деньги потрачены, кредиты не возвращаются. Ручные
// генерации и свои опоры этой попытки из журнала убираются: их стоимость вписал сам пользователь,
// и удаление попытки — его решение отказаться от этой записи вместе с материалом.
func SyncDiscarding(root, attempt string) error {
	lock := projectfs.LockProject(root)
	defer lock.Unlock()
	defer lock.Changed()
	return syncDiscarding(root, attempt)
}

// syncDiscarding сохраняет журнал под общей границей проекта, уже взятой вызывающим.
func syncDiscarding(root, attempt string) error {
	entries, err := readJournal(root)
	if err != nil {
		return err
	}
	current, err := scan(root)
	if err != nil {
		return err
	}
	next := merge(entries, current)
	if attempt != "" {
		next = slices.DeleteFunc(next, func(entry Entry) bool { return entry.Status == StatusManual && entry.Attempt == attempt })
	}
	stampNew(entries, next, now())
	if slices.EqualFunc(entries, next, equal) {
		return nil
	}
	return write(root, next)
}

// now — текущее время для даты новой записи; тесты подменяют его.
var now = func() time.Time { return time.Now() }

// stampNew ставит дату at записям next, которых не было в журнале entries и у которых даты ещё
// нет. Записи журнала без даты остаются без неё: их время неизвестно, а не «сейчас».
func stampNew(entries, next []Entry, at time.Time) {
	text := at.UTC().Format(time.RFC3339)
	for index := range next {
		if next[index].At != "" || slices.ContainsFunc(entries, func(stored Entry) bool { return same(stored, next[index]) }) {
			continue
		}
		next[index].At = text
	}
}

// equal — записи журнала совпадают по всем полям.
func equal(a, b Entry) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

// UsedAttempts — папки попыток (от корня проекта через «/»), на которые ссылается журнал. Новая
// попытка их не занимает: иначе её запись с тем же SHA запроса совпала бы с записью удалённой
// при приёмке попытки и заменила бы её. Нет журнала — пусто; повреждённый журнал — ошибка.
func UsedAttempts(root string) (map[string]bool, error) {
	entries, err := readJournal(root)
	if err != nil {
		return nil, err
	}
	result := map[string]bool{}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Attempt, KitPrefix) {
			result[entry.Attempt] = true
		}
	}
	return result, nil
}

// Entries — расход проекта: журнал, дополненный живыми запросами. Ничего не пишет.
func Entries(root string) ([]Entry, error) {
	entries, err := readJournal(root)
	if err != nil {
		return nil, err
	}
	current, err := scan(root)
	if err != nil {
		return nil, err
	}
	return merge(entries, current), nil
}

// attemptFolder — папка попытки с кодом плана в начале имени (Mxx-…, Mxx_…, Mxx).
var attemptFolder = regexp.MustCompile(`^M\d{2}(?:\.\d+)?(?:[-_]|$)`)

// scan — запросы живых попыток: attempt.json в папке попытки или в её подпапке запроса.
// Нечитаемый запрос пропускается: его покажет проверка пакетов, а расход учтётся после исправления.
func scan(root string) ([]live, error) {
	result := []live{}
	for _, base := range []string{"plan/batches", "plan/awaiting"} {
		folders, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(base)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, folder := range folders {
			if !folder.IsDir() || !attemptFolder.MatchString(folder.Name()) {
				continue
			}
			attempt := base + "/" + folder.Name()
			directory := filepath.Join(root, filepath.FromSlash(attempt))
			candidates := []string{directory}
			children, err := os.ReadDir(directory)
			if err != nil {
				return nil, err
			}
			for _, child := range children {
				if child.IsDir() {
					candidates = append(candidates, filepath.Join(directory, child.Name()))
				}
			}
			for _, candidate := range candidates {
				if item, ok := readRequest(candidate, attempt); ok {
					result = append(result, item)
				}
			}
			result = append(result, ownFrames(directory, attempt)...)
		}
	}
	archive, err := scanImageArchive(root, "plan/reference-images", SourceCasting)
	if err != nil {
		return nil, err
	}
	return append(result, archive...), nil
}

// scanImageArchive восстанавливает отправки по постоянным запросам даже без session.json:
// расход принадлежит попытке провайдера, квитанция окна не является владельцем оплаты.
func scanImageArchive(root, base, source string) ([]live, error) {
	result := []live{}
	sessions, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(base)))
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if !session.IsDir() {
			continue
		}
		jobsBase := base + "/" + session.Name() + "/image-jobs"
		jobs, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(jobsBase)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, job := range jobs {
			if !job.IsDir() {
				continue
			}
			attempt := jobsBase + "/" + job.Name() + "/request"
			directory := filepath.Join(root, filepath.FromSlash(attempt))
			item, ok := readRequest(directory, attempt)
			if !ok {
				continue
			}
			var request struct {
				Prompt struct {
					Path string `json:"path"`
				} `json:"prompt"`
			}
			readFile(filepath.Join(directory, "request.json"), &request)
			note := ""
			if path, err := mediafile.LocalFile(directory, request.Prompt.Path); err == nil {
				if data, err := os.ReadFile(path); err == nil {
					note = shortNote(string(data))
				}
			}
			item.entry.Shot, item.entry.Source, item.entry.Note = "", source, note
			result = append(result, item)
		}
	}
	return result, nil
}

// readRequest — отправка запроса в папке directory по request.json и attempt.json.
func readRequest(directory, attempt string) (live, bool) {
	var request struct {
		FinalSource struct {
			GenerationID string `json:"generation_id"`
		} `json:"final_source"`
		Shot     string `json:"shot"`
		Kind     string `json:"kind"`
		Provider string `json:"provider"`
	}
	var state struct {
		Status           string   `json:"status"`
		RequestSHA256    string   `json:"request_sha256"`
		GenerationID     *string  `json:"generation_id"`
		Refunded         float64  `json:"refunded_credits"`
		CreditsConsumed  *float64 `json:"credits_consumed"`
		OrderedAt        string   `json:"ordered_at"`
		PriceInfo        string   `json:"price_info"`
		QuotedCredits    *float64 `json:"quoted_credits"`
		ManualResult     bool     `json:"manual_result"`
		ManualGeneration *struct {
			AttachedAt string `json:"attached_at"`
			Cost       *struct {
				Amount *float64 `json:"amount"`
				Unit   string   `json:"unit"`
			} `json:"cost"`
		} `json:"manual_generation"`
	}
	if !readFile(filepath.Join(directory, "request.json"), &request) || !readFile(filepath.Join(directory, "attempt.json"), &state) {
		return live{}, false
	}
	if request.Shot == "" || (request.Kind != "image" && request.Kind != "video") || state.RequestSHA256 == "" {
		return live{}, false
	}
	entry := Entry{
		Shot: request.Shot, Attempt: attempt, Kind: request.Kind, Provider: request.Provider, FinalSource: request.FinalSource.GenerationID,
		RequestSHA256: state.RequestSHA256, Amount: state.CreditsConsumed, Quoted: state.QuotedCredits, PriceInfo: state.PriceInfo, At: state.OrderedAt,
	}
	if state.GenerationID != nil && *state.GenerationID != "" {
		entry.GenerationID = state.GenerationID
	}
	manual := state.ManualGeneration != nil
	switch {
	case manual:
		entry.Status, entry.Amount, entry.At = StatusManual, nil, state.ManualGeneration.AttachedAt
		if cost := state.ManualGeneration.Cost; cost != nil && cost.Amount != nil && cost.Unit != "" {
			unit := cost.Unit
			entry.Amount, entry.Unit = cost.Amount, &unit
		}
	case entry.GenerationID != nil || state.ManualResult:
		entry.Status = StatusSent
		if entry.GenerationID != nil && entry.Amount != nil && state.Refunded > 0 && state.Refunded <= *entry.Amount {
			net := *entry.Amount - state.Refunded
			entry.Amount, entry.Refunded = &net, state.Refunded
		}
		// Сервис принял запрос, но списание не сообщил: расход — одобренная перед отправкой цена.
		if entry.Amount == nil && entry.Quoted != nil {
			quoted := *entry.Quoted
			entry.Amount, entry.Estimated = &quoted, true
		}
	case state.Status == "submitting" || state.Status == "submission_unknown":
		entry.Status, entry.Amount = StatusUnknown, nil
	default:
		return live{entry: entry}, true
	}
	if !manual {
		entry.Unit = UnitOf(entry.Provider)
	}
	return live{entry: entry, sent: true}, true
}

// ownFrames — свои опоры попытки по workflow.json: утверждённые опоры, файл которых получен не от
// провайдера изображений. Сгенерированная опора — выбранная из платного запроса изображения
// (image_requests[].selected_sha256), уже учтённого своей отправкой, или принятый кандидат
// провайдера без отдельной цены (keyframes[].provider с тем же SHA). Своя — запись без суммы,
// стоимость пользователь указывает сам; опоры с одинаковыми байтами (копия опоры) — одна запись.
// Копия кадра другого плана (copyOf с путём кадра в keyframe-prompts.json) — кадр уже принятого
// монтажа, а не новый материал: в расход не входит.
func ownFrames(directory, attempt string) []live {
	var workflow struct {
		Shot           string            `json:"shot"`
		ApprovedFrames map[string]string `json:"approved_frames"`
		ImageRequests  []struct {
			Selected string `json:"selected_sha256"`
		} `json:"image_requests"`
		Keyframes []struct {
			SHA256   string `json:"sha256"`
			Provider string `json:"provider"`
		} `json:"keyframes"`
	}
	if !readFile(filepath.Join(directory, "workflow.json"), &workflow) || workflow.Shot == "" {
		return nil
	}
	generated := map[string]bool{}
	for _, request := range workflow.ImageRequests {
		generated[request.Selected] = true
	}
	for _, keyframe := range workflow.Keyframes {
		if keyframe.Provider != "" && keyframe.SHA256 != "" {
			generated[keyframe.SHA256] = true
		}
	}
	var prompts []struct {
		ID     string `json:"id"`
		CopyOf string `json:"copyOf"`
	}
	readFile(filepath.Join(directory, "keyframe-prompts.json"), &prompts)
	shotFrames := map[string]bool{}
	for _, prompt := range prompts {
		if strings.Contains(prompt.CopyOf, "/") {
			shotFrames[prompt.ID] = true
		}
	}
	frames := make([]string, 0, len(workflow.ApprovedFrames))
	for frame, sha := range workflow.ApprovedFrames {
		if sha != "" && !generated[sha] && !shotFrames[frame] {
			frames = append(frames, frame)
		}
	}
	sort.Strings(frames)
	// Копия опоры (copyOf плана) — те же байты: один файл учитывается один раз, первой по плану опорой.
	seen := map[string]bool{}
	frames = slices.DeleteFunc(frames, func(frame string) bool {
		sha := workflow.ApprovedFrames[frame]
		duplicate := seen[sha]
		seen[sha] = true
		return duplicate
	})
	result := make([]live, 0, len(frames))
	for _, frame := range frames {
		result = append(result, live{sent: true, entry: Entry{
			Shot: workflow.Shot, Attempt: attempt, Kind: "image", Status: StatusManual, Frame: frame, FileSHA256: workflow.ApprovedFrames[frame],
		}})
	}
	return result
}

// readFile — JSON-файл в value; false, если файла нет или он не читается.
func readFile(path string, value any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, value) == nil
}

// UnitOf — единица расхода провайдера (currency его таблицы цен); nil, если таблицы нет.
func UnitOf(provider string) *string {
	adapter, ok := mediaadapters.Get(provider)
	if !ok {
		return nil
	}
	var data []byte
	if embedded, ok := adapter.(mediaapi.PricingDataer); ok {
		data = embedded.PricingData()
	} else if filer, ok := adapter.(mediaapi.PricingFiler); ok {
		path, err := filer.PricingFile()
		if err != nil {
			return nil
		}
		if data, err = os.ReadFile(path); err != nil {
			return nil
		}
	}
	var pricing struct {
		Currency string `json:"currency"`
	}
	if json.Unmarshal(data, &pricing) != nil || strings.TrimSpace(pricing.Currency) == "" {
		return nil
	}
	return &pricing.Currency
}
