package shotstatus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// localStatusProject создаёт только синтетические документы одного плана; аудио и видео не нужны.
// Отпечаток здесь готовит вход теста, а сам снимок вычисляет его общей приёмкой один раз.
func localStatusProject(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	localStatusWrite(t, root, "plan/scenes.json", map[string]any{
		"schema_version": 1, "fps": 30, "audio": map[string]any{"path": "source/synthetic.mp3", "end_seconds": "3"},
		"references": map[string]any{}, "visual_direction": "Спокойный свет.",
		"sequences": []any{map[string]any{"id": "part", "title": "Часть", "direction": "Неподвижная камера."}},
		"scenes": []any{map[string]any{
			"id": "M01", "sequence": "part", "start_frame": 0, "end_frame_exclusive": 90,
			"action": "Предмет стоит на столе.", "camera": "Общий план.", "continuity": "Начало.",
			"references": []any{}, "state_from": nil, "state_changes": map[string]any{},
		}},
	})
	data, err := sceneregistry.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	fingerprints, err := sceneregistry.SceneFingerprints(data, toolrt.NewDict())
	if err != nil {
		t.Fatal(err)
	}
	return root, fingerprints.Value("M01").(string)
}

// localStatusWrite записывает JSON только во временный проект данного теста.
func localStatusWrite(t *testing.T, root, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// localStatusWorkflow управляет временем документа явно: выбор не зависит от скорости файловой системы.
func localStatusWorkflow(t *testing.T, root, folder, fingerprint, question string, stamp int64) {
	t.Helper()
	workflow := map[string]any{"shot": "M01", "stage": "description_review", "scene_sha256": fingerprint, "request_dir": nil}
	if question != "" {
		workflow["pending_decision"] = map[string]any{"stage": "description_review", "question": question, "options": []any{"approve", "revise"}}
	}
	localStatusWrite(t, root, folder+"/workflow.json", workflow)
	when := time.Unix(stamp, 0)
	if err := os.Chtimes(filepath.Join(root, folder, "workflow.json"), when, when); err != nil {
		t.Fatal(err)
	}
}

// localStatusRead сверяет API и настоящий CLI на одних документах без исполнителей и медиаданных.
func localStatusRead(t *testing.T, root string) ShotState {
	t.Helper()
	states, err := ReadStates(root)
	if err != nil {
		t.Fatal(err)
	}
	state, ok := states["M01"]
	if !ok {
		t.Fatal("план отсутствует в общем снимке")
	}
	out := Run(root, []string{"--json"})
	if out.Code != 0 {
		t.Fatalf("CLI: %s", out.Stderr)
	}
	var document struct {
		Shots []struct{ Status string }
	}
	if err := json.Unmarshal([]byte(out.Stdout), &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Shots) != 1 || document.Shots[0].Status != state.State {
		t.Fatalf("API и CLI расходятся: %+v / %s", state, out.Stdout)
	}
	return state
}

// TestLocalStatusSelection проверяет выбор вопроса старой попытки, самого свежего вопроса,
// переход к последнему workflow после закрытия вопросов и стабильный порядок при равном времени.
func TestLocalStatusSelection(t *testing.T) {
	root, fingerprint := localStatusProject(t)
	older, newer := "plan/awaiting/M01-old", "plan/batches/M01-new"
	localStatusWorkflow(t, root, older, fingerprint, "Вопрос старой попытки?", 10)
	localStatusWorkflow(t, root, newer, fingerprint, "", 20)
	state := localStatusRead(t, root)
	if state.SelectedPath != older || state.PendingPath != older || state.State != "progress" {
		t.Fatalf("старый вопрос потерян: %+v", state)
	}
	localStatusWorkflow(t, root, newer, fingerprint, "Новый вопрос?", 20)
	if state = localStatusRead(t, root); state.SelectedPath != newer || state.PendingPath != newer {
		t.Fatalf("выбран не самый свежий вопрос: %+v", state)
	}
	localStatusWorkflow(t, root, older, fingerprint, "", 10)
	localStatusWorkflow(t, root, newer, fingerprint, "", 20)
	if state = localStatusRead(t, root); state.SelectedPath != newer || state.PendingPath != "" {
		t.Fatalf("последняя попытка выбрана неверно: %+v", state)
	}
	localStatusWorkflow(t, root, older, fingerprint, "", 20)
	if state = localStatusRead(t, root); state.SelectedPath != older {
		t.Fatalf("при равном времени нужен порядок относительных путей: %+v", state)
	}
}

// TestLocalStatusAcceptancePriority отличает устаревшую рабочую попытку от принятого комплекта:
// проблемы альтернативы не отменяют completed, а изменение принятой постановки даёт stale.
func TestLocalStatusAcceptancePriority(t *testing.T) {
	root, fingerprint := localStatusProject(t)
	if state := localStatusRead(t, root); state.State != "planned" || state.Produced || state.Accepted {
		t.Fatalf("новый план: %+v", state)
	}
	localStatusWorkflow(t, root, "plan/batches/M01-old", "прежняя постановка", "", 10)
	if state := localStatusRead(t, root); state.State != "outdated" || !state.Produced || state.Accepted {
		t.Fatalf("устаревшая попытка: %+v", state)
	}
	localStatusWrite(t, root, "assets/shots/M01/manifest.json", map[string]any{"shot": "M01"})
	localStatusWrite(t, root, "plan/production-status.json", map[string]any{"schema_version": 1, "shots": map[string]any{"M01": map[string]any{"scene_sha256": fingerprint}}})
	localStatusWrite(t, root, "plan/batches/M01-broken/workflow.json", []any{"не объект"})
	if state := localStatusRead(t, root); state.State != "completed" || !state.Accepted || len(state.Broken) != 1 {
		t.Fatalf("приёмка потеряна из-за альтернативы: %+v", state)
	}
	localStatusWrite(t, root, "plan/production-status.json", map[string]any{"schema_version": 1, "shots": map[string]any{"M01": map[string]any{"scene_sha256": "прежняя постановка"}}})
	if state := localStatusRead(t, root); state.State != "stale" || !state.Accepted {
		t.Fatalf("устаревший комплект: %+v", state)
	}
}

// TestLocalStatusBrokenDocuments сохраняет все распознанные повреждённые папки в диагностике,
// не превращая их в planned и не обрывая чтение остальных попыток.
func TestLocalStatusBrokenDocuments(t *testing.T) {
	for _, broken := range []struct {
		name string
		text string
	}{
		{"missing", ""}, {"syntax", "{"}, {"list", "[]"}, {"null", "null"}, {"scalar", "7"},
		{"shot", `{"shot":[],"stage":"description_review"}`},
		{"stage", `{"shot":"M01","stage":[]}`},
		{"keyframes", `{"shot":"M01","stage":"description_review","keyframes":{}}`},
		{"request", `{"shot":"M01","stage":"submitted","request_dir":7}`},
		{"false-request", `{"shot":"M01","stage":"submitted","request_dir":false}`},
		{"pending", `{"shot":"M01","stage":"description_review","pending_decision":"вопрос"}`},
	} {
		t.Run(broken.name, func(t *testing.T) {
			root, fingerprint := localStatusProject(t)
			localStatusWorkflow(t, root, "plan/batches/M01-good", fingerprint, "", 10)
			dir := filepath.Join(root, "plan", "batches", "M01-broken")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if broken.text != "" {
				if err := os.WriteFile(filepath.Join(dir, "workflow.json"), []byte(broken.text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			state := localStatusRead(t, root)
			if state.State != "unknown" || len(state.Broken) != 1 || state.Broken[0].Path != "plan/batches/M01-broken" {
				t.Fatalf("повреждённая попытка потеряна: %+v", state)
			}
		})
	}
}

// TestLocalStatusActiveImageRequest использует только активный image_request_dir: старый
// видео-запрос не подменяет изображение и не требует открытия отсутствующих медиафайлов.
func TestLocalStatusActiveImageRequest(t *testing.T) {
	root, fingerprint := localStatusProject(t)
	folder := "plan/batches/M01-image"
	localStatusWrite(t, root, folder+"/workflow.json", map[string]any{
		"shot": "M01", "stage": "image_submitted", "scene_sha256": fingerprint,
		"request_dir": "old-video", "image_request_dir": "image-current",
	})
	localStatusWrite(t, root, folder+"/old-video/attempt.json", map[string]any{"status": "неверное старое состояние"})
	localStatusWrite(t, root, folder+"/image-current/request.json", map[string]any{"provider": "test", "kind": "image"})
	localStatusWrite(t, root, folder+"/image-current/attempt.json", map[string]any{"status": "running", "downloads": []any{map[string]any{"path": "несуществующее-медиа.png"}}})
	state := localStatusRead(t, root)
	if state.State != "progress" || len(state.Broken) != 0 || state.SelectedPath != folder {
		t.Fatalf("активная картинка подменена видео: %+v", state)
	}
	out := Run(root, []string{"--json"})
	if !strings.Contains(out.Stdout, "генерируется") {
		t.Fatalf("не показано состояние активного изображения: %s", out.Stdout)
	}
	localStatusWrite(t, root, folder+"/image-current/request.json", []any{})
	if state := localStatusRead(t, root); state.State != "unknown" || len(state.Broken) != 1 {
		t.Fatalf("повреждение активного запроса скрыто: %+v", state)
	}
}

// TestLocalStatusRecognizedFolders сохраняет пустую очередь, но не считает монтаж и пробу
// недописанными попытками; повреждённый workflow остаётся видимым и без кода в имени папки.
func TestLocalStatusRecognizedFolders(t *testing.T) {
	root, _ := localStatusProject(t)
	localStatusWrite(t, root, "plan/batches/M01-montage/montage.json", map[string]any{})
	localStatusWrite(t, root, "plan/batches/M01-review/review.json", map[string]any{})
	if state := localStatusRead(t, root); state.State != "planned" {
		t.Fatalf("проба или монтаж выданы за попытку: %+v", state)
	}
	if err := os.MkdirAll(filepath.Join(root, "plan", "awaiting", "M01-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	state := localStatusRead(t, root)
	if state.State != "unknown" || len(state.Broken) != 1 || state.Broken[0].Path != "plan/awaiting/M01-empty" {
		t.Fatalf("пустая очередь потеряна: %+v", state)
	}
	localStatusWrite(t, root, "plan/batches/unassigned/workflow.json", []any{})
	out := Run(root, []string{"--json"})
	if out.Code != 0 || !strings.Contains(out.Stdout, "plan/batches/unassigned") {
		t.Fatalf("нераспознанная повреждённая папка исчезла: %s %s", out.Stdout, out.Stderr)
	}
}

// TestLocalStatusManualPending не считает ручную попытку повреждённой до загрузки своего
// видео: её активный запрос и состояние manual_pending проверяются только как документы.
func TestLocalStatusManualPending(t *testing.T) {
	root, fingerprint := localStatusProject(t)
	folder := "plan/batches/M01-manual"
	localStatusWrite(t, root, folder+"/workflow.json", map[string]any{
		"shot": "M01", "stage": "submitted", "scene_sha256": fingerprint, "request_dir": "request-01",
	})
	localStatusWrite(t, root, folder+"/request-01/request.json", map[string]any{"provider": "manual", "kind": "video", "mode": "manual"})
	localStatusWrite(t, root, folder+"/request-01/attempt.json", map[string]any{"status": "manual_pending"})
	if state := localStatusRead(t, root); state.State != "progress" || len(state.Broken) != 0 {
		t.Fatalf("ручная попытка признана повреждённой: %+v", state)
	}
}

// TestLocalStatusOrphanDocuments сохраняет папки с оставшимися request/attempt документами
// вне реестра как повреждённые, не превращая их в активные запросы и не запуская исполнителей.
func TestLocalStatusOrphanDocuments(t *testing.T) {
	for _, name := range []string{"request.json", "attempt.json", "request/request.json", "request/attempt.json"} {
		t.Run(name, func(t *testing.T) {
			root, _ := localStatusProject(t)
			folder := "plan/batches/orphan"
			localStatusWrite(t, root, folder+"/"+name, map[string]any{"status": "running"})
			snapshot, err := ReadSnapshot(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Broken) != 1 || snapshot.Broken[0].Path != folder || snapshot.Broken[0].Shot != "" || snapshot.States["M01"].State != "planned" {
				t.Fatalf("документ без workflow потерян или стал активной попыткой: %+v", snapshot)
			}
			out := Run(root, []string{"--json"})
			if out.Code != 0 || !strings.Contains(out.Stdout, folder) {
				t.Fatalf("CLI потерял непривязанную папку: %s %s", out.Stdout, out.Stderr)
			}
		})
	}
}
