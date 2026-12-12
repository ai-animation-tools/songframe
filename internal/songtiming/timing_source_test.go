package songtiming

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/timing"
)

// TestAlignRejectsForeignTimingBeforeMedia проходит штатный вход выравнивания с текстовыми
// файлами. Без компонента и StepContext любой случайный переход к расчёту даст отказ проверки.
func TestAlignRejectsForeignTimingBeforeMedia(t *testing.T) {
	project := t.TempDir()
	put := func(name, data string) string {
		t.Helper()
		path := filepath.Join(project, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	track := put("source/track.mp3", "Подставные байты вместо аудио")
	put("source/text.md", "Смена текста на тех же номерах\n")
	sha, err := fileSHA256(track)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, track, want string }{
		{name: "другой трек", track: "old", want: "другому треку"},
		{name: "другой текст", track: sha, want: "Текст песни изменился"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := fmt.Sprintf(`{"sha256":%q,"lyrics_sha256":%q,"lines":[]}`, tc.track, timing.LyricsFingerprint("Прежний текст песни\n"))
			path := put(timing.TimingPath, before)
			err := (&Service{}).align(context.Background(), nil, alignRequest{project: project, sourceSHA: sha})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ожидался отказ до акустики: %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != before {
				t.Fatalf("сохранённая разметка изменилась: %v", err)
			}
		})
	}
}
