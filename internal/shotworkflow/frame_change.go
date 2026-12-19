package shotworkflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"songframe/internal/toolrt"
)

// frameChange хранит обратные действия под блокировкой проекта. Запись workflow.json
// атомарна и идёт последней. До неё даже обрезка истории должна быть обратимой.
type frameChange struct {
	undo   []func() error
	backup string
}

// move переносит файл на свободное место. При откате не затираем файл,
// если предыдущий обратный перенос не смог освободить исходное имя.
func (c *frameChange) move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return toolrt.OSErrorFrom(err, from)
	}
	c.undo = append(c.undo, func() error {
		if _, err := os.Lstat(from); err == nil {
			return fmt.Errorf("Не удалось вернуть %s из %s: место занято.", from, to)
		} else if !os.IsNotExist(err) {
			return err
		}
		return os.Rename(to, from)
	})
	return nil
}

// created регистрирует новый файл, включая неполную копию при отказе записи.
func (c *frameChange) created(path string) {
	c.undo = append(c.undo, func() error {
		if err := os.Remove(path); !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

// stash убирает обрезаемый вариант или прежний файл под вторым расширением.
// Переименование в том же каталоге не требует места под копии изображений.
func (c *frameChange) stash(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("Вместо файла опоры найден каталог %s.", path)
	}
	if c.backup == "" {
		c.backup, err = os.MkdirTemp(filepath.Dir(path), ".frame-")
		if err != nil {
			return err
		}
	}
	return c.move(path, filepath.Join(c.backup, strconv.Itoa(len(c.undo))+"-"+filepath.Base(path)))
}

// finish при ошибке возвращает файлы в обратной последовательности.
// При неполном откате оставляем резерв и сообщаем обе причины.
func (c *frameChange) finish(result *error) {
	if *result != nil {
		var failed error
		for i := len(c.undo) - 1; i >= 0; i-- {
			if err := c.undo[i](); err != nil {
				failed = errors.Join(failed, err)
			}
		}
		if failed != nil {
			*result = errors.Join(*result, fmt.Errorf("Не удалось восстановить опору: %w", failed))
			return
		}
	}
	if c.backup != "" {
		_ = os.RemoveAll(c.backup)
	}
}
