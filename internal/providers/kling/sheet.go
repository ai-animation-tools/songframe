package kling

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"

	"songframe/internal/mediaapi"
	"songframe/internal/toolrt"
)

// Инструкция Kling 4.5 Preview версии 1.0.2, сверена 31.12.2026.
// Размер отдельной панели — рекомендация, готовый лист не требует разметки.
const sheetWorkflow = "kling-45-preview-multi-image-ref-video-m-kling"

func validateSheetPNG(data []byte, aspectRatio string) error {
	if len(data) > 30*1024*1024 {
		return errors.New("Лист больше 30 МБ. Уменьшите размер файла и выберите PNG заново.")
	}
	invalid := errors.New("Не удалось прочитать лист. Сохраните его как статический PNG и выберите заново.")
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return invalid
	}
	w, h := config.Width, config.Height
	if min(w, h) < 300 || max(w, h) > 4096 {
		return fmt.Errorf("Размер листа %d×%d. Сохраните лист с каждой стороной от 300 до 4096 пикселей.", w, h)
	}
	if ratio := float64(w) / float64(h); ratio < 0.4 || ratio > 2.5 {
		return errors.New("Измените пропорции листа. Для первого кадра подходит отношение ширины к высоте от 2:5 до 5:2.")
	}
	if ratio, ok := mediaapi.ParseFrameRatio(aspectRatio); ok && !ratio.Matches(w, h) {
		return fmt.Errorf("Размер листа %d×%d не совпадает с форматом видео. Подготовьте лист в пропорциях %s.", w, h, aspectRatio)
	}
	// Декодер Go читает только первый кадр APNG. Проверяем блоки PNG, включая
	// прозрачность через палитру и альфа-канал даже у полностью непрозрачных пикселей.
	for chunks := data[8:]; len(chunks) >= 12; {
		size := int(binary.BigEndian.Uint32(chunks))
		if size < 0 || size > len(chunks)-12 {
			return invalid
		}
		name := string(chunks[4:8])
		if name == "acTL" {
			return errors.New("Лист содержит анимацию. Экспортируйте один кадр в статический PNG.")
		}
		if name == "tRNS" || (name == "IHDR" && size == 13 && chunks[17]&4 != 0) {
			return errors.New("В листе есть альфа-канал или прозрачность. Добавьте непрозрачный фон и сохраните PNG в RGB без альфа-канала.")
		}
		if name == "IEND" {
			break
		}
		chunks = chunks[size+12:]
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return invalid
	}
	return nil
}

// Схему проверяем для команды текущего подключения, до загрузки файла.
func sheetWorkflowSupported(tools []any, command string) bool {
	for _, raw := range tools {
		tool, _ := raw.(*toolrt.Dict)
		if tool.Value("name") == command {
			schema, _ := tool.Value("inputSchema").(*toolrt.Dict)
			properties, _ := schema.Value("properties").(*toolrt.Dict)
			return properties.Has("workflowSource")
		}
	}
	return false
}
