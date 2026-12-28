package productionworkflow

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/costcheck"
	"songframe/internal/dynvalue"
	"songframe/internal/mediaapi"
	"songframe/internal/mediarequest"
	"songframe/internal/production"
	"songframe/internal/providers"
)

const previewVideo = "kling-video-v4_5_preview"

// klingVideoCatalog — сокращённые объявления двух аккаунтов. Порядок каталога
// намеренно отличается от предпочтений адаптера. Значения по умолчанию не должны менять заказ.
func klingVideoCatalog(provider string) string {
	seconds := []string{}
	for n := 3; n <= 45; n++ {
		seconds = append(seconds, strconv.Itoa(n))
	}
	durations := func(max int) string {
		values, _ := json.Marshal(seconds[:max-2])
		return string(values)
	}
	resolutions, resolution, duration := `["720p","1080p"]`, "1080p", "30"
	if provider == "kling-cn" {
		resolutions, resolution, duration = `["720p"]`, "480p", "15"
	}
	preview := fmt.Sprintf(`{"duration":{"allowed":%s,"default":%q},"resolution":{"allowed":["480p","1080p"],"default":%q},"aspect_ratio":{"allowed":["auto","16:9"]},"imageCount":{"allowed":["1"]}}`, durations(45), duration, resolution)
	return fmt.Sprintf(`{"reports":[
 {"command":"text_to_video","models":{"kling-video-v4_5_preview":{"arguments":%s,"slots":{},"limits":{}}}},
 {"command":"image_to_video","models":{
 "kling-video-v4_5_preview":{"arguments":%s,"slots":{"first_image":{"required":true},"tail_image":{}},"limits":{}},
 "kling-video-v4_0":{"arguments":{"duration":{"allowed":%s},"resolution":{"allowed":%s}},"slots":{"first_image":{},"tail_image":{},"keyframe_1":{}},"limits":{}},
 "kling-video-v3_0":{"arguments":{"duration":{"allowed":%s},"resolution":{"allowed":%s},"enable_audio":{"allowed":["true","false"]},"prefer_multi_shots":{"allowed":["true","false"]}},"slots":{"first_image":{"required":true},"tail_image":{}},"limits":{}}
 }}],"problems":[]}`, preview, preview, durations(30), resolutions, durations(15), resolutions)
}

