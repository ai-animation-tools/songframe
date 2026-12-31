package providers

import (
	"regexp"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/resources"
)

// GuideHeading — заголовок раздела документа провайдера, который входит в промпт агента.
const GuideHeading = "## Указания агенту"

var nextSection = regexp.MustCompile(`\n## `)

// Guide — раздел «Указания агенту» документа выбранного провайдера вида
// медиа kind (image, video) с заголовком для промпта задания. Особенности конкретного сервиса
// агент получает только для провайдера, выбранного в проекте. false — провайдер не выбран, не
// поддерживает вид медиа или у его документа нет раздела. Документы встроены в бинарник
// (resources.ProviderDoc).
func Guide(kind string, provider any) (string, bool) {
	return guideSection(kind, provider, GuideHeading)
}

// SheetGuide исключает инструкции о последовательности опор и отдельных входах.
func SheetGuide(provider any) (string, bool) {
	return guideSection(mediaproviders.Video, provider, "## Указания агенту по листу")
}

func guideSection(kind string, provider any, heading string) (string, bool) {
	id, ok := mediaproviders.Normalize(provider)
	if !ok || !mediaproviders.Supports(id, kind) {
		return "", false
	}
	info, _ := mediaproviders.Lookup(id)
	if info.GuideID != "" {
		id, info.Title = info.GuideID, info.GuideTitle
	}
	data, err := resources.ProviderDoc(kind, id)
	if err != nil {
		return "", false
	}
	document := strings.ReplaceAll(string(data), "\r\n", "\n")
	start := strings.Index(document, "\n"+heading+"\n")
	if start < 0 {
		return "", false
	}
	body := document[start+len(heading)+2:]
	if end := nextSection.FindStringIndex(body); end != nil {
		body = body[:end[0]]
	}
	section := dynvalue.Trim(body)
	if section == "" {
		return "", false
	}
	label := "изображений"
	if kind == mediaproviders.Video {
		label = "видео"
	}
	return "## Указания провайдера " + label + ": " + info.Title + "\n\n" + section, true
}
