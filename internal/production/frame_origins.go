package production

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
)

// FrameOriginsFile хранит происхождение кадров внутри continuity рабочей попытки.
// Пишет документ владелец применения описания; эта область только сверяет сохранённые входы.
const FrameOriginsFile = "manifest.json"

// FrameOrigin связывает PNG с точными байтами принятого монтажа другого плана.
// SourceVideoPath отсчитывается от проекта, имя PNG в frames — от continuity попытки.
type FrameOrigin struct {
	Shot              string `json:"shot"`
	Position          string `json:"position"`
	SourceVideoPath   string `json:"source_video_path"`
	SourceVideoSHA256 string `json:"source_accepted_video_sha256"`
	FrameSHA256       string `json:"frame_sha256"`
}

// FrameOriginCheck разделяет известное повреждение/устаревание и отсутствие происхождения.
// Missing проверяет подготовка нового запроса: простое открытие старой попытки его не показывает.
type FrameOriginCheck struct {
	Problems []string
	Missing  []string
}

// frameOriginsDocument читает только принадлежащие квитанции поля, не запрещая расширения.
type frameOriginsDocument struct {
	SchemaVersion int                        `json:"schema_version"`
	Frames        map[string]json.RawMessage `json:"frames"`
}

// frameOriginDigest проверяет сохранённый дескриптор, не выводя его значение пользователю.
var frameOriginDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

// readFrameOrigins отличает отсутствующую квитанцию от нечитаемой или повреждённой.
func readFrameOrigins(directory string) (frameOriginsDocument, bool, bool) {
	var document frameOriginsDocument
	data, err := os.ReadFile(filepath.Join(directory, "continuity", FrameOriginsFile))
	if os.IsNotExist(err) {
		return document, true, false
	}
	if err != nil || json.Unmarshal(data, &document) != nil || document.SchemaVersion != 1 || document.Frames == nil {
		return document, false, false
	}
	return document, false, true
}

// validFrameOrigin проверяет собственное имя кадра и относительный путь принятого видео.
// Неизвестные поля строки допустимы; отсутствие обязательного значения не подменяется текущим.
func validFrameOrigin(name string, raw json.RawMessage) (FrameOrigin, bool) {
	var origin FrameOrigin
	match := shotFrameName.FindStringSubmatch(name)
	if match == nil || json.Unmarshal(raw, &origin) != nil || origin.Shot != match[1] || origin.Position != match[2] ||
		!frameOriginDigest.MatchString(origin.SourceVideoSHA256) || !frameOriginDigest.MatchString(origin.FrameSHA256) {
		return origin, false
	}
	path := origin.SourceVideoPath
	if !strings.HasPrefix(path, "assets/shots/"+origin.Shot+"/") || strings.ContainsAny(path, "\\\x00:") || filepath.IsAbs(path) {
		return origin, false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return origin, false
		}
	}
	return origin, true
}

// ReadFrameOrigin читает пригодную запись без проверки текущего источника.
// Применение описания использует её для сравнения прежнего и нового входов, ничего не дописывая.
func ReadFrameOrigin(directory, name string) (FrameOrigin, bool) {
	document, _, ok := readFrameOrigins(directory)
	if !ok {
		return FrameOrigin{}, false
	}
	return validFrameOrigin(name, document.Frames[name])
}

