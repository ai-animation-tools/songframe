package timing

import (
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
)

// TestSavePreservesRootExtensions меняет заметку строки, сохраняя дополнительные поля
// корня, строки и ручной секции; проверяет повторную запись и отказ шлюза без потерь.
func TestSavePreservesRootExtensions(t *testing.T) {
	project := t.TempDir()
	put := func(rel, text string) {
		t.Helper()
		p := filepath.Join(project, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const extra = `{"nested":[null,[],{},false,"заметка"],"null":null,"empty":[]}`
	put("source/manifest.json", `{"schema_version":1,"track":{"path":"track.mp3","duration_seconds":12,"sha256":"test-track"},"lyrics":{"path":"text.md"},"references":[]}`)
	put("source/text.md", "[Часть]\nТихо движется свет\n")
	raw := `{"version":2,"status":"Черновик","source":"source/track.mp3","sha256":"test-track","duration_container":12,"duration_decoded":12,"clock":"Секунды","custom":` + extra + `,"extra_null":null,"extra_empty":[],"lines":[{"id":9,"source_line":2,"start":1.11111,"end":3.33333,"verified":true,"note":"Новая заметка","custom":` + extra + `}],"sections":[{"name":"Особая часть","start":0,"end":12,"origin":"manual","custom":` + extra + `}],"line_order":[2],"candidates":[]}`
	put(TimingPath, raw)
	input, err := dynvalue.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	original := dynvalue.Stringify(input)
	for round := 0; round < 2; round++ {
		result, err := SaveProject(project, input)
		if err != nil {
			t.Fatal(err)
		}
		if dynvalue.Stringify(input) != original {
			t.Fatal("сохранение изменило вход")
		}
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(result.Value("custom")))
		if result.Value("extra_null") != nil || result.Value("absent") != dynvalue.Undefined {
			t.Fatal("null или отсутствие изменены")
		}
		golden.AssertJSON(t, []byte(`[]`), dynvalue.Raw(result.Value("extra_empty")))
		lines, _ := dynvalue.AsArray(result.Value("lines"))
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(lines[0], "custom")))
		if dynvalue.Get(lines[0], "id") != 1.0 || dynvalue.Get(lines[0], "start") != 1.111 || dynvalue.Get(lines[0], "end") != 3.333 || dynvalue.Get(lines[0], "note") != "Новая заметка" {
			t.Fatal("штатные поля изменены неверно")
		}
		sections, _ := dynvalue.AsArray(result.Value("sections"))
		golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(sections[0], "custom")))
		if result.Value("source") != "source/track.mp3" || result.Value("sha256") != "test-track" || result.Value("clock") != clock {
			t.Fatal("расчётные поля не обновлены")
		}
		data, err := os.ReadFile(filepath.Join(project, TimingPath))
		if err != nil {
			t.Fatal(err)
		}
		view, err := ViewProject(project)
		if err != nil {
			t.Fatal(err)
		}
		golden.AssertJSON(t, data, view.Timing)
		// Повторная запись уже подготовленного документа должна быть побайтно стабильной.
		again, err := SaveProject(project, result)
		if err != nil {
			t.Fatal(err)
		}
		if string(Encode(again)) != string(data) {
			t.Fatal("повторное сохранение изменило файл")
		}
	}
	before := digestIfExists(t, project)
	put("plan/montage-history/test/journal.json", `{"state":"publishing"}`)
	if _, err := SaveProject(project, input); err == nil {
		t.Fatal("нет отказа шлюза")
	}
	data, err := os.ReadFile(filepath.Join(project, TimingPath))
	if err != nil {
		t.Fatal(err)
	}
	golden.AssertJSON(t, []byte(extra), dynvalue.Raw(dynvalue.Get(parseTimingForExtensions(t, data), "custom")))
	if err := os.Remove(filepath.Join(project, "plan/montage-history/test/journal.json")); err != nil {
		t.Fatal(err)
	}
	if digestIfExists(t, project) != before {
		t.Fatal("отказ изменил разметку")
	}
}

