package buildreview

import (
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"songframe/internal/mediacmd"
	"songframe/internal/sceneregistry"
	"songframe/internal/toolcli"
	"songframe/internal/toolrt"
)

// TestReviewProjectRateMedia выполняет ровно три коротких H.264/AAC-экспорта на синтетических
// PNG/WAV. Проверка render читает настоящий ffprobe: частоту, число кадров и длительность AAC.
func TestReviewProjectRateMedia(t *testing.T) {
	for _, program := range []string{mediacmd.FFmpeg(), mediacmd.FFprobe()} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip("нет программы обработки медиа")
		}
	}
	for _, fps := range []int64{24, 25, 30} {
		t.Run(strconv.FormatInt(fps, 10), func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "plan"), 0o700); err != nil {
				t.Fatal(err)
			}
			registry := filepath.Join(root, "plan/scenes.json")
			if err := os.WriteFile(registry, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			registryDigest, err := sceneregistry.AnimaticDigestFile(registry)
			if err != nil {
				t.Fatal(err)
			}
			picture := filepath.Join(root, "card.png")
			file, err := os.Create(picture)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, image.NewRGBA(image.Rect(0, 0, 32, 32)))
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("PNG: %v %v", err, closeErr)
			}
			// Две секунды тишины PCM stereo 44,1 кГц создаются без входного кодирования.
			pcm := make([]byte, 44+2*44100*4)
			copy(pcm, "RIFF")
			binary.LittleEndian.PutUint32(pcm[4:], uint32(len(pcm)-8))
			copy(pcm[8:], "WAVEfmt ")
			binary.LittleEndian.PutUint32(pcm[16:], 16)
			binary.LittleEndian.PutUint16(pcm[20:], 1)
			binary.LittleEndian.PutUint16(pcm[22:], 2)
			binary.LittleEndian.PutUint32(pcm[24:], 44100)
			binary.LittleEndian.PutUint32(pcm[28:], 44100*4)
			binary.LittleEndian.PutUint16(pcm[32:], 4)
			binary.LittleEndian.PutUint16(pcm[34:], 16)
			copy(pcm[36:], "data")
			binary.LittleEndian.PutUint32(pcm[40:], uint32(len(pcm)-44))
			musicPath := filepath.Join(root, "silence.wav")
			if err := os.WriteFile(musicPath, pcm, 0o600); err != nil {
				t.Fatal(err)
			}
			input := func(path string) *toolrt.Dict {
				t.Helper()
				digest, err := sha(path)
				if err != nil {
					t.Fatal(err)
				}
				return toolcli.Record("path", path, "sha256", digest)
			}
			total := big.NewInt(fps + 1)
			rate := strconv.FormatInt(fps, 10)
			shot, music := input(picture), input(musicPath)
			shot.Set("kind", "card")
			shot.Set("frames", newInt(total))
			shot.Set("filter", "trim=end_frame="+total.String()+",scale=1920:1080,settb=1/"+rate+",setpts=N,setsar=1")
			music.Set("start_frame", toolrt.NewInt(0))
			music.Set("filter", "atrim=end_sample="+samples(total, fps).String()+",asetpts=PTS-STARTPTS")
			plan := toolcli.Record("fps", toolrt.NewInt(fps), "total_frames", newInt(total), "shots", []any{shot},
				"audio", music, "transitions", toolrt.NewDict(), "scene_registry_sha256", registryDigest)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			temporary := t.TempDir()
			if err := render(ctx, plan, root, temporary); err != nil {
				meta, probeErr := probe(ctx, filepath.Join(temporary, "review.mp4"))
				t.Fatalf("%v; фактическое медиа: %s; probe: %v", err, toolrt.Repr(meta), probeErr)
			}
		})
	}
}
