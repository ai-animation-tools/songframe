// Package projectfs записывает файлы проекта и локального состояния атомарно и решает,
// разрешена ли запись в проект. Общая граница снимка, публикации и восстановления — в publication.go.
// Чтение и открытие проекта остаются в internal/project.
//
// Формат JSON проекта — отступ в два пробела, ключи в порядке документа, перевод строки в конце;
// HTML-символы и U+2028/U+2029 не экранируются, \b и \f пишутся короткими escape. Байты
// проектных файлов зафиксированы эталонами testdata/golden в этом формате.
package projectfs

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"songframe/internal/dynvalue"
	"songframe/internal/project"
)

// writeData и syncFile — точки подмены для тестов сбоя посреди записи; в работе не меняются.
var (
	writeData = func(file *os.File, data []byte) error {
		_, err := file.Write(data)
		return err
	}
	syncFile = func(file *os.File) error { return file.Sync() }
)

// MarshalJSON возвращает байты в формате JSON проекта (см. описание пакета).
//
// Порядок ключей задаёт значение: поля структуры — в порядке объявления, json.RawMessage —
// как есть; ключи map Go сортирует, а не хранит в порядке вставки, поэтому для документов
// с заданным порядком нужны структуры или RawMessage. Отличия encoding/json от формата проекта
// исправляются: HTML-символы не экранируются, U+2028/U+2029 пишутся как есть, \b и \f — короткими
// escape.
func MarshalJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return projectEscapes(buffer.Bytes()), nil
}

// projectEscapes приводит escape-последовательности encoding/json к формату проекта.
// Обратная косая вне строк в JSON не встречается, поэтому достаточно пройти по парам «\x»:
// экранированная косая «\\» пропускается целиком и не путается с началом \u2028.
func projectEscapes(data []byte) []byte {
	if !bytes.Contains(data, []byte(`\u`)) {
		return data
	}
	result := make([]byte, 0, len(data))
	for index := 0; index < len(data); index++ {
		if data[index] != '\\' || index+1 >= len(data) {
			result = append(result, data[index])
			continue
		}
		if data[index+1] == 'u' && index+6 <= len(data) {
			switch string(data[index+2 : index+6]) {
			case "2028":
				result = append(result, "\u2028"...)
				index += 5
				continue
			case "2029":
				result = append(result, "\u2029"...)
				index += 5
				continue
			case "0008":
				result = append(result, `\b`...)
				index += 5
				continue
			case "000c":
				result = append(result, `\f`...)
				index += 5
				continue
			}
		}
		result = append(result, data[index], data[index+1])
		index++
	}
	return result
}

// WriteJSON атомарно заменяет файл JSON-документом в формате проекта (MarshalJSON).
// Ошибка сериализации не трогает файл; сообщение об ошибке — то же, что у сбоя записи.
func WriteJSON(path string, value any) error {
	data, err := MarshalJSON(value)
	if err != nil {
		return writeFailed(path, err)
	}
	return WriteFile(path, data, 0)
}

// WriteFile атомарно заменяет файл: данные пишутся во временный файл в той же папке
// (тот же том, поэтому rename атомарен), сбрасываются на диск, затем переименовываются
// поверх цели. Сбой на любом шаге оставляет прежний файл целым, а временный удаляется.
//
// perm 0 сохраняет права существующего файла, а для нового берёт 0600 (с учётом umask).
// Родительские папки создаются при необходимости.
// После rename на Unix сбрасывается и каталог, чтобы замена пережила сбой питания.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return writeFile(path, "", perm, false, func(file *os.File) error { return writeData(file, data) })
}

// WriteFileFrom атомарно копирует поток с точными правами, без повторного применения umask.
// Журнал публикации использует его для больших резервов, не загружая медиа в память.
func WriteFileFrom(path string, source io.Reader, perm os.FileMode) error {
	return writeFile(path, "", perm, true, func(file *os.File) error {
		_, err := io.Copy(file, source)
		return err
	})
}

// WriteFileFromTemporary использует заранее внесённое в журнал имя временного файла рядом
// с целью. После обрыва процесса владелец журнала может убрать именно свой незавершённый файл.
func WriteFileFromTemporary(path, temporary string, source io.Reader, perm os.FileMode) error {
	return writeFileWithTemporary(path, temporary, perm, true, func(file *os.File) error {
		_, err := io.Copy(file, source)
		return err
	})
}

