package timing

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"songframe/internal/dynvalue"
)

const bindingText = "Первая строка\nВторая строка\n"

// TestSaveTimingSourceBinding проверяет ручное сохранение и неизменность файла при отказе.
func TestSaveTimingSourceBinding(t *testing.T) {
	for _, tc := range []struct {
		name, track, lyrics, problem string
		newFile                      bool
	}{
		{name: "совпадение", track: "track", lyrics: LyricsFingerprint(bindingText)},
		{name: "замена трека", track: "old-track", lyrics: LyricsFingerprint(bindingText), problem: trackRecalculate},
		{name: "версия трека неизвестна", lyrics: LyricsFingerprint(bindingText), problem: trackUnbound},
		{name: "замена слов без сдвига номера", track: "track", lyrics: LyricsFingerprint("Другие слова\nВторая строка\n"), problem: lyricsRecalculate},
		{name: "прежний формат", track: "track"},
		{name: "первая ручная запись", track: "track", lyrics: LyricsFingerprint(bindingText), newFile: true},
		{name: "замена текста до первой записи", track: "track", lyrics: LyricsFingerprint("Другие слова\nВторая строка\n"), problem: lyricsRecalculate, newFile: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			put := func(name string, data []byte) {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			put("source/text.md", []byte(bindingText))
			put("source/manifest.json", []byte(`{"schema_version":1,"track":{"sha256":"track","duration_seconds":12}}`))
			input := decodeBinding(t, []byte(`{"version":2,"status":"Черновик","duration_decoded":12,"lines":[{"id":1,"source_line":1,"start":1,"end":3,"verified":true,"note":"Проверено"}],"sections":[]}`))
			input.Set("sha256", tc.track)
			if tc.lyrics != "" {
				input.Set(lyricsFingerprintKey, tc.lyrics)
			}
			previous := Encode(input)
			if !tc.newFile {
				put(TimingPath, previous)
				// Путь формы с отсутствующим отпечатком не обходит проверку файла на диске.
				input.Set("sha256", dynvalue.Undefined)
				input.Set(lyricsFingerprintKey, dynvalue.Undefined)
			}
			input.Value("lines").(*dynvalue.Array).Items[0].(*dynvalue.Object).Set("note", "Уточнённая заметка")
			result, err := SaveProject(root, input)
			data, readErr := os.ReadFile(filepath.Join(root, TimingPath))
			if tc.problem != "" {
				if err == nil || err.Error() != tc.problem {
					t.Fatalf("ожидался отказ смены источника, получено %v", err)
				}
				if tc.newFile && !os.IsNotExist(readErr) || !tc.newFile && (readErr != nil || !bytes.Equal(data, previous)) {
					t.Fatalf("отказ изменил сохранённый результат: %v", readErr)
				}
				return
			}
			if err != nil || readErr != nil {
				t.Fatalf("сохранение: %v, чтение: %v", err, readErr)
			}
			if tc.lyrics == "" {
				if result.Value(lyricsFingerprintKey) != dynvalue.Undefined {
					t.Fatal("старая разметка получила отпечаток текущего текста")
				}
			} else if result.Value(lyricsFingerprintKey) != tc.lyrics {
				t.Fatal("разметка потеряла свой текст")
			}
			line := result.Value("lines").(*dynvalue.Array).Items[0]
			if dynvalue.Get(line, "verified") != true || dynvalue.Get(line, "note") != "Уточнённая заметка" {
				t.Fatal("обычная правка не сохранила подтверждение и новую заметку")
			}
		})
	}
}

// TestBuildDraftSourceBinding подставляет акустические границы и проверяет порядок, заметки и карту.
func TestBuildDraftSourceBinding(t *testing.T) {
	for _, tc := range []struct {
		name, track, lyrics, problem            string
		reset, keepVerified, keepNotes, keepMap bool
	}{
		{name: "оба источника совпадают", track: "track", lyrics: bindingText, keepVerified: true, keepNotes: true, keepMap: true},
		{name: "полный пересчёт тех же входов", track: "track", lyrics: bindingText, reset: true, keepNotes: true, keepMap: true},
		{name: "другой трек", track: "old", lyrics: bindingText, problem: trackRecalculate},
		{name: "другой трек, полный пересчёт", track: "old", lyrics: bindingText, reset: true, keepNotes: true},
		{name: "слова поменялись на том же номере", track: "track", lyrics: "Другие слова\nВторая строка\n", problem: lyricsRecalculate},
		{name: "строки сдвинулись, полный пересчёт", track: "track", lyrics: "\n" + bindingText, reset: true, keepMap: true},
		{name: "прежний формат", track: "track", problem: lyricsUnbound},
		{name: "прежний формат, полный пересчёт", track: "track", reset: true, keepMap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := ParsePrevious([]byte(`{"lines":[{"id":1,"source_line":1,"start":1,"end":3,"verified":true,"note":"Заметка строки; сверка на слух выполнена."}],"candidates":[{"source_line":2,"note":"Заметка кандидата"}],"line_order":[2,1],"sections":[{"name":"Ручная часть","origin":"manual","start":0,"end":12}],"editor":{"value":null}}`)).(*draftObject)
			previous.set("sha256", tc.track)
			if tc.lyrics != "" {
				previous.set(lyricsFingerprintKey, LyricsFingerprint(tc.lyrics))
			}
			recognition := Recognition{
				DecodedDuration: 12, Segments: []Segment{{SourceLine: 1, Start: 6, End: 8}},
				Candidates: []Candidate{{SourceLine: 2, Start: 9, End: 10, Reason: "Тихий вход", AcousticScore: 0.6}},
			}
			draft, err := BuildDraft(bindingText, recognition, 12, previous, "track", tc.reset)
			if tc.problem != "" {
				if err == nil || err.Error() != tc.problem {
					t.Fatalf("ожидался отказ переноса, получено %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := EncodeDraft(draft)
			if err != nil {
				t.Fatal(err)
			}
			value := decodeBinding(t, data)
			line := value.Value("lines").(*dynvalue.Array).Items[0]
			start := 6.0
			if tc.keepVerified {
				start = 1
			}
			if value.Value(lyricsFingerprintKey) != LyricsFingerprint(bindingText) || dynvalue.Get(line, "start") != start || dynvalue.Get(line, "verified") != tc.keepVerified {
				t.Fatalf("неверный источник или перенос подтверждения: %s", data)
			}
			if notes := strings.Contains(string(data), "Заметка строки") && strings.Contains(string(data), "Заметка кандидата"); notes != tc.keepNotes {
				t.Fatalf("неверный перенос заметок: %s", data)
			}
			if strings.Contains(string(data), "сверка на слух выполнена.") != tc.keepVerified {
				t.Fatal("служебное подтверждение в заметке разошлось с флагом строки")
			}
			order := value.Value("line_order").(*dynvalue.Array).Items
			if (order[0] == 2.0) != tc.keepNotes || strings.Contains(string(data), "Ручная часть") != tc.keepMap || value.Value("editor") == dynvalue.Undefined {
				t.Fatalf("неверный перенос порядка, карты или расширения: %s", data)
			}
		})
	}
}

// decodeBinding читает результат тем же деревом, что ручной редактор.
func decodeBinding(t *testing.T, data []byte) *dynvalue.Object {
	t.Helper()
	value, err := dynvalue.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*dynvalue.Object)
}