// TestKlingVideoSelection идёт от настроек проекта до вопроса об отправке.
// При конфликте входов с разрешением нельзя удалить опору или снизить качество.
func TestKlingVideoSelection(t *testing.T) {
	const v3, v4 = "kling-video-v3_0", "kling-video-v4_0"
	for _, tc := range []struct {
		provider, resolution, preferred string
		frames                          int
		want                            string
	}{
		{"kling", "1080p", "", 2, v3},
		{"kling", "1080p", previewVideo, 1, previewVideo},
		{"kling", "1080p", previewVideo, 3, v4},
		{"kling-cn", "1080p", "", 2, previewVideo},
		{"kling-cn", "480p", previewVideo, 1, previewVideo},
		{"kling-cn", "1080p", previewVideo, 3, ""},
		{"kling-cn", "720p", "", 3, v4},
	} {
		t.Run(fmt.Sprintf("%s/%s/%d", tc.provider, tc.resolution, tc.frames), func(t *testing.T) {
			run := ownRun(t)
			path := filepath.Join(run.project, "plan/project.json")
			project, err := readJSON(path)
			if err != nil {
				t.Fatal(err)
			}
			settings := dynvalue.Get(dynvalue.Get(project, "generation"), "video").(*dynvalue.Object)
			settings.Set("provider", tc.provider)
			settings.Set("resolution", tc.resolution)
			if tc.preferred != "" {
				settings.Set("model", tc.preferred)
			}
			if err := writeProjectJSON(path, project); err != nil {
				t.Fatal(err)
			}
			w := requestWorkflowWithCatalog(t, run, tc.provider, klingVideoCatalog(tc.provider))
			dir := approvedVideoPlan(t, run, w, 1600, tc.frames, "Камера приближается к плакату.")
			if tc.want == "" {
				reason := rejectedRequest(t, run, w, "M01", dir, nil, 1).Error()
				for _, part := range []string{previewVideo, v3, v4, roleMiddleFrame, "1080p", "720p"} {
					if !strings.Contains(reason, part) {
						t.Fatalf("нет %q в отказе %s", part, reason)
					}
				}
				if strings.Contains(reason, "keyframe_1") || strings.Count(reason, roleMiddleFrame) != 1 {
					t.Fatal(reason)
				}
				return
			}
			check := func(model string, change *RequestChange) {
				t.Helper()
				if _, err := w.PrepareRequest(t.Context(), run.project, "M01", dir, change); err != nil {
					t.Fatal(err)
				}
				pkg, err := production.ReadPackage(run.project, dir)
				if err != nil || pkg == nil || pkg.Pending() == nil || pkg.Request == nil {
					t.Fatal("нет запроса на подтверждение", err)
				}
				name := "request-01"
				if change != nil {
					name = "request-02"
				}
				if filepath.Base(pkg.Request.Dir) != name || pkg.Request.Provider == nil || *pkg.Request.Provider != tc.provider || string(pkg.Request.Model) != strconv.Quote(model) {
					t.Fatal("вопрос относится к другому запросу", pkg.Request.Dir, string(pkg.Request.Model))
				}
				request := requestFile(t, dir, name)
				if request.Value("provider") != tc.provider || request.Value("model") != model || request.Value("command") != "image_to_video" {
					t.Fatalf("запрос %v %v %v", request.Value("provider"), request.Value("model"), request.Value("command"))
				}
				args := request.Value("parameters")
				if dynvalue.Get(args, "duration") != float64(9) || dynvalue.Get(args, "resolution") != tc.resolution || len(inputSlots(request)) != tc.frames {
					t.Fatal(dynvalue.JSONText(args), inputSlots(request))
				}
				if model == previewVideo {
					// Оценка по таблице подключения без накопленных списаний. Отправки нет.
					frozen, _, err := mediarequest.LoadAttempt(pkg.Request.Dir, true)
					if err != nil {
						t.Fatal(err)
					}
					table, err := costcheck.PricingFor(frozen, "", run.local)
					if err != nil {
						t.Fatal(err)
					}
					price, err := costcheck.EstimateCost(table, frozen)
					if err != nil || price.Credits != nil {
						t.Fatalf("цена без ставки и наблюдений: %v, %v", price, err)
					}
					if got := dynvalue.JSONText(args); got != fmt.Sprintf(`{"duration":9,"imageCount":1,"resolution":%q}`, tc.resolution) {
						t.Fatal(got)
					}
					slots := []string{"first_image:Первый кадр", "tail_image:Последний кадр"}
					if !slices.Equal(inputSlots(request), slots[:tc.frames]) {
						t.Fatal(inputSlots(request))
					}
				}
			}
			check(tc.want, nil)
			if tc.want == v3 {
				check(previewVideo, &RequestChange{Model: previewVideo})
			}
			if tc.want == v4 {
				options, err := w.RequestOptions(t.Context(), run.project, "M01", dir)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.ContainsFunc(options.Models, func(m RequestModel) bool {
					return m.ID == previewVideo && strings.Contains(m.Unavailable, roleMiddleFrame)
				}) {
					t.Fatal(options.Models)
				}
				rejectedRequest(t, run, w, "M01", dir, &RequestChange{Model: previewVideo}, 1)
			}
		})
	}
}

