package productionworkflow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/production"
	"songframe/internal/providers"
	"songframe/internal/providers/agentexec"
	"songframe/internal/providers/codex"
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
	if err := os.WriteFile(filepath.Join(packageDir, "frames", "K01.png"), tinyPNG, 0o644); err != nil {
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
	got, reason := frameReferences(c, generation, composition)
	if reason != nil || got == nil || got.Frame != "K02" || got.Limit != 5 || got.Mandatory != 2 || got.Total != 5 || len(got.Dropped) != 2 {
		t.Fatalf("референсы %+v", got)
	}
	if got.Dropped[0] != (FrameReference{Path: "source/d.png", Name: "Мира — d.png"}) || got.Dropped[1] != (FrameReference{Path: "source/e.png", Name: "e.png"}) {
		t.Fatalf("отброшенные %+v", got.Dropped)
	}
	// Без схемы композиции место освобождается: не входит только e.png.
	if got, reason := frameReferences(c, generation, nil); reason != nil || got == nil || got.Mandatory != 1 || len(got.Dropped) != 1 || got.Dropped[0].Path != "source/e.png" {
		t.Fatalf("без схемы %+v", got)
	}
	// Всё входит — предупреждать не о чем.
	if got, reason := frameReferences(frameReferencesContext(t, "source/a.png", "source/b.png"), generation, composition); reason != nil || got != nil {
		t.Fatalf("всё входит, а вид предупреждает: %+v", got)
	}
	// Платный провайдер получает все референсы: предела агента у него нет.
	paid, _ := dynvalue.Parse([]byte(`{"image":{"provider":"test"}}`))
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Тестовый сервис", Kinds: []string{mediaproviders.Image}, Paid: true}))
	if got, reason := frameReferences(c, paid, composition); reason != nil || got != nil {
		t.Fatalf("платный провайдер: %+v", got)
	}
}

// mandatoryRun готовит настоящую попытку без референсов и прежнего варианта.
// У подставного исполнителя видны даже старты, после которых не осталось файлов.
func mandatoryRun(t *testing.T, approved int, scheme bool) (*framesRun, string) {
	t.Helper()
	run := ownRun(t)
	if scheme {
		prepareComposition(t, run)
	}
	view, err := run.workflow.SaveOwn(context.Background(), OwnInput{Project: run.project, Shot: "M01", Stage: "description",
		Description: "Свет меняется.", RequestSeconds: 9, Keyframes: ownFrames(7, 9)})
	if err != nil {
		t.Fatal(err)
	}
	dir := *view.PackageDir
	decideApprove(t, run, dir)
	image := filepath.Join(run.project, "source", "locations", "pier.png")
	for i := 1; i <= approved; i++ {
		runTool(t, run.project, "shot_workflow", "approve", "--dir", dir, "K"+twoDigits(i), image)
	}
	t.Cleanup(providers.RegisterAgent(providers.AgentAdapter{ID: "test-agent", Images: func(deps agentexec.Deps) agentexec.Executor {
		return codex.NewImages(deps)
	}}))
	frames := &framesRun{project: run.project, local: t.TempDir(), scenarioApproved: true, agents: &imageAgents{fakeAgents: run.agents}}
	frames.workflow = frames.create()
	return frames, dir
}

