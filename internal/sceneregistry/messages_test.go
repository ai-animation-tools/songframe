package sceneregistry

import (
	"fmt"

	"songframe/internal/castregistry"
)

// RegistryMessages связывает причины с текстами проверок. Параметры, включая
// порядок полей и цепочку планов, задаёт эталон независимо от результата вызова.
var RegistryMessages = map[string]string{
	"entityKind":     "${id}" + castregistry.TextEntityKind,
	"entityName":     "${id}" + castregistry.TextEntityName,
	"entityObject":   castregistry.TextEntityNotObject,
	"entityID":       castregistry.TextEntityWithoutID,
	"imagePath":      "${id}" + castregistry.TextImagePath,
	"initialState":   "${id}" + castregistry.TextInitialState,
	"singleWorld":    castregistry.TextWorldNotSingle,
	"manifest":       castregistry.TextManifestDamaged,
	"referenceID":    castregistry.TextReferenceNoID,
	"description":    fmt.Sprintf(castregistry.TextReferenceDescription, "${id}"),
	"schema":         textSchema,
	"window":         fmt.Sprintf(textWindow, "${shot}"),
	"reference":      fmt.Sprintf(textReference, "${shot}"),
	"end":            textEnd,
	"derivedFormat":  "${shot}: " + DerivedMessages["derivedFormatProblem"],
	"derivedSelf":    "${shot}: " + DerivedMessages["derivedSelfProblem"],
	"derivedUnknown": "${shot}: " + DerivedMessages["derivedUnknownProblem"],
	"derivedChain":   "${shot}: " + DerivedMessages["derivedChainProblem"],
	"delta":          fmt.Sprintf(textDelta, "${shot}"),
	"entity":         fmt.Sprintf(textEntity, "${shot}"),
	"property":       fmt.Sprintf(textProperty, "${shot}"),
	"cycle":          fmt.Sprintf(textCycle, "${chain}"),
	"unknownSource":  fmt.Sprintf(textUnknownSource, "${shot}"),
	"stateFields":    fmt.Sprintf(textStateFields, "${shot}"),
	"stateLink":      fmt.Sprintf(textStateLink, "${shot}"),
	"statePhase":     fmt.Sprintf(textStatePhase, "${shot}"),
	"changeKeys":     fmt.Sprintf(textChangeKeys, "${shot}"),
	"sameChanges":    fmt.Sprintf(textSameChanges, "${shot}"),
	"projectName":    textProjectName,
	"animaticName":   textAnimaticName,
	"instructions":   textInstructions,
	"generation":     textGeneration,
	"blocks":         textBlocks,
	"kind":           textKind,
	"missingBlock":   fmt.Sprintf(textMissingBlock, "${kind}"),
	"invalidBlock":   fmt.Sprintf(textInvalidBlock, "${kind}"),
	"required":       fmt.Sprintf(textRequired, "${kind}", "${fields}"),
	"duration":       fmt.Sprintf(textDuration, "${rules}"),
	"setting":        fmt.Sprintf(textSetting, "${kind}", "${field}"),
	"ratio":          textRatio,
	"selected":       fmt.Sprintf(textSelected, "${kind}"),
	"options":        fmt.Sprintf(textOptions, "${kind}"),
	"outputs":        textOutputs,
	"readStatus":     fmt.Sprintf(textReadStatus, "${path}", "${detail}"),
	"statusObject":   fmt.Sprintf(textStatusObject, "${path}"),
	"entry":          fmt.Sprintf(textEntry, "${path}", "${shot}"),
	"digest":         fmt.Sprintf(textDigest, "${shot}", "${value}"),
	"shots":          fmt.Sprintf(textShots, "${path}"),
}

// DerivedMessages — сообщения списка нарушений. Код плана в нём передаётся
// отдельно, а в исключении Validate стоит перед сообщением.
var DerivedMessages = map[string]string{
	"derivedFormatProblem":  DerivedFormat,
	"derivedSelfProblem":    textDerivedSelf,
	"derivedUnknownProblem": fmt.Sprintf(textDerivedUnknown, "${source}"),
	"derivedChainProblem":   fmt.Sprintf(textDerivedChain, "${source}"),
}
