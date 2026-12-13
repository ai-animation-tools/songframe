package buildanimatic

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediacmd"
	"songframe/internal/projectfs"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// baseProject — копия входного клипа эталона (два плана: принятый монтаж и карточка).
func baseProject(t *testing.T) string {
	t.Helper()
	requireMedia(t, "")
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	return copyTree(t, filepath.Join(root, domain, "base"))
}

// withRun подменяет запуск команд сборки на время теста.
func withRun(t *testing.T, wrap func(next func(ctx context.Context, program string, args ...string) ([]byte, error)) func(ctx context.Context, program string, args ...string) ([]byte, error)) {
	t.Helper()
	saved := run
	run = wrap(saved)
	t.Cleanup(func() { run = saved })
}

func isNullDecode(args []string) bool {
	return len(args) >= 3 && strings.Join(args[len(args)-3:], " ") == "-f null -"
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// buildCalls разделяет допуск к проекту, чтение песни и команды сборки.
// Команды включают запрос версии, проверки потоков и декодирование результата.
type buildCalls struct {
	gates, audio, commands, segments, joins int
}

// watchBuild считает обращения поверх настоящего или подставного исполнителя.
// Сбой склейки при необходимости подставляется после подготовки обоих сегментов.
func watchBuild(t *testing.T, joinErr error) *buildCalls {
	t.Helper()
	calls := &buildCalls{}
	projectfs.SetWriteCheck("build-calls", func(string) []string {
		calls.gates++
		return nil
	})
	t.Cleanup(func() { projectfs.SetWriteCheck("build-calls", nil) })
	audio := audioDuration
	t.Cleanup(func() { audioDuration = audio })
	audioDuration = func(ctx context.Context, path string) (toolrt.Decimal, error) {
		calls.audio++
		return audio(ctx, path)
	}
	withRun(t, func(next func(context.Context, string, ...string) ([]byte, error)) func(context.Context, string, ...string) ([]byte, error) {
		return func(ctx context.Context, program string, args ...string) ([]byte, error) {
			calls.commands++
			if slices.Contains(args, "-frames:v") {
				calls.segments++
			}
			if slices.Contains(args, "concat") {
				calls.joins++
				if joinErr != nil {
					return nil, joinErr
				}
			}
			return next(ctx, program, args...)
		}
	})
	return calls
}

// checkSegmentFiles разрешает только две новые пары «сегмент и квитанция»
// и, при успешном просмотре, файл именно этого задания. Остальные файлы неизменны.
func checkSegmentFiles(t *testing.T, root string, before map[string]string, video string) {
	t.Helper()
	after := snapshot(t, root)
	if video != "" {
		if after[video] == "" || before[video] != "" {
			t.Fatalf("не создан отдельный результат %s", video)
		}
		delete(after, video)
	}
	var cache artifactCache
	pairs := 0
	for name := range after {
		if !segmentPattern.MatchString(name) || !strings.HasSuffix(name, ".mp4") {
			continue
		}
		base := strings.TrimSuffix(name, ".mp4")
		if _, ok := cache.lookup(filepath.Base(base), filepath.Join(root, name), filepath.Join(root, base+".json")); !ok {
			t.Fatalf("сегмент без действительной квитанции %s", name)
		}
		delete(after, name)
		delete(after, base+".json")
		pairs++
	}
	if pairs != 2 {
		t.Fatalf("пар файлов кэша %d вместо двух", pairs)
	}
	if !maps.Equal(before, after) {
		t.Fatal("изменились файлы за пределами сегментов и результата задания")
	}
}

// TestFailedEncodingPreservesLatest — сбой финальной склейки после подготовки фрагментов не
// трогает прежний latest, включая прежнюю HTML-страницу.
func TestFailedEncodingPreservesLatest(t *testing.T) {
	project := baseProject(t)
	latest := filepath.Join(project, "plan/animatic/latest")
	previous := map[string]string{
		"test-output.mp4": "previous video", "manifest.json": `{"video_file": "test-output.mp4"}`,
		"README.md": "Прежнее описание", "index.html": "previous HTML page",
	}
	for name, text := range previous {
		writeFile(t, filepath.Join(latest, name), text)
	}
	before := snapshot(t, project)
	const message = "Ошибка финального кодирования"
	failure := toolrt.New(toolrt.ValueError, message)
	calls := watchBuild(t, failure)
	output := Run(context.Background(), project, nil)
	// Версия, проверка принятого видео, два кодирования с проверками и склейка.
	if *calls != (buildCalls{gates: 1, audio: 1, commands: 7, segments: 2, joins: 1}) {
		t.Fatalf("вызовы при сбое склейки: %+v", calls)
	}
	progress := "M01 " + textSegmentPrepared + "\nM02 " + textSegmentPrepared + "\n"
	if output.Code != 1 || output.Stderr != toolrt.TextMode(message+"\n") || output.Stdout != toolrt.TextMode(progress) {
		t.Fatalf("исход %+v", output)
	}
	checkSegmentFiles(t, project, before, "")
	if entries, err := os.ReadDir(latest); err != nil || len(entries) != len(previous) {
		t.Fatalf("latest %v: %v", entries, err)
	}

	// Явный повтор берёт оба сегмента из кэша. До оформления CLI доступна сама ошибка.
	warm := snapshot(t, project)
	*calls = buildCalls{}
	report, err := Build(context.Background(), project, false, func(string) error { return nil })
	if report != nil || !errors.Is(err, failure) || err.Error() != message {
		t.Fatalf("склейка не вернула исходную ошибку: %v", err)
	}
	if *calls != (buildCalls{gates: 1, audio: 1, commands: 2, joins: 1}) || !maps.Equal(warm, snapshot(t, project)) {
		t.Fatalf("повтор изменил проект или заново подготовил сегменты: %+v", calls)
	}
}

// TestChangesDuringBuild — входы, изменённые между кодированием и публикацией, останавливают
// сборку без замены latest; изменение только настроек генерации или оформления сценария — нет.
func TestChangesDuringBuild(t *testing.T) {
	cases := []struct {
		name, file, text, message string
	}{
		{"generation", "plan/project.json", `{"schema_version": 1, "name": "Тестовый клип", "animatic_video": "test-output.mp4", "fps": 30, "generation": {"video": {"provider": "test", "model": "новая"}}}`, ""},
		{"project", "plan/project.json", `{"schema_version": 1, "name": "Изменилось во время сборки", "animatic_video": "test-output.mp4", "fps": 30}`, textProjectChanged},
		{"registry", "plan/scenes.json", "action", textRegistryChanged},
		{"registry-format", "plan/scenes.json", "", ""},
		{"track", "source/track.mp3", "", textTrackChanged},
		{"input", "plan/animatic/cards/M02.png", "", textInputChanged},
		{"card-source", "source/pier.png", "", textCardSourceChanged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			project := baseProject(t)
			first := Run(context.Background(), project, nil)
			if first.Code != 0 {
				t.Fatalf("первая сборка %+v", first)
			}
			manifest := filepath.Join(project, "plan/animatic/latest/manifest.json")
			before := readFile(t, manifest)
			withRun(t, func(next func(context.Context, string, ...string) ([]byte, error)) func(context.Context, string, ...string) ([]byte, error) {
				return func(ctx context.Context, program string, args ...string) ([]byte, error) {
					result, err := next(ctx, program, args...)
					if isNullDecode(args) {
						path := filepath.Join(project, filepath.FromSlash(c.file))
						text := c.text
						switch text {
						case "":
							text = string(readFile(t, path)) + " "
						case "action":
							text = strings.Replace(string(readFile(t, path)), `"action": "`, `"action": "Правка во время сборки. `, 1)
						}
						writeFile(t, path, text)
					}
					return result, err
				}
			})
			output := Run(context.Background(), project, nil)
			if c.message == "" {
				if output.Code != 0 {
					t.Fatalf("исход %+v", output)
				}
				return
			}
			if output.Code != 1 || output.Stderr != c.message+"\n" {
				t.Fatalf("исход %+v", output)
			}
			if string(readFile(t, manifest)) != string(before) {
				t.Fatal("latest изменён")
			}
		})
	}
}

