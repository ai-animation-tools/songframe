package scenarioworkflow

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/production"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
	"songframe/internal/tools"
)

// TestProposalApprovalSharesPublication проверяет отказ расчёта утверждения после подготовки
// каноники: живой проект ещё прежний, то же предложение можно применить повторно.
func TestProposalApprovalSharesPublication(t *testing.T) {
	for _, pass := range []string{"treatment", "revise"} {
		t.Run(pass, func(t *testing.T) {
			answer := ""
			if pass == "revise" {
				answer = revisePatch
			}
			p := prepare(t, pass, answer, nil)
			before := treeDigest(t, p.project)
			publish := p.workflow.options.Publish
			seen := false
			p.workflow.options.Publish = func(input Publication) error {
				finalize := input.Finalize
				if finalize == nil {
					t.Fatal("нет общей финализации утверждения")
				}
				input.Finalize = func(stage string) ([]scenarioapply.Change, error) {
					changes, err := finalize(stage)
					if err != nil {
						return nil, err
					}
					paths := map[string]bool{}
					for _, change := range changes {
						paths[change.Path] = true
					}
					if !paths[StatePath] || !paths[PendingPath] {
						t.Fatalf("нет обеих записей: %v", paths)
					}
					if treeDigest(t, p.project) != before {
						t.Fatal("каноника опубликована раньше утверждения")
					}
					seen = true
					return nil, errors.New("отказ подготовки утверждения")
				}
				return publish(input)
			}
			if _, err := p.workflow.Apply(p.project, p.id); err == nil || !seen {
				t.Fatalf("не проверен отказ утверждения: %v", err)
			}
			if treeDigest(t, p.project) != before {
				t.Fatal("отказ изменил живой проект")
			}
			view, err := p.workflow.View(p.project)
			if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" || view.Proposal.Stale {
				t.Fatalf("повтор потерян: %+v %v", view, err)
			}
			p.workflow.options.Publish = publish
			view, err = p.workflow.Apply(p.project, p.id)
			if err != nil || view.Proposal == nil || view.Proposal.Status != "applied" {
				t.Fatalf("повтор не применился: %+v %v", view, err)
			}
			if pass == "treatment" && !view.TreatmentApproved {
				t.Fatal("пара не утверждена вместе с документами")
			}
			if pass == "revise" && view.ScenesNeedReview {
				t.Fatal("сценарий не утверждён вместе с документами")
			}
		})
	}
}

// TestCheckFixReportSharesKeepPublication отказывает после расчёта keep в копии. Сценарий,
// приёмка и отчёт сохраняются вместе, повтор с прежним keep остаётся допустимым.
func TestCheckFixReportSharesKeepPublication(t *testing.T) {
	project, w := fixProject(t)
	accept(t, project, "M02", "M03")
	workflowPath := "plan/batches/unfinished/workflow.json"
	workflowBytes := "{\n  \"shot\": \"M03\", \"stage\":\"description\",\n  \"scene_sha256\":\"" + dynvalue.ToString(fingerprints(t, project).Value("M03")) + "\", \"extra\":null\n}\n"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(project, workflowPath)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, workflowPath), []byte(workflowBytes), 0644); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, project)
	publish := w.options.Publish
	seen := false
	w.options.Publish = func(input Publication) error {
		prepare := input.Prepare
		if prepare == nil {
			t.Fatal("исправление пишет напрямую, без staging")
		}
		input.Prepare = func(stage string) ([]scenarioapply.Change, error) {
			changes, err := prepare(stage)
			if err != nil {
				return nil, err
			}
			paths := map[string]bool{}
			for _, change := range changes {
				paths[change.Path] = true
			}
			if !paths[CheckPath] || !paths["plan/production-status.json"] || !paths["plan/scenes.json"] || !paths[workflowPath] {
				t.Fatalf("нет общей публикации: %v", paths)
			}
			if treeDigest(t, project) != before {
				t.Fatal("keep записан до отчёта")
			}
			seen = true
			return nil, errors.New("отказ подготовки отчёта")
		}
		return publish(input)
	}
	input := CheckFixInput{Project: project, Issues: []int{0}, Keep: []string{"M03"}}
	if _, err := w.ApplyCheckFixes(input); err == nil || !seen {
		t.Fatalf("не проверен отказ отчёта: %v", err)
	}
	if treeDigest(t, project) != before {
		t.Fatal("отказ оставил новое состояние")
	}
	w.options.Publish = publish
	view, err := w.ApplyCheckFixes(input)
	if err != nil || view.Stale || view.Report == nil || !view.Report.Issues[0].Fixed {
		t.Fatalf("повтор с keep: %+v %v", view, err)
	}
	data, err := os.ReadFile(filepath.Join(project, workflowPath))
	if err != nil {
		t.Fatal(err)
	}
	value, parseErr := dynvalue.Parse(data)
	if parseErr != nil || dynvalue.Get(value, "scene_sha256") != fingerprints(t, project).Value("M03") || !strings.Contains(string(data), `"extra":null`) {
		t.Fatalf("пакет не перештампован вместе с keep: %s %v", data, parseErr)
	}
	states, err := production.ShotStates(project)
	if err != nil || states["M03"].State != production.StateCompleted || states["M02"].State != production.StateStale {
		t.Fatalf("состояния после keep: %+v %v", states, err)
	}
}

