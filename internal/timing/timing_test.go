package timing

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/golden"
	"songframe/internal/texttest"
)

// TestViewMatchesGolden сверяет ViewProject с эталонами timing-view и неизменность входа.
func TestViewMatchesGolden(t *testing.T) {
	messages := map[string]string{
		"lyricsRequired":      TextLyricsRequired,
		"lyricsNoLines":       TextLyricsNoLines,
		"lyricsMarkdown":      fmt.Sprintf(lyricsMarkdown, "${line}"),
		"lyricsInvalidHeader": fmt.Sprintf(lyricsInvalidHeader, "${line}"),
		"lyricsUnmarked":      fmt.Sprintf(unmarkedSections, "${titles}", "${numbers}", "${example}"),
		"lyricsChanged":       TextLyricsChanged,
		"unreadableTiming":    TextUnreadableTiming,
		"trackChanged":        TextTrackChanged,
	}
	for _, item := range golden.Load(t, "timing-view") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.CopyProject(t)
			golden.ExpectUnchanged(t, path)
			view, err := ViewProject(path)
			if err != nil {
				t.Fatal(err)
			}
			item.AssertView(t, messages, view, path)
		})
	}
}

// TestLyricsTextsMatchFrontend сверяет роли заголовков, номеров строк и примера внутри подсказки.
func TestLyricsTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "lyrics.ts", "lyricsTexts"), map[string]string{
		"unmarkedSections": fmt.Sprintf(unmarkedSections, "${titles.map((title) => `«${title}»`).join(', ')}", "${numbers.join(', ')}", "${example}"),
	})
}

// validationMessages подставляет имена параметров вместо конкретных номеров строк и порога.
func validationMessages() map[string]string {
	return map[string]string{
		"duplicateId":         duplicateID("${id}"),
		"duplicateSourceLine": duplicateSourceLine("${id}", "${sourceLine}"),
		"missingSourceLine":   missingSourceLine("${id}", "${sourceLine}"),
		"invalidBoundaries":   invalidBoundaries("${id}"),
		"lineTooShort":        lineTooShort("${id}", "${minLength}"),
		"negativeStart":       negativeStart("${id}"),
		"endOutsideTrack":     endOutsideTrack("${id}"),
		"invalidCandidates":   invalidCandidates,
		"invalidLineOrder":    invalidLineOrder,
		"overlappingLines":    overlappingLines("${first}", "${second}"),
	}
}

// TestValidationTextsMatchFrontend ловит перестановку параметров внутри самой функции сообщения.
// Проверка выбора причины использует ту же функцию и сама такую ошибку не заметит.
func TestValidationTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "timing.ts", "timingTexts.main"), validationMessages())
}

// TestValidateMatchesGolden сверяет validateTiming с timing-validation/cases.json.
func TestValidateMatchesGolden(t *testing.T) {
	messages := validationMessages()
	for _, item := range golden.ValidationCases(t) {
		t.Run(item.Name, func(t *testing.T) {
			timing, err := dynvalue.Parse(item.Input.Timing)
			if err != nil {
				t.Fatal(err)
			}
			var lyrics []LyricsLine
			if err := json.Unmarshal(item.Input.Lyrics, &lyrics); err != nil {
				t.Fatal(err)
			}
			problems, err := Validate(timing, lyrics, item.Input.Duration)
			if err != nil {
				t.Fatal(err)
			}
			item.Expected.Assert(t, messages, problems, "")
		})
	}
}

// TestValidateSaveInputs проверяет проверку разметки на входах timing-save: отклонённое
// сохранение (validation-error) должно давать проблемы, остальные — нет.
func TestValidateSaveInputs(t *testing.T) {
	for _, item := range golden.Load(t, "timing-save") {
		t.Run(item.Name, func(t *testing.T) {
			var want struct {
				Error golden.Problems `json:"error"`
			}
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			view, err := ViewProject(item.ProjectPath())
			if err != nil {
				t.Fatal(err)
			}
			input, err := dynvalue.Parse(item.Read(t, "timing-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			problems, err := Validate(input, view.Lyrics, view.Duration)
			if err != nil {
				t.Fatal(err)
			}
			if want.Error == nil {
				want.Error = golden.Problems{}
			}
			want.Error.Assert(t, validationMessages(), problems, "")
		})
	}
}

// TestAnalyzeLyricsEdges — пустой текст и правила редактора для пробелов и регистра.
func TestAnalyzeLyricsEdges(t *testing.T) {
	if rows := ParseLyricsLines(""); len(rows) != 1 || rows[0].Text != "" {
		t.Fatalf("пустой текст: %+v", rows)
	}
	// NBSP — пробел для правил редактора, поэтому строка — Markdown-список.
	if rows := ParseLyricsLines("- пункт"); !rows[0].Header {
		t.Fatal("NBSP после маркера списка не распознан")
	}
	// Сравнение без учёта регистра не сопоставляет «ſ» латинской s: строка остаётся строкой песни.
	if rows := ParseLyricsLines("ſolo припев"); rows[0].Header {
		t.Fatal("«ſ» сопоставлен латинице")
	}
	if rows := ParseLyricsLines("Второй ПРИПЕВ:"); !rows[0].Header {
		t.Fatal("название части без скобок не распознано")
	}
}

func digestIfExists(t *testing.T, path string) string {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	digest, err := golden.TreeDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

// TestPrepareMatchesGolden сверяет чистую часть saveTiming с эталонами timing-save: документ,
// байты файла (expected-timing.json) и отказ с текстом проблем. На копии проверяется отсутствие
// записи как при успехе, так и при отказе.
func TestPrepareMatchesGolden(t *testing.T) {
	for _, item := range golden.Load(t, "timing-save") {
		t.Run(item.Name, func(t *testing.T) {
			var want struct {
				Error  golden.Problems `json:"error"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(item.Expected(t), &want); err != nil {
				t.Fatal(err)
			}
			path := item.CopyProject(t)
			before := digestIfExists(t, path)
			input, err := dynvalue.Parse(item.Read(t, "timing-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			result, err := Prepare(path, input)
			if digestIfExists(t, path) != before {
				t.Fatal("Prepare изменил файлы проекта")
			}
			if want.Error != nil {
				want.Error.AssertError(t, validationMessages(), err)
				if result != nil {
					t.Fatal("при отказе вернулся документ")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			golden.AssertValue(t, want.Result, result, path)
			if got, expected := string(Encode(result)), string(item.Read(t, "expected-timing.json")); got != expected {
				t.Fatalf("байты файла отличаются:\n%s\n---\n%s", got, expected)
			}
		})
	}
}

// TestPrepareIsStable — повторная подготовка уже сохранённого документа даёт те же байты
// (resave.sameBytes эталонов); запись выполняется только на копии входа.
func TestPrepareIsStable(t *testing.T) {
	for _, item := range golden.Load(t, "timing-save") {
		t.Run(item.Name, func(t *testing.T) {
			path := item.CopyProject(t)
			input, err := dynvalue.Parse(item.Read(t, "timing-input.json"))
			if err != nil {
				t.Fatal(err)
			}
			result, err := Prepare(path, input)
			if err != nil {
				return
			}
			target := filepath.Join(path, "plan", "audio", "timing.json")
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			first := Encode(result)
			if err := os.WriteFile(target, first, 0o600); err != nil {
				t.Fatal(err)
			}
			again, err := Prepare(path, result)
			if err != nil {
				t.Fatal(err)
			}
			if string(Encode(again)) != string(first) {
				t.Fatal("повторное сохранение меняет файл")
			}
		})
	}
}
