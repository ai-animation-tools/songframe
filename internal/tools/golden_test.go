package tools_test

import (
	"path/filepath"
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

// TestScaffoldOneFrameAndEmptyShot разделяет два входа. На сетке 30 кадров/с
// конец verse в 8,02 с уже даёт кадр 241. Пустое окно M02 проверяем отдельно
// при чтении повреждённого реестра, так как каркас такой план не создаёт.
func TestScaffoldOneFrameAndEmptyShot(t *testing.T) {
	for _, c := range golden.Load(t, "scene-scaffold") {
		if c.Name != "parts-tiny-part" {
			continue
		}
		root := c.CopyProject(t)
		path := filepath.Join(root, "plan", "scenes.json")
		data := c.ReadValue(t, "project/plan/scenes.json")
		parts := data.Value("sequences").([]any)
		parts[1].(*toolrt.Dict).Set("end", 8.02)
		parts[2].(*toolrt.Dict).Set("start", 8.02)
		if err := toolrt.WriteJSONAtomic(path, data); err != nil {
			t.Fatal(err)
		}
		golden.ExpectUnchanged(t, root)
		result, err := tools.Run(root, "scene_scaffold", []string{"--json"})
		if err != nil || result.Code == nil || *result.Code != 0 || result.Stderr != "" {
			t.Fatalf("отказ на одном кадре: %+v, %v", result, err)
		}
		scaffold := golden.ParseDict(t, result.Stdout)
		shots := scaffold.Value("scenes").([]any)
		if len(shots) < 3 || item(shots[1], "id") != "M02" || item(shots[1], "sequence") != "verse" ||
			!toolrt.Equal(item(shots[1], "start_frame"), toolrt.NewInt(240)) ||
			!toolrt.Equal(item(shots[1], "end_frame_exclusive"), toolrt.NewInt(241)) ||
			!toolrt.Equal(item(shots[2], "start_frame"), toolrt.NewInt(241)) {
			t.Fatalf("ожидался M02 на кадре 240: %s", result.Stdout)
		}

		damaged := c.CopyProject(t)
		shots[1].(*toolrt.Dict).Set("end_frame_exclusive", toolrt.NewInt(240))
		if err := toolrt.WriteJSONAtomic(filepath.Join(damaged, "plan", "scenes.json"), scaffold); err != nil {
			t.Fatal(err)
		}
		golden.ExpectUnchanged(t, damaged)
		result, err = tools.Run(damaged, "shot_status", []string{"--json"})
		if err != nil || result.Code == nil || *result.Code != 1 || result.Stdout != "" ||
			result.Stderr != toolrt.TextMode("M02: повтор, разрыв или неверная граница плана.\n") {
			t.Fatalf("отказ по пустому плану M02: %+v, %v", result, err)
		}
		return
	}
	t.Fatal("нет случая parts-tiny-part")
}
