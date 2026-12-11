package buildreview

import (
	"context"
	"fmt"
	"math/big"
	"os/exec"
	"strings"
	"testing"
	"time"

	"songframe/internal/mediacmd"
	"songframe/internal/toolrt"
)

// TestShortSpeedFrameGrid проверяет настоящее исполнение общего графа на маленьких
// синтетических кадрах: короткая часть не исчезает, округление длины совпадает с расчётом.
func TestShortSpeedFrameGrid(t *testing.T) {
	if _, err := exec.LookPath(mediacmd.FFmpeg()); err != nil {
		t.Skip("нет FFmpeg")
	}
	for _, rate := range []string{"24", "25", "30"} {
		for _, tc := range []struct {
			speed        string
			first, total int64
		}{
			{"1.2", 1, 61}, {"2", 1, 61}, {"1.9999", 1, 61},
			{"2", 3, 63}, {"2.0001", 3, 63}, {"1.9999", 3, 63},
		} {
			t.Run(rate+"/"+tc.speed+fmt.Sprint("/", tc.first), func(t *testing.T) {
				value, err := toolrt.LoadsJSON(fmt.Sprintf(`[{"end_frame_exclusive":%d,"speed":"%s"},{"end_frame_exclusive":%d,"speed":"1"}]`, tc.first, tc.speed, tc.total))
				if err != nil {
					t.Fatal(err)
				}
				parts, err := speedParts(value, big.NewInt(0), big.NewInt(tc.total))
				if err != nil {
					t.Fatal(err)
				}
				want := addInt(parts[0].motion, parts[1].motion).Int64()
				for _, segmented := range []bool{false, true} {
					graph := strings.Join(speedFilters(parts[0].start, parts[0].end, parts[0].text, parts[0].motion, rate), ",")
					expected := parts[0].motion.Int64()
					if segmented {
						graph, expected = partsGraph(parts, rate), want
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					result, err := mediacmd.Run(ctx, mediacmd.FFmpeg(), "-v", "error", "-nostdin", "-f", "lavfi", "-i",
						"color=black:s=32x32:r="+rate+",geq=lum='16+N':cb=128:cr=128", "-filter_complex_threads", "1",
						"-filter_complex", graph+"[out]", "-map", "[out]", "-fps_mode", "passthrough", "-pix_fmt", "yuv420p", "-threads", "1", "-f", "rawvideo", "-")
					cancel()
					if err != nil || result.Code != 0 {
						t.Fatalf("части=%t: %v %s", segmented, err, result.Stderr)
					}
					const size = 32 * 32 * 3 / 2
					if got := len(result.Stdout) / size; int64(got) != expected {
						t.Fatalf("части=%t: %d кадров вместо %d", segmented, got, expected)
					}
					if tc.first == 1 && result.Stdout[0] != 16 {
						t.Fatalf("первый кадр потерян: %d", result.Stdout[0])
					}
					if segmented && result.Stdout[int(parts[0].motion.Int64())*size] != byte(16+tc.first) {
						t.Fatal("стык потерял первый кадр второй части")
					}
				}
			})
		}
		// Часть короче половины кадра остаётся ошибкой: автоматического удлинения нет.
		value, _ := toolrt.LoadsJSON(`[{"end_frame_exclusive":1,"speed":"2.0001"},{"end_frame_exclusive":61,"speed":"1"}]`)
		if _, err := speedParts(value, big.NewInt(0), big.NewInt(61)); err == nil {
			t.Fatal("принята часть короче половины кадра")
		}
	}
}
