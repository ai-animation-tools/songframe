package tools_test

import (
	"testing"

	"songframe/internal/golden"
	"songframe/internal/mediaadapters"
	"songframe/internal/tools"
)

// TestProjectChecksGolden сверяет код и оба потока проверок проекта.
// Даже при отказе проверка не должна создавать папку или перезаписывать входы.
func TestProjectChecksGolden(t *testing.T) {
	for _, domain := range []string{"lint-registry", "check-assets", "check-workspace", "shot-status"} {
		for _, c := range golden.Load(t, domain) {
			t.Run(domain+"/"+c.Name, func(t *testing.T) {
				spec := c.ReadValue(t, "case.json")
				// Случай с особенностью провайдера доказывает его адаптер; без адаптера в таблице
				// (провайдер удалён) общий тест не должен ломаться.
				if provider, ok := spec.Value("provider").(string); ok && !mediaadapters.Known(provider) {
					t.Skipf("нет адаптера провайдера %s", provider)
				}
				root := viewsProject(t, c, true)
				result, err := tools.Run(root, c.Call, caseArgs(spec))
				if err != nil {
					t.Fatalf("tools.Run: %v", err)
				}
				checkStreams(t, c.ReadValue(t, "expected.json"), result, root, nil)
			})
		}
	}
}
