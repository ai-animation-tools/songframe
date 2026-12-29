package scenarioworkflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/animatic"
	"songframe/internal/animaticfresh"
	"songframe/internal/cast"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/scenarioapply"
	"songframe/internal/scenesave"
	"songframe/internal/sceneviews"
	"songframe/internal/shoteffects"
)

// freshViewsProject добавляет синтетический итоговый MP4 к образцу.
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
	golden.ExpectUnchanged(t, filepath.Dir(path))
	requireFreshAnimatic(t, root)
}

// requireFreshAnimatic сверяет самостоятельную пробу по фактическим входам до и после правки.
func requireFreshAnimatic(t *testing.T, root string) {
	t.Helper()
	if view, err := animatic.ViewAnimatic(root); err != nil || view.Built == nil || !view.Built.Fresh {
		t.Fatalf("ожидалась свежая сборка: %v, %v", view.Problems, err)
	}
}

// checkSampleRoadmap сверяет готовность двух снятых планов образца независимо от пробы.
func checkSampleRoadmap(t *testing.T, root, summary, status string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "ROADMAP.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, summary) || strings.Contains(text, "Полная сборка") || strings.Contains(text, "Сборка устарела") {
		t.Fatalf("неверная сводка готовности:\n%s", text)
	}
	for _, id := range []string{"M01", "M02"} {
		_, row, found := strings.Cut(text, "| **"+id+"** |")
		line, _, _ := strings.Cut(row, "\n")
		if !found || !strings.Contains(line, "| **"+status+"** |") {
			t.Fatalf("для %s ожидалось «%s», строка: %s", id, status, line)
		}
	}
}

// TestPublishStateOnlyKeepsFreshAnimatic применяет правку состояния M03.
// Она не меняет входы сборки с треком или с эффектом и не затрагивает принятые M01 и M02.
func TestPublishStateOnlyKeepsFreshAnimatic(t *testing.T) {
	for _, effect := range []bool{false, true} {
		name := "трек"
		if effect {
			name = "трек и эффект"
		}
		t.Run(name, func(t *testing.T) {
			root := sampleProject(t)
			freshViewsProject(t, root, effect)
			workflow, agents := revisionRunner(t, root)
			view := finishRevision(t, workflow, agents, root, "M03", `{"schemaVersion":1,"pass":"revise","patches":[{"id":"M03","state_changes":{"after":{"boat":{"dirt":"сухая палуба"}}}}]}`, nil)
			if view.Proposal.Status != "ready" {
				t.Fatalf("предложение: %+v", view.Proposal)
			}
			if _, err := workflow.Apply(root, view.Proposal.ID); err != nil {
				t.Fatal(err)
			}
			shot := revisionShot(revisionScenes(t, root), "M03")
			if dynvalue.GetPath(shot, "state_changes", "after", "boat", "dirt") != "сухая палуба" {
				t.Fatal("правка M03 не применена")
			}
			requireFreshAnimatic(t, root)
			checkSampleRoadmap(t, root, "Всего 5 планов; готовы 2.", "Готово")
		})
	}
}

// TestWorldChangeRequiresReview сохраняет новое состояние мира с выбором «Переснять».
// Пересмотр сценария и потеря готовности планов отражаются каждый в своём представлении.
func TestWorldChangeRequiresReview(t *testing.T) {
	root := sampleProject(t)
	freshViewsProject(t, root, false)
	workflow, _ := revisionRunner(t, root)
	value := cast.Read(root).Value
	for _, entity := range arrayItems(dynvalue.Get(value, "entities")) {
		if dynvalue.Get(entity, "kind") == "world" {
			dynvalue.Get(entity, "initial_state").(*dynvalue.Object).Set("weather", "дождь")
		}
	}
	saver := scenesave.Saver{Journal: scenarioapply.NewStore(workflow.options.LocalDir)}
	impact, err := saver.CastSaveImpact(root, value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saver.SaveCastKeeping(root, value, nil, impact.ProductionVersion); err != nil {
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
	checkSampleRoadmap(t, root, "Всего 5 планов; готовы 0.", "Постановка изменена")
	requireFreshAnimatic(t, root)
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

// TestFullApprovalSnapshot открывает утверждение, привязанное ко всем
// материалам. Без основания для пересмотра файлы не должны меняться.
func TestFullApprovalSnapshot(t *testing.T) {
	root := sampleProject(t)
	w := New(Options{LocalDir: t.TempDir(), Agents: &fakeAgents{}})
	saveOutline(t, w, root, "Праздник у воды", "Друг зажигает фонарь.")
	bindFriend(t, w, root, "lev")
	if err := w.approveStory(root); err != nil {
		t.Fatal(err)
	}
	c, err := w.readCastInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	state := readState(root)
	full := c.story.approval()
	full.set("cast", documentDigest(c.cards))
	full.set("bindings", documentDigest(dynvalue.GetPath(c.story.current.scenes, "story", "bindings")))
	full.set("castImages", documentDigest(c.images))
	state.Set("castApproval", full.object())
	in, err := readInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	files := newHashes()
	for _, key := range in.hashes.keys {
		if strings.HasPrefix(key, "source/") || key == "plan/audio/timing.json" || key == "plan/cast.json" {
			files.set(key, in.hashes.values[key])
		}
	}
	files.set(partsKey, in.approval.values[partsKey])
	state.Set("approval", files.object())
	plans := scenesApproval(in)
	plans.Set("hashes", files.object())
	plans.Set("extra", "пометка автора")
	state.Set("scenesApproval", plans)
	if err := writeState(root, state); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, root)
	view, err := w.View(root)
	if err != nil || !view.TreatmentApproved || view.ScenesNeedReview || view.CastStage == nil || !view.CastStage.Approved {
		t.Fatal("не признано точное совпадение", err)
	}
	if review, err := animaticfresh.ScenarioNeedsReview(root); err != nil || review || treeDigest(t, root) != before {
		t.Fatal("ошибка чтения полного снимка", review, err)
	}

	// Внешняя правка состояния до первого сохранения вида не даёт
	// основания приписывать этому состоянию прежнее решение автора.
	original := cast.Read(root).Value
	for _, stale := range []bool{false, true} {
		copy := filepath.Join(t.TempDir(), "Новая папка")
		if err := os.CopyFS(copy, os.DirFS(root)); err != nil {
			t.Fatal(err)
		}
		cards := dynvalue.DeepClone(original)
		if stale {
			castEntities(cards)["lev"].Value("initial_state").(*dynvalue.Object).Set("position", "у выхода")
			if err := projectfs.WriteJSON(cast.Path(copy), cards); err != nil {
				t.Fatal(err)
			}
		}
		castEntities(cards)["lev"].Set("images", stringArray([]string{"heroes/mira.png"}))
		saveCastDraft(t, w, copy, cards)
		current, err := New(w.options).View(copy)
		if err != nil || current.TreatmentApproved == stale || current.ScenesNeedReview != stale || current.CastStage == nil || current.CastStage.Approved == stale {
			t.Fatal("неверный перенос решения", stale, err, current.Problems)
		}
		saved := readApprovals(copy)
		if dynvalue.GetPath(saved, "scenesApproval", "extra") != "пометка автора" || dynvalue.GetPath(saved, "scenesApproval", "sceneHash") != plans.Value("sceneHash") || stale && !deepEqual(state, saved) {
			t.Fatal("изменились данные решения", stale)
		}
		if review, err := animaticfresh.ScenarioNeedsReview(copy); err != nil || review != stale {
			t.Fatal("пересмотр", review, err)
		}
	}
}