// TestInvalidMediaChecks — проверки ffprobe фрагмента и готового MP4: число кадров фрагмента,
// формат результата и длина звука (подмена ответа ffprobe).
func TestInvalidMediaChecks(t *testing.T) {
	stream := func(info map[string]any, kind string) map[string]any {
		for _, item := range info["streams"].([]any) {
			if value := item.(map[string]any); value["codec_type"] == kind {
				return value
			}
		}
		t.Fatalf("нет потока %s", kind)
		return nil
	}
	cases := []struct {
		name, match string
		change      func(info map[string]any)
		message     string
	}{
		{"segment", string(filepath.Separator) + ".pending-", func(info map[string]any) { stream(info, "video")["nb_frames"] = "11" }, textSegmentInvalid},
		{"result-frames", "test-output.mp4", func(info map[string]any) { stream(info, "video")["nb_frames"] = "23" }, textResultInvalid},
		{"result-chapters", "test-output.mp4", func(info map[string]any) { info["chapters"] = []any{} }, textResultInvalid},
		{"result-channels", "test-output.mp4", func(info map[string]any) { stream(info, "audio")["channels"] = 1 }, textResultInvalid},
		{"result-rate", "test-output.mp4", func(info map[string]any) { stream(info, "audio")["sample_rate"] = "48000" }, textResultInvalid},
		{"result-audio", "test-output.mp4", func(info map[string]any) { stream(info, "audio")["duration"] = "0.804" }, textAudioChanged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			project := baseProject(t)
			withRun(t, func(next func(context.Context, string, ...string) ([]byte, error)) func(context.Context, string, ...string) ([]byte, error) {
				return func(ctx context.Context, program string, args ...string) ([]byte, error) {
					result, err := next(ctx, program, args...)
					if err == nil && program == mediacmd.FFprobe() && strings.Contains(args[len(args)-1], c.match) {
						var info map[string]any
						if err := json.Unmarshal(result, &info); err != nil {
							t.Fatal(err)
						}
						c.change(info)
						if result, err = json.Marshal(info); err != nil {
							t.Fatal(err)
						}
					}
					return result, err
				}
			})
			output := Run(context.Background(), project, nil)
			if output.Code != 1 || output.Stderr != c.message+"\n" {
				t.Fatalf("исход %+v", output)
			}
			if _, err := os.Stat(filepath.Join(project, "plan/animatic/latest")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("latest создан")
			}
		})
	}
}

