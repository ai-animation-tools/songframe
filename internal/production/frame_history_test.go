package production_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/mediatest"
	"songframe/internal/production"
)

// TestFrameHistoryWriteFailure оставляет доступ на запись в frames, но запрещает
// создать временный файл рядом с workflow.json. Оба действия можно повторить.
func TestFrameHistoryWriteFailure(t *testing.T) {
	for _, restore := range []bool{true, false} {
		t.Run(map[bool]string{true: "возврат", false: "свой файл"}[restore], func(t *testing.T) {
			project := t.TempDir()
			copyTree(t, filepath.Join("..", "..", "testdata", "golden", "checks-base", "project"), project)
			dir := filepath.Join(project, "plan/batches/M03-attempt-01")
			e := &env{t: t, project: project, pkg: dir, prod: production.New(production.Options{})}
			outside := t.TempDir()
			png := filepath.Join(outside, "кадр.png")
			for i := range 6 {
				if err := os.WriteFile(png, append(bytes.Clone(mediatest.BuiltinPNG), byte(i)), 0600); err != nil {
					t.Fatal(err)
				}
				e.tool("shot_workflow", "approve", "--dir", dir, "K01", png)
			}
			frame := e.view().Keyframes[0]
			if !frame.Approved || len(frame.Variants) != 5 {
				t.Fatal("не подготовлена утверждённая опора с полной историей")
			}
			oldest := frame.Variants[len(frame.Variants)-1]
			source := filepath.Join(outside, "замена.jpg")
			var photo bytes.Buffer
			if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, photo.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			change := func() error {
				if restore {
					return e.prod.RestoreFrame(project, dir, "K01", oldest.Name)
				}
				return e.prod.ReplaceFrame(project, dir, "K01", source)
			}
			expected := photo.Bytes()
			if restore {
				var err error
				expected, err = os.ReadFile(oldest.ImagePath)
				if err != nil {
					t.Fatal(err)
				}
			}
			before := bundleProjectTree(t, dir)
			originals := bundleProjectTree(t, outside)
			if err := os.Chmod(dir, 0555); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(dir, 0755)
			if probe, err := os.CreateTemp(dir, "probe"); err == nil {
				probe.Close()
				t.Skip("нет ограничения записи для этого пользователя")
			} else if !os.IsPermission(err) {
				t.Fatal(err)
			}
			if err := change(); err == nil || !strings.Contains(err.Error(), "workflow.json") {
				t.Fatalf("ожидался отказ записи состояния: %v", err)
			}
			if !maps.Equal(before, bundleProjectTree(t, dir)) || !reflect.DeepEqual(frame, e.view().Keyframes[0]) {
				t.Fatal("после ошибки изменились опора, история или запись попытки")
			}
			if err := os.Chmod(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := change(); err != nil {
				t.Fatalf("повтор: %v", err)
			}
			after := e.view().Keyframes[0]
			if after.Approved || after.ImagePath == nil || after.Version == frame.Version || len(after.Variants) != 5 || !maps.Equal(originals, bundleProjectTree(t, outside)) {
				t.Fatal("неверный кандидат, история или исходный файл после повтора")
			}
			if got, err := os.ReadFile(*after.ImagePath); err != nil || !bytes.Equal(got, expected) {
				t.Fatalf("после повтора выбран другой файл: %v", err)
			}
		})
	}
}
