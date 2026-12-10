package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/animatic"
	"songframe/internal/animaticfresh"
	"songframe/internal/dynvalue"
	"songframe/internal/sceneviews"
	"songframe/internal/shoteffects"
)

// freshViewsProject добавляет синтетический итоговый MP4 и согласованное принятие к образцу.
// Для варианта с эффектом рецепт и его байты создаются напрямую, без запуска медиапроцессов.
func freshViewsProject(t *testing.T, root string, effect bool) {
	t.Helper()
	path := filepath.Join(root, "plan", "animatic", "latest", "manifest.json")
	value, ok := readJSONFile(path)
	if !ok {
		t.Fatal("нет манифеста аниматика")
	}
	manifest := value.(*dynvalue.Object)
	video := []byte("Синтетическая полная сборка.")
	if err := os.WriteFile(filepath.Join(root, "plan", "animatic", "latest", dynvalue.ToString(manifest.Value("video_file"))), video, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest.Set("video_sha256", digestText(video))
	if effect {
		raw, ok := readJSONFile(filepath.Join(root, "assets", "shots", "M01", "manifest.json"))
		if !ok {
			t.Fatal("нет комплекта")
		}
		edit := dynvalue.Get(raw, "accepted_edit")
		clean := "assets/shots/M01/" + dynvalue.ToString(dynvalue.GetPath(edit, "video", "path"))
		output := "assets/effects/M01/video-synthetic.mp4"
		effectVideo := []byte("Синтетический ролик эффекта.")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, output)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, output), effectVideo, 0o644); err != nil {
			t.Fatal(err)
		}
		steps, err := shoteffects.Apply([]shoteffects.Step{{Effect: "grain"}})
		if err != nil {
			t.Fatal(err)
		}
		recipe := shoteffects.Recipe{
			SchemaVersion: shoteffects.SchemaVersion, Shot: "M01",
			Source: shoteffects.File{Path: clean, SHA256: dynvalue.ToString(dynvalue.GetPath(edit, "video", "sha256"))},
			Steps:  steps, FPS: int64(dynvalue.ToNumber(dynvalue.Get(edit, "fps"))), Frames: int(dynvalue.ToNumber(dynvalue.Get(edit, "frames"))),
			Output: shoteffects.File{Path: output, SHA256: digestText(effectVideo)},
		}
		encoded, err := json.Marshal(recipe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "assets", "effects", "M01", "recipe.json"), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		sources := manifest.Value("source_hashes").(*dynvalue.Object)
		sources.Delete(clean)
		sources.Set(output, digestText(effectVideo))
		for _, raw := range arrayItems(manifest.Value("shots")) {
			shot := raw.(*dynvalue.Object)
			if shot.Value("id") == "M01" {
				shot.Set("path", output)
				shot.Set("sha256", digestText(effectVideo))
			}
		}
		if selected, err := shoteffects.MontageVideo(root, "M01"); err != nil || !selected.Effect {
			t.Fatalf("эффект не выбран: %+v, %v", selected, err)
		}
	}
	if err := os.WriteFile(path, jsonBytes(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, ok := readJSONFile(filepath.Join(root, "plan", "production-status.json"))
	if !ok {
		t.Fatal("нет статуса")
	}
	state := raw.(*dynvalue.Object)
	state.Set("current_animatic_status", "approved")
	approved := dynvalue.NewObject()
	approved.Set("video_sha256", manifest.Value("video_sha256"))
	state.Set("approved_animatic", approved)
	if err := os.WriteFile(filepath.Join(root, "plan", "production-status.json"), jsonBytes(state), 0o644); err != nil {
		t.Fatal(err)
	}
	if view, err := animatic.ViewAnimatic(root); err != nil || view.Built == nil || !view.Built.Fresh || !view.Approval.Current {
		t.Fatalf("контроль свежей сборки: %+v, %v", view, err)
	}
}

// TestPublishStateOnlyKeepsFreshRoadmap проверяет настоящий Apply с полным снимком: чистая
// правка состояния сохраняет свежесть и приёмку аниматика с треком и с выбранным эффектом.
func TestPublishStateOnlyKeepsFreshRoadmap(t *testing.T) {
	for _, effect := range []bool{false, true} {
		name := "трек"
		if effect {
			name = "трек и эффект"
		}
		t.Run(name, func(t *testing.T) {
			root := sampleProject(t)
			freshViewsProject(t, root, effect)
			agents := &fakeAgents{}
			workflow := New(Options{LocalDir: t.TempDir(), Agents: agents})
			if _, err := workflow.ApproveCurrent(root); err != nil {
				t.Fatal(err)
			}
			note := "Уточнить состояние"
			view, err := workflow.Start(StartInput{Project: root, Pass: "revise", Note: &note, SelectedIDs: []string{"M03"}})
			if err != nil {
				t.Fatal(err)
			}
			agents.update(func(job *AgentJob) {
				job.Status, job.ExitCode, job.Result = "completed", new(int), `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M03","state_changes":{"after":{"boat":{"dirt":"сухая палуба"}}}}]}`
			})
			view, err = workflow.View(root)
			if err != nil || view.Proposal == nil || view.Proposal.Status != "ready" {
				t.Fatalf("предложение: %+v, %v", view.Proposal, err)
			}
			if _, err := workflow.Apply(root, view.Proposal.ID); err != nil {
				t.Fatal(err)
			}
			roadmap, err := os.ReadFile(filepath.Join(root, "ROADMAP.md"))
			if err != nil || !strings.Contains(string(roadmap), "Полная сборка принята.") {
				t.Fatalf("ложное устаревание ROADMAP: %v\n%s", err, roadmap)
			}
			if view, err := animatic.ViewAnimatic(root); err != nil || !view.Approval.Current {
				t.Fatalf("UI потерял приёмку: %+v, %v", view, err)
			}
		})
	}
}

// TestRoadmapUsesScenarioReview меняет начальное состояние после утверждения пары:
// тот же признак пересмотра, которым UI блокирует актуальную приёмку, действует в ROADMAP.
func TestRoadmapUsesScenarioReview(t *testing.T) {
	root := sampleProject(t)
	freshViewsProject(t, root, false)
	workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	if _, err := workflow.ApproveCurrent(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "plan", "cast.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	value, err := dynvalue.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	entities := arrayItems(dynvalue.Get(value, "entities"))
	entity := entities[0].(*dynvalue.Object)
	initial := dynvalue.Spread(entity.Value("initial_state"))
	initial.Set("dirt", "проверочное состояние")
	entity.Set("initial_state", initial)
	if err := os.WriteFile(path, jsonBytes(value), 0o644); err != nil {
		t.Fatal(err)
	}
	if view, err := workflow.View(root); err != nil || !view.ScenesNeedReview {
		t.Fatalf("UI не требует пересмотра: %+v, %v", view, err)
	}
	if review, err := animaticfresh.ScenarioNeedsReview(root); err != nil || !review {
		t.Fatalf("общая проверка: %v, %v", review, err)
	}
	if _, err := sceneviews.Update(root, false); err != nil {
		t.Fatal(err)
	}
	roadmap, err := os.ReadFile(filepath.Join(root, "ROADMAP.md"))
	if err != nil || strings.Contains(string(roadmap), "Полная сборка принята.") || !strings.Contains(string(roadmap), "Сборка устарела") {
		t.Fatalf("ROADMAP не учитывает пересмотр: %v\n%s", err, roadmap)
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
			var current string
			beforePublish = func(root string) error {
				if err := os.WriteFile(filepath.Join(root, "assets", "shots", "M01", "video.mp4"), []byte("Новая публикация другого владельца."), 0o644); err != nil {
					return err
				}
				current = treeDigest(t, root)
				return nil
			}
			if _, err := prepared.workflow.Apply(prepared.project, prepared.id); err == nil || !strings.Contains(err.Error(), "Проект изменился") {
				t.Fatalf("поздняя смена видео пропущена: %v", err)
			}
			if current == "" || treeDigest(t, prepared.project) != current {
				t.Fatal("поздний Apply изменил новое состояние")
			}
		})
	}
}

