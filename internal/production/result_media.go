package production

import (
	"context"
	"path/filepath"
	"strconv"

	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// ResultMedia — параметры показанного оригинала попытки по ffprobe. Окно приёмки сверяет их с
// окном и кадром плана: «целиком» без перекодирования принимается только ролик 1920×1080 в
// частоте проекта с длиной окна, а видео, сделанное вне приложения (своё видео, ручная
// генерация), обычно другое и сразу получает участок. Нули — величину ffprobe не сообщил.
type ResultMedia struct {
	// Seconds — длительность видеопотока, с.
	Seconds float64 `json:"seconds"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	// FrameRate — r_frame_rate видеопотока как есть («30/1», «30000/1001»).
	FrameRate string `json:"frameRate"`
	// SheetStart — предложенное начало сцены в кадрах проекта, если найдено вступление с листом.
	SheetStart int `json:"sheetStart,omitempty"`
}

// ResultMediaFor читает параметры первого оригинала попытки packageDir. nil без ошибки — у
// попытки нет скачанного оригинала. Ошибка ffprobe (нет компонента, повреждённый файл)
// возвращается: окно приёмки тогда остаётся при оценке по запрошенной длительности.
func ResultMediaFor(ctx context.Context, project, packageDir string) (*ResultMedia, error) {
	view, err := ReadPackage(project, packageDir)
	if err != nil || view == nil || view.Request == nil || len(view.Request.Downloads) == 0 {
		return nil, err
	}
	media, err := probeResultMedia(ctx, view.Request.Downloads[0])
	if media != nil {
		media.SheetStart = sheetStart(ctx, project, view.Request)
	}
	return media, err
}

// KitMediaFor читает параметры оригинала принятого комплекта плана (assets/shots/Mxx/original.mp4) —
// того, из которого «Изменить участок» режет новый участок. По его длине окно показывает сводку
// оригинала, номера кадров границ, ставит участок к краю и не даёт принять конец за оригиналом.
// nil без ошибки — у комплекта нет оригинала или ID плана не похож на план; ошибка ffprobe
// возвращается: окно тогда остаётся без длины оригинала, а сборка всё равно проверит участок.
func KitMediaFor(ctx context.Context, project, shot string) (*ResultMedia, error) {
	if !acceptedShotID.MatchString(shot) {
		return nil, nil
	}
	original := filepath.Join(project, "assets", "shots", shot, "original.mp4")
	if !fileExists(original) {
		return nil, nil
	}
	return probeResultMedia(ctx, original)
}

// probeResultMedia — параметры первого видеопотока файла path по ffprobe; nil — видеопотока нет.
func probeResultMedia(ctx context.Context, path string) (*ResultMedia, error) {
	probed, err := mediacmd.AnimaticProbe(ctx, path)
	if err != nil || probed == nil {
		return nil, err
	}
	streams, _ := probed.Value("streams").([]any)
	for _, raw := range streams {
		stream, _ := raw.(*toolrt.Dict)
		if stream == nil || !toolrt.Equal(stream.Value("codec_type"), "video") {
			continue
		}
		number := func(key string) float64 {
			value, ok := stream.Get(key)
			if !ok {
				return 0
			}
			parsed, _ := strconv.ParseFloat(toolrt.Str(value), 64)
			return parsed
		}
		rate, _ := stream.Get("r_frame_rate")
		media := &ResultMedia{Seconds: number("duration"), Width: int(number("width")), Height: int(number("height"))}
		if rate != nil {
			media.FrameRate = toolrt.Str(rate)
		}
		return media, nil
	}
	return nil, nil
}
