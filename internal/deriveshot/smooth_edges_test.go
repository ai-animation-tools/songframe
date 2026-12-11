package deriveshot

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// TestSmoothSelectedEdges проверяет содержание, а не только длину: на коротких синтетических
// участках оба выбранных края сохраняются, включая последний кадр, отброшенный mpdecimate.
func TestSmoothSelectedEdges(t *testing.T) {
	if _, err := exec.LookPath(mediacmd.FFmpeg()); err != nil {
		t.Skip("нет FFmpeg")
	}
	const size = 16 * 16 * 3 / 2
	for _, fps := range []int64{24, 25, 30} {
		for _, tc := range []struct{ input, output, step int64 }{
			{2, 120, 10}, {3, 120, 50}, {2, 1, 50}, {3, 2, 50},
			{5, 3, 30}, {2, 120, 1}, {3, 120, 0},
		} {
			t.Run(fmt.Sprintf("%d/%d-to-%d/step%d", fps, tc.input, tc.output, tc.step), func(t *testing.T) {
				// Несжатый Y4M создаётся напрямую; первый проход использует настоящий uniqueFrames.
				var source bytes.Buffer
				fmt.Fprintf(&source, "YUV4MPEG2 W128 H72 F%d:1 Ip A1:1 C420jpeg\n", fps)
				for i := int64(0); i <= tc.input; i++ {
					source.WriteString("FRAME\n")
					source.Write(bytes.Repeat([]byte{byte(16 + tc.step*i)}, 128*72))
					source.Write(bytes.Repeat([]byte{128}, 128*72/2))
				}
				path := filepath.Join(t.TempDir(), "source.y4m")
				if err := os.WriteFile(path, source.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
				raw := func(filter string) []byte {
					t.Helper()
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), "-v", "error", "-nostdin", "-i", path,
						"-vf", filter+",scale=16:16", "-filter_threads", "1", "-threads", "1", "-fps_mode", "passthrough", "-pix_fmt", "yuv420p", "-f", "rawvideo", "-")
					if err != nil || result.Code != 0 {
						t.Fatalf("фильтр: %v %s", err, result.Stderr)
					}
					return result.Stdout
				}
				recipe := recipeOf(t, fmt.Sprintf(`{"mode":"fit","smooth":true,"start_frame":1,"end_frame_exclusive":%d}`, tc.input+1))
				plan, err := recipePlan(recipe, toolrt.NewInt(tc.output), toolrt.NewInt(tc.input+1), toolrt.NewInt(fps),
					func(prefix string) (int64, error) {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						defer cancel()
						return uniqueFrames(ctx, path, prefix)
					})
				if err != nil {
					t.Fatal(err)
				}
				// Выбор кадров проверяется до масштаба 1920×1080, чтобы сравнить исходные пиксели краёв.
				if tc.step <= 1 && plan.unique != 1 {
					t.Fatalf("отбор повторов: %d вместо 1", plan.unique)
				}
				filter, _, ok := strings.Cut(plan.filter, ",scale=1920:")
				if !ok {
					t.Fatal("нет масштаба результата")
				}
				data := raw(filter)
				if len(data) != int(tc.output)*size {
					t.Fatalf("%d кадров вместо %d", len(data)/size, tc.output)
				}
				first := raw("trim=start_frame=1:end_frame=2,setpts=PTS-STARTPTS")
				last := raw(fmt.Sprintf("trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS", tc.input, tc.input+1))
				if !bytes.Equal(data[:size], first) {
					t.Fatal("потерян первый выбранный кадр")
				}
				if tc.output > 1 && !bytes.Equal(data[len(data)-size:], last) {
					t.Fatal("потерян последний выбранный кадр")
				}
				// Плавная смена яркости не включает защиту minterpolate от смены сцены.
				if tc.input == 2 && tc.output == 120 && tc.step == 10 {
					middle := data[60*size : 61*size]
					if bytes.Equal(middle, first) || bytes.Equal(middle, last) {
						t.Fatal("промежуток не интерполирован")
					}
				}
			})
		}
	}
}
