package covergen_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/covergen"
	"songframe/internal/mediaproviders"
	"songframe/internal/referenceimage"
)

// TestReferenceAttemptView закрепляет ракурс запроса на всём пути до принятия оригинала.
// Исполнитель пишет синтетический PNG средствами Go, внешних программ нет.
func TestReferenceAttemptView(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, filepath.Join(root, "plan"))
	originalJSON(t, filepath.Join(root, "plan", "project.json"), map[string]any{"generation": map[string]any{"image": map[string]any{"provider": "test-view", "provider_selected": true}}})
	t.Cleanup(mediaproviders.Register("test-view", mediaproviders.Info{Title: "Подставное изображение", Kinds: []string{"image"}}))
	generator := covergen.New(covergen.Options{Reference: true, AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage, Prepare: func(_ context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
		return &covergen.Candidate{Provider: "test-view", RequestSha: "request", Generate: func(context.Context, bool) (string, error) {
			target := filepath.Join(input.WorkDir, "original.png")
			return target, originalPNG(target)
		}}, nil
	}})
	t.Cleanup(func() { _ = generator.Shutdown() })
	input := &referenceimage.GenerationInput{Images: []referenceimage.InputImage{}, View: "front"}
	session, err := generator.Create(root, "Предмет спереди", input)
	if err != nil {
		t.Fatal(err)
	}
	input.View = "side"
	prepared, err := generator.Prepare(session.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = generator.Generate(session.ID, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, err := generator.View(session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status != covergen.StatusGenerating {
			if current.Status != covergen.StatusReady {
				t.Fatalf("генерация: %+v", current)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("не завершилась подставная генерация")
		}
		time.Sleep(time.Millisecond)
	}
	result, err := generator.AcceptReference(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.View != "front" {
		t.Fatalf("ракурс редактора подменил попытку: %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(root, "plan", "reference-images", session.ID, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("нет квитанции")
	}
}
