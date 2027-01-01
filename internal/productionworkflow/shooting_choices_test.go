package productionworkflow

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/production"
)

func testShootingCatalog() string {
	catalog := strings.Replace(klingVideoCatalog("kling"), `"enable_audio":{"allowed":`, `"elements":{"max_items":3},"enable_audio":{"allowed":`, 1)
	const other = `
		{"command":"omni_ref_video","models":{
			"kling-video-v4_0":{"arguments":{"duration":{"allowed":["9","21","22"]},"resolution":{"allowed":["1080p"]},"elements":{"max_items":2}},
				"slots":{"image_1":{},"image_2":{},"image_3":{}},"limits":{}},
			"kling-video-v3_0_omni":{"arguments":{"duration":{"allowed":["3","4","5","6","7","8","9","10"]},"resolution":{"allowed":["1080p"]},"aspect_ratio":{"allowed":["auto"]}},
				"slots":{"image_1":{},"video_1":{}},"limits":{}}
		}},
		{"command":"motion_control","models":{
			"kling-video-v3_0":{"arguments":{"motionDirection":{"required":true,"allowed":["motion_direction","image_direction"]},"resolution":{"allowed":["1080p"]},"keepOriginalSound":{"allowed":["true","false"]}},
				"slots":{"image":{"required":true},"video":{}},"limits":{}}
		}}
	`
	return strings.Replace(catalog, `}}],"problems":[]}`, `}},`+other+`],"problems":[]}`, 1)
}

