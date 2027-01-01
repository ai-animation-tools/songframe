package production_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"songframe/internal/mediacmd"
	"songframe/internal/production"
	"songframe/internal/requestsnapshot"
)

// TestSheetStart проверяет результат через тот же запрос метаданных, что
// открывает диалог. Пакет может уже содержать другой лист, важен снимок запроса.
func TestSheetStart(t *testing.T) {
	ffmpeg, ffprobe := realMedia(t)
	project := t.TempDir()
	dir := filepath.Join(project, "plan", "batches", "M01-attempt-01")
	request := filepath.Join(dir, "request")
	writeJSONFile(t, filepath.Join(project, "plan", "project.json"), map[string]int{"fps": 30})
	writeJSONFile(t, filepath.Join(dir, "workflow.json"), map[string]any{"shot": "M01", "stage": "downloaded", "request_dir": "request", "sheet": map[string]string{"path": "other.png"}})
	writeJSONFile(t, filepath.Join(request, "attempt.json"), map[string]string{"status": "downloaded"})
	render := func(filter, name string) {
		t.Helper()
		if out, err := exec.Command(ffmpeg, "-y", "-v", "error", "-f", "lavfi", "-i", filter, filepath.Join(request, name)).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	render("color=white:s=160x90:r=1:d=1", "sheet.png")
	digest, err := requestsnapshot.FileSHA(filepath.Join(request, "sheet.png"))
	if err != nil {
		t.Fatal(err)
	}
	// Восьмой кадр на исходных 24 к/с переходит в десятый на сетке проекта.
	// У плавного перехода отличие от листа велико уже в середине, но
	// начинать нужно после завершения движения. Без уверенности оставляем ноль.
	const cut = "color=black:s=160x90:r=24:d=1,drawbox=w=iw:h=ih:color=white:t=fill:enable='lt(n,8)'"
	for _, test := range []struct {
		slot   string
		sheet  bool
		filter string
		want   int
	}{
		{"first_image", false, cut, 0},
		{"image_1", false, cut, 0},
		{"first_image", true, cut, 10},
		{"first_image", true, "color=white:s=160x90:r=24:d=1,fade=out:s=0:n=8", 10},
		{"first_image", true, "color=black:s=160x90:r=24:d=1", 0},
		{"first_image", true, "color=white:s=160x90:r=24:d=1,drawbox=w=iw:h=ih:color=0xeeeeee:t=fill:enable='gte(n,8)'", 0},
	} {
		render(test.filter, "original.mp4")
		frozen := map[string]any{"kind": "video", "provider": "test", "inputs": []any{map[string]string{"slot": test.slot, "path": "sheet.png"}}}
		if test.sheet {
			frozen["sheet"] = map[string]string{"path": "references/sheet.png", "sha256": digest}
		}
		writeJSONFile(t, filepath.Join(request, "request.json"), frozen)
		// ffprobe нужен всем. Даже попытка найти FFmpeg для опор или референсов лишняя.
		calls := 0
		mediacmd.Programs = func() (string, string) { calls++; return ffmpeg, ffprobe }
		media, err := production.ResultMediaFor(context.Background(), project, dir)
		if err != nil || media == nil || media.SheetStart != test.want || (!test.sheet && calls != 1) {
			t.Fatalf("%+v: %+v, обращений к программам %d, ошибка %v", test, media, calls, err)
		}
	}
}
