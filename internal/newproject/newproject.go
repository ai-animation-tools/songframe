// Package newproject создаёт папку клипа из встроенного шаблона: проверка формы «Новый проект»,
// копирование шаблона с подстановкой плейсхолдеров и необязательный git init с Git LFS. Открытие
// созданного проекта и история остаются у сервиса проектов.
//
// Файлы, подстановки и тексты проблем зафиксированы эталонами testdata/golden/project-create.
// Шаблон собирается во временной соседней папке и переносится на место одним rename, поэтому сбой
// посередине копирования не оставляет полупустой проект на выбранном пути.
package newproject

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"songframe/internal/projectfile"
	"strconv"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/process"
	"songframe/internal/status"
)

// Форма создания проекта показывает сообщения Validate без дополнительного перевода.
const (
	nameRequired         = "Укажите название проекта."
	pathRequired         = "Укажите полный путь к папке проекта."
	absolutePathRequired = "Путь должен быть абсолютным."
	// TextTargetExists относится и к пути, занятому уже после проверки формы.
	TextTargetExists = "Папка уже существует: выберите новый путь или откройте её как существующий проект."
	// TextInvalidAnimaticName объясняет ограничения явного имени файла.
	TextInvalidAnimaticName = "Имя MP4: латиница, цифры, точка, дефис, подчёркивание и расширение .mp4."
	invalidFrameRate        = "Частота кадров проекта: 24, 25 или 30 кадров/с."
)

func parentMissing(path string) string {
	return "Родительская папка не существует: " + path
}

// GitFailedFile — служебный файл, который остаётся в проекте, если git есть, но git init или
// включение Git LFS (git lfs install --local) не удались.
const GitFailedFile = "GIT-INIT-FAILED.txt"

// Input — CreateProjectInput контракта: название, абсолютный путь новой папки и необязательное имя MP4.
type Input struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// AnimaticVideo — имя MP4 полного аниматика; пустое или отсутствующее выводится из названия.
	AnimaticVideo *string `json:"animaticVideo,omitempty"`
	// FPS — частота кадров проекта (projectfile.FrameRates); 0 или отсутствие — DefaultFrameRate.
	// После создания не меняется: на ней строятся границы планов, монтаж и экспорт.
	FPS int `json:"fps,omitempty"`
}

