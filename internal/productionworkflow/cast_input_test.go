package productionworkflow

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestProductionDamagedCastStopsAgent отличает отсутствие кастинга от непригодного
// документа до нового описания и доработки промпта. Исполнители ownRun подставные.
func TestProductionDamagedCastStopsAgent(t *testing.T) {
	for _, stage := range []string{"description", "prompt"} {
		for _, invalid := range []string{"{\r\n", `{"entities":[null]}`} {
			t.Run(stage+invalid, func(t *testing.T) {
				run := ownRun(t)
				input := StartInput{Project: run.project, Shot: "M01", Action: "prepare"}
				if stage == "prompt" {
					input.PackageDir = promptReady(t, run, 2)
					input.Action, input.Stage = "revise", &stage
				}
				path := filepath.Join(run.project, "plan", "cast.json")
				if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := run.workflow.Start(context.Background(), input); err == nil || !strings.Contains(err.Error(), "cast.json") {
					t.Fatalf("нет диагностики: %v", err)
				}
				if len(run.agents.List(run.project)) != 0 {
					t.Fatal("агент запущен с повреждённым кастингом")
				}
				if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, []byte(invalid)) {
					t.Fatalf("повреждённые байты изменены: %v", err)
				}
			})
		}
	}
	for _, missing := range []bool{false, true} {
		run := ownRun(t)
		if missing {
			if err := os.Remove(filepath.Join(run.project, "plan", "cast.json")); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ReadContext(run.project, "M01", ""); err != nil {
			t.Fatalf("корректный/отсутствующий кастинг: %v", err)
		}
	}
}