// TestKlingPreviewConstraints проверяет запрос до записи. Текст без опор и один
// конечный кадр не возникают в обычном описании, поэтому здесь входом служит селектор.
func TestKlingPreviewConstraints(t *testing.T) {
	for _, id := range []string{"kling", "kling-cn"} {
		t.Run(id, func(t *testing.T) {
			run := ownRun(t)
			w := requestWorkflowWithCatalog(t, run, id, klingVideoCatalog(id))
			media, _ := w.options.VideoMedia(id)
			caps := media.Capabilities(t.Context(), run.project)
			// Как в «Изменить», проверяем именно 4.5 без подбора другой модели.
			caps.Models = slices.DeleteFunc(caps.Models, func(m mediaapi.Model) bool { return m.ID != previewVideo })
			base := providers.PaidInput{Project: run.project, Kind: "video", Model: previewVideo, Outputs: 1, Prompt: "По воде идёт рябь."}
			path := editPNG(t, run, "source/props/frame.png", "кадр")
			for _, cmd := range []string{"text_to_video", "image_to_video"} {
				req := base
				req.Command = cmd
				if cmd == "image_to_video" {
					req.Inputs = []providers.PaidInputItem{{Flag: "input", Slot: "first_image", Path: path}}
				}
				for _, tc := range []struct {
					window, seconds int
					resolution      string
					ok              bool
				}{
					{1, 2, "480p", false}, {2, 3, "480p", true}, {29, 30, "1080p", true}, {30, 31, "1080p", true},
					{44, 45, "480p", true}, {45, 45, "1080p", false}, {45, 46, "1080p", false}, {8, 9, "720p", false},
				} {
					req.DurationConstraint = &providers.DurationConstraint{WindowSeconds: float64(tc.window), Rule: "min_supported_strictly_greater_than_window"}
					req.Parameters = mapObject(map[string]any{"duration": float64(tc.seconds), "resolution": tc.resolution})
					if _, err := providers.SelectPaidRequest(media.Paid, req, caps, nil); (err == nil) != tc.ok {
						t.Fatalf("%s %+v: %v", cmd, tc, err)
					}
				}
			}
			req := base
			req.Command = "image_to_video"
			req.Parameters = mapObject(map[string]any{"duration": float64(9), "resolution": "1080p"})
			req.Inputs = []providers.PaidInputItem{{Flag: "input", Slot: "tail_image", Path: path}}
			if _, err := providers.SelectPaidRequest(media.Paid, req, caps, nil); err == nil || !strings.Contains(err.Error(), "first_image") {
				t.Fatalf("один конечный кадр: %v", err)
			}
			req.Inputs = nil
			for _, cmd := range []string{"omni_ref_video", "motion_control"} {
				req.Command = cmd
				if _, err := providers.SelectPaidRequest(media.Paid, req, caps, nil); err == nil || !strings.Contains(err.Error(), cmd) {
					t.Fatalf("%s: %v", cmd, err)
				}
			}
		})
	}
}

