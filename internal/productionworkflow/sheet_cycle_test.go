package productionworkflow

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/buildanimatic"
	"songframe/internal/dynvalue"
	"songframe/internal/jobs"
	"songframe/internal/mediaadapters"
	"songframe/internal/mediaapi"
	"songframe/internal/mediarequest"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/toolcli"
)

type sheetPreview struct{ previewAccount }

func (p sheetPreview) RequestRules() mediaapi.RequestRules {
	rules := p.requestRules.RequestRules()
	rules.Video.FinalCommand = "convert"
	return rules
}

// На M02 окно песни занимает кадры 240–359 при 30 к/с. Первые несколько
// кадров оригинала показывают лист, затем следует однотонная сцена с тоном.
func sheetVideo(t *testing.T, dir, image string, first int) []byte {
	t.Helper()
	path := filepath.Join(dir, "video.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-loop", "1", "-framerate", "30", "-i", image,
		"-f", "lavfi", "-i", "sine=frequency=440:duration=10",
		"-vf", fmt.Sprintf("drawbox=c=blue:t=fill:enable='gte(n,%d)'", first),
		"-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Видео сервиса: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Заказ готовится теми же действиями, что в окне производства.
// Подменяются только провайдер и ответ его каталога.
func prepareSheetCycle(t *testing.T, run *goldenRun, name string, sheet *production.Sheet) (*Workflow, *mediatest.Service, string, func(string) *production.PackageView) {
	t.Helper()
	if name != "unknown" {
		for _, tool := range []string{"ffmpeg", "ffprobe"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skip("Не установлен " + tool)
			}
		}
	}
	ctx := t.Context()
	root := run.project
	if name != "unknown" {
		// Единственный тон песни — с 9-й по 10-ю секунду. В окне M02
		// он всегда должен звучать с 1-й по 2-ю независимо от обрезки листа.
		out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=880:duration=1", "-af", "adelay=9000:all=1,apad=whole_dur=30", filepath.Join(root, "source", "track.mp3")).CombinedOutput()
		if err != nil {
			t.Fatalf("Песня: %v %s", err, out)
		}
	}
	fake, err := mediatest.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mediaadapters.Register(mediatest.ID, sheetPreview{previewAccount{requestRules{fake}}}))
	catalog := strings.Replace(requestCaps, `["720p","1080p"]`, `["480p","1080p"]`, 1)
	w := requestWorkflowWithCatalog(t, run, mediatest.ID, catalog)
	sheet.Panels = []production.SheetPanel{{Source: "portrait.png", Role: "Портрет", Width: .5, Height: 1}}
	v, err := w.SaveOwn(ctx, OwnInput{Project: root, Shot: "M02", Stage: "description", Method: methodSheet, Description: "Актёр открывает дверь.", RequestSeconds: 9, Sheet: sheet})
	if err != nil {
		t.Fatal(err)
	}
	dir := *v.PackageDir
	decideApprove(t, run, dir)
	const prompt = "Cut to the actor from the left panel."
	if _, err = w.SaveOwn(ctx, OwnInput{Project: root, Shot: "M02", Stage: "prompt", PackageDir: dir, Prompt: prompt}); err != nil {
		t.Fatal(err)
	}
	decideApprove(t, run, dir)
	if _, err = w.PrepareRequest(ctx, root, "M02", dir, nil); err != nil {
		t.Fatal(err)
	}
	if name != "direct" {
		if _, err = w.PrepareRequest(ctx, root, "M02", dir, &RequestChange{Model: "test-keyframes", Resolution: "480p"}); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(sheet.Path)
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) *production.PackageView {
		t.Helper()
		p, err := production.ReadPackage(root, path)
		if err != nil || p == nil || p.Request == nil {
			t.Fatal("Нет запроса", path, err)
		}
		r := p.Request
		if r.Sheet == nil || p.Sheet == nil || p.GenerationMethod != methodSheet || r.Sheet.Notes != sheet.Notes || len(r.Sheet.Panels) != 1 || r.Sheet.Panels[0] != sheet.Panels[0] ||
			len(r.Inputs) != 1 || string(r.Inputs[0].Role) != `"Лист"` || string(r.Inputs[0].Slot) != `"first_image"` || string(r.Model) != `"test-keyframes"` || r.PromptText == nil || *r.PromptText != prompt {
			t.Fatal("Потерян способ, текст или лист", path, p.GenerationMethod)
		}
		for _, file := range []string{p.Sheet.Path, r.Sheet.Path, r.Inputs[0].ImagePath} {
			got, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(got, original) {
				t.Fatal("Картинка листа изменилась", file, err)
			}
		}
		// На всех путях, включая повтор и перевод, к расчётным 9 с
		// прибавилась ровно одна секунда до оценки и подтверждения цены.
		if dynvalue.GetPath(readJSONOrNil(filepath.Join(r.Dir, "request.json")), "parameters", "duration") != float64(10) {
			t.Fatal("Неверная длительность заказа по листу", path)
		}
		if _, _, err := mediarequest.LoadAttempt(r.Dir, true); err != nil {
			t.Fatal("Нарушена целостность запроса", err)
		}
		return p
	}
	return w, fake, dir, read
}

