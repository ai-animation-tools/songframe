package animatic

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"songframe/internal/buildanimatic"
	"songframe/internal/golden"
	"songframe/internal/jobs"
	"songframe/internal/tools"
)

// fragmentServiceInputs создаёт минимальный корректный сценарий и маркер только для
// снимка сервиса. Runner остаётся подставным: эти входы не запускают обработку медиа.
func fragmentServiceInputs(t *testing.T, project string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"plan/project.json": `{"schema_version":1,"name":"Проверка задания","fps":30,"animatic_video":"preview.mp4"}`,
		"plan/scenes.json":  `{"schema_version":1,"fps":30,"audio":{"path":"source/track.mp3","end_seconds":1},"references":{},"sequences":[{"id":"intro","title":"Начало"}],"scenes":[{"id":"M01","sequence":"intro","start_frame":0,"end_frame_exclusive":30,"camera":"Статика","action":"Свет загорается.","references":[],"state_from":null,"state_changes":{}}]}`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBuildJobSteps проверяет обе кнопки аниматика через настоящий менеджер.
// При одинаковом выводе исход определяет код инструмента. Сам сервис проект не пишет.
func TestBuildJobSteps(t *testing.T) {
	const (
		viewsError = "Не удалось обновить представления"
		buildError = "Карточки устарели"
		output     = "M01 подготовлена"
	)
	for _, mode := range []struct {
		name         string
		planOnly     bool
		command      []string
		title, label string
	}{
		{"check", true, []string{"build_animatic", "--plan-only"}, textCheckTitle, textCheckInputsStep},
		{"build", false, []string{"build_animatic"}, textBuildTitle, textBuildStep},
	} {
		for _, test := range []struct {
			name                 string
			viewsCode, buildCode int
			stderr               string
			wantStatus           jobs.Status
			wantCode             int
			wantError            *string
		}{
			{"success", 0, 0, buildError, jobs.StatusDone, 0, nil},
			{"views", 7, 0, buildError, jobs.StatusFailed, 7, new(viewsError)},
			{"build-stderr", 0, 1, buildError, jobs.StatusFailed, 1, new(buildError)},
			{"build-stdout", 0, 9, "", jobs.StatusFailed, 9, new(output)},
		} {
			t.Run(mode.name+"/"+test.name, func(t *testing.T) {
				project := statusProject(t)
				before, err := golden.TreeDigest(project)
				if err != nil {
					t.Fatal(err)
				}
				views := tools.Result{Code: new(test.viewsCode), Stderr: viewsError + "\n"}
				build := tools.Result{Code: new(test.buildCode), Stdout: output + "\n", Stderr: " " + test.stderr + "\n"}
				var calls [][]string
				run := func(_ context.Context, root, name string, args []string) (tools.Result, error) {
					if root != project {
						t.Errorf("инструмент %s получил чужой проект %q", name, root)
					}
					calls = append(calls, append([]string{name}, args...))
					if name == "update_scene_views" {
						return views, nil
					}
					return build, nil
				}
				manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
				info, err := NewService(manager, run).Build(project, mode.planOnly)
				if err != nil {
					t.Fatal(err)
				}
				final, err := manager.Wait(context.Background(), info.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(manager.List()) != 1 || final.Project == nil || *final.Project != project || final.Kind != jobs.KindAnimatic {
					t.Fatalf("ожидалось одно задание аниматика текущего проекта: %+v", final)
				}
				if final.Status != test.wantStatus || final.Code == nil || *final.Code != test.wantCode || final.CancelledByUser {
					got, _ := json.Marshal(final)
					t.Fatalf("ожидались %s и код %d без отмены, итог %s", test.wantStatus, test.wantCode, got)
				}

				wantCalls := [][]string{{"update_scene_views"}, mode.command}
				steps := []jobs.StepInfo{
					{Tool: "update_scene_views", Label: textUpdateViewsStep, Status: jobs.StepDone, Code: new(0)},
					{Tool: "build_animatic", Label: mode.label, Status: jobs.StepDone, Code: new(0)},
				}
				if test.viewsCode != 0 {
					wantCalls = wantCalls[:1]
					steps[0].Status, steps[0].Code = jobs.StepFailed, new(test.viewsCode)
					steps[1].Status, steps[1].Code = jobs.StepPending, nil
				} else if test.buildCode != 0 {
					steps[1].Status, steps[1].Code = jobs.StepFailed, new(test.buildCode)
				}
				if !reflect.DeepEqual(calls, wantCalls) {
					t.Errorf("вызовы %v, ожидались %v", calls, wantCalls)
				}
				if !reflect.DeepEqual(final.Steps, steps) {
					got, _ := json.Marshal(final.Steps)
					want, _ := json.Marshal(steps)
					t.Errorf("шаги %s, ожидались %s", got, want)
				}
				after, err := golden.TreeDigest(project)
				if err != nil {
					t.Fatal(err)
				}
				if after != before {
					t.Error("изменились файлы проекта при подставных инструментах")
				}

				// Краткая причина берётся из stderr сбойного шага или из stdout при пустом stderr.
				// В журнале сохраняются оба потока, в том числе при успешном завершении.
				if final.Title != mode.title {
					t.Errorf("заголовок %q, ожидался %q", final.Title, mode.title)
				}
				if !reflect.DeepEqual(final.Error, test.wantError) {
					got, _ := json.Marshal(final.Error)
					want, _ := json.Marshal(test.wantError)
					t.Errorf("причина %s, ожидалась %s", got, want)
				}
				if !strings.Contains(final.Log, views.Stderr) || (test.viewsCode == 0 && !strings.Contains(final.Log, build.Stdout+build.Stderr)) {
					t.Errorf("потерян вывод инструмента: %q", final.Log)
				}
			})
		}
	}
}

// TestFragmentJobSteps — задание фрагмента: вид tool, аргументы диапазона и отказ без задания
// при номере плана, похожем на опцию.
func TestFragmentJobSteps(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	fragmentServiceInputs(t, project)
	var calls [][]string
	run := func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
		calls = append(calls, append([]string{name}, args...))
		code := 0
		return tools.Result{Code: &code}, nil
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewService(manager, run)
	if _, err := service.Fragment(project, "--plan-only", "M02"); err == nil || err.Error() != textShotInvalid {
		t.Fatalf("ошибка %v", err)
	}
	fragment, err := service.Fragment(project, "M02", "M04")
	if err != nil {
		t.Fatal(err)
	}
	final, err := manager.Wait(context.Background(), fragment.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSuffix(strings.TrimPrefix(fragment.Video, buildanimatic.FragmentDirectory+"/"), "/fragment.mp4")
	if path, err := buildanimatic.FragmentPath(id); err != nil || path != fragment.Video || fragment.From != "M02" || fragment.To != "M04" {
		t.Fatalf("результат задания: %+v %v", fragment, err)
	}
	inputs, err := buildanimatic.FragmentInputs(project)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"update_scene_views"}, {"build_animatic", "--from", "M02", "--to", "M04", "--fragment-id", id, "--fragment-inputs", inputs}}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("вызовы %v", calls)
	}
	if final.Status != jobs.StatusDone || final.Kind != jobs.KindTool || final.Title != "Фрагмент аниматика M02–M04" {
		t.Fatalf("итог %+v", final)
	}
}