// WriteFileWithTemporary пишет поток во временный файл рядом с целью. До возврата из fill
// владелец потока может проверить размер и отпечаток. Права применяются как в WriteFile.
func WriteFileWithTemporary(path, temporary string, perm os.FileMode, fill func(io.Writer) error) error {
	return writeFileWithTemporary(path, temporary, perm, false, func(file *os.File) error { return fill(file) })
}

// writeFileWithTemporary проверяет расположение именованного временного файла перед записью.
func writeFileWithTemporary(path, temporary string, perm os.FileMode, exactMode bool, fill func(*os.File) error) error {
	if filepath.Dir(path) != filepath.Dir(temporary) || filepath.Clean(path) == filepath.Clean(temporary) {
		return writeFailed(path, errors.New("временный файл должен находиться рядом с целью"))
	}
	return writeFile(path, temporary, perm, exactMode, fill)
}

// writeFile — общая атомарная оболочка для байтов и потоков. Обычная запись сохраняет
// прежнюю семантику perm=0, а журнал передаёт уже вычисленные точные права, включая 0000.
func writeFile(path, temporary string, perm os.FileMode, exactMode bool, fill func(*os.File) error) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o777); err != nil {
		return writeFailed(path, err)
	}
	if perm == 0 && !exactMode {
		perm = 0o600
		if info, err := os.Stat(path); err == nil {
			perm = info.Mode().Perm()
		}
	}
	if temporary == "" {
		suffix := make([]byte, 16)
		if _, err := rand.Read(suffix); err != nil {
			return writeFailed(path, err)
		}
		temporary = path + "." + hex.EncodeToString(suffix) + ".tmp"
	}
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return writeFailed(path, err)
	}
	defer os.Remove(temporary)
	err = fill(file)
	if err == nil && exactMode {
		err = file.Chmod(perm)
	}
	if err == nil {
		err = syncFile(file)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary, path)
	}
	if err != nil {
		return writeFailed(path, err)
	}
	syncDirectory(directory)
	return nil
}

// syncDirectory — необязательное усиление: ошибка не отменяет уже выполненную замену.
// В Windows каталог нельзя сбросить через дескриптор, там шаг пропускается.
func syncDirectory(directory string) {
	if runtime.GOOS == "windows" {
		return
	}
	if handle, err := os.Open(directory); err == nil {
		_ = handle.Sync()
		_ = handle.Close()
	}
}

// fileFailure — сообщение о сбое чтения или записи файла с исходной ошибкой (errors.Is/As по ней
// продолжают работать).
type fileFailure struct {
	message string
	err     error
}

func (e *fileFailure) Error() string { return e.message }
func (e *fileFailure) Unwrap() error { return e.err }

// fileReason — причина сбоя для сообщения: русское описание errno (dynvalue.FsError без пути)
// или текст ошибки, если errno у неё нет.
func fileReason(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) || errors.Is(err, fs.ErrNotExist) {
		return dynvalue.FsError("", "", err).Error()
	}
	return err.Error()
}

// writeFailed — пользовательское сообщение о сбое записи файла: путь от папки проекта
// (project.ShownPath), причина по-русски и что сделать.
func writeFailed(path string, err error) error {
	hint := "Проверьте доступ на запись к папке."
	switch {
	case errors.Is(err, syscall.ENOSPC):
		hint = "Освободите место на диске."
	case errors.Is(err, syscall.EROFS):
		hint = "Перенесите проект на диск, доступный для записи."
	}
	return &fileFailure{"Не удалось сохранить " + project.ShownPath(path) + ": " + fileReason(err) + ". " + hint, err}
}

// ReadJSON читает JSON-объект (или массив: он допускается наравне с объектом) в value.
// Отсутствующий файл — (false, nil), чтобы вызывающий подставил значение по умолчанию;
// повреждённый — ошибка с путём и советом: файл не трогается и не перезаписывается.
func ReadJSON(path string, value any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err == nil {
		trimmed := bytes.TrimLeft(data, " \t\r\n")
		if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
			if json.Valid(data) {
				err = errors.New("ожидался JSON-объект")
			} else {
				err = json.Unmarshal(data, value)
			}
		} else {
			err = json.Unmarshal(data, value)
		}
	}
	if err != nil {
		return true, &fileFailure{"Не удалось прочитать " + project.ShownPath(path) + ": " + fileReason(err) + ". Файл сохранён; исправьте его или перенесите в резервную папку.", err}
	}
	return true, nil
}
