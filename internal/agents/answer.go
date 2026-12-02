package agents

import (
	"strings"

	"songframe/internal/dynvalue"
)

// AnswerJSON — текст финального ответа агента для разбора JSON. Задания просят один JSON без Markdown, но
// модель по привычке оборачивает его в блок кода; такой ответ разбирается так же строго, как голый JSON.
// Если весь ответ после обрезки пробелов — ровно один блок кода с языком json (без учёта регистра) или без языка,
// возвращается его содержимое. Иначе — ответ без изменений: JSON внутри текста с пояснениями не ищется,
// чтобы приложение не угадывало, какая часть ответа — предложение. Обычный текст отказа тоже не меняется.
func AnswerJSON(text string) string {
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
