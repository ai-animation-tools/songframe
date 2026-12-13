// Package desktop открывает файлы и папки системными средствами, читает небольшие тексты,
// выбранные пользователем, и находит папку загрузок для файлов вне клипа. В Linux папка показывается через org.freedesktop.FileManager1.ShowFolders, иначе xdg-open
// с проверкой кода выхода; ошибки объясняют, что не удалось открыть.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"songframe/internal/process"
)

// TextLimit — предел ReadText: текст песни или идея, а не произвольный документ.
const TextLimit = 2 * 1024 * 1024

const (
	textMegabytes = "МБ"
	textTooLarge  = "Файл больше %d %s: выберите текстовый файл меньшего размера."
)

// ErrTextTooLarge отличает превышение лимита до чтения от ошибки файловой системы.
var ErrTextTooLarge = fmt.Errorf(textTooLarge, TextLimit/(1<<20), textMegabytes)

// Runner запускает системную команду без shell и возвращает понятную ошибку.
// Подменяется в тестах; по умолчанию — RunCommand с таймаутом 8 секунд.
type Runner func(command string, args ...string) error

// Opener открывает путь средствами ОС, кроме папки в Linux (её показывает ShowFolders).
type Opener func(path string) error

// Desktop связывает правила открытия с выполнением команд и нативным открытием Wails.
type Desktop struct {
	Platform string
	Run      Runner
	Open     Opener
}

const (
	textCommandMissing  = "Не найдена системная команда %s."
	textPathUnavailable = "Не удалось открыть «%s»: файл или папка не найдены либо недоступны."
	textOpenFailed      = "Не удалось открыть «%s»: %s"
)

// openFailure оставляет системную причину доступной через errors.Is и errors.As.
// В окно передаём только подготовленное сообщение без служебных подробностей запуска.
type openFailure struct {
	message string
	cause   error
}

func (e *openFailure) Error() string { return e.message }
func (e *openFailure) Unwrap() error { return e.cause }

// RunCommand повторяет runDesktopCommand: таймаут, отсутствующая программа и stderr
// превращаются в отдельные сообщения. Запуск — через общий process: без окна консоли
// в Windows и с завершением потомков при таймауте; stderr ограничен 64 КиБ, как maxBuffer.
func RunCommand(command string, args ...string) error {
	result, err := process.Run(context.Background(), process.Command{
		Path: command, Args: args, Timeout: 8 * time.Second, StderrLimit: 64 * 1024,
	})
	if err == nil {
		return nil
	}
	if errors.Is(err, process.ErrTimeout) {
		return &openFailure{"Системная команда открытия не ответила вовремя.", err}
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return &openFailure{fmt.Sprintf(textCommandMissing, command), err}
	}
	if text := strings.TrimSpace(string(result.Stderr)); text != "" {
		return &openFailure{truncate(text, 1000), err}
	}
	return &openFailure{"Системная команда открытия завершилась с ошибкой.", err}
}

// OpenPath открывает файл приложением по умолчанию, а папку — в файловом менеджере.
func (d Desktop) OpenPath(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return &openFailure{fmt.Sprintf(textPathUnavailable, path), err}
	}
	if err := d.open(path, info.IsDir()); err != nil {
		return &openFailure{fmt.Sprintf(textOpenFailed, path, err.Error()), err}
	}
	return nil
}

func (d Desktop) open(path string, directory bool) error {
	if d.Platform == "linux" && directory {
		// ShowFolders открывает содержимое папки, а не выделяет её в родительском каталоге.
		uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
		if err := d.Run("gdbus", "call", "--session", "--dest", "org.freedesktop.FileManager1",
			"--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowFolders",
			`["`+strings.ReplaceAll(uri, `"`, `\"`)+`"]`, ""); err == nil {
			return nil
		}
		return d.Run("xdg-open", path)
	}
	return d.Open(path)
}

// ReadText читает небольшой UTF-8 файл для подстановки в форму (shell.readText).
func ReadText(path string) (string, error) {
	return readText(path, os.ReadFile)
}

// readText проверяет размер до загрузки файла в память. Подменяемое чтение
// позволяет проверить, что при отказе за содержимым не обращались.
func readText(path string, readFile func(string) ([]byte, error)) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > TextLimit {
		return "", ErrTextTooLarge
	}
	data, err := readFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Default — платформа текущей ОС в обозначениях TS-контракта (win32 для Windows).
func Default(open Opener) Desktop {
	platform := runtime.GOOS
	if platform == "windows" {
		platform = "win32"
	}
	return Desktop{Platform: platform, Run: RunCommand, Open: open}
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}
