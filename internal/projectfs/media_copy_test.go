package projectfs

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// TestPinnedMediaCopyKeepsBytes доказывает отдельное владение байтами даже при записи
// в прежний inode; ошибочный ожидаемый отпечаток не оставляет пригодного результата.
func TestPinnedMediaCopyKeepsBytes(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source.mp4"), filepath.Join(root, "pinned.mp4")
	original := []byte("синтетический исходник")
	sum := sha256.Sum256(original)
	if err := os.WriteFile(source, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CopyVerifiedFile(source, target, hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("замена в том же inode"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != string(original) {
		t.Fatalf("копия изменилась: %q %v", data, err)
	}
	if err := CopyVerifiedFile(source, target, hex.EncodeToString(sum[:])); err == nil {
		t.Fatal("неверный отпечаток принят")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("осталась неверная копия: %v", err)
	}
}
