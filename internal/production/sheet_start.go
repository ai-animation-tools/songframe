package production

import (
	"context"
	"strconv"
	"time"

	"songframe/internal/mediacmd"
	"songframe/internal/projectfile"
	"songframe/internal/requestsnapshot"
)

// sheetStart проверяет только снимок запроса этой попытки. В том числе у
// перевода черновика первый вход — отправленный PNG, а не текущий лист пакета.
// Ошибка необязательного анализа не мешает ручной приёмке.
func sheetStart(ctx context.Context, project string, request *Request) int {
	if request.Sheet == nil || len(request.Inputs) == 0 {
		return 0
	}
	png := request.Inputs[0].ImagePath
	version, err := requestsnapshot.FileSHA(png)
	if err != nil || version != request.Sheet.Version {
		return 0
	}
	fps, err := projectfile.FrameRate(project)
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sheet := grayFrames(ctx, png, 1, "")
	if len(sheet) != graySize {
		return 0
	}
	// Тот же fps перед trim, что при сборке участка. Учитывает временные
	// метки и дубли кадров без округления секунд на стороне интерфейса.
	frames := grayFrames(ctx, request.Downloads[0], 2*fps, "fps="+strconv.Itoa(fps)+",")
	return firstSceneFrame(sheet, frames)
}

const graySize = 160 * 90

// grayFrames ограничивает объём декодирования началом ролика. Сравнение
// уменьшенных кадров по яркости сглаживает шум сжатия и мелкую маркировку.
func grayFrames(ctx context.Context, path string, count int, filter string) []byte {
	result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), "-v", "error", "-threads", "2", "-i", path, "-vf", filter+"scale=160:90:flags=area", "-frames:v", strconv.Itoa(count), "-pix_fmt", "gray", "-f", "rawvideo", "-")
	if err != nil || result.Code != 0 || len(result.Stdout)%graySize != 0 {
		return nil
	}
	return result.Stdout
}

// firstSceneFrame предлагает границу только после узнаваемого листа.
// При расширении панели сходство с листом теряется задолго до ухода краёв.
// Поэтому ждём смены изображения с последующей стабилизацией. Если первая
// устойчивая сцена неоднозначна, не ищем другую склейку внутри действия.
func firstSceneFrame(sheet, frames []byte) int {
	frame := func(i int) []byte { return frames[i*graySize : (i+1)*graySize] }
	n := len(frames) / graySize
	if n == 0 || grayDifference(sheet, frame(0)) > 6 {
		return 0
	}
	for i := 1; i+3 < n; i++ {
		current := frame(i)
		if grayDifference(current, sheet) <= 30 {
			continue
		}
		if grayDifference(current, frame(i+1)) < 3 && grayDifference(current, frame(i+2)) < 3 && grayDifference(current, frame(i+3)) < 3 {
			if grayDifference(current, frame(i-1)) > 8 {
				return i
			}
			return 0
		}
	}
	return 0
}

// grayDifference — средняя абсолютная разница яркости на шкале 0…255.
func grayDifference(a, b []byte) float64 {
	sum := 0
	for i, v := range a {
		sum += max(int(v)-int(b[i]), int(b[i])-int(v))
	}
	return float64(sum) / graySize
}
