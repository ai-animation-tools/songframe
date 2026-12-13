package deriveshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
)

// publicationFixture собирает пробу только подставными исполнителями.
// Байты синтетического образца читаются локально; настоящие FFmpeg/ffprobe не запускаются.
func publicationFixture(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("подставные POSIX-исполнители требуют /bin/sh")
	}
	directory := t.TempDir()
	ffmpeg, ffprobe := filepath.Join(directory, "encode"), filepath.Join(directory, "probe")
	for path, script := range map[string]string{
		ffmpeg: `#!/bin/sh
if [ "$1" = "-version" ]; then printf 'ffmpeg synthetic-publication\n'; exit 0; fi
frames=0
previous=
for arg do
  if [ "$previous" = "-frames:v" ]; then frames="$arg"; fi
  previous="$arg"
  target="$arg"
done
if [ "$frames" = 0 ]; then printf 'synthetic preview' > "$target"; exit; fi
printf '{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"30/1","nb_frames":"%s","duration":"10"}],"format":{"duration":"10"}}' "$frames" > "$target"
`,
		ffprobe: `#!/bin/sh
for target do :; done
case "$target" in
  */candidate.mp4) cat "$target" ;;
  *) exit 42 ;;
esac
`,
	} {
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	previous := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return ffmpeg, ffprobe }
	t.Cleanup(func() { mediacmd.Programs = previous })
	root := filepath.Join(t.TempDir(), "project")
	copyDir(t, baseProject(t, "checks-base"), root)
	recipe := filepath.Join(root, "plan", "derived", "M05", "recipe.json")
	if err := os.MkdirAll(filepath.Dir(recipe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recipe, []byte(`{"mode":"still","frame":7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	work := "plan/derived/M05/publication-probe"
	result, err := build(context.Background(), "M05", "plan/derived/M05/recipe.json", work, root)
	if err != nil {
		t.Fatalf("подготовка синтетической пробы: %v", err)
	}
	// Приёмка и восстановление используют готовую пробу, повторный запуск медиа запрещён.
	mediacmd.Programs = func() (string, string) {
		t.Fatal("повторный вызов медиапрограммы после сборки пробы")
		return "", ""
	}
	return &fixture{project: root, work: work, token: result.Value("result_token").(string)}
}

// forbidPublication ловит даже попытку замены, которую последующий откат мог бы скрыть.
func forbidPublication(t *testing.T) {
	t.Helper()
	replaced(t, &publishDirectory, func(string, string, string) error {
		t.Fatal("отказ дошёл до публикации комплекта")
		return errInjected
	})
	replaced(t, &publishFile, func(string, string) error {
		t.Fatal("отказ дошёл до публикации документа")
		return errInjected
	})
}

// TestPublicationDerivedKeepsNewNeighbourReadme изменяет представление соседнего плана
// после копирования проекта. Приёмка отказывает до публикации и сохраняет новую версию соседа.
func TestPublicationDerivedKeepsNewNeighbourReadme(t *testing.T) {
	f := publicationFixture(t)
	readme := filepath.Join(f.project, "assets", "shots", "M01", "README.md")
	before, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	updated := append(append([]byte{}, before...), []byte("\nНовый монтаж соседнего плана.\n")...)
	expected := treeSnapshot(t, f.project, f.project)
	text := string(updated)
	expected["assets/shots/M01/README.md"] = treeEntry{Text: &text}
	forbidPublication(t)
	staged, written := make(chan struct{}), make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var once sync.Once
	projectfs.SetWriteCheck("publication-neighbour", func(root string) []string {
		if strings.Contains(filepath.ToSlash(root), History+"/") {
			once.Do(func() {
				close(staged)
				select {
				case err := <-written:
					if err != nil {
						t.Errorf("обновление соседа: %v", err)
					}
				case <-ctx.Done():
					t.Error("обновление соседа заблокировано во время подготовки")
				}
			})
		}
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("publication-neighbour", nil) })
	go func() {
		select {
		case <-staged:
		case <-ctx.Done():
			written <- ctx.Err()
			return
		}
		lock := projectfs.LockProject(f.project)
		err := projectfs.WriteFile(readme, updated, 0)
		lock.Changed()
		lock.Unlock()
		written <- err
	}()
	result, err := accept(ctx, f.work, f.token, MissingTargetVersion, false, f.project)
	if result != nil || !errors.Is(err, projectfs.ErrSnapshotChanged) {
		t.Fatalf("приёмка не отказала по общей свежести: %v", err)
	}
	if err.Error() != projectfs.ErrSnapshotChanged.Error() || strings.TrimSpace(err.Error()) == "" {
		t.Fatal("потеряно объяснение смены снимка")
	}
	select {
	case <-staged:
	default:
		t.Fatalf("приёмка не дошла до подготовленной копии: %v", err)
	}
	directory, journal := f.journal(t, 0)
	if journal.Value("state") != "failed" || len(journal.Value("files").([]any)) != 0 {
		t.Fatal("устаревшая приёмка не завершилась до резервирования")
	}
	// Кроме записи соседа допускается только журнал отказа без резервов и staging.
	after := treeSnapshot(t, f.project, f.project)
	history := History + "/" + filepath.Base(directory)
	for _, name := range []string{History, history, history + "/journal.json"} {
		delete(after, name)
	}
	sameState(t, expected, after)
}
