package animaticfresh

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// pathProjectFiles фиксирует имена и байты всего синтетического проекта: проверка свежести
// может читать квитанции с любыми разделителями, но не должна переписывать их при чтении.
func pathProjectFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			name, _ := filepath.Rel(root, path)
			files[filepath.ToSlash(name)] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestFreshKeyframePathSeparators проверяет ранее записанную квитанцию после переноса:
// разделители не меняют выбранную опору, а другой путь или байты по-прежнему снимают свежесть.
func TestFreshKeyframePathSeparators(t *testing.T) {
	for _, style := range []string{"/", `\`, "смешанный"} {
		for _, fromReceipt := range []bool{false, true} {
			for _, change := range []string{"нет", "байты", "путь"} {
				t.Run(style+"/квитанция="+map[bool]string{false: "нет", true: "да"}[fromReceipt]+"/"+change, func(t *testing.T) {
					root, manifest := freshProject(t)
					folder := "plan/awaiting/T01"
					currentKeyframePackage(t, root, folder, "", "keyframes_review", true, true)
					frameName := folder + "/frame.png"
					framePath := filepath.Join(root, filepath.FromSlash(frameName))
					frameDigest := digestOf(framePath)
					storedPath := frameName
					if style == `\` {
						storedPath = strings.ReplaceAll(frameName, "/", `\`)
					} else if style == "смешанный" {
						storedPath = `plan\awaiting/T01\frame.png`
					}
					frame := dynvalue.NewObject()
					for key, value := range map[string]any{"id": "K01", "role": "first", "time_seconds": float64(0), "path": storedPath, "sha256": frameDigest} {
						frame.Set(key, value)
					}
					if change == "путь" {
						frame.Set("path", folder+"/other.png")
					}
					frames := &dynvalue.Array{Items: []any{frame}}
					cardName := "plan/animatic/cards/T01.png"
					currentKeyframeWrite(t, root, cardName, "синтетическая карточка")
					cardDigest := digestOf(filepath.Join(root, filepath.FromSlash(cardName)))
					shot := dynvalue.NewObject()
					shot.Set("id", "T01")
					shot.Set("media", "card")
					shot.Set("path", cardName)
					shot.Set("sha256", cardDigest)
					if !fromReceipt {
						shot.Set("keyframes", frames)
					}
					manifest.Set("shots", &dynvalue.Array{Items: []any{shot}})
					hashes, _ := dynvalue.AsObject(manifest.Value("source_hashes"))
					hashes.Set(storedPath, frameDigest)
					hashes.Set(cardName, cardDigest)
					receipt := `{"registry_sha256":` + dynvalue.Stringify(manifest.Value("scene_registry_sha256")) + `,"cards":{"T01":{"sha256":` + dynvalue.Stringify(cardDigest) + `,"keyframes":` + dynvalue.Stringify(frames) + `}},"unknown":"сохранить"}`
					if err := os.WriteFile(filepath.Join(root, "plan/animatic/cards/manifest.json"), []byte(receipt), 0o600); err != nil {
						t.Fatal(err)
					}
					if change == "байты" {
						if err := os.WriteFile(framePath, []byte("другая опора"), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					manifestName := filepath.Join(root, "plan/animatic/latest/manifest.json")
					if err := os.WriteFile(manifestName, []byte(dynvalue.Stringify(manifest)), 0o600); err != nil {
						t.Fatal(err)
					}
					moved := filepath.Join(t.TempDir(), "Перенесённый проект")
					if err := os.Rename(root, moved); err != nil {
						t.Fatal(err)
					}
					before := pathProjectFiles(t, moved)
					for range 2 {
						saved, _ := dynvalue.AsObject(readJSON(filepath.Join(moved, "plan/animatic/latest/manifest.json")))
						fresh, err := Fresh(moved, saved)
						if err != nil || fresh != (change == "нет") {
							t.Fatalf("fresh=%v, ошибка=%v, изменение=%s", fresh, err, change)
						}
						if after := pathProjectFiles(t, moved); !reflect.DeepEqual(before, after) {
							t.Fatal("чтение изменило файлы проекта")
						}
					}
				})
			}
		}
	}
}

// TestNormalizeFramesOnlyPath закрепляет узкую нормализацию: строки остальных полей,
// нестроковый path и прежние ошибки формы остаются без преобразований.
func TestNormalizeFramesOnlyPath(t *testing.T) {
	for _, path := range []any{`plan\awaiting/T01\frame.png`, float64(7), nil} {
		frame := dynvalue.NewObject()
		for _, key := range []string{"id", "role", "time_seconds", "sha256"} {
			frame.Set(key, `значение\поля`)
		}
		frame.Set("path", path)
		before := dynvalue.Stringify(frame)
		value, err := normalizeFrames(&dynvalue.Array{Items: []any{frame}})
		if err != nil {
			t.Fatal(err)
		}
		items, _ := dynvalue.AsArray(value)
		for _, key := range []string{"id", "role", "time_seconds", "sha256"} {
			if dynvalue.Get(items[0], key) != `значение\поля` {
				t.Fatalf("изменено непричастное поле %s", key)
			}
		}
		want := path
		if _, ok := path.(string); ok {
			want = "plan/awaiting/T01/frame.png"
		}
		if dynvalue.Get(items[0], "path") != want || dynvalue.Stringify(frame) != before {
			t.Fatal("неверный сравнимый путь или изменена исходная запись")
		}
	}
	for _, frames := range []any{dynvalue.NewObject(), &dynvalue.Array{Items: []any{nil}}} {
		if _, err := normalizeFrames(frames); err == nil {
			t.Fatal("повреждённая форма опор не дала прежнюю ошибку")
		}
	}
}