func setShootingTestSettings(t *testing.T, run *goldenRun, provider, resolution string) {
	t.Helper()
	path := filepath.Join(run.project, "plan/project.json")
	project, err := readJSON(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := dynvalue.GetPath(project, "generation", "video").(*dynvalue.Object)
	settings.Set("provider", provider)
	settings.Set("resolution", resolution)
	if err := writeProjectJSON(path, project); err != nil {
		t.Fatal(err)
	}
}

func changeShootingTestScene(t *testing.T, run *goldenRun, shot string, change func(scene, registry *dynvalue.Object)) {
	t.Helper()
	scene, registry, err := readPlanScene(run.project, shot)
	if err != nil {
		t.Fatal(err)
	}
	change(scene, registry)
	if err := writeProjectJSON(filepath.Join(run.project, "plan/scenes.json"), registry); err != nil {
		t.Fatal(err)
	}
}

// Первые 20 с отдаём M01, остальные планы делят последние 10 с тестовой песни.
func useTwentySecondWindow(t *testing.T, run *goldenRun) {
	t.Helper()
	changeShootingTestScene(t, run, "M01", func(scene, registry *dynvalue.Object) {
		fps := dynvalue.ToNumber(registry.Value("fps"))
		scene.Set("end_frame_exclusive", 20*fps)
		scenes, _ := dynvalue.AsArray(registry.Value("scenes"))
		remaining := scenes[1:]
		step := 10 * fps / float64(len(remaining))
		for index, value := range remaining {
			planned := value.(*dynvalue.Object)
			planned.Set("start_frame", 20*fps+float64(index)*step)
			planned.Set("end_frame_exclusive", 20*fps+float64(index+1)*step)
		}
	})
}

func shootingOption(t *testing.T, choices ShootingChoices, method, model string) ShootingOption {
	t.Helper()
	index := slices.IndexFunc(choices.Options, func(item ShootingOption) bool { return item.Method == method && item.Model == model })
	if index < 0 {
		t.Fatalf("Нет %s/%s в прогнозе %+v", method, model, choices)
	}
	return choices.Options[index]
}

// Прогноз строится до попытки и использует свой каталог на каждом открытии.
func TestShootingChoicesWindowAndExternal(t *testing.T) {
	run := ownRun(t)
	setShootingTestSettings(t, run, "kling", "1080p")
	w := requestWorkflowWithCatalog(t, run, "kling", testShootingCatalog())
	predict := func() ShootingChoices {
		t.Helper()
		result, err := w.ShootingChoices(t.Context(), run.project, "M01")
		if err != nil || result.Reason != "" {
			t.Fatalf("Прогноз %+v, %v", result, err)
		}
		return result
	}
	short := predict()
	replace := shootingOption(t, short, shootingReplace, "kling-video-v3_0_omni")
	for _, expected := range []string{"8 с", "изображение героя", "24–60 кадр/с", "200 МБ", "SDR"} {
		if replace.Unavailable != "" || !strings.Contains(replace.Condition, expected) {
			t.Errorf("Замена для плана 8 с: нет %q в %+v", expected, replace)
		}
	}
	if option := shootingOption(t, short, shootingMotion, "kling-video-v3_0"); !strings.Contains(option.Condition, "По изображению 3–10 с") {
		t.Errorf("Перенос по фото доступен для 8 с: %+v", option)
	}
	useTwentySecondWindow(t, run)
	prediction := predict()
	for _, entry := range []struct {
		method, model string
		condition     []string
	}{
		{shootingKeyframes, previewVideo, []string{"1–2", "21 с"}},
		{shootingKeyframes, "kling-video-v4_0", []string{"1–3", "21 с"}},
		{methodSheet, previewVideo, []string{"лист", "22 с"}},
		{methodReferences, "kling-video-v4_0", []string{"1–3", "21 с", "2 сохранённых образов"}},
		{shootingMotion, "kling-video-v3_0", []string{"По видео 3–30.5 с", "SDR"}},
	} {
		option := shootingOption(t, prediction, entry.method, entry.model)
		if option.Unavailable != "" || option.ID != entry.method+":"+entry.model {
			t.Fatalf("Условия %s/%s: %+v", entry.method, entry.model, option)
		}
		for _, expected := range entry.condition {
			if !strings.Contains(option.Condition, expected) {
				t.Errorf("В условии %q нет %q", option.Condition, expected)
			}
		}
	}
	if option := shootingOption(t, prediction, shootingReplace, "kling-video-v3_0_omni"); !strings.Contains(option.Unavailable, "от 3 до 10 с") {
		t.Errorf("Замена не вмещает весь план: %+v", option)
	}
	if option := shootingOption(t, prediction, shootingMotion, "kling-video-v3_0"); strings.Contains(option.Condition, "По изображению") {
		t.Errorf("Перенос по фото не вмещает весь план: %+v", option)
	}
	if option := shootingOption(t, prediction, shootingMotion, "kling-video-v2_6"); !strings.Contains(option.Unavailable, "каталоге") {
		t.Errorf("Модель отсутствует в подключении: %+v", option)
	}
	if option := shootingOption(t, prediction, shootingKeyframes, "kling-video-v3_0"); !strings.Contains(option.Unavailable, "правилу проекта") {
		t.Errorf("Модель не подходит для 20 с: %+v", option)
	}
	ids := map[string]bool{}
	for _, option := range prediction.Options {
		if ids[option.ID] {
			t.Fatalf("Дублируется идентификатор %s", option.ID)
		}
		ids[option.ID] = true
	}
	setShootingTestSettings(t, run, "kling", "720p")
	if option := shootingOption(t, predict(), methodSheet, previewVideo); !strings.Contains(option.Unavailable, "720p") {
		t.Errorf("Лист не подходит под разрешение проекта: %+v", option)
	}
	if len(run.agents.starts) != 0 {
		t.Fatal("Прогноз не должен запускать агента")
	}
}

// Лист в окне 20 с требует 21 с по правилу проекта и одну дополнительную секунду запроса.
func TestShootingChoicesMatchSheetRequest(t *testing.T) {
	run := ownRun(t)
	setShootingTestSettings(t, run, "kling", "1080p")
	useTwentySecondWindow(t, run)
	w := requestWorkflowWithCatalog(t, run, "kling", testShootingCatalog())
	predict, err := w.ShootingChoices(t.Context(), run.project, "M01")
	if err != nil {
		t.Fatal(err)
	}
	sheetOption := shootingOption(t, predict, methodSheet, previewVideo)
	w.options.Jobs = run.workflow.options.Jobs
	w.options.Decide = production.New(production.Options{Jobs: w.options.Jobs}).DecideOpen
	view, err := w.SaveOwn(t.Context(), OwnInput{
		Project: run.project, Shot: "M01", Stage: "description", Method: methodSheet,
		Description: "Актёр открывает дверь.", RequestSeconds: 21, Sheet: testSheet(t, 96), Approve: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := *view.PackageDir
	if _, err := w.SaveOwn(t.Context(), OwnInput{
		Project: run.project, Shot: "M01", Stage: "prompt", PackageDir: dir,
		Prompt: "Cut to the actor opening the door.", Approve: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.PrepareRequest(t.Context(), run.project, "M01", dir, nil); err != nil {
		t.Fatal(err)
	}
	request := requestFile(t, dir, "request-01")
	if request.Value("model") != sheetOption.Model || dynvalue.GetPath(request, "parameters", "duration") != float64(22) ||
		sheetOption.Unavailable != "" || !strings.Contains(sheetOption.Condition, "22 с") {
		t.Fatalf("Прогноз %+v, запрос %s", sheetOption, dynvalue.Stringify(request))
	}
}

func TestShootingChoicesMatchReferencesRequest(t *testing.T) {
	run := ownRun(t)
	w := refsFrameWorkflow(t, run)
	predict, err := w.ShootingChoices(t.Context(), run.project, "M02")
	if err != nil {
		t.Fatal(err)
	}
	option := shootingOption(t, predict, methodReferences, "test-refs")
	dir := refsApprovedAttempt(t, run, w, "M02")
	if _, err := refsPrompt(t, run, w, dir, "[#R01] is the opening image. [#R02] approaches [#R03]."); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	if _, err := w.PrepareRequest(t.Context(), run.project, "M02", dir, nil); err != nil {
		t.Fatal(err)
	}
	request := requestFile(t, fullDir(run, dir), "request-01")
	if request.Value("model") != option.Model || option.Unavailable != "" || len(inputSlots(request)) != 3 ||
		!strings.Contains(option.Condition, "9 с") || dynvalue.GetPath(request, "parameters", "duration") != float64(9) {
		t.Fatalf("Прогноз %+v, запрос %s", option, dynvalue.Stringify(request))
	}
}

// Число опор из прогноза соответствует выбору модели в настоящей локальной подготовке.
func TestShootingChoicesMatchKeyframeRequest(t *testing.T) {
	for _, frames := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(frames), func(t *testing.T) {
			run := ownRun(t)
			setShootingTestSettings(t, run, "kling", "1080p")
			w := requestWorkflowWithCatalog(t, run, "kling", testShootingCatalog())
			choices, err := w.ShootingChoices(t.Context(), run.project, "M01")
			if err != nil || choices.Reason != "" {
				t.Fatal(choices, err)
			}
			v3 := shootingOption(t, choices, shootingKeyframes, "kling-video-v3_0")
			if !strings.Contains(v3.Condition, "1–2") || !strings.Contains(v3.Condition, "3 сохранённых образов") {
				t.Fatal(v3)
			}
			dir := approvedVideoPlan(t, run, w, 1600, frames, "Камера держит плакат.")
			if _, err := w.PrepareRequest(t.Context(), run.project, "M01", dir, nil); err != nil {
				t.Fatal(err)
			}
			want := "kling-video-v3_0"
			if frames == 3 {
				want = "kling-video-v4_0"
			}
			request := requestFile(t, dir, "request-01")
			option := shootingOption(t, choices, shootingKeyframes, want)
			if request.Value("model") != want || len(inputSlots(request)) != frames ||
				dynvalue.GetPath(request, "parameters", "duration") != float64(9) ||
				option.Unavailable != "" || !strings.Contains(option.Condition, "9 с") {
				t.Fatalf("Прогноз %+v, запрос %s", option, dynvalue.Stringify(request))
			}
		})
	}
}

func TestShootingChoicesPlanKindsAndCatalog(t *testing.T) {
	run := ownRun(t)
	setShootingTestSettings(t, run, "kling", "1080p")
	w := requestWorkflowWithCatalog(t, run, "kling", `{"reports":[],"problems":[{"command":"image_to_video","message":"Объявления недоступны."}]}`)
	result, err := w.ShootingChoices(t.Context(), run.project, "M01")
	if err != nil || len(result.Options) != 0 || !strings.Contains(result.Reason, "Объявления недоступны") {
		t.Fatal(result, err)
	}
	w.options.VideoMedia = nil
	for _, entry := range []struct {
		field  string
		value  any
		reason string
	}{
		{"static_shot", true, "Сборка"},
		{"derived_from", mapObject(map[string]any{"shot": "M02"}), "материала M02"},
		{"lipsync", true, "по одной опоре"},
	} {
		changeShootingTestScene(t, run, "M01", func(scene, _ *dynvalue.Object) { scene.Set(entry.field, entry.value) })
		result, err = w.ShootingChoices(t.Context(), run.project, "M01")
		if err != nil || len(result.Options) != 0 || !strings.Contains(result.Reason, entry.reason) {
			t.Errorf("%s: %+v, %v", entry.field, result, err)
		}
		changeShootingTestScene(t, run, "M01", func(scene, _ *dynvalue.Object) { scene.Delete(entry.field) })
	}
}

func TestShootingChoicesWithSpeechSupport(t *testing.T) {
	run := ownRun(t)
	info, _ := mediaproviders.Lookup("kling")
	info.LipSync = &mediaproviders.LipSync{Min: 5, Max: 15}
	t.Cleanup(mediaproviders.Register("kling", info))
	setShootingTestSettings(t, run, "kling", "1080p")
	changeShootingTestScene(t, run, "M01", func(scene, _ *dynvalue.Object) { scene.Set("lipsync", true) })
	catalog := strings.Replace(testShootingCatalog(), `"tail_image":{},"keyframe_1":{}`, `"tail_image":{},"keyframe_1":{},"audio_1":{}`, 1)
	w := requestWorkflowWithCatalog(t, run, "kling", catalog)
	result, err := w.ShootingChoices(t.Context(), run.project, "M01")
	if err != nil || result.Reason != "" {
		t.Fatal(result, err)
	}
	if option := shootingOption(t, result, shootingKeyframes, "kling-video-v4_0"); option.Unavailable != "" || !strings.Contains(option.Condition, "WAV") {
		t.Fatal(option)
	}
	if option := shootingOption(t, result, shootingKeyframes, previewVideo); option.Unavailable != textModelNoSpeech {
		t.Fatal(option)
	}
}
