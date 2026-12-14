package scenesave

import (
	"testing"

	"songframe/internal/texttest"
)

// impactMessages задаёт шаблоны для оценки и для независимой сверки с интерфейсом.
func impactMessages() map[string]string {
	return map[string]string{
		"impactNewShot":          textImpactNewShot,
		"impactStagingChanged":   textImpactStaging,
		"impactViewpointOnly":    textImpactViewpoint,
		"impactViewpoint":        textImpactViewpointMixed,
		"impactBoundsChanged":    textImpactBounds,
		"impactInheritedState":   textImpactInherited("${source}"),
		"impactStateLink":        textImpactStateLink("${source}"),
		"impactStateLinkChanged": textImpactStateLinkChanged,
		"impactInitialState":     textImpactInitialState,
		"impactCastInitialState": textImpactCastState("${names}"),
		"impactGlobalRules":      textImpactGlobalRules,
		"impactVisualRules":      textImpactVisual,
		"impactPartDirection":    textImpactDirection,
		"impactDerivedSource":    textImpactDerived("${source}"),
		"invalidSaveMode":        textInvalidSaveMode,
	}
}

// TestTextsMatchFrontend связывает причину с ключом, включая две разные подписи точки съёмки.
// Выбор причины по изменениям плана проверяет TestSceneSaveImpactIndependentReasons.
func TestTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "scenario.ts", "scenarioTexts.main"), impactMessages())
	texttest.Check(t, texttest.Read(t, "production.ts", "productionTexts.main.acceptance"), map[string]string{
		"productionStatusCorrupt": textStatusCorrupt("${path}"),
	})
}
