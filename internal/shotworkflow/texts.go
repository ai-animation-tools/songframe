package shotworkflow

import (
	"strconv"
	"strings"

	"songframe/internal/plural"
	"songframe/internal/toolrt"
)

// textPromptOverLimit — отказ утвердить видеопромпт длиннее предела провайдера; тот же смысл
// показывает плашка шага «Видеопромпт» (productionTexts.promptLimit).
func textPromptOverLimit(chars, limit int) string {
	return "Промпт длиннее предела провайдера: " + strconv.Itoa(chars) + " " + plural.Word(chars, "символ", "символа", "символов") +
		" при пределе " + strconv.Itoa(limit) + ". Верните его на доработку."
}

// textPromptVariantMissing — отказ утвердить вариант видеопромпта, которого у попытки нет
// (например, перевод у своего промпта).
func textPromptVariantMissing(variant string) string {
	if variant == "translation" {
		return "У видеопромпта попытки нет перевода."
	}
	return "У видеопромпта попытки нет оригинала."
}

// refusalReason различает отказы до изменения попытки. Внешний инструмент по-прежнему
// передаёт только сообщение ValueError, а выбор причины не зависит от его языка.
type refusalReason uint8

const (
	noteOnApprovedFrame refusalReason = iota + 1
	restoreLocked
	replacementLocked
	sameFrameFile
	frameNotApproved
	variantChanged
	shotAlreadyQueued
	promptNoteRequired
	promptStageLocked
	promptNotApproved
	requestNotLonger
	conflictingFrameModes
	noReferences
	unapprovedReferences
)

// refusal сохраняет причину и данные сообщения (номер опоры, план, этап или перечень ID).
// Через Unwrap общий обработчик инструментов видит исходный класс исключения.
type refusal struct {
	*toolrt.Exception
	reason   refusalReason
	subjects []string
}

func (r *refusal) Unwrap() error { return r.Exception }

// refuse оформляет отказ в одном месте, в том числе когда к нему ведут разные проверки.
func refuse(reason refusalReason, subjects ...string) error {
	subject := strings.Join(subjects, ", ")
	var message string
	switch reason {
	case noteOnApprovedFrame:
		message = subject + ": опора уже утверждена; замечание задаётся возвратом на доработку."
	case restoreLocked, replacementLocked:
		what := "прежний вариант опоры в этой попытке не вернуть"
		if reason == replacementLocked {
			what = "утверждённую опору в этой попытке не заменить"
		}
		message = "Видеопромпт уже утверждён или запрос подготовлен: " + what + "; создайте исправленную попытку."
	case sameFrameFile:
		message = subject + ": этот файл уже стоит опорой."
	case frameNotApproved:
		message = subject + ": опора не утверждена; свой файл ставится кнопкой «Свой файл» её карточки."
	case variantChanged:
		message = subject + ": файл прежнего варианта изменён после сохранения."
	case shotAlreadyQueued:
		message = "Пакет " + subject + " уже есть в очереди; сначала прочитайте и решите его судьбу."
	case promptNoteRequired:
		message = "Для возврата видеопромпта на доработку нужно замечание."
	case promptStageLocked:
		message = "На этапе " + subject + " видеопромпт вернуть нельзя: запрос уже отправлен или пакет в очереди; исправленный промпт делается в новой попытке."
	case promptNotApproved:
		message = "Видеопромпт не утверждён: доработка задаётся ответом revise на его вопрос."
	case requestNotLonger:
		message = "Длительность запроса должна быть строго больше монтажного окна по правилу проекта."
	case conflictingFrameModes:
		message = "У плана без опор нет промежуточных опор и других режимов опор."
	case noReferences, unapprovedReferences:
		list := "план референсов пуст"
		if reason == unapprovedReferences {
			list = subject
		}
		message = "Сначала примите все референсы: " + list
	}
	return &refusal{toolrt.New(toolrt.ValueError, message), reason, subjects}
}
