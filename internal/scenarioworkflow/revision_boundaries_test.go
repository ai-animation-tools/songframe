package scenarioworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

// revisionScenes читает синтетический сценарий для адресной правки черновика.
func revisionScenes(t *testing.T, project string) *dynvalue.Object {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(project, "plan", "scenes.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*dynvalue.Object)
}

// revisionShot находит план образца без нормализации остальных объектов.
func revisionShot(scenes any, id string) *dynvalue.Object {
	for _, shot := range arrayItems(dynvalue.Get(scenes, "scenes")) {
		if dynvalue.Get(shot, "id") == id {
			return shot.(*dynvalue.Object)
		}
	}
	return nil
}

// writeRevisionScenes сохраняет только подготовленную синтетическую фикстуру.
func writeRevisionScenes(t *testing.T, project string, scenes any) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, "plan", "scenes.json"), jsonBytes(scenes), 0o600); err != nil {
		t.Fatal(err)
	}
}

// revisionRunner подставляет агента; представления заменяет diagnosticTools в вызывающем тесте.
func revisionRunner(t *testing.T, project string) (*Workflow, *fakeAgents) {
	t.Helper()
	agent := &fakeAgents{}
	w := New(Options{LocalDir: t.TempDir(), Agents: agent})
	if _, err := w.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	return w, agent
}

// finishRevision проходит Start и опрос без внешнего исполнителя.
func finishRevision(t *testing.T, w *Workflow, agent *fakeAgents, project, shot, answer string, issue *int) View {
	t.Helper()
	note := "Уточнить выбранную постановку"
	if _, err := w.Start(StartInput{Project: project, Pass: "revise", Note: &note, SelectedIDs: []string{shot}, CheckReportID: "check-1", CheckIssue: issue}); err != nil {
		t.Fatal(err)
	}
	agent.update(func(job *AgentJob) { job.Status, job.ExitCode, job.Result = "completed", new(int), answer })
	view, err := w.View(project)
	if err != nil || view.Proposal == nil {
		t.Fatalf("предложение: %+v %v", view, err)
	}
	return view
}

// TestRevisionSplitDraft заполняет две половины по очереди: первая правка сохраняется
// без изменения соседа и без полного утверждения; вторая завершает готовый сценарий.
func TestRevisionSplitDraft(t *testing.T) {
	fail := false
	diagnosticTools(t, &fail)
	project := sampleProject(t)
	scenes := revisionScenes(t, project)
	first := revisionShot(scenes, "M03")
	second := dynvalue.DeepClone(first).(*dynvalue.Object)
	start, end := first.Value("start_frame").(float64), first.Value("end_frame_exclusive").(float64)
	middle := float64(int((start + end) / 2))
	first.Set("end_frame_exclusive", middle)
	second.Set("id", "M03.1")
	second.Set("start_frame", middle)
	second.Set("state_from", "M03")
	for _, shot := range []*dynvalue.Object{first, second} {
		shot.Set("action", "ЗАПОЛНИТЬ: разделить действие между половинами")
		shot.Set("continuity", "ЗАПОЛНИТЬ: уточнить стык")
		shot.Set("notes", "ЗАПОЛНИТЬ: уточнить половину")
	}
	list := []any{}
	for _, shot := range arrayItems(scenes.Value("scenes")) {
		list = append(list, shot)
		if dynvalue.Get(shot, "id") == "M03" {
			list = append(list, second)
		}
	}
	scenes.Set("scenes", &dynvalue.Array{Items: list})
	writeRevisionScenes(t, project, scenes)
	w, agent := revisionRunner(t, project)
	neighbor := dynvalue.Stringify(second)
	for _, id := range []string{"M03", "M03.1"} {
		answer := `{"schemaVersion":1,"pass":"revise","patches":[{"id":"` + id + `","action":"Курьер поднимает карту.","continuity":"Карта остаётся в руке.","notes":"Половина уточнена."}]}`
		view := finishRevision(t, w, agent, project, id, answer, nil)
		if view.Proposal.Status != "ready" {
			t.Fatalf("половина %s: %s %s", id, view.Proposal.Status, view.Proposal.Message)
		}
		view, err := w.Apply(project, view.Proposal.ID)
		if err != nil {
			t.Fatal(err)
		}
		if id == "M03" {
			if got := dynvalue.Stringify(revisionShot(revisionScenes(t, project), "M03.1")); got != neighbor {
				t.Fatal("нетронутая половина изменилась")
			}
			if !view.ScenesNeedReview || view.CanApproveScenes {
				t.Fatalf("неполный сценарий утверждён: %+v", view)
			}
		} else if view.ScenesNeedReview {
			t.Fatal("полностью заполненная доработка не утверждена")
		}
	}
}

