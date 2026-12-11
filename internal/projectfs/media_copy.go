package projectfs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// CopyVerifiedFile закрепляет выбранные байты отдельной потоковой копией и сверяет
// их с ожидаемым отпечатком. В отличие от CopyTo снимка, копия выдерживает запись
// в прежний inode; её путь принадлежит временной папке вызывающего. Выбор источника
// и копирование выполняются под LockProject, кодирование — после освобождения.
func CopyVerifiedFile(source, target, expected string) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	hash := sha256.New()
	err = WriteFileFrom(target, io.TeeReader(file, hash), 0o600)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && hex.EncodeToString(hash.Sum(nil)) != expected {
		err = fmt.Errorf("Источник изменился до закрепления материала. Повторите действие по текущим данным.")
	}
	if err != nil {
		_ = os.Remove(target)
	}
	return err
}