// animaticPattern — допустимое явное имя MP4 в форме создания (регистр расширения важен).
var animaticPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+\.mp4$`)

// slugPattern — каждая серия символов, кроме латиницы и цифр, заменяется одним дефисом.
var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)

// DefaultAnimaticName — имя MP4 аниматика из названия: латиница, цифры и дефисы; для названия
// без латиницы и цифр остаётся animatic.mp4. Нижний регистр (lowerName) совпадает с подсказкой
// формы в frontend/src/renderer/pages/NewProjectPage/helpers.ts.
func DefaultAnimaticName(name string) string {
	slug := strings.Trim(slugPattern.ReplaceAllString(lowerName(name), "-"), "-")
	if slug == "" {
		return "animatic.mp4"
	}
	return slug + "-animatic.mp4"
}

// lowerName — нижний регистр по полным правилам Unicode, как toLowerCase формы. Единственное
// отличие strings.ToLower в значимой для slug области — «İ» (U+0130): полное правило даёт «i» с
// комбинирующей точкой, то есть i и дефис в slug.
func lowerName(text string) string {
	return strings.ToLower(strings.ReplaceAll(text, "İ", "i̇"))
}

// Validate — список проблем формы в порядке эталонов project-validate-new; пустой — можно создавать.
// Функция только читает файловую систему (существование цели и родителя).
func Validate(input Input) []string {
	problems := []string{}
	if dynvalue.Trim(input.Name) == "" {
		problems = append(problems, nameRequired)
	}
	switch {
	case dynvalue.Trim(input.Path) == "":
		problems = append(problems, pathRequired)
	case !dynvalue.IsAbs(input.Path):
		problems = append(problems, absolutePathRequired)
	default:
		target := dynvalue.Resolve("", input.Path)
		if dynvalue.Exists(target) {
			problems = append(problems, TextTargetExists)
		}
		parent := filepath.Dir(target)
		if info, err := os.Stat(parent); err != nil || !info.IsDir() {
			problems = append(problems, parentMissing(parent))
		}
	}
	if input.AnimaticVideo != nil {
		if video := dynvalue.Trim(*input.AnimaticVideo); video != "" && !animaticPattern.MatchString(video) {
			problems = append(problems, TextInvalidAnimaticName)
		}
	}
	if input.FPS != 0 && !projectfile.ValidFrameRate(input.FPS) {
		problems = append(problems, invalidFrameRate)
	}
	return problems
}

// Create проверяет ввод, копирует шаблон в новую папку и, если в системе есть git, делает её
// репозиторием (git init -q) с включённым Git LFS, если установлен и он. Возвращает абсолютный путь проекта; открывает его вызывающий.
//
// Ошибка проверки — проблемы формы через пробел; в этом случае ничего не создаётся. Отсутствие
// git или git-lfs не ошибка; другой сбой git init или git lfs install записывается в
// GIT-INIT-FAILED.txt внутри проекта и тоже не отменяет создание.
func Create(ctx context.Context, template fs.FS, input Input) (string, error) {
	if problems := Validate(input); len(problems) > 0 {
		return "", errors.New(strings.Join(problems, " "))
	}
	target := dynvalue.Resolve("", input.Path)
	name := dynvalue.Trim(input.Name)
	video := ""
	if input.AnimaticVideo != nil {
		video = dynvalue.Trim(*input.AnimaticVideo)
	}
	if video == "" {
		video = DefaultAnimaticName(name)
	}
	fps := input.FPS
	if fps == 0 {
		fps = projectfile.DefaultFrameRate
	}
	values := Placeholders{"project_name": name, "animatic_video": video, "fps": strconv.Itoa(fps)}
	if err := materialize(template, target, values); err != nil {
		return "", err
	}
	initGit(ctx, target)
	return target, nil
}

// materialize собирает шаблон во временной папке рядом с целью и переносит её на место.
// Временная папка в том же родителе — тот же том, поэтому rename атомарен; при любой ошибке
// она удаляется, а выбранный путь остаётся свободным для повторной попытки.
func materialize(template fs.FS, target string, values Placeholders) error {
	staging, err := stagingDir(target)
	if err != nil {
		return fmt.Errorf("не удалось подготовить папку проекта %s: %w", target, err)
	}
	defer os.RemoveAll(staging)
	if err := CopyTemplate(template, staging, values); err != nil {
		return err
	}
	// Открытие проекта использует этот же читатель: повреждённый или неполный маркер
	// нельзя публиковать, иначе выбранная папка останется занятой после отказа Open.
	if status.ReadMarker(staging) == nil {
		return errors.New("В шаблоне нет корректного plan/project.json с названием проекта.")
	}
	// Цель могли занять, пока шаблон копировался: rename поверх пустой папки в Linux удался бы молча.
	if dynvalue.Exists(target) {
		return errors.New(TextTargetExists)
	}
	if err := os.Rename(staging, target); err != nil {
		return fmt.Errorf("не удалось создать папку проекта %s: %w", target, err)
	}
	return nil
}

// stagingDir создаёт скрытую соседнюю папку с правами 0777 с учётом umask, как mkdirSync
// (os.MkdirTemp дал бы 0700, и новый проект получил бы непривычные права).
func stagingDir(target string) (string, error) {
	suffix := make([]byte, 8)
	for attempt := 0; ; attempt++ {
		if _, err := rand.Read(suffix); err != nil {
			return "", err
		}
		path := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".songframe-new-"+hex.EncodeToString(suffix))
		err := os.Mkdir(path, 0o777)
		if err == nil || !errors.Is(err, fs.ErrExist) || attempt == 3 {
			return path, err
		}
	}
}

// initGit выполняет git init -q в папке проекта и, если установлен Git LFS, включает его в новом
// репозитории (git lfs install --local): медиа по .gitattributes шаблона сразу идут через LFS, даже
// если пользователь не настраивал LFS глобально. Git и Git LFS необязательны: без git проект
// остаётся обычной папкой, без git-lfs — обычным репозиторием, где .gitattributes ни на что не
// влияет. Запуск идёт через общий process.Run (без консоли в Windows).
//
// Сбой любого шага не отменяет создание проекта: причина записывается в единственную служебную
// заметку GitFailedFile. Отдельный файл для LFS не заводится — пользователь ищет причину
// неудачной настройки Git в одном месте; при сбое git init шаг LFS не выполняется.
func initGit(ctx context.Context, target string) {
	git, err := exec.LookPath("git")
	if err != nil {
		return
	}
	reason, missing := runGit(ctx, process.Command{Path: git, Args: []string{"init", "-q", target}, Name: "git"})
	if missing {
		return
	}
	if reason != "" {
		writeGitNote(target, "git init не удался: "+reason)
		return
	}
	if _, err := exec.LookPath("git-lfs"); err != nil {
		return
	}
	reason, missing = runGit(ctx, process.Command{Path: git, Args: []string{"lfs", "install", "--local"}, Dir: target, Name: "git"})
	if reason != "" && !missing {
		writeGitNote(target, "git lfs install --local не удался: "+reason)
	}
}

// runGit запускает команду git с захватом хвоста stderr. Пустая причина — успех; missing — программа
// исчезла между поиском и запуском (это не сбой, а отсутствие git). Иначе причина — stderr, текст
// ошибки запуска или «неизвестная ошибка».
func runGit(ctx context.Context, command process.Command) (reason string, missing bool) {
	command.StderrLimit = 64 << 10
	result, err := process.Run(ctx, command)
	if err == nil {
		return "", false
	}
	var start *process.StartError
	if errors.As(err, &start) && errors.Is(start.Err, fs.ErrNotExist) {
		return "", true
	}
	reason = string(result.Stderr)
	if reason == "" {
		reason = err.Error()
	}
	if reason == "" {
		reason = "неизвестная ошибка"
	}
	return reason, false
}

// writeGitNote оставляет служебную заметку GitFailedFile в папке проекта; ошибка записи
// игнорируется, потому что проект уже создан и открывается без неё.
func writeGitNote(target, text string) {
	_ = os.WriteFile(filepath.Join(target, GitFailedFile), []byte(text+"\n"), 0o666)
}

// Placeholders — значения {{ключ}} шаблона: project_name, animatic_video и fps.
type Placeholders map[string]string

// placeholderPattern — {{ ключ }} с необязательными пробелами; ключ из строчной латиницы и «_».
var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-z_]+)\s*\}\}`)

