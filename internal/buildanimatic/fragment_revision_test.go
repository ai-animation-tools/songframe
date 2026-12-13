package buildanimatic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/acceptance"
	"songframe/internal/golden"
	"songframe/internal/projectfs"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// fragmentPreservedFiles задаёт прежние результаты и решения, которые фрагмент не публикует.
// Сами материалы проекта создаёт materialProject: только текст, без кодеков и профиля.
func fragmentPreservedFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{
		"plan/animatic/latest/film.mp4":      "прежняя полная проба",
		"plan/animatic/latest/manifest.json": "{",
		"plan/animatic/latest/README.md":     "прежнее описание",
		"plan/production-status.json":        `{"shots":{},"current_animatic_status":"approved","approved_animatic":{"note":"Не менять."}}`,
	}
	for name, data := range files {
		writeFile(t, filepath.Join(root, name), data)
	}
	return files
}

// assertFragmentPreserved сверяет неизменяемые для этой операции файлы по байтам.
func assertFragmentPreserved(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, want := range files {
		if got := string(readFile(t, filepath.Join(root, name))); got != want {
			t.Fatalf("фрагмент изменил %s", name)
		}
	}
}

// TestFragmentRevisionChangedInputs проверяет окончательную сверку после закрепления входов:
// устаревшие материалы не публикуются, форматирование и настройки генерации не мешают пробе.
func TestFragmentRevisionChangedInputs(t *testing.T) {
	for _, change := range []string{"video", "card", "track", "registry", "add-effect", "remove-effect", "accepted-path", "cancel", "write-gate", "registry-format", "generation"} {
		t.Run(change, func(t *testing.T) {
			root := materialProject(t)
			materialRuntime(t, nil)
			if change == "remove-effect" {
				materialAddEffect(t, root)
			}
			preserved := fragmentPreservedFiles(t, root)
			id := rand.Text()
			video, err := FragmentPath(id)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			blocked := false
			projectfs.SetWriteCheck("fragment-revision", func(string) []string {
				if blocked {
					return []string{"Синтетическая незавершённая публикация."}
				}
				return nil
			})
			t.Cleanup(func() { projectfs.SetWriteCheck("fragment-revision", nil) })
			once := false
			_, err = buildFragmentID(ctx, root, "M01", "M02", id, "", func(string) error {
				if once {
					return nil
				}
				once = true
				lock := projectfs.LockProject(root)
				defer lock.Unlock()
				switch change {
				case "video":
					writeFile(t, filepath.Join(root, "assets/shots/M01/video.mp4"), "новое принятое видео")
				case "card":
					writeFile(t, filepath.Join(root, "plan/animatic/cards/M02.png"), "новая карточка")
				case "track":
					writeFile(t, filepath.Join(root, "source/track.mp3"), "новая песня")
				case "registry":
					path := filepath.Join(root, "plan/scenes.json")
					writeFile(t, path, strings.ReplaceAll(string(readFile(t, path)), "Синтетическое действие А", "Изменённая постановка"))
				case "add-effect":
					materialAddEffect(t, root)
				case "remove-effect":
					if err := os.Remove(filepath.Join(root, "assets/effects/M01/recipe.json")); err != nil {
						t.Fatal(err)
					}
				case "accepted-path":
					path := filepath.Join(root, "assets/shots/M01/manifest.json")
					writeFile(t, filepath.Join(root, "assets/shots/M01/other.mp4"), "видео версии А")
					writeFile(t, path, strings.ReplaceAll(string(readFile(t, path)), "video.mp4", "other.mp4"))
				case "cancel":
					cancel()
				case "write-gate":
					blocked = true
				case "registry-format":
					path := filepath.Join(root, "plan/scenes.json")
					var value any
					if err := json.Unmarshal(readFile(t, path), &value); err != nil {
						t.Fatal(err)
					}
					data, err := json.MarshalIndent(value, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
					writeFile(t, path, string(data))
				case "generation":
					writeFile(t, filepath.Join(root, "plan/project.json"), `{"schema_version":1,"name":"Синтетическая сборка","animatic_video":"film.mp4","fps":30,"generation":{"video":{"provider":"test"}}}`)
				}
				lock.Changed()
				return nil
			})
			allowed := change == "registry-format" || change == "generation"
			if allowed {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, video)); err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil {
					t.Fatal("устаревший либо отменённый фрагмент опубликован")
				}
				if change == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, video)); !os.IsNotExist(err) {
					t.Fatalf("отказ оставил результат: %v", err)
				}
			}
			assertFragmentPreserved(t, root, preserved)
		})
	}
}

