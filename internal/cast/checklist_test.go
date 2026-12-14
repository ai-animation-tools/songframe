package cast

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/toolrt"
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
	writes := countCastWrites(t)
	for _, tc := range []struct{ template, kind string }{
		{"Видно {value} под знаком {А}?", toolrt.KeyError},
		{"{", toolrt.ValueError}, {"}", toolrt.ValueError},
		{"{value!q}", toolrt.ValueError},
		{"{value[0]}", ""}, {"{value:{value}}", ""},
		{"{value:d}", toolrt.ValueError},
		{"{}", toolrt.IndexError}, {"{other}", toolrt.KeyError},
	} {
		t.Run(tc.template, func(t *testing.T) {
			property.Set("checklist", tc.template)
			before := golden.TreeFiles(t, project)
			inputBefore := dynvalue.Stringify(document)
			problem := CheckChecklist("prop", "light", tc.template)
			cause := errors.Unwrap(problem)
			if (tc.kind == "" && !errors.Is(cause, errUnsupportedFormat)) ||
				(tc.kind != "" && !toolrt.Is(cause, tc.kind)) {
				t.Fatalf("причина отказа форматтера: %v", problem)
			}
			saved, err := Save(project, document)
			if saved != nil || err == nil || *writes != 0 {
				t.Fatalf("отказ: документ %v, ошибка %v, замен %d", saved, err, *writes)
			}
			// На входе одно неверное свойство. Сохранение должно передать его адрес,
			// исходную причину и подсказку о подстановке без потерь.
			if err.Error() != problem.Error() || !strings.Contains(err.Error(), "prop") || !strings.Contains(err.Error(), "light") ||
				!strings.Contains(err.Error(), cause.Error()) || !strings.Contains(err.Error(), "{value}") {
				t.Fatalf("сообщение свойства: %v", err)
			}
			assertSameTree(t, before, golden.TreeFiles(t, project))
			if dynvalue.Stringify(document) != inputBefore {
				t.Fatal("отказ изменил черновик")
			}
		})
	}
	const valid = "Видно {value} под знаком {{А}}?"
	property.Set("checklist", valid)
	if _, err := Save(project, document); err != nil || *writes != 1 {
		t.Fatalf("запись исправленного вопроса: %v, замен %d", err, *writes)
	}
	before := golden.TreeFiles(t, project)
	for range 2 {
		view := Read(project)
		items, _ := dynvalue.AsArray(dynvalue.GetPath(view.Value, "properties", "prop"))
		if view.Damaged || view.Missing || len(items) != 1 || dynvalue.Get(items[0], "checklist") != valid || *writes != 1 {
			t.Fatalf("повторное чтение: %+v", view)
		}
		assertSameTree(t, before, golden.TreeFiles(t, project))
	}
}
