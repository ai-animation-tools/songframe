package kling

import (
	"context"
	"fmt"
	"regexp"

	"songframe/internal/mediaapi"
	"songframe/internal/providers/kling/mcp"
)

// Особенности Kling для слоя провайдеров приложения (internal/providers): правила нормализации
// платного запроса и строка страницы «Инструменты». Вход и проверка входа идут общим путём через
// mediaapi.Loginer и AuthStatusReader этого же адаптера.

// ID — id провайдера в реестре и таблице адаптеров.
const ID = mcp.ProviderID

// environmentHint — подсказка строки «Инструменты»: способ поставки и входа через браузер — особенность Kling.
const environmentHint = "Клиент входит в поставку. Войдите кнопкой входа в браузере; без сети состояние входа не определяется."

// watermarkMessage — отказ от устаревшей настройки watermark=true: проект использует оригиналы
// без логотипа, и старые options не должны разрешить новый запрос с водяным знаком.
const watermarkMessage = "Снимите устаревшую настройку watermark=true: оригиналы запрашиваются без логотипа."

// RequestRules — правила запроса Kling: синонимы разрешения и
// пропорций изображений, имена числа результатов, флаги входов, запрет логотипа, команды
// изображения по числу референсов и параметры, которые задаёт начальный кадр видео.
func RequestRules() mediaapi.RequestRules {
	return mediaapi.RequestRules{
		Aliases: map[string][]mediaapi.Alias{
			"image": {
				{Name: "resolution", Names: []string{"resolution", "img_resolution", "imgResolution"}},
				{Name: "aspect_ratio", Names: []string{"aspect_ratio", "aspectRatio"}},
			},
		},
		OutputCount: []string{"image_count", "imageCount"},
		InputFlags: []mediaapi.InputFlag{
			{Flag: "image", Pattern: regexp.MustCompile(`^(?:first_image|image(?:_\d+)?|keyframe_\d+)$`)},
			{Flag: "tailImage", Pattern: regexp.MustCompile(`^tail_image(?:_\d+)?$`)},
			{Flag: "audio", Pattern: regexp.MustCompile(`^audio(?:_\d+)?$`)},
			{Flag: "video", Pattern: regexp.MustCompile(`^video(?:_\d+)?$`)},
		},
		Enforced: []mediaapi.Enforced{{Name: "watermark", Value: false, Rejected: []any{true, "true"}, Message: watermarkMessage}},
		Image: mediaapi.ImageRules{
			Command: func(references int) string {
				if references > 0 {
					return "image_to_image"
				}
				return "text_to_image"
			},
			// image_N относится к N-му переданному референсу независимо от порядка ключей capabilities.
			ReferenceSlot: func(index int) string { return fmt.Sprintf("image_%d", index+1) },
			Series:        &mediaapi.ImageSeries{Names: []string{"story_mode", "storyMode"}, Off: false},
		},
		// Описанию обычного плана нужен только режим по опорам (длительности его моделей);
		// речевой план видит все режимы со звуковым входом.
		DraftVideoCommands: []string{"image_to_video"},
		// Пропорции ролика с начальным кадром задаёт кадр; у части моделей aspect_ratio с кадром
		// не передаётся.
		FrameDefined: &mediaapi.FrameDefined{Slots: regexp.MustCompile(`^first_image$`), Parameters: []string{"aspect_ratio"}},
		Video: &mediaapi.VideoRules{
			DraftModel: previewModel, FinalCommand: finalCommand,
			Command:    "image_to_video",
			FrameSlots: frameSlots,
			Sheet:      &mediaapi.SheetRules{Models: []string{previewModel}, ValidatePNG: validateSheetPNG},
			SpeechSlot: "audio_1",
			// v3_0 по таблице цен дешевле v4_0, но не объявляет промежуточных кадров: план с
			// тремя и больше опорами её отвергнет и получит v4_0.
			Models: []string{"kling-video-v3_0", "kling-video-v4_0"},
			// Единый план без склеек (у v3_0 по умолчанию true; модель, допускающая только true,
			// получает true) и без звука генератора: звук клипа — исходная песня в монтаже.
			Defaults: []mediaapi.ParameterDefault{
				{Name: "prefer_multi_shots", Values: []any{false, true}},
				{Name: "enable_audio", Values: []any{false}},
			},
			// По референсам место по картинке держит только v4_0: v3_0_omni его теряет, а
			// v4_0_flash ограничена 720p. Картинка N в промпте — 图片N, склейки внутри плана
			// у v4_0 не отключаются (prefer_multi_shots только true).
			References: &mediaapi.ReferenceRules{
				Command:   "omni_ref_video",
				Models:    []string{"kling-video-v4_0"},
				ImageSlot: func(index int) string { return fmt.Sprintf("image_%d", index+1) },
				Mention:   func(index int) string { return fmt.Sprintf("图片%d", index+1) },
				Defaults: []mediaapi.ParameterDefault{
					{Name: "prefer_multi_shots", Values: []any{false, true}},
					{Name: "enable_audio", Values: []any{false}},
					{Name: "keepOriginalSound", Values: []any{false}},
				},
			},
			// Правит исходник только v3_0_omni: v4_0 берёт видео образцом и делает новый ролик по
			// мотивам. С видео — до четырёх картинок и образов вместе, исходник 3–10 с, пропорции
			// задаёт исходник (auto), склеек и звука генератора нет.
			Edit: &mediaapi.EditRules{
				Command:         "omni_ref_video",
				Models:          []string{"kling-video-v3_0_omni"},
				VideoSlot:       "video_1",
				VideoMention:    "视频1",
				ImageSlot:       func(index int) string { return fmt.Sprintf("image_%d", index+1) },
				Mention:         func(index int) string { return fmt.Sprintf("图片%d", index+1) },
				MinSeconds:      3,
				MaxSeconds:      10,
				SDROnly:         true,
				MinFPS:          24,
				MaxFPS:          60,
				MaxBytes:        200_000_000,
				MaxInputs:       4,
				SoundParameters: []string{"enable_audio", "keepOriginalSound"},
				Defaults: []mediaapi.ParameterDefault{
					{Name: "aspect_ratio", Values: []any{"auto"}},
					{Name: "prefer_multi_shots", Values: []any{false}},
					{Name: "enable_audio", Values: []any{false}},
					{Name: "keepOriginalSound", Values: []any{false}},
				},
			},
			// Движение переносится на героя из image. Пределы исходного видео и
			// предел для image_direction — из объявления motion_control.
			Motion: &mediaapi.MotionRules{
				Command:   motionCommand,
				Models:    []string{"kling-video-v3_0", "kling-video-v2_6"},
				ImageSlot: "image", VideoSlot: "video",
				DirectionParameter: "motionDirection",
				VideoDirection:     "motion_direction", ImageDirection: "image_direction",
				MinSeconds: 3, MaxSeconds: 30.5, ImageDirectionMaxSeconds: 10,
				MinShortEdge: 340, MaxLongEdge: 3850, SDROnly: true,
				SoundParameters: []string{"keepOriginalSound"},
				Defaults:        []mediaapi.ParameterDefault{{Name: "keepOriginalSound", Values: []any{false}}},
			},
		},
	}
}