// TestRevisionPrerequisites проверяет запрет нерешаемых патчем входов до Start
// и сохранность строгой проверки выбранного плана при допустимом черновике соседа.
func TestRevisionPrerequisites(t *testing.T) {
	for _, mode := range []string{"direction-empty", "direction-placeholder", "references", "duration", "neighbor-reference", "neighbor-state", "selected-placeholder"} {
		t.Run(mode, func(t *testing.T) {
			project := sampleProject(t)
			scenes := revisionScenes(t, project)
			switch mode {
			case "direction-empty":
				scenes.Set("visual_direction", "   ")
			case "direction-placeholder":
				scenes.Set("visual_direction", "ЗАПОЛНИТЬ")
			case "references":
				refs := scenes.Value("references").(*dynvalue.Object)
				refs.Set("unused", dynvalue.DeepClone(refs.Value(refs.Keys()[0])))
			case "duration":
				scenes.Value("audio").(*dynvalue.Object).Set("end_seconds", "999")
			case "neighbor-reference":
				revisionShot(scenes, "M02").Set("references", stringArray([]string{"missing"}))
			case "neighbor-state":
				revisionShot(scenes, "M02").Set("state_from", "M99")
			case "selected-placeholder":
				revisionShot(scenes, "M03").Set("notes", "ЗАПОЛНИТЬ")
			}
			writeRevisionScenes(t, project, scenes)
			w, agent := revisionRunner(t, project)
			before := treeDigest(t, project)
			if mode == "selected-placeholder" {
				view := finishRevision(t, w, agent, project, "M03", revisePatch, nil)
				if view.Proposal.Status != "invalid" || !strings.Contains(view.Proposal.Message, "M03") {
					t.Fatalf("выбранный план не проверен: %+v", view.Proposal)
				}
				return
			}
			view, err := w.View(project)
			if err != nil || view.CanRevise {
				t.Fatalf("нерешаемый вход допускает доработку: %+v %v", view, err)
			}
			note := "Уточни действие"
			if _, err := w.Start(StartInput{Project: project, Pass: "revise", SelectedIDs: []string{"M03"}, Note: &note}); err == nil {
				t.Fatal("Go запустил доработку нерешаемого входа")
			}
			if len(agent.inputs) != 0 || treeDigest(t, project) != before {
				t.Fatal("запрет изменил проект или запустил агента")
			}
		})
	}
}

