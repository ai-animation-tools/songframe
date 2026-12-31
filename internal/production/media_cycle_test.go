package production_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/mediacmd"
	"songframe/internal/production"
	"songframe/internal/shoteffects"
	"songframe/internal/tools"
)

// realMedia подставляет настоящие FFmpeg/ffprobe из PATH; без них тест пропускается.
func realMedia(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg не найден в PATH")
	}
	ffprobe, err = exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe не найден в PATH")
	}
	saved := mediacmd.Programs
	mediacmd.Programs = func() (string, string) { return ffmpeg, ffprobe }
	t.Cleanup(func() { mediacmd.Programs = saved })
	return ffmpeg, ffprobe
}

// probeVideo — число кадров, частота и размер первого видеопотока по ffprobe.
func probeVideo(t *testing.T, ffprobe, path string) (frames, rate, size string, audio bool) {
	t.Helper()
	output, err := exec.Command(ffprobe, "-v", "error", "-count_frames", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var info struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
			Frames    string `json:"nb_read_frames"`
			Rate      string `json:"r_frame_rate"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(output, &info); err != nil {
		t.Fatal(err)
	}
	for _, stream := range info.Streams {
		switch stream.CodecType {
		case "video":
			frames, rate = stream.Frames, stream.Rate
			size = strings.Join([]string{itoa(stream.Width), itoa(stream.Height)}, "x")
		case "audio":
			audio = true
		}
	}
	return frames, rate, size, audio
}

// frameDigests — MD5 декодированных кадров видеопотока по порядку (framemd5 FFmpeg).
func frameDigests(t *testing.T, ffmpeg, path string) []string {
	t.Helper()
	output, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-map", "0:v:0", "-f", "framemd5", "-").Output()
	if err != nil {
		t.Fatalf("framemd5 %s: %v", path, err)
	}
	digests := []string{}
	for _, line := range strings.Split(string(output), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ",")
		digests = append(digests, strings.TrimSpace(fields[len(fields)-1]))
	}
	return digests
}

func itoa(value int) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// checkAcceptedRoadmap сверяет готовность и ссылку на текущий монтаж M03
// независимо от штатной проверки всех представлений.
func checkAcceptedRoadmap(t *testing.T, project, video string) {
	t.Helper()
	relative, err := filepath.Rel(project, video)
	if err != nil {
		t.Fatal(err)
	}
	// В checks-base готовы M01 и M02 (360 кадров). Приёмка M03 добавляет 120
	// из 900 кадров проекта. Готовность имеет приоритет над наличием пакета,
	// поэтому его последующая очистка не меняет строку плана.
	current, err := os.ReadFile(filepath.Join(project, "ROADMAP.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Всего 5 планов; готовы 3.",
		"| В процессе | 0 | 0,0% |",
		"**По хронометражу готово 53,3%** — 00:16.0 из 00:30.0.",
		"| **Готово** | [Постановка](plan/storyboard.md#m03) · [Манифест](assets/shots/M03/manifest.json) · [Видео](" + filepath.ToSlash(relative) + ") |",
	} {
		if !strings.Contains(string(current), want) {
			t.Fatalf("в ROADMAP после приёмки нет %q", want)
		}
	}
	result, err := tools.Run(project, "update_scene_views", []string{"--check"})
	if err != nil || result.Code == nil || *result.Code != 0 || result.Stdout != "Представления актуальны.\n" || result.Stderr != "" {
		t.Fatalf("представления после приёмки: %v\n%s\n%s", err, result.Stdout, result.Stderr)
	}
}

// TestPaidCycleWithRealRender — на тестовом провайдере полный цикл оценка → согласие → отправка →
// скачивание → техническая сводка → приёмка участка с настоящим рендером FFmpeg. Скачанный оригинал длиннее окна плана и со звуком генератора; комплект плана
// получает отрендеренный участок ровно в окно (120 кадров на 30 к/с, 1920×1080, без звука),
// побайтную копию оригинала, манифест режима и обновлённые представления, а пакет очищается.
// Два повторных монтажа меняют принятый участок без новой отправки и расхода.
func TestPaidCycleWithRealRender(t *testing.T) {
	ffmpeg, ffprobe := realMedia(t)
	e := newEnv(t, "test-video")
	// Результат сервиса — 5 с видео 1920×1080 25 к/с с тоном: частота и длина отличаются от шкалы
	// монтажа, поэтому рендер обязан пересчитать кадры, а не скопировать файл.
	original := filepath.Join(t.TempDir(), "video.mp4")
	// Движущаяся шкала testsrc различает кадры и быстро кодируется при повторном
	// монтаже, когда параллельно с FFmpeg работают остальные проверки.
	command := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=1920x1080:rate=25:duration=5", "-f", "lavfi", "-i", "sine=frequency=440:duration=5",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "-fflags", "+bitexact", original)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("видео сервиса: %v %s", err, output)
	}
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.service.Dir, "video.mp4"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(info); finished.Status != jobs.StatusDone {
		t.Fatalf("отправка и скачивание: %s", finished.Log)
	}
	if e.paid() != 1 {
		t.Fatalf("платных отправок %d", e.paid())
	}
	view := e.view()
	if view.ResultToken == "" {
		t.Fatal("нет скачанного результата")
	}

	sheet, err := e.prod.ContactSheet(e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(sheet); finished.Status != jobs.StatusDone {
		t.Fatalf("сводка: %s", finished.Log)
	}

	start, end := 0.5, 4.5
	// Предпросмотр участка до приёмки: тот же рендер, ровно окно плана; кадры сверяются с
	// принятым видео после приёмки.
	preview, err := production.CutPreviewFor(t.Context(), e.project, e.pkg, production.AcceptOptions{Mode: "cut", CutStart: &start, CutEnd: &end})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Frames != 120 || !strings.HasPrefix(preview.Path, filepath.Join(e.pkg, "preview")+string(filepath.Separator)) {
		t.Fatalf("предпросмотр %+v", preview)
	}
	previewFrames := frameDigests(t, ffmpeg, preview.Path)
	if again, err := production.CutPreviewFor(t.Context(), e.project, e.pkg, production.AcceptOptions{Mode: "cut", CutStart: &start, CutEnd: &end}); err != nil || again.Path != preview.Path {
		t.Fatalf("повторный предпросмотр %+v, %v", again, err)
	}
	if _, err := production.CutPreviewFor(t.Context(), e.project, e.pkg, production.AcceptOptions{Mode: "cut", CutStart: &start, CutEnd: &end, Speed: "0.8"}); err == nil {
		t.Fatal("участок не по окну принят предпросмотром")
	}
	view = e.view()
	roadmap := filepath.Join(e.project, "ROADMAP.md")
	beforeAcceptance, err := os.ReadFile(roadmap)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := e.prod.Accept(e.project, "M03", e.pkg, production.AcceptOptions{Mode: "cut", ExpectedResultToken: view.ResultToken, CutStart: &start, CutEnd: &end})
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(accepted); finished.Status != jobs.StatusDone {
		t.Fatalf("приёмка участка: %s", finished.Log)
	}
	kit := filepath.Join(e.project, "assets", "shots", "M03")
	var manifest map[string]any
	raw, err := os.ReadFile(filepath.Join(kit, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"filter"`) || !strings.Contains(string(raw), "ffmpeg_version") {
		t.Fatalf("манифест без рецепта рендера: %s", raw)
	}
	if _, err := os.Stat(e.pkg); !os.IsNotExist(err) {
		t.Fatalf("пакет не очищен: %v", err)
	}
	// Оба повторных монтажа используют тот же оригинал. Расход остаётся за пять
	// заказанных секунд (2 + 5 × 7), даже когда в план вошли только четыре.
	checkAccepted := func(wantFrames []string) string {
		t.Helper()
		if copied, err := os.ReadFile(filepath.Join(kit, "original.mp4")); err != nil || !bytes.Equal(copied, data) {
			t.Fatalf("оригинал комплекта не сохранён побайтно: %v", err)
		}
		if e.paid() != 1 {
			t.Fatalf("отправок после приёмки: %d", e.paid())
		}
		summary, err := production.SpendFor(e.project, "M03")
		if err != nil || summary.Videos != 1 || summary.Attempts != 1 || summary.Rejected != 0 ||
			summary.AcceptedSeconds == nil || *summary.AcceptedSeconds != 4 ||
			len(summary.Entries) != 1 || !summary.Entries[0].Accepted || !summary.Entries[0].Estimated ||
			len(summary.Totals) != 1 || summary.Totals[0].Amount != 37 {
			t.Fatalf("расход принятого плана: %+v %v", summary, err)
		}
		// После «Изменить участок» video.mp4 остаётся прежней версией.
		// Сверяем с предпросмотром именно тот файл, который откроет плеер.
		view, err := production.ViewProduction(e.project)
		if err != nil {
			t.Fatal(err)
		}
		for _, shot := range view.Shots {
			if shot.ID != "M03" {
				continue
			}
			if shot.State != production.StateCompleted || shot.Asset == nil || shot.Asset.Video == nil {
				t.Fatalf("нет принятого видео M03: %+v", shot)
			}
			video := *shot.Asset.Video
			if got := frameDigests(t, ffmpeg, video); len(got) != 120 || !slices.Equal(got, wantFrames) {
				t.Fatalf("кадры принятого видео %s (%d) и предпросмотра (%d) различаются", video, len(got), len(wantFrames))
			}
			checkAcceptedRoadmap(t, e.project, video)
			return video
		}
		t.Fatal("M03 пропал из производства")
		return ""
	}
	firstVideo := checkAccepted(previewFrames)
	frames, rate, size, audio := probeVideo(t, ffprobe, firstVideo)
	if frames != "120" || rate != "30/1" || size != "1920x1080" || audio {
		t.Fatalf("рендер участка: %s кадров, %s, %s, звук %v", frames, rate, size, audio)
	}

	// «Изменить участок»: эффект плана применён к принятому видео, затем участок меняется из
	// оригинала комплекта с удержанием первого кадра. Создаётся новая ревизия участка;
	// оригинал, сведения о генерации, отпечаток постановки и расход прежние, эффект устаревает
	// с прежней цепочкой.
	if _, err := shoteffects.Render(t.Context(), e.project, "M03", []shoteffects.Step{{Effect: "reverse"}}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	statusBefore, err := os.ReadFile(filepath.Join(e.project, "plan", "production-status.json"))
	if err != nil {
		t.Fatal(err)
	}
	recutStart, recutEnd := 1.0, 4.0
	recutOptions := production.AcceptOptions{Mode: "cut", CutStart: &recutStart, CutEnd: &recutEnd, HoldFirst: 30}
	recutPreview, err := e.prod.RecutPreview(t.Context(), e.project, "M03", recutOptions)
	if err != nil || recutPreview.Frames != 120 {
		t.Fatalf("предпросмотр нового участка %+v, %v", recutPreview, err)
	}
	recut, err := e.prod.Recut(e.project, "M03", recutOptions)
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(recut); finished.Status != jobs.StatusDone {
		t.Fatalf("новый участок: %s", finished.Log)
	}
	recutFrames := frameDigests(t, ffmpeg, recutPreview.Path)
	recutVideo := checkAccepted(recutFrames)
	if recutVideo == firstVideo || slices.Equal(recutFrames, previewFrames) {
		t.Fatal("участок не изменился")
	}
	recutRaw, err := os.ReadFile(filepath.Join(kit, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recutManifest map[string]any
	if err := json.Unmarshal(recutRaw, &recutManifest); err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(manifest["generation"])
	after, _ := json.Marshal(recutManifest["generation"])
	if string(before) != string(after) {
		t.Fatal("сведения о генерации комплекта изменились")
	}
	acceptedEdit := recutManifest["accepted_edit"].(map[string]any)
	if acceptedEdit["hold_first_seconds"] != 1.0 || acceptedEdit["frames"] != 120.0 {
		t.Fatalf("рецепт участка: %v", acceptedEdit)
	}
	if statusAfter, err := os.ReadFile(filepath.Join(e.project, "plan", "production-status.json")); err != nil || !bytes.Equal(statusAfter, statusBefore) {
		t.Fatalf("отпечаток постановки изменился: %v", err)
	}
	effect, err := shoteffects.Read(e.project, "M03")
	if err != nil || effect.Stale == "" || len(effect.Steps) != 1 || effect.Steps[0].Effect != "reverse" {
		t.Fatalf("эффект после нового участка: %+v %v", effect, err)
	}

	// Скорость по частям: участок 1–4 с, первая секунда замедлена вдвое, остальное в реальной
	// скорости — 60 + 60 кадров ровно в окно. Кадры фильтра частей сверяются с кадрами оригинала
	// без сжатия: каждый кадр медленной части показан дважды, быстрая часть идёт кадр в кадр.
	partsOptions := production.AcceptOptions{Mode: "cut", CutStart: &recutStart, CutEnd: &recutEnd,
		SpeedParts: []production.AcceptSpeedPart{{End: 2, Speed: "0.5"}, {End: 4, Speed: "1"}}}
	partsPreview, err := e.prod.RecutPreview(t.Context(), e.project, "M03", partsOptions)
	if err != nil || partsPreview.Frames != 120 {
		t.Fatalf("предпросмотр частей %+v, %v", partsPreview, err)
	}
	partsRecut, err := e.prod.Recut(e.project, "M03", partsOptions)
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(partsRecut); finished.Status != jobs.StatusDone {
		t.Fatalf("участок по частям: %s", finished.Log)
	}
	partsVideo := checkAccepted(frameDigests(t, ffmpeg, partsPreview.Path))
	if partsVideo == firstVideo || partsVideo == recutVideo {
		t.Fatal("участок по частям не получил отдельную ревизию")
	}
	partsRaw, err := os.ReadFile(filepath.Join(kit, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var partsManifest struct {
		AcceptedEdit struct {
			Speed struct {
				Ratio string `json:"ratio"`
				Parts []struct {
					Interval []int  `json:"source_frame_interval_exclusive"`
					Ratio    string `json:"ratio"`
					Motion   int    `json:"motion_frames"`
				} `json:"parts"`
			} `json:"speed"`
			Rebuild struct {
				Stages []struct {
					Filter string `json:"filter"`
				} `json:"stages"`
			} `json:"rebuild"`
		} `json:"accepted_edit"`
	}
	if err := json.Unmarshal(partsRaw, &partsManifest); err != nil {
		t.Fatal(err)
	}
	speed := partsManifest.AcceptedEdit.Speed
	if speed.Ratio != "3/4" || len(speed.Parts) != 2 || speed.Parts[0].Ratio != "1/2" || speed.Parts[0].Motion != 60 ||
		speed.Parts[1].Ratio != "1" || speed.Parts[1].Motion != 60 || speed.Parts[0].Interval[0] != 30 || speed.Parts[1].Interval[1] != 120 {
		t.Fatalf("скорость по частям в манифесте: %+v", speed)
	}
	filter := partsManifest.AcceptedEdit.Rebuild.Stages[0].Filter
	_, tail, found := strings.Cut(filter, "concat=n=2:v=1:a=0,")
	if !found {
		t.Fatalf("фильтр частей: %s", filter)
	}
	digestsOf := func(graph string) []string {
		output, err := exec.Command(ffmpeg, "-v", "error", "-i", filepath.Join(kit, "original.mp4"), "-map", "0:v:0", "-vf", graph, "-f", "framemd5", "-").Output()
		if err != nil {
			t.Fatalf("framemd5 %s: %v", graph, err)
		}
		digests := []string{}
		for _, line := range strings.Split(string(output), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				fields := strings.Split(line, ",")
				digests = append(digests, strings.TrimSpace(fields[len(fields)-1]))
			}
		}
		return digests
	}
	partsFrames := digestsOf(filter)
	sourceFrames := digestsOf("fps=30,trim=start_frame=30:end_frame=120," + tail)
	if len(partsFrames) != 120 || len(sourceFrames) != 90 {
		t.Fatalf("кадров результата %d, оригинала %d", len(partsFrames), len(sourceFrames))
	}
	// После перехода с 25 на 30 к/с в трёх секундах должны остаться
	// все 75 разных исходных кадров. На статичной картинке сдвиг был бы незаметен.
	distinct := make(map[string]bool)
	for _, frame := range sourceFrames {
		distinct[frame] = true
	}
	if len(distinct) != 75 {
		t.Fatalf("в исходном участке %d разных кадров, ожидалось 75", len(distinct))
	}
	for k := 0; k < 30; k++ {
		if partsFrames[2*k] != sourceFrames[k] || partsFrames[2*k+1] != sourceFrames[k] {
			t.Fatalf("медленная часть: кадры %d и %d не кадр %d оригинала", 2*k, 2*k+1, 30+k)
		}
	}
	for k := 0; k < 60; k++ {
		if partsFrames[60+k] != sourceFrames[30+k] {
			t.Fatalf("часть в реальной скорости: кадр %d не кадр %d оригинала", 60+k, 60+k)
		}
	}

	// Контроль самой проверки: возвращаем только документ до приёмки.
	if err := os.WriteFile(roadmap, beforeAcceptance, 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := tools.Run(e.project, "update_scene_views", []string{"--check"})
	if err != nil || result.Code == nil || *result.Code != 1 || result.Stdout != "" || result.Stderr != "Устарели представления: ROADMAP.md\n" {
		t.Fatalf("устаревший ROADMAP: %v\n%s\n%s", err, result.Stdout, result.Stderr)
	}
	if after, err := os.ReadFile(roadmap); err != nil || !bytes.Equal(after, beforeAcceptance) {
		t.Fatalf("проверка перезаписала ROADMAP: %v", err)
	}
}
