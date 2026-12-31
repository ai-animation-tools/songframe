package productionworkflow

import (
	"slices"
	"strings"

	"songframe/internal/mediaapi"
	"songframe/internal/providers"
)

// sheetAvailability не запрашивает сеть при открытии плана. До первого снимка
// можно показать модель режима, доступ аккаунта проверит подготовка запроса.
func sheetAvailability(media *providers.PaidMedia, project string) (model, reason string) {
	rules := media.Paid.Rules.Video
	if caps, known := media.LocalCapabilities(project); known {
		return sheetCatalogModel(rules, caps)
	}
	return strings.Join(rules.Sheet.Models, ", "), ""
}

func sheetCatalogModel(rules *mediaapi.VideoRules, caps mediaapi.Capabilities) (model, reason string) {
	if !caps.Available {
		return "", providers.TextCapabilitiesUnavailableWith(providers.Title(caps.Provider, caps.Provider), caps.Problems)
	}
	for _, id := range rules.Sheet.Models {
		if slices.ContainsFunc(caps.Models, func(m mediaapi.Model) bool { return m.Command == rules.Command && m.ID == id }) {
			return id, ""
		}
	}
	return "", "Для съёмки по листу нужна модель " + strings.Join(rules.Sheet.Models, ", ") + ". Она недоступна в каталоге текущего подключения."
}
