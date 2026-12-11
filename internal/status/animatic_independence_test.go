package status

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// readyShotsProject создаёт проект с одним принятым планом на синтетических текстовых файлах.
// Для готовности важны отпечатки постановки; медиа и внешние исполнители не используются.
func readyShotsProject(t *testing.T) (string, map[string]any) {
	t.Helper()
	root := t.TempDir()
	writeStatusInput(t, root, "plan/project.json", `{"name":"Проверка готовности","fps":30,"animatic_video":"preview.mp4"}`)
	writeStatusInput(t, root, "source/manifest.json", `{"track":{},"lyrics":{},"idea":{}}`)
	writeStatusInput(t, root, "plan/audio/timing.json", `{"lines":[{}]}`)
	writeStatusInput(t, root, "plan/cast.json", `{"entities":[]}`)
	registry := `{"schema_version":1,"fps":30,"references":{},"visual_direction":"","audio":{"end_seconds":1},"sequences":[{"id":"intro","direction":""}],"scenes":[{"id":"M01","sequence":"intro","start_frame":0,"end_frame_exclusive":30,"camera":"Статика","action":"Свет загорается.","references":[],"state_from":null,"state_changes":{}}]}`
	writeStatusInput(t, root, "plan/scenes.json", registry)
	writeStatusInput(t, root, "assets/shots/M01/manifest.json", `{}`)
	scenes, err := dynvalue.Parse([]byte(registry))
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := acceptance.Compute(root, scenes)
	if err != nil || accepted.Problem != nil || accepted.Fingerprints["M01"] == "" {
		t.Fatalf("отпечаток синтетического плана: %+v %v", accepted, err)
	}
	return root, map[string]any{"M01": map[string]any{"scene_sha256": accepted.Fingerprints["M01"], "note": "Принятый план сохранён."}}
}

// writeStatusInput записывает только вход нового синтетического случая во временный проект.
func writeStatusInput(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestReadyShotsIgnoreAnimatic доказывает независимость готовности от отсутствующей,
// повреждённой или ранее принятой пробы. Чтение сохраняет прежние решения и байты проекта.
func TestReadyShotsIgnoreAnimatic(t *testing.T) {
	for _, current := range []any{nil, "plan/animatic/latest/manifest.json", 7, []any{"неверный прежний путь"}} {
		t.Run(strings.ReplaceAll(string(mustStatusJSON(t, current)), "/", "_"), func(t *testing.T) {
			root, shots := readyShotsProject(t)
			work := map[string]any{"shots": shots, "current_animatic": current, "current_animatic_status": "approved", "approved_animatic": map[string]any{"video_sha256": "старое согласие"}, "note": "Не удалять."}
			writeStatusInput(t, root, "plan/production-status.json", string(mustStatusJSON(t, work)))
			writeStatusInput(t, root, "plan/animatic/latest/manifest.json", "{")
			writeStatusInput(t, root, "plan/animatic/latest/preview.mp4", "синтетическая старая проба")
			before := digestIfExists(t, root)
			status, err := Compute(root)
			if err != nil || status.State != StateComplete || status.Checks.ShotsDone != 1 || len(status.Problems) != 0 {
				t.Fatalf("аниматик повлиял на готовность принятых планов: %+v %v", status, err)
			}
			if status.AnimaticVideo == nil || *status.AnimaticVideo != "preview.mp4" {
				t.Fatalf("информационное имя пробы потеряно: %+v", status.AnimaticVideo)
			}
			if after := digestIfExists(t, root); after != before {
				t.Fatal("вычисление статуса изменило прежние решения или файлы")
			}
			encoded := string(mustStatusJSON(t, status))
			for _, removed := range []string{"animaticBuilt", "animaticFresh", "animaticApproved"} {
				if strings.Contains(encoded, removed) {
					t.Fatalf("проектный DTO сохранил удалённый признак %s", removed)
				}
			}
		})
	}
}

// mustStatusJSON кодирует заданные входы и проверяемый DTO, не формируя эталоны из реализации.
func mustStatusJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestReadyShotsStillRequireCurrentAcceptance сохраняет самостоятельные ограничения готовности:
// актуальная приёмка плана и подтверждённый сценарий обязательны независимо от пробы.
func TestReadyShotsStillRequireCurrentAcceptance(t *testing.T) {
	root, shots := readyShotsProject(t)
	writeStatusInput(t, root, "plan/production-status.json", string(mustStatusJSON(t, map[string]any{"shots": shots})))
	status, err := ComputeWith(root, func(string) string { return "Нужна проверка сценария." })
	if err != nil || status.State != StateInProduction || !reflect.DeepEqual(status.Problems, []string{"Нужна проверка сценария."}) {
		t.Fatalf("сценарный допуск потерян: %+v %v", status, err)
	}
	writeStatusInput(t, root, "plan/production-status.json", `{"shots":{}}`)
	status, err = ComputeBase(root)
	if err != nil || status.State != StateInProduction || status.Checks.ShotsDone != 0 || len(status.Problems) != 1 || !strings.Contains(status.Problems[0], "M01") {
		t.Fatalf("неподтверждённый план стал готовым: %+v %v", status, err)
	}
}

// TestReadyShotsStatusFixtures сверяет только адресные случаи готовых планов с новым
// договором, на временных копиях синтетики. Старые доменные наборы и медиа не запускаются.
func TestReadyShotsStatusFixtures(t *testing.T) {
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mini-complete", "mini-review", "mini-animatic-stale", "mini-animatic-project-inputs", "mini-animatic-video-missing", "mini-animatic-not-built", "mini-animatic-manifest-corrupt", "mini-registry-changed", "mini-registry-reformatted"} {
		t.Run(name, func(t *testing.T) {
			projectName := "project"
			item := golden.Case{Domain: "status", Name: name, Dir: filepath.Join(base, "status", name), Project: &projectName}
			root := item.CopyProject(t)
			before := digestIfExists(t, root)
			result, err := ComputeBase(root)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != StateComplete {
				t.Fatalf("принятые планы не готовы: %+v", result)
			}
			golden.AssertValue(t, item.Expected(t), result, root)
			if after := digestIfExists(t, root); before != after {
				t.Fatal("статус изменил проект")
			}
		})
	}
}
