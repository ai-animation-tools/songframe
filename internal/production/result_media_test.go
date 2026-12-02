package production

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestKitMediaFor: оригинал принятого комплекта читается ffprobe — длина и частота как у файла;
// без комплекта, без оригинала и с ID не плана ответ пустой без ошибки, путь из ID не выходит.
func TestKitMediaFor(t *testing.T) {
	project := t.TempDir()
	ctx := context.Background()
	for _, shot := range []string{"M01", "../M01", "M01/..", ""} {
		media, err := KitMediaFor(ctx, project, shot)
		if media != nil || err != nil {
			t.Fatalf("%q: %v, %v — ожидался пустой ответ", shot, media, err)
		}
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg не найден в PATH")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe не найден в PATH")
	}
	kit := filepath.Join(project, "assets", "shots", "M02")
	if err := os.MkdirAll(kit, 0o755); err != nil {
		t.Fatal(err)
	}
	// 30 кадров при 24 к/с — 1,25 с: окно приёмки переводит длину в кадры проекта само.
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=c=gray:s=64x36:r=24", "-frames:v", "30",
		"-pix_fmt", "yuv420p", filepath.Join(kit, "original.mp4"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	media, err := KitMediaFor(ctx, project, "M02")
	if err != nil || media == nil {
		t.Fatalf("оригинал комплекта не прочитан: %v, %v", media, err)
	}
	if media.Seconds != 1.25 || media.Width != 64 || media.Height != 36 || media.FrameRate != "24/1" {
		t.Fatalf("параметры оригинала: %+v", *media)
	}
}
