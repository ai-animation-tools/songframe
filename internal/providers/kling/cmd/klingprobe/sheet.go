package main

import (
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // исходники проб бывают в WebP
)

// Параметры листа сравнения. Карта различий считается по клеткам, а не по точкам: генератор
// перерисовывает кадр целиком, и одиночная точка шума не должна растягивать область правки на
// весь кадр.
const (
	sheetHeightDefault = 1080 // предел высоты ряда, если --height не задан
	sheetGap           = 12   // белый просвет между картинками и рядами
	sheetQuality       = 92   // качество JPEG листа
	diffCell           = 16   // сторона клетки карты различий в точках листа
	diffThreshold      = 24   // средняя разница клетки (из 255), с которой клетка считается изменённой
	diffGain           = 4    // усиление разницы на карте: слабые отличия иначе не видны
	aspectTolerance    = 0.02 // допустимое расхождение пропорций при сравнении с исходником
)

// region — вырез долями кадра: левый верхний угол, ширина и высота от 0 до 1. Доли, а не точки,
// чтобы один и тот же вырез брался из картинок разного разрешения.
type region struct{ x, y, w, h float64 }

// full — вырез «весь кадр».
var full = region{0, 0, 1, 1}

// sheetOptions — разобранные аргументы команды sheet.
type sheetOptions struct {
	output string
	crop   region
	height int
	diff   bool
	images []string
}

// parseSheet разбирает аргументы sheet: первым — файл листа, дальше картинки и флаги в любом порядке.
func parseSheet(args []string) (sheetOptions, error) {
	options := sheetOptions{crop: full, height: sheetHeightDefault}
	var positional []string
	for index := 0; index < len(args); index++ {
		switch arg := args[index]; arg {
		case "--diff":
			options.diff = true
		case "--crop", "--height":
			index++
			if index >= len(args) {
				return options, fmt.Errorf("у %s нет значения", arg)
			}
			if arg == "--height" {
				height, err := strconv.Atoi(args[index])
				if err != nil || height < diffCell {
					return options, fmt.Errorf("--height — целое число точек не меньше %d", diffCell)
				}
				options.height = height
				continue
			}
			crop, err := parseRegion(args[index])
			if err != nil {
				return options, err
			}
			options.crop = crop
		default:
			if strings.HasPrefix(arg, "--") {
				return options, fmt.Errorf("неизвестный флаг %s", arg)
			}
			positional = append(positional, arg)
		}
	}
	if len(positional) < 2 {
		return options, errors.New("нужны файл листа и хотя бы одна картинка")
	}
	options.output, options.images = positional[0], positional[1:]
	switch strings.ToLower(filepath.Ext(options.output)) {
	case ".jpg", ".jpeg", ".png":
	default:
		return options, errors.New("лист — файл .jpg или .png")
	}
	if options.diff && len(options.images) < 2 {
		return options, errors.New("для --diff нужны исходник и хотя бы один результат")
	}
	return options, nil
}

// parseRegion — вырез из записи «x,y,ширина,высота» долями кадра.
func parseRegion(text string) (region, error) {
	parts := strings.Split(text, ",")
	failure := fmt.Errorf("--crop — четыре доли кадра «x,y,ширина,высота» от 0 до 1, получено %q", text)
	if len(parts) != 4 {
		return region{}, failure
	}
	var values [4]float64
	for index, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || value < 0 || value > 1 {
			return region{}, failure
		}
		values[index] = value
	}
	result := region{values[0], values[1], values[2], values[3]}
	if result.w <= 0 || result.h <= 0 || result.x+result.w > 1.0001 || result.y+result.h > 1.0001 {
		return region{}, failure
	}
	return result, nil
}

// rect — вырез в точках картинки с границами bounds, не меньше одной точки по стороне.
func (r region) rect(bounds image.Rectangle) image.Rectangle {
	width, height := float64(bounds.Dx()), float64(bounds.Dy())
	left := bounds.Min.X + int(r.x*width+0.5)
	top := bounds.Min.Y + int(r.y*height+0.5)
	right := min(bounds.Max.X, max(left+1, bounds.Min.X+int((r.x+r.w)*width+0.5)))
	bottom := min(bounds.Max.Y, max(top+1, bounds.Min.Y+int((r.y+r.h)*height+0.5)))
	return image.Rect(min(left, right-1), min(top, bottom-1), right, bottom)
}

