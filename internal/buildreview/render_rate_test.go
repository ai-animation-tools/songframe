package buildreview

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/mediacmd"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// TestReviewProjectRateStub проходит render с подставными программами: выходная частота
// берётся из фактических аргументов запуска. Кодирование и длительность настоящего AAC тест не доказывает.
func TestReviewProjectRateStub(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("подставные исполнители используют /bin/sh")
	}
	for _, fps := range []int64{24, 25, 30} {
		t.Run(strconv.FormatInt(fps, 10), func(t *testing.T) {
			root := t.TempDir()
			write := func(name, text string, mode os.FileMode) string {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), mode); err != nil {
					t.Fatal(err)
				}
				return path
			}
			encode := write("encode", `#!/bin/sh
previous=
for arg do
  case "$previous" in
    -r) rate="$arg" ;;
    -filter_complex) frames="${arg##*trim=end_frame=}"; frames="${frames%%\[*}" ;;
  esac
  previous="$arg"
  target="$arg"
done
printf '{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"%s/1","nb_frames":"%s"},{"codec_type":"audio","duration":"1"}]}' "$rate" "$frames" > "$target"
`, 0o700)
			probe := write("probe", "#!/bin/sh\nfor target do :; done\ncat \"$target\"\n", 0o700)
			saved := mediacmd.Programs
			mediacmd.Programs = func() (string, string) { return encode, probe }
			t.Cleanup(func() { mediacmd.Programs = saved })
			registry := write("plan/scenes.json", "{}", 0o600)
			registryDigest, err := sceneregistry.AnimaticDigestFile(registry)
			if err != nil {
				t.Fatal(err)
			}
			input := func(name string) *toolrt.Dict {
				path := write(name, "синтетический источник", 0o600)
				digest, err := sha(path)
				if err != nil {
					t.Fatal(err)
				}
				return toolcli.Record("path", path, "sha256", digest)
			}
			shot, music := input("source.stub"), input("music.stub")
			shot.Set("kind", "accepted")
			shot.Set("filter", "null")
			shot.Set("frames", toolrt.NewInt(fps))
			music.Set("start_frame", toolrt.NewInt(0))
			music.Set("filter", "anull")
			plan := toolcli.Record("fps", toolrt.NewInt(fps), "total_frames", toolrt.NewInt(fps),
				"shots", []any{shot}, "audio", music, "transitions", toolrt.NewDict(), "scene_registry_sha256", registryDigest)
			temporary := t.TempDir()
			if err := render(context.Background(), plan, root, temporary); err != nil {
				t.Fatal(err)
			}
			// Проверка результата по-прежнему отклоняет неверную сетку, число кадров и звук.
			for _, tc := range []struct {
				rate, frames      int64
				duration, message string
			}{
				{fps, fps, "1.002", ""}, {fps, fps, "0.998", ""},
				{fps, fps, "1.004", textBadSong}, {fps, fps, "0.996", textBadSong},
				{fps + 1, fps, "1", textBadFormat}, {fps, fps - 1, "1", textBadFormat},
			} {
				path := write("bad.stub", fmt.Sprintf(`{"streams":[{"codec_type":"video","width":1920,"height":1080,"r_frame_rate":"%d/1","nb_frames":"%d"},{"codec_type":"audio","duration":"%s"}]}`, tc.rate, tc.frames, tc.duration), 0o600)
				err := checkResult(context.Background(), path, big.NewInt(fps), fps)
				if tc.message == "" && err != nil || tc.message != "" && (err == nil || !strings.Contains(err.Error(), tc.message)) {
					t.Fatalf("проверка %+v: %v", tc, err)
				}
			}
		})
	}
}
