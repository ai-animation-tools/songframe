package projectviews

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// roadmapReadyFixture создаёт один синтетический принятый план и его кадровую шкалу.
// Внешних исполнителей нет: файлы ролика служат только проверяемыми ссылками документа.
func roadmapReadyFixture(t *testing.T) (string, *Prepared, *toolrt.Dict) {
	t.Helper()
	root := t.TempDir()
	writeRoadmapInput(t, root, "plan/project.json", `{"schema_version":1,"name":"Проверка ROADMAP","fps":30,"animatic_video":"preview.mp4"}`)
	registry := `{"schema_version":1,"fps":30,"audio":{"end_seconds":1},"references":{},"sequences":[{"id":"intro","title":"Начало","direction":"Свет загорается."}],"scenes":[{"id":"M01","title":"План","original":"Синтетический источник","sequence":"intro","start_frame":0,"end_frame_exclusive":30,"camera":"Статика","action":"Свет загорается.","continuity":"","references":[],"state_from":null,"state_changes":{}}]}`
	writeRoadmapInput(t, root, "plan/scenes.json", registry)
	writeRoadmapInput(t, root, "assets/shots/M01/manifest.json", `{"accepted_edit":{"video":{"path":"video.mp4"}}}`)
	writeRoadmapInput(t, root, "assets/shots/M01/video.mp4", "синтетический принятый план")
	prepared, err := Prepare(NewSources(root))
	if err != nil {
		t.Fatal(err)
	}
	fingerprints, err := sceneregistry.SceneFingerprints(prepared.Data, prepared.Initial)
	if err != nil {
		t.Fatal(err)
	}
	return root, prepared, toolcli.Record("M01", toolcli.Record("scene_sha256", fingerprints.Value("M01"), "note", "Не менять."))
}

// writeRoadmapInput записывает заданные тестом входы во временный проект.
func writeRoadmapInput(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// renderRoadmapStatus подставляет статус перед чтением и проверяет сохранность
// проекта как при успешном расчёте, так и при повреждённой приёмке.
func renderRoadmapStatus(t *testing.T, root string, prepared *Prepared, status *toolrt.Dict) (string, error) {
	t.Helper()
	data, err := toolrt.DumpsJSON(status, toolrt.Indented)
	if err != nil {
		t.Fatal(err)
	}
	writeRoadmapInput(t, root, sceneregistry.ProductionStatus, data)
	before, err := golden.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	document, err := Render(NewSources(root), prepared)
	if after, readErr := golden.TreeDigest(root); readErr != nil || after != before {
		t.Fatalf("построение ROADMAP изменило проект: %v", readErr)
	}
	return document, err
}

// TestRoadmapIgnoresAnimatic показывает ту же готовность планов без сборки и с повреждённой
// квитанцией, независимо от старых полей согласия. Документ и чтение не меняют исходные файлы.
func TestRoadmapIgnoresAnimatic(t *testing.T) {
	var baseline string
	for _, current := range []any{nil, "plan/animatic/latest/manifest.json", toolrt.NewInt(7), []any{"неверный прежний путь"}} {
		t.Run(toolrt.Str(current), func(t *testing.T) {
			root, prepared, shots := roadmapReadyFixture(t)
			status := toolcli.Record("shots", shots, "current_animatic", current, "current_animatic_status", "approved", "approved_animatic", toolcli.Record("video_sha256", "прежнее согласие"))
			if current != nil {
				writeRoadmapInput(t, root, "plan/animatic/latest/manifest.json", "{")
			}
			text, err := renderRoadmapStatus(t, root, prepared, status)
			if err != nil || !strings.Contains(text, "Всего 1 планов; готовы 1.") || !strings.Contains(text, "**По хронометражу готово 100,0%**") || !strings.Contains(text, "| **Готово** |") {
				t.Fatalf("сборка повлияла на принятый план: %v\n%s", err, text)
			}
			if strings.Contains(text, "В полном монтаже") || strings.Contains(text, "Текущий полный монтаж") || strings.Contains(text, "Сборка устарела") || strings.Contains(text, "Полная сборка") {
				t.Fatalf("ROADMAP сохранил состояние независимой пробы:\n%s", text)
			}
			if baseline == "" {
				baseline = text
			} else if text != baseline {
				t.Fatal("старое согласие изменило документ готовности")
			}
		})
	}
}

// TestRoadmapKeepsShotAcceptanceErrors оставляет диагностику канонического поля shots:
// отказ независимой пробы не должен маскировать испорченное решение о принятом плане.
func TestRoadmapKeepsShotAcceptanceErrors(t *testing.T) {
	root, prepared, shots := roadmapReadyFixture(t)
	status := toolcli.Record("current_animatic", []any{}, "shots", toolrt.NewInt(7))
	// Меняем только shots. С тем же посторонним полем исправленная приёмка
	// должна дать готовый план без записи документов на диск.
	document, err := renderRoadmapStatus(t, root, prepared, status)
	if document != "" || !errors.Is(err, sceneregistry.ErrInvalidShots) || !toolrt.Is(err, toolrt.ValueError) {
		t.Fatalf("неверная приёмка плана: %q, %v", document, err)
	}
	if err.Error() != sceneregistry.ErrInvalidShots.Error() || !strings.Contains(err.Error(), sceneregistry.ProductionStatus) || !strings.Contains(err.Error(), "shots") {
		t.Fatalf("потеряна диагностика поля приёмки: %v", err)
	}
	status.Set("shots", shots)
	if document, err := renderRoadmapStatus(t, root, prepared, status); err != nil || !strings.Contains(document, "| **"+stateReady+"** |") {
		t.Fatalf("исправленная приёмка не учтена: %v\n%s", err, document)
	}
}

// TestRoadmapIndependentAnimaticFixtures сверяет адресные ожидаемые документы на копиях
// общего синтетического образца. Статус аниматика не меняет ни одной строки ROADMAP.
func TestRoadmapIndependentAnimaticFixtures(t *testing.T) {
	base, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"update-animatic-none", "update-animatic-approved"} {
		t.Run(name, func(t *testing.T) {
			item := golden.Case{Domain: "scene-views", Name: name, Dir: filepath.Join(base, "scene-views", name)}
			root := item.BuildProject(t)
			sources := NewSources(root)
			prepared, err := Prepare(sources)
			if err != nil {
				t.Fatal(err)
			}
			before, err := golden.TreeDigest(root)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Render(sources, prepared)
			if err != nil {
				t.Fatal(err)
			}
			want := string(golden.ReadFile(t, "checks-base", "project/ROADMAP.md"))
			if result != want {
				t.Fatalf("ROADMAP отличается от адресного ожидания:\n%s", result)
			}
			after, err := golden.TreeDigest(root)
			if err != nil || after != before {
				t.Fatalf("ROADMAP изменил проект: %v", err)
			}
		})
	}
}