// TestPublishRejectsLateMediaChange меняет видео после подготовки до финального lock:
// и первый проход, и доработка обязаны обнаружить байты вне старого ExpectedHashes.
func TestPublishRejectsLateMediaChange(t *testing.T) {
	for _, pass := range []string{"treatment", "revise"} {
		t.Run(pass, func(t *testing.T) {
			result := ""
			if pass == "revise" {
				result = revisePatch
			}
			prepared := prepare(t, pass, result, nil)
			previous := beforePublish
			t.Cleanup(func() { beforePublish = previous })
			const video = "assets/shots/M01/video.mp4"
			want := workflowFiles(t, prepared.project)
			want[video] = []byte("Новая публикация другого владельца.")
			calls := 0
			beforePublish = func(root string) error {
				calls++
				return os.WriteFile(filepath.Join(root, filepath.FromSlash(video)), want[video], 0o644)
			}
			if _, err := prepared.workflow.Apply(prepared.project, prepared.id); !errors.Is(err, projectfs.ErrSnapshotChanged) || err.Error() != projectfs.ErrSnapshotChanged.Error() {
				t.Fatalf("поздняя смена видео пропущена: %v", err)
			}
			if calls != 1 || prepared.agents.starts != 1 || !maps.EqualFunc(want, workflowFiles(t, prepared.project), bytes.Equal) || scenarioapply.NewStore(prepared.localDir).Pending(prepared.project) {
				t.Fatal("повторный вызов, незавершённый журнал или изменение помимо замены видео")
			}
			view, err := prepared.workflow.View(prepared.project)
			if err != nil || view.Busy || view.Proposal == nil || view.Proposal.ID != prepared.id || view.Proposal.Status != "ready" || view.Proposal.Stale {
				t.Fatalf("потерян повтор после смены видео: %v %+v", err, view.Proposal)
			}
		})
	}
}

// TestProposalRejectsChangedPendingDuringPreparation не позволяет финализации заменить
// другое предложение: файл предложений не входит в общий снимок представлений projectfs.
func TestProposalRejectsChangedPendingDuringPreparation(t *testing.T) {
	p := prepare(t, "treatment", "", nil)
	original := beforePublish
	t.Cleanup(func() { beforePublish = original })
	var changed []byte
	beforePublish = func(string) error {
		path := pendingPath(p.project)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		changed = append(data, ' ')
		return os.WriteFile(path, changed, 0644)
	}
	if _, err := p.workflow.Apply(p.project, p.id); err == nil {
		t.Fatal("заменённое предложение затёрто")
	}
	data, _ := os.ReadFile(filepath.Join(p.project, filepath.FromSlash(PendingPath)))
	if string(data) != string(changed) {
		t.Fatal("новая запись предложения потеряна")
	}
	_, proposal := pendingProposal(readState(p.project))
	if proposal == nil || dynvalue.ToString(proposal.Value("status")) != "ready" {
		t.Fatal("предложение отмечено применённым")
	}
}

// TestProposalViewsUseFinalApproval проверяет готовые представления после применения:
// снятый пересмотр сценария должен учитываться в той же публикации, а не при следующем обновлении.
func TestProposalViewsUseFinalApproval(t *testing.T) {
	p := prepare(t, "revise", revisePatch, nil)
	state := readState(p.project)
	state.Set("needsScenesReview", true)
	if err := writeState(p.project, state); err != nil {
		t.Fatal(err)
	}
	original := runTool
	t.Cleanup(func() { runTool = original })
	runTool = func(root, name string, args []string) (tools.Result, error) {
		if name == "update_scene_views" {
			review, err := animaticfresh.ScenarioNeedsReview(root)
			if err != nil {
				return tools.Result{}, err
			}
			if review {
				return tools.Result{}, errors.New("представления ещё видят прежний пересмотр сценария")
			}
		}
		return original(root, name, args)
	}
	if _, err := p.workflow.Apply(p.project, p.id); err != nil {
		t.Fatal(err)
	}
	result, err := tools.Run(p.project, "update_scene_views", []string{"--check"})
	if err != nil || result.Code == nil || *result.Code != 0 {
		t.Fatalf("представления построены по прежнему утверждению: %+v %v", result, err)
	}
}

