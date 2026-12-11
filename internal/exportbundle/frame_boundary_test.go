package exportbundle

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/toolrt"
)

// TestScenarioFrameBoundaryExport читает реальные файлы EDL и FCPXML после collect.
// Для каждого FPS оба конца песни выходят за половину кадра, оставаясь в допуске сценария.
func TestScenarioFrameBoundaryExport(t *testing.T) {
	for _, tc := range []struct {
		fps         int64
		song, audio string
		duration    float64
	}{
		{24, "2.000", "48/24s", 1.0},
		{25, "2.000", "50/25s", 1.0},
		{30, "2.000", "60/30s", 1.0},
		{24, "1.975", "79/40s", 0.975}, {24, "2.025", "81/40s", 1.025},
		{25, "1.976", "247/125s", 0.976}, {25, "2.024", "253/125s", 1.024},
		{30, "1.980", "99/50s", 0.980}, {30, "2.020", "101/50s", 1.020},
	} {
		t.Run(fmt.Sprintf("%d/%s", tc.fps, tc.song), func(t *testing.T) {
			root := t.TempDir()
			save := func(rel, text string) {
				t.Helper()
				path := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			save("plan/project.json", fmt.Sprintf(`{"schema_version":1,"name":"Границы синтетической шкалы","animatic_video":"film.mp4","fps":%d}`, tc.fps))
			save("plan/scenes.json", fmt.Sprintf(`{"schema_version":1,"fps":%d,"audio":{"path":"source/track.mp3","end_seconds":"%s"},"references":{},"sequences":[{"id":"part","title":"Часть"}],"scenes":[{"id":"M01","original":"M01","sequence":"part","start_frame":0,"end_frame_exclusive":%d,"camera":"Статика","action":"Первое действие","references":[],"continuity":"","state_from":null,"state_changes":{}},{"id":"M02","original":"M02","sequence":"part","start_frame":%d,"end_frame_exclusive":%d,"camera":"Статика","action":"Второе действие","references":[],"continuity":"","state_from":null,"state_changes":{}}]}`, tc.fps, tc.song, tc.fps, tc.fps, 2*tc.fps))
			bundle, err := collect(root)
			if err != nil {
				t.Fatal(err)
			}
			rows := rowsOf(bundle)
			if rows[0].Value("song_in_tc") != "00:00:00:00" || rows[0].Value("song_out_tc") != "00:00:01:00" || rows[1].Value("song_in_tc") != "00:00:01:00" || rows[1].Value("song_out_tc") != "00:00:02:00" {
				t.Fatalf("таймкоды: %v", rows)
			}
			seconds, _ := toolrt.Float(tc.song)
			if rows[1].Value("song_out_s") != seconds || rows[1].Value("duration_s") != tc.duration {
				t.Fatalf("секундные поля изменены: %v", rows[1])
			}
			// Первый план оставляем карточкой; второй становится синтетическим принятым клипом.
			row := rows[1]
			for key, value := range map[string]any{"status": "video", "accepted_clip": "assets/shots/M02/video.mp4", "source_in_s": 0.0, "source_out_s": 1.0, "repeat_cycle_frames": "", "speed": 1.0, "still_time_s": "", "hold_first_s": 0.0, "hold_last_s": 0.0, "rebuild_input": "source.mp4", "original": "source.mp4", "original_fps": "30/1", "source_grid_fps": 30.0, "source_in_frame_native": toolrt.NewInt(0), "source_out_frame_native": toolrt.NewInt(30)} {
				row.Set(key, value)
			}
			edl := filepath.Join(root, "timeline.edl")
			if err := writeEDL(bundle, edl); err != nil {
				t.Fatal(err)
			}
			text, err := os.ReadFile(edl)
			if err != nil {
				t.Fatal(err)
			}
			events := 0
			for _, line := range strings.Split(string(text), "\n") {
				fields := strings.Fields(line)
				if len(fields) > 0 && fields[0] == "001" {
					events++
					if len(fields) != 8 || fields[6] != "00:00:01:00" || fields[7] != "00:00:02:00" {
						t.Fatalf("событие EDL: %s", line)
					}
				}
			}
			if events != 1 || !strings.Contains(string(text), "* CARD M01 00:00:00:00 00:00:01:00:") {
				t.Fatalf("EDL: %s", text)
			}
			path := filepath.Join(root, "timeline.fcpxml")
			if err := writeFCPXML(bundle, path, mediaPlace{root: root, bundle: root, portable: root}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var document struct {
				Assets []struct {
					ID       string `xml:"id,attr"`
					Duration string `xml:"duration,attr"`
				} `xml:"resources>asset"`
				Sequence struct {
					Duration string `xml:"duration,attr"`
					Spine    struct {
						Card struct {
							Offset   string `xml:"offset,attr"`
							Duration string `xml:"duration,attr"`
							Audio    struct {
								Duration string `xml:"duration,attr"`
							} `xml:"asset-clip"`
						} `xml:"video"`
						Video struct {
							Offset   string `xml:"offset,attr"`
							Duration string `xml:"duration,attr"`
						} `xml:"asset-clip"`
					} `xml:"spine"`
				} `xml:"library>event>project>sequence"`
			}
			if err := xml.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			wantFrame := fmt.Sprintf("%d/%ds", tc.fps, tc.fps)
			if document.Sequence.Duration != fmt.Sprintf("%d/%ds", 2*tc.fps, tc.fps) || document.Sequence.Spine.Card.Offset != fmt.Sprintf("0/%ds", tc.fps) || document.Sequence.Spine.Card.Duration != wantFrame || document.Sequence.Spine.Video.Offset != wantFrame || document.Sequence.Spine.Video.Duration != wantFrame {
				t.Fatalf("видеошкала: %+v", document.Sequence)
			}
			if document.Assets[0].ID != "song" || document.Assets[0].Duration != tc.audio || document.Sequence.Spine.Card.Audio.Duration != tc.audio {
				t.Fatalf("длина песни: %+v", document)
			}
		})
	}
}

// TestAudioRationalOnGrid сохраняет прежнюю запись для секунд ровно на видеосетке.
func TestAudioRationalOnGrid(t *testing.T) {
	for _, fps := range []int64{24, 25, 30} {
		for _, tc := range []struct{ seconds, want string }{{"0", fmt.Sprintf("0/%ds", fps)}, {"2.0", fmt.Sprintf("%d/%ds", 2*fps, fps)}} {
			got, err := audioRational(tc.seconds, fps)
			if err != nil || got != tc.want {
				t.Fatalf("%d %s: %s %v", fps, tc.seconds, got, err)
			}
		}
	}
}

// TestAudioRationalFractionOnGrid покрывает точные доли секунды на каждой видеосетке.
func TestAudioRationalFractionOnGrid(t *testing.T) {
	for _, tc := range []struct {
		fps           int64
		seconds, want string
	}{
		{24, "0.125", "3/24s"}, {25, "0.04", "1/25s"}, {30, "0.1", "3/30s"},
	} {
		got, err := audioRational(tc.seconds, tc.fps)
		if err != nil || got != tc.want {
			t.Fatalf("%d %s: %s %v", tc.fps, tc.seconds, got, err)
		}
	}
}