func TestSheetCycle(t *testing.T) {
	for _, name := range []string{"direct", "final", "unknown"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			run := ownRun(t)
			root := run.project
			sheet := testSheet(t, 200)
			w, fake, dir, read := prepareSheetCycle(t, run, name, sheet)
			m := jobs.New(t.TempDir(), jobs.Options{SkipRestore: true})
			price := filepath.Join(fake.Dir, "pricing.json")
			setRate := func(rate int) {
				t.Helper()
				table := fmt.Sprintf(`{"schema_version":1,"currency":"credits","models":{"test-keyframes":{"base_credits":0,"per_second":{"1080p":%d,"480p":1}}},"observed":[]}`, rate)
				if err := os.WriteFile(price, []byte(table), 0600); err != nil {
					t.Fatal(err)
				}
			}
			setRate(3)
			opt := production.Options{Jobs: m, PricingFile: price}
			s := production.New(opt)
			wait := func(job jobs.Info, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				done, err := m.Wait(ctx, job.ID)
				if err != nil || done.Status != jobs.StatusDone {
					t.Fatal(err, done.Log)
				}
			}
			req := read(dir)
			// Повторный экспорт другой композиции по тому же внешнему пути.
			next, err := os.ReadFile(testSheet(t, 80).Path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(sheet.Path, next, 0600); err != nil {
				t.Fatal(err)
			}
			s = production.New(opt)
			reopened := read(dir)
			if *reopened.Request.SHA256 != *req.Request.SHA256 {
				t.Fatal("При повторном открытии изменился запрос")
			}
			send := func(pkg *production.PackageView, token string) (jobs.Info, error) {
				return s.Submit(root, pkg.Dir, *pkg.Request.SHA256, pkg.DecisionToken, token, token)
			}
			quote := func(pkg *production.PackageView) production.Quote {
				t.Helper()
				q, err := s.Quote(root, pkg.Dir, *pkg.Request.SHA256, pkg.DecisionToken)
				if err != nil {
					t.Fatal(err)
				}
				return q
			}
			q := quote(reopened)
			var video []byte
			if name != "unknown" {
				if err := fake.Configure(toolcli.Record("results", toolcli.Record("video", "video.mp4"))); err != nil {
					t.Fatal(err)
				}
				video = sheetVideo(t, fake.Dir, reopened.Request.Inputs[0].ImagePath, 5)
			}
			if name == "direct" {
				if q.Credits == nil || *q.Credits != 30 {
					t.Fatalf("Старая цена %+v", q)
				}
				setRate(4)
				if _, err := send(reopened, q.Token); err == nil || len(fake.Calls("submit")) != 0 {
					t.Fatal("Отправка по прежней цене")
				}
				reopened = read(dir)
				q = quote(reopened)
				if q.Credits == nil || *q.Credits != 40 {
					t.Fatalf("Новая цена %+v", q)
				}
			}
			wait(send(reopened, q.Token))
			received := read(dir)
			if name == "direct" {
				wait(s.Regenerate(root, "M02", dir))
				repeat := read(filepath.Join(root, "plan/batches/M02-attempt-02"))
				if !bytes.Equal(repeat.Request.Parameters, received.Request.Parameters) || len(fake.Calls("submit")) != 1 {
					t.Fatal("Повтор изменил заказ или отправился сам")
				}
				acceptSheetVideo(t, root, s, m, received, video, nil, 5)
				if kept := read(repeat.Dir); kept.DecisionToken != repeat.DecisionToken || kept.Pending() == nil || len(fake.Calls("submit")) != 1 {
					t.Fatal("Приёмка затронула подготовленный повтор")
				}
				wait(s.Regenerate(root, "M02", ""))
				read(filepath.Join(root, "plan/batches/M02-attempt-03"))
				return
			}
			final, err := w.PrepareFinal(ctx, root, "M02", dir, received.ResultToken)
			if err != nil {
				t.Fatal(err)
			}
			target := read(*final.PackageDir)
			finalRequest := readJSONOrNil(filepath.Join(target.Request.Dir, "request.json"))
			if dynvalue.GetPath(finalRequest, "final_source", "request_sha256") != *received.Request.SHA256 ||
				target.Request.FinalSource != *received.Request.GenerationID || target.Request.DraftPath == "" {
				t.Fatal("Нет ссылки на выбранный черновик")
			}
			if _, err = send(target, q.Token); err == nil || len(fake.Calls("submit")) != 1 {
				t.Fatal("Перенесено согласие черновика")
			}
			if name == "unknown" {
				if err = fake.Configure(toolcli.Record("submit", "unknown")); err != nil {
					t.Fatal(err)
				}
				job, err := send(target, quote(target).Token)
				if err != nil {
					t.Fatal(err)
				}
				if done, err := m.Wait(ctx, job.ID); err != nil || done.Status != jobs.StatusFailed {
					t.Fatal(err, done.Log)
				}
				if p := read(target.Dir); *p.Request.AttemptStatus != "submission_unknown" {
					t.Fatal("Не воспроизведён обрыв")
				}
				again, err := New(Options{}).PrepareFinal(ctx, root, "M02", dir, received.ResultToken)
				if err != nil || *again.PackageDir != target.Dir || len(fake.Calls("submit")) != 2 {
					t.Fatal("Лишний перевод", err)
				}
				return
			}
			finalBytes := sheetVideo(t, fake.Dir, target.Request.Inputs[0].ImagePath, 11)
			wait(send(target, quote(target).Token))
			acceptSheetVideo(t, root, s, m, read(target.Dir), finalBytes, video, 11)
			if len(fake.Calls("submit")) != 2 {
				t.Fatal("Повторная отправка")
			}
		})
	}
}

