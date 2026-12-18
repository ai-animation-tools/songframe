package scenarioworkflow

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// TestCheckContextWorldKind проверяет отбор первого кадра именно в задании проверки:
// мир с произвольным кодом включён, предмет с кодом world вне кадра не включён.
// Входы — синтетические JSON и тексты; встроенный lint читает их без внешних программ.
func TestCheckContextWorldKind(t *testing.T) {
	project := t.TempDir()
	castJSON := `{"schema_version":1,"entities":[
		{"id":"ambience","kind":"world","name":"Обстановка","initial_state":{"weather":"туман"}},
		{"id":"world","kind":"prop","name":"Маяк","initial_state":{"light":"красный"}},
		{"id":"pilot","kind":"character","name":"Лоцман","initial_state":{"pose":"стоит"}}
	],"properties":{"world":[{"key":"weather","label":"Погода"}],"prop":[{"key":"light","label":"Свет"}],"character":[{"key":"pose","label":"Поза"}]}}`
	scenesJSON := `{"schema_version":1,"fps":25,"scenes":[
		{"id":"M01","action":"Лоцман ждёт.","references":["pilot"],"state_from":null,"state_changes":{}}
	]}`
	for path, value := range map[string]string{
		"plan/project.json":     `{"name":"Сигнал в тумане","fps":25}`,
		"source/description.md": "Лоцман ждёт сигнала.",
		"source/text.md":        "За туманом загорается свет.",
		"plan/cast.json":        castJSON,
		"plan/scenes.json":      scenesJSON,
	} {
		full := filepath.Join(project, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	parse := func(text string) any {
		t.Helper()
		value, err := dynvalue.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before, err := golden.TreeDigest(project)
	if err != nil {
		t.Fatal(err)
	}
	input := &inputs{
		project:   project,
		manifest:  parse(`{"idea":{"path":"description.md"}}`).(*dynvalue.Object),
		timing:    parse(`{"version":2,"duration_decoded":1,"lines":[{"id":1,"source_line":1,"start":0,"end":1,"verified":true}]}`).(*dynvalue.Object),
		documents: Documents{Cast: parse(castJSON), Scenes: parse(scenesJSON)},
	}
	context, _, err := checkContext(input, nil, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	states := dynvalue.Get(parse(context), "states").(*dynvalue.Object)
	if got := dynvalue.Stringify(dynvalue.GetPath(states, "ambience", "weather")); got != `[{"value":"туман","from":"cast","shots":["M01"]}]` {
		t.Fatalf("начальное состояние мира в контексте: %s", got)
	}
	if states.Has("world") || !states.Has("pilot") {
		t.Fatalf("состав кадра: %s", dynvalue.Stringify(states))
	}
	if after, err := golden.TreeDigest(project); err != nil || after != before {
		t.Fatalf("чтение изменило проект: %v", err)
	}
}
