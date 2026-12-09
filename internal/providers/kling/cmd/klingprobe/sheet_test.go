package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/toolrt"
)

// writePNG — серая картинка width×height с закрашенным прямоугольником patch (пустой — без него).
func writePNG(t *testing.T, path string, width, height int, patch image.Rectangle) {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			shade := color.RGBA{120, 120, 120, 255}
			if image.Pt(x, y).In(patch) {
				shade = color.RGBA{250, 40, 40, 255}
			}
			picture.SetRGBA(x, y, shade)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, picture); err != nil {
		t.Fatal(err)
	}
}

// TestSheetDiff — лист с картой различий: ряд картинок и ряд карт под ними; правка в известном
// прямоугольнике даёт его же областью изменений, нетронутая копия — «изменений нет», результат
// вдвое большего разрешения сравнивается в масштабе исходника, другие пропорции карту не строят.
func TestSheetDiff(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	writePNG(t, file("source.png"), 320, 160, image.Rectangle{})
	writePNG(t, file("same.png"), 320, 160, image.Rectangle{})
	writePNG(t, file("edit.png"), 640, 320, image.Rect(128, 64, 256, 192)) // доли кадра: 0,2–0,4 по ширине, 0,2–0,6 по высоте
	writePNG(t, file("wide.png"), 480, 160, image.Rectangle{})
	options, err := parseSheet([]string{file("sheet.jpg"), "--diff", file("source.png"), file("same.png"), file("edit.png"), file("wide.png")})
	if err != nil {
		t.Fatal(err)
	}
	picture, lines, err := buildSheet(options)
	if err != nil {
		t.Fatal(err)
	}
	// Высота ряда — наибольшая из картинок (320): исходник увеличен до 640×320, широкая — до 960×320.
	if got, want := picture.Bounds().Size(), image.Pt(3*640+960+3*sheetGap, 2*320+sheetGap); got != want {
		t.Fatalf("размер листа %v, ожидался %v", got, want)
	}
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"1. source.png — 320×160, на листе вырез 320×160",
		"различия same.png с исходником (нижний ряд): изменений выше порога нет, средняя разница 0.0 из 255",
		"различия edit.png с исходником (нижний ряд): изменено 8.0 % площади, область 0.200,0.200,0.200,0.400",
		"средняя разница в остальном 0.0 из 255",
		"различия wide.png с исходником: пропорции другие, карта не строится",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в пояснении нет %q:\n%s", want, text)
		}
	}
	// Карта под правкой: внутри изменённого прямоугольника — светлая, вне его — чёрная.
	left, top := 2*(640+sheetGap), 320+sheetGap
	if inside := picture.RGBAAt(left+192, top+128); inside.R < 200 {
		t.Fatalf("карта внутри правки тёмная: %v", inside)
	}
	if outside := picture.RGBAAt(left+500, top+250); outside.R != 0 {
		t.Fatalf("карта вне правки не чёрная: %v", outside)
	}
}

// TestSheetCrop — один и тот же вырез долями кадра берётся из картинок разного разрешения и
// приводится к высоте большего выреза, но не выше --height.
func TestSheetCrop(t *testing.T) {
	dir := t.TempDir()
	small, large := filepath.Join(dir, "2k.png"), filepath.Join(dir, "4k.png")
	writePNG(t, small, 400, 200, image.Rectangle{})
	writePNG(t, large, 800, 400, image.Rect(400, 200, 800, 400))
	options, err := parseSheet([]string{filepath.Join(dir, "sheet.png"), small, large, "--crop", "0.5,0.5,0.5,0.5"})
	if err != nil {
		t.Fatal(err)
	}
	picture, lines, err := buildSheet(options)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := picture.Bounds().Size(), image.Pt(2*400+sheetGap, 200); got != want {
		t.Fatalf("размер листа %v, ожидался %v", got, want)
	}
	if !strings.Contains(lines[1], "2. 4k.png — 800×400, на листе вырез 400×200") {
		t.Fatalf("пояснение: %v", lines)
	}
	if first, second := picture.RGBAAt(200, 100), picture.RGBAAt(400+sheetGap+200, 100); first.R != 120 || second.R != 250 {
		t.Fatalf("вырезы взяты не из того угла: %v и %v", first, second)
	}
	options.height = 100
	if picture, _, err = buildSheet(options); err != nil || picture.Bounds().Dy() != 100 {
		t.Fatalf("высота с пределом 100: %v, ошибка %v", picture.Bounds().Size(), err)
	}
}

