package productionworkflow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediatest"
	"songframe/internal/production"
)

func TestExternalEditVariableFrameRate(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("Не установлен ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("Не установлен ffprobe")
	}
	ctx := t.Context()
	run := ownRun(t)
	w := editWorkflow(t, run)
	w.options.ProbeVideo, w.options.CutVideo = nil, nil
	video := filepath.Join(t.TempDir(), "Эталон с переменной частотой.mp4")
	// Первые три секунды имеют 15 кадров/с, оставшиеся три — 30. Цвет меняется на
	// отметке 3 с, которая не совпадает с девяностым кадром файла.
	filter := "drawbox=color=blue:t=fill:enable='gte(t,3)',select='gte(t,3)+not(mod(n,2))'"
	if output, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=red:s=1920x1080:r=30:d=6",
		"-vf", filter, "-fps_mode", "vfr", "-c:v", "libx264", "-preset", "ultrafast", video).CombinedOutput(); err != nil {
		t.Fatalf("создание эталона: %v, %s", err, output)
	}
	probe, err := probeVideo(ctx, video)
	if err != nil || probe.Frames != 135 || probe.FPS != 30 || probe.Seconds != 6 {
		t.Fatalf("эталон с переменной частотой: %+v, %v", probe, err)
	}
	view, err := w.CreateEdit(ctx, EditInput{
		Project: run.project, Shot: "M02", ExternalPath: video, Start: 1.5, End: 5.5,
		Request: "Заменить героя.", Images: []EditImage{{Path: editPNG(t, run, "source/props/actor.png", "")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(fullDir(run, *view.PackageDir), filepath.FromSlash(editSourceFile))
	segment, err := probeVideo(ctx, cut)
	if err != nil || segment.Frames != 120 || segment.FPS != 30 || segment.Seconds != 4 {
		t.Fatalf("четырёхсекундный участок: %+v, %v", segment, err)
	}
	// После начала участка смена цвета должна наступить через 1,5 с.
	for _, sample := range []struct {
		seek string
		rgb  int
	}{{"1.4", 0}, {"1.6", 2}} {
		pixel, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-ss", sample.seek, "-i", cut,
			"-vf", "scale=1:1,format=rgb24", "-frames:v", "1", "-f", "rawvideo", "-").Output()
		if err != nil || len(pixel) != 3 || pixel[sample.rgb] < 200 {
			t.Fatalf("цвет на %s с участка: %v, %v", sample.seek, pixel, err)
		}
	}
}

func TestExternalEditRejectsInvalidMediaBeforePublishing(t *testing.T) {
	for _, invalid := range []struct {
		name string
		want string
		spec EditProbe
		dir  string
	}{
		{name: "квадрат вместо широкого кадра", want: "1440×1440", spec: EditProbe{FPS: 24, Width: 1440, Height: 1440}},
		{name: "те же пропорции, другое разрешение", want: "1920×1080", spec: EditProbe{FPS: 30, Width: 1280, Height: 720}, dir: motionFromVideo},
		{name: "ориентация по фото", want: "1920×1080", spec: EditProbe{FPS: 30, Width: 1080, Height: 1920}, dir: motionFromImage},
		{name: "HDR", want: "SDR", spec: EditProbe{HDR: true, FPS: 30}},
		{name: "низкая частота", want: "от 24 до 60", spec: EditProbe{FPS: 15}},
		{name: "размер эталона движения", want: "короткая сторона", spec: EditProbe{FPS: 30, Width: 320, Height: 180}, dir: motionFromVideo},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			run := ownRun(t)
			w := editWorkflow(t, run)
			w.options.ProbeVideo = func(context.Context, string) (EditProbe, error) {
				probe := invalid.spec
				probe.Seconds, probe.Frames = 6, int(6*probe.FPS)
				return probe, nil
			}
			video := filepath.Join(t.TempDir(), "external.mp4")
			if err := os.WriteFile(video, []byte("video"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			options, err := w.ExternalEditOptionsFor(ctx, run.project, "M02", video)
			if err != nil {
				t.Fatal(err)
			}
			option := options.Replace
			if invalid.dir != "" {
				option = options.Motion
			}
			if option == nil || !strings.Contains(option.UnavailableReason, invalid.want) {
				t.Fatalf("причина недоступности: %+v", option)
			}
			photo := editPNG(t, run, "source/props/actor.png", "")
			if _, err := w.CreateEdit(ctx, EditInput{
				Project: run.project, Shot: "M02", ExternalPath: video, Start: 0, End: 4, MotionDirection: invalid.dir,
				Request: "Герой машет рукой.", Images: []EditImage{{Path: photo}},
			}); err == nil || !strings.Contains(err.Error(), invalid.want) {
				t.Fatalf("проверка при создании: %v", err)
			}
			if _, err := os.Stat(filepath.Join(run.project, "plan", "batches", "M02-attempt-01")); !os.IsNotExist(err) {
				t.Fatalf("отклонённый участок оставил попытку: %v", err)
			}
		})
	}
}

func TestExternalEditRejectsOversizePreparedCut(t *testing.T) {
	run := ownRun(t)
	w := editWorkflow(t, run)
	w.options.ProbeVideo = func(context.Context, string) (EditProbe, error) {
		return EditProbe{Seconds: 4, FPS: 30, FrameRate: "30/1", Frames: 120, Width: 1920, Height: 1080}, nil
	}
	// Данные шумного или крупного видео после преобразования в H.264 иногда занимают
	// больше выбранного файла. Разреженный файл имитирует такой результат без записи 200 МБ.
	w.options.CutVideo = func(_ context.Context, _, target string, _, _ int) error {
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte("cut"), 0o600); err != nil {
			return err
		}
		return os.Truncate(target, 200_000_001)
	}
	video := filepath.Join(t.TempDir(), "small-source.mp4")
	if err := os.WriteFile(video, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	photo := editPNG(t, run, "source/props/actor.png", "")
	before := treeBytes(t, run.project)
	if _, err := w.CreateEdit(t.Context(), EditInput{
		Project: run.project, Shot: "M02", ExternalPath: video, Start: 0, End: 4,
		Request: "Заменить героя.", Images: []EditImage{{Path: photo}},
	}); err == nil || err.Error() != "Подготовленный участок больше 200 МБ. Выберите другое начало участка или другой ролик." {
		t.Fatalf("проверка размера подготовленного участка: %v", err)
	}
	if _, err := os.Stat(filepath.Join(run.project, "plan", "batches", "M02-attempt-01")); !os.IsNotExist(err) {
		t.Fatalf("непригодный участок оставил попытку: %v", err)
	}
	if !reflect.DeepEqual(before, treeBytes(t, run.project)) {
		t.Fatal("после отказа изменились файлы проекта")
	}
}

func TestExternalEditOptionsAndLimits(t *testing.T) {
	run := ownRun(t)
	w := editWorkflow(t, run)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "Внешний эталон.mov")
	if err := os.WriteFile(path, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	view, err := w.View(run.project, "M02", "")
	if err != nil || !view.ExternalEditAvailable || view.ExternalEditUnavailableReason != "" {
		t.Fatalf("видео-эталон до первого дубля: %+v, %v", view, err)
	}
	options, err := w.ExternalEditOptionsFor(ctx, run.project, "M02", path)
	if err != nil || options.Source.Path != path || options.Source.FrameRate != "30/1" || options.Source.Seconds != 12 || options.WindowSeconds <= 0 ||
		options.Replace == nil || options.Replace.MinSeconds != 3 || options.Replace.MaxSeconds != 10 ||
		options.Motion == nil || options.Motion.MaxSeconds != 30.5 || options.Motion.ImageDirectionMaxSeconds != 10 {
		t.Fatalf("выбор участка: %+v, %v", options, err)
	}
	photo := editPNG(t, run, "source/props/actor.png", "")
	base := EditInput{Project: run.project, Shot: "M02", ExternalPath: path, Start: 0, End: 4, Request: "Герой машет рукой.", Images: []EditImage{{Path: photo}}}
	for _, invalid := range []struct {
		name        string
		start, end  float64
		direction   string
		removeImage bool
		want        string
	}{
		{name: "короче плана", end: 3, want: textGuideWindowChanged},
		{name: "длиннее плана", end: 9, want: textGuideWindowChanged},
		{name: "перенос по фото", end: 5, direction: motionFromImage, want: textGuideWindowChanged},
		{name: "не хватает конца", start: 8.001, end: 12.001, direction: motionFromVideo, want: "не хватает времени"},
		{name: "без фото", end: 4, removeImage: true, want: textExternalEditOneImage},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			in := base
			in.Start, in.End, in.MotionDirection = invalid.start, invalid.end, invalid.direction
			if invalid.removeImage {
				in.Images = nil
			}
			_, err := w.CreateEdit(ctx, in)
			if err == nil || !strings.Contains(err.Error(), invalid.want) {
				t.Fatalf("проверка входа: %v, требуется %q", err, invalid.want)
			}
		})
	}
	// После отказов пакет не занят. Последние четыре секунды точно вмещают план.
	base.Start, base.End, base.MotionDirection = 8, 12, motionFromVideo
	view, err = w.CreateEdit(ctx, base)
	if err != nil || view.PackageDir == nil || filepath.Base(*view.PackageDir) != "M02-attempt-01" {
		t.Fatalf("первая успешная попытка: %v, %v", view.PackageDir, err)
	}
	doc := workflowOf(t, run, *view.PackageDir)
	if doc.Value("scene_sha256") != production.CurrentShotFingerprint(run.project, "M02") ||
		dynvalue.Get(doc.Value("timing"), "window_seconds") != options.WindowSeconds ||
		dynvalue.Get(doc.Value("edit"), "seconds") != float64(4) || strings.Contains(dynvalue.Stringify(doc), filepath.Base(path)) {
		t.Fatalf("постановка, окно и локальный участок: %s", dynvalue.Stringify(doc))
	}
}

