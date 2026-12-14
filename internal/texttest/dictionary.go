// Package texttest сверяет сообщения Go с ключами и подстановками словарей TypeScript в тестах.
package texttest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Read читает непосредственные поля указанного блока. Разбираем только принятые в словарях
// строки, ссылки и однострочные шаблоны, включая перенос после двоеточия или стрелки.
func Read(t testing.TB, file, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "shared", "texts", file))
	if err != nil {
		t.Fatal(err)
	}
	body, indent := "\n"+strings.ReplaceAll(string(data), "\r\n", "\n"), ""
	for i, key := range strings.Split(path, ".") {
		start := indent + key + ": {"
		if i == 0 {
			start = "export const " + key + " = {"
		}
		_, rest, found := strings.Cut(body, "\n"+start+"\n")
		block, _, closed := strings.Cut(rest, "\n"+indent+"}")
		if !found || !closed {
			t.Fatalf("%s: не найден блок %s", file, path)
		}
		body = "\n" + block
		indent += "  "
	}
	fields := regexp.MustCompile(`(?m)^` + indent + `(\w+):\s*(?:\([^\n]*?\) =>\s*)?([^\n]+?),?$`)
	values := map[string]string{}
	for _, match := range fields.FindAllStringSubmatch(body, -1) {
		values[match[1]] = match[2]
	}
	return values
}

// Check сравнивает целую строку по ключу. Для функции передаём в Go саму подстановку
// TypeScript, чтобы проверить одновременно её имя, положение и число вхождений.
func Check(t testing.TB, dictionary, messages map[string]string) {
	t.Helper()
	for key, message := range messages {
		quote := "'"
		if strings.Contains(message, "${") {
			quote = "`"
		}
		if message == "" || dictionary[key] != quote+message+quote {
			t.Errorf("%s: Go %q, TypeScript %q", key, message, dictionary[key])
		}
	}
}
