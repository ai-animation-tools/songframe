package productionworkflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/filedigest"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/providers"
	"songframe/internal/tools"
	"songframe/resources"
)

// editTestRules — правила тестового провайдера с режимом правки: команда edit_video, модель
// test-edit, исходник в video_1 (VID1), картинки image_N (IMGN), исходник 3–10 с, четыре картинки и
// образа вместе, пропорции auto. Режимы по опорам и референсам — как у refsTestRules.
type editTestRules struct{ refsTestRules }

func (r editTestRules) RequestRules() mediaapi.RequestRules {
	rules := r.refsTestRules.RequestRules()
	rules.Video.Edit = &mediaapi.EditRules{
		Command: "edit_video", Models: []string{"test-edit"}, VideoSlot: "video_1", VideoMention: "VID1",
		ImageSlot:  func(index int) string { return fmt.Sprintf("image_%d", index+1) },
		Mention:    func(index int) string { return fmt.Sprintf("IMG%d", index+1) },
		MinSeconds: 3, MaxSeconds: 10, MaxInputs: 4,
		SDROnly: true, MinFPS: 24, MaxFPS: 60, MaxBytes: 200_000_000,
		SoundParameters: []string{"sound"},
		Defaults:        []mediaapi.ParameterDefault{{Name: "aspect_ratio", Values: []any{"auto"}}, {Name: "single_take", Values: []any{true}}, {Name: "sound", Values: []any{false}}},
	}
	rules.Video.Motion = &mediaapi.MotionRules{
		Command: "motion_control", Models: []string{"test-motion"}, VideoSlot: "video", ImageSlot: "image",
		DirectionParameter: "motionDirection", VideoDirection: "motion_direction", ImageDirection: "image_direction",
		MinSeconds: 3, MaxSeconds: 30.5, ImageDirectionMaxSeconds: 10, MinShortEdge: 340, MaxLongEdge: 3850, SDROnly: true,
		SoundParameters: []string{"keepOriginalSound"},
		Defaults:        []mediaapi.ParameterDefault{{Name: "keepOriginalSound", Values: []any{false}}},
	}
	return rules
}

// editCaps — объявления: команда правки с моделью test-edit и моделью test-other той же команды,
// которую автоматическая сборка не берёт, и команда по опорам.
const editCaps = `{"reports":[` +
	`{"command":"edit_video","models":{"test-edit":{"arguments":{"duration":{"allowed":["3","4","5","6","7","8","9","10"]},"resolution":{"allowed":["720p","1080p"]},"aspect_ratio":{"allowed":["auto","16:9"]},"single_take":{"allowed":["true","false"]},"sound":{"allowed":["true","false"]}},` +
	`"slots":{"video_1":{},"image_1":{},"image_2":{},"image_3":{},"image_4":{}},"limits":{}},` +
	`"test-other":{"arguments":{"duration":{"allowed":["5"]}},"slots":{"video_1":{}},"limits":{}}}},` +
	`{"command":"motion_control","models":{"test-motion":{"arguments":{"resolution":{"allowed":["720p","1080p"]},"motionDirection":{"allowed":["motion_direction","image_direction"]},"keepOriginalSound":{"allowed":["true","false"]}},` +
	`"slots":{"video":{"required":true},"image":{"required":true}},"limits":{}}}},` +
	`{"command":"image_to_video","models":{"test-cheap":{"arguments":{"duration":{"allowed":["9","10"]},"resolution":{"allowed":["1080p"]}},"slots":{"first_image":{"required":true},"tail_image":{}},"limits":{}}}}],"problems":[]}`

// editFPS и editFrames — частота и длина исходника в тестах: 12 с при 30 кадрах/с.
const (
	editFPS    = 30
	editFrames = 360
)

