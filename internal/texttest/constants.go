package texttest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// Constants собирает именованные строки из texts.go текущего пакета.
// Новое сообщение тоже должно пройти сверку, даже если его забыли добавить в тест.
func Constants(t testing.TB) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "texts.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	messages := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, expr := range spec.Values {
			literal, ok := expr.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				continue
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			messages[spec.Names[i].Name] = value
		}
		return false
	})
	return messages
}

// Key переводит обычное имя Go в ключ словаря (textCheckFailed → checkFailed).
// Исключения из соглашения задаёт тест конкретного пакета.
func Key(name string) string {
	name = strings.TrimPrefix(name, "text")
	return strings.ToLower(name[:1]) + name[1:]
}
