package applymontage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/mediacmd"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// versionDraft создаёт только выбранные текстовые файлы и черновик: для раннего отказа
// реестр/комплекты не нужны, до медиаграницы такой черновик доходить не должен.
func versionDraft(t *testing.T) (string, *toolrt.Dict) {
	t.Helper()
	root := t.TempDir()
	for name, data := range map[string]string{"source/song.mp3": "исходная песня", "assets/shots/M01/original.mp4": "исходное видео"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	identity := func(name string) *toolrt.Dict {
		digest, err := sha(join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return toolcli.Record("path", name, "source_sha256", digest)
	}
	audio := identity("source/song.mp3")
	audio.Set("start_frame", toolrt.NewInt(0))
	audio.Set("end_frame_exclusive", toolrt.NewInt(12))
	clip := identity("assets/shots/M01/original.mp4")
	clip.Set("id", "clip")
	clip.Set("scene", "M01")
	clip.Set("kind", "video")
	clip.Set("source_start_frame", toolrt.NewInt(0))
	clip.Set("source_end_frame_exclusive", toolrt.NewInt(12))
	clip.Set("source_frames", nil)
	return root, toolcli.Record("schema_version", toolrt.NewInt(1), "name", "Проверка выбранных версий", "audio", audio, "clips", []any{clip}, "base_scenes_sha256", "", "base_manifest_sha256", toolrt.NewDict())
}

// TestMaterialVersionsRejectChangedSelection доказывает отказ старого/заменённого источника
// до чтения метаданных, создания журнала и каких-либо изменений исходников.
func TestMaterialVersionsRejectChangedSelection(t *testing.T) {
	for _, change := range []string{"old-clip", "old-song", "changed-clip", "changed-song", "bad-version"} {
		t.Run(change, func(t *testing.T) {
			root, draft := versionDraft(t)
			clip := dict(draft.Value("clips").([]any)[0])
			audio := dict(draft.Value("audio"))
			switch change {
			case "old-clip":
				clip.Delete("source_sha256")
			case "old-song":
				audio.Delete("source_sha256")
			case "bad-version":
				clip.Set("source_sha256", "не версия")
			default:
				selected := clip
				if change == "changed-song" {
					selected = audio
				}
				path := join(root, selected.Value("path").(string))
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				previous, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(strings.Repeat("x", len(previous))), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			before := projectFiles(t, root)
			oldPrograms := mediacmd.Programs
			mediacmd.Programs = func() (string, string) {
				t.Fatal("неверная версия дошла до медиаграницы")
				return "", ""
			}
			t.Cleanup(func() { mediacmd.Programs = oldPrograms })
			if err := verifyDraftMaterials(root, draft); err == nil || !strings.Contains(err.Error(), "заново") {
				t.Fatalf("нет отказа с повторным выбором: %v", err)
			}
			if _, err := os.Stat(join(root, History)); !os.IsNotExist(err) {
				t.Fatal("создан журнал до проверки выбранных версий")
			}
			after := projectFiles(t, root)
			if len(before) != len(after) {
				t.Fatal("ранний отказ изменил дерево")
			}
			for name, data := range before {
				if string(after[name]) != string(data) {
					t.Fatal("ранний отказ изменил " + name)
				}
			}
		})
	}
}

// TestApplyMaterialVersionsPinSelectedInput использует изученные POSIX-заглушки кодирования
// и проверки. Временная inplace-подмена живого оригинала не должна попасть в рендер staging.
func TestApplyMaterialVersionsPinSelectedInput(t *testing.T) {
	root := publicationProject(t)
	draft := makeDraft(t, root, interval{"M01", 0, 240}, interval{"M02", 0, 120})
	previous := renderEditHook
	defer func() { renderEditHook = previous }()
	checked := false
	renderEditHook = func(ctx context.Context, source, filter string, frames toolrt.Int, target string, fps int64) error {
		if !checked {
			checked = true
			clip := dict(draft.Value("clips").([]any)[0])
			original := join(root, clip.Value("path").(string))
			old, err := os.ReadFile(original)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(original, []byte("временная подмена того же inode"), 0600); err != nil {
				t.Fatal(err)
			}
			selected, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(original, old, 0600); err != nil {
				t.Fatal(err)
			}
			if string(selected) != string(old) {
				t.Fatal("рендер прочитал подменённый живой оригинал")
			}
		}
		return previous(ctx, source, filter, frames, target, fps)
	}
	if _, err := Apply(context.Background(), draft, root, false); err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("подставной рендер не вызван")
	}
}

// TestApplyMaterialVersionsMissingBeforeMedia проверяет обязательность явного выбора на
// полном маршруте Apply: структура и прежние пути корректны, рендер ещё не начинается.
func TestApplyMaterialVersionsMissingBeforeMedia(t *testing.T) {
	root := publicationProject(t)
	draft := makeDraft(t, root, interval{"M01", 0, 240}, interval{"M02", 0, 120})
	dict(draft.Value("clips").([]any)[0]).Delete("source_sha256")
	previous := mediacmd.Programs
	mediacmd.Programs = func() (string, string) {
		t.Fatal("Apply начал медиа до проверки выбранной версии")
		return "", ""
	}
	defer func() { mediacmd.Programs = previous }()
	if _, err := Apply(context.Background(), draft, root, false); err == nil || !strings.Contains(err.Error(), "заново") {
		t.Fatalf("Apply не потребовал повторного выбора: %v", err)
	}
	if _, err := os.Stat(join(root, History)); !os.IsNotExist(err) {
		t.Fatal("Apply создал журнал для невыбранного материала")
	}
}