// editWorkflow — проход с платным адаптером видео, объявляющим режим правки, каталогом editCaps и
// подменами ffprobe и FFmpeg: исходник любой длины — 12 с при 30 кадрах/с, участок — файл с
// именем исходника и границами кадров.
func editWorkflow(t *testing.T, run *goldenRun) *Workflow {
	t.Helper()
	t.Cleanup(mediaadapters.Register(mediatest.ID, editTestRules{refsTestRules{requestRules{Service: &mediatest.Service{Dir: t.TempDir()}}}}))
	runTool := func(ctx context.Context, project, name string, args []string) (tools.Result, error) {
		if name == "media_request" && len(args) > 0 && args[0] == "capabilities" {
			code := 0
			return tools.Result{Code: &code, Stdout: editCaps}, nil
		}
		return tools.RunContext(ctx, project, name, args)
	}
	paid, ok := providers.PaidAdapter(mediatest.ID)
	if !ok {
		t.Fatal("нет платного адаптера test")
	}
	video := providers.NewPaidMedia(paid, "video", providers.PaidOptions{
		Catalogs: &providers.Catalogs{Run: runTool}, Run: runTool, ValidateImage: func(string) bool { return true },
	})
	return New(Options{
		LocalDir: run.local, Jobs: jobs.New(filepath.Join(run.local, "jobs"), jobs.Options{SkipRestore: true}), Agents: run.agents, Run: runTool, Catalog: &providers.Catalogs{Run: runTool},
		IsScenarioApproved: func(string) bool { return true },
		VideoMedia:         func(provider string) (*providers.PaidMedia, bool) { return video, provider == mediatest.ID },
		ExtractFrame:       pngExtractFrame,
		ProbeVideo: func(_ context.Context, path string) (EditProbe, error) {
			data, err := os.ReadFile(path)
			if err != nil {
				return EditProbe{}, err
			}
			probe := EditProbe{Seconds: 12, FrameRate: "30/1", FPS: editFPS, Frames: editFrames, Width: 1920, Height: 1080}
			if filepath.Base(filepath.Dir(path)) == "edit" {
				_, bounds, _ := strings.Cut(string(data), ":")
				var first, last int
				if _, err := fmt.Sscanf(bounds, "%d-%d", &first, &last); err != nil {
					return EditProbe{}, err
				}
				probe.Frames = last - first
				probe.Seconds = float64(probe.Frames) / probe.FPS
			}
			return probe, nil
		},
		CutVideo: func(_ context.Context, source, target string, first, last int) error {
			if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
				return err
			}
			return os.WriteFile(target, []byte(filepath.Base(source)+":"+strconv.Itoa(first)+"-"+strconv.Itoa(last)), 0o666)
		},
	})
}

// editKit — принятый комплект плана shot из генерации: original.mp4, принятый ролик video.mp4 с
// участком 2–8 с оригинала и отпечаток постановки приёмки (текущий).
func editKit(t *testing.T, run *goldenRun, shot string) {
	t.Helper()
	kit := filepath.Join(run.project, "assets", "shots", shot)
	if err := os.MkdirAll(kit, 0o777); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"original.mp4": "original-" + shot, "video.mp4": "accepted-" + shot} {
		if err := os.WriteFile(filepath.Join(kit, name), []byte(data), 0o664); err != nil {
			t.Fatal(err)
		}
	}
	digest, _ := filedigest.File(filepath.Join(kit, "video.mp4"))
	manifest := `{"schema_version":1,"shot":"` + shot + `","kind":"generated_video","accepted_edit":{"video":{"path":"video.mp4","sha256":"` + digest + `"},"source_interval_seconds":[2,8]}}`
	if err := os.WriteFile(filepath.Join(kit, "manifest.json"), []byte(manifest), 0o664); err != nil {
		t.Fatal(err)
	}
	status := `{"schema_version":1,"shots":{"` + shot + `":{"scene_sha256":"` + production.CurrentShotFingerprint(run.project, shot) + `"}}}`
	if err := os.WriteFile(filepath.Join(run.project, "plan", "production-status.json"), []byte(status), 0o664); err != nil {
		t.Fatal(err)
	}
}

// editPNG пишет в проект настоящее PNG (BuiltinPNG с хвостом tail) и возвращает полный путь.
func editPNG(t *testing.T, run *goldenRun, rel, tail string) string {
	t.Helper()
	full := filepath.Join(run.project, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, append(append([]byte{}, mediatest.BuiltinPNG...), []byte(tail)...), 0o664); err != nil {
		t.Fatal(err)
	}
	return full
}

