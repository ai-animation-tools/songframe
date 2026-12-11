package scenesave

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTextsMatchFrontend — причины и ошибки сохранения совпадают со словарями
// frontend/src/shared/texts (scenarioTexts.main, productionTexts): у текстов с подстановкой
// сверяются неизменные части шаблона.
func TestTextsMatchFrontend(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "frontend", "src", "shared", "texts", "*.ts"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("словари текстов не найдены: %v", err)
	}
	var dictionary strings.Builder
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dictionary.Write(data)
	}
	texts := []string{
		textImpactNewShot, textImpactStaging, textImpactViewpoint, textImpactViewpointMixed, textImpactBounds,
		textImpactInitialState, textImpactStateLinkChanged, textImpactGlobalRules, textImpactVisual, textImpactDirection, textInvalidSaveMode,
	}
	// Подстановка заменяется маркером: части шаблона вокруг неё должны быть в словаре.
	for _, template := range []func(string) string{textImpactInherited, textImpactStateLink, textImpactDerived, textStatusCorrupt, textImpactCastState} {
		texts = append(texts, strings.Split(template("\x00"), "\x00")...)
	}
	for _, text := range texts {
		if text != "" && !strings.Contains(dictionary.String(), text) {
			t.Errorf("текста %q нет в frontend/src/shared/texts", text)
		}
	}
}
