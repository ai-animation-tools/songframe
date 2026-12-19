package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/covergen"
	"songframe/internal/mediatest"
	"songframe/internal/referenceimage"
)

// TestReferenceAttachAttemptView проходит настоящий Attach: текущий ракурс редактора
// не переименовывает полученный вид. Исполнитель пишет только встроенный тестовый PNG.
func TestReferenceAttachAttemptView(t *testing.T) {
	root := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("plan/project.json", `{"generation":{"image":{"provider":"codex","provider_selected":true}}}`)
	put("source/manifest.json", `{"schema_version":1,"kinds":[{"id":"prop","label":"Предмет","dir":"props"}],"references":[]}`)
	put("plan/cast.json", `{"schema_version":1,"entities":[{"id":"world","kind":"world","name":"Мир","short_name":"Мир","role":"Обстановка","appearance":"Свет","images":[],"initial_state":{}},{"id":"marker","kind":"prop","name":"Метка","short_name":"Метка","role":"Ориентир","appearance":"Круг","images":[],"initial_state":{}}],"properties":{"world":[],"prop":[]}}`)
	generator := covergen.New(covergen.Options{Reference: true, AssertSelection: func(string) error { return nil }, ReadImage: covergen.ReadImage, Prepare: func(_ context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
		return &covergen.Candidate{Provider: "codex", RequestSha: "synthetic-request", Generate: func(context.Context, bool) (string, error) {
			path := filepath.Join(input.WorkDir, "original.png")
			return path, os.WriteFile(path, mediatest.BuiltinPNG, 0644)
		}}, nil
	}})
	t.Cleanup(func() { _ = generator.Shutdown() })
	session, err := generator.Create(root, "Предмет спереди", &referenceimage.GenerationInput{Images: []referenceimage.InputImage{}, View: "front"})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := generator.Prepare(session.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generator.Generate(session.ID, *prepared.RequestSha, &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, err := generator.View(session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status == covergen.StatusReady {
			break
		}
		if current.Status != covergen.StatusGenerating || time.Now().After(deadline) {
			t.Fatalf("подставная генерация: %+v", current)
		}
		time.Sleep(time.Millisecond)
	}
	service := NewReferenceImagesService(generator, nil)
	for pass := 0; pass < 2; pass++ {
		if err := service.Attach(session.ID, "marker", "side"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "source", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		References []struct {
			Files []struct {
				View string `json:"view"`
			} `json:"files"`
		} `json:"references"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.References) != 1 || len(manifest.References[0].Files) != 1 || manifest.References[0].Files[0].View != "front" {
		t.Fatal("Attach использовал ракурс редактора или продублировал оригинал")
	}
}
