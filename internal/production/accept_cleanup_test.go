package production_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"songframe/internal/acceptshot"
	"songframe/internal/app"
	"songframe/internal/jobs"
	"songframe/internal/mediatest"
	"songframe/internal/production"
	"songframe/internal/productionworkflow"
	"songframe/internal/staticshot"
	"songframe/internal/tools"
)

// TestAcceptCleanupNamesPaidAttempts — окно приёмки получает ровно те попытки плана, которые очистка
// удалит и за которые заплачено: оплаченное видео с суммой, загруженное видео без цены (сумма
// неизвестна), отправки опор; без принимаемой попытки, бесплатной попытки, папки, удерживаемой
// монтажом, и попыток другого плана. Своя опора файлом в расход попытки не входит. Затем очистка
// удаляет каждую названную папку: список и удаление считаются одним отбором.
func TestAcceptCleanupNamesPaidAttempts(t *testing.T) {
	project := t.TempDir()
	batches := filepath.Join(project, "plan", "batches")
	for _, name := range []string{"M04-attempt-01", "M04-attempt-02", "M04-attempt-03", "M04-attempt-04", "M04-attempt-05", "M04-attempt-06", "M05-attempt-01"} {
		if err := os.MkdirAll(filepath.Join(batches, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Попытка другого плана не пуста: пустую папку очистка убирает как опустевшую пробу.
	writeJSONFile(t, filepath.Join(batches, "M05-attempt-01", "workflow.json"), map[string]any{"shot": "M05"})
	// Сохранённый рецепт монтажа удерживает папку от очистки.
	writeJSONFile(t, filepath.Join(batches, "M04-attempt-06", "montage.json"), map[string]any{})
	amount := func(value float64) *float64 { return &value }
	entry := func(attempt, kind, status string, value *float64, frame string) map[string]any {
		return map[string]any{"shot": attempt[:3], "attempt": "plan/batches/" + attempt, "kind": kind, "provider": "test", "request_sha256": attempt + kind + frame,
			"generation_id": nil, "status": status, "amount": value, "unit": "credits", "frame": frame}
	}
	writeJSONFile(t, filepath.Join(project, "plan", "spend.json"), map[string]any{"schema_version": 1, "entries": []any{
		entry("M04-attempt-01", "video", "sent", amount(60), ""),
		entry("M04-attempt-02", "video", "sent", amount(80), ""),
		entry("M04-attempt-03", "video", "manual", nil, ""),
		entry("M04-attempt-05", "image", "sent", amount(5), ""),
		entry("M04-attempt-05", "image", "sent", amount(5), ""),
		entry("M04-attempt-05", "image", "manual", amount(3), "K02"),
		entry("M04-attempt-06", "video", "sent", amount(60), ""),
		entry("M05-attempt-01", "video", "sent", amount(60), ""),
	}})
	accepted := filepath.Join(batches, "M04-attempt-02")
	got, err := production.AcceptCleanupFor(project, "M04", accepted)
	if err != nil {
		t.Fatal(err)
	}
	relatives := []string{}
	for _, attempt := range got {
		relatives = append(relatives, attempt.Relative)
	}
	if want := []string{"plan/batches/M04-attempt-01", "plan/batches/M04-attempt-03", "plan/batches/M04-attempt-05"}; !slices.Equal(relatives, want) {
		t.Fatalf("попытки = %v, нужно %v", relatives, want)
	}
	paid, uploaded, images := got[0], got[1], got[2]
	if !paid.PaidVideo || paid.UploadedVideo || paid.Unknown || len(paid.Totals) != 1 || paid.Totals[0].Amount != 60 || *paid.Totals[0].Provider != "test" {
		t.Fatalf("оплаченное видео: %+v", paid)
	}
	if paid.Dir != filepath.Join(batches, "M04-attempt-01") {
		t.Fatalf("папка попытки: %q", paid.Dir)
	}
	if !uploaded.UploadedVideo || uploaded.PaidVideo || !uploaded.Unknown || len(uploaded.Totals) != 0 {
		t.Fatalf("загруженное видео без цены: %+v", uploaded)
	}
	if images.PaidVideo || images.PaidImages != 2 || len(images.Totals) != 1 || images.Totals[0].Amount != 10 {
		t.Fatalf("оплаченные опоры без своей опоры: %+v", images)
	}

	// Пока готовился комплект, автор убрал удерживающий монтаж. Это не даёт
	// разрешения удалить ещё одну оплаченную попытку.
	folders, err := acceptshot.CleanupFolders(project, "M04", accepted)
	if err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(batches, "M04-attempt-06")
	writeJSONFile(t, filepath.Join(held, "workflow.json"), map[string]any{"shot": "M04"})
	if err := os.Remove(filepath.Join(held, "montage.json")); err != nil {
		t.Fatal(err)
	}
	if now, err := production.AcceptCleanupFor(project, "M04", accepted); err != nil || len(now) != len(got)+1 {
		t.Fatalf("после снятия удержания: %v, %v", now, err)
	}
	removed, err := acceptshot.CleanWork(project, "M04", accepted, folders)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range got {
		if !slices.Contains(removed, any(attempt.Relative)) {
			t.Fatalf("очистка не удалила названную %s: %v", attempt.Relative, removed)
		}
	}
	for _, kept := range []string{"M04-attempt-06", "M05-attempt-01"} {
		if _, err := os.Stat(filepath.Join(batches, kept)); err != nil {
			t.Fatalf("очистка удалила %s: %v", kept, err)
		}
	}

	if _, err := production.AcceptCleanupFor(project, "../M04", accepted); err == nil {
		t.Fatal("неверный код плана принят")
	}
}

// TestCleanupRetainsUnfinishedNeighbours проверяет общий отбор окна и очистки:
// незавершённые отправки остаются вместе с байтами и номером, готовая временная проба удаляется.
func TestCleanupRetainsUnfinishedNeighbours(t *testing.T) {
	for _, status := range []string{"submitting", "submitted", "submission_unknown", "running", "polling", "downloading", "outputs_pending", "download_pending", "watermark_free_pending", "damaged"} {
		t.Run(status, func(t *testing.T) {
			project := t.TempDir()
			accepted := filepath.Join(project, "plan", "batches", "M07-attempt-01")
			neighbour := filepath.Join(project, "plan", "batches", "M07-attempt-02")
			writeJSONFile(t, filepath.Join(accepted, "workflow.json"), map[string]any{"shot": "M07", "stage": "accepted"})
			writeJSONFile(t, filepath.Join(neighbour, "workflow.json"), map[string]any{"shot": "M07", "stage": "request_choice", "request_dir": "request-01"})
			request := filepath.Join(neighbour, "request-01", "attempt.json")
			writeJSONFile(t, request, map[string]any{"status": status, "generation_id": "generation-neighbour"})
			if status == "damaged" {
				if err := os.WriteFile(request, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(request)
			if err != nil {
				t.Fatal(err)
			}
			folders, err := acceptshot.CleanupFolders(project, "M07", accepted)
			if err != nil || len(folders) != 0 {
				t.Fatalf("предложена очистка активного соседа: %v, %v", folders, err)
			}
			if _, err := acceptshot.CleanWork(project, "M07", accepted, nil); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(request)
			if err != nil || string(after) != string(before) {
				t.Fatalf("сведения отправки потеряны: %s %v", after, err)
			}
		})
	}
}

// TestCleanupKeepsCompletedExport использует готовый синтетический bundle и временную пробу
// с одним владельцем: имя плана не превращает экспорт в удаляемый рабочий пакет.
func TestCleanupKeepsCompletedExport(t *testing.T) {
	project := t.TempDir()
	accepted := filepath.Join(project, "plan", "batches", "M07-attempt-01")
	writeJSONFile(t, filepath.Join(accepted, "workflow.json"), map[string]any{"shot": "M07"})
	export := filepath.Join(project, "plan", "batches", "M07-export")
	writeJSONFile(t, filepath.Join(export, "bundle.json"), map[string]any{
		"project": map[string]any{"schema_version": 1, "name": "Синтетический проект"}, "fps": 30, "song": "song.wav", "song_end_s": 1,
		"references": map[string]any{}, "lyrics": []any{}, "shots": []any{map[string]any{"shot": "M07", "status": "video", "frames_30": 30, "accepted_clip": "M07.mp4"}},
	})
	for _, name := range []string{"shots.csv", "lyrics.csv", "timeline.edl", "timeline.fcpxml", "README.md"} {
		if err := os.WriteFile(filepath.Join(export, name), []byte("готовый экспорт"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	probe := filepath.Join(project, "plan", "batches", "M07-probe")
	writeJSONFile(t, filepath.Join(probe, "review.json"), map[string]any{"schema_version": 1, "fps": 30, "status": "review_pending", "video_sha256": strings.Repeat("a", 64), "total_frames": 30,
		"audio": map[string]any{"path": "source/song.wav"}, "shots": []any{map[string]any{"id": "M07", "kind": "video", "path": "M07.mp4", "sha256": "x", "frames": 30}}, "output": "review.mp4"})
	if err := os.WriteFile(filepath.Join(probe, "review.mp4"), []byte("синтетическое видео"), 0600); err != nil {
		t.Fatal(err)
	}
	folders, err := acceptshot.CleanupFolders(project, "M07", accepted)
	if err != nil || !slices.Equal(folders, []string{"plan/batches/M07-probe"}) {
		t.Fatalf("отбор: %v %v", folders, err)
	}
	if _, err := acceptshot.CleanWork(project, "M07", accepted, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(export, "bundle.json")); err != nil {
		t.Fatalf("экспорт удалён: %v", err)
	}
	if _, err := os.Stat(probe); !os.IsNotExist(err) {
		t.Fatalf("временная проба осталась: %v", err)
	}
}

// TestCleanupNeighbourCanResume проходит продолжение получения на локальном подставном
// сервисе после очистки другого пакета: номер и запрос сохранились, новой отправки нет.
func TestCleanupNeighbourCanResume(t *testing.T) {
	e := newEnv(t, "test-video")
	info, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(info)
	// Подставляем состояние до скачивания, сохраняя выданный локальным сервисом номер.
	for _, path := range e.view().Request.Downloads {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	state := attempt(t, e.pkg)
	state["status"] = "submitted"
	state["downloads"] = []any{}
	writeJSONFile(t, filepath.Join(e.pkg, "request", "attempt.json"), state)
	paid := e.paid()
	accepted := filepath.Join(e.project, "plan", "batches", "M03-attempt-02")
	writeJSONFile(t, filepath.Join(accepted, "workflow.json"), map[string]any{"shot": "M03", "stage": "accepted"})
	if _, err := acceptshot.CleanWork(e.project, "M03", accepted, nil); err != nil {
		t.Fatal(err)
	}
	resumed, err := e.prod.Resume(e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	finished := e.wait(resumed)
	if finished.Error != nil {
		t.Fatalf("продолжение: %s\n%s", *finished.Error, finished.Log)
	}
	if got := attempt(t, e.pkg)["status"]; got != "downloaded" {
		t.Fatalf("получение не продолжилось: %v", got)
	}
	if e.paid() != paid {
		t.Fatal("продолжение выполнило новую отправку")
	}
}

// TestCleanupAfterDownload задерживает получение у сервиса до открытия приёмки соседнего видео.
func TestCleanupAfterDownload(t *testing.T) {
	ffmpeg, _ := realMedia(t)
	e := newEnv(t, "test-video")
	file := filepath.Join(t.TempDir(), "camera.mp4")
	for path, color := range map[string]string{file: "blue", filepath.Join(e.service.Dir, "video.mp4"): "red"} {
		cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "color="+color+":s=1920x1080:r=30:d=4", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	waiting, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	e.prod = production.New(production.Options{Jobs: e.jobs, PricingFile: e.pricing, Run: func(ctx context.Context, root, name string, args []string) (tools.Result, error) {
		if name == "media_request" && args[0] == "watch" && args[2] == filepath.Join(e.pkg, "request") && len(e.service.Calls("fetch")) == 1 {
			close(waiting)
			select {
			case <-release:
			case <-ctx.Done():
				return tools.Result{}, ctx.Err()
			}
		}
		return tools.RunContext(ctx, root, name, args)
	}})
	flow := app.NewProductionFlow(productionworkflow.New(productionworkflow.Options{IsScenarioApproved: func(string) bool { return true }, IsPackageBusy: e.prod.IsBusy}))
	bridge := app.NewProductionService(e.prod, nil, nil, flow)
	b, err := bridge.AttachOwnVideo(t.Context(), e.project, "M03", production.ManualResult{File: file, Source: "Камера"}, production.OwnVideoGeneration{})
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(b.Job); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	configure(t, e.service, `{"fetch_errors":[1]}`)
	first, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	if e.wait(first).Status != jobs.StatusFailed || *e.view().Request.AttemptStatus != "download_pending" {
		t.Fatal("нет обрыва")
	}
	a, err := bridge.Resume(t.Context(), e.project, e.pkg)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("нет ожидания")
	}
	if !e.prod.IsBusy(e.project, e.pkg) || e.prod.IsBusy(e.project, b.PackageDir) {
		t.Fatal("неверная занятость")
	}
	v, err := production.ReadPackage(e.project, b.PackageDir)
	if err != nil || v.Pending() == nil {
		t.Fatal("нет вопроса приёмки")
	}
	if err = bridge.Decide(e.project, b.PackageDir, "accept", "", v.DecisionToken, ""); err != nil {
		t.Fatal(err)
	}
	shown, err := bridge.AcceptCleanup(e.project, "M03", b.PackageDir)
	if err != nil || len(shown) != 0 {
		t.Fatalf("предупреждение %v %v", shown, err)
	}
	close(release)
	if done := e.wait(a); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	if e.paid() != 1 {
		t.Fatal("повторная отправка")
	}
	paid := e.view().Request.Downloads[0]
	if _, err = os.Stat(paid); err != nil {
		t.Fatal(err)
	}
	now, err := bridge.AcceptCleanup(e.project, "M03", b.PackageDir)
	if err != nil || len(now) != 1 || now[0].Dir != e.pkg || !now[0].PaidVideo {
		t.Fatalf("перечень %v %v", now, err)
	}
	options := production.AcceptOptions{Mode: "full", ExpectedResultToken: v.ResultToken, ExpectedCleanup: shown}
	if _, err := bridge.Accept(e.project, "M03", b.PackageDir, options); err == nil {
		t.Fatal("приёмка без предупреждения")
	}
	if _, err := os.Stat(paid); err != nil {
		t.Fatal(err)
	}
	options.ExpectedCleanup = now
	job, err := bridge.Accept(e.project, "M03", b.PackageDir, options)
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(job); done.Status != jobs.StatusDone {
		t.Fatal(done.Log)
	}
	if _, err := os.Stat(paid); !os.IsNotExist(err) {
		t.Fatalf("после подтверждения оригинал не удалён: %v", err)
	}
}

// Завершённый заказ остаётся при переходе плана на сборку из опор.
func TestStaticCleanupRequiresShownAttempts(t *testing.T) {
	realMedia(t)
	e := newEnv(t, "test-video")
	job, err := e.submit(e.quote(), "")
	if err != nil {
		t.Fatal(err)
	}
	if j := e.wait(job); j.Status != jobs.StatusDone {
		t.Fatal(j.Log)
	}
	paid := e.view().Request.Downloads[0]
	if _, err = os.Stat(paid); err != nil {
		t.Fatal(err)
	}
	read := func(p string) map[string]any {
		var m map[string]any
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	file := filepath.Join(e.project, "plan/scenes.json")
	v := read(file)
	for _, x := range v["scenes"].([]any) {
		m := x.(map[string]any)
		if m["id"] == "M03" {
			m["static_shot"] = true
		}
	}
	writeJSONFile(t, file, v)
	dir := filepath.Join(e.project, "plan/batches/M03-attempt-02")
	if err = os.MkdirAll(filepath.Join(dir, "frames"), 0755); err != nil {
		t.Fatal(err)
	}
	m := read(filepath.Join("../../testdata/golden/checks-base/project/plan/batches/M03-attempt-01/workflow.json"))
	data := mediatest.BuiltinPNG
	if err = os.WriteFile(filepath.Join(dir, "frames/K01.png"), data, 0644); err != nil {
		t.Fatal(err)
	}
	m["scene_sha256"] = nil
	m["keyframes"] = []any{map[string]any{"id": "K01", "role": "first", "time_seconds": 0, "path": "frames/K01.png", "sha256": fmt.Sprintf("%x", sha256.Sum256(data)), "approved": true}}
	writeJSONFile(t, filepath.Join(dir, "workflow.json"), m)
	if _, err = staticshot.Build(t.Context(), e.project, dir, nil); err != nil {
		t.Fatal(err)
	}
	list, err := production.AcceptCleanupFor(e.project, "M03", dir)
	if err != nil || len(list) != 1 || !list[0].PaidVideo {
		t.Fatal("не достигнута платная попытка", list, err)
	}
	// Перечень мог быть пустым до получения видео или измениться после показа.
	for _, expected := range [][]production.CleanupAttempt{nil, {{Dir: paid, PaidImages: 1}}} {
		if _, err := e.prod.AcceptStatic(e.project, "M03", dir, false, expected); err == nil {
			t.Fatal("приёмка без подтверждения текущего списка")
		}
		if _, err := os.Stat(paid); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(e.project, "assets/shots/M03/manifest.json")); !os.IsNotExist(err) {
			t.Fatal("изменён комплект", err)
		}
	}
	job, err = e.prod.AcceptStatic(e.project, "M03", dir, false, list)
	if err != nil {
		t.Fatal(err)
	}
	if j := e.wait(job); j.Status != jobs.StatusDone {
		t.Fatal(j.Log)
	}
	if _, err = os.Stat(paid); !os.IsNotExist(err) {
		t.Error("после подтверждения попытка осталась", err)
	}
}
