//go:build !linux

package filedigest

import (
	"fmt"
	"os"
)

// identity вне Linux использует размер и mtime. Такого ключа недостаточно для проверки
// файла, восстановленного с прежними метаданными.
func identity(info os.FileInfo) (string, bool) {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()), false
}
