package continuitybrief

import (
	"encoding/json"
	"strings"
	"testing"

	"songframe/internal/cast"
	"songframe/internal/castregistry"
	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
	"songframe/internal/toolrt"
)

// TestChecklistBriefContract сверяет обе врезки на поддержанных форматах и ошибках.
// Ожидаемые вопросы заданы явно; форматтер не используется как источник ожидания.
func TestChecklistBriefContract(t *testing.T) {
	cases := []struct {
		template, value, want string
		invalid               bool
	}{
		{template: "Видно {value} под знаком {{А}}?", value: "свет", want: "Видно свет под знаком {А}?"},
		{template: "{value!r} / {value:>6} / {value}", value: "свет", want: "'свет' /   свет / свет"},
		{template: "{value} / {value}", value: "$& $$ $` $' {А}", want: "$& $$ $` $' {А} / $& $$ $` $' {А}"},
		{template: "{{Знак}}", value: "свет", want: "{Знак}"},
		{template: "Видно {value} под знаком {А}?", value: "свет", invalid: true},
		{template: "{value!q}", value: "свет", invalid: true},
		{template: "{", value: "свет", invalid: true},
	}
	for _, item := range cases {
		t.Run(item.template, func(t *testing.T) {
			castBytes, err := json.Marshal(map[string]any{
				"schema_version": 1,
				"entities":       []any{map[string]any{"id": "lamp", "kind": "prop", "name": "Лампа", "initial_state": map[string]string{"light": item.value}}},
				"properties":     map[string]any{"prop": []any{map[string]any{"key": "light", "label": "Свет", "checklist": item.template}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			scenesJSON := `{"schema_version":1,"fps":30,"references":{"lamp":[]},"audio":{"end_seconds":1},"sequences":[{"id":"verse"}],"scenes":[{"id":"M01","sequence":"verse","start_frame":0,"end_frame_exclusive":30,"action":"Лампа светит.","references":["lamp"],"state_from":null,"state_changes":{}}]}`
			uiCast, _ := dynvalue.Parse(castBytes)
			uiData, _ := dynvalue.Parse([]byte(scenesJSON))
			toolCastValue, _ := toolrt.LoadsJSON(string(castBytes))
			toolCast := toolCastValue.(*toolrt.Dict)
			toolData, _ := toolrt.LoadsJSON(scenesJSON)
			for _, phase := range []string{"before", "after"} {
				ui, uiErr := scenario.BuildBrief(uiData, uiCast, "M01", phase)
				tool, toolErr := Brief(toolData.(*toolrt.Dict), toolCast, "M01", phase, castregistry.InitialStates(toolCast))
				if item.invalid {
					if uiErr == nil || toolErr == nil || uiErr.Error() != toolErr.Error() {
						t.Fatalf("разные отказы: %v / %v", uiErr, toolErr)
					}
					continue
				}
				if uiErr != nil || toolErr != nil {
					t.Fatalf("врезки: %v / %v", uiErr, toolErr)
				}
				want := "Лампа: " + item.want
				if len(ui.Checklist) != 1 || ui.Checklist[0] != want {
					t.Fatalf("экран: %v; ожидалось %s", ui.Checklist, want)
				}
				questions := tool.Value("checklist").([]any)
				if len(questions) != 1 || questions[0] != want {
					t.Fatalf("инструмент: %v; ожидалось %s", questions, want)
				}
			}
		})
	}
}

// TestWorldKindBriefContract проверяет обе врезки на одном синтетическом документе:
// мир имеет произвольный код, а обычная сущность с кодом world не становится миром.
func TestWorldKindBriefContract(t *testing.T) {
	for _, worldID := range []string{"world", "ambience"} {
		t.Run(worldID, func(t *testing.T) {
			otherID := "beacon"
			if worldID != "world" {
				otherID = "world"
			}
			castJSON := `{"schema_version":1,"entities":[
			{"id":"pilot","kind":"character","name":"Пилот","short_name":"Пилот","role":"","appearance":"","images":[],"initial_state":{"pose":"стоит"}},
			{"id":"` + otherID + `","kind":"prop","name":"Маяк","short_name":"Маяк","role":"","appearance":"","images":[],"initial_state":{"light":"красный"}},
			{"id":"` + worldID + `","kind":"world","name":"Обстановка","short_name":"Мир","role":"","appearance":"","images":[],"initial_state":{"weather":"туман"}}],
			"properties":{"world":[{"key":"weather","label":"Погода","checklist":"Погода: {value}?"}],"character":[],"prop":[]}}`
			scenesJSON := `{"schema_version":1,"fps":30,"references":{"pilot":[]},"audio":{"end_seconds":1},"sequences":[{"id":"verse"}],"scenes":[{"id":"M01","sequence":"verse","start_frame":0,"end_frame_exclusive":30,"action":"Пилот ждёт.","references":["pilot"],"state_from":null,"state_changes":{"after":{"` + worldID + `":{"weather":"дождь"}}}}]}`
			castValue, err := dynvalue.Parse([]byte(castJSON))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cast.Normalize(castValue, cast.LoadDefaults()); err != nil {
				t.Fatal(err)
			}
			data, err := dynvalue.Parse([]byte(scenesJSON))
			if err != nil {
				t.Fatal(err)
			}
			toolCastValue, err := toolrt.LoadsJSON(castJSON)
			if err != nil {
				t.Fatal(err)
			}
			toolCast := toolCastValue.(*toolrt.Dict)
			if problems, err := castregistry.Validate(toolCast); err != nil || len(problems) != 0 {
				t.Fatalf("кастинг: %v, %v", problems, err)
			}
			toolScenes, err := toolrt.LoadsJSON(scenesJSON)
			if err != nil {
				t.Fatal(err)
			}
			initial := castregistry.InitialStates(toolCast)
			for _, phase := range []string{"before", "after"} {
				ui, err := scenario.BuildBrief(data, castValue, "M01", phase)
				if err != nil {
					t.Fatal(err)
				}
				tool, err := Brief(toolScenes.(*toolrt.Dict), toolCast, "M01", phase, initial)
				if err != nil {
					t.Fatal(err)
				}
				weather := "туман"
				if phase == "after" {
					weather = "дождь"
				}
				if len(ui.Scope) != 2 || ui.Scope[0] != worldID || ui.Scope[1] != "pilot" {
					t.Fatalf("порядок: %v", ui.Scope)
				}
				if !strings.Contains(ui.Paragraph, "погода: "+weather) || strings.Contains(ui.Paragraph, "Маяк:") {
					t.Fatalf("врезка: %s", ui.Paragraph)
				}
				if tool.Value("paragraph") != ui.Paragraph {
					t.Fatalf("врезки расходятся: %v / %s", tool.Value("paragraph"), ui.Paragraph)
				}
				if !scenario.PlanEntities(dynvalue.Get(data, "scenes").(*dynvalue.Array).Items[0], castValue)[worldID] {
					t.Fatal("мир не включён в контекст проверки")
				}
			}
		})
	}
}
