package referenceimage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"songframe/internal/agents"
	"songframe/internal/dynvalue"
	"songframe/internal/sources"
)

// Тексты контекста конструктора (referenceGenerationMessages,
// frontend/src/shared/texts/reference-images.ts; совпадение сверяет TestContextTextsMatchFrontend).
// Превышение предела называет источник, который нужно сократить: служебные JSON проекта предела
// не имеют, ограничены только тексты, которые попадают в контекст.
const (
	TextContextInvalid = "Не удалось прочитать контекст клипа. Проверьте название, идею, текст песни и визуальный стиль сценария."
	// TextContextTooLarge — каждый источник в пределе, но вместе они его превышают
	// (referenceContextTotalTooLarge).
	TextContextTooLarge     = "Название клипа, идея, текст песни и визуальные правила сценария вместе превышают 256 КБ. Сократите идею, текст песни или визуальные правила."
	TextClipNameTooLarge    = "Название клипа превышает 256 КБ. Сократите название клипа."
	TextIdeaTooLarge        = "Идея клипа превышает 256 КБ. Сократите идею на странице «Исходники»."
	TextLyricsTooLarge      = "Текст песни превышает 256 КБ. Сократите текст песни на странице «Исходники»."
	TextVisualStyleTooLarge = "Визуальные правила сценария превышают 256 КБ. Сократите визуальные правила на странице «Сценарий»."
)

// Context — ReferenceImageContext контракта: сведения клипа для конструктора промпта. Они не
// добавляются к отправляемому промпту автоматически.
type Context struct {
	ClipName    string `json:"clipName"`
	Idea        string `json:"idea"`
	Lyrics      string `json:"lyrics"`
	VisualStyle string `json:"visualStyle"`
}

// ContextDrafts — ReferenceImageContextDrafts: несохранённый текст формы «Исходники» важнее
// сохранённого. nil-поле — черновика нет; пустая строка — пустой черновик (не заменяется файлом).
type ContextDrafts struct {
	Idea   *string `json:"idea,omitempty"`
	Lyrics *string `json:"lyrics,omitempty"`
}

var (
	errContextInvalid      = errors.New(TextContextInvalid)
	errContextTooLarge     = errors.New(TextContextTooLarge)
	errClipNameTooLarge    = errors.New(TextClipNameTooLarge)
	errIdeaTooLarge        = errors.New(TextIdeaTooLarge)
	errLyricsTooLarge      = errors.New(TextLyricsTooLarge)
	errVisualStyleTooLarge = errors.New(TextVisualStyleTooLarge)
)

// contextText — строка без NUL не длиннее agents.TextLimit байт UTF-8; при превышении —
// tooLarge, отказ своего источника.
func contextText(value any, tooLarge error) (string, error) {
	text, ok := value.(string)
	if !ok || strings.ContainsRune(text, 0) {
		return "", errContextInvalid
	}
	if len(text) > agents.TextLimit {
		return "", tooLarge
	}
	return text, nil
}

// readContextFile — текст файла источника (идея, текст песни): размер проверяется до чтения,
// превышение — tooLarge; байты декодируются как UTF-8 (неверные последовательности — U+FFFD).
func readContextFile(path string, tooLarge error) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > agents.TextLimit {
		return "", tooLarge
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return contextText(dynvalue.DecodeUTF8(data), tooLarge)
}

// readContextJSON — объект служебного JSON проекта (plan/project.json, plan/scenes.json). Файл
// читается целиком без предела agents.TextLimit: в контекст идут только отдельные поля, их
// размер проверяет contextText. Любая ошибка чтения или разбора — «контекст не прочитан».
func readContextJSON(path string) (*dynvalue.Object, error) {
	value, ok := dynvalue.ReadJSONFile(path)
	if !ok {
		return nil, errContextInvalid
	}
	object, ok := value.(*dynvalue.Object)
	if !ok {
		return nil, errContextInvalid
	}
	return object, nil
}

