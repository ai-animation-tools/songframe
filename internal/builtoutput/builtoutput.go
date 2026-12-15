// Package builtoutput задаёт границы удаления готовых результатов: удалять можно только обычные
// папки и файлы в plan/batches выбранного проекта. Для проб глубина фиксирована, а пакет
// для монтажёра может лежать в подпапках; сам общий каталог plan/batches результатом не является.
// Каждый участок пути проверяется lstat: символическая ссылка на папку не должна выводить удаление
// к исходникам или в другой проект. Пакет только проверяет путь, ничего не удаляет.
//
// Потребители: удаление пакета для монтажёра (production.removeBundle) и проб стыков (checks.removeReview).
package builtoutput

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Kind — что ожидается по пути.
type Kind string

const (
	// Directory — папка plan/batches/<имя>.
	Directory Kind = "directory"
	// File — файл plan/batches/<имя>/<файл>.
	File Kind = "file"
	// BundleDirectory — отдельная папка экспортного пакета на любой глубине внутри plan/batches.
	BundleDirectory Kind = "bundle-directory"
	// BundleFile — файл внутри отдельной папки экспортного пакета, в том числе вложенного.
	BundleFile Kind = "bundle-file"
)

// Тексты отказов удаления.
const (
	textAbsolutePathRequired = "Укажите абсолютный путь собранного результата."
	textOutsideBatches       = "Удалять можно только собранные результаты внутри plan/batches выбранного проекта."
	textMissingOrLink        = "Результат отсутствует или путь содержит символическую ссылку. Обновите список."
	textDirectoryMissing     = "Папка собранного результата отсутствует. Обновите список."
	textFileRequired         = "Собранный результат должен быть обычным файлом."
)

var (
	// ErrAbsolutePathRequired — для удаления нужен абсолютный путь результата.
	ErrAbsolutePathRequired = errors.New(textAbsolutePathRequired)
	// ErrOutsideBatches — путь вне допустимой глубины или папки результатов.
	ErrOutsideBatches = errors.New(textOutsideBatches)
	// ErrMissingOrLink — компонент пути недоступен или является ссылкой.
	ErrMissingOrLink = errors.New(textMissingOrLink)
)

// Checked возвращает абсолютный нормализованный путь результата или понятную ошибку.
// Directory/File сохраняют фиксированную глубину проб; BundleDirectory/BundleFile разрешают
// вложенные папки пакетов, но не общий plan/batches и не файлы непосредственно в нём.
func Checked(project, path string, kind Kind) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrAbsolutePathRequired
	}
	root, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	target := filepath.Clean(path)
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return "", ErrOutsideBatches
	}
	parts := strings.Split(relative, string(filepath.Separator))
	isFile := kind == File || kind == BundleFile
	isBundle := kind == BundleDirectory || kind == BundleFile
	want := 3
	if isFile {
		want = 4
	}
	if len(parts) < want || !isBundle && len(parts) != want || parts[0] != "plan" || parts[1] != "batches" {
		return "", ErrOutsideBatches
	}
	current := root
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", ErrMissingOrLink
		}
		if index < len(parts)-1 || kind == Directory || kind == BundleDirectory {
			if !info.IsDir() {
				return "", errors.New(textDirectoryMissing)
			}
		} else if !info.Mode().IsRegular() {
			return "", errors.New(textFileRequired)
		}
	}
	return target, nil
}
