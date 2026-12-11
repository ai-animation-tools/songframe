package buildanimatic

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/mediaadapters"
	"songframe/internal/projectfs"
)

// publicationState изолирует существующий журнал от профиля пользователя.
func publicationState(t *testing.T) {
	t.Helper()
	local := t.TempDir()
	previous := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return local, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previous })
}

// TestAnimaticPublicationRejectsIncomplete сохраняет прежний комплект при неполном staging.
func TestAnimaticPublicationRejectsIncomplete(t *testing.T) {
	publicationState(t)
	root, work := t.TempDir(), t.TempDir()
	previous := map[string]string{"film.mp4": "старое видео", "manifest.json": `{"video_file":"film.mp4"}`, "README.md": "старый текст", "index.html": "страница"}
	for name, data := range previous {
		writeFile(t, filepath.Join(root, "plan/animatic/latest", name), data)
	}
	writeFile(t, filepath.Join(work, "film.mp4"), "новое видео")
	writeFile(t, filepath.Join(work, "README.md"), "новый текст")
	lock := projectfs.LockProject(root)
	err := publish(root, work, "film.mp4")
	lock.Unlock()
	if err == nil {
		t.Fatal("неполный комплект опубликован")
	}
	for name, want := range previous {
		if string(readFile(t, filepath.Join(root, "plan/animatic/latest", name))) != want {
			t.Fatalf("изменён %s", name)
		}
	}
}

// TestAnimaticPublicationReplacesDamagedReceipt допускает штатную замену битого производного JSON.
func TestAnimaticPublicationReplacesDamagedReceipt(t *testing.T) {
	publicationState(t)
	for _, damaged := range []string{"{", "[]", `{"video_file":7}`} {
		t.Run(damaged, func(t *testing.T) {
			root, work := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(root, "plan/animatic/latest/manifest.json"), damaged)
			for name, data := range map[string]string{"film.mp4": "новый ролик", "manifest.json": `{"video_file":"film.mp4"}`, "README.md": "готово"} {
				writeFile(t, filepath.Join(work, name), data)
			}
			lock := projectfs.LockProject(root)
			err := publish(root, work, "film.mp4")
			lock.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"film.mp4", "manifest.json", "README.md"} {
				if string(readFile(t, filepath.Join(root, "plan/animatic/latest", name))) != string(readFile(t, filepath.Join(work, name))) {
					t.Fatalf("не опубликован %s", name)
				}
			}
			if _, err := os.Stat(filepath.Join(root, "plan/animatic/latest/index.html")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}
