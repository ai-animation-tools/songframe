package scenario

import "songframe/internal/dynvalue"

// Сообщения scenarioTexts.main (frontend/src/shared/texts) для просмотра и сохранения сценария.
// Они показываются пользователю дословно и входят в отказ сохранения.
const (
	textDamagedCast             = "plan/cast.json повреждён."
	textPartsRequired           = "Сценарий: нужна хотя бы одна часть песни."
	textPartsInvalidDoc         = "Сценарий: нужны schema_version 1, логлайн и список частей."
	textPartsInvalidPart        = "Сценарий: неверная структура части песни."
	textBriefStateUnsetPrefix   = "Состояние не задано"
	textBriefTitleBefore        = "Состояние на первый кадр"
	textBriefTitleAfter         = "Состояние на последний кадр"
	textBriefChecklistTitle     = "Проверить по кадру:"
	textBriefStateUnsetSentence = ": в кастинге нет начального состояния, а в планах нет изменений."
)

func textDamagedDocument(label string) string { return label + " повреждён." }
func textPartCodeLatin(title string) string {
	return "Часть «" + title + "»: код латиницей."
}
func textDuplicatePartCode(id string) string {
	return "Код части повторяется: " + id + "."
}
func textPartTitleMissing(id string) string { return "Часть " + id + ": нет названия." }
func textPartStartMismatch(id, start, previousEnd string) string {
	return "Часть " + id + ": начало " + start + " не стыкуется с " + previousEnd + "."
}
func textPartEndsBeforeStart(id string) string {
	return "Часть " + id + ": конец раньше начала."
}
func textPartsDurationMismatch(end, duration string) string {
	return "Части заканчиваются на " + end + ", а трек длится " + duration + "."
}
func textShotCodeInvalid(shot string) string {
	return shot + ": код плана вида M01 или M23.5."
}
func textDuplicateShotCode(shot string) string { return shot + ": код повторяется." }
func textShotFramesInteger(shot string) string {
	return shot + ": границы в кадрах должны быть целыми."
}
func textShotEndsBeforeStart(shot string) string {
	return shot + ": конец раньше начала."
}
func textShotStartMismatch(shot, start, previousEnd string) string {
	return shot + ": начало " + start + " не совпадает с концом предыдущего плана " + previousEnd + "."
}
func textShotUnknownPart(shot, part string) string {
	return shot + ": неизвестная часть " + part + "."
}

// TextShotCameraMissing называет план без описания камеры.
func TextShotCameraMissing(shot string) string {
	return shot + ": не заполнена камера."
}
func textShotActionMissing(shot string) string {
	return shot + ": не заполнено действие."
}

// TextShotUnknownReference называет отсутствующий ключ карты для плана.
func TextShotUnknownReference(shot, reference string) string {
	return shot + ": неизвестный референс " + reference + "."
}

// TextShotPrimaryReferenceMissing объясняет отсутствие главного референса карточки.
func TextShotPrimaryReferenceMissing(shot string) string {
	return shot + ": главный референс карточки не объявлен."
}

// textRegistryRequiresScenes — сценарий другой схемы, частоты кадров или без списка планов.
func textRegistryRequiresScenes(fps float64) string {
	rate := "24, 25 или 30"
	if fps != 0 {
		rate = dynvalue.ToString(fps)
	}
	return textRegistryRate(rate)
}

// textRegistryRate получает частоту или список допустимых значений для пояснения ошибки.
func textRegistryRate(rate string) string {
	return "Сценарий: нужны schema_version 1, fps " + rate + " и список планов."
}

func textRegistryDurationMismatch(end, duration string) string {
	return "Монтажный конец " + end + " с расходится с концом песни " + duration + "."
}
func textDerivedInvalidShape(shot string) string {
	return shot + `: derived_from должен быть объектом {"shot": "Mxx"}.`
}

// TextDerivedSelfReference объясняет отказ при ссылке плана на самого себя.
func TextDerivedSelfReference(shot string) string {
	return shot + ": derived_from не может ссылаться на сам план."
}
func textDerivedUnknownSource(shot, source string) string {
	return shot + ": derived_from ссылается на неизвестный план " + source + "."
}
func textDerivedChainedSource(shot, source string) string {
	return shot + ": источник " + source + " сам собирается из другого плана; укажите исходный план."
}
func textBriefShotMissing(shot string) string {
	return shot + ": плана нет в сценарии."
}
func textStaticShotInvalid(shot string) string {
	return shot + ": static_shot должен быть true или false."
}
func textStaticShotLipsync(shot string) string {
	return shot + ": план из опор собирается без генерации видео и не сочетается с липсинком; снимите одну из галочек."
}
func textStaticShotDerived(shot string) string {
	return shot + ": производный план собирается из клипа другого плана, его нельзя собрать из опор."
}
