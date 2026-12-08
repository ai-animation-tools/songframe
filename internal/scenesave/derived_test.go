package scenesave

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/scenario"
)

// derivedCase — копия проекта эталона статуса name: принятые M01 и M02 и принятый производный от
// M01 план M03 (квитанция комплекта или подтверждение source_review). Изображения кастинга
// создаются для записи кастинга: эталон статуса их не содержит.
func derivedCase(t *testing.T, name string) string {
	t.Helper()
	for _, item := range golden.Load(t, "status") {
		if item.Name != name {
			continue
		}
		project := item.CopyProject(t)
		path := filepath.Join(project, "source", "heroes", "mira.png")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
		return project
	}
	t.Fatalf("нет случая %s", name)
	return ""
}

// editSourceAction — черновик реестра, где у M01 изменено «Действие»: отпечаток M01 меняется,
// M03 попадает в затронутые как производный. Эталон статуса хранит части без границ и состава,
// а сохранение сценария их требует: черновик получает одну часть на весь реестр (границы и состав
// части в отпечаток не входят).
func editSourceAction(t *testing.T, project string) any {
	t.Helper()
	registry := readScenes(t, project)
	end := 0.0
	for _, scene := range registry["scenes"].([]any) {
		end = max(end, scene.(map[string]any)["end_frame_exclusive"].(float64))
		if scene.(map[string]any)["id"] == "M01" {
			scene.(map[string]any)["action"] = dynvalue.ToString(scene.(map[string]any)["action"]) + " Правка."
		}
	}
	for _, part := range registry["sequences"].([]any) {
		part.(map[string]any)["start"] = 0
		part.(map[string]any)["end"] = end / registry["fps"].(float64)
		part.(map[string]any)["entities"] = []any{}
	}
	raw, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := dynvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return draft
}