// TestFragmentRevisionJobsOwnResults сверяет привязку двух заданий к собственным диапазонам и
// файлам. Настоящий менеджер запускает только подставной runner, не инструменты и не кодеки.
func TestFragmentRevisionJobsOwnResults(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	fragmentServiceInputs(t, project)
	var mu sync.Mutex
	var commands [][]string
	runner := func(_ context.Context, _ string, name string, args []string) (tools.Result, error) {
		if name == "build_animatic" {
			mu.Lock()
			commands = append(commands, append([]string(nil), args...))
			mu.Unlock()
		}
		code := 0
		return tools.Result{Code: &code, Stdout: "Произвольный журнал без пути результата."}, nil
	}
	manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
	service := NewService(manager, runner)
	first, err := service.Fragment(project, "M01", "M02")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Fragment(project, "M03", "M03")
	if err != nil {
		t.Fatal(err)
	}
	if first.Video == second.Video || first.Job.ID == second.Job.ID {
		t.Fatal("два задания разделили результат")
	}
	for _, result := range []Fragment{first, second} {
		final, err := manager.Wait(context.Background(), result.Job.ID)
		if err != nil || final.Status != jobs.StatusDone {
			t.Fatalf("задание: %+v %v", final, err)
		}
		id := strings.TrimSuffix(strings.TrimPrefix(result.Video, buildanimatic.FragmentDirectory+"/"), "/fragment.mp4")
		path, err := buildanimatic.FragmentPath(id)
		if err != nil || path != result.Video {
			t.Fatalf("путь задания: %+v %v", result, err)
		}
		inputs, err := buildanimatic.FragmentInputs(project)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"--from", result.From, "--to", result.To, "--fragment-id", id, "--fragment-inputs", inputs}
		mu.Lock()
		found := false
		for _, command := range commands {
			if reflect.DeepEqual(command, want) {
				found = true
			}
		}
		mu.Unlock()
		if !found {
			t.Fatalf("путь не закреплён за командой задания: %+v", result)
		}
	}
}