// textExtensions — файлы, в которых выполняется подстановка; имя без расширения (.gitignore)
// сравнивается целиком.
var textExtensions = map[string]bool{".md": true, ".json": true, ".txt": true, ".gitignore": true, ".gitkeep": true, ".yml": true, ".yaml": true}

// RenderPlaceholders подставляет известные ключи за один проход; неизвестные плейсхолдеры и
// фигурные скобки внутри подставленных значений остаются как есть.
func RenderPlaceholders(text string, values Placeholders) string {
	return placeholderPattern.ReplaceAllStringFunc(text, func(match string) string {
		key := placeholderPattern.FindStringSubmatch(match)[1]
		if value, ok := values[key]; ok {
			return value
		}
		return match
	})
}

// isText выбирает файлы для подстановки: по расширению (fileExtension) или по всему имени, если
// расширения нет, как у «.gitignore».
func isText(name string) bool {
	extension := fileExtension(name)
	if extension == "" {
		extension = name
	}
	return textExtensions[extension]
}

// fileExtension — расширение имени файла с точкой; точка в начале имени расширением не считается,
// имя без точки даёт пустую строку.
func fileExtension(name string) string {
	index := strings.LastIndex(name, ".")
	if index <= 0 {
		return ""
	}
	return name[index:]
}

// CopyTemplate рекурсивно копирует дерево шаблона в target (папка создаётся при необходимости):
// текстовые файлы проходят подстановку, остальные копируются байт в байт. Строковые значения
// JSON экранируются, а Markdown получает обычный текст; оформление шаблона не меняется.
func CopyTemplate(template fs.FS, target string, values Placeholders) error {
	// В JSON строковые плейсхолдеры уже окружены кавычками шаблона. Числовой fps
	// передаётся проверенной последовательностью цифр и не требует внешних кавычек.
	jsonValues := make(Placeholders, len(values))
	for key, value := range values {
		quoted := dynvalue.Quote(value)
		jsonValues[key] = quoted[1 : len(quoted)-1]
	}
	return fs.WalkDir(template, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("Шаблон проекта не найден: %s: %w", name, err)
		}
		destination := filepath.Join(target, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o777)
		}
		data, err := fs.ReadFile(template, name)
		if err != nil {
			return err
		}
		if isText(path.Base(name)) {
			fileValues := values
			if path.Ext(name) == ".json" {
				fileValues = jsonValues
			}
			data = []byte(RenderPlaceholders(dynvalue.DecodeUTF8(data), fileValues))
		}
		// Новый файл создаётся с правами 0666 с учётом umask.
		return os.WriteFile(destination, data, 0o666)
	})
}