func TestExternalEditAgentRequest(t *testing.T) {
	for _, mode := range []struct {
		name, direction, contract   string
		original, translation, sent string
		command, model, parameters  string
		slots                       []string
	}{
		{
			name: "замена", contract: externalReplaceContract,
			original: "Replace the actor in [#V01] with the character in [#R01].", translation: "Замени героя в [#V01] героем с [#R01].",
			sent: "Replace the actor in VID1 with the character in IMG1.", command: "edit_video", model: "test-edit",
			parameters: `{"aspect_ratio":"auto","duration":5,"resolution":"1080p","single_take":true,"sound":false}`,
			slots:      []string{"video_1:" + roleEditSource, "image_1:" + roleEditImage},
		},
		{
			name: "перенос", direction: motionFromImage, contract: externalMotionContract,
			original: "The actor raises his hand.", translation: "Герой поднимает руку.",
			sent: "The actor raises his hand.", command: "motion_control", model: "test-motion",
			parameters: `{"keepOriginalSound":false,"motionDirection":"image_direction","resolution":"1080p"}`,
			slots:      []string{"video:" + roleEditSource, "image:" + roleEditImage},
		},
	} {
		t.Run(mode.name, func(t *testing.T) {
			run := ownRun(t)
			// Для плана 5,8 с заказ в целых секундах не должен округляться до шести.
			changeShootingTestScene(t, run, "M02", func(scene, registry *dynvalue.Object) {
				scene.Set("end_frame_exclusive", float64(414))
				scenes, _ := dynvalue.AsArray(registry.Value("scenes"))
				scenes[2].(*dynvalue.Object).Set("start_frame", float64(414))
			})
			w := editWorkflow(t, run)
			inputDir := t.TempDir()
			video, photo := filepath.Join(inputDir, "телефон.mp4"), filepath.Join(inputDir, "герой.png")
			if err := os.WriteFile(video, []byte("video"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(photo, mediatest.BuiltinPNG, 0600); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			view, err := w.CreateEdit(ctx, EditInput{
				Project: run.project, Shot: "M02", ExternalPath: video, MotionDirection: mode.direction,
				ShootingModel: mode.model, Start: 0.35, End: 6.15, Request: "Поднимает руку.", Images: []EditImage{{Path: photo, Entity: "mira"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			dir := *view.PackageDir
			// На середине между кадрами 10 и 11 начало округляется до 11.
			// План занимает 174 кадра, поэтому кадр 185 уже не входит в участок.
			record := workflowOf(t, run, dir).Value("edit")
			if dynvalue.Get(record, "start_frame") != float64(11) || dynvalue.Get(record, "end_frame") != float64(185) {
				t.Fatalf("границы видео-эталона: %s", dynvalue.Stringify(record))
			}
			if err := os.RemoveAll(inputDir); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Start(ctx, StartInput{Project: run.project, Shot: "M02", PackageDir: dir, Action: "continue"}); err != nil {
				t.Fatal(err)
			}
			started := run.agents.starts[len(run.agents.starts)-1]
			tree, err := dynvalue.Parse([]byte(started.Context))
			if err != nil {
				t.Fatal(err)
			}
			edit := dynvalue.Get(tree, "editVideo")
			contextDirection, _ := dynvalue.Get(edit, "motion_direction").(string)
			references, _ := dynvalue.AsArray(dynvalue.Get(tree, "attachedReferences"))
			if !strings.HasSuffix(started.Prompt, mode.contract) || dynvalue.Get(edit, "source") != editFromExternal ||
				dynvalue.Get(edit, "request") != "Поднимает руку." || contextDirection != mode.direction ||
				len(references) != 1 || dynvalue.Get(references[0], "id") != "R01" || len(started.Images) != 1+videoSampleCount ||
				strings.Contains(started.Context, inputDir) || dynvalue.Get(tree, "savedLooks") != dynvalue.Undefined {
				t.Fatalf("контекст внешнего эталона: %s", started.Context)
			}
			caps, _ := dynvalue.AsArray(dynvalue.Get(tree, "capabilities"))
			if len(caps) != 1 || dynvalue.Get(caps[0], "command") != mode.command {
				t.Fatalf("каталог агента: %s", dynvalue.Stringify(dynvalue.Get(tree, "capabilities")))
			}
			result := dynvalue.NewObject()
			result.Set("schemaVersion", float64(1))
			result.Set("stage", "prompt")
			result.Set("prompt", mode.original)
			result.Set("translation", mode.translation)
			job := run.agents.last(t)
			job.Result, job.Status = dynvalue.Stringify(result), "completed"
			exitCode := 0
			job.ExitCode = &exitCode
			if _, err := w.View(run.project, "M02", dir); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Apply(ctx, run.project, "M02", dir, w.store.Read(run.project, "M02").ID()); err != nil {
				t.Fatal(err)
			}
			decideApprove(t, run, dir)
			if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, nil); err != nil {
				t.Fatal(err)
			}
			pkg, err := production.ReadPackage(run.project, dir)
			if err != nil || pkg.Prompt == nil || pkg.Prompt.Variants == nil ||
				pkg.Prompt.Variants.Original != mode.original || pkg.Prompt.Variants.Translation != mode.translation {
				t.Fatalf("оригинал и перевод: %+v, %v", pkg, err)
			}
			folder := fullDir(run, dir)
			request := requestFile(t, folder, "request-01")
			if request.Value("command") != mode.command || request.Value("model") != mode.model ||
				dynvalue.Get(request.Value("model_selection"), "preferredModel") != mode.model ||
				dynvalue.Stringify(request.Value("parameters")) != mode.parameters ||
				!slices.Equal(inputSlots(request), mode.slots) || requestPrompt(t, folder, "request-01") != mode.sent {
				t.Fatalf("запрос после перевода: %s", dynvalue.Stringify(request))
			}
			if mode.direction != "" {
				options, err := w.RequestOptions(ctx, run.project, "M02", dir)
				if err != nil || len(options.Models) != 1 || slices.ContainsFunc(options.Models[0].Parameters, func(p RequestParameter) bool {
					return p.Name == "motionDirection"
				}) {
					t.Fatalf("ориентация закреплена в попытке: %+v, %v", options, err)
				}
				if _, err := w.PrepareRequest(ctx, run.project, "M02", dir, &RequestChange{Model: mode.model, Parameters: map[string]any{"motion_direction": motionFromVideo}}); err == nil {
					t.Fatal("ориентация изменена после выбора участка")
				}
			}
		})
	}
}

// Размер берётся из настроек конкретного проекта, в том числе для вертикального кадра.
func TestExternalFrameReason(t *testing.T) {
	for _, test := range []struct {
		resolution, aspect string
		width, height      int
		allowed            bool
	}{
		{"720p", "16:9", 1280, 720, true},
		{"720p", "16:9", 1278, 720, false},
		{"1080p", "9:16", 1080, 1920, true},
		{"1080p", "1:1", 1080, 1080, true},
		{"1080p", "auto", 1440, 1080, true},
		{"1080p", "auto", 1280, 720, false},
		{"4k", "16:9", 3840, 2160, true},
	} {
		settings := dynvalue.NewObject()
		settings.Set("resolution", test.resolution)
		settings.Set("aspect_ratio", test.aspect)
		reason := externalFrameReason(&Context{Settings: settings}, EditProbe{Width: test.width, Height: test.height})
		if (reason == "") != test.allowed {
			t.Errorf("%+v: причина отказа %q", test, reason)
		}
	}
}