// TestLinkedCheckReportIsPartOfProposalPublication не теряет отметку исправления при отказе:
// доработка, утверждение и отчёт публикуются одним журналом и повторяются тем же предложением.
func TestLinkedCheckReportIsPartOfProposalPublication(t *testing.T) {
	project, w := fixProject(t)
	if _, err := w.ApproveCurrent(project); err != nil {
		t.Fatal(err)
	}
	note := "Уточнить действие по замечанию"
	view, err := w.Start(StartInput{Project: project, Pass: "revise", Note: &note, SelectedIDs: []string{"M02"}, CheckReportID: readCheck(project).doc.Value("jobId").(string), CheckIssue: new(int)})
	if err != nil {
		t.Fatal(err)
	}
	w.options.Agents.(*fakeAgents).update(func(job *AgentJob) {
		job.Status, job.ExitCode, job.Result = "completed", new(int), strings.ReplaceAll(revisePatch, "M03", "M02")
	})
	view, err = w.View(project)
	if err != nil || view.Proposal == nil {
		t.Fatalf("предложение: %+v %v", view, err)
	}
	id := view.Proposal.ID
	before := treeDigest(t, project)
	publish := w.options.Publish
	w.options.Publish = func(input Publication) error {
		finalize := input.Finalize
		if finalize == nil {
			t.Fatal("нет общей публикации")
		}
		input.Finalize = func(stage string) ([]scenarioapply.Change, error) {
			changes, err := finalize(stage)
			if err != nil {
				return nil, err
			}
			for _, change := range changes {
				if change.Path == CheckPath {
					return nil, errors.New("отказ отчёта до публикации")
				}
			}
			t.Fatal("отчёт исправления не входит в публикацию")
			return nil, nil
		}
		return publish(input)
	}
	if _, err := w.Apply(project, id); err == nil {
		t.Fatal("отказ отчёта проигнорирован")
	}
	if treeDigest(t, project) != before {
		t.Fatal("сценарий записан без отчёта")
	}
	w.options.Publish = publish
	if _, err := w.Apply(project, id); err != nil {
		t.Fatal(err)
	}
	if !readCheck(project).report().Issues[0].Fixed {
		t.Fatal("отметка исправления не опубликована")
	}
}

// TestStoryPublicationFaults запрещает замену ожидающего ответа в конце
// публикации. При отказе записи в папку предложений уже записанные документы
// и утверждения должны откатиться, а замечание остаться для повтора.
func TestStoryPublicationFaults(t *testing.T) {
	// Восстановление и повтор должны работать и без установленного Git.
	t.Setenv("PATH", t.TempDir())
	for _, pass := range []string{"story", "cast", "scenes"} {
		t.Run(pass, func(t *testing.T) {
			w, root, _, template := planProject(t)
			if _, err := w.Start(StartInput{Project: root, Pass: pass}); err != nil {
				t.Fatal(err)
			}
			answer := nightStory
			switch pass {
			case "cast":
				answer = `{"schemaVersion":1,"pass":"cast","cards":[],"bindings":{"A":{"друг":["mira"]}},"problems":[],"explanation":"Встреча"}`
			case "scenes":
				answer = dynvalue.Stringify(planAnswer(t, w.options.Agents.(*fakeAgents).inputs[0], template))
			}
			p := completeProposal(t, w, root, answer)
			if _, err := w.SaveRevisionDraft(root, p.ID, p.ID, " Сверить\nфинал "); err != nil {
				t.Fatal(err)
			}
			before := workflowFiles(t, root)
			dir := filepath.Dir(pendingPath(root))
			if err := os.Chmod(dir, 0500); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(dir, 0700)
			if f, err := os.CreateTemp(dir, "probe"); err == nil {
				f.Close()
				t.Skip("среда разрешает запись без права записи в каталог")
			}
			_, err := w.Apply(root, p.ID)
			if !errors.Is(err, os.ErrPermission) || scenarioapply.NewStore(w.options.LocalDir).Pending(root) {
				t.Fatal("ожидался полный откат после отказа записи", err)
			}
			checkChanges(t, "откат", before, root)
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			v, err := New(w.options).Apply(root, p.ID)
			if err != nil || v.Proposal == nil || v.Proposal.Status != "applied" || v.CastStage == nil || !v.CastStage.StoryApproved {
				t.Fatal("повтор", err, v.Problems)
			}
			if pass != "story" && !v.CastStage.Approved || pass == "scenes" && (!v.TreatmentApproved || v.ScenesNeedReview) {
				t.Fatal("при повторе потеряны утверждения", pass)
			}
		})
	}
}