// TestRevisionSelectedScope не разрешает агенту обойти заполненность отмеченного плана,
// пропустив его патч; невыбранная половина остаётся допустимым сохранённым черновиком.
func TestRevisionSelectedScope(t *testing.T) {
	for _, mode := range []string{"neighbor", "selected-omitted", "both-filled"} {
		t.Run(mode, func(t *testing.T) {
			project := sampleProject(t)
			input, err := readInputs(project)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"M02", "M03"} {
				revisionShot(input.documents.Scenes, id).Set("notes", "ЗАПОЛНИТЬ: уточнить постановку")
			}
			selected := []string{"M03"}
			patches := `{"id":"M03","notes":"Постановка уточнена."}`
			if mode != "neighbor" {
				selected = append(selected, "M02")
			}
			if mode == "both-filled" {
				patches += `,{"id":"M02","notes":"Постановка уточнена."}`
			}
			_, err = proposalDocuments(`{"schemaVersion":1,"pass":"revise","patches":[`+patches+`]}`, "revise", input.documents, nil, selected, *input.duration, 30)
			if mode == "selected-omitted" {
				if err == nil || !strings.Contains(err.Error(), "M02") {
					t.Fatalf("отмеченный план пропущен: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// revisionCheck связывает предложение с одной синтетической проблемой M03.
func revisionCheck(t *testing.T, project string) {
	t.Helper()
	data := `{"schemaVersion":1,"status":"ready","jobId":"check-1","shots":["M03"],"entities":[],"properties":{},"hashes":{},` +
		`"report":{"schemaVersion":1,"summary":"Итог.","issues":[{"group":"story","severity":"medium","shots":["M03"],"entities":[],"title":"Действие","problem":"Нужно уточнить действие.","why":"Неясна цель.","fix":"Уточнить постановку.","changes":[]}]},` +
		`"message":null,"fixed":[],"resolved":[]}`
	if err := os.WriteFile(filepath.Join(project, filepath.FromSlash(CheckPath)), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestRevisionFixedRequiresRelatedChange проходит настоящую публикацию с подставными
// представлениями: прежний текст, чужой план и закрытая проблема не получают новый fixed.
func TestRevisionFixedRequiresRelatedChange(t *testing.T) {
	for _, mode := range []string{"changed", "unchanged", "other-shot", "resolved", "fixed", "other-report", "publication-failure", "late-resolve"} {
		t.Run(mode, func(t *testing.T) {
			fail := false
			diagnosticTools(t, &fail)
			project := sampleProject(t)
			revisionCheck(t, project)
			w, agent := revisionRunner(t, project)
			answer, shot := revisePatch, "M03"
			if mode == "unchanged" {
				action := revisionShot(revisionScenes(t, project), "M03").Value("action")
				answer = `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M03","action":` + dynvalue.Stringify(action) + `}]}`
			} else if mode == "other-shot" {
				shot = "M02"
				answer = strings.ReplaceAll(revisePatch, "M03", shot)
			}
			view := finishRevision(t, w, agent, project, shot, answer, new(int))
			if view.Proposal.Status != "ready" {
				t.Fatalf("предложение: %s %s", view.Proposal.Status, view.Proposal.Message)
			}
			switch mode {
			case "resolved":
				if _, err := w.ResolveCheckIssue(CheckResolveInput{Project: project, Issue: 0, Resolved: true}); err != nil {
					t.Fatal(err)
				}
			case "fixed", "other-report":
				record := readCheck(project)
				if mode == "fixed" {
					record.setNumbers("fixed", []int{0})
				} else {
					record.doc.Set("jobId", "check-2")
				}
				if err := writeCheck(project, record); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "publication-failure" {
				fail = true
			} else if mode == "late-resolve" {
				previous := beforePublish
				t.Cleanup(func() { beforePublish = previous })
				beforePublish = func(root string) error {
					_, err := w.ResolveCheckIssue(CheckResolveInput{Project: root, Issue: 0, Resolved: true})
					return err
				}
			}
			before := treeDigest(t, project)
			_, err := w.Apply(project, view.Proposal.ID)
			if mode == "publication-failure" || mode == "late-resolve" {
				if err == nil {
					t.Fatal("публикация проигнорировала отказ или позднюю ручную отметку")
				}
				if mode == "publication-failure" && treeDigest(t, project) != before {
					t.Fatal("отказ изменил дерево проекта")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			record := readCheck(project)
			issue := record.report().Issues[0]
			wantFixed := mode == "changed" || mode == "fixed"
			wantResolved := mode == "resolved" || mode == "late-resolve"
			if issue.Fixed != wantFixed || issue.Resolved != wantResolved {
				t.Fatalf("отметки fixed=%v resolved=%v, ожидались %v/%v", issue.Fixed, issue.Resolved, wantFixed, wantResolved)
			}
			if mode == "publication-failure" {
				fail = false
				if _, err := w.Apply(project, view.Proposal.ID); err != nil {
					t.Fatal(err)
				}
				if !readCheck(project).report().Issues[0].Fixed {
					t.Fatal("повтор не опубликовал исправление вместе со сценарием")
				}
			}
		})
	}
}
