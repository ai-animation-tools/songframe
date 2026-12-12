package scenarioworkflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/timing"
)

// TestReadSourcesChecksTimingText пропускает прежний формат и точное совпадение, а при
// замене слов проверяет причину отказа, даже если номера и подтверждения формально верны.
func TestReadSourcesChecksTimingText(t *testing.T) {
	root := t.TempDir()
	put := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const track, lyrics, idea = "Синтетические байты", "Тихая дорога\n", "Набросок"
	trackSHA := digestText([]byte(track))
	put("plan/project.json", "{}")
	put("source/track.mp3", track)
	put("source/text.md", lyrics)
	put("source/description.md", idea)
	put("source/manifest.json", fmt.Sprintf(`{"schema_version":1,"references":[],"track":{"path":"track.mp3","sha256":%q},"lyrics":{"path":"text.md","sha256":%q},"idea":{"path":"description.md","sha256":%q}}`, trackSHA, digestText([]byte(lyrics)), digestText([]byte(idea))))
	for _, tc := range []struct {
		name, text string
		changed    bool
	}{
		{name: "старый файл"}, {name: "совпадение", text: lyrics}, {name: "другие слова", text: "Прежние слова\n", changed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bound := ""
			if tc.text != "" {
				bound = fmt.Sprintf(`,"lyrics_sha256":%q`, timing.LyricsFingerprint(tc.text))
			}
			put(timing.TimingPath, fmt.Sprintf(`{"version":2,"sha256":%q,"duration_decoded":12,"lines":[{"id":1,"source_line":1,"start":1,"end":3,"verified":true}],"sections":[]%s}`, trackSHA, bound))
			err := readSources(&inputs{project: root}, &orderedSet{})
			if tc.changed && (err == nil || !strings.Contains(err.Error(), textTimingLyricsMismatch)) || !tc.changed && err != nil {
				t.Fatalf("неверный результат проверки: %v", err)
			}
		})
	}
}