// TestFragmentRevisionJobStartSnapshot меняет вход в первом подставном шаге настоящего задания.
// Второй шаг получает именно исходный снимок; новый путь результата не извлекается из stdout.
func TestFragmentRevisionJobStartSnapshot(t *testing.T) {
	for _, change := range []string{"registry", "track", "accepted-manifest", "outputs-and-approvals", "registry-format", "project-format", "generation"} {
		t.Run(change, func(t *testing.T) {
			project := t.TempDir()
			write := func(name, text string) {
				path := filepath.Join(project, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			fragmentServiceInputs(t, project)
			write("source/track.mp3", "Исходная песня")
			write("assets/shots/M01/manifest.json", "Исходный комплект")
			expected, err := buildanimatic.FragmentInputs(project)
			if err != nil {
				t.Fatal(err)
			}
			var command []string
			runner := func(_ context.Context, _ string, name string, args []string) (tools.Result, error) {
				code := 0
				if name == "update_scene_views" {
					switch change {
					case "registry":
						path := filepath.Join(project, "plan/scenes.json")
						data, err := os.ReadFile(path)
						if err != nil {
							return tools.Result{}, err
						}
						write("plan/scenes.json", strings.ReplaceAll(string(data), "Свет загорается.", "Свет гаснет."))
					case "track":
						write("source/track.mp3", "Песня после клика")
					case "accepted-manifest":
						write("assets/shots/M01/manifest.json", "Комплект после клика")
					case "registry-format", "project-format", "generation":
						name := "plan/project.json"
						if change == "registry-format" {
							name = "plan/scenes.json"
						}
						data, err := os.ReadFile(filepath.Join(project, name))
						if err != nil {
							return tools.Result{}, err
						}
						var value map[string]any
						if err := json.Unmarshal(data, &value); err != nil {
							return tools.Result{}, err
						}
						if change == "generation" {
							value["generation"] = map[string]any{"video": map[string]any{"provider": "test"}}
						}
						data, err = json.MarshalIndent(value, "", "  ")
						if err != nil {
							return tools.Result{}, err
						}
						write(name, string(data))
					case "outputs-and-approvals":
						for _, name := range []string{"ROADMAP.md", "plan/storyboard.md", "plan/animatic/cards/M01.png", "plan/production-status.json", "plan/scenario-workflow.json", "assets/shots/M01/README.md"} {
							write(name, "Обновлённый выход или согласование")
						}
					}
				} else if name == "build_animatic" {
					command = append([]string(nil), args...)
					current, err := buildanimatic.FragmentInputs(project)
					if err != nil {
						return tools.Result{}, err
					}
					if current != args[len(args)-1] {
						code = 1
					}
				}
				return tools.Result{Code: &code, Stdout: "Произвольный журнал.", Stderr: "Снимок входов проверен."}, nil
			}
			manager := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			fragment, err := NewService(manager, runner).Fragment(project, "M01", "M02")
			if err != nil {
				t.Fatal(err)
			}
			final, err := manager.Wait(context.Background(), fragment.Job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(command) != 8 || command[6] != "--fragment-inputs" || command[7] != expected {
				t.Fatalf("снимок выбран после первого шага: %v", command)
			}
			want := jobs.StatusFailed
			if change == "outputs-and-approvals" || change == "registry-format" || change == "project-format" || change == "generation" {
				want = jobs.StatusDone
			}
			if final.Status != want {
				t.Fatalf("первый шаг подменил основу задания: %+v", final)
			}
		})
	}
}