// fragmentKeyframes добавляет утверждённые исходники и обе карточки опор во входной снимок.
func fragmentKeyframes(t *testing.T, root string) []string {
	t.Helper()
	paths := []string{"plan/batches/fragment-frames/first.png", "plan/batches/fragment-frames/last.png", "plan/animatic/cards/M02.last.png"}
	for _, path := range paths {
		writeFile(t, filepath.Join(root, path), "исходная опора "+path)
	}
	materialJSON(t, filepath.Join(root, "plan/batches/fragment-frames/workflow.json"), map[string]any{"shot": "M02", "stage": "keyframes_approved", "scene_sha256": acceptance.CurrentShotFingerprint(root, "M02"), "keyframes": []any{
		map[string]any{"id": "first", "role": "first", "time_seconds": 0, "path": "first.png", "approved": true},
		map[string]any{"id": "last", "role": "last", "time_seconds": 0.4, "path": "last.png", "approved": true},
	}})
	var receipt map[string]any
	if err := json.Unmarshal(readFile(t, filepath.Join(root, "plan/animatic/cards/manifest.json")), &receipt); err != nil {
		t.Fatal(err)
	}
	entry := receipt["cards"].(map[string]any)["M02"].(map[string]any)
	last, err := sha(filepath.Join(root, paths[2]))
	if err != nil {
		t.Fatal(err)
	}
	entry["last"] = map[string]any{"path": paths[2], "sha256": last}
	frames := []any{}
	for i, path := range paths[:2] {
		digest, err := sha(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		role := []string{"first", "last"}[i]
		frames = append(frames, map[string]any{"id": role, "role": role, "time_seconds": float64(i) * 0.4, "path": path, "sha256": digest})
	}
	entry["keyframes"] = frames
	materialJSON(t, filepath.Join(root, "plan/animatic/cards/manifest.json"), receipt)
	return paths
}

// TestFragmentRevisionPinnedInputs подменяет живые видео, карточки и песню только во время
// исполнения. Даже незаметная конечной сверке подмена не попадает в кэш и готовый фрагмент.
func TestFragmentRevisionPinnedInputs(t *testing.T) {
	for _, keyframes := range []bool{false, true} {
		t.Run(map[bool]string{false: "карточка", true: "обе опоры"}[keyframes], func(t *testing.T) {
			root := materialProject(t)
			paths := []string{"assets/shots/M01/video.mp4", "plan/animatic/cards/M02.png", "source/track.mp3"}
			if keyframes {
				paths = append(paths, fragmentKeyframes(t, root)...)
			}
			materialRuntime(t, nil)
			mock := run
			run = func(ctx context.Context, program string, args ...string) ([]byte, error) {
				encode := false
				for _, arg := range args {
					if arg == "-frames:v" || arg == "concat" {
						encode = true
					}
				}
				if !encode {
					return mock(ctx, program, args...)
				}
				originals := map[string]string{}
				for _, path := range paths {
					name := filepath.Join(root, path)
					originals[name] = string(readFile(t, name))
					writeFile(t, name, "временная подмена")
				}
				data, err := mock(ctx, program, args...)
				for path, data := range originals {
					writeFile(t, path, data)
				}
				return data, err
			}
			result, err := BuildFragment(context.Background(), root, "M01", "M02", func(string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			data := string(readFile(t, filepath.Join(root, result.Value("video").(string))))
			for _, want := range []string{"видео версии А", "карточка версии А", "песня версии А"} {
				if !strings.Contains(data, want) {
					t.Fatalf("нет закреплённого входа %s: %s", want, data)
				}
			}
			if keyframes && !strings.Contains(data, "M02.last.png") {
				t.Fatal("последняя опора не прочитана из снимка")
			}
			if strings.Contains(data, "подмена") {
				t.Fatal("исполнитель прочитал живые байты")
			}
		})
	}
}

// TestFragmentRevisionReverseCompletion завершает второе задание в callback первого.
// Выданный второму путь и байты сохраняются после позднего завершения первого.
func TestFragmentRevisionReverseCompletion(t *testing.T) {
	root := materialProject(t)
	materialRuntime(t, nil)
	preserved := fragmentPreservedFiles(t, root)
	var second *toolrt.Dict
	var secondBytes string
	once := false
	first, err := BuildFragment(context.Background(), root, "M01", "M02", func(string) error {
		if once {
			return nil
		}
		once = true
		var err error
		second, err = BuildFragment(context.Background(), root, "M01", "M02", func(string) error { return nil })
		if err == nil {
			secondBytes = string(readFile(t, filepath.Join(root, second.Value("video").(string))))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Value("video") == second.Value("video") {
		t.Fatal("разные задания получили один путь")
	}
	if got := string(readFile(t, filepath.Join(root, second.Value("video").(string)))); got != secondBytes {
		t.Fatal("поздний результат заменил файл второго задания")
	}
	assertFragmentPreserved(t, root, preserved)
}

// TestFragmentRevisionIDOwnership отвергает небезопасные ID и повторное использование занятого
// назначения. Проверка CLI до подготовки не требует ни проекта, ни медиа-исполнителя.
func TestFragmentRevisionIDOwnership(t *testing.T) {
	for _, id := range []string{"", "../other", strings.Repeat("a", 26), "/tmp/result", strings.Repeat("A", 25), strings.Repeat("A", 27)} {
		if _, err := FragmentPath(id); err == nil {
			t.Fatalf("принят неверный ID %q", id)
		}
	}
	for _, args := range [][]string{{"--fragment-id", rand.Text()}, {"--from", "M01", "--to", "M02", "--fragment-id", "../other"}, {"--from", "M01", "--to", "M02", "--fragment-id", rand.Text(), "--fragment-id", rand.Text()}} {
		if output := Run(context.Background(), t.TempDir(), args); output.Code != 1 {
			t.Fatalf("CLI допустил ID: %+v", output)
		}
	}
	root := materialProject(t)
	materialRuntime(t, nil)
	id := rand.Text()
	result, err := buildFragmentID(context.Background(), root, "M01", "M02", id, "", func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, result.Value("video").(string))
	before := string(readFile(t, path))
	if _, err := buildFragmentID(context.Background(), root, "M01", "M02", id, "", func(string) error { return nil }); err == nil {
		t.Fatal("занятый ID допущен повторно")
	}
	if string(readFile(t, path)) != before {
		t.Fatal("повтор изменил завершённый результат")
	}
}

// TestFragmentRevisionCancelAtPublication отменяет задание в последней проверке шлюза,
// после подготовки ролика. Повторная проверка контекста не позволяет перенести готовый файл.
func TestFragmentRevisionCancelAtPublication(t *testing.T) {
	root := materialProject(t)
	materialRuntime(t, nil)
	preserved := fragmentPreservedFiles(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks := 0
	projectfs.SetWriteCheck("fragment-revision-cancel", func(string) []string {
		checks++
		if checks == 2 {
			cancel()
		}
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("fragment-revision-cancel", nil) })
	id := rand.Text()
	video, err := FragmentPath(id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = buildFragmentID(ctx, root, "M01", "M02", id, "", func(string) error { return nil })
	if !errors.Is(err, context.Canceled) || checks != 2 {
		t.Fatalf("отмена публикации: %v, проверок %d", err, checks)
	}
	if _, err := os.Stat(filepath.Join(root, video)); !os.IsNotExist(err) {
		t.Fatalf("отмена опубликовала файл: %v", err)
	}
	assertFragmentPreserved(t, root, preserved)
}

// TestFragmentRevisionJobInputs закрывает промежуток между кликом и вторым шагом задания:
// канонические изменения отзывают запуск до чтения звука, выходы и согласования — нет.
func TestFragmentRevisionJobInputs(t *testing.T) {
	for _, change := range []string{"registry", "track", "accepted-manifest", "source-readme", "outputs", "approval-files", "outputs-and-approvals", "registry-format", "project-format", "generation", "project-name", "video-name", "project-fps", "registry-fps"} {
		t.Run(change, func(t *testing.T) {
			root := materialProject(t)
			materialRuntime(t, nil)
			preserved := fragmentPreservedFiles(t, root)
			inputs, err := FragmentInputs(root)
			if err != nil {
				t.Fatal(err)
			}
			lock := projectfs.LockProject(root)
			switch change {
			case "registry":
				path := filepath.Join(root, "plan/scenes.json")
				writeFile(t, path, strings.ReplaceAll(string(readFile(t, path)), "Синтетическое действие А", "Постановка после запуска"))
			case "track":
				writeFile(t, filepath.Join(root, "source/track.mp3"), "Песня после запуска")
			case "accepted-manifest":
				writeFile(t, filepath.Join(root, "assets/shots/M01/manifest.json"), "Новый комплект после запуска")
			case "source-readme":
				writeFile(t, filepath.Join(root, "source/README.md"), "Новый значимый исходник")
			case "registry-format", "project-format", "generation", "project-name", "video-name", "project-fps", "registry-fps":
				name := "plan/project.json"
				if change == "registry-format" || change == "registry-fps" {
					name = "plan/scenes.json"
				}
				path := filepath.Join(root, name)
				var value map[string]any
				if err := json.Unmarshal(readFile(t, path), &value); err != nil {
					t.Fatal(err)
				}
				switch change {
				case "generation":
					value["generation"] = map[string]any{"video": map[string]any{"provider": "test"}}
				case "project-name":
					value["name"] = "Новое имя проекта"
				case "video-name":
					value["animatic_video"] = "other.mp4"
				case "project-fps", "registry-fps":
					value["fps"] = 25
				}
				data, err := json.MarshalIndent(value, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, string(data))
			}
			if change == "outputs" || change == "outputs-and-approvals" {
				for _, name := range []string{"ROADMAP.md", "plan/edit-list.md", "plan/storyboard.md", "plan/context/characters.md", "plan/audio/timing.md", "assets/shots/manifest.json", "assets/shots/M01/README.md"} {
					writeFile(t, filepath.Join(root, name), "Обновлённое производное представление")
				}
				writeFile(t, filepath.Join(root, "plan/animatic/cards/M02.png"), "карточка после обновления")
				var receipt map[string]any
				if err := json.Unmarshal(readFile(t, filepath.Join(root, "plan/animatic/cards/manifest.json")), &receipt); err != nil {
					t.Fatal(err)
				}
				digest, err := sha(filepath.Join(root, "plan/animatic/cards/M02.png"))
				if err != nil {
					t.Fatal(err)
				}
				receipt["cards"].(map[string]any)["M02"].(map[string]any)["sha256"] = digest
				materialJSON(t, filepath.Join(root, "plan/animatic/cards/manifest.json"), receipt)
			}
			if change == "approval-files" || change == "outputs-and-approvals" {
				preserved["plan/production-status.json"] = `{"shots":{},"current_animatic_status":"review","approved_animatic":null}`
				writeFile(t, filepath.Join(root, "plan/production-status.json"), preserved["plan/production-status.json"])
				writeFile(t, filepath.Join(root, "plan/scenario-workflow.json"), `{"changed":"Новое согласование"}`)
			}
			lock.Changed()
			lock.Unlock()
			allowed := change == "outputs" || change == "approval-files" || change == "outputs-and-approvals" || change == "registry-format" || change == "project-format" || change == "generation"
			currentInputs, err := FragmentInputs(root)
			if err != nil {
				t.Fatal(err)
			}
			if (currentInputs == inputs) != allowed {
				t.Fatalf("содержательная версия входов не соответствует изменению %s", change)
			}
			id := rand.Text()
			args := []string{"--from", "M01", "--to", "M02", "--fragment-id", id, "--fragment-inputs", inputs}
			if !allowed {
				checkFragmentRefusal(t, root, args, errFragmentInputsChanged, 1)
				return
			}
			before := snapshot(t, root)
			calls := watchBuild(t, nil)
			output := Run(context.Background(), root, args)
			// После склейки добавляются проверка потоков, декодирование и второй допуск к записи.
			if output.Code != 0 || output.Stderr != "" || *calls != (buildCalls{gates: 2, audio: 1, commands: 9, segments: 2, joins: 1}) {
				t.Fatalf("сборка по действующему снимку: %+v, вызовы %+v", output, calls)
			}
			video, err := FragmentPath(id)
			if err != nil {
				t.Fatal(err)
			}
			checkSegmentFiles(t, root, before, video)
			// После обновления представлений в просмотр попадает уже новая карточка.
			var result struct{ Material string }
			if err := json.Unmarshal(readFile(t, filepath.Join(root, video)), &result); err != nil {
				t.Fatal(err)
			}
			card := string(readFile(t, filepath.Join(root, "plan/animatic/cards/M02.png")))
			if result.Material != "видео версии А|"+card+"|песня версии А" {
				t.Fatalf("в просмотр попали другие материалы: %q", result.Material)
			}
			assertFragmentPreserved(t, root, preserved)
		})
	}
}

// checkFragmentRefusal проверяет причину до печати и отдельно передачу отказа через CLI.
// Неверные аргументы не доходят до проекта. Устаревший снимок сверяется под первым замком.
func checkFragmentRefusal(t *testing.T, root string, args []string, want *toolrt.Exception, gates int) {
	t.Helper()
	before := snapshot(t, root)
	calls := watchBuild(t, nil)
	check := func() {
		t.Helper()
		if *calls != (buildCalls{gates: gates}) {
			t.Fatalf("при отказе ожидалось обращений к шлюзу %d и ни одной медиакоманды, получено %+v", gates, calls)
		}
		if !maps.Equal(before, snapshot(t, root)) {
			t.Fatal("при отказе изменены файлы проекта")
		}
		if _, err := os.Stat(filepath.Join(root, FragmentDirectory)); !os.IsNotExist(err) {
			t.Fatalf("до проверки снимка занята папка результата: %v", err)
		}
	}
	parsed, exit := toolcli.Args(Parser, args)
	if exit != nil {
		t.Fatalf("аргументы не дошли до проверки снимка: %+v", exit)
	}
	var printer toolcli.Printer
	report, err := buildReport(context.Background(), root, args, parsed, printer.Print)
	if report != nil || err != want || want.Type != toolrt.ValueError || printer.String() != "" {
		t.Fatalf("потеряна исходная причина отказа снимка или выдан результат: %v", err)
	}
	check()
	*calls = buildCalls{}
	output := Run(context.Background(), root, args)
	if output.Code != 1 || output.Stdout != "" || strings.TrimSpace(want.Error()) == "" || output.Stderr != toolrt.TextMode(want.Error()+"\n") {
		t.Fatalf("не передан отказ снимка: %+v", output)
	}
	check()
}

// TestFragmentRevisionJobInputsValidation не даёт пустому, повторному или неверному токену
// отключить привязку задания. Повтор проверяется и с сокращённой записью второй опции.
func TestFragmentRevisionJobInputsValidation(t *testing.T) {
	id, token := rand.Text(), strings.Repeat("a", 64)
	command := []string{"--from", "M01", "--to", "M02", "--fragment-id", id, "--fragment-inputs"}
	for _, tc := range []struct {
		name string
		args []string
		want *toolrt.Exception
	}{
		{"empty", append(command, ""), errFragmentInputsInvalid},
		{"syntax", append(command, "не снимок"), errFragmentInputsInvalid},
		{"case", append(command, strings.Repeat("A", 64)), errFragmentInputsInvalid},
		{"short", append(command, token[:63]), errFragmentInputsInvalid},
		{"alone", []string{"--fragment-inputs", token}, errFragmentInputsUsage},
		{"no-range", []string{"--fragment-id", id, "--fragment-inputs", token}, errFragmentInputsUsage},
		{"no-id", []string{"--from", "M01", "--to", "M02", "--fragment-inputs", token}, errFragmentInputsUsage},
		{"duplicate", append(command, token, "--fragment-inputs", strings.Repeat("b", 64)), errFragmentInputsUsage},
		{"abbreviated", append(command, token, "--fragment-in="+token), errFragmentInputsUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			materialRuntime(t, nil)
			checkFragmentRefusal(t, t.TempDir(), tc.args, tc.want, 0)
		})
	}
}

// TestFragmentRevisionCLIArguments проверяет только справку и неизвестный аргумент,
// читая заданные ожидания напрямую. Общий golden harness ищет и запускает FFmpeg уже до
// выбора случаев, поэтому здесь он не вызывается; Run завершает оба пути до подготовки.
func TestFragmentRevisionCLIArguments(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "build-animatic/cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases goldenCases
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, item := range cases.Cases {
		if item.Name != "args-help" && item.Name != "args-unknown" {
			continue
		}
		t.Run(item.Name, func(t *testing.T) {
			if len(item.Steps) != 1 || item.Steps[0].Op != "run" || item.Steps[0].Expected == nil {
				t.Fatal("изменился контракт выбранного случая CLI")
			}
			step := item.Steps[0]
			output := Run(context.Background(), t.TempDir(), step.Args)
			if output.Code != step.Expected.Code || output.Stdout != step.Expected.Stdout || output.Stderr != step.Expected.Stderr {
				t.Fatalf("аргументы CLI отличаются от адресного ожидания: %+v", output)
			}
		})
		checked++
	}
	if checked != 2 {
		t.Fatalf("проверено %d случаев CLI вместо двух", checked)
	}
}
