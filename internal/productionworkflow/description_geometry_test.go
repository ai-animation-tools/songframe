package productionworkflow

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/schemes"
)

// TestDescriptionAfterSchemeSave проходит от запуска агента до применения описания.
// Схемы между действиями меняются тем же Save, который вызывает редактор.
func TestDescriptionAfterSchemeSave(t *testing.T) {
	for _, test := range []struct {
		name, shot, change       string
		instructions, old, stale bool
	}{
		{name: "другая локация", shot: "M01", change: "workshop"},
		{name: "локация точки", shot: "M01", change: "pier", stale: true},
		{name: "первая схема точки", shot: "M01", change: "first", stale: true},
		{name: "цвет схемы", shot: "M01", change: "color"},
		{name: "план без точки", shot: "M02", change: "pier"},
		{name: "инструкции проекта", shot: "M01", change: "workshop", instructions: true, stale: true},
		{name: "прежнее предложение", shot: "M01", change: "workshop", old: true, stale: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := ownRun(t)
			prepareComposition(t, run)
			run.workflow.options.Decide = production.New(production.Options{LocalDir: run.local}).DecideOpen
			set := func(file, key string, value any) {
				t.Helper()
				path := filepath.Join(run.project, "plan", file)
				tree, err := readJSON(path)
				if err != nil {
					t.Fatal(err)
				}
				tree.(*dynvalue.Object).Set(key, value)
				if err := os.WriteFile(path, []byte(dynvalue.Stringify(tree)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cast, err := readJSON(filepath.Join(run.project, "plan", "cast.json"))
			if err != nil {
				t.Fatal(err)
			}
			entities := dynvalue.Get(cast, "entities").(*dynvalue.Array)
			workshop, err := dynvalue.Parse([]byte(`{"id":"workshop","kind":"location","name":"Мастерская","images":[]}`))
			if err != nil {
				t.Fatal(err)
			}
			entities.Items = append(entities.Items, workshop)
			set("cast.json", "entities", entities)
			if test.instructions {
				set("project.json", "agent_instructions", "Сверь расстановку в мастерской по файлу схем.")
			}

			doc, _, err := schemes.Read(run.project)
			if err != nil {
				t.Fatal(err)
			}
			pier := doc.Schemes[0]
			doc.SchemaVersion = 1
			doc.Schemes = append(doc.Schemes, schemes.Scheme{ID: "workshop", Location: "workshop", Title: "Мастерская",
				Objects: []schemes.Object{{ID: "bench", Name: "Верстак", Shape: schemes.Shape{
					Type: "rect", Center: &schemes.Point{0, 5}, Size: &schemes.Point{3, 1},
				}}}})
			save := func() {
				t.Helper()
				if _, err := schemes.Save(run.project, doc); err != nil {
					t.Fatal(err)
				}
			}
			if test.change == "first" {
				doc.Schemes = doc.Schemes[1:]
			}
			save()

			ctx := context.Background()
			if _, err := run.workflow.Start(ctx, StartInput{Project: run.project, Shot: test.shot, Action: "prepare"}); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(run.agents.starts[0].Prompt, "Не открывай plan/schemes.json"); got == test.instructions {
				t.Fatalf("область геометрии в задании не соответствует инструкциям проекта: %v", got)
			}
			job := run.agents.last(t)
			code := 0
			job.ExitCode, job.Status = &code, "completed"
			job.Result = `{"schemaVersion":1,"stage":"description","description":"Лодка качается у настила.","requestSeconds":9,"keyframes":[{"id":"K01","role":"first","timeSeconds":0,"prompt":"Лодка и настил.","referencePaths":[]},{"id":"K02","role":"last","timeSeconds":9,"prompt":"Лодка у настила.","referencePaths":[]}]}`
			checkView := func(workflow *Workflow, stale bool) {
				t.Helper()
				view, err := workflow.View(run.project, test.shot, "")
				if err != nil {
					t.Fatal(err)
				}
				proposal, err := dynvalue.Parse(view.Proposal)
				if err != nil || dynvalue.Get(proposal, "status") != "ready" || dynvalue.Get(proposal, "stale") != stale {
					t.Fatalf("ожидалось готовое предложение, stale=%v: %s (%v)", stale, view.Proposal, err)
				}
			}
			checkView(run.workflow, false)
			stored := run.workflow.Store().Read(run.project, test.shot)
			if test.old {
				// Имитируем запись, сделанную до введения нового ключа. Остальные входы
				// предложения, включая локальные сведения агента, оставляем исходными.
				hashes, err := Snapshot(run.project, stored.PackageDir(), stored.Target(), stored.Rules().AllowedPaths)
				if err != nil {
					t.Fatal(err)
				}
				for _, key := range stored.Hashes().Keys() {
					if !strings.HasPrefix(key, descriptionGeometryPrefix) && hashes.Value(key) == dynvalue.Undefined {
						hashes.Set(key, stored.Hashes().Value(key))
					}
				}
				stored.Tree.Set("hashes", hashes)
				if err := run.workflow.Store().Write(run.project, test.shot, stored); err != nil {
					t.Fatal(err)
				}
				checkView(run.workflow, false)
			}
			switch test.change {
			case "first":
				doc.Schemes = append(doc.Schemes, pier)
			case "color":
				doc.Schemes[0].Objects[0].Color = "#112233"
			case "pier":
				doc.Schemes[0].Objects[0].Shape.Center[0] += 30
			case "workshop":
				doc.Schemes[1].Objects[0].Shape.Center[0] += 30
			}
			save()
			fresh := New(run.workflow.options)
			checkView(fresh, test.stale)
			wantAttention := textAttentionReady
			if test.stale {
				wantAttention = textAttentionStale
			}
			if summary := fresh.PendingProposals(run.project)[test.shot]; summary.Attention != wantAttention {
				t.Fatalf("сводка показывает другой статус: %+v", summary)
			}

			before := treeBytes(t, run.project)
			applied, err := fresh.ApplyAnswered(ctx, run.project, test.shot, "", stored.ID(), Answer{Verdict: "approve"})
			if test.stale {
				if err == nil || err.Error() != TextApplyUnavailable {
					t.Fatalf("ожидался отказ применения: %v", err)
				}
				if !reflect.DeepEqual(before, treeBytes(t, run.project)) {
					t.Fatal("отказ применения изменил файлы проекта")
				}
			} else if err != nil || applied.PackageDir == nil || fresh.Store().Read(run.project, test.shot).Status() != "applied" {
				t.Fatalf("готовое описание не применилось: %v", err)
			}
			if len(run.agents.starts) != 1 {
				t.Fatal("потребовался повторный запуск агента")
			}
		})
	}
}