// ReadContext — referenceImages.context: название клипа,
// идея и текст песни (черновики формы важнее сохранённых файлов описи) и визуальный стиль
// сохранённого сценария. Только чтение: сессия не создаётся, файлы не пишутся.
//
// Отсутствующие до сценария файлы допустимы (пустая строка), но повреждённый используемый
// источник не пропускается молча: битая опись, явно указанный отсутствующий файл, путь вне
// source/, нестроковый стиль — TextContextInvalid. Превышение agents.TextLimit отдельным
// источником называет его (TextClipNameTooLarge, TextIdeaTooLarge, TextLyricsTooLarge,
// TextVisualStyleTooLarge), всем ответом (JSON) — TextContextTooLarge; текст не усекается.
func ReadContext(project string, drafts *ContextDrafts) (Context, error) {
	if !dynvalue.IsAbs(project) || strings.ContainsRune(project, 0) {
		return Context{}, errContextInvalid
	}
	canonical, err := dynvalue.Realpath(project)
	if err != nil {
		return Context{}, errContextInvalid
	}
	projectData, err := readContextJSON(filepath.Join(canonical, "plan", "project.json"))
	if err != nil {
		return Context{}, err
	}
	clipName, err := contextText(projectData.Value("name"), errClipNameTooLarge)
	if err != nil {
		return Context{}, err
	}
	if dynvalue.Trim(clipName) == "" {
		return Context{}, errContextInvalid
	}
	if drafts == nil {
		drafts = &ContextDrafts{}
	}
	source := filepath.Join(canonical, "source")
	needsSaved := drafts.Idea == nil || drafts.Lyrics == nil
	var manifest any
	if needsSaved {
		manifest = sources.ReadManifest(canonical)
		if dynvalue.Exists(filepath.Join(source, "manifest.json")) && manifest == nil {
			return Context{}, errContextInvalid
		}
	}
	saved := func(field, fallback string, tooLarge error) (string, error) {
		descriptor := dynvalue.Get(manifest, field)
		named := !dynvalue.IsNullish(descriptor)
		name := fallback
		if named {
			path, ok := dynvalue.Get(descriptor, "path").(string)
			if !dynvalue.IsRecord(descriptor) || !ok || dynvalue.Trim(path) == "" {
				return "", errContextInvalid
			}
			name = path
		}
		path := dynvalue.Resolve(source, name)
		local := dynvalue.Relative(source, path)
		if dynvalue.IsAbs(name) || local == ".." || strings.HasPrefix(local, ".."+string(filepath.Separator)) {
			return "", errContextInvalid
		}
		if !dynvalue.Exists(path) {
			if named {
				return "", errContextInvalid
			}
			return "", nil
		}
		text, err := readContextFile(path, tooLarge)
		if errors.Is(err, tooLarge) {
			return "", err
		}
		if err != nil {
			return "", errContextInvalid
		}
		return text, nil
	}
	pick := func(draft *string, field, fallback string, tooLarge error) (string, error) {
		if draft != nil {
			return contextText(*draft, tooLarge)
		}
		return saved(field, fallback, tooLarge)
	}
	idea, err := pick(drafts.Idea, "idea", "description.md", errIdeaTooLarge)
	if err != nil {
		return Context{}, err
	}
	lyrics, err := pick(drafts.Lyrics, "lyrics", "text.md", errLyricsTooLarge)
	if err != nil {
		return Context{}, err
	}
	visualStyle := ""
	scenes := filepath.Join(canonical, "plan", "scenes.json")
	if dynvalue.Exists(scenes) {
		document, err := readContextJSON(scenes)
		if err != nil {
			return Context{}, err
		}
		if visualStyle, err = contextText(document.Value("visual_direction"), errVisualStyleTooLarge); err != nil {
			return Context{}, err
		}
	}
	result := Context{ClipName: clipName, Idea: idea, Lyrics: lyrics, VisualStyle: visualStyle}
	encoded := dynvalue.NewObject()
	encoded.Set("clipName", result.ClipName)
	encoded.Set("idea", result.Idea)
	encoded.Set("lyrics", result.Lyrics)
	encoded.Set("visualStyle", result.VisualStyle)
	if len(dynvalue.Stringify(encoded)) > agents.TextLimit {
		return Context{}, errContextTooLarge
	}
	return result, nil
}
