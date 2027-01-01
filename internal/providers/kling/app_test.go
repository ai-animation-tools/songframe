package kling

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"songframe/internal/golden"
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
	if !rules.SDROnly || rules.MinFPS != 24 || rules.MaxFPS != 60 || rules.MaxBytes != 200_000_000 {
		t.Fatalf("пределы внешнего видео: SDR=%t, %v–%v кадр/с, %d байт", rules.SDROnly, rules.MinFPS, rules.MaxFPS, rules.MaxBytes)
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

// Каталог и отправка Motion Control работают через обычный сеанс MCP.
func TestMotionControlSession(t *testing.T) {
	script := golden.ParseValue(t, `{
		"tools":{"return":[{"name":"motion_control"}]},
		"call":{
			"who_am_i":{"return":{"availableModels":{"motion_control":{
				"defaultModel":"kling-video-v3_0",
				"models":[{"model":"kling-video-v3_0","arguments":[
					{"name":"prompt","required":true},
					{"name":"motionDirection","required":true,"allowedValues":["image_direction","motion_direction"]},
					{"name":"resolution","allowedValues":["720p","1080p"]},
					{"name":"keepOriginalSound","default":"true","allowedValues":["true","false"]}
				],"inputs":[{"name":"image","required":true},{"name":"video","required":false}]}]
			}}}},
			"motion_control":{"return":{"generationId":"motion-1","creditsConsumed":12}}
		},
		"upload":{
			"hero.png":{"return":"https://example.invalid/hero.png"},
			"reference.mp4":{"return":"https://example.invalid/reference.mp4"}
		}
	}`).(*toolrt.Dict)
	var log []any
	adapter := &Adapter{newSession: func(time.Duration, any) session {
		return &fakeSession{script: script, log: &log}
	}}
	report, err := adapter.Capabilities(t.Context(), "video", 0)
	if err != nil {
		t.Fatal(err)
	}
	reports := report.Value("reports").([]any)
	if len(reports) != 1 || field(reports[0], "command") != motionCommand {
		t.Fatalf("каталог: %s", dumps(t, report))
	}
	model := field(field(reports[0], "models"), "kling-video-v3_0")
	directions := field(field(field(model, "arguments"), "motionDirection"), "allowed").([]any)
	slots := field(model, "slots").(*toolrt.Dict)
	rules := RequestRules().Video.Motion
	if rules == nil || rules.Command != motionCommand ||
		!slices.Equal(directions, []any{rules.ImageDirection, rules.VideoDirection}) ||
		!slices.Equal(slots.Keys(), []string{rules.ImageSlot, rules.VideoSlot}) {
		t.Fatalf("объявление команды не соответствует правилам: %s", dumps(t, model))
	}

	files := map[string]string{"prompt.txt": "Keep the red coat.", "hero.png": "изображение", "reference.mp4": "видео"}
	directory := t.TempDir()
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request := golden.ParseValue(t, `{"kind":"video","command":"motion_control","model":"kling-video-v3_0",
		"parameters":{"motionDirection":"image_direction","keepOriginalSound":false,"resolution":"1080p"},
		"prompt":{"path":"prompt.txt"},
		"inputs":[{"flag":"input","slot":"image","path":"hero.png"},{"flag":"input","slot":"video","path":"reference.mp4"}]
	}`).(*toolrt.Dict)
	result, err := adapter.Submit(t.Context(), directory, request, toolrt.NewDict(), 0)
	if err != nil || result.Value("generation_id") != "motion-1" {
		t.Fatalf("отправка: %v, %v", result, err)
	}
	want := golden.ParseValue(t, `{
		"model":"kling-video-v3_0",
		"arguments":[
			{"name":"prompt","value":"Keep the red coat."},
			{"name":"keepOriginalSound","value":"false"},
			{"name":"motionDirection","value":"image_direction"},
			{"name":"resolution","value":"1080p"}
		],
		"rationale":"",
		"inputs":[
			{"name":"image","inputType":"URL","url":"https://example.invalid/hero.png"},
			{"name":"video","inputType":"URL","url":"https://example.invalid/reference.mp4"}
		]
	}`)
	got := log[len(log)-1].([]any)
	if got[0] != "call" || got[1] != motionCommand || dumps(t, got[2]) != dumps(t, want) {
		t.Errorf("запрос Kling: %s", dumps(t, got))
	}
	if warnings, err := SnapshotWarnings(request); err != nil || len(warnings) != 0 {
		t.Errorf("Motion Control не требует авто-раскадровки: %v, %v", warnings, err)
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
