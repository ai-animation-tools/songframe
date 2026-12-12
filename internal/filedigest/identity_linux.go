//go:build linux

package filedigest

import (
	"fmt"
	"os"
	"syscall"
)

// identity использует dev:ino:size:mtimeNs:ctimeNs, если доступен полный Stat_t.
func identity(info os.FileInfo) (string, bool) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d:%d:%d:%d", stat.Dev, stat.Ino, stat.Size,
			stat.Mtim.Sec*1e9+stat.Mtim.Nsec, stat.Ctim.Sec*1e9+stat.Ctim.Nsec), true
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()), false
}
