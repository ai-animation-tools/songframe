package continuitybrief

import (
	"songframe/internal/toolrt"
	"strings"
	"unicode"
)

// unicodeLower — строчные буквы подписи: простые соответствия Unicode, безусловное правило
// SpecialCasing для «İ» (i и точка сверху) и условная конечная сигма (Σ в конце слова — ς).
// Одиночные суррогаты остаются как есть.
func unicodeLower(text string) string {
	runes := toolrt.Runes(text)
	var builder strings.Builder
	for index, r := range runes {
		switch {
		case r >= 0xD800 && r <= 0xDFFF:
			builder.WriteString(toolrt.FromRunes([]rune{r}))
		case r == 0x0130:
			builder.WriteString("i̇")
		case r == 0x03A3 && finalSigma(runes, index):
			builder.WriteRune(0x03C2)
		default:
			builder.WriteRune(unicode.ToLower(r))
		}
	}
	return builder.String()
}

// finalSigma — условие Final_Sigma: перед сигмой (через пропускаемые символы) есть буква с
// регистром, а после неё — нет.
func finalSigma(runes []rune, index int) bool {
	cased := func(r rune) bool { return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) }
	ignorable := func(r rune) bool {
		return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) || strings.ContainsRune("'.:^`·’", r)
	}
	before := false
	for position := index - 1; position >= 0; position-- {
		if ignorable(runes[position]) {
			continue
		}
		before = cased(runes[position])
		break
	}
	if !before {
		return false
	}
	for position := index + 1; position < len(runes); position++ {
		if ignorable(runes[position]) {
			continue
		}
		return !cased(runes[position])
	}
	return true
}