// TestFrameMandatoryLimit проверяет выбор действия на входах карточки. Для двух
// превышений на одну картинку решения разные: у K07 отключать уже нечего.
func TestFrameMandatoryLimit(t *testing.T) {
	for _, test := range []struct {
		name, frame                  string
		approved, composition, total int
		allowed, canDisable          bool
	}{
		{"пять", "K06", 5, 0, 5, true, false},
		{"пять со схемой", "K06", 5, 1, 6, false, true},
		{"шесть", "K07", 6, 0, 6, false, false},
		{"шесть со схемой", "K07", 6, 1, 7, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			run, dir := mandatoryRun(t, test.approved, test.composition > 0)
			w, project := run.workflow, run.project
			c, err := ReadContext(project, "M01", dir)
			if err != nil {
				t.Fatal(err)
			}
			approved, err := approvedFrames(c)
			if err != nil {
				t.Fatal(err)
			}
			frame := framePrompt(c.promptForFrame(c.NextFrame()))
			budget, refusal := imageBudget(agentFrameInput(c, frame, approved), frame, "codex", test.composition > 0)
			want := frameImageBudget{limit: 5, approved: test.approved, composition: test.composition}
			if budget != want || budget.mandatory() != test.total || (refusal == nil) != test.allowed {
				t.Fatalf("входы %s: %+v, отказ %v", test.frame, budget, refusal)
			}
			var limit *frameImageLimitError
			if !test.allowed && (!errors.As(refusal, &limit) || limit.budget != want || limit.frame != test.frame ||
				limit.provider != "codex" || limit.canDisableComposition != test.canDisable) {
				t.Fatalf("неверное решение для %s, отключение схемы должно помочь: %t", test.frame, test.canDisable)
			}

			before, local := treeBytes(t, project), treeBytes(t, run.local)
			view, err := w.View(project, "M01", dir)
			if err != nil {
				t.Fatal(err)
			}
			reason := view.Reasons.GenerateFrame
			if string(view.NextFrame) != `"`+test.frame+`"` || view.Reasons.Frames != nil || view.FrameReferences != nil ||
				view.CanGenerateFrames != test.allowed || (reason == nil) != test.allowed {
				t.Fatalf("доступность %s: создание %t, причины %+v", view.NextFrame, view.CanGenerateFrames, view.Reasons)
			}
			if test.composition > 0 && (view.Composition == nil || !view.Composition.Enabled || len(view.Composition.Frames) != 0) {
				t.Fatal("нужна включённая схема до первого сохранения снимка")
			}
			// Исполнитель повторяет проверку лимита. Его поздний отказ с тем же текстом
			// не должен скрыть пропуск запрета при подготовке задания.
			if !test.allowed {
				if plan, err := w.planFrames(project, "M01", dir); plan != nil || err == nil || err.Error() != *reason {
					t.Fatalf("превышение пропущено при подготовке %s: %v", test.frame, err)
				}
			}
			_, err = w.GenerateFrames(context.Background(), project, "M01", dir)
			if test.allowed {
				if err != nil || len(run.agents.images) != 1 || len(run.agents.jobs) != 1 {
					t.Fatalf("ожидался один запуск %s: %v, запусков %d", test.frame, err, len(run.agents.images))
				}
				return
			}
			if err == nil || err.Error() != *reason || *reason != refusal.Error() {
				t.Fatalf("карточка и отказ при создании %s: %q, %v", test.frame, *reason, err)
			}
			if len(run.agents.images) != 0 || len(run.agents.starts) != 0 || len(run.agents.jobs) != 0 || len(run.calls) != 0 {
				t.Fatal("при запрете создания вызван агент или инструмент")
			}
			if len(run.jobFolders(t)) != 0 || !reflect.DeepEqual(local, treeBytes(t, run.local)) || !reflect.DeepEqual(before, treeBytes(t, project)) {
				t.Fatal("при отказе изменились файлы проекта или состояние заданий")
			}
			if test.frame == "K07" {
				checkMandatoryImport(t, run, dir)
			}
		})
	}
}

// checkMandatoryImport проходит путь «Свой файл» до отдельного решения пользователя.
// Применение готового предложения должно оставить K07 кандидатом.
func checkMandatoryImport(t *testing.T, run *framesRun, dir string) {
	t.Helper()
	w, project := run.workflow, run.project
	image := filepath.Join(project, "source", "locations", "pier.png")
	before := treeBytes(t, dir)
	if _, err := w.ImportFrames(project, "M01", dir, []FrameCandidate{{ID: "K07", Path: image}}); err != nil {
		t.Fatal(err)
	}
	stored := w.store.Read(project, "M01")
	if stored == nil || stored.Status() != "ready" || stored.Stage() != "frames" || stored.JobID() != "" || !reflect.DeepEqual(before, treeBytes(t, dir)) {
		t.Fatal("импорт должен подготовить предложение без изменения попытки")
	}
	view, err := w.Apply(context.Background(), project, "M01", dir, stored.ID())
	if err != nil || view.ReplaceFrame == nil || *view.ReplaceFrame != "K07" || view.CanGenerateFrames {
		t.Fatalf("нет вопроса по кандидату K07: %v", err)
	}
	pkg, err := production.ReadPackage(project, dir)
	if err != nil || len(pkg.Keyframes) != 7 || pkg.Keyframes[6].ID != "K07" || pkg.Keyframes[6].ImagePath == nil || pkg.Keyframes[6].Approved {
		t.Fatalf("после применения K07 должна ждать утверждения: %v", err)
	}
	if err := production.New(production.Options{}).Decide(project, dir, "approve", "", pkg.DecisionToken, ""); err != nil {
		t.Fatal(err)
	}
	pkg, err = production.ReadPackage(project, dir)
	if err != nil || len(pkg.Keyframes) != 7 || pkg.Keyframes[6].ID != "K07" || !pkg.Keyframes[6].Approved ||
		len(run.agents.images) != 0 || len(run.agents.starts) != 0 {
		t.Fatalf("K07 не утверждена отдельным решением без генерации: %v", err)
	}
}

