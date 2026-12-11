package buildanimatic

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"songframe/internal/sceneregistry"
	"songframe/internal/toolrt"
)

// TestScenarioFrameBoundaryBuild проходит настоящую сборку с подставными медиа и читает
// записанный FFmetadata. Конец песни расходится с видео на 0,6 кадра в обе стороны.
func TestScenarioFrameBoundaryBuild(t *testing.T) {
	for _, tc := range []struct {
		fps   int
		songs []string
	}{
		{24, []string{"0.975", "1.025"}}, {25, []string{"0.936", "0.984"}}, {30, []string{"0.780", "0.820"}},
	} {
		for _, song := range tc.songs {
			t.Run(fmt.Sprintf("%d/%s", tc.fps, song), func(t *testing.T) {
				root := materialProject(t)
				// Синтетический проект сохраняет прежний формат; меняются лишь частота и конец песни.
				for _, rel := range []string{"plan/project.json", "plan/scenes.json", "assets/shots/M01/manifest.json"} {
					path := filepath.Join(root, rel)
					text := strings.ReplaceAll(string(readFile(t, path)), `"fps":30`, fmt.Sprintf(`"fps":%d`, tc.fps))
					text = strings.ReplaceAll(text, `"end_seconds":"0.8"`, `"end_seconds":"`+song+`"`)
					writeFile(t, path, text)
				}
				registry, err := sceneregistry.AnimaticDigestFile(filepath.Join(root, "plan/scenes.json"))
				if err != nil {
					t.Fatal(err)
				}
				receipt := filepath.Join(root, "plan/animatic/cards/manifest.json")
				var card map[string]any
				if err = json.Unmarshal(readFile(t, receipt), &card); err != nil {
					t.Fatal(err)
				}
				card["registry_sha256"] = registry
				materialJSON(t, receipt, card)
				materialRuntime(t, nil)
				audioDuration = func(context.Context, string) (toolrt.Decimal, error) { return toolrt.NewDecimal(song) }
				mock := run
				chaptersRead := false
				run = func(ctx context.Context, program string, args ...string) ([]byte, error) {
					if strings.Contains(strings.Join(args, " "), "-f concat") {
						var metadata string
						for i, arg := range args {
							if arg == "-i" && strings.HasSuffix(args[i+1], "chapters.ffmeta") {
								metadata = string(readFile(t, args[i+1]))
							}
						}
						chaptersRead = true
						sections := strings.Split(metadata, "[CHAPTER]\n")
						if len(sections) != 3 {
							t.Fatalf("главы: %s", metadata)
						}
						for i, section := range sections[1:] {
							fields := map[string]string{}
							for _, line := range strings.Split(section, "\n") {
								if k, v, ok := strings.Cut(line, "="); ok {
									fields[k] = v
								}
							}
							if fields["TIMEBASE"] != "1/"+strconv.Itoa(tc.fps) || fields["START"] != strconv.Itoa(i*12) || fields["END"] != strconv.Itoa((i+1)*12) {
								t.Fatalf("глава: %v", fields)
							}
						}
					}
					data, err := mock(ctx, program, args...)
					if err != nil || !strings.Contains(strings.Join(args, " "), "-show_streams") {
						return data, err
					}
					var info map[string]any
					if err = json.Unmarshal(data, &info); err != nil {
						return nil, err
					}
					for _, raw := range info["streams"].([]any) {
						stream := raw.(map[string]any)
						if stream["codec_type"] == "video" {
							stream["r_frame_rate"] = fmt.Sprintf("%d/1", tc.fps)
							n, _ := strconv.Atoi(stream["nb_frames"].(string))
							stream["duration"] = float64(n) / float64(tc.fps)
						} else {
							stream["duration"] = song
						}
					}
					return json.Marshal(info)
				}
				if _, err := Build(context.Background(), root, false, func(string) error { return nil }); err != nil {
					t.Fatal(err)
				}
				if !chaptersRead {
					t.Fatal("сборка не записала главы")
				}
				// Отдельно проверяем отказ неверного числа видеокадров и неверного конца звука.
				raw, _ := toolrt.LoadsJSON(string(materialProbe(24, 2, "")))
				info := raw.(*toolrt.Dict)
				video, _ := streamOf(info, "video")
				audio, _ := streamOf(info, "audio")
				v := video.(*toolrt.Dict)
				a := audio.(*toolrt.Dict)
				v.Set("r_frame_rate", fmt.Sprintf("%d/1", tc.fps))
				a.Set("duration", song)
				shots := []*toolrt.Dict{toolrt.NewDict(), toolrt.NewDict()}
				shots[1].Set("end", song)
				shots[1].Set("end_frame_exclusive", toolrt.NewInt(24))
				if err := checkResult(info, v, a, shots, int64(tc.fps)); err != nil {
					t.Fatal(err)
				}
				for _, n := range []string{"23", "25"} {
					v.Set("nb_frames", n)
					if err := checkResult(info, v, a, shots, int64(tc.fps)); err == nil {
						t.Fatal("неверное число кадров принято")
					}
				}
				v.Set("nb_frames", "24")
				a.Set("duration", "1.5")
				if err := checkResult(info, v, a, shots, int64(tc.fps)); err == nil {
					t.Fatal("неверная длина звука принята")
				}
			})
		}
	}
}
