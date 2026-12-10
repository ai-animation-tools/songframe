package scenarioapply

import (
	"os"
	"path/filepath"
	"testing"
)

// keepPublication задаёт порядок обычного сохранения: сначала keep, затем каноника.
// Различные байты, поля и права позволяют обнаружить частичный откат без пересборки JSON.
func keepPublication(t *testing.T) (string, []Change) {
	t.Helper()
	root := newProject(t)
	paths := []string{"plan/production-status.json", "plan/batches/shot-01/workflow.json", "plan/awaiting/shot-02/workflow.json", "source/manifest.json", "plan/cast.json", "plan/scenes.json"}
	changes := make([]Change, 0, len(paths))
	for _, name := range paths {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("{\"version\":\"прежде\", \"extra\":null}\r\n"), 0o640); err != nil {
			t.Fatal(err)
		}
		changes = append(changes, Change{Path: name, Next: []byte("{\"version\":\"после\", \"extra\":null}\r\n")})
	}
	return root, changes
}

// TestKeepPublicationFailureRestoresCanonicalAndTransfers проверяет каждый отказ после
// начала переноса: отмена повтора сохраняет прежнюю согласованную канонику и производство.
func TestKeepPublicationFailureRestoresCanonicalAndTransfers(t *testing.T) {
	for i := 1; i <= 6; i++ {
		t.Run(string(rune('0'+i)), func(t *testing.T) {
			root, changes := keepPublication(t)
			journal := newStore(t)
			before := tree(t, root)
			failOn(t, i, false)
			if err := journal.Publish(root, changes); err == nil {
				t.Fatal("ожидался отказ записи")
			}
			assertTree(t, before, tree(t, root))
			if journal.Pending(root) {
				t.Fatal("после полного отката остался журнал")
			}
		})
	}
}

// TestKeepPublicationCrashRestoresWholeSave открывает новым владельцем журнал на каждом
// переходе обычного сохранения; восстановление не требует повторять отвергнутый черновик.
func TestKeepPublicationCrashRestoresWholeSave(t *testing.T) {
	for i := 0; i <= 6; i++ {
		t.Run(string(rune('0'+i)), func(t *testing.T) {
			root, changes := keepPublication(t)
			journal := newStore(t)
			before := tree(t, root)
			crash(t, journal, root, changes, i)
			restarted := NewStore(journal.localDir)
			if err := restarted.Recover(root); err != nil {
				t.Fatal(err)
			}
			assertTree(t, before, tree(t, root))
			if err := restarted.Recover(root); err != nil {
				t.Fatal(err)
			}
		})
	}
}
