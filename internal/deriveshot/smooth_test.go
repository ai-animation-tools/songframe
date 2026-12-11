package deriveshot

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/applymontage"
	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// recipeOf — рецепт из текста JSON, как его читает сборка.
func recipeOf(t *testing.T, text string) any {
	t.Helper()
	value, err := toolrt.LoadsJSON(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// Без smooth цепочка fit прежняя и подсчёт не запускается; со smooth неповторяющиеся кадры встают
// равномерно до последнего кадра плана и дорисовываются. Выбранные края сохраняются
// даже на участке из одного неповторяющегося кадра.
func TestRecipePlanSmooth(t *testing.T) {
	fps := toolrt.NewInt(30)
	never := func(string) (int64, error) { t.Fatal("подсчёт без smooth"); return 0, nil }
	plain, err := recipePlan(recipeOf(t, `{"mode":"fit","start_frame":40,"end_frame_exclusive":70}`), toolrt.NewInt(120), toolrt.NewInt(174), fps, never)
	if err != nil {
		t.Fatal(err)
	}
	legacy := "fps=30,trim=start_frame=40:end_frame=70,setpts=PTS-STARTPTS,setpts=PTS*120/30,fps=30:round=near," +
		"scale=1920:1080:force_original_aspect_ratio=decrease,pad=1920:1080:(ow-iw)/2:(oh-ih)/2,setsar=1"
	if plain.filter != legacy || plain.unique != 0 {
		t.Fatalf("без smooth: %q %d", plain.filter, plain.unique)
	}
	var prefix string
	smooth, err := recipePlan(recipeOf(t, `{"mode":"fit","start_frame":40,"end_frame_exclusive":70,"smooth":true}`), toolrt.NewInt(120), toolrt.NewInt(174), fps,
		func(given string) (int64, error) { prefix = given; return 21, nil })
	if err != nil {
		t.Fatal(err)
	}
	if prefix != "fps=30,trim=start_frame=40:end_frame=70,setpts=PTS-STARTPTS" || smooth.unique != 21 ||
		!strings.Contains(smooth.filter, decimate+",tpad=start_mode=clone:start=1:stop_mode=clone:stop=2,") || !strings.Contains(smooth.filter, "setpts=(N-1)*119,minterpolate=fps=30:") {
		t.Fatalf("smooth: %q %q %d", prefix, smooth.filter, smooth.unique)
	}
	single, err := recipePlan(recipeOf(t, `{"mode":"fit","start_frame":40,"end_frame_exclusive":70,"smooth":true}`), toolrt.NewInt(120), toolrt.NewInt(174), fps,
		func(string) (int64, error) { return 1, nil })
	if err != nil || !strings.Contains(single.filter, "[fitlast]trim=start_frame=29,") || strings.Contains(single.filter, "minterpolate=") {
		t.Fatalf("один кадр: %v %q", err, single.filter)
	}
	for _, text := range []string{
		`{"mode":"trim","start_frame":0,"smooth":true}`,
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10,"smooth":false}`,
		`{"mode":"fit","start_frame":0,"end_frame_exclusive":10,"smooth":1}`,
	} {
		if _, err := recipePlan(recipeOf(t, text), toolrt.NewInt(120), toolrt.NewInt(174), fps, never); err == nil || !strings.Contains(err.Error(), textRecipeSmooth) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// Настоящий прогон: ролик 20 кадров/с на сетке 30 повторяет каждый третий кадр. Подсчёт находит только
// неповторяющиеся кадры, а сборка «плавно» даёт ровно длину плана в 1920×1080 на сетке проекта.
func TestSmoothRender(t *testing.T) {
	if _, err := exec.LookPath(mediacmd.FFmpeg()); err != nil {
		t.Skip("нет FFmpeg")
	}
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source.mp4")
	if _, err := applymontage.Media(ctx, mediacmd.FFmpeg(), "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=20:duration=2",
		"-vf", "fps=30", "-c:v", "libx264", "-qp", "0", "-pix_fmt", "yuv420p", source); err != nil {
		t.Fatal(err)
	}
	plan, err := recipePlan(recipeOf(t, `{"mode":"fit","start_frame":0,"end_frame_exclusive":30,"smooth":true}`), toolrt.NewInt(90), toolrt.NewInt(60), toolrt.NewInt(30),
		func(prefix string) (int64, error) { return uniqueFrames(ctx, source, prefix) })
	if err != nil {
		t.Fatal(err)
	}
	if plan.unique < 18 || plan.unique > 22 {
		t.Fatalf("неповторяющихся кадров в 30 кадрах ролика 20 кадров/с: %d", plan.unique)
	}
	if err := applymontage.RenderEdit(ctx, source, plan.filter, toolrt.NewInt(90), filepath.Join(t.TempDir(), "smooth.mp4"), 30); err != nil {
		t.Fatal(err)
	}
}
