package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"songframe/internal/animatic"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// TestAnimaticServiceRoutes проверяет допуск до создания задания. Если одновременно
// нет сценария и менеджера, пользователь сначала должен узнать об отсутствии сценария.
func TestAnimaticServiceRoutes(t *testing.T) {
	for _, test := range []struct {
		name      string
		connected bool
		registry  map[string]string
		wantErr   error
	}{
		{"empty", false, nil, animatic.ErrScenarioRequired},
		{"missing", true, nil, animatic.ErrScenarioRequired},
		{"directory", true, map[string]string{"plan/scenes.json/keep": "Не трогать"}, animatic.ErrScenarioRequired},
		{"no-manager", false, map[string]string{"plan/scenes.json": "{}"}, animatic.ErrManagerRequired},
		{"ready", true, map[string]string{
			"plan/scenes.json": `{"schema_version":1,"fps":30,"scenes":[{"id":"M01","start_frame":0,"end_frame_exclusive":30}]}`,
		}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			project, local := t.TempDir(), t.TempDir()
			if test.connected {
				writeFiles(t, project, map[string]string{
					"plan/project.json": `{"schema_version":1,"name":"Проверка допуска","fps":30,"animatic_video":"preview.mp4"}`,
					"source/track.mp3":  "Исходная песня",
				})
			}
			writeFiles(t, project, test.registry)

			manager := jobs.New(local, jobs.Options{SkipRestore: true})
			t.Cleanup(func() { _ = manager.Shutdown(context.Background(), "конец теста") })
			var calls atomic.Int32
			service := NewAnimaticService(nil)
			if test.connected {
				run := func(context.Context, string, string, []string) (tools.Result, error) {
					calls.Add(1)
					return tools.Result{Code: new(0)}, nil
				}
				service = &AnimaticService{service: animatic.NewService(manager, run)}
			}

			tree := func(root string) string {
				t.Helper()
				digest, err := golden.TreeDigest(root)
				if err != nil {
					t.Fatal(err)
				}
				return digest
			}
			files, history := tree(project), tree(local)
			// Чтение и отказ не оставляют даже записи задания. При допуске только
			// менеджер пишет историю, инструменты подставные и проект не меняют.
			checkEffects := func(action string, started int) {
				t.Helper()
				count, runs := len(manager.List()), int(calls.Load())
				if count != started || runs != 2*started {
					t.Fatalf("%s: заданий %d, вызовов %d, ожидалось %d и %d", action, count, runs, started, 2*started)
				}
				if tree(project) != files || (started == 0 && tree(local) != history) {
					t.Fatalf("%s: изменились файлы проекта или история заданий", action)
				}
			}

			view, err := service.View(project)
			if err != nil {
				t.Fatal(err)
			}
			checkEffects("View", 0)
			// Текст в problems должен совпадать с пояснением отказа. Сохраняем
			// проверку всех полей JSON, в том числе пустых массивов вместо null.
			problems := []string{}
			if test.wantErr == animatic.ErrScenarioRequired {
				problems = append(problems, animatic.ErrScenarioRequired.Error())
			}
			raw, err := json.Marshal(problems)
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertValue(t, []byte(`{"built":null,"shots":[],"cardsFresh":false,"problems":`+string(raw)+`}`), view, "")

			started := 0
			checkJob := func(action string, job jobs.Info, err error) {
				t.Helper()
				if test.wantErr != nil {
					checkEffects(action, 0)
					if job.ID != "" || !errors.Is(err, test.wantErr) {
						t.Fatalf("%s: задание %q, отказ %v, ожидался %v", action, job.ID, err, test.wantErr)
					}
					if err.Error() == "" || err.Error() != test.wantErr.Error() {
						t.Fatalf("%s: искажено пояснение отказа: %v", action, err)
					}
					return
				}
				if err != nil || job.ID == "" {
					t.Fatalf("%s: задание не создано: %v", action, err)
				}
				final, err := manager.Wait(t.Context(), job.ID)
				if err != nil || final.Status != jobs.StatusDone {
					t.Fatalf("%s: задание не завершено: %+v, %v", action, final, err)
				}
				started++
				checkEffects(action, started)
			}
			check, err := service.Build(project, true)
			checkJob("Проверить", check, err)
			build, err := service.Build(project, false)
			checkJob("Собрать", build, err)
			fragment, err := service.Fragment(project, "M01", "M01")
			checkJob("Фрагмент", fragment.Job, err)
			if (fragment.Video != "") != (test.wantErr == nil) {
				t.Fatalf("путь фрагмента не соответствует допуску: %q", fragment.Video)
			}
		})
	}
}