// TestFrameLimitMessage защищает только представление в русской карточке.
// Проверяем состав и названия доступных действий отдельно от расчёта и запуска.
func TestFrameLimitMessage(t *testing.T) {
	for _, test := range []struct {
		approved            int
		scheme              bool
		frame, total, parts string
		offerScheme         bool
	}{
		{5, true, "K06", "6", "утверждённые опоры — 5, схема композиции — 1", true},
		{6, false, "K07", "6", "утверждённые опоры — 6", false},
		{6, true, "K07", "7", "утверждённые опоры — 6, схема композиции — 1", false},
	} {
		run, dir := mandatoryRun(t, test.approved, test.scheme)
		view, err := run.workflow.View(run.project, "M01", dir)
		if err != nil || view.Reasons.GenerateFrame == nil {
			t.Fatalf("нет подсказки для %s: %v", test.frame, err)
		}
		message := *view.Reasons.GenerateFrame
		details, advice, ok := strings.Cut(message, ". ")
		if !ok || !strings.Contains(details, test.frame) || !strings.Contains(details, test.total+" обязательных картинок ("+test.parts+")") ||
			!strings.Contains(details, "Codex") || !strings.HasSuffix(details, " 5") ||
			!strings.Contains(advice, "«Свой файл»") || strings.Contains(advice, "схему композиции") != test.offerScheme {
			t.Errorf("неверные данные или действие в карточке %s: %s", test.frame, message)
		}
	}
}

// Отсутствие сведений о стыке мешает созданию, но позволяет поставить свой файл.
// Подтверждённое повреждение или запрет записи закрывают оба действия одной причиной.
func TestFrameAvailability(t *testing.T) {
	for _, test := range []struct {
		name, want  string
		blockImport bool
	}{
		{"нет сведений", "Последний кадр плана M02", false},
		{"нет кадра", "изменён или недоступен", true},
		{"запись", "montage-history/0123", true},
		{"нет настроек видео", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := framesScenario(t, "agent-generate", 5)
			project, w := run.project, run.workflow
			dir := filepath.Join(project, "plan/batches/M01-attempt-01")
			switch test.name {
			case "нет сведений", "нет кадра":
				path := filepath.Join(dir, "continuity/M02-last.png")
				c, err := ReadContext(project, "M01", dir)
				if err != nil {
					t.Fatal(err)
				}
				prompt := c.FramePrompts.Items[0].(*dynvalue.Object)
				prompt.Set("referencePaths", &dynvalue.Array{Items: []any{rel(project, path)}})
				prompt.Set("prompt", "")
				if err := writeProjectJSON(filepath.Join(dir, "keyframe-prompts.json"), c.FramePrompts); err != nil {
					t.Fatal(err)
				}
				if test.blockImport {
					origin := production.FrameOrigin{Shot: "M02", Position: "last", SourceVideoPath: "assets/shots/M02/video.mp4", SourceVideoSHA256: digestHex(tinyPNG), FrameSHA256: digestHex(tinyPNG)}
					data, err := json.Marshal(map[string]any{"schema_version": 1, "frames": map[string]production.FrameOrigin{"M02-last.png": origin}})
					if err != nil {
						t.Fatal(err)
					}
					writeFile(t, project, filepath.Join(dir, "continuity", production.FrameOriginsFile), framesStep{JSON: data})
				} else {
					writeFile(t, project, path, framesStep{Copy: "source/locations/pier.png"})
				}
			default:
				writeFile(t, project, filepath.Join(project, "plan/project.json"), framesStep{JSON: []byte(`{"generation":{"image":{"provider":"test-agent"}}}`)})
				if test.blockImport {
					writeFile(t, project, filepath.Join(project, "plan/montage-history/0123/journal.json"), framesStep{JSON: []byte(`{"state":"publishing"}`)})
				}
			}
			view, err := w.View(project, "M01", dir)
			if err != nil {
				t.Fatal(err)
			}
			reason := view.Reasons.GenerateFrame
			if test.blockImport {
				reason = view.Reasons.Frames
			}
			if view.CanGenerateFrames != (test.want == "") || (view.Reasons.Frames != nil) != test.blockImport || (test.want != "" && (reason == nil || !strings.Contains(*reason, test.want))) {
				t.Fatalf("доступность: %v, причины %+v", view.CanGenerateFrames, view.Reasons)
			}
			if reason != nil {
				if _, err := w.GenerateFrames(context.Background(), project, "M01", dir); err == nil || err.Error() != *reason {
					t.Fatalf("создание: %v, ожидалось %s", err, *reason)
				}
			}
			images := []FrameCandidate{{ID: "K01", Path: filepath.Join(project, "source/locations/pier.png")}}
			_, err = w.ImportFrames(project, "M01", dir, images)
			if test.blockImport {
				if err == nil || err.Error() != *reason {
					t.Fatalf("импорт: %v, ожидалось %s", err, *reason)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			view, err = w.Apply(context.Background(), project, "M01", dir, w.store.Read(project, "M01").ID())
			if err != nil || view.ReplaceFrame == nil || *view.ReplaceFrame != "K01" || view.CanGenerateFrames {
				t.Fatalf("нет вопроса с заменой K01: %v, %v", view.ReplaceFrame, err)
			}
			if _, err = w.ImportFrames(project, "M01", dir, images); err != nil {
				t.Fatalf("замена кандидата: %v", err)
			}
		})
	}
}
