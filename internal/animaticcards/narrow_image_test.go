package animaticcards

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/toolrt"
)

// TestContainSizeMinimumDimension проверяет минимальную сторону и прежнее округление к чётному.
// При уменьшении узкого референса сохраняется один пиксель, обычные пропорции не меняются.
func TestContainSizeMinimumDimension(t *testing.T) {
	for _, item := range []struct {
		name                      string
		sourceWidth, sourceHeight int
		width, height             int
		wantWidth, wantHeight     int
	}{
		{"горизонтальная полоса", 2048, 8, 100, 62, 100, 1},
		{"вертикальная полоса", 8, 2048, 100, 62, 1, 62},
		{"половина пикселя", 200, 1, 100, 62, 100, 1},
		{"округление вниз к чётному", 200, 5, 100, 62, 100, 2},
		{"округление вверх к чётному", 200, 7, 100, 62, 100, 4},
		{"обычное уменьшение", 640, 480, 100, 62, 83, 62},
		{"тот же размер", 100, 62, 100, 62, 100, 62},
		{"увеличение", 4, 2, 100, 62, 100, 50},
	} {
		t.Run(item.name, func(t *testing.T) {
			width, height := containSize(item.sourceWidth, item.sourceHeight, item.width, item.height)
			if width != item.wantWidth || height != item.wantHeight {
				t.Fatalf("вписывание %d×%d в %d×%d: %d×%d, ожидалось %d×%d", item.sourceWidth, item.sourceHeight,
					item.width, item.height, width, height, item.wantWidth, item.wantHeight)
			}
		})
	}
}

// writeNarrowPNG создаёт одноцветный синтетический PNG, который проходит настоящий путь открытия.
// Тесты не используют медиа проектов, внешние программы и дополнительные кодеки.
func writeNarrowPNG(t *testing.T, width, height int, fill [3]byte) string {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			picture.SetNRGBA(x, y, color.NRGBA{R: fill[0], G: fill[1], B: fill[2], A: 255})
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "полоса.png")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkNarrowPixels проверяет цвет всей вставки и неизменность фона за её границами.
func checkNarrowPixels(t *testing.T, picture rgbImage, inserted image.Rectangle, fill, background [3]byte) {
	t.Helper()
	for y := 0; y < picture.height; y++ {
		for x := 0; x < picture.width; x++ {
			want := background
			if image.Pt(x, y).In(inserted) {
				want = fill
			}
			offset := 3 * (y*picture.width + x)
			got := [3]byte{picture.pix[offset], picture.pix[offset+1], picture.pix[offset+2]}
			if got != want {
				t.Fatalf("пиксель (%d,%d): %v, ожидалось %v", x, y, got, want)
			}
		}
	}
}

// TestPlaceReferenceNarrowPNG проверяет открытие, ресэмплинг и центрирование узкого PNG в миниатюре.
func TestPlaceReferenceNarrowPNG(t *testing.T) {
	fill, background := [3]byte{255, 64, 32}, [3]byte{12, 24, 36}
	for _, item := range []struct {
		name          string
		width, height int
		inserted      image.Rectangle
	}{
		{"горизонтальная полоса", 2048, 8, image.Rect(10, 42, 110, 43)},
		{"вертикальная полоса", 8, 2048, image.Rect(59, 12, 60, 74)},
	} {
		t.Run(item.name, func(t *testing.T) {
			path := writeNarrowPNG(t, item.width, item.height, fill)
			canvas := &card{img: newRGB(120, 90, background), trace: &trace{}}
			if err := canvas.placeReference(filepath.Base(path), 10, 12, 100, 62, filepath.Dir(path)); err != nil {
				t.Fatal(err)
			}
			if len(canvas.trace.Pastes) != 1 {
				t.Fatalf("вставок: %d, ожидалась одна", len(canvas.trace.Pastes))
			}
			got := canvas.trace.Pastes[0]
			if got.Width != item.inserted.Dx() || got.Height != item.inserted.Dy() || got.X != item.inserted.Min.X || got.Y != item.inserted.Min.Y {
				t.Fatalf("вставка %d×%d в (%d,%d), ожидалась %v", got.Width, got.Height, got.X, got.Y, item.inserted)
			}
			checkNarrowPixels(t, canvas.img, item.inserted, fill, background)
		})
	}
}

// TestContainInvalidBox сохраняет отказ невалидной рамки до ограничения вычисляемой стороны.
func TestContainInvalidBox(t *testing.T) {
	source := newRGB(2048, 8, [3]byte{255, 64, 32})
	for _, size := range [][2]int{{0, 62}, {100, 0}, {-1, 62}, {100, -62}} {
		_, err := contain(source, size[0], size[1])
		if !toolrt.Is(err, toolrt.ValueError) || err.Error() != "размеры изображения должны быть больше нуля" {
			t.Errorf("рамка %d×%d: ожидалась ошибка положительного размера, получено %v", size[0], size[1], err)
		}
	}
}

// TestFitCanvasNarrowPNG проверяет тот же предел при вписывании опоры в полный холст карточки.
func TestFitCanvasNarrowPNG(t *testing.T) {
	fill := [3]byte{255, 64, 32}
	for _, item := range []struct {
		name          string
		width, height int
		inserted      image.Rectangle
	}{
		{"горизонтальная полоса", 4096, 1, image.Rect(0, 359, 1280, 360)},
		{"вертикальная полоса", 1, 4096, image.Rect(639, 0, 640, 720)},
	} {
		t.Run(item.name, func(t *testing.T) {
			path := writeNarrowPNG(t, item.width, item.height, fill)
			canvas, err := fitCanvas(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if canvas.width != cardWidth || canvas.height != cardHeight {
				t.Fatalf("холст %d×%d, ожидалось %d×%d", canvas.width, canvas.height, cardWidth, cardHeight)
			}
			checkNarrowPixels(t, canvas, item.inserted, fill, hexColor(background))
		})
	}
}
