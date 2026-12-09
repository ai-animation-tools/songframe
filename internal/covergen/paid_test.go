package covergen

import (
	"encoding/json"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediaproviders"
)

// TestParametersForModelAspectRatio проверяет источник пропорций обложки и референса: страница
// «Проект» пишет пропорции в generation.image.aspect_ratio, и референс обязан их взять, а не
// молча стать квадратным; обложка остаётся 1:1 при любых настройках.
func TestParametersForModelAspectRatio(t *testing.T) {
	rules := mediaapi.RequestRules{Aliases: map[string][]mediaapi.Alias{
		mediaproviders.Image: {{Name: "aspect_ratio", Names: []string{"aspect_ratio", "aspectRatio"}}},
	}}
	model := mediaapi.Model{ID: "image-model", Command: "image_to_image", Arguments: json.RawMessage(`{}`)}
	cases := []struct {
		name      string
		reference bool
		options   map[string]any
		setting   any
		want      string
	}{
		{name: "референс берёт пропорции проекта", reference: true, setting: "16:9", want: "16:9"},
		{name: "пропорции проекта поверх options", reference: true, options: map[string]any{"aspect_ratio": "4:3"}, setting: "16:9", want: "16:9"},
		{name: "без настройки — options", reference: true, options: map[string]any{"aspect_ratio": "21:9"}, setting: dynvalue.Undefined, want: "21:9"},
		{name: "без пропорций проекта — квадрат", reference: true, setting: dynvalue.Undefined, want: "1:1"},
		{name: "пустые пропорции — квадрат", reference: true, setting: "", want: "1:1"},
		{name: "обложка всегда квадратная", reference: false, options: map[string]any{"aspect_ratio": "16:9"}, setting: "16:9", want: "1:1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var options *dynvalue.Object
			if tc.options != nil {
				options = dynvalue.NewObject()
				for key, value := range tc.options {
					options.Set(key, value)
				}
			}
			parameters, err := parametersForModel(rules, "", model, options, dynvalue.Undefined, tc.setting, textsFor(tc.reference), tc.reference)
			if err != nil {
				t.Fatalf("parametersForModel: %v", err)
			}
			if got := parameters.Value("aspect_ratio"); got != tc.want {
				t.Fatalf("aspect_ratio = %v, want %s", got, tc.want)
			}
		})
	}
}
