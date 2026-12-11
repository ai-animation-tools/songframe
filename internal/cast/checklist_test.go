package cast

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// TestChecklistFormattingContract закрепляет поддержанный строковый формат и буквальную
// подстановку значения: скобки и знаки доллара в самом значении не становятся шаблоном.
func TestChecklistFormattingContract(t *testing.T) {
	cases := []struct{ template, value, want string }{
		{"Видно {value} под знаком {{А}}?", "свет", "Видно свет под знаком {А}?"},
		{"{value} / {value}", "свет", "свет / свет"},
		{"{{value}} / {{{value}}}", "свет", "{value} / {свет}"},
		{"{value!r} / {value!s} / {value!a}", "свет", `'свет' / свет / '\u0441\u0432\u0435\u0442'`},
		{"{value:>6}|{value:*^8}|{value:.2}|{value:06}|{value!s:<2}", "свет", "  свет|**свет**|св|свет00|свет"},
		{"{value} / {value}", "$& $$ $` $' {А}", "$& $$ $` $' {А} / $& $$ $` $' {А}"},
		{"Проверить знак {{А}}", "свет", "Проверить знак {А}"},
		{"", "свет", ""},
	}
	for _, item := range cases {
		t.Run(item.template, func(t *testing.T) {
			if err := CheckChecklist("prop", "light", item.template); err != nil {
				t.Fatal(err)
			}
			got, err := FormatChecklist(item.template, item.value)
			if err != nil || got != item.want {
				t.Fatalf("получено %q, %v; ожидалось %q", got, err, item.want)
			}
		})
	}
}

// TestChecklistSaveContract проверяет ранний отказ записи, сохранность документов и
// допустимость строковых шаблонов даже у ещё не заполненного свойства словаря.
func TestChecklistSaveContract(t *testing.T) {
	project := t.TempDir()
	for path, value := range map[string]string{
		"source/manifest.json": `{"schema_version":1,"references":[]}`,
		"plan/cast.json":       `{"schema_version":1,"entities":[],"properties":{}}`,
		"plan/scenes.json":     `{"schema_version":1,"references":{},"custom":"сохранить"}`,
	} {
		full := filepath.Join(project, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	document, err := dynvalue.Parse([]byte(`{"schema_version":1,"entities":[],"custom":null,"properties":{"prop":[{"key":"light","label":"Свет","custom":{"keep":true}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	property := dynvalue.GetPath(document, "properties", "prop").(*dynvalue.Array).Items[0].(*dynvalue.Object)
	for _, template := range []string{"Видно {value} под знаком {А}?", "{", "}", "{value!q}", "{value[0]}", "{value:{value}}", "{value:d}", "{}", "{other}"} {
		t.Run(template, func(t *testing.T) {
			property.Set("checklist", template)
			before := treeFiles(t, project)
			inputBefore := dynvalue.Stringify(document)
			if _, err := Save(project, document); err == nil || !strings.Contains(err.Error(), "Словарь типа prop, свойство light") {
				t.Fatalf("отказ: %v", err)
			}
			assertSameTree(t, before, treeFiles(t, project))
			if dynvalue.Stringify(document) != inputBefore {
				t.Fatal("отказ изменил черновик")
			}
		})
	}
	property.Set("checklist", "Видно {value} под знаком {{А}}?")
	if _, err := Save(project, document); err != nil {
		t.Fatal(err)
	}
	before := treeFiles(t, project)
	for range 2 {
		view := Read(project)
		if view.Damaged || !strings.Contains(dynvalue.Stringify(view.Value), "{{А}}") {
			t.Fatalf("повторное чтение: %+v", view)
		}
		assertSameTree(t, before, treeFiles(t, project))
	}
}