// usedFrameOrigins собирает только собственные continuity-пути, названные реальными входами.
// У референсов workflow поле source принадлежит referencesTree; source_path в этом контракте нет.
func usedFrameOrigins(project, directory string, workflow any) []string {
	relative, err := filepath.Rel(project, directory)
	if err != nil || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return []string{}
	}
	prefix := filepath.ToSlash(filepath.Join(relative, "continuity")) + "/"
	names := map[string]bool{}
	add := func(value any) {
		text, ok := value.(string)
		if !ok {
			return
		}
		name, own := strings.CutPrefix(text, prefix)
		if own && shotFrameName.MatchString(name) {
			names[name] = true
		}
	}
	if prompts, ok := dynvalue.AsArray(readJSON(filepath.Join(directory, "keyframe-prompts.json"))); ok {
		for _, row := range prompts {
			refs, _ := dynvalue.AsArray(dynvalue.Get(row, "referencePaths"))
			for _, reference := range refs {
				add(reference)
			}
			add(dynvalue.Get(row, "copyOf"))
		}
	}
	references, _ := dynvalue.AsArray(dynvalue.Get(workflow, "references"))
	for _, reference := range references {
		add(dynvalue.Get(reference, "source"))
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

// Для всех нарушений стыка доступна доработка описания. Отсутствие сведений
// выделено отдельно: оно мешает новому запросу, но не открытию прежней попытки.
type frameOriginReason int

const (
	originMissing frameOriginReason = iota + 1
	originReceiptDamaged
	originFrameChanged
	originSourceChanged
)

// frameOriginIssue хранит адрес кадра независимо от языка подсказки.
type frameOriginIssue struct {
	shot, position string
	reason         frameOriginReason
}

const (
	textFirstFrame             = "Первый кадр"
	textLastFrame              = "Последний кадр"
	textReviseFrameDescription = "Доработайте описание перед подготовкой нового запроса."
	textOriginMissing          = "У этой попытки нет сведений о происхождении кадра «%s»."
	textOriginReceiptDamaged   = "Сведения о происхождении кадра «%s» повреждены."
	textOriginFrameChanged     = "Кадр «%s» изменён или недоступен."
	textOriginSourceChanged    = "Принятое видео источника кадра «%s» изменено или недоступно."
)

// label связывает сторону стыка с планом, из которого взят кадр.
func (issue frameOriginIssue) label() string {
	position := textFirstFrame
	if issue.position == "last" {
		position = textLastFrame
	}
	return position + " плана " + issue.shot
}

// message называет неисправный вход и действие для восстановления стыка.
func (issue frameOriginIssue) message() string {
	var problem string
	switch issue.reason {
	case originMissing:
		problem = textOriginMissing
	case originReceiptDamaged:
		problem = textOriginReceiptDamaged
	case originFrameChanged:
		problem = textOriginFrameChanged
	case originSourceChanged:
		problem = textOriginSourceChanged
	}
	return fmt.Sprintf(problem, issue.label()) + " " + textReviseFrameDescription
}

// CheckFrameOrigins проверяет используемые кадры незавершённой попытки без записи в проект.
// Принятое видео сверяет общий acceptance.ReadAcceptedVideo: дескриптор и фактические байты,
// включая замену под прежним именем. Уже принятые материалы не получают новых предупреждений.
func CheckFrameOrigins(project, directory string) FrameOriginCheck {
	result := FrameOriginCheck{Problems: []string{}, Missing: []string{}}
	for _, issue := range frameOriginIssues(project, directory) {
		if issue.reason == originMissing {
			result.Missing = append(result.Missing, issue.message())
		} else {
			result.Problems = append(result.Problems, issue.message())
		}
	}
	return result
}

// frameOriginIssues читает квитанцию один раз и сохраняет порядок имён кадров.
func frameOriginIssues(project, directory string) []frameOriginIssue {
	var result []frameOriginIssue
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(project, directory)
	}
	workflow := readJSON(filepath.Join(directory, "workflow.json"))
	if dynvalue.Get(workflow, "stage") == "accepted" {
		return result
	}
	names := usedFrameOrigins(project, directory, workflow)
	if len(names) == 0 {
		return result
	}
	document, missing, valid := readFrameOrigins(directory)
	for _, name := range names {
		match := shotFrameName.FindStringSubmatch(name)
		raw, found := document.Frames[name]
		if missing || (valid && !found) {
			result = append(result, frameOriginIssue{match[1], match[2], originMissing})
			continue
		}
		if reason := checkFrameOrigin(project, directory, name, raw, valid); reason != 0 {
			result = append(result, frameOriginIssue{match[1], match[2], reason})
		}
	}
	return result
}

// checkFrameOrigin сверяет только пригодную запись. Нулевой результат означает,
// что и PNG, и принятое видео соответствуют квитанции.
func checkFrameOrigin(project, directory, name string, raw json.RawMessage, valid bool) frameOriginReason {
	origin, ok := validFrameOrigin(name, raw)
	if !valid || !ok {
		return originReceiptDamaged
	}
	frame, frameOK := filedigest.File(filepath.Join(directory, "continuity", name))
	if !frameOK || frame != origin.FrameSHA256 {
		return originFrameChanged
	}
	source := acceptance.ReadAcceptedVideo(project, origin.Shot)
	path, err := filepath.EvalSymlinks(filepath.Join(project, filepath.FromSlash(origin.SourceVideoPath)))
	if source == nil || err != nil || path != source.VideoPath || source.AcceptedVideoSha256 != origin.SourceVideoSHA256 {
		return originSourceChanged
	}
	return 0
}
