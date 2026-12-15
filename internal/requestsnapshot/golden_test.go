package requestsnapshot

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/toolrt"
)

// TestGolden сверяет ValidateSpec и SHA Encoded с эталоном
// (testdata/golden/request-snapshot/cases.json): вход — JSON-текст, разобранный в модель toolrt.
func TestGolden(t *testing.T) {
	cases, _ := golden.ValueFile(t, "request-snapshot", "cases.json").([]any)
	if len(cases) == 0 {
		t.Fatal("нет случаев request-snapshot")
	}
	for _, entry := range cases {
		name := golden.ValueString(t, entry, "name")
		call := golden.ValueString(t, entry, "call")
		raw := golden.ValueString(t, entry, "input")
		input := golden.ParseValue(t, raw)
		want := entry.(*toolrt.Dict).Value("expected").(*toolrt.Dict)
		t.Run(name, func(t *testing.T) {
			failure, failed := want.Value("error").(*toolrt.Dict)
			if spec, ok := failure.Value("message").(*toolrt.Dict); ok {
				problem := make(map[string]any)
				for _, key := range spec.Keys() {
					problem[key] = spec.Value(key)
				}
				failure.Set("message", golden.Message(t, problem, specMessages))
			}
			switch call {
			case "validate_spec":
				golden.AssertOutcome(t, name, want, nil, ValidateSpec(input), "")
				if failed {
					checkRejectedSpec(t, raw, want)
				}
			case "encoded":
				digest, err := Digest(input)
				golden.AssertOutcome(t, name, want, digest, err, "")
			default:
				t.Fatalf("неизвестный вызов %s", call)
			}
		})
	}
}

// specMessages связывает причину с текстом владельца. Точные диагностики кодирования
// с символом, позицией или значением остаются строками эталона.
var specMessages = map[string]string{
	"unknownSchema":   textUnknownSchema,
	"noKind":          textNoKind,
	"unknownFields":   textUnknownFields,
	"parameters":      textParameters,
	"outputs":         textOutputs,
	"inputsList":      textInputsList,
	"inputFields":     textInputFields,
	"slot":            textSlot,
	"inputSHA":        textInputSHA,
	"selectionFields": textSelectionFields,
	"preferredModel":  textPreferredModel,
	"selectedModel":   textSelectedModel,
	"selectionReason": textSelectionReason,
	"required":        requiredField("${field}"),
	"requiredInput":   requiredInputField("${field}"),
}

// checkRejectedSpec проверяет ту же причину при подготовке с диска. Файлов промпта
// и входов нет, поэтому преждевременное чтение даст другую ошибку.
func checkRejectedSpec(t *testing.T, raw string, want *toolrt.Dict) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "spec.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	golden.ExpectUnchanged(t, root)
	result, err := Prepare(path, filepath.Join(root, "attempt"), nil)
	golden.AssertOutcome(t, "prepare", want, result, err, "")
	entries, readErr := os.ReadDir(root)
	if result != nil || readErr != nil || len(entries) != 1 {
		t.Fatalf("отказ оставил результат или изменил каталог: %v, %v", entries, readErr)
	}
}