// TestScenarioReviewMatchesSavedInputSet сравнивает читающий предикат с действующим UI:
// исчезнувший референс и лишний путь снимают утверждение, декоративная обложка его не меняет.
func TestScenarioReviewMatchesSavedInputSet(t *testing.T) {
	for _, name := range []string{"нет референса", "лишний путь утверждения", "обложка и время"} {
		t.Run(name, func(t *testing.T) {
			root := sampleProject(t)
			workflow := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
			if _, err := workflow.ApproveCurrent(root); err != nil {
				t.Fatal(err)
			}
			if review, err := animaticfresh.ScenarioNeedsReview(root); err != nil || review {
				t.Fatalf("исходный контроль: %v, %v", review, err)
			}
			switch name {
			case "нет референса":
				if err := os.Remove(filepath.Join(root, "source", "heroes", "lev.png")); err != nil {
					t.Fatal(err)
				}
			case "лишний путь утверждения":
				state := readState(root)
				state.Value("approval").(*dynvalue.Object).Set("source/undeclared.png", nil)
				if err := writeState(root, state); err != nil {
					t.Fatal(err)
				}
			case "обложка и время":
				path := filepath.Join(root, "source", "manifest.json")
				raw, ok := readJSONFile(path)
				if !ok {
					t.Fatal("нет описи")
				}
				manifest := raw.(*dynvalue.Object)
				manifest.Set("cover", "другая декоративная обложка")
				manifest.Set("updated_at", "другое время")
				if err := os.WriteFile(path, jsonBytes(manifest), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			view, err := workflow.View(root)
			if err != nil {
				t.Fatal(err)
			}
			review, err := animaticfresh.ScenarioNeedsReview(root)
			want := name != "обложка и время"
			if err != nil || review != view.ScenesNeedReview || review != want {
				t.Fatalf("UI=%v, представления=%v, ожидается=%v, ошибка=%v", view.ScenesNeedReview, review, want, err)
			}
		})
	}
}
