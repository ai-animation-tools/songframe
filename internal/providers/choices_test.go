package providers

import (
	"encoding/json"
	"testing"

	"songframe/internal/providers/kling"
)

// TestChoicesSkipsProjectAndAppParameters — у изображения выбираемы только перечисления сверх
// разрешения, пропорций, числа результатов, серии и обязательных значений; значения и умолчание —
// JSON-значения запроса.
func TestChoicesSkipsProjectAndAppParameters(t *testing.T) {
	rules := kling.RequestRules()
	arguments := json.RawMessage(`{
		"prompt": {"required": true},
		"img_resolution": {"default": "2k", "allowed": ["1k", "2k"]},
		"quality": {"default": "medium", "allowed": ["medium", "high"]},
		"aspect_ratio": {"allowed": ["1:1", "16:9"]},
		"imageCount": {"default": "1", "allowed": ["1", "2"]},
		"story_mode": {"default": "false", "allowed": ["true", "false"]},
		"watermark": {"allowed": ["true", "false"]},
		"steps": {"allowed": ["10", "20"]},
		"elements": {"max_items": 10},
		"seed": {"allowed": []}
	}`)
	got, _ := json.Marshal(Choices(rules, "image", arguments))
	want := `[{"name":"quality","values":["medium","high"],"default":"medium"},{"name":"steps","values":[10,20]}]`
	if string(got) != want {
		t.Fatalf("выбираемые параметры изображения %s, ожидались %s", got, want)
	}
}

// TestChoicesVideoSkipsDuration — у видео длительность задаёт план, серия изображений к нему не
// относится.
func TestChoicesVideoSkipsDuration(t *testing.T) {
	arguments := json.RawMessage(`{"duration": {"allowed": ["5", "10"]}, "story_mode": {"allowed": ["true", "false"]}, "enable_audio": {"default": "true", "allowed": ["true", "false"]}}`)
	got, _ := json.Marshal(Choices(kling.RequestRules(), "video", arguments))
	want := `[{"name":"story_mode","values":[true,false]},{"name":"enable_audio","values":[true,false],"default":true}]`
	if string(got) != want {
		t.Fatalf("выбираемые параметры видео %s, ожидались %s", got, want)
	}
}

// TestChoicesBrokenArguments — повреждённое объявление: выбирать нечего, пустой список.
func TestChoicesBrokenArguments(t *testing.T) {
	if got := Choices(kling.RequestRules(), "image", json.RawMessage(`[]`)); got == nil || len(got) != 0 {
		t.Fatalf("повреждённое объявление: %v", got)
	}
}
