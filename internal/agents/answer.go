package agents

import (
	"fmt"
	"strings"

	"songframe/internal/dynvalue"
)

// AnswerJSON — текст финального ответа агента для разбора JSON. Задания просят один JSON без Markdown, но
// модель по привычке оборачивает его в блок кода; такой ответ разбирается так же строго, как голый JSON.
// Если весь ответ после обрезки пробелов — ровно один блок кода с языком json (без учёта регистра) или без языка,
// берётся его содержимое. Иначе — ответ без изменений: JSON внутри текста с пояснениями не ищется,
// чтобы приложение не угадывало, какая часть ответа — предложение. Обычный текст отказа тоже не меняется.
//
// Вторая привычка модели — настоящие переводы строк (и другие управляющие символы) внутри строковых
// значений длинного текста вместо \n. Строгий JSON их запрещает, а смысл ответа однозначен: вне строк
// такие символы — обычные пробелы. Поэтому они экранируются только внутри строковых литералов, и только
// если после этого ответ разбирается как JSON; иначе ответ возвращается как был, чтобы показ испорченного
// ответа пользователю не менялся. Дальнейшие проверки ответа прежние и строгие.
func AnswerJSON(text string) string {
	body := unwrapFence(text)
	if escaped, changed := escapeStringControls(body); changed {
		if _, err := dynvalue.Parse([]byte(escaped)); err == nil {
			return escaped
		}
	}
	return body
}

// unwrapFence — содержимое единственного блока кода json или без языка, занимающего весь ответ; иначе text.
func unwrapFence(text string) string {
	trimmed := dynvalue.Trim(text)
	const fence = "```"
	if !strings.HasPrefix(trimmed, fence) || !strings.HasSuffix(trimmed, fence) {
		return text
	}
	newline := strings.IndexByte(trimmed, '\n')
	if newline < 0 || newline+1 > len(trimmed)-len(fence) {
		return text
	}
	if info := dynvalue.Trim(trimmed[len(fence):newline]); info != "" && !strings.EqualFold(info, "json") {
		return text
	}
	body := trimmed[newline+1 : len(trimmed)-len(fence)]
	// Закрывающая черта — на своей строке, внутри нет второй: иначе это не один блок.
	if !strings.HasSuffix(body, "\n") || strings.Contains(body, fence) {
		return text
	}
	return body
}

// escapeStringControls — text, в котором управляющие символы U+0000–U+001F внутри строковых литералов JSON
// заменены escape-последовательностями (\n, \r, \t, иначе \u00XX); changed — была ли замена. Строки
// отслеживаются по кавычкам с учётом обратной косой черты; текст, который не начинается с { или [,
// не меняется: это не JSON-документ.
func escapeStringControls(text string) (string, bool) {
	trimmed := dynvalue.Trim(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return text, false
	}
	var out strings.Builder
	inString, escaped, changed := false, false, false
	for index := 0; index < len(text); index++ {
		char := text[index]
		switch {
		case !inString:
			inString = char == '"'
		case escaped:
			escaped = false
		case char == '\\':
			escaped = true
		case char == '"':
			inString = false
		case char < 0x20:
			changed = true
			switch char {
			case '\n':
				out.WriteString(`\n`)
			case '\r':
				out.WriteString(`\r`)
			case '\t':
				out.WriteString(`\t`)
			default:
				fmt.Fprintf(&out, `\u%04x`, char)
			}
			continue
		}
		out.WriteByte(char)
	}
	if !changed {
		return text, false
	}
	return out.String(), true
}
