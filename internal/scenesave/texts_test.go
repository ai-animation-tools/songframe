package scenesave

import (
	"testing"

	"songframe/internal/texttest"
)

// TestTextsMatchFrontend связывает причину с ключом, включая две разные подписи точки съёмки.
// Выбор причины по изменениям плана проверяет TestSceneSaveImpactIndependentReasons.
func TestTextsMatchFrontend(t *testing.T) {
	texttest.Check(t, texttest.Read(t, "scenario.ts", "scenarioTexts.main"), map[string]string{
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
	})
	texttest.Check(t, texttest.Read(t, "production.ts", "productionTexts.main.acceptance"), map[string]string{
		"productionStatusCorrupt": textStatusCorrupt("${path}"),
	})
}
