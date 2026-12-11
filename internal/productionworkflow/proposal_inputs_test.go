package productionworkflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
)

// inputProposal готовит только снимок и запись без исполнения агента или обработки медиа.
func inputProposal(t *testing.T, run *goldenRun, shot string) *Stored {
	t.Helper()
	p, err := run.workflow.prepare(StartInput{Project: run.project, Shot: shot, Action: "prepare"})
	if err != nil {
		t.Fatal(err)
	}
	stored := &Stored{Tree: dynvalue.NewObject()}
	stored.Tree.Set("proposal", proposalTree("input-proposal", "", "description", ""))
	stored.Proposal().Set("status", "ready")
	stored.Proposal().Set("after", dynvalue.NewObject())
	stored.Tree.Set("packageDir", nil)
	stored.Tree.Set("target", p.target)
	stored.Tree.Set("hashes", p.hashes)
	stored.Tree.Set("rules", p.context.RulesFor("description").Tree())
	return stored
}

// TestProposalSchemesAndNeighbourInputs проверяет отсутствие/появление схемы, изменение
// геометрии и video/manifest соседа. Цвет редактора не меняет значимую проекцию.
func TestProposalSchemesAndNeighbourInputs(t *testing.T) {
	run := ownRun(t)
	path := filepath.Join(run.project, "plan", "schemes.json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	stored := inputProposal(t, run, "M02")
	check := func(want bool) {
		t.Helper()
		same, err := run.workflow.sameSnapshot(run.project, "M02", stored)
		if err != nil || same != want {
			t.Fatalf("совпадение %v, ожидалось %v: %v", same, want, err)
		}
	}
	check(true)
	scheme := `{"schemes":[{"id":"s1","location":"pier","title":"Причал","objects":[{"id":"o1","name":"Настил","shape":{"type":"rect","center":[0,15],"size":[20,4]},"height":1,"color":"#795548"}]}]}`
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, scheme)
	check(false)
	stored = inputProposal(t, run, "M02")
	check(true)
	write(path, strings.Replace(scheme, "#795548", "#112233", 1))
	check(true)
	write(path, strings.Replace(scheme, "[20,4]", "[21,4]", 1))
	check(false)
	write(path, scheme)
	folder := filepath.Join(run.project, "assets", "shots", "M01")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	stored = inputProposal(t, run, "M02")
	check(true)
	write(filepath.Join(folder, "video.mp4"), "синтетическое принятое видео")
	write(filepath.Join(folder, "manifest.json"), `{"synthetic":true}`)
	check(false)
	stored = inputProposal(t, run, "M02")
	check(true)
	write(filepath.Join(folder, "video.mp4"), "другие байты принятого видео")
	check(false)
	stored = inputProposal(t, run, "M02")
	check(true)
	write(filepath.Join(folder, "manifest.json"), `{"synthetic":"новая приёмка"}`)
	check(false)
	if err := run.workflow.store.Write(run.project, "M02", stored); err != nil {
		t.Fatal(err)
	}
	if _, err := run.workflow.Apply(context.Background(), run.project, "M02", "", stored.ID()); err == nil {
		t.Fatal("Apply пропустил устаревшие входы")
	}
}

// TestProposalLocalLookIdentity использует тестового провайдера: замена ready на ready
// с другим ID, отвязка и смена модели устаревают без нового списка или capabilities.
func TestProposalLocalLookIdentity(t *testing.T) {
	run := ownRun(t)
	workflow, service, store := looksWorkflow(t, run, looksCaps)
	bindLook(t, run, service, store, "mira", "look-1", "Образ", true)
	if _, err := workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M02", Action: "prepare"}); err != nil {
		t.Fatal(err)
	}
	stored := workflow.store.Read(run.project, "M02")
	check := func(want bool) {
		t.Helper()
		same, err := workflow.sameSnapshot(run.project, "M02", stored)
		if err != nil || same != want {
			t.Fatalf("совпадение %v, ожидалось %v: %v", same, want, err)
		}
	}
	check(true)
	settings := filepath.Join(run.project, "plan", "project.json")
	original, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(original)
	if err != nil {
		t.Fatal(err)
	}
	dynvalue.GetPath(value, "generation", "video").(*dynvalue.Object).Set("model", "другая-модель")
	if err := os.WriteFile(settings, []byte(dynvalue.Stringify(value)), 0o600); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := os.WriteFile(settings, original, 0o600); err != nil {
		t.Fatal(err)
	}
	check(true)
	lists := len(service.Calls("list_looks"))
	store.AddLook(mediatest.ID, mediatest.DefaultAccount, mediaapi.SavedLook{ID: "look-2", Name: "Другой образ"})
	bindLook(t, run, service, store, "mira", "look-2", "Другой образ", true)
	check(false)
	if len(service.Calls("list_looks")) != lists {
		t.Fatal("сверка запросила библиотеку")
	}
	// Новый экземпляр того же владельца читает проект и локальную библиотеку, не снимок себя.
	fresh := New(workflow.options)
	if same, err := fresh.sameSnapshot(run.project, "M02", stored); err != nil || same {
		t.Fatalf("повторное открытие: %v %v", same, err)
	}
}

// TestProposalModeSurvivesFreshnessCheck проверяет модель выбранного нового способа,
// даже когда прежнего пакета нет: повторное чтение не возвращает способ по умолчанию.
func TestProposalModeSurvivesFreshnessCheck(t *testing.T) {
	run := ownRun(t)
	workflow := refsWorkflow(t, run)
	if _, err := workflow.Start(context.Background(), StartInput{Project: run.project, Shot: "M02", Action: "prepare", Method: methodReferences}); err != nil {
		t.Fatal(err)
	}
	stored := workflow.store.Read(run.project, "M02")
	if !stored.Rules().References {
		t.Fatal("способ не сохранён")
	}
	fresh := New(workflow.options)
	if same, err := fresh.sameSnapshot(run.project, "M02", stored); err != nil || !same {
		t.Fatalf("выбранный способ потерян: %v %v", same, err)
	}
	answer := refsAnswer("9", refItem("R01", "place", "boat", refsBoat)+","+refItem("R02", "entity", "mira", refsMira))
	if view := refsFinish(t, run, workflow, "M02", answer); view.PackageDir == nil || workflow.store.Read(run.project, "M02").Status() != "applied" {
		t.Fatal("финальная граница потеряла способ предложения")
	}
}
