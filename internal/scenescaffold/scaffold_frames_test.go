package scenescaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/castregistry"
	"songframe/internal/golden"
	"songframe/internal/scenario"
	"songframe/internal/toolrt"
)

// frameProject даёт инструменту те же секундные границы, что и проверке частей.
// Строка разметки и референс позволяют довести допустимый случай до готового плана.
func frameProject(t *testing.T, parts []scenario.PartWindow) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "plan", "audio"), 0700); err != nil {
		t.Fatal(err)
	}
	var sequences []string
	for _, part := range parts {
		sequences = append(sequences, fmt.Sprintf(`{"id":%q,"title":"Часть","start":%g,"end":%g}`, part.ID, part.Start, part.End))
	}
	for name, value := range map[string]string{
		ScenesPath:            `{"schema_version":1,"logline":"Синтетика","sequences":[` + strings.Join(sequences, ",") + `]}`,
		TimingPath:            `{"duration_decoded":2,"lines":[{"start":0,"end":2,"source_line":1}]}`,
		"plan/project.json":   `{"schema_version":1,"name":"Пример","fps":25,"animatic_video":"test.mp4"}`,
		castregistry.CastPath: `{"schema_version":1,"properties":{},"entities":[{"id":"world","kind":"world","name":"Мир","images":["props/test.png"]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestScaffoldFrameWindows отделяет обе кадровые причины от позднего отказа
// реестра. На сетке 25 кадров/с отметки 1 и 1,001 с дают один и тот же кадр.
func TestScaffoldFrameWindows(t *testing.T) {
	first := scenario.PartFrameProblem{ID: "intro", FPS: 25}
	empty := scenario.PartFrameProblem{ID: "verse", FPS: 25, EmptyWindow: true}
	for _, tc := range []struct {
		name  string
		parts []scenario.PartWindow
		want  []scenario.PartFrameProblem
	}{
		{"обычные", []scenario.PartWindow{{ID: "intro", End: 2}}, nil},
		{"первый кадр", []scenario.PartWindow{{ID: "intro", Start: 0.04, End: 2}}, []scenario.PartFrameProblem{first}},
		{"обе причины", []scenario.PartWindow{{ID: "intro", Start: 0.04, End: 0.041}, {ID: "outro", Start: 0.041, End: 2}},
			[]scenario.PartFrameProblem{first, {ID: "intro", FPS: 25, EmptyWindow: true}}},
		{"пустое окно", []scenario.PartWindow{{ID: "intro", End: 1}, {ID: "verse", Start: 1, End: 1.001}, {ID: "outro", Start: 1.001, End: 2}}, []scenario.PartFrameProblem{empty}},
		{"конец части", []scenario.PartWindow{{ID: "verse", End: 0.001}, {ID: "outro", Start: 0.04, End: 2}}, []scenario.PartFrameProblem{empty}},
		{"начало следующей", []scenario.PartWindow{{ID: "verse", End: 0.04}, {ID: "outro", Start: 0.001, End: 2}}, []scenario.PartFrameProblem{empty}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := frameProject(t, tc.parts)
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			if issues := scenario.CheckPartFrames(tc.parts, 2, 25); !slices.Equal(issues, tc.want) {
				t.Fatalf("нарушения сетки: %+v, ожидались %+v", issues, tc.want)
			}
			data, err := prepare(root)
			output := Run(root, []string{"--json"})
			if after, readErr := golden.TreeDigest(root); readErr != nil || after != before {
				t.Fatalf("построение изменило проект: %v", readErr)
			}
			if len(tc.want) > 0 {
				var messages []string
				for _, problem := range tc.want {
					text := problem.Message()
					if !strings.Contains(text, problem.ID) || !strings.Contains(text, "25") {
						t.Fatalf("в сообщении нет кода части или частоты: %s", text)
					}
					messages = append(messages, text)
				}
				message := strings.Join(messages, " ")
				if data != nil || !toolrt.Is(err, toolrt.ValueError) || err.Error() != message {
					t.Fatalf("отказ по частям: %v, %v", data, err)
				}
				if output.Code != 1 || output.Stdout != "" || output.Stderr != toolrt.TextMode(message+"\n") {
					t.Fatalf("вывод при отказе: %+v", output)
				}
				return
			}
			if err != nil || data == nil || output.Code != 0 || output.Stderr != "" {
				t.Fatalf("каркас: %v, %+v", err, output)
			}
			parsed, err := toolrt.LoadsJSON(output.Stdout)
			scenes, _ := data.Value("scenes").([]any)
			if err != nil || !toolrt.Equal(parsed, data) || len(scenes) != 1 {
				t.Fatalf("ожидался один план в JSON: %v, %s", err, output.Stdout)
			}
			shot := scenes[0].(*toolrt.Dict)
			if shot.Value("id") != "M01" || shot.Value("sequence") != "intro" ||
				!toolrt.Equal(shot.Value("start_frame"), toolrt.NewInt(0)) || !toolrt.Equal(shot.Value("end_frame_exclusive"), toolrt.NewInt(50)) {
				t.Fatalf("неверное окно плана: %v", shot)
			}
		})
	}
}
