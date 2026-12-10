package referenceimage

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// link подменяется в проверке копирования между томами без жёстких ссылок.
var link = os.Link

// place создаёт to по образцу from (info — его Lstat): папку с содержимым и правами образца,
// символическую ссылку с тем же целевым путём или файл — жёсткой ссылкой либо копией.
func place(from, to string, info fs.FileInfo) error {
	mode := info.Mode()
	switch {
	case mode.IsDir():
		// Права ставятся после заполнения: папка без права записи иначе не приняла бы содержимое.
		if err := os.Mkdir(to, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			child, err := os.Lstat(filepath.Join(from, entry.Name()))
			if err != nil {
				return err
			}
			if err := place(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name()), child); err != nil {
				return err
			}
		}
		return os.Chmod(to, mode.Perm())
	case mode&fs.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	}
	if err := link(from, to); err == nil {
		return nil
	}
	return copyFile(from, to, mode.Perm())
}

// copyFile копирует данные и права файла; запасной путь, когда жёсткая ссылка невозможна.
func copyFile(from, to string, perm fs.FileMode) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	if closeErr := target.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(to, perm)
	}
	if err != nil {
		_ = os.Remove(to)
	}
	return err
}
