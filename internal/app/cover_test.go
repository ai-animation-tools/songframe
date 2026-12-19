package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"songframe/internal/covergen"
	"songframe/internal/mediatest"
	"songframe/internal/projectfs"
	"songframe/internal/wire"
)

// newReferenceSession создаёт сессию референса на провайдере-агенте реестра без проверки выбора.
func newReferenceSession(t *testing.T, options covergen.Options) (*covergen.Generator, string) {
	t.Helper()
	project := t.TempDir()
	writeFiles(t, project, map[string]string{
		"plan/project.json": `{"name": "Клип", "generation": {"image": {"provider": "codex", "provider_selected": true}}}`,
	})
	options.Reference = true
	options.AssertSelection = func(string) error { return nil }
	options.ReadImage = covergen.ReadImage
	generator := covergen.New(options)
	t.Cleanup(func() { _ = generator.Shutdown() })
	session, err := generator.Create(project, "Референс", nil)
	if err != nil {
		t.Fatal(err)
	}
	return generator, session.ID
}

// referenceWindow сохраняет обработчики, которые маршруты назначают настоящему окну Wails.
type referenceWindow struct {
	application.Window
	id       uint
	handlers map[events.WindowEventType]func(*application.WindowEvent)
}

func (w *referenceWindow) ID() uint { return w.id }

func (w *referenceWindow) OnWindowEvent(event events.WindowEventType, handler func(*application.WindowEvent)) func() {
	if w.handlers == nil {
		w.handlers = make(map[events.WindowEventType]func(*application.WindowEvent))
	}
	w.handlers[event] = handler
	return func() { delete(w.handlers, event) }
}

// TestReferenceWindowCleanup проверяет оба события окна с готовой и пустой сессиями.
// В том же проекте остаётся сессия второго окна, её закрывать и архивировать нельзя.
func TestReferenceWindowCleanup(t *testing.T) {
	for name, event := range map[string]events.WindowEventType{
		"закрытие":     events.Common.WindowClosing,
		"перезагрузка": events.Common.WindowRuntimeReady,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkReferenceWindowCleanup(t, event) })
		})
	}
}

// checkReferenceWindowCleanup ждёт завершения фоновых вызовов через synctest.
// Сам отказ View ещё не доказывает, что Close успел записать квитанцию.
func checkReferenceWindowCleanup(t *testing.T, event events.WindowEventType) {
	prepares, runs := 0, 0
	generator, id := newReferenceSession(t, covergen.Options{
		Prepare: func(_ context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
			prepares++
			return &covergen.Candidate{Provider: "codex", RequestSha: "request", Generate: func(context.Context, bool) (string, error) {
				runs++
				path := filepath.Join(input.WorkDir, "original.png")
				return path, os.WriteFile(path, mediatest.BuiltinPNG, 0644)
			}}, nil
		},
	})
	project, err := generator.Project(id)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := generator.Prepare(id, nil)
	if err != nil || prepared.ApprovalToken == nil {
		t.Fatalf("подготовка: %+v, %v", prepared, err)
	}
	if _, err := generator.Generate(id, "request", &covergen.Approval{ApprovalToken: *prepared.ApprovalToken, PromptConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	service := NewReferenceImagesService(generator, nil)
	ready, err := service.View(id)
	if err != nil || ready.Status != covergen.StatusReady || ready.Image == nil {
		t.Fatalf("готовая попытка: %+v, %v", ready, err)
	}
	idle, err := generator.Create(project, "Без попыток", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := generator.Create(project, "Другая", nil)
	if err != nil {
		t.Fatal(err)
	}

	routes := service.routes
	owner := &referenceWindow{id: 1}
	neighbor := &referenceWindow{id: 2}
	routes.own(owner, id)
	routes.own(owner, idle.ID)
	routes.own(neighbor, other.ID)
	routes.projects[id], routes.projects[idle.ID], routes.projects[other.ID] = project, project, project
	before, dirs := treeOf(t, project)
	root := "plan/reference-images/" + id + "/"
	original, err := filepath.Rel(project, ready.Image.Path)
	if err != nil || before[filepath.ToSlash(original)] != hashText(string(mediatest.BuiltinPNG)) || before[root+"session.json"] == "" {
		t.Fatal("до закрытия в архиве нет оригинала или квитанции")
	}
	handler := owner.handlers[event]
	if handler == nil {
		t.Fatal("окно не подписано на событие")
	}
	handler(application.NewWindowEvent())
	synctest.Wait()

	if len(routes.owners) != 1 || !maps.Equal(routes.owners[neighbor.id], map[string]bool{other.ID: true}) ||
		!maps.Equal(routes.projects, map[string]string{other.ID: project}) {
		t.Fatalf("после события остались неверные связи окон и проектов: %v, %v", routes.owners, routes.projects)
	}
	for _, closedID := range []string{id, idle.ID} {
		var closed *covergen.SessionClosedError
		if result, err := service.View(closedID); !errors.As(err, &closed) || !closed.Reference || !reflect.DeepEqual(result, wire.Fill(covergen.Session{})) {
			t.Fatalf("просмотр закрытой сессии: %+v, %v", result, err)
		}
		if result, err := generator.Prepare(closedID, nil); !errors.As(err, &closed) || !closed.Reference || !reflect.DeepEqual(result, covergen.Session{}) {
			t.Fatalf("повторная подготовка закрытой сессии: %+v, %v", result, err)
		}
	}
	if current, err := service.View(other.ID); err != nil || !reflect.DeepEqual(current, wire.Fill(other)) {
		t.Fatalf("сессия другого окна изменилась: %+v, %v", current, err)
	}
	if prepares != 1 || runs != 1 {
		t.Fatalf("подготовок %d, запусков %d, ожидалось по одному", prepares, runs)
	}

	// У готовой попытки квитанция и оригинал уже есть. Добавиться должна только квитанция пустой сессии.
	receipt := "plan/reference-images/" + idle.ID + "/session.json"
	var saved covergen.Session
	if ok, err := projectfs.ReadJSON(filepath.Join(project, receipt), &saved); err != nil || !ok || !reflect.DeepEqual(saved, idle) {
		t.Fatalf("квитанция пустой сессии: %+v, %v", saved, err)
	}
	after, afterDirs := treeOf(t, project)
	delete(after, receipt)
	if !maps.Equal(before, after) || !slices.Equal(dirs, afterDirs) {
		t.Fatal("закрытие изменило архив попытки или другие файлы проекта")
	}
}

// TestReferenceAttachTarget — повтор привязки той же сессии к другой сущности отклоняется до
// любых записей; повтор для той же сущности снова проходит обычную проверку сессии.
func TestReferenceAttachTarget(t *testing.T) {
	generator, id := newReferenceSession(t, covergen.Options{})
	service := NewReferenceImagesService(generator, nil)
	service.attached[id] = "oleg"
	if err := service.Attach(id, "boat", ""); err == nil || err.Error() != textTargetChanged {
		t.Fatalf("другая сущность: %v", err)
	}
	if err := service.Attach(id, "oleg", ""); err == nil || err.Error() == textTargetChanged {
		t.Fatalf("та же сущность без готового изображения: %v", err)
	}
}
