package applymontage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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

// checkMaterialRefusal проверяет обе границы до подготовки транзакции.
// Снимок включает пустые папки, историю и ревизии, даже если туда успели записать только один файл.
func checkMaterialRefusal(t *testing.T, root string, want error, run func() error) {
	t.Helper()
	before := snapshot(t, root, root, false)
	injectIDs(t, nil)
	previous := mediacmd.Programs
	mediacmd.Programs = func() (string, string) {
		t.Fatal("неверная версия дошла до медиаграницы")
		return "", ""
	}
	defer func() { mediacmd.Programs = previous }()
	err := run()
	if !errors.Is(err, want) || !toolrt.Is(err, toolrt.ValueError) || strings.TrimSpace(err.Error()) == "" || err.Error() != want.Error() {
		t.Fatalf("отказ выбора материала: %v, ожидался %v", err, want)
	}
	if !reflect.DeepEqual(before, snapshot(t, root, root, false)) {
		t.Fatal("ранний отказ изменил дерево проекта")
	}
}

// TestMaterialVersionsRejectChangedSelection доказывает отказ старого/заменённого источника
// до чтения метаданных, создания журнала и каких-либо изменений исходников.
func TestMaterialVersionsRejectChangedSelection(t *testing.T) {
	for _, change := range []string{"old-clip", "old-song", "changed-clip", "changed-song", "missing-clip", "missing-song", "bad-version"} {
		t.Run(change, func(t *testing.T) {
			root, draft := versionDraft(t)
			want := errMaterialVersion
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
				want = errMaterialChanged
				selected := clip
				if strings.HasSuffix(change, "-song") {
					selected = audio
				}
				path := join(root, selected.Value("path").(string))
				if strings.HasPrefix(change, "missing-") {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					break
				}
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
			checkMaterialRefusal(t, root, want, func() error { return verifyDraftMaterials(root, draft) })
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
	checkMaterialRefusal(t, root, errMaterialVersion, func() error {
		result, err := Apply(context.Background(), draft, root, false)
		if result != nil {
			t.Fatal("отказ вернул результат применения")
		}
		return err
	})
}
