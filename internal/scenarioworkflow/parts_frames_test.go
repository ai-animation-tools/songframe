package scenarioworkflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/scenario"
)

// TestPairApprovalRejectsFrameWindow проверяет реальный шлюз ручного утверждения:
// нечитаемая каркасом основа не утверждается и не меняет ни один проектный файл.
func TestPairApprovalRejectsFrameWindow(t *testing.T) {
	for _, fps := range []int{24, 25, 30} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			project := sampleProject(t)
			for _, name := range []string{"project", "scenes"} {
				path := filepath.Join(project, "plan", name+".json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				value, err := dynvalue.Parse(data)
				if err != nil {
					t.Fatal(err)
				}
				doc, _ := dynvalue.AsObject(value)
				doc.Set("fps", float64(fps))
				if name == "scenes" {
					parts, _ := dynvalue.AsArray(doc.Value("sequences"))
					part, _ := dynvalue.AsObject(parts[0])
					part.Set("start", 1/float64(fps))
				}
				if err := os.WriteFile(path, scenario.Encode(doc), 0644); err != nil {
					t.Fatal(err)
				}
			}
			w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
			view, err := w.View(project)
			if err != nil {
				t.Fatal(err)
			}
			if view.CanApproveCurrent || view.TreatmentApproved || !strings.Contains(strings.Join(view.Problems, " "), "Начало, с") {
				t.Fatalf("основа доступна к утверждению: %+v", view)
			}
			before := treeDigest(t, project)
			if _, err := w.ApproveCurrent(project); err == nil {
				t.Fatal("непригодные части утверждены")
			}
			if treeDigest(t, project) != before {
				t.Fatal("отказ изменил проект")
			}
		})
	}
}
