package videoreview

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/projectfs"
)

// Состояния проверки (VideoReviewView.status).
const (
	StatusIdle      = "idle"
	StatusPreparing = "preparing"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// reviewDir — папка проверок внутри пакета: latest.json и подпапки выборок <id>/.
const reviewDir = "video-review"

var (
	storedID    = regexp.MustCompile(`^[\w-]+$`)
	sha256Hex   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	frameID     = regexp.MustCompile(`^F\d{3}$`)
	statusNames = map[string]bool{StatusIdle: true, StatusPreparing: true, StatusRunning: true, StatusCompleted: true, StatusFailed: true, StatusCancelled: true}
)

// stored — снимок проверки в <пакет>/video-review/latest.json (schemaVersion 1):
// schemaVersion, id, shot, sourceHash, status, durationSeconds, frames, imageHashes, jobId, report,
// error. Документ хранится деревом dynvalue: запись меняет только нужные поля и сохраняет
// остальное (порядок ключей, посторонние поля) при записи (dynvalue.StringifyIndent).
// Все пути внутри относительны папке пакета, поэтому перенос папки не требует исправления отчёта.
type stored struct{ doc *dynvalue.Object }

// newStored — запись новой проверки в состоянии preparing с ключами в порядке формата latest.json.
func newStored(id, shot, sourceHash string) stored {
	doc := dynvalue.NewObject()
	doc.Set("schemaVersion", 1.0)
	doc.Set("id", id)
	doc.Set("shot", shot)
	doc.Set("sourceHash", sourceHash)
	doc.Set("status", StatusPreparing)
	doc.Set("durationSeconds", nil)
	doc.Set("frames", &dynvalue.Array{})
	doc.Set("imageHashes", dynvalue.NewObject())
	doc.Set("jobId", nil)
	doc.Set("report", nil)
	doc.Set("error", nil)
	return stored{doc: doc}
}

func (s stored) id() string         { text, _ := s.doc.Value("id").(string); return text }
func (s stored) status() string     { text, _ := s.doc.Value("status").(string); return text }
func (s stored) sourceHash() string { text, _ := s.doc.Value("sourceHash").(string); return text }
func (s stored) jobID() string      { text, _ := s.doc.Value("jobId").(string); return text }

// errorText — сохранённая ошибка или nil.
func (s stored) errorText() *string {
	if text, ok := s.doc.Value("error").(string); ok {
		return &text
	}
	return nil
}

// duration — durationSeconds или nil до извлечения кадров.
func (s stored) duration() *float64 {
	if value, ok := s.doc.Value("durationSeconds").(float64); ok {
		return &value
	}
	return nil
}

// frames — кадры выборки с путями относительно пакета (уже проверены read).
func (s stored) frames() []Frame {
	items, _ := dynvalue.AsArray(s.doc.Value("frames"))
	result := make([]Frame, 0, len(items))
	for _, item := range items {
		frame := Frame{}
		frame.ID, _ = dynvalue.Get(item, "id").(string)
		frame.TimeSeconds, _ = dynvalue.Get(item, "timeSeconds").(float64)
		frame.Path, _ = dynvalue.Get(item, "path").(string)
		result = append(result, frame)
	}
	return result
}

// imageHashes — SHA-256 подготовленных копий по пути относительно пакета, в порядке записи.
func (s stored) imageHashes() []dynvalue.Entry {
	entries, _ := dynvalue.Entries(s.doc.Value("imageHashes"))
	return entries
}

// finish переводит запись в итоговое состояние с текстом ошибки (nil — без ошибки).
func (s stored) finish(status string, message any) {
	s.doc.Set("status", status)
	s.doc.Set("error", message)
}

// discardImages очищает ссылки на неудачную выборку и отчёт, которому больше нечем подтвердиться.
// ID остаётся у записи как владелец возможных остатков при отказе файловой очистки.
func (s stored) discardImages() {
	s.doc.Set("frames", &dynvalue.Array{})
	s.doc.Set("imageHashes", dynvalue.NewObject())
	s.doc.Set("durationSeconds", nil)
	s.doc.Set("report", nil)
}

// latestPath — <пакет>/video-review/latest.json с проверкой, что путь не уходит из пакета.
func latestPath(directory string) (string, error) {
	return productionPath(directory, filepath.Join(reviewDir, "latest.json"))
}

// save атомарно записывает latest.json: JSON с отступом два пробела и перевод строки в конце.
// Запись идёт через шлюз проекта: при незавершённой многофайловой операции проект не меняется.
func save(project, directory string, record stored) error {
	lock := projectfs.LockProject(project)
	defer lock.Unlock()
	defer lock.Changed()
	return saveLocked(project, directory, record)
}

// saveLocked записывает снимок под уже удерживаемой общей границей проекта.
// Начало новой проверки и очистка её прежней выборки выполняются в одной короткой секции.
func saveLocked(project, directory string, record stored) error {
	path, err := latestPath(directory)
	if err != nil {
		return err
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	return projectfs.WriteFile(path, []byte(dynvalue.StringifyIndent(record.doc, "  ")+"\n"), 0)
}

// removeSelectionLocked удаляет только выборку известного владельцу ID, не обходя соседние папки.
// Вызывающий удерживает LockProject; незавершённая публикация запрещает и такую очистку.
func removeSelectionLocked(project, directory, id string) error {
	if !storedID.MatchString(id) {
		return errInvalidReport
	}
	if err := projectfs.CheckWrite(project); err != nil {
		return err
	}
	path, err := productionPath(directory, filepath.Join(reviewDir, id))
	if err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// inside — путь сохранённой копии принадлежит выборке id (`video-review/<id>/…`).
func inside(path, id string) bool {
	return strings.HasPrefix(slash(path), reviewDir+"/"+id+"/")
}

// read — чтение снимка: отсутствующий файл — (nil, nil); повреждённый или несогласованный снимок
// (неверные ID/время кадров, пути вне выборки, нет хеша кадра, готовый статус без кадров или
// отчёта, отчёт с непоказанными кадрами) — errInvalidReport. Ничего не записывает.
func read(directory string) (*stored, error) {
	path, err := latestPath(directory)
	if err != nil {
		return nil, err
	}
	if !dynvalue.Exists(path) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errInvalidReport
	}
	value, err := dynvalue.Parse([]byte(dynvalue.DecodeUTF8(data)))
	if err != nil {
		return nil, errInvalidReport
	}
	doc, ok := value.(*dynvalue.Object)
	if !ok {
		return nil, errInvalidReport
	}
	id, _ := doc.Value("id").(string)
	hash, hashOK := doc.Value("sourceHash").(string)
	duration := doc.Value("durationSeconds")
	durationValue, durationOK := number(duration)
	frames, framesOK := dynvalue.AsArray(doc.Value("frames"))
	hashes, hashesOK := doc.Value("imageHashes").(*dynvalue.Object)
	if !dynvalue.StrictEqual(doc.Value("schemaVersion"), 1.0) || !nonempty(doc.Value("id"), 80) || !storedID.MatchString(id) ||
		!nonempty(doc.Value("shot"), 20) || !hashOK || !sha256Hex.MatchString(hash) ||
		!statusNames[dynvalue.ToString(doc.Value("status"))] ||
		!(duration == nil || (durationOK && durationValue > 0)) ||
		!(doc.Value("jobId") == nil || nonempty(doc.Value("jobId"), 128)) ||
		!(doc.Value("error") == nil || nonempty(doc.Value("error"), 16000)) ||
		!framesOK || len(frames) > 32 || !hashesOK {
		return nil, errInvalidReport
	}
	ids := map[string]bool{}
	previous := -1.0
	list := make([]Frame, 0, len(frames))
	for _, raw := range frames {
		frame, ok := raw.(*dynvalue.Object)
		if !ok {
			return nil, errInvalidReport
		}
		fid, isString := frame.Value("id").(string)
		time, finite := number(frame.Value("timeSeconds"))
		framePath := frame.Value("path")
		pathText, _ := framePath.(string)
		if !isString || !frameID.MatchString(fid) || ids[fid] || !finite || time < 0 || time <= previous ||
			duration == nil || time >= durationValue || !nonempty(framePath, 4000) || dynvalue.IsAbs(pathText) {
			return nil, errInvalidReport
		}
		if _, err := productionPath(directory, pathText); err != nil {
			return nil, err
		}
		if !inside(pathText, id) {
			return nil, errInvalidReport
		}
		if _, ok := hashes.Value(pathText).(string); !ok {
			return nil, errInvalidReport
		}
		previous = time
		ids[fid] = true
		list = append(list, Frame{ID: fid, TimeSeconds: time, Path: pathText})
	}
	status := dynvalue.ToString(doc.Value("status"))
	if (status == StatusRunning || status == StatusCompleted) &&
		(len(frames) == 0 || !dynvalue.Truthy(doc.Value("jobId")) || !dynvalue.Truthy(duration)) {
		return nil, errInvalidReport
	}
	if status == StatusCompleted && doc.Value("report") == nil {
		return nil, errInvalidReport
	}
	for _, key := range hashes.Keys() {
		value, isString := hashes.Value(key).(string)
		if dynvalue.IsAbs(key) || !inside(key, id) || !isString || !sha256Hex.MatchString(value) {
			return nil, errInvalidReport
		}
		if _, err := productionPath(directory, key); err != nil {
			return nil, err
		}
	}
	if report := doc.Value("report"); report != nil {
		// durationSeconds приводится к числу: null даёт 0, и тогда любое наблюдение выходит за длительность.
		// Причина отказа ParseReport обращена к ответу агента; для сохранённого файла это
		// повреждение снимка.
		if _, err := ParseReport(report, list, durationValue); err != nil {
			return nil, errInvalidReport
		}
	}
	return &stored{doc: doc}, nil
}

// mathFinite — число конечно (не NaN и не ±Inf).
func mathFinite(value float64) bool { return !math.IsInf(value, 0) && !math.IsNaN(value) }
