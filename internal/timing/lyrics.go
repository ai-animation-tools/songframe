// Package timing ведёт разметку песни plan/audio/timing.json: разбор текста source/text.md,
// вид для редактора таймингов, проверку и сохранение ручной разметки и сборку черновика после
// автоматической разметки.
//
// Правила разбора текста и проверки совпадают с frontend/src/shared/lyrics.ts и
// timing-validation.ts, которыми редактор проверяет разметку до сохранения. Сохранённый
// timing.json отдаётся редактору как прочитанный документ — с неизвестными полями, различием
// отсутствующего ключа и null, без округления секунд. Проверки работают с деревом dynvalue,
// потому что вход — недоверенный JSON, а правила заданы редактором.
package timing

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"songframe/internal/dynvalue"
)

// LyricsLine — LyricsLine контракта: физическая строка source/text.md.
type LyricsLine struct {
	// Number — номер строки файла с единицы.
	Number int `json:"number"`
	// Text — строка без пробелов по краям (String.prototype.trim).
	Text string `json:"text"`
	// Header — заголовок части или строка, которую нельзя размечать (ошибочный заголовок, Markdown,
	// название части без скобок).
	Header bool `json:"header"`
}

// Lyrics — результат analyzeLyrics.
type Lyrics struct {
	Rows []LyricsLine
	// Lines — число строк песни (непустых и не заголовков).
	Lines    int
	Sections []string
	Problems []string
}

// Грамматика заголовков. Пробел редактора (\s с Unicode-пробелами) шире \s RE2, поэтому класс
// пробелов задан явно. Регистр в редакторе не сопоставляет «ſ» и знак Кельвина с латиницей, а
// (?i) RE2 сопоставляет: латиница перечислена
// в обоих регистрах, без учёта регистра сравниваются только кириллические слова.
var (
	lineBreak    = regexp.MustCompile(`\r\n?|\n`)
	header       = regexp.MustCompile(`^\[([^\[\]]+)\]$`)
	markdown     = regexp.MustCompile(`^(?:#{1,6}[` + dynvalue.SpaceClass + `]|[-*+][` + dynvalue.SpaceClass + `]|\d+[.)][` + dynvalue.SpaceClass + `]|` + "```" + `|~~~)`)
	letter       = `(?:[a-zA-Z]|(?i:[а-яё]))`
	space        = `[` + dynvalue.SpaceClass + `]`
	sectionTitle = regexp.MustCompile(`^(?:` + letter + `+` + space + `+){0,2}(?i:припев|куплет|бридж|интро|вступление|аутро|проигрыш|кода|финал|запев)(?:` +
		space + `+(?:` + letter + `+|\d+)){0,2}[:.]?$`)
	trailingPunct = regexp.MustCompile(`[:.]$`)
)

// TextLyricsNoLines — отказ при сохранении текста без единой строки песни.
const TextLyricsNoLines = "В тексте песни нет ни одной строки. Добавьте слова песни под заголовком секции."

// Разбор для редактора собирает все ошибки, автоматическая разметка останавливается
// на первой. Номер в обоих случаях относится к исходному файлу, включая пустые строки.
const (
	lyricsInvalidHeader = "Строка %s: заголовок секции должен быть отдельной строкой вида [Припев], с непустым названием и обеими скобками."
	lyricsMarkdown      = "Строка %s: уберите Markdown-разметку или нумерацию. Слова песни пишутся обычным текстом, секции — как [Припев]."
	unmarkedSections    = "Похоже на названия частей без скобок: %s (строки %s). Оформите их как [%s]."
)

func lyricsUnmarked(titles []string, numbers []int, example string) string {
	quoted := make([]string, len(titles))
	for index, title := range titles {
		quoted[index] = "«" + title + "»"
	}
	parts := make([]string, len(numbers))
	for index, number := range numbers {
		parts[index] = strconv.Itoa(number)
	}
	return fmt.Sprintf(unmarkedSections, strings.Join(quoted, ", "), strings.Join(parts, ", "), example)
}

// AnalyzeLyrics — analyzeLyrics: одна строка файла — одна строка песни, части в квадратных
// скобках. Пустой текст даёт одну пустую строку, финальный перевод строки — пустую последнюю.
func AnalyzeLyrics(text string) Lyrics {
	result := Lyrics{Rows: []LyricsLine{}, Sections: []string{}, Problems: []string{}}
	type unmarkedRow struct {
		number int
		text   string
	}
	var unmarked []unmarkedRow
	for index, raw := range lineBreak.Split(text, -1) {
		line := dynvalue.Trim(raw)
		number := index + 1
		isHeader := false
		if match := header.FindStringSubmatch(line); match != nil && dynvalue.Trim(match[1]) != "" {
			result.Sections = append(result.Sections, dynvalue.Trim(match[1]))
			isHeader = true
		} else if strings.ContainsAny(line, "[]") {
			// Ошибочный заголовок не превращаем в строку песни даже при чтении старого файла.
			isHeader = true
			result.Problems = append(result.Problems, fmt.Sprintf(lyricsInvalidHeader, strconv.Itoa(number)))
		} else if markdown.MatchString(line) {
			isHeader = true
			result.Problems = append(result.Problems, fmt.Sprintf(lyricsMarkdown, strconv.Itoa(number)))
		} else if sectionTitle.MatchString(line) {
			isHeader = true
			unmarked = append(unmarked, unmarkedRow{number, line})
		}
		result.Rows = append(result.Rows, LyricsLine{Number: number, Text: line, Header: isHeader})
	}
	for _, row := range result.Rows {
		if row.Text != "" && !row.Header {
			result.Lines++
		}
	}
	if result.Lines == 0 {
		result.Problems = append(result.Problems, TextLyricsNoLines)
	}
	if len(unmarked) > 0 {
		titles := make([]string, len(unmarked))
		numbers := make([]int, len(unmarked))
		for index, row := range unmarked {
			titles[index], numbers[index] = row.text, row.number
		}
		result.Problems = append(result.Problems, lyricsUnmarked(titles, numbers, trailingPunct.ReplaceAllString(unmarked[0].text, "")))
	}
	return result
}

// ParseLyricsLines — parseLyricsLines: только строки разбора.
func ParseLyricsLines(text string) []LyricsLine {
	return AnalyzeLyrics(text).Rows
}
