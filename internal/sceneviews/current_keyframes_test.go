package sceneviews

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/toolrt"
)

// currentKeyframeWrite сохраняет самостоятельные синтетические входы выбора; изображения
// содержат только различимые байты, поскольку выборщику не нужны отрисовка и медиакодеки.
func currentKeyframeWrite(t *testing.T, root, name string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// currentKeyframeProject задаёт постановку с наследуемым состоянием мира, чтобы изменение
// кастинга проверяло общий отпечаток производства, а не только байты самой строки сценария.
func currentKeyframeProject(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	currentKeyframeWrite(t, root, "plan/scenes.json", map[string]any{
		"sequences": []any{}, "scenes": []any{map[string]any{"id": "T01", "action": "Створка медленно открывается."}},
	})
	currentKeyframeWrite(t, root, "plan/cast.json", map[string]any{
		"entities": []any{map[string]any{"id": "world", "initial_state": map[string]any{"weather": "ясно"}}},
	})
	current := acceptance.CurrentShotFingerprint(root, "T01")
	if current == "" {
		t.Fatal("не получен отпечаток синтетической постановки")
	}
	return root, current
}

// currentKeyframePackage создаёт один утверждённый пакет с собственной опорой; пути результата
// позволяют проверить приоритет кандидатов без сравнения нестабильных служебных данных.
func currentKeyframePackage(t *testing.T, root, folder, fingerprint, stage string, approved, file bool) {
	t.Helper()
	workflow := map[string]any{"shot": "T01", "stage": stage, "keyframes": []any{
		map[string]any{"id": "K01", "role": "first", "time_seconds": 0, "path": "frame.png", "approved": approved},
	}}
	if fingerprint != "" {
		workflow["scene_sha256"] = fingerprint
	}
	currentKeyframeWrite(t, root, folder+"/workflow.json", workflow)
	if file {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(folder), "frame.png"), []byte(folder), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// currentKeyframePaths проверяет результат владеющего выборщика: nil означает текстовую
// карточку для sceneviews и отсутствие выбранных опор при проверке свежести аниматика.
func currentKeyframePaths(root string) ([]string, error) {
	frames, err := approvedKeyframes(root, "T01")
	if err != nil || frames == nil {
		return nil, err
	}
	paths := make([]string, len(frames))
	for i, frame := range frames {
		paths[i] = filepath.ToSlash(toolrt.Str(frame.Value("path")))
	}
	return paths, nil
}

// TestApprovedKeyframePortablePath проверяет сырой путь квитанции, не маскируя разделитель
// ОС нормализацией в тесте: запись должна переноситься вместе с папкой проекта.
func TestApprovedKeyframePortablePath(t *testing.T) {
	root, current := currentKeyframeProject(t)
	currentKeyframePackage(t, root, "plan/awaiting/T01", current, "keyframes_review", true, true)
	frames, err := approvedKeyframes(root, "T01")
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Value("path") != "plan/awaiting/T01/frame.png" {
		t.Fatalf("квитанция должна хранить проектный путь через /: %v", frames)
	}
}

// TestCurrentKeyframeSelection фиксирует актуальность и прежние правила приоритета:
// старое согласование пропускается, а утверждённая свежая очередь остаётся первой.
func TestCurrentKeyframeSelection(t *testing.T) {
	for _, name := range []string{
		"старая очередь и свежий рабочий пакет", "только старый пакет", "нет сохранённого отпечатка",
		"свежая очередь приоритетнее", "принятый пакет", "неутверждённая опора", "нет файла опоры",
		"пустой список опор", "пустой список в очереди и свежий рабочий пакет",
		"изменено унаследованное состояние", "неизвестная текущая постановка",
	} {
		t.Run(name, func(t *testing.T) {
			root, current := currentKeyframeProject(t)
			awaiting, batch := "plan/awaiting/T01", "plan/batches/T01-attempt-01"
			want := ""
			switch name {
			case "пустой список опор", "пустой список в очереди и свежий рабочий пакет":
				// Пустой список нельзя передавать в RenderKeyframeCard. Поиск
				// продолжается до пригодного пакета или выбора текстовой карточки.
				currentKeyframeWrite(t, root, awaiting+"/workflow.json", map[string]any{
					"shot": "T01", "scene_sha256": current, "stage": "keyframes_review", "keyframes": []any{},
				})
				if name == "пустой список в очереди и свежий рабочий пакет" {
					currentKeyframePackage(t, root, batch, current, "keyframes_review", true, true)
					want = batch
				}
			case "старая очередь и свежий рабочий пакет":
				currentKeyframePackage(t, root, awaiting, "прежняя постановка", "keyframes_review", true, true)
				currentKeyframePackage(t, root, batch, current, "keyframes_review", true, true)
				want = batch
			case "только старый пакет":
				currentKeyframePackage(t, root, awaiting, "прежняя постановка", "keyframes_review", true, true)
			case "нет сохранённого отпечатка":
				currentKeyframePackage(t, root, awaiting, "", "keyframes_review", true, true)
			case "свежая очередь приоритетнее":
				currentKeyframePackage(t, root, awaiting, current, "keyframes_review", true, true)
				currentKeyframePackage(t, root, batch, current, "keyframes_review", true, true)
				want = awaiting
			case "принятый пакет":
				currentKeyframePackage(t, root, awaiting, current, "accepted", true, true)
			case "неутверждённая опора":
				currentKeyframePackage(t, root, awaiting, current, "keyframes_review", false, true)
			case "нет файла опоры":
				currentKeyframePackage(t, root, awaiting, current, "keyframes_review", true, false)
			case "изменено унаследованное состояние":
				currentKeyframePackage(t, root, awaiting, current, "keyframes_review", true, true)
				currentKeyframeWrite(t, root, "plan/cast.json", map[string]any{
					"entities": []any{map[string]any{"id": "world", "initial_state": map[string]any{"weather": "дождь"}}},
				})
				if next := acceptance.CurrentShotFingerprint(root, "T01"); next == "" || next == current {
					t.Fatal("состояние кастинга не изменило отпечаток")
				}
			case "неизвестная текущая постановка":
				currentKeyframePackage(t, root, awaiting, "", "keyframes_review", true, true)
				if err := os.Remove(filepath.Join(root, "plan", "scenes.json")); err != nil {
					t.Fatal(err)
				}
				want = awaiting
			}
			selected, err := currentKeyframePaths(root)
			if err != nil {
				t.Fatal(err)
			}
			if want == "" {
				if selected != nil {
					t.Fatalf("ожидалась текстовая карточка без опор, выбраны %v", selected)
				}
			} else if len(selected) != 1 || selected[0] != want+"/frame.png" {
				t.Fatalf("выбраны %v, ожидалась опора %s", selected, want)
			}
		})
	}
}

// TestCurrentKeyframeMalformed сохраняет прежнюю политику каждого потребителя: неразбираемый
// JSON пропускается обоими, неверная форма workflow обрабатывается прежним способом.
func TestCurrentKeyframeMalformed(t *testing.T) {
	for _, raw := range []string{"{", "[]"} {
		t.Run(raw, func(t *testing.T) {
			root, _ := currentKeyframeProject(t)
			path := filepath.Join(root, "plan", "awaiting", "T01", "workflow.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			selected, err := currentKeyframePaths(root)
			wantError := raw == "[]"
			if (err != nil) != wantError {
				t.Fatalf("ошибка %v, ожидалась ошибка=%v", err, wantError)
			}
			if len(selected) != 0 {
				t.Fatalf("повреждённый пакет выбран: %v", selected)
			}
		})
	}
}
