package staticshot

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/assetpackage"
	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
)

// syntheticPreview создаёт квитанцию готового ролика без запуска кодировщика.
func syntheticPreview(t *testing.T, root, directory, content string) {
	t.Helper()
	view, err := Read(root, directory)
	if err != nil {
		t.Fatal(err)
	}
	stored := expected(view)
	stored.FFmpeg = "подставной кодировщик"
	name := filepath.Join(directory, "static", "preview-synthetic.mp4")
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	stored.Video = "static/preview-synthetic.mp4"
	stored.VideoSHA256 = digest(t, name)
	writeJSON(t, filepath.Join(directory, filepath.FromSlash(receiptFile)), stored)
}

// TestStaticReplaceKeepsPreviousKit проверяет контракт replace обоих комплектов:
// отказ без согласия не пишет проект, с согласием новый комплект цел и прежний полностью сохранён.
func TestStaticReplaceKeepsPreviousKit(t *testing.T) {
	root, directory := project(t)
	local := t.TempDir()
	previous := mediaadapters.StateDir
	mediaadapters.StateDir = func() (string, error) { return local, nil }
	t.Cleanup(func() { mediaadapters.StateDir = previous })
	syntheticPreview(t, root, directory, "первый синтетический ролик")
	if _, err := Accept(context.Background(), root, directory, AcceptOptions{}); err != nil {
		t.Fatal(err)
	}
	kit := filepath.Join(root, "assets/shots/M03")
	if err := os.WriteFile(filepath.Join(kit, "заметка.txt"), []byte("сохранить неизвестный файл"), 0644); err != nil {
		t.Fatal(err)
	}
	before, err := golden.TreeDigest(kit)
	if err != nil {
		t.Fatal(err)
	}
	syntheticPreview(t, root, directory, "второй синтетический ролик")
	tree, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Accept(context.Background(), root, directory, AcceptOptions{}); err == nil {
		t.Fatal("замена без replace разрешена")
	}
	after, err := golden.TreeDigest(root)
	if err != nil || tree != after {
		t.Fatalf("отказ изменил проект: %v", err)
	}
	result, err := Accept(context.Background(), root, directory, AcceptOptions{Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	relative, ok := result.Value("replaced").(string)
	if !ok {
		t.Fatal("не указан прежний комплект")
	}
	archive, err := golden.TreeDigest(filepath.Join(root, relative))
	if err != nil || archive != before {
		t.Fatalf("потерян архив: %v", err)
	}
	if _, err := assetpackage.ValidatePackage(filepath.Join(kit, "manifest.json"), "M03", root); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(kit, "video.mp4")); err != nil || string(data) != "второй синтетический ролик" {
		t.Fatalf("не тот материал: %v", err)
	}
}

// TestStaticLocalEmptyTarget принимает синтетическую пробу при отсутствующем или пустом
// назначении без согласия на замену; непустую папку сохраняет при отказе. Кодировщик не вызывается.
func TestStaticLocalEmptyTarget(t *testing.T) {
	for _, kind := range []string{"нет папки", "пустая папка", "папка с данными"} {
		t.Run(kind, func(t *testing.T) {
			root, directory := project(t)
			local := t.TempDir()
			previous := mediaadapters.StateDir
			mediaadapters.StateDir = func() (string, error) { return local, nil }
			t.Cleanup(func() { mediaadapters.StateDir = previous })
			syntheticPreview(t, root, directory, "синтетическая проба без кодека")
			target := filepath.Join(root, "assets/shots/M03")
			if kind != "нет папки" {
				if err := os.MkdirAll(target, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "папка с данными" {
				if err := os.WriteFile(filepath.Join(target, "заметка.txt"), []byte("сохранить"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Accept(context.Background(), root, directory, AcceptOptions{})
			if kind == "папка с данными" {
				if err == nil {
					t.Fatal("данные заменены без согласия")
				}
				after, readErr := golden.TreeDigest(root)
				if readErr != nil || after != before {
					t.Fatalf("отказ изменил проект: %v", readErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Value("replaced") != nil {
				t.Fatal("пустое назначение записано как прежний комплект")
			}
			if _, err := assetpackage.ValidatePackage(filepath.Join(target, "manifest.json"), "M03", root); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(target, "original.mp4")); err != nil || string(data) != "синтетическая проба без кодека" {
				t.Fatalf("оригинал: %v", err)
			}
		})
	}
}
