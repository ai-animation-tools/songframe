package production_test

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/jobs"
	"songframe/internal/mediaproviders"
	"songframe/internal/production"
	"songframe/internal/requestsnapshot"
	"songframe/internal/shotworkflow"
	"songframe/internal/tools"
)

// TestCheckOwnVideoReferencesAndEditSource — роли кадров считаются по подпоследовательности без
// референсов, а исходное видео правки — обычный MP4 по абсолютному пути.
func TestCheckOwnVideoReferencesAndEditSource(t *testing.T) {
	files := t.TempDir()
	frame := filepath.Join(files, "K01.png")
	mp4 := filepath.Join(files, "edit.mp4")
	mov := filepath.Join(files, "edit.mov")
	text := filepath.Join(files, "notes.txt")
	pixels, err := os.Create(frame)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(pixels, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	pixels.Close()
	for path, data := range map[string]string{
		mp4:  "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00",
		mov:  "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00",
		text: "не видео",
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	input := func(role string) production.OwnVideoInput { return production.OwnVideoInput{File: frame, Role: role} }
	accepted := map[string]production.OwnVideoGeneration{
		"референс в середине":              {Inputs: []production.OwnVideoInput{input("first"), input("reference"), input("last")}},
		"первый кадр после референса":      {Inputs: []production.OwnVideoInput{input("reference"), input("first"), input("last")}},
		"последний кадр перед референсами": {Inputs: []production.OwnVideoInput{input("first"), input("last"), input("reference")}},
		"только референсы":                 {Inputs: []production.OwnVideoInput{input("reference"), input("reference")}},
		"видео без изображений":            {EditSource: mp4},
		"видео и референс":                 {EditSource: mp4, Inputs: []production.OwnVideoInput{input("reference")}},
	}
	for name, generation := range accepted {
		if err := production.CheckOwnVideoGeneration(generation); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	refused := map[string]production.OwnVideoGeneration{
		"первый кадр вторым кадром":   {Inputs: []production.OwnVideoInput{input("middle"), input("reference"), input("first")}},
		"последний кадр не последним": {Inputs: []production.OwnVideoInput{input("last"), input("reference"), input("middle")}},
		"видео не MP4":                {EditSource: mov},
		"видео не видео":              {EditSource: text},
		"видео относительным путём":   {EditSource: "edit.mp4"},
		"видео не существует":         {EditSource: filepath.Join(files, "нет.mp4")},
	}
	for name, generation := range refused {
		if err := production.CheckOwnVideoGeneration(generation); err == nil {
			t.Errorf("%s: принято", name)
		}
	}
}

// TestOwnVideoEditSourceCycle — своё видео с исходным видео правки и референсом: пакет попытки
// (видео первым входом в слоте video), манифест комплекта с подписями ролей и вид комплекта с EditSource;
// референс остаётся среди Images со своей ролью.
func TestOwnVideoEditSourceCycle(t *testing.T) {
	ffmpeg, _ := realMedia(t)
	e := newEnv(t, "test-video")
	files := t.TempDir()
	original := filepath.Join(files, "site.mp4")
	source := filepath.Join(files, "source.mp4")
	frame := filepath.Join(files, "K01.png")
	for _, args := range [][]string{
		{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=30:duration=5", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", original},
		{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=2", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", source},
		{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360", "-frames:v", "1", frame},
	} {
		if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("файлы пробы: %v %s", err, output)
		}
	}
	dir := filepath.Join(e.project, "plan", "batches", "M04-attempt-01")
	e.tool("shot_workflow", "init", "M04", "--dir", dir, "--mode", "shot")
	if _, err := requestsnapshot.PrepareManual(filepath.Join(dir, "request-01"), requestsnapshot.ManualSpec{
		Shot: "M04", Provider: mediaproviders.ManualID(), OwnVideo: true, Prompt: "Правка.",
		Inputs: []requestsnapshot.ManualInput{{Path: source, Slot: "video", Role: "edit_source"}, {Path: frame, Slot: "image", Role: "reference"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := requestsnapshot.PrepareManual(filepath.Join(dir, "request-02"), requestsnapshot.ManualSpec{
		Shot: "M04", Provider: mediaproviders.ManualID(), OwnVideo: true,
		Inputs: []requestsnapshot.ManualInput{{Path: source, Slot: "audio", Role: "x"}},
	}); err == nil {
		t.Fatal("слот audio у своего видео принят")
	}
	if err := shotworkflow.StartOwnVideo(dir, "request-01"); err != nil {
		t.Fatal(err)
	}
	info, err := e.prod.AttachManual(e.project, dir, production.ManualResult{File: original, Source: "Сайт сервиса"})
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(info); finished.Status != jobs.StatusDone {
		t.Fatalf("загрузка: %s", finished.Log)
	}
	view, err := production.ReadPackage(e.project, dir)
	if err != nil || view == nil || view.ResultToken == "" {
		t.Fatalf("попытка: %+v %v", view, err)
	}
	start, end := 0.0, 4.0
	accepted, err := e.prod.Accept(e.project, "M04", dir, production.AcceptOptions{Mode: "cut", ExpectedResultToken: view.ResultToken, CutStart: &start, CutEnd: &end})
	if err != nil {
		t.Fatal(err)
	}
	if finished := e.wait(accepted); finished.Status != jobs.StatusDone {
		t.Fatalf("приёмка: %s", finished.Log)
	}
	raw, err := os.ReadFile(filepath.Join(e.project, "assets", "shots", "M04", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Generation struct {
			Inputs []struct{ Path, Slot, Role string } `json:"inputs"`
		} `json:"generation"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	inputs := manifest.Generation.Inputs
	if len(inputs) != 2 || inputs[0].Path != "generation-input-1.mp4" || inputs[0].Slot != "video" || inputs[0].Role != "Исходное видео правки" ||
		inputs[1].Path != "generation-input-2.png" || inputs[1].Slot != "image" || inputs[1].Role != "Референс" {
		t.Fatalf("входы в манифесте: %s", raw)
	}
	result, err := tools.Run(e.project, "lint_registry", []string{})
	if err != nil {
		t.Fatal(err)
	}
	if report := result.Stdout + result.Stderr; strings.Contains(report, "M04") {
		t.Fatalf("проверка проекта нашла ошибки:\n%s", report)
	}
	kit, err := production.AcceptedKitFor(e.project, "M04")
	if err != nil || kit == nil || kit.EditSource == nil || filepath.Base(kit.EditSource.Path) != "generation-input-1.mp4" ||
		kit.EditSource.Role == nil || *kit.EditSource.Role != "Исходное видео правки" {
		t.Fatalf("исходное видео правки в виде комплекта: %+v %v", kit, err)
	}
	if len(kit.Images) != 1 || kit.Images[0].Role == nil || *kit.Images[0].Role != "Референс" {
		t.Fatalf("референс в виде комплекта: %+v", kit.Images)
	}
}
