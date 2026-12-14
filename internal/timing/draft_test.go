package timing

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"songframe/internal/golden"
)

// draftCase — случай testdata/golden/timing-draft/cases.json: вход сборки черновика и ожидаемый
// результат (точные байты черновика или причина отказа).
type draftCase struct {
	Name  string `json:"name"`
	Input struct {
		Text            string  `json:"text"`
		Duration        float64 `json:"duration"`
		DecodedDuration float64 `json:"decodedDuration"`
		SHA256          string  `json:"sha256"`
		Segments        []struct {
			SourceLine int     `json:"sourceLine"`
			Start      float64 `json:"start"`
			End        float64 `json:"end"`
		} `json:"segments"`
		Candidates []struct {
			SourceLine    int     `json:"sourceLine"`
			Start         float64 `json:"start"`
			End           float64 `json:"end"`
			Reason        string  `json:"reason"`
			AcousticScore float64 `json:"acousticScore"`
		} `json:"candidates"`
		Previous *string `json:"previous"`
		Reset    bool    `json:"reset"`
	} `json:"input"`
	Expected struct {
		Error  golden.Problems `json:"error"`
		Timing *string         `json:"timing"`
	} `json:"expected"`
}

// TestBuildDraftMatchesGolden сверяет черновик с эталоном timing-draft побайтно: перенос
// подтверждённых строк, заметки, кандидаты, очередь, части песни, ошибки и запись чисел.
func TestBuildDraftMatchesGolden(t *testing.T) {
	root, err := golden.Root()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "timing-draft", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []draftCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("нет случаев")
	}
	for _, item := range cases {
		t.Run(item.Name, func(t *testing.T) {
			recognition := Recognition{Segments: []Segment{}, Candidates: []Candidate{}, DecodedDuration: item.Input.DecodedDuration}
			for _, segment := range item.Input.Segments {
				recognition.Segments = append(recognition.Segments, Segment{segment.SourceLine, segment.Start, segment.End})
			}
			for _, candidate := range item.Input.Candidates {
				recognition.Candidates = append(recognition.Candidates, Candidate{candidate.SourceLine, candidate.Start, candidate.End, candidate.Reason, candidate.AcousticScore})
			}
			var previous any
			if item.Input.Previous != nil {
				previous = ParsePrevious([]byte(*item.Input.Previous))
			}
			draft, err := BuildDraft(item.Input.Text, recognition, item.Input.Duration, previous, item.Input.SHA256, item.Input.Reset)
			if item.Expected.Error != nil {
				item.Expected.Error.AssertError(t, map[string]string{
					"conflict":         errConflict.Error(),
					"noMatch":          errNoMatch.Error(),
					"invalidCandidate": errCandidate.Error(),
					"markdown":         fmt.Sprintf(draftMarkdownMessage, "${line}"),
				}, err)
				if draft != nil {
					t.Fatal("при отказе вернулся черновик")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := EncodeDraft(draft)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != *item.Expected.Timing {
				t.Fatalf("черновик отличается от эталона:\n%s\nожидалось:\n%s", encoded, *item.Expected.Timing)
			}
		})
	}
}

// TestFormatDraftFloat — запись дробных чисел, которые встречаются в разметке.
func TestFormatDraftFloat(t *testing.T) {
	for value, want := range map[float64]string{
		0: "0.0", 1: "1.0", 0.1: "0.1", 12.5: "12.5", 1e16: "1e+16", 1e15: "1000000000000000.0", 1e-5: "1e-05", 0.0001: "0.0001",
		123456789012345678: "1.2345678901234568e+17", 5e-324: "5e-324", -2.75: "-2.75", 1e22: "1e+22", 59.98725: "59.98725",
	} {
		if got, err := formatDraftFloat(value); err != nil || got != want {
			t.Errorf("repr(%v) = %q, %v; ожидалось %q", value, got, err, want)
		}
	}
	if got, _ := formatDraftFloat(math.Copysign(0, -1)); got != "-0.0" {
		t.Errorf("-0.0: %q", got)
	}
	if _, err := formatDraftFloat(math.NaN()); err == nil {
		t.Error("NaN должен отклоняться")
	}
}

// TestDraftJSONRoundTrip — прежний файл в формате черновика перечитывается и записывается теми же
// байтами: целые и дробные, порядок ключей, экранирование и пустые коллекции сохраняются.
func TestDraftJSONRoundTrip(t *testing.T) {
	text := "{\n  \"a\": 1,\n  \"b\": 1.0,\n  \"c\": [],\n  \"d\": {},\n  \"e\": \"«ё»\\n\\t\\u0001\\\"\\\\\",\n  \"f\": [\n    true,\n    null,\n    123456789012345678901234567890\n  ]\n}\n"
	value, err := parseDraftJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := encodeDraftJSON(value)
	if err != nil || string(encoded) != text {
		t.Fatalf("%v\n%s", err, encoded)
	}
	if ParsePrevious([]byte("[1]")) == nil || ParsePrevious([]byte("{")) == nil || ParsePrevious([]byte("\ufeff{}")) == nil {
		t.Fatal("не-объект, битый JSON и BOM должны отличаться от отсутствующей разметки")
	}
}

// TestFromAlignment различает решение об интервале и передачу пояснения.
// Одинаковый текст у обычной и сомнительной строки не должен менять их назначение.
func TestFromAlignment(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	const doubt = "Сомнение."
	result := FromAlignment([]AlignedLine{
		{SourceLine: 1, Start: value(1), End: value(3), AcousticScore: 0.9, Reason: "Акустический кандидат; требуется проверка человеком."},
		{SourceLine: 2, Start: value(3.1), End: value(4), AcousticScore: 0.5, ReviewRequired: true, Reason: doubt},
		{SourceLine: 3, Start: value(4.1), End: value(4.3), AcousticScore: 0.9},
		{SourceLine: 4, Start: value(5), End: value(6), AcousticScore: 0.3, ReviewRequired: true, Reason: "Слабо."},
		{SourceLine: 5},
		{SourceLine: 6, Start: value(6), End: value(6.3), AcousticScore: 0.9, Reason: doubt},
		{SourceLine: 7, Start: value(7), End: value(7.299), AcousticScore: 0.45, ReviewRequired: true, Reason: doubt},
		{SourceLine: 8, Start: value(8), End: value(8.2), AcousticScore: 0.449},
		{SourceLine: 9, Start: value(9), End: value(9), AcousticScore: 0.9},
	}, 10)
	if result.DecodedDuration != 10 || !slices.Equal(result.Segments, []Segment{{1, 1, 3}, {6, 6, 6.3}}) {
		t.Fatalf("длительность %v, сегменты %+v", result.DecodedDuration, result.Segments)
	}
	want := []Candidate{
		{2, 3.1, 4, doubt, 0.5},
		{3, 4.1, 4.3, textShortInterval, 0.9},
		{7, 7, 7.299, doubt + " " + textShortInterval, 0.45},
	}
	if strings.TrimSpace(textShortInterval) == "" || !slices.Equal(result.Candidates, want) {
		t.Fatalf("предложения %+v, ожидались %+v", result.Candidates, want)
	}
}

// TestFromAlignmentMissingReason — если пояснение потеряно между выравниванием
// и сборкой, даже уверенный путь не должен обходить проверку кандидатов.
func TestFromAlignmentMissingReason(t *testing.T) {
	start, end := 1.0, 2.0
	result := FromAlignment([]AlignedLine{
		{SourceLine: 1, Start: &start, End: &end, AcousticScore: 0.9, ReviewRequired: true},
	}, 3)
	if len(result.Segments) != 0 || len(result.Candidates) != 1 {
		t.Fatalf("потеряна отметка ручной проверки: %+v", result)
	}
	if draft, err := BuildDraft("Строка песни", result, 3, nil, "test-track", false); draft != nil || !errors.Is(err, errCandidate) {
		t.Fatalf("ожидался отказ из-за неполного кандидата: %v, %v", draft, err)
	}
}

// TestLyricLinesUnicodeBreaks — разбиение и обрезка строк черновика: \r, \v и U+2028 — переводы строк.
func TestLyricLinesUnicodeBreaks(t *testing.T) {
	lines, err := LyricLines("\ufeffА\rБ\r\nВ\vГ [Часть]\n  Д  \n")
	if err != nil {
		t.Fatal(err)
	}
	want := []LyricLine{{1, "А"}, {2, "Б"}, {3, "В"}, {4, "Г"}, {6, "Д"}}
	if len(lines) != len(want) {
		t.Fatalf("%+v", lines)
	}
	for index := range want {
		if lines[index] != want[index] {
			t.Fatalf("%+v", lines)
		}
	}
	if _, err := LyricLines("Припев:\n"); err == nil {
		t.Fatal("часть без скобок должна отклоняться")
	}
}