// frameSlots — слоты опор видео по порядку плана: начальный кадр first_image, промежуточные
// keyframe_1…n, конечный tail_image; одна опора — только начальный кадр.
func frameSlots(count int) []string {
	slots := []string{"first_image"}
	for index := 1; index < count-1; index++ {
		slots = append(slots, fmt.Sprintf("keyframe_%d", index))
	}
	if count > 1 {
		slots = append(slots, "tail_image")
	}
	return slots
}

// Environment — строка страницы «Инструменты»: клиент входит в поставку (отдельной программы нет),
// поэтому проверка только отмечает его наличие; состояние входа страница узнаёт отдельным
// запросом providerAuth. title — название из реестра провайдеров.
func Environment(id, title string) mediaapi.Environment {
	bundled := true
	return mediaapi.Environment{
		Checks: []mediaapi.EnvironmentCheck{{
			ID: id, Label: title, Hint: environmentHint, ProductionOnly: true, Detail: mediaapi.TextEnvironmentWaiting,
			Status: "pending", Bundled: &bundled, LoginProvider: id,
		}},
		Run: func(_ context.Context, update func(string, mediaapi.EnvironmentUpdate)) {
			ok, detail, elapsed := true, mediaapi.TextBundledClient, 0
			update(id, mediaapi.EnvironmentUpdate{Status: "done", OK: &ok, Detail: &detail, ElapsedMs: &elapsed})
		},
	}
}
