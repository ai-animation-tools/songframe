package dynvalue

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// TestNumberToString — раскладка кратчайшей записи: обычная и экспоненциальная, -0, особые значения.
func TestNumberToString(t *testing.T) {
	cases := map[float64]string{
		0: "0", math.Copysign(0, -1): "0", 1: "1", -1.5: "-1.5", 0.1: "0.1", 1e21: "1e+21", 1e20: "100000000000000000000",
		1.5e-7: "1.5e-7", 0.000001: "0.000001", 123456789.125: "123456789.125", 30.040816: "30.040816", 2e-7: "2e-7",
	}
	for value, want := range cases {
		if got := NumberToString(value); got != want {
			t.Errorf("%v: %q, ожидалось %q", value, got, want)
		}
	}
	if NumberToString(math.NaN()) != "NaN" || NumberToString(math.Inf(-1)) != "-Infinity" {
		t.Error("особые значения")
	}
}

// TestParseOrderAndStringify — порядок свойств, повтор ключа, переполнение числа и формы Stringify.
func TestParseOrderAndStringify(t *testing.T) {
	value, err := Parse([]byte(`{"b":1,"2":"x","a":[1,null,"<&>"],"1":true,"b":2,"e":1e400}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := Stringify(value); got != `{"1":true,"2":"x","b":2,"a":[1,null,"<&>"],"e":null}` {
		t.Fatalf("stringify: %s", got)
	}
	if _, err := Parse([]byte(`{"a":1} x`)); err == nil {
		t.Fatal("лишние данные приняты")
	}
	if _, err := Parse([]byte("\xef\xbb\xbf{}")); err == nil {
		t.Fatal("BOM принят, а разбор должен его отвергать")
	}
	if got := StringifyIndent(value, "  "); got != "{\n  \"1\": true,\n  \"2\": \"x\",\n  \"b\": 2,\n  \"a\": [\n    1,\n    null,\n    \"<&>\"\n  ],\n  \"e\": null\n}" {
		t.Fatalf("indent: %s", got)
	}
	if StringifyIndent(&Array{}, "  ") != "[]" || StringifyIndent(NewObject(), "  ") != "{}" {
		t.Fatal("пустые коллекции")
	}
}

// TestConversions — ToString, ToNumber, Trim и порядок LessUTF16.
func TestConversions(t *testing.T) {
	array := &Array{Items: []any{1.0, nil, "a", Undefined}}
	if ToString(array) != "1,,a," || ToString(NewObject()) != "[object Object]" || ToString(nil) != "null" {
		t.Fatal("ToString")
	}
	if ToNumber(" 12 ") != 12 || !math.IsNaN(ToNumber("inf")) || ToNumber("0x10") != 16 || ToNumber("") != 0 || ToNumber(&Array{Items: []any{5.0}}) != 5 {
		t.Fatal("ToNumber")
	}
	if Trim("\xef\xbb\xbf x ") != "x" || Trim("\u0085x") != "\u0085x" {
		t.Fatal("Trim")
	}
	if !LessUTF16("￿", "\U0001F600") == true {
		// U+1F600 кодируется суррогатами 0xD83D…: в UTF-16 он меньше U+FFFF.
	}
	if LessUTF16("￿", "\U0001F600") {
		t.Fatal("LessUTF16 сравнивает байты UTF-8")
	}
}

// typeErrorText сначала проверяет отказ по данным операции. Отдельно проверяем,
// что до вызывающего кода доходит полное непустое пояснение.
func typeErrorText(t *testing.T, err error, reason TypeErrorReason, name string) string {
	t.Helper()
	var failure *TypeError
	if !errors.As(err, &failure) || failure == nil || failure.Reason != reason || failure.Name != name {
		t.Fatalf("ожидался TypeError для %q с причиной %d, получено %T %#v", name, reason, err, err)
	}
	if strings.TrimSpace(failure.Message) == "" || err.Error() != failure.Message {
		t.Fatalf("пояснение для %q: %q, передано %q", name, failure.Message, err.Error())
	}
	return failure.Message
}

// TestPathArg разделяет отсутствие пути и пустую строку. Номер части пути
// должен остаться в сообщении, даже если его формулировка изменилась.
func TestPathArg(t *testing.T) {
	for _, name := range []string{"path", "paths[1]", "paths[7]"} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"", " ./папка/../кадр 01.png "} {
				if got, err := PathArg(name, path); err != nil || got != path {
					t.Fatalf("путь %q: %q, %v", path, got, err)
				}
			}
			for _, value := range []any{Undefined, 5.0, nil, false, NewObject(), &Array{}} {
				got, err := PathArg(name, value)
				if got != "" {
					t.Fatalf("путь из %T: %q", value, got)
				}
				message := typeErrorText(t, err, NonStringPath, name)
				if name == "path" && message != textPathType || name != "path" && !strings.Contains(message, name) {
					t.Fatalf("пояснение для %q: %q", name, message)
				}
			}
		})
	}
}

// TestProp различает пустое поле, отсутствующее поле и отсутствие самого объекта.
// В пояснении сохраняются имя поля и литерал JSON для явного null.
func TestProp(t *testing.T) {
	object := NewObject()
	object.Set("id", "T07")
	object.Set("note", nil)
	for key, want := range map[string]any{"id": "T07", "note": nil, "missing": Undefined} {
		if got, err := Prop(object, key); err != nil || got != want {
			t.Fatalf("поле %q: %#v, %v, ожидалось %#v", key, got, err, want)
		}
	}
	for _, tc := range []struct {
		value  any
		reason TypeErrorReason
	}{
		{nil, NullReceiver},
		{Undefined, UndefinedReceiver},
	} {
		for _, key := range []string{"id", "frame_07"} {
			got, err := Prop(tc.value, key)
			if got != nil {
				t.Fatalf("поле %q у %T: %#v", key, tc.value, got)
			}
			message := typeErrorText(t, err, tc.reason, key)
			if !strings.Contains(message, key) || strings.Contains(message, "null") != (tc.value == nil) {
				t.Fatalf("пояснение для %q у %T: %q", key, tc.value, message)
			}
		}
	}
}
