package productionworkflow

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
)

// frameReferencesContext — пакет с утверждённой K01 и следующей опорой K02, у которой references
// — пути референсов от проекта; изображение d.png принадлежит сущности кастинга «Мира».
func frameReferencesContext(t *testing.T, references ...string) *Context {
	t.Helper()
	project := t.TempDir()
	packageDir := filepath.Join(project, "plan", "batches", "M01-attempt-01")
	if err := os.MkdirAll(filepath.Join(packageDir, "frames"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "frames", "K01.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := make([]any, len(references))
	for index, reference := range references {
		paths[index] = reference
	}
	prompts, _ := dynvalue.Parse([]byte(`[{"id":"K01","role":"first","timeSeconds":0,"prompt":"Начало.","referencePaths":[]},` +
		`{"id":"K02","role":"last","timeSeconds":4,"prompt":"Конец.","referencePaths":[]}]`))
	items, _ := dynvalue.AsArray(prompts)
	items[1].(*dynvalue.Object).Set("referencePaths", &dynvalue.Array{Items: paths})
	workflow, _ := dynvalue.Parse([]byte(`{"keyframes":[{"id":"K01","role":"first","path":"frames/K01.png","approved":true}]}`))
	cast, _ := dynvalue.Parse([]byte(`[{"id":"mira","name":"Мира","kind":"character","images":["d.png"]}]`))
	return &Context{
		Project: project, PackageDir: packageDir, FramePrompts: prompts.(*dynvalue.Array),
		Workflow: workflow.(*dynvalue.Object), Cast: cast.(*dynvalue.Array),
	}
}

// Вид называет референсы следующей опоры, которые не войдут во вход генератора агента: пять мест
// Codex минус утверждённая опора и включённая (пусть устаревшая) схема композиции — входят три
// разных файла, повтор не занимает места, остальные названы по сущности кастинга или по файлу.
func TestFrameReferencesDropped(t *testing.T) {
	t.Cleanup(mediaproviders.Register("test-agent", mediaproviders.Info{Title: "Тестовый агент изображений", Kinds: []string{mediaproviders.Image}, Executor: "codex"}))
	generation, _ := dynvalue.Parse([]byte(`{"image":{"provider":"test-agent"}}`))
	c := frameReferencesContext(t, "source/a.png", "source/b.png", "source/a.png", "source/c.png", "source/d.png", "source/e.png", "source/d.png")
	composition := &CompositionView{Enabled: true, Frames: []CompositionFrame{}}
	got := frameReferences(c, generation, composition)
	if got == nil || got.Frame != "K02" || got.Limit != 5 || got.Mandatory != 2 || got.Total != 5 || len(got.Dropped) != 2 {
		t.Fatalf("референсы %+v", got)
	}
	if got.Dropped[0] != (FrameReference{Path: "source/d.png", Name: "Мира — d.png"}) || got.Dropped[1] != (FrameReference{Path: "source/e.png", Name: "e.png"}) {
		t.Fatalf("отброшенные %+v", got.Dropped)
	}
	// Без схемы композиции место освобождается: не входит только e.png.
	if got := frameReferences(c, generation, nil); got == nil || got.Mandatory != 1 || len(got.Dropped) != 1 || got.Dropped[0].Path != "source/e.png" {
		t.Fatalf("без схемы %+v", got)
	}
	// Всё входит — предупреждать не о чем.
	if got := frameReferences(frameReferencesContext(t, "source/a.png", "source/b.png"), generation, composition); got != nil {
		t.Fatalf("всё входит, а вид предупреждает: %+v", got)
	}
	// Платный провайдер получает все референсы: предела агента у него нет.
	paid, _ := dynvalue.Parse([]byte(`{"image":{"provider":"test"}}`))
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image}, Paid: true}))
	if got := frameReferences(c, paid, composition); got != nil {
		t.Fatalf("платный провайдер: %+v", got)
	}
}