// TestCachePartialAndCorrupted — повреждённая производная и потерянная квитанция
// пересоздаются, прерванная запись не считается готовой.
func TestCachePartialAndCorrupted(t *testing.T) {
	cache := &artifactCache{directory: t.TempDir()}
	calls := 0
	producer := func(path string) (any, error) {
		calls++
		if err := os.WriteFile(path, []byte("готовая производная"), 0o644); err != nil {
			return nil, err
		}
		return toolcli.Record("valid", true), nil
	}
	recipe := toolcli.Record("input", "one")
	first, err := cache.obtain("sample", recipe, ".bin", producer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.obtain("sample", recipe, ".bin", producer); err != nil || calls != 1 {
		t.Fatalf("тёплое обращение: %v, вызовов %d", err, calls)
	}
	writeFile(t, first, "broken")
	if _, err := cache.obtain("sample", recipe, ".bin", producer); err != nil || calls != 2 {
		t.Fatalf("повреждённая производная: %v, вызовов %d", err, calls)
	}
	key, artifact, receipt, err := cache.paths("sample", recipe, ".bin")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.obtain("sample", recipe, ".bin", producer); err != nil || calls != 3 {
		t.Fatalf("без квитанции: %v, вызовов %d", err, calls)
	}
	if _, hit := cache.lookup(key, artifact, receipt); !hit {
		t.Fatal("готовая запись не найдена")
	}
	interrupted := toolcli.Record("input", "two")
	before := snapshot(t, cache.directory)
	failure := errors.New("Прервано")
	attempts, events := 0, len(cache.events)
	path, err := cache.obtain("sample", interrupted, ".bin", func(path string) (any, error) {
		attempts++
		writeFile(t, path, "partial")
		return nil, failure
	})
	if !errors.Is(err, failure) || err.Error() != failure.Error() {
		t.Fatalf("потеряна ошибка записи: %v", err)
	}
	if path != "" || attempts != 1 || len(cache.events) != events || !maps.Equal(before, snapshot(t, cache.directory)) {
		t.Fatalf("прерванная запись изменила кэш: путь %q, попыток %d, новых событий %d", path, attempts, len(cache.events)-events)
	}
	if leftovers, err := filepath.Glob(filepath.Join(cache.directory, "sample", ".pending-*")); err != nil || len(leftovers) > 0 {
		t.Fatalf("временные папки %v: %v", leftovers, err)
	}
	// Повтор должен создать запись, следующее обращение — прочитать её без записи.
	for _, hit := range []bool{false, true} {
		got, err := cache.obtain("sample", interrupted, ".bin", producer)
		events++
		if err != nil || calls != 4 || len(cache.events) != events || cache.events[events-1].hit != hit {
			t.Fatalf("повтор после обрыва: %v, вызовов %d, ожидали попадание %t", err, calls, hit)
		}
		if got == first || string(readFile(t, got)) != "готовая производная" {
			t.Fatal("не получен готовый файл второго рецепта")
		}
	}
}

// TestFrameRounding — frame(): половина кадра округляется от нуля.
func TestFrameRounding(t *testing.T) {
	for text, want := range map[string]string{"0": "0", "0.4": "12", "0.0166666": "0", "0.0166667": "1", "1.05": "32", "-0.05": "-2"} {
		got, err := frame(text, 30)
		if err != nil || got.String() != want {
			t.Fatalf("frame(%s) = %v %v, ждали %s", text, got, err, want)
		}
	}
}

// TestFragment — фрагмент подряд идущих планов: правильное окно и участок песни, latest и
// представления проекта не появляются, повторная сборка берёт фрагменты из кэша; неполный или
// обратный диапазон и неизвестный план — понятный отказ без записи фрагмента.
func TestFragment(t *testing.T) {
	project := baseProject(t)
	output := Run(context.Background(), project, []string{"--from", "M02", "--to", "M02"})
	if output.Code != 0 || !strings.HasPrefix(output.Stdout, "M02 подготовлена\n") {
		t.Fatalf("исход %+v", output)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(output.Stdout[strings.Index(output.Stdout, "{"):]), &report); err != nil {
		t.Fatal(err)
	}
	video, ok := report["video"].(string)
	if !ok || !strings.HasPrefix(video, FragmentDirectory+"/") || report["from"] != "M02" || report["start"] != "0.400000" || report["end"] != "0.800000" || report["shots"] != float64(1) {
		t.Fatalf("отчёт %v", report)
	}
	info, err := probe(context.Background(), filepath.Join(project, video))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := streamOf(info, "video")
	if ok, err := videoMatches(v, toolrt.NewInt(12), 30); err != nil || !ok {
		t.Fatalf("видео фрагмента %v %v", v, err)
	}
	if toolrt.Exists(filepath.Join(project, "plan/animatic/latest/manifest.json")) {
		t.Fatal("фрагмент записал latest")
	}
	again := Run(context.Background(), project, []string{"--from", "M01", "--to", "M02"})
	if again.Code != 0 || !strings.HasPrefix(again.Stdout, "M01 подготовлена\nM02 из кэша\n") {
		t.Fatalf("повтор %+v", again)
	}
	before := readFile(t, filepath.Join(project, video))
	failures := map[string][]string{
		textFragmentRange + "\n":          {"--from", "M01"},
		textFragmentOnly + "\n":           {"--from", "M01", "--to", "M02", "--plan-only"},
		textFragmentOrder + "\n":          {"--from", "M02", "--to", "M01"},
		textFragmentUnknown("M09") + "\n": {"--from", "M01", "--to", "M09"},
	}
	for stderr, args := range failures {
		if output := Run(context.Background(), project, args); output.Code != 1 || output.Stderr != stderr {
			t.Fatalf("%v: %+v", args, output)
		}
	}
	if string(readFile(t, filepath.Join(project, video))) != string(before) {
		t.Fatal("отказ изменил фрагмент")
	}
}

// TestFrameGrid24 — сетка проекта 24 кадров/с: кадр, секунды, параметры кодирования и ожидаемая
// частота готового потока берутся из частоты проекта, а не из 30.
func TestFrameGrid24(t *testing.T) {
	if got, err := frame("0.5", 24); err != nil || got.String() != "12" {
		t.Fatalf("frame(0.5, 24) = %v %v", got, err)
	}
	if got := seconds(12, 24); got != "0.500000" {
		t.Fatalf("seconds(12, 24) = %s", got)
	}
	if encode := strings.Join(mediacmd.Encode(24), " "); !strings.Contains(encode, "-r 24 ") {
		t.Fatalf("кодирование %s", encode)
	}
	stream := toolcli.Record("width", toolrt.NewInt(1920), "height", toolrt.NewInt(1080), "r_frame_rate", "24/1", "nb_frames", "12")
	if ok, err := videoMatches(stream, toolrt.NewInt(12), 24); err != nil || !ok {
		t.Fatalf("поток 24/1 не принят: %v", err)
	}
	if ok, _ := videoMatches(stream, toolrt.NewInt(12), 30); ok {
		t.Fatal("поток 24/1 принят на сетке 30")
	}
}