// acceptanceOf — принятие и причины по сохранённым файлам проекта.
func acceptanceOf(t *testing.T, project string) acceptance.Result {
	t.Helper()
	scenes, ok := dynvalue.ReadJSONFile(filepath.Join(project, "plan", "scenes.json"))
	if !ok {
		t.Fatal("plan/scenes.json не читается")
	}
	result, err := acceptance.Compute(project, scenes)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// sourceReview — shots.<id>.source_review из plan/production-status.json или nil.
func sourceReview(t *testing.T, project, id string) *dynvalue.Object {
	t.Helper()
	status, _ := dynvalue.ReadJSONFile(filepath.Join(project, statusPath))
	review, _ := dynvalue.AsObject(dynvalue.GetPath(status, "shots", id, "source_review"))
	return review
}

// TestKeepDerivedWithSource: производный план, оставленный принятым вместе с источником, остаётся
// принятым после сохранения сценария и кастинга — подтверждение source_review переходит на новый
// отпечаток источника, квитанция комплекта не меняется. Оставленный без своего производного
// источник делает производный план устаревшим по источнику, как и раньше.
func TestKeepDerivedWithSource(t *testing.T) {
	saves := map[string]func(t *testing.T, project string, keep []string){
		"сценарий": func(t *testing.T, project string, keep []string) {
			if _, err := SaveScenesKeeping(project, editSourceAction(t, project), keep); err != nil {
				t.Fatal(err)
			}
		},
		"кастинг": func(t *testing.T, project string, keep []string) {
			// Мир относится ко всем планам: M01 и M03 попадают в выбор.
			document := readCastDocument(t, project)
			setInitialState(t, document, "world", map[string]any{"time_of_day": "ночь"})
			if _, err := SaveCastKeeping(project, castInput(t, document), keep); err != nil {
				t.Fatal(err)
			}
		},
	}
	for _, name := range []string{"mini-complete", "mini-derived-review-ok"} {
		for label, save := range saves {
			t.Run(name+"/"+label, func(t *testing.T) {
				project := derivedCase(t, name)
				if got := acceptanceOf(t, project).Accepted["M03"]; got != acceptance.Completed {
					t.Fatalf("до правки M03 = %q", got)
				}
				manifest := readBytes(t, project, "assets/shots/M03/manifest.json")
				before := sourceReview(t, project, "M03")
				save(t, project, []string{"M01", "M03"})
				result := acceptanceOf(t, project)
				if result.Accepted["M01"] != acceptance.Completed || result.Accepted["M03"] != acceptance.Completed {
					t.Fatalf("после правки M01 = %q, M03 = %q (%q)", result.Accepted["M01"], result.Accepted["M03"], result.Reasons["M03"])
				}
				if !bytes.Equal(manifest, readBytes(t, project, "assets/shots/M03/manifest.json")) {
					t.Fatal("квитанция комплекта M03 изменилась")
				}
				review := sourceReview(t, project, "M03")
				if review == nil || review.Value("source_scene_sha256") != current(t, project, "M01") {
					t.Fatalf("source_review M03 = %v", review)
				}
				if before != nil {
					for _, key := range []string{"source_shot", "source_accepted_video_sha256", "accepted_video_sha256"} {
						if review.Value(key) != before.Value(key) {
							t.Fatalf("source_review.%s изменился", key)
						}
					}
				}
			})
			t.Run(name+"/"+label+"/источник без производного", func(t *testing.T) {
				project := derivedCase(t, name)
				save(t, project, []string{"M01"})
				result := acceptanceOf(t, project)
				// В кастинге мир меняет и собственную постановку M03: он устаревает по ней, а не по источнику.
				reason := acceptance.SourceChanged
				if label == "кастинг" {
					reason = acceptance.SceneChanged
				}
				if result.Accepted["M01"] != acceptance.Completed || result.Accepted["M03"] != acceptance.Stale || result.Reasons["M03"] != reason {
					t.Fatalf("M01 = %q, M03 = %q (%q)", result.Accepted["M01"], result.Accepted["M03"], result.Reasons["M03"])
				}
			})
		}
	}
}

// TestImpactNothingToKeep: оценка сохранения отмечает план с производством, которому перенос
// ничего не даст (принятие записано по другой постановке, пакетов по прежней нет), и производный
// от него план — он потеряет источник; план без связи со свежим принятием не отмечается.
func TestImpactNothingToKeep(t *testing.T) {
	project := derivedCase(t, "mini-complete")
	if err := writeAcceptedFingerprints(project, []string{"M01"}, map[string]string{"M01": "0000000000000000000000000000000000000000000000000000000000000000"}, nil); err != nil {
		t.Fatal(err)
	}
	impact, err := SaveImpact(project, editSourceAction(t, project))
	if err != nil {
		t.Fatal(err)
	}
	marked := []string{}
	for _, shot := range impact.Shots {
		if shot.NothingToKeep {
			marked = append(marked, shot.ID)
		}
	}
	if !slices.Equal(marked, []string{"M01", "M03"}) {
		t.Fatalf("переносить нечего у %v", marked)
	}
}

// TestDerivedStaleBySourceStaysStale: производный план, устаревший по источнику ещё до правки
// (ролик источника сменился после квитанции или подтверждения, свой ролик сменился после
// подтверждения, подтверждение повреждено), выбора не получает, а сохранение с «оставить
// принятым» его не оживляет и подтверждения не пишет.
func TestDerivedStaleBySourceStaysStale(t *testing.T) {
	for _, name := range []string{"mini-derived-source-changed", "mini-derived-review-source-changed", "mini-derived-review-own-changed", "mini-derived-review-invalid"} {
		t.Run(name, func(t *testing.T) {
			project := derivedCase(t, name)
			if got := acceptanceOf(t, project); got.Accepted["M03"] != acceptance.Stale || got.Reasons["M03"] == acceptance.SceneChanged {
				t.Fatalf("до правки M03 = %q (%q)", got.Accepted["M03"], got.Reasons["M03"])
			}
			draft := editSourceAction(t, project)
			impact, err := SaveImpact(project, dynvalue.DeepClone(draft))
			if err != nil {
				t.Fatal(err)
			}
			for _, shot := range impact.Shots {
				if shot.ID == "M03" && !shot.NothingToKeep {
					t.Fatal("M03 получил выбор, хотя устарел по источнику до правки")
				}
			}
			before := readBytes(t, project, "plan/production-status.json")
			review := sourceReview(t, project, "M03")
			if _, err := SaveScenesKeeping(project, draft, []string{"M01", "M03"}); err != nil {
				t.Fatal(err)
			}
			if got := acceptanceOf(t, project).Accepted["M03"]; got != acceptance.Stale {
				t.Fatalf("после правки M03 = %q", got)
			}
			after := sourceReview(t, project, "M03")
			if (review == nil) != (after == nil) || review != nil && dynvalue.Stringify(review) != dynvalue.Stringify(after) {
				t.Fatalf("source_review M03 изменился: %s → %s", dynvalue.Stringify(review), dynvalue.Stringify(after))
			}
			if bytes.Equal(before, readBytes(t, project, "plan/production-status.json")) {
				t.Fatal("принятие M01 не перенесено")
			}
		})
	}
}

// TestKeepDerivedRetryAfterFailure: прежняя попытка сохранения перенесла принятие источника и упала
// до записи реестра. Оценка повтора не называет источник устаревшим, а повтор с другим выбором
// (теперь и производный план) пишет подтверждение, хотя принятие источника уже на новом отпечатке.
func TestKeepDerivedRetryAfterFailure(t *testing.T) {
	project := derivedCase(t, "mini-complete")
	draft := editSourceAction(t, project)
	prepared, err := scenario.PrepareScenes(project, dynvalue.DeepClone(draft))
	if err != nil {
		t.Fatal(err)
	}
	next, _ := fingerprintsOf(project, prepared).Value("M01").(string)
	// Так оставляет статус первая попытка с keep [M01], упавшая на записи реестра.
	if err := writeAcceptedFingerprints(project, []string{"M01"}, map[string]string{"M01": next}, nil); err != nil {
		t.Fatal(err)
	}
	impact, err := SaveImpact(project, dynvalue.DeepClone(draft))
	if err != nil {
		t.Fatal(err)
	}
	for _, shot := range impact.Shots {
		if shot.ID == "M01" && (shot.NothingToKeep || shot.AcceptanceLost) {
			t.Fatalf("M01 после сбоя: %+v", shot)
		}
	}
	if _, err := SaveScenesKeeping(project, draft, []string{"M01", "M03"}); err != nil {
		t.Fatal(err)
	}
	result := acceptanceOf(t, project)
	if result.Accepted["M01"] != acceptance.Completed || result.Accepted["M03"] != acceptance.Completed {
		t.Fatalf("после повтора M01 = %q, M03 = %q (%q)", result.Accepted["M01"], result.Accepted["M03"], result.Reasons["M03"])
	}
}

// TestKeepDerivedImpactAfterFailure: прежняя попытка с выбором «оставить M01 и M03» перенесла принятие
// M01 и подтверждение M03 и упала до записи реестра. Оценка повтора не называет M03 устаревшим:
// сохранение вернёт его принятым.
func TestKeepDerivedImpactAfterFailure(t *testing.T) {
	for _, name := range []string{"mini-complete", "mini-derived-review-ok"} {
		t.Run(name, func(t *testing.T) {
			project := derivedCase(t, name)
			draft := editSourceAction(t, project)
			prepared, err := scenario.PrepareScenes(project, dynvalue.DeepClone(draft))
			if err != nil {
				t.Fatal(err)
			}
			previous := fingerprintsOf(project, readRegistry(project))
			next := fingerprintsOf(project, prepared)
			shots, err := affectedShots(project, readRegistry(project), prepared)
			if err != nil {
				t.Fatal(err)
			}
			// Так оставляет статус перенос первой попытки, упавшей на записи реестра.
			if err := keepFingerprints(project, prepared, shots, previous, next, func(id string) bool { return id == "M01" || id == "M03" }); err != nil {
				t.Fatal(err)
			}
			impact, err := SaveImpact(project, dynvalue.DeepClone(draft))
			if err != nil {
				t.Fatal(err)
			}
			for _, shot := range impact.Shots {
				if (shot.ID == "M01" || shot.ID == "M03") && (shot.NothingToKeep || shot.AcceptanceLost) {
					t.Fatalf("%s после сбоя: %+v", shot.ID, shot)
				}
			}
			if _, err := SaveScenesKeeping(project, draft, []string{"M01", "M03"}); err != nil {
				t.Fatal(err)
			}
			if result := acceptanceOf(t, project); result.Accepted["M03"] != acceptance.Completed {
				t.Fatalf("после повтора M03 = %q (%q)", result.Accepted["M03"], result.Reasons["M03"])
			}
		})
	}
}
