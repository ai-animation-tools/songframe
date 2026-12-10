package production_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/acceptshot"
	"songframe/internal/production"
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

	removed, err := acceptshot.CleanWork(project, "M04", accepted)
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
			if _, err := acceptshot.CleanWork(project, "M07", accepted); err != nil {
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
	if _, err := acceptshot.CleanWork(project, "M07", accepted); err != nil {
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
	if _, err := acceptshot.CleanWork(e.project, "M03", accepted); err != nil {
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
