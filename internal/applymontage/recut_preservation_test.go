package applymontage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/acceptshot"
	"songframe/internal/assetpackage"
	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/toolrt"
)

// TestApplyThenRecutPreservesSources повторяет рабочий вход Apply с принятым video.mp4,
// затем дважды меняет участок. Подставные кодировщики дают заведомо разные байты;
// каждый прежний манифест и источник остаётся пригодным после следующей ревизии.
func TestApplyThenRecutPreservesSources(t *testing.T) {
	root := publicationProject(t)
	local := t.TempDir()
	previous := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return local, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previous })
	kit := filepath.Join(root, "assets/shots/M01")
	if err := os.WriteFile(filepath.Join(kit, "video.mp4"), []byte("принятый монтаж до Apply; отличные байты"), 0644); err != nil {
		t.Fatal(err)
	}
	value, err := toolrt.LoadJSONFile(filepath.Join(kit, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	desc, err := Descriptor(kit, "video.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if err := assetpackage.Descriptors(value, func(item *toolrt.Dict) error {
		if item.Value("path") == "video.mp4" {
			item.Set("sha256", desc.Value("sha256"))
			item.Set("bytes", desc.Value("bytes"))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := toolrt.WriteJSONAtomic(filepath.Join(kit, "manifest.json"), value); err != nil {
		t.Fatal(err)
	}
	draft := makeDraft(t, root, interval{"M01", 0, 240}, interval{"M02", 0, 120})
	for _, raw := range draft.Value("clips").([]any) {
		clip := raw.(*toolrt.Dict)
		// Здесь явно выбирается принятый монтаж вместо original: путь и версия
		// должны описывать одни байты, иначе Apply правильно отклонит этот черновик.
		path := "assets/shots/" + clip.Value("scene").(string) + "/video.mp4"
		version, err := sha(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		clip.Set("path", path)
		clip.Set("source_sha256", version)
	}
	if _, err := Apply(context.Background(), draft, root, true); err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	if err := filepath.WalkDir(kit, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			relative, _ := filepath.Rel(kit, name)
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			before[relative] = data
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := acceptshot.Recut(context.Background(), root, "M01", acceptshot.CutPreview{Start: 10, End: 250}); err != nil {
			t.Fatal(err)
		}
		if _, err := assetpackage.ValidatePackage(filepath.Join(kit, "manifest.json"), "M01", root); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range before {
		if name == "manifest.json" || name == "README.md" {
			continue
		}
		got, err := os.ReadFile(filepath.Join(kit, name))
		if err != nil || string(got) != string(data) {
			t.Fatalf("потерян источник %s: %v", name, err)
		}
	}
	// Восстановление прошлого манифеста в отдельной копии проверяет все его описатели
	// относительно прежнего корня комплекта, как требует контракт монтажной истории.
	restored := filepath.Join(t.TempDir(), "kit")
	if err := acceptshot.CopyKit(kit, restored); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restored, "manifest.json"), before["manifest.json"], 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(restored, "manifest.json"), "M01", root); err != nil {
		t.Fatalf("история Apply не воспроизводима: %v", err)
	}
	if _, err := golden.TreeDigest(kit); err != nil {
		t.Fatal(err)
	}
}