// TestKlingImageSelection — явный выбор Image 4.0 для первой и следующих опор.
// Ранее принятая опора сама по себе требует команды с изображением.
func TestKlingImageSelection(t *testing.T) {
	for _, id := range []string{"kling", "kling-cn"} {
		t.Run(id, func(t *testing.T) {
			paid, ok := providers.PaidAdapter(id)
			if !ok {
				t.Fatal(id)
			}
			allowed := `["2k","4k","8k"]`
			if id == "kling-cn" {
				allowed = `["2k"]`
			}
			const model = "kling-image-v4_0"
			args := json.RawMessage(`{"img_resolution":{"allowed":` + allowed + `},"aspect_ratio":{"allowed":["16:9"]},"story_mode":{"allowed":["true","false"]},"imageCount":{"allowed":["1"]}}`)
			caps := mediaapi.Capabilities{Provider: id, Kind: "image", Available: true, Models: []mediaapi.Model{
				{ID: model, Command: "text_to_image", Arguments: args, Slots: json.RawMessage(`{}`)},
				{ID: model, Command: "image_to_image", Arguments: args, Slots: json.RawMessage(`{"image_1":{"required":true}}`)},
			}}
			run := ownRun(t)
			root := run.project
			path := "source/props/sign.png"
			full := editPNG(t, run, path, "плакат")
			media := providers.NewPaidMedia(paid, "image", providers.PaidOptions{})
			for _, res := range []string{"2k", "4k", "8k"} {
				for _, source := range []string{"текст", "референс", "опора"} {
					input := mediaapi.ImagesInput{Project: root, Shot: "M01", PackageDir: filepath.Join(root, "plan/batches/M01-attempt-01"), Frames: []mediaapi.FramePrompt{{ID: "K01", Prompt: "Плакат на стене."}}}
					command := "text_to_image"
					if source != "текст" {
						command = "image_to_image"
						if source == "референс" {
							input.Frames[0].ReferencePaths = []string{path}
						} else {
							input.Frames[0].ID = "K02"
							input.ApprovedFrames = &[]mediaapi.ApprovedFrame{{ID: "K01", Path: full}}
						}
					}
					settings := mapObject(map[string]any{"provider": id, "model": model, "resolution": res, "outputs": float64(1), "aspect_ratio": "16:9"})
					draft, err := frameImageRequest(paid, input, settings, caps, func(string) bool { return true })
					if id == "kling-cn" && res != "2k" {
						if err == nil || !strings.Contains(err.Error(), "img_resolution") {
							t.Fatal(res, source, err)
						}
						continue
					}
					if err != nil || draft.Model != model || draft.Command != command || draft.Parameters.Value("img_resolution") != res || draft.Parameters.Value("story_mode") != false {
						t.Fatal(res, source, draft, err)
					}
					if _, err := media.Prepare(t.Context(), draft, frameModels(caps, draft)); err != nil {
						t.Fatal(res, source, err)
					}
					if command == "image_to_image" && (len(draft.Inputs) != 1 || draft.Inputs[0].Slot != "image_1") {
						t.Fatal(draft.Inputs)
					}
				}
			}
		})
	}
}

// TestDraftSelection меняет только запрос. Сохранённое предпочтение проекта остаётся прежним.
func TestDraftSelection(t *testing.T) {
	for _, provider := range []string{"kling", "kling-cn"} {
		run := ownRun(t)
		path := filepath.Join(run.project, "plan/project.json")
		project, err := readJSON(path)
		if err != nil {
			t.Fatal(err)
		}
		settings := dynvalue.GetPath(project, "generation", "video").(*dynvalue.Object)
		settings.Set("provider", provider)
		if err := writeProjectJSON(path, project); err != nil {
			t.Fatal(err)
		}
		before := dynvalue.JSONText(project)
		w := requestWorkflowWithCatalog(t, run, provider, klingVideoCatalog(provider))
		dir := approvedVideoPlan(t, run, w, 1600, 2, "Река течёт.")
		ctx := t.Context()
		if _, err := w.PrepareRequest(ctx, run.project, "M01", dir, nil); err != nil {
			t.Fatal(err)
		}
		for _, res := range []string{"480p", "1080p"} {
			opts, err := w.RequestOptions(ctx, run.project, "M01", dir)
			if err != nil || opts.Resolution == res || !slices.ContainsFunc(opts.Models, func(m RequestModel) bool {
				return m.ID == previewVideo && slices.Equal(m.Resolutions, []string{"1080p", "480p"})
			}) {
				t.Fatal(opts, err)
			}
			if _, err := w.PrepareRequest(ctx, run.project, "M01", dir, &RequestChange{Model: previewVideo, Resolution: res}); err != nil {
				t.Fatal(err)
			}
			pkg, err := production.ReadPackage(run.project, dir)
			if err != nil || (pkg.Request.Draft != nil) != (res == "480p") || !strings.Contains(string(pkg.Request.Parameters), res) || len(pkg.Request.Inputs) != 2 {
				t.Fatal(pkg.Request, err)
			}
		}
		if _, err := w.PrepareRequest(ctx, run.project, "M01", dir, &RequestChange{Model: previewVideo, Resolution: "720p"}); err == nil {
			t.Fatal("несуществующий вариант")
		}
		after, err := readJSON(path)
		if err != nil || dynvalue.JSONText(after) != before {
			t.Fatal("изменились настройки проекта", err)
		}
	}
}
