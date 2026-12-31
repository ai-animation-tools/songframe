package production_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"songframe/internal/golden"
	"songframe/internal/production"
	"songframe/internal/shotstatus"
)

// TestLocalStatusProductionAgreement сравнивает два производственных чтения и CLI-владельца.
// В копии нет принятых медиа: карточке нечего декодировать, исполнители не вызываются.
func TestLocalStatusProductionAgreement(t *testing.T) {
	for _, kind := range []string{"вопрос старой попытки", "устаревшая попытка", "неверная форма этапа", "неверная форма опор", "битый JSON", "пустая папка", "папка без плана"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t, "test-video")
			if err := os.RemoveAll(filepath.Join(e.project, "assets/shots")); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(e.pkg); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(e.pkg, 0755); err != nil {
				t.Fatal(err)
			}
			fingerprint := production.CurrentShotFingerprint(e.project, "M03")
			workflow := map[string]any{"shot": "M03", "stage": "description_review", "keyframes": []any{}, "scene_sha256": fingerprint, "request_dir": nil}
			want := "progress"
			switch kind {
			case "вопрос старой попытки":
				workflow["pending_decision"] = map[string]any{"stage": "description_review", "question": "Согласовать описание?", "options": []string{"approve", "revise"}}
				newer := filepath.Join(e.project, "plan/batches/M03-attempt-02")
				if err := os.MkdirAll(newer, 0755); err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(map[string]any{"shot": "M03", "stage": "description_review", "keyframes": []any{}, "scene_sha256": fingerprint})
				name := filepath.Join(newer, "workflow.json")
				if err := os.WriteFile(name, data, 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(name, time.Unix(2, 0), time.Unix(2, 0)); err != nil {
					t.Fatal(err)
				}
			case "папка без плана":
				orphan := filepath.Join(e.project, "plan/batches/unknown-attempt")
				if err := os.MkdirAll(orphan, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(orphan, "attempt.json"), []byte{0xff}, 0644); err != nil {
					t.Fatal(err)
				}
			case "устаревшая попытка":
				workflow["scene_sha256"] = "прежняя постановка"
				want = "outdated"
			case "неверная форма этапа":
				workflow["stage"] = []any{}
				want = "unknown"
			case "неверная форма опор":
				workflow["keyframes"] = map[string]any{}
				want = "unknown"
			case "битый JSON", "пустая папка":
				want = "unknown"
			}
			if kind != "пустая папка" {
				data, _ := json.Marshal(workflow)
				if kind == "битый JSON" {
					data = []byte("{")
				}
				name := filepath.Join(e.pkg, "workflow.json")
				if err := os.WriteFile(name, data, 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(name, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
					t.Fatal(err)
				}
			}
			before, err := golden.TreeDigest(e.project)
			if err != nil {
				t.Fatal(err)
			}
			common, err := shotstatus.ReadStates(e.project)
			if err != nil {
				t.Fatal(err)
			}
			short, err := production.ShotStates(e.project)
			if err != nil {
				t.Fatal(err)
			}
			view, err := production.ViewProduction(e.project)
			if err != nil {
				t.Fatal(err)
			}
			var found *production.ShotProduction
			for _, shot := range view.Shots {
				if shot.ID == "M03" {
					found = shot
				}
			}
			if found == nil || found.State != want || short["M03"].State != want || common["M03"].State != want {
				t.Fatalf("разные статусы: %+v %+v %+v", found, short["M03"], common["M03"])
			}
			// M03 занимает кадры [360, 480). Причал уже указан главным объектом.
			if found.FrameCount != 120 || found.PrimarySubject != "Причал" || len(found.OtherParticipants) != 1 || found.OtherParticipants[0] != "Лодка" {
				t.Fatalf("неверная шапка плана: %+v", found)
			}
			if kind == "вопрос старой попытки" && (found.AttentionDir != e.pkg || len(found.Packages) != 2 || found.Packages[0].Dir != e.pkg) {
				t.Fatal("потерян вопрос старой попытки")
			}
			if (want == "unknown" || kind == "папка без плана") && len(view.Broken) == 0 {
				t.Fatal("нет причины повреждения")
			}
			after, err := golden.TreeDigest(e.project)
			if err != nil || before != after {
				t.Fatalf("чтение изменило проект: %v", err)
			}
		})
	}
}