// decodeImage читает PNG, JPEG или WebP целиком.
func decodeImage(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	picture, _, err := image.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return picture, nil
}

// imageSize — размер картинки в точках без чтения содержимого; ok=false, если файл не картинка.
func imageSize(path string) (width, height int, ok bool) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer file.Close()
	config, _, err := image.DecodeConfig(file)
	if err != nil {
		return 0, 0, false
	}
	return config.Width, config.Height, true
}

// fileNote — размер файла для вывода: у картинки «ширина×высота, объём», у прочего — только
// объём (мегабайты, до мегабайта — килобайты). Так по результату сразу видно, что на деле дало заявленное разрешение.
func fileNote(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "файл не прочитан"
	}
	size := fmt.Sprintf("%.1f МБ", float64(info.Size())/(1<<20))
	if info.Size() < 1<<20 {
		size = fmt.Sprintf("%d КБ", (info.Size()+1023)/1024)
	}
	if width, height, ok := imageSize(path); ok {
		return fmt.Sprintf("%d×%d, %s", width, height, size)
	}
	return size
}

// buildSheet собирает лист: ряд картинок одной высоты, каждая — вырез options.crop из своего
// файла; высота ряда — наибольшая высота выреза, но не больше options.height (меньшие картинки
// увеличиваются, чтобы один и тот же участок сравнивался в одном масштабе). С options.diff под
// каждой картинкой, кроме первой, — карта её различий с первой (исходником). Возвращает лист и
// строки пояснения: порядок картинок и итог каждого сравнения.
func buildSheet(options sheetOptions) (*image.RGBA, []string, error) {
	height := 0
	for _, path := range options.images {
		width, tall, ok := imageSize(path)
		if !ok {
			return nil, nil, fmt.Errorf("%s: не картинка PNG, JPEG или WebP", filepath.Base(path))
		}
		height = max(height, options.crop.rect(image.Rect(0, 0, width, tall)).Dy())
	}
	height = min(height, options.height)
	tiles := make([]*image.RGBA, len(options.images))
	lines := make([]string, 0, 2*len(options.images))
	total := 0
	for index, path := range options.images {
		picture, err := decodeImage(path)
		if err != nil {
			return nil, nil, err
		}
		source := options.crop.rect(picture.Bounds())
		width := max(1, int(float64(source.Dx())*float64(height)/float64(source.Dy())+0.5))
		tile := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(tile, tile.Bounds(), image.White, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(tile, tile.Bounds(), picture, source, draw.Over, nil)
		tiles[index] = tile
		total += width
		lines = append(lines, fmt.Sprintf("%d. %s — %d×%d, на листе вырез %d×%d",
			index+1, filepath.Base(path), picture.Bounds().Dx(), picture.Bounds().Dy(), source.Dx(), source.Dy()))
	}
	rows := 1
	if options.diff {
		rows = 2
	}
	sheet := image.NewRGBA(image.Rect(0, 0, total+sheetGap*(len(tiles)-1), rows*height+sheetGap*(rows-1)))
	draw.Draw(sheet, sheet.Bounds(), image.White, image.Point{}, draw.Src)
	left := 0
	for index, tile := range tiles {
		place := tile.Bounds().Add(image.Pt(left, 0))
		draw.Draw(sheet, place, tile, image.Point{}, draw.Src)
		if options.diff && index > 0 {
			name := filepath.Base(options.images[index])
			if !sameAspect(tiles[0], tile) {
				lines = append(lines, fmt.Sprintf("различия %s с исходником: пропорции другие, карта не строится", name))
			} else {
				heat, note := diffMap(tiles[0], tile)
				draw.Draw(sheet, place.Add(image.Pt(0, height+sheetGap)), heat, image.Point{}, draw.Src)
				lines = append(lines, fmt.Sprintf("различия %s с исходником (нижний ряд): %s", name, note))
			}
		}
		left += tile.Bounds().Dx() + sheetGap
	}
	return sheet, lines, nil
}

// sameAspect — совпадают ли пропорции картинок одной высоты с допуском aspectTolerance.
func sameAspect(first, second *image.RGBA) bool {
	a, b := float64(first.Bounds().Dx()), float64(second.Bounds().Dx())
	return a > 0 && (a-b)/a < aspectTolerance && (b-a)/a < aspectTolerance
}

// diffMap — карта различий результата с исходником и её итог словами. Результат приводится к
// размеру исходника; разница точки — наибольшая по трём каналам. Клетка diffCell×diffCell со
// средней разницей выше diffThreshold считается изменённой: итог называет долю таких клеток, их
// общий прямоугольник долями сравниваемой области (годится в --crop следующего листа) и среднюю
// разницу в остальных клетках — насколько нетронутым осталось то, что править не просили.
func diffMap(source, result *image.RGBA) (*image.Gray, string) {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if result.Bounds() != bounds {
		fitted := image.NewRGBA(bounds)
		draw.BiLinear.Scale(fitted, bounds, result, result.Bounds(), draw.Src, nil)
		result = fitted
	}
	heat := image.NewGray(bounds)
	columns, rows := (width+diffCell-1)/diffCell, (height+diffCell-1)/diffCell
	sums := make([]int, columns*rows)
	counts := make([]int, columns*rows)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := y*source.Stride + x*4
			delta := 0
			for channel := 0; channel < 3; channel++ {
				one, two := int(source.Pix[offset+channel]), int(result.Pix[offset+channel])
				delta = max(delta, one-two, two-one)
			}
			heat.Pix[y*heat.Stride+x] = uint8(min(255, delta*diffGain))
			cell := (y/diffCell)*columns + x/diffCell
			sums[cell] += delta
			counts[cell]++
		}
	}
	changed, restSum, restCount := 0, 0, 0
	minColumn, minRow, maxColumn, maxRow := columns, rows, -1, -1
	for cell, sum := range sums {
		if sum <= diffThreshold*counts[cell] {
			restSum += sum
			restCount += counts[cell]
			continue
		}
		changed++
		column, row := cell%columns, cell/columns
		minColumn, maxColumn = min(minColumn, column), max(maxColumn, column)
		minRow, maxRow = min(minRow, row), max(maxRow, row)
	}
	rest := 0.0
	if restCount > 0 {
		rest = float64(restSum) / float64(restCount)
	}
	if changed == 0 {
		return heat, fmt.Sprintf("изменений выше порога нет, средняя разница %.1f из 255", rest)
	}
	x0, y0 := float64(minColumn*diffCell)/float64(width), float64(minRow*diffCell)/float64(height)
	x1 := min(1, float64((maxColumn+1)*diffCell)/float64(width))
	y1 := min(1, float64((maxRow+1)*diffCell)/float64(height))
	return heat, fmt.Sprintf("изменено %.1f %% площади, область %.3f,%.3f,%.3f,%.3f (доли сравниваемой области: x, y, ширина, высота), средняя разница в остальном %.1f из 255",
		100*float64(changed)/float64(len(sums)), x0, y0, x1-x0, y1-y0, rest)
}

// sheet — команда sheet: собирает лист, пишет его в JPEG или PNG по расширению и печатает пояснение.
// Сети и входа в сервис не требует.
func sheet(args []string) error {
	options, err := parseSheet(args)
	if err != nil {
		return err
	}
	picture, lines, err := buildSheet(options)
	if err != nil {
		return err
	}
	file, err := os.Create(options.output)
	if err != nil {
		return err
	}
	if strings.EqualFold(filepath.Ext(options.output), ".png") {
		err = png.Encode(file, picture)
	} else {
		err = jpeg.Encode(file, picture, &jpeg.Options{Quality: sheetQuality})
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s (%s), слева направо:\n", options.output, fileNote(options.output))
	for _, line := range lines {
		fmt.Println(line)
	}
	return nil
}