// parseTimingForExtensions разбирает фактически записанный JSON для проверки сохранности.
func parseTimingForExtensions(t *testing.T, data []byte) any {
	t.Helper()
	value, err := dynvalue.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// TestDraftPreservesRootExtensions подставляет готовые границы вместо акустики и проверяет
// оба режима пересчёта, вложенные метаданные и точные целые за пределами int64.
func TestDraftPreservesRootExtensions(t *testing.T) {
	const extra = `{"nested":[null,[],{},false,"заметка",123456789012345678901234567890],"null":null,"empty":[]}`
	raw := `{"version":2,"status":"Прежний","source":"source/track.mp3","sha256":"test-track","duration_container":12,"duration_decoded":12,"clock":"Секунды","custom":` + extra + `,"extra_null":null,"extra_empty":[],"lines":[{"id":1,"source_line":2,"start":1,"end":3,"verified":true,"note":"Ручная заметка","custom":null}],"sections":[],"line_order":[2],"candidates":[]}`
	previous := ParsePrevious([]byte(raw)).(*draftObject)
	previous.set(lyricsFingerprintKey, LyricsFingerprint("[Часть]\nТихо движется свет\n"))
	original, err := encodeDraftJSON(previous)
	if err != nil {
		t.Fatal(err)
	}
	for _, reset := range []bool{false, true} {
		name := "обычный"
		if reset {
			name = "все строки"
		}
		t.Run(name, func(t *testing.T) {
			recognition := Recognition{DecodedDuration: 12, Segments: []Segment{{SourceLine: 2, Start: 5, End: 7}}}
			for round := 0; round < 2; round++ {
				result, err := BuildDraft("[Часть]\nТихо движется свет\n", recognition, 12, previous, "test-track", reset)
				if err != nil {
					t.Fatal(err)
				}
				value, present := result.get("custom")
				if !present {
					t.Fatal("расширение корня удалено")
				}
				got, err := encodeDraftJSON(value)
				if err != nil {
					t.Fatal(err)
				}
				expected, err := parseDraftJSON([]byte(extra))
				if err != nil {
					t.Fatal(err)
				}
				want, err := encodeDraftJSON(expected)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != string(want) {
					t.Fatalf("метаданные изменены: %s", got)
				}
				if value, present := result.get("extra_null"); !present || value != nil {
					t.Fatal("null потерян")
				}
				if _, present := result.get("absent"); present {
					t.Fatal("отсутствующее поле появилось")
				}
				empty, _ := result.get("extra_empty")
				if list, ok := empty.([]any); !ok || len(list) != 0 {
					t.Fatal("пустой массив изменён")
				}
				if value, _ := result.get("status"); value == "Прежний" {
					t.Fatal("расчётный статус не обновился")
				}
				lines, _ := result.get("lines")
				line := lines.([]any)[0].(*draftObject)
				start, _ := line.get("start")
				number, _ := numberOf(start)
				if (!reset && number != 1) || (reset && number != 5) {
					t.Fatalf("граница не соответствует режиму: %v", start)
				}
				data, err := EncodeDraft(result)
				if err != nil {
					t.Fatal(err)
				}
				reread := ParsePrevious(data).(*draftObject)
				if _, present := reread.get("custom"); !present {
					t.Fatal("повторное чтение потеряло расширение")
				}
				next, err := BuildDraft("[Часть]\nТихо движется свет\n", recognition, 12, reread, "test-track", reset)
				if err != nil {
					t.Fatal(err)
				}
				nextData, err := EncodeDraft(next)
				if err != nil {
					t.Fatal(err)
				}
				if string(data) != string(nextData) {
					t.Fatal("повторная сборка изменила байты")
				}
			}
		})
	}
	after, err := encodeDraftJSON(previous)
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != string(after) {
		t.Fatal("сборка изменила прежнее дерево")
	}
}
