package tools_test

import (
	"testing"

	"songframe/internal/golden"
	"songframe/internal/toolrt"
	"songframe/internal/tools"
)

// checkStderr сверяет stderr инструмента с эталоном: unhandled: true в эталоне — необработанная
// ошибка, её stderr должен быть выведен toolrt.Unhandled; текст сверяется целиком (compare или
// точное равенство).
func checkStderr(t *testing.T, expected *toolrt.Dict, wantErr, gotErr string, compare func(want, got string) bool) {
	t.Helper()
	if unhandled := expected.Value("unhandled") == true; toolrt.IsUnhandled(gotErr) != unhandled {
		t.Errorf("необработанная ошибка: ожидалось %v, stderr\n%s", unhandled, gotErr)
	}
	if compare == nil {
		compare = func(want, got string) bool { return want == got }
	}
	if !compare(wantErr, gotErr) {
		t.Errorf("stderr:\n--- ожидалось\n%s\n--- получено\n%s", wantErr, gotErr)
	}
}

// TestSceneScaffoldGolden сверяет каркас или отказ целиком. Даже при ошибке
// чтения инструмент не должен создавать проект или менять его файлы.
func TestSceneScaffoldGolden(t *testing.T) {
	for _, c := range golden.Load(t, "scene-scaffold") {
		t.Run(c.Name, func(t *testing.T) {
			root := c.ReadOnlyProject(t)
			result, err := tools.Run(root, "scene_scaffold", caseArgs(c.ReadValue(t, "case.json")))
			if err != nil {
				t.Fatalf("tools.Run: %v", err)
			}
			checkStreams(t, c.ReadValue(t, "expected.json"), result, root, nil)
		})
	}
}

func item(value any, key string) any { return value.(*toolrt.Dict).Value(key) }
