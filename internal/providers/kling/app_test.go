package kling

import (
	"fmt"
	"slices"
	"testing"

	"songframe/internal/toolrt"
)

// Опоры видео по порядку плана: первая — начальный кадр, последняя — конечный, средние —
// промежуточные; одна опора — только начальный кадр.
func TestFrameSlots(t *testing.T) {
	cases := map[int][]string{
		1: {"first_image"},
		2: {"first_image", "tail_image"},
		4: {"first_image", "keyframe_1", "keyframe_2", "tail_image"},
	}
	for count, want := range cases {
		if got := RequestRules().Video.FrameSlots(count); !slices.Equal(got, want) {
			t.Fatalf("%d опор: %v, ожидалось %v", count, got, want)
		}
	}
}

// Режим по референсам: команда и единственная модель режима, слоты и обозначения картинок
// нумеруются с единицы, параметры режима выключают звук и исходный звук.
func TestReferenceRules(t *testing.T) {
	rules := RequestRules().Video.References
	if rules == nil {
		t.Fatal("режима по референсам нет")
	}
	if rules.Command != "omni_ref_video" || !slices.Equal(rules.Models, []string{"kling-video-v4_0"}) {
		t.Fatalf("команда и модели: %s %v", rules.Command, rules.Models)
	}
	for index, want := range map[int][2]string{0: {"image_1", "图片1"}, 8: {"image_9", "图片9"}, 9: {"image_10", "图片10"}} {
		if got := rules.ImageSlot(index); got != want[0] {
			t.Errorf("слот %d: %s, ожидалось %s", index, got, want[0])
		}
		if got := rules.Mention(index); got != want[1] {
			t.Errorf("обозначение %d: %s, ожидалось %s", index, got, want[1])
		}
	}
	names := []string{}
	for _, preference := range rules.Defaults {
		names = append(names, preference.Name)
	}
	if !slices.Equal(names, []string{"prefer_multi_shots", "enable_audio", "keepOriginalSound"}) {
		t.Fatalf("параметры режима: %v", names)
	}
}

// Режим правки: только v3_0_omni (v4_0 берёт видео образцом, а не правит исходник), исходник в
// video_1 с обозначением 视频1, картинки image_N / 图片N, исходник 3–10 с, четыре картинки и образа
// вместе, пропорции auto, без склеек, звука генератора и исходного звука.
func TestEditRules(t *testing.T) {
	rules := RequestRules().Video.Edit
	if rules == nil {
		t.Fatal("режима правки нет")
	}
	if rules.Command != "omni_ref_video" || !slices.Equal(rules.Models, []string{"kling-video-v3_0_omni"}) {
		t.Fatalf("команда и модели: %s %v", rules.Command, rules.Models)
	}
	if rules.VideoSlot != "video_1" || rules.VideoMention != "视频1" || rules.ImageSlot(1) != "image_2" || rules.Mention(3) != "图片4" {
		t.Fatalf("слоты и обозначения: %s %s %s %s", rules.VideoSlot, rules.VideoMention, rules.ImageSlot(1), rules.Mention(3))
	}
	if rules.MinSeconds != 3 || rules.MaxSeconds != 10 || rules.MaxInputs != 4 {
		t.Fatalf("пределы: %v–%v с, %d", rules.MinSeconds, rules.MaxSeconds, rules.MaxInputs)
	}
	values := map[string]any{}
	for _, preference := range rules.Defaults {
		values[preference.Name] = preference.Values
	}
	want := map[string]any{"aspect_ratio": []any{"auto"}, "prefer_multi_shots": []any{false}, "enable_audio": []any{false}, "keepOriginalSound": []any{false}}
	if fmt.Sprint(values) != fmt.Sprint(want) {
		t.Fatalf("параметры режима: %v", values)
	}
}

// Подготовка проверяет те же расширения, что и загрузка, до создания сессии сервиса.
func TestInputUploadFormat(t *testing.T) {
	for _, tc := range []struct{ command, slot, model string }{{"image_to_video", "first_image", "kling-video-v4_0"}, {"omni_ref_video", "image_1", "kling-video-v4_0"}, {"omni_ref_video", "image_1", "kling-video-v3_0_omni"}} {
		for _, ext := range []string{"png", "JPEG", "webp"} {
			spec, input := toolrt.NewDict(), toolrt.NewDict()
			spec.Set("kind", "video")
			spec.Set("model", tc.model)
			params := toolrt.NewDict()
			params.Set("prefer_multi_shots", false)
			params.Set("resolution", "1080p")
			spec.Set("parameters", params)
			spec.Set("command", tc.command)
			input.Set("flag", "input")
			input.Set("slot", tc.slot)
			input.Set("path", "frame."+ext)
			spec.Set("inputs", []any{input})
			if err := new(Adapter).ValidateSpec(spec); (err != nil) != (ext == "webp") {
				t.Errorf("%s %s %s: %v", tc.command, tc.slot, ext, err)
			}
		}
	}
}