// TestSheetArguments — неверные аргументы sheet отклоняются до чтения картинок.
func TestSheetArguments(t *testing.T) {
	cases := map[string][]string{
		"нет картинок":            {"sheet.jpg"},
		"лист не картинка":        {"sheet.txt", "a.png"},
		"вырез из трёх чисел":     {"sheet.jpg", "a.png", "--crop", "0,0,1"},
		"вырез за кадром":         {"sheet.jpg", "a.png", "--crop", "0.6,0,0.5,1"},
		"вырез нулевой ширины":    {"sheet.jpg", "a.png", "--crop", "0,0,0,1"},
		"вырез без значения":      {"sheet.jpg", "a.png", "--crop"},
		"высота не число":         {"sheet.jpg", "a.png", "--height", "full"},
		"неизвестный флаг":        {"sheet.jpg", "a.png", "--blur"},
		"различия без результата": {"sheet.jpg", "a.png", "--diff"},
	}
	for name, args := range cases {
		if _, err := parseSheet(args); err == nil {
			t.Fatalf("%s: аргументы приняты", name)
		}
	}
	if _, _, err := buildSheet(sheetOptions{crop: full, height: 100, images: []string{filepath.Join(t.TempDir(), "missing.png")}}); err == nil {
		t.Fatal("отсутствующая картинка принята")
	}
}

// TestImageProbe — проба изображения идёт тем же путём, что видео: text_to_image без входов даёт
// конверт без inputs, у image_to_image референсы идут по слотам; перед отправкой у локальных
// входов проверяется тип загрузки и называется размер картинки.
func TestImageProbe(t *testing.T) {
	dir := probeDir(t, map[string]string{
		"text.json":   `{"tool": "text_to_image", "model": "m", "prompt_file": "prompt.txt", "arguments": {"img_resolution": "4k", "imageCount": 1}}`,
		"edit.json":   `{"tool": "image_to_image", "model": "m", "prompt_file": "prompt.txt", "inputs": {"image_1": "source.png", "image_2": "https://example.test/ref.png"}}`,
		"webp.json":   `{"tool": "image_to_image", "model": "m", "prompt_file": "prompt.txt", "inputs": {"image_1": "source.webp"}}`,
		"source.webp": "x",
	})
	writePNG(t, filepath.Join(dir, "source.png"), 640, 360, image.Rectangle{})
	p, err := loadProbe(filepath.Join(dir, "text.json"))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := toolrt.DumpsJSON(p.envelope(nil), toolrt.DumpOptions{Compact: true})
	want := `{"model":"m","arguments":[{"name":"prompt","value":"Edit 视频1."},{"name":"imageCount","value":"1"},{"name":"img_resolution","value":"4k"}],"rationale":""}`
	if text != want {
		t.Fatalf("конверт\n%s\nожидалось\n%s", text, want)
	}
	if p, err = loadProbe(filepath.Join(dir, "edit.json")); err != nil {
		t.Fatal(err)
	}
	notes, err := inputNotes(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(notes, "\n"); !strings.HasPrefix(got, "image_1: source.png — 640×360, ") || !strings.HasSuffix(got, " КБ\nimage_2: адрес, не проверяется") {
		t.Fatalf("входы:\n%s", got)
	}
	if p, err = loadProbe(filepath.Join(dir, "webp.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := inputNotes(p); err == nil {
		t.Fatal("вход WebP принят к загрузке")
	}
}

// TestGenerationSeconds — время генерации считается по меткам задания в обоих написаниях ключей;
// без меток его нет.
func TestGenerationSeconds(t *testing.T) {
	for _, text := range []string{`{"createTime": 1795801985804, "finishTime": 1795802059833}`, `{"create_time": 1795801985804, "finish_time": 1795802059833}`} {
		value, _ := toolrt.LoadsJSON(text)
		if seconds, ok := generationSeconds(value.(*toolrt.Dict)); !ok || seconds < 74 || seconds > 74.1 {
			t.Fatalf("%s: %v с, найдено %v", text, seconds, ok)
		}
	}
	value, _ := toolrt.LoadsJSON(`{"status": "COMPLETED"}`)
	if _, ok := generationSeconds(value.(*toolrt.Dict)); ok {
		t.Fatal("время найдено без меток")
	}
}