// editResultAttempt — оплаченная попытка M01-attempt-01 с полученным оригиналом и замороженным
// запросом: источник правки «результат попытки».
func editResultAttempt(t *testing.T, run *goldenRun) string {
	t.Helper()
	dir := paidAttempt(t, run, "downloaded")
	request := `{"provider":"test","kind":"video","command":"image_to_video","model":"test-cheap","parameters":{},"inputs":[],"prompt":"prompt.txt"}`
	if err := os.WriteFile(filepath.Join(dir, "request-01", "request.json"), []byte(request), 0o664); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestEditOptions — пределы режима и исходники: у результата попытки — её оригинал, у комплекта
// — оригинал с принятым участком и принятый ролик; провайдер без режима правку не предлагает.
func TestEditOptions(t *testing.T) {
	run := ownRun(t)
	workflow := editWorkflow(t, run)
	attempt := editResultAttempt(t, run)
	options, err := workflow.EditOptionsFor(ctxBackground, run.project, "M01", attempt)
	if err != nil {
		t.Fatal(err)
	}
	if options.MinSeconds != 3 || options.MaxSeconds != 10 || options.MaxInputs != 4 || len(options.Sources) != 1 ||
		options.Sources[0].Video != editOriginal || filepath.Base(options.Sources[0].Path) != "original.mp4" || options.Sources[0].Seconds != 12 {
		t.Fatalf("попытка: %+v", options)
	}
	if view, err := workflow.View(run.project, "M01", attempt); err != nil || !view.EditAvailable || view.Reasons.Edit != nil {
		t.Fatalf("правка у попытки: %v %v %v", view.EditAvailable, view.Reasons.Edit, err)
	}
	editKit(t, run, "M02")
	options, err = workflow.EditOptionsFor(ctxBackground, run.project, "M02", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Sources) != 2 || options.Sources[0].Video != editOriginal || *options.Sources[0].AcceptedStart != 2 || *options.Sources[0].AcceptedEnd != 8 ||
		options.Sources[1].Video != editAccepted || options.Sources[1].AcceptedStart != nil {
		t.Fatalf("комплект: %+v", options)
	}
	if _, err := workflow.EditOptionsFor(ctxBackground, run.project, "M03", ""); err == nil || err.Error() != textEditNoKit {
		t.Fatalf("план без комплекта: %v", err)
	}
	plain := refsWorkflow(t, run)
	if view, err := plain.View(run.project, "M02", ""); err != nil || view.EditAvailable {
		t.Fatalf("провайдер без режима правки: %v %v", view.EditAvailable, err)
	}
}

// TestCreateEditFromAttempt — правка результата попытки: новая попытка с участком её оригинала по
// кадровой сетке, картинкой, отпечатком и таймингом источника; путь начинается с видеопромпта.
func TestCreateEditFromAttempt(t *testing.T) {
	run := ownRun(t)
	workflow := editWorkflow(t, run)
	attempt := editResultAttempt(t, run)
	source := workflowOf(t, run, attempt)
	image := editPNG(t, run, "source/props/bus.png", "bus")
	view, err := workflow.CreateEdit(ctxBackground, EditInput{
		Project: run.project, Shot: "M01", PackageDir: attempt, Start: 1.01, End: 9, Request: "  Добавить дождь.  ",
		Images: []EditImage{{Path: image}}, Looks: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := attemptDir(run, view)
	if filepath.Base(dir) != "M01-attempt-02" || view.GenerationMethod != methodEdit || view.NextStage == nil || *view.NextStage != "prompt" {
		t.Fatalf("попытка: %s %q %v", dir, view.GenerationMethod, view.NextStage)
	}
	document := workflowOf(t, run, dir)
	edit := document.Value("edit")
	if dynvalue.Get(edit, "from") != editFromAttempt || dynvalue.Get(edit, "package") != "plan/batches/M01-attempt-01" || dynvalue.Get(edit, "video") != editOriginal ||
		dynvalue.Get(edit, "source") != "plan/batches/M01-attempt-01/request-01/original.mp4" || dynvalue.Get(edit, "request") != "Добавить дождь." {
		t.Fatalf("запись правки: %s", dynvalue.Stringify(edit))
	}
	// Начало 1,01 с ложится на кадр 30: участок — кадры 30–270, 8 с.
	if dynvalue.Get(edit, "start_frame") != float64(30) || dynvalue.Get(edit, "end_frame") != float64(270) || dynvalue.Get(edit, "seconds") != float64(8) {
		t.Fatalf("участок: %s", dynvalue.Stringify(edit))
	}
	cut, err := os.ReadFile(filepath.Join(dir, "edit", "source.mp4"))
	if err != nil || string(cut) != "original.mp4:30-270" {
		t.Fatalf("вырезанный участок: %q %v", cut, err)
	}
	if !dynvalue.StrictEqual(document.Value("scene_sha256"), source.Value("scene_sha256")) || dynvalue.Stringify(document.Value("timing")) != dynvalue.Stringify(source.Value("timing")) {
		t.Fatal("отпечаток и тайминг не от источника")
	}
	items := referenceItems(document)
	if len(items) != 1 || dynvalue.Get(items[0], "id") != "R01" || dynvalue.Get(items[0], "approved") != true || dynvalue.Get(items[0], "source") != "source/props/bus.png" {
		t.Fatalf("картинки: %s", dynvalue.Stringify(document.Value("references")))
	}
	if document.Value("stage") != "keyframes_review" || document.Value("generation_method") != methodEdit {
		t.Fatalf("этап и способ: %v %v", document.Value("stage"), document.Value("generation_method"))
	}
	// Описания у правки нет: доработка описания и своё описание отклоняются, ручной способ и
	// новая попытка с опорами недоступны.
	stage := "description"
	if _, err := workflow.Start(ctxBackground, StartInput{Project: run.project, Shot: "M01", PackageDir: dir, Action: "revise", Stage: &stage}); err == nil || err.Error() != textEditNoDescription {
		t.Fatalf("доработка описания: %v", err)
	}
	if _, err := workflow.SetGenerationMethod(run.project, "M01", dir, "manual"); err == nil || err.Error() != textEditManualNotAllow {
		t.Fatalf("ручной способ: %v", err)
	}
	if _, err := workflow.RetryWithFrames(ctxBackground, run.project, "M01", dir); err == nil || err.Error() != textEditRetryUnavailable {
		t.Fatalf("попытка с теми же опорами: %v", err)
	}
	// Изменённый исходник снимает утверждение: видеопромпт не готовится.
	if err := os.WriteFile(filepath.Join(dir, "edit", "source.mp4"), []byte("other"), 0o664); err != nil {
		t.Fatal(err)
	}
	if view, err := workflow.View(run.project, "M01", dir); err != nil || view.NextStage != nil {
		t.Fatalf("после изменения исходника: %v %v", view.NextStage, err)
	}
}

// TestCreateEditFromKit — правка принятого комплекта: видео выбирается явно, без выбора и у
// попытки с выбором — отказ; участок вне предела режима, лишние картинки и образы, неизвестный
// герой и пустая просьба отклоняются до создания папки.
func TestCreateEditFromKit(t *testing.T) {
	run := ownRun(t)
	workflow := editWorkflow(t, run)
	editKit(t, run, "M02")
	base := EditInput{Project: run.project, Shot: "M02", Start: 0, End: 6, Request: "Убрать машину."}
	refused := map[string]struct {
		change func(*EditInput)
		want   string
	}{
		"без выбора видео":  {func(input *EditInput) {}, textEditVideoRequired},
		"пустая просьба":    {func(input *EditInput) { input.Video, input.Request = editOriginal, " " }, textEditRequestRequired},
		"короткий участок":  {func(input *EditInput) { input.Video, input.End = editOriginal, 2.5 }, textEditSegmentLength(2.5, 3, 10)},
		"длинный участок":   {func(input *EditInput) { input.Video, input.End = editOriginal, 11 }, textEditSegmentLength(11, 3, 10)},
		"вне ролика":        {func(input *EditInput) { input.Video, input.Start, input.End = editOriginal, 6, 13 }, textEditSegmentInvalid},
		"неизвестный герой": {func(input *EditInput) { input.Video, input.Looks = editOriginal, []string{"nobody"} }, textEditLookUnknown},
		"сверх предела": {func(input *EditInput) {
			input.Video, input.Looks = editAccepted, []string{"mira", "lev"}
			for index := 0; index < 3; index++ {
				input.Images = append(input.Images, EditImage{Path: editPNG(t, run, "source/extra-"+strconv.Itoa(index)+".png", strconv.Itoa(index))})
			}
		}, textEditInputsOver(5, 4)},
		"картинка чужой сущности": {func(input *EditInput) {
			input.Video, input.Images = editOriginal, []EditImage{{Path: editPNG(t, run, "source/x.png", "x"), Entity: "pier"}}
		}, textEditImageEntity},
	}
	for name, item := range refused {
		input := base
		item.change(&input)
		if _, err := workflow.CreateEdit(ctxBackground, input); err == nil || err.Error() != item.want {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(run.project, "plan", "batches")); slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return strings.HasPrefix(entry.Name(), "M02-") }) {
		t.Fatal("отказ оставил папку попытки")
	}
	for _, video := range []string{editOriginal, editAccepted} {
		input := base
		input.Video, input.Looks = video, []string{"mira"}
		view, err := workflow.CreateEdit(ctxBackground, input)
		if err != nil {
			t.Fatal(err)
		}
		document := workflowOf(t, run, *view.PackageDir)
		edit := document.Value("edit")
		want := map[string]string{editOriginal: "assets/shots/M02/original.mp4", editAccepted: "assets/shots/M02/video.mp4"}[video]
		if dynvalue.Get(edit, "from") != editFromKit || dynvalue.Get(edit, "package") != nil || dynvalue.Get(edit, "source") != want {
			t.Fatalf("%s: %s", video, dynvalue.Stringify(edit))
		}
		if names := dynvalue.Stringify(dynvalue.Get(edit, "looks")); names != `[{"code":"mira","name":"Мира"}]` {
			t.Fatalf("%s: имена героев с образом: %s", video, names)
		}
		if document.Value("scene_sha256") != production.CurrentShotFingerprint(run.project, "M02") || dynvalue.Stringify(document.Value("saved_looks")) != `["mira"]` {
			t.Fatalf("%s: отпечаток и образы: %v %v", video, document.Value("scene_sha256"), document.Value("saved_looks"))
		}
	}
	attempt := editResultAttempt(t, run)
	if _, err := workflow.CreateEdit(ctxBackground, EditInput{Project: run.project, Shot: "M01", PackageDir: attempt, Video: editAccepted, Start: 0, End: 5, Request: "x"}); err == nil || err.Error() != textEditVideoAttempt {
		t.Fatalf("выбор видео у попытки: %v", err)
	}
}

// editAttempt — попытка правки принятого оригинала плана M02 с одной картинкой без сущности.
func editAttempt(t *testing.T, run *goldenRun, workflow *Workflow, looks ...string) string {
	t.Helper()
	editKit(t, run, "M02")
	image := editPNG(t, run, "source/props/bus.png", "bus")
	view, err := workflow.CreateEdit(ctxBackground, EditInput{
		Project: run.project, Shot: "M02", Video: editOriginal, Start: 2, End: 8, Request: "Заменить фургон автобусом.",
		Images: []EditImage{{Path: image}}, Looks: append([]string{}, looks...),
	})
	if err != nil {
		t.Fatal(err)
	}
	return *view.PackageDir
}

// TestEditPromptTask — задание видеопромпта правки: правила правки и дополнение контракта, ключ
// editVideo с просьбой и кадрами исходника, картинки попытки, только режим правки в capabilities;
// примеров видеопромптов новой генерации нет.
func TestEditPromptTask(t *testing.T) {
	run := ownRun(t)
	workflow := editWorkflow(t, run)
	dir := editAttempt(t, run, workflow)
	if _, err := workflow.Start(ctxBackground, StartInput{Project: run.project, Shot: "M02", PackageDir: dir, Action: "continue"}); err != nil {
		t.Fatal(err)
	}
	task := run.agents.last(t)
	started := run.agents.starts[len(run.agents.starts)-1]
	if task.ID == "" {
		t.Fatal("задание не запущено")
	}
	skill, err := resources.SkillFile(resources.SkillScene, "references/video-edit.md")
	if err != nil || strings.TrimSpace(skill) == "" {
		t.Fatalf("часть скилла: %v", err)
	}
	examples, _ := resources.SkillFile(resources.SkillScene, "references/video-prompt-examples.md")
	if !strings.Contains(started.Prompt, strings.TrimSpace(skill)) || !strings.Contains(started.Prompt, editContract) || strings.Contains(started.Prompt, referencesContract) ||
		(strings.TrimSpace(examples) != "" && strings.Contains(started.Prompt, strings.TrimSpace(examples))) {
		t.Fatal("промпт задания правки")
	}
	context, err := dynvalue.Parse([]byte(started.Context))
	if err != nil {
		t.Fatal(err)
	}
	edit := dynvalue.Get(context, "editVideo")
	if dynvalue.Get(edit, "request") != "Заменить фургон автобусом." || dynvalue.Get(edit, "seconds") != float64(6) || dynvalue.Get(edit, "source") != editFromKit ||
		!strings.HasSuffix(dynvalue.ToString(dynvalue.Get(edit, "path")), "/edit/source.mp4") {
		t.Fatalf("editVideo: %s", dynvalue.Stringify(edit))
	}
	if got := dynvalue.Stringify(dynvalue.Get(edit, "frames")); got != `[{"position":"first","seconds":0,"attached":true},{"position":"middle","seconds":2,"attached":true},`+
		`{"position":"middle","seconds":4,"attached":true},{"position":"last","seconds":6,"attached":true}]` {
		t.Fatalf("кадры исходника: %s", got)
	}
	// Промежуточные кадры извлекаются по времени, края — с начала и конца файла.
	var positions []string
	for _, image := range started.Images[len(started.Images)-videoSampleCount:] {
		data, err := os.ReadFile(image)
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(string(data[len(mediatest.BuiltinPNG):]), ":")
		positions = append(positions, parts[1])
	}
	if !slices.Equal(positions, []string{"first", "2.00", "4.00", "last"}) {
		t.Fatalf("извлечение кадров: %v", positions)
	}
	references, _ := dynvalue.AsArray(dynvalue.Get(context, "attachedReferences"))
	if len(references) != 1 || dynvalue.Get(references[0], "name") != roleEditImage || len(started.Images) != 1+videoSampleCount {
		t.Fatalf("картинки: %s, вложений %d", dynvalue.Stringify(dynvalue.Get(context, "attachedReferences")), len(started.Images))
	}
	text := dynvalue.Stringify(dynvalue.Get(context, "capabilities"))
	if !strings.Contains(text, "test-edit") || strings.Contains(text, "test-other") || strings.Contains(text, "image_to_video") {
		t.Fatalf("capabilities: %s", text)
	}
	if strings.Contains(started.Context, "attachedFrames") || strings.Contains(started.Context, "referencesVideo") {
		t.Fatal("задание правки получило опоры или способ по референсам")
	}
}

// TestEditPromptMarks — метки видеопромпта правки: [#V01] и картинки попытки принимаются, другое
// видео и чужая картинка отклоняются.
func TestEditPromptMarks(t *testing.T) {
	c := &Context{Workflow: dynvalue.NewObject()}
	item := dynvalue.NewObject()
	item.Set("id", "R01")
	c.Workflow.Set("references", &dynvalue.Array{Items: []any{item}})
	if err := checkEditMarks(c, "Keep [#V01] as it is. Add the bus from [#R01]."); err != nil {
		t.Fatalf("верные метки: %v", err)
	}
	if err := checkEditMarks(c, "Keep [#V02]."); err == nil || err.Error() != textEditMarkUnknown("V02") {
		t.Fatalf("другое видео: %v", err)
	}
	if err := checkEditMarks(c, "Keep [#V01], add [#R02]."); err == nil || err.Error() != textReferenceMarkUnknown("R02", []string{"R01"}) {
		t.Fatalf("чужая картинка: %v", err)
	}
}

// TestPrepareEditRequest — запрос правки: команда и модель режима (не модель проекта), исходник в
// слоте видео и картинка с подписями правки, пропорции auto вместо настройки проекта, длительность
// — длина исходника, метки заменены обозначениями провайдера; утверждение промпта без опор.
func TestPrepareEditRequest(t *testing.T) {
	run := ownRun(t)
	settings := filepath.Join(run.project, "plan", "project.json")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(strings.Replace(string(data), `"provider":"test","`, `"provider":"test","model":"test-other","`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	workflow := editWorkflow(t, run)
	dir := editAttempt(t, run, workflow)
	if _, err := workflow.Start(ctxBackground, StartInput{Project: run.project, Shot: "M02", PackageDir: dir, Action: "continue"}); err != nil {
		t.Fatal(err)
	}
	job := run.agents.last(t)
	job.Result, job.Status = `{"schemaVersion":1,"stage":"prompt","prompt":"Keep [#V01] as it is. Replace the van with the bus from [#R01].","translation":"Оставь [#V01] как есть. Замени фургон автобусом с [#R01]."}`, "completed"
	code := 0
	job.ExitCode = &code
	if _, err := workflow.View(run.project, "M02", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := workflow.Apply(ctxBackground, run.project, "M02", dir, workflow.store.Read(run.project, "M02").ID()); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	view, err := workflow.PrepareRequest(ctxBackground, run.project, "M02", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Stage == nil || *view.Stage != "request_choice" {
		t.Fatalf("этап: %v", view.Stage)
	}
	folder := fullDir(run, dir)
	request := requestFile(t, folder, "request-01")
	if request.Value("command") != "edit_video" || request.Value("model") != "test-edit" {
		t.Fatalf("команда и модель: %v %v", request.Value("command"), request.Value("model"))
	}
	if got := inputSlots(request); !slices.Equal(got, []string{"video_1:" + roleEditSource, "image_1:" + roleEditImage}) {
		t.Fatalf("входы: %v", got)
	}
	if got := dynvalue.Stringify(request.Value("parameters")); got != `{"aspect_ratio":"auto","duration":6,"resolution":"1080p","single_take":true,"sound":false}` {
		t.Fatalf("параметры: %s", got)
	}
	if got := requestPrompt(t, folder, "request-01"); got != "Keep VID1 as it is. Replace the van with the bus from IMG1." {
		t.Fatalf("промпт запроса: %q", got)
	}
	// «Изменить» предлагает и принимает только модели режима правки.
	options, err := workflow.RequestOptions(ctxBackground, run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Models) != 1 || options.Models[0].ID != "test-edit" {
		t.Fatalf("модели «Изменить»: %+v", options.Models)
	}
	if _, err := workflow.PrepareRequest(ctxBackground, run.project, "M02", dir, &RequestChange{Model: "test-other"}); err == nil {
		t.Fatal("правка собрана моделью вне режима")
	}
}

// TestEditDuration — длительность запроса правки: длина исходника до целых секунд в пределах
// режима.
func TestEditDuration(t *testing.T) {
	rules := &mediaapi.EditRules{MinSeconds: 3, MaxSeconds: 10}
	for seconds, want := range map[float64]float64{3: 3, 6.4: 6, 6.5: 7, 9.97: 10, 10: 10, 2.9: 3} {
		if got := editDuration(seconds, rules); got != want {
			t.Errorf("%v с: %v, нужно %v", seconds, got, want)
		}
	}
}

// TestEditSourceChangedReason — изменённый исходник попытки правки: продолжение называет его, а
// доработка остаётся видеопромптом, без подсказок про описание и опоры.
func TestEditSourceChangedReason(t *testing.T) {
	run := ownRun(t)
	workflow := editWorkflow(t, run)
	dir := editAttempt(t, run, workflow)
	if err := os.WriteFile(filepath.Join(dir, editSourceFile), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := workflow.View(run.project, "M02", dir)
	if err != nil {
		t.Fatal(err)
	}
	if view.Reasons.Continue == nil || *view.Reasons.Continue != textEditSourceChanged {
		t.Fatalf("причина продолжения: %v", view.Reasons.Continue)
	}
	if view.ReviseStage == nil || *view.ReviseStage != "prompt" {
		t.Fatalf("этап доработки: %v", view.ReviseStage)
	}
}