func acceptSheetVideo(t *testing.T, root string, s *production.Service, m *jobs.Manager, p *production.PackageView, video, draft []byte, first int) {
	t.Helper()
	start, end := float64(first)/30, float64(first+120)/30
	cleanup, err := production.AcceptCleanupFor(root, "M02", p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.Accept(root, "M02", p.Dir, production.AcceptOptions{Mode: "cut", ReplaceExisting: true, CutStart: &start, CutEnd: &end, ExpectedResultToken: p.ResultToken, ExpectedCleanup: cleanup})
	if err != nil {
		t.Fatal(err)
	}
	if done, err := m.Wait(t.Context(), job.ID); err != nil || done.Status != jobs.StatusDone {
		t.Fatal("Приёмка", err, done.Log)
	}
	dir := filepath.Join(root, "assets", "shots", "M02")
	kit, err := production.AcceptedKitFor(root, "M02")
	if err != nil || kit == nil || len(kit.Images) != 1 || kit.Images[0].Role == nil || *kit.Images[0].Role != "Лист" {
		t.Fatal("Нет листа в комплекте", err)
	}
	files := map[string][]byte{filepath.Join(dir, "original.mp4"): video}
	if draft != nil {
		if kit.FinalSource != p.Request.FinalSource {
			t.Fatal("Потерян номер черновика")
		}
		files[kit.DraftPath] = draft
	}
	for path, expected := range files {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatal("Утрачен оригинал", path, err)
		}
	}
	snapshot := readJSONOrNil(filepath.Join(dir, "generation-request.json"))
	sheet := production.ReadSheet(dir, dynvalue.Get(snapshot, "sheet"))
	if sheet == nil || sheet.Path != kit.Images[0].Path || sheet.Notes != p.Request.Sheet.Notes || !matchesDigest(sheet.Path, sheet.Version) {
		t.Fatal("Потеряна разметка листа в комплекте")
	}
	edit := dynvalue.Get(readJSONOrNil(filepath.Join(dir, "manifest.json")), "accepted_edit")
	if dynvalue.Stringify(dynvalue.Get(edit, "source_frame_interval_exclusive")) != fmt.Sprintf("[%d,%d]", first, first+120) || dynvalue.Get(edit, "frames") != float64(120) {
		t.Fatal("Сместились границы принятого участка")
	}
	accepted := filepath.Join(dir, "video.mp4")
	streams, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,nb_frames,r_frame_rate", "-of", "csv=p=0", accepted).Output()
	if err != nil || strings.TrimSpace(string(streams)) != "video,30/1,120" {
		t.Fatal("Участок должен занимать окно песни без звука генератора", string(streams), err)
	}
	pix, err := exec.Command("ffmpeg", "-v", "error", "-i", accepted, "-frames:v", "1", "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(pix) != 3 || pix[2] < 190 || pix[0] > 40 {
		t.Fatal("В начале остался лист", pix, err)
	}

	checkSheetAudio(t, root)
}

func checkSheetAudio(t *testing.T, root string) {
	t.Helper()
	fragment, err := buildanimatic.BuildFragment(t.Context(), root, "M02", "M02", func(string) error { return nil })
	if err != nil {
		t.Fatal("Фрагмент песни", err)
	}
	path := filepath.Join(root, fragment.Value("video").(string))
	pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a:0", "-ar", "8000", "-ac", "1", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	startSample, endSample := len(pcm), 0
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm[i:]))
		if sample > 256 || sample < -256 {
			startSample = min(startSample, i/2)
			endSample = i / 2
		}
	}
	const tolerance = 8000 / 30
	if startSample < 8000-tolerance || startSample > 8000+tolerance || endSample < 16000-tolerance || endSample > 16000+tolerance {
		t.Fatalf("Тон сместился в окне плана: отсчёты %d–%d при 8000 Гц", startSample, endSample)
	}
}
