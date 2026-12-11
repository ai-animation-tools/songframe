package productionworkflow

import (
	"fmt"
	"strings"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
)

// Тексты прохода агента производства: подготовка, проверка предложения и его применение. Они
// уходят в ошибки Wails и в записи предложений и зафиксированы эталонами
// testdata/golden/production-workflow*, поэтому меняются только вместе с поведением.
const (
	textCastDamaged                 = "Не удалось прочитать кастинг plan/cast.json или описания исходников. Исправьте повреждённый документ перед подготовкой предложения; прежние файлы сохранены."
	textSceneChangedReason          = "постановка плана изменилась после подготовки попытки: оставьте попытку для текущей постановки, доработайте описание или подготовьте новую попытку"
	textPackageFolderRequired       = "Выберите отдельный пакет в plan/batches или plan/awaiting."
	textShotIDRequired              = "Укажите один явный ID плана Mxx."
	textSceneRegistryInvalid        = "Нет корректного plan/scenes.json."
	textShotWindowInvalid           = "Неверное кадровое окно плана."
	textVideoSettingsIncomplete     = "Заполните настройки генерации видео"
	textPackageMissingOrWrongShot   = "Пакет отсутствует или относится к другому плану."
	textJobInterrupted              = "Задание прервано; подготовьте новое предложение."
	textJobCancelled                = "Подготовка остановлена; при необходимости подготовьте новое предложение."
	textProposalIncomplete          = "Агент не завершил подготовку предложения."
	textAgentRefused                = "Агент отказался подготовить предложение. Возможно, в сценарии есть противоречия."
	textBlockedInvalid              = "Агент отказался, но список противоречий не соответствует форме: нужны причина и противоречия с полем состояния (кадр, сущность и свойство кастинга) или полем постановки."
	textFixUnavailable              = "Исправлять нечего: отказ уже отклонён, заменён или не содержит исправлений сценария."
	textOperationBusy               = "идёт задание агента или операция попытки"
	textResolveProposalFirst        = "сначала примените или отклоните текущее предложение"
	textResolvePackageQuestionFirst = "сначала ответьте на вопрос согласования на шаге плана"
	textResolveImageFirst           = "сначала завершите согласование или получение изображения"
	textApproveScenarioFirst        = "сценарий не утверждён в приложении: утвердите кастинг, части и планы на странице «Сценарий»"
	textAcceptedDescriptionFrames   = "нужна выбранная попытка с принятым описанием и опорами"
	textSentAttemptNeedsRetry       = "попытка уже отправлена: дальше только повтор или возврат с замечанием"
	textSpeechRequiredHint          = "речевой план: сначала подготовьте WAV речи в блоке «Речь»"
	textFramesAcceptedPromptNext    = "опоры приняты, видеопромпт готовится этой кнопкой после принятия описания"
	textCreateAndAcceptFramesFirst  = "сначала создайте и примите опоры"
	textApplyAndAcceptDescription   = "сначала примените и примите описание плана"
	textAcceptedDescriptionRequired = "нужна выбранная попытка с принятым описанием"
	textAttemptAlreadySent          = "попытка уже отправлена"
	textFramesAlreadyAccepted       = "опоры уже приняты"
	textFramePlanMissing            = "в попытке нет плана опор: примените описание с промптами опор"
	textAcceptDescriptionFirst      = "сначала примите описание плана"
	textStartParametersInvalid      = "Неверные параметры подготовки производства."
	textRetryParametersInvalid      = "Параметры повтора предложения повреждены. Исходная запись сохранена."
	textCurrentImageUnresolved      = "Сначала завершите согласование или получение текущего изображения. Новая отправка автоматически не создаётся."
	textWaitForJob                  = "Дождитесь завершения текущего задания."
	textResolveProposalFirstError   = "Сначала примените или отклоните текущее предложение."
	textOwnVideoNoAgent             = "У попытки своего видео нет описания, опор и промпта: начните новую попытку."
	textOwnVideoUnavailable         = "Способ «вручную вне приложения» недоступен: своё видео поставить нельзя."
	textScenarioAndSettingsRequired = "Сначала утвердите актуальный сценарий и настройки генерации."
	textPackageUnavailable          = "Выберите доступную попытку."
	textResolveQuestionFirst        = "Сначала ответьте на текущий вопрос согласования."
	textDescriptionOrFramesReview   = "На этом этапе требуется согласование описания или опор."
	textStageUnavailable            = "Запрошенный этап ещё не доступен."
	textContinuityFailed            = "Не удалось получить врезку непрерывности."
	textProviderCapabilitiesMissing = "Выбранный провайдер видео не объявляет возможности."
	textInputsChangedDuringPrep     = "Входные материалы изменились во время подготовки задания."
	textDiscardUnavailable          = "Предложение недоступно для отклонения; выполняющееся задание сначала отмените."
	textProposalDiscarded           = "Предложение отклонено пользователем."
	textApplyAnswerInvalid          = "Ответ при применении — принять текст или доработать его с замечанием."
	textApplyAnswerUnavailable      = "Ответить сразу при применении можно только на описание и видеопромпт."
	// TextDescriptionAndFramePlanRequired — messages.descriptionAndFramePlanRequired: GenerateFrames
	// и ImportFrames без утверждённого описания и плана опор.
	TextDescriptionAndFramePlanRequired = "Сначала утвердите описание и план опор."
	// TextApplyUnavailable — applyUnavailable: Apply возможен только для завершённого актуального
	// предложения.
	TextApplyUnavailable = "Применимо только завершённое актуальное предложение."
)

// Тексты проверки ответа агента (productionTexts.main.proposal).
const (
	textUnknownFields                 = "Ответ содержит неизвестные поля."
	textPathRequired                  = "Нужен путь файла."
	textParentMissing                 = "Не найден родитель пути."
	textDurationPositiveInteger       = "Длительность запроса должна быть положительным целым числом секунд."
	textFrameImageRequired            = "Добавьте изображение хотя бы для одной опоры."
	textFrameCandidateInvalid         = "Неверный кандидат опоры."
	textFrameCandidateOrderInvalid    = "Кандидаты должны относиться к неутверждённым опорам плана, без повторов и в порядке плана; нужен абсолютный путь изображения."
	textProposalVersionOrStage        = "Неверная версия или этап предложения."
	textDescriptionInvalid            = "Описание требует текст, длительность и от 1 до 20 опор."
	textManualNoRequest               = "Видео этого плана создаётся вне приложения: вместо запроса соберите пакет для ручной генерации."
	textManualPackageReady            = "Пакет для ручной генерации уже собран."
	textManualPromptRequired          = "Сначала утвердите видеопромпт."
	textManualSpeechRequired          = "Сначала подготовьте WAV в блоке «Речь»."
	textManualUnavailable             = "Пакет для ручной генерации сейчас собрать нельзя."
	textManualSpeechRole              = "Срез речи"
	textMethodSingleFrame             = "Речевой план у провайдера без липсинка всегда создаётся вручную вне приложения."
	textMethodProjectManual           = "Видео всех планов проекта создаётся вручную вне приложения: так выбрано в настройках проекта."
	textMethodRequestReady            = "Запрос или пакет уже подготовлен: чтобы сменить способ, верните видеопромпт на доработку."
	textManualKeyframeCount           = "Видео этого плана создаётся вне приложения по одной опоре: другое число опор выбрать нельзя."
	textStaticStateTime               = "У плана из опор K01 начинается на 0 с, а каждое следующее состояние — внутри окна плана."
	textStaticNoVideoStage            = "У плана из опор нет видеопромпта и запроса видео: он собирается на шаге «Сборка»."
	textManualSingleFrame             = "Видео этого плана создаётся вне приложения: в описании должна быть ровно одна опора K01 на начале плана."
	textFrameStructureInvalid         = "Неверная структура опоры."
	textFramePlanInvalid              = "Неверные ID, роли, порядок, промпт или референсы опор."
	textFrameBoundariesInvalid        = "Первая опора должна быть на 0, последняя — на границе запроса."
	textFrameCopyInvalid              = "Копия опоры (copyOf) должна ссылаться на более раннюю опору, которая сама не копия, или на кадр принятого плана из continuityFrames и не иметь своего промпта и референсов."
	textVideoPromptRequired           = "Нужен непустой видеопромпт."
	textVideoPromptTranslationInvalid = "Перевод видеопромпта должен быть непустым текстом."
	textProviderUnspecified           = "не указан"
	// textProposalNotJSON — ответ, который не разбирается как JSON: русский текст вместо сообщения
	// разборщика (осознанное отличие, записанное в README эталонов); распознанный отказ текстом
	// заменяется на textAgentRefused.
	textProposalNotJSON = "Ответ агента не является JSON-документом предложения."
)

// Тексты истории image-попыток пакета (productionTexts.main.apply), нужные проверке оплаты.
const (
	textWorkflowCorrupt              = "Повреждён workflow рабочего пакета."
	textActiveImageHistoryMissing    = "Активная image-попытка отсутствует в истории."
	textImageHistoryCorrupt          = "Повреждена история запросов изображений."
	textImageHistoryEntryInvalid     = "Неверная запись истории image-попытки."
	textImageFolderUnavailable       = "Папка image-попытки недоступна внутри пакета."
	textImageFoldersOverlap          = "Папки image-попыток пересекаются."
	textImageReplacesVideoRequest    = "Image-попытка не должна заменять video request_dir."
	textImageHashOrKindMismatch      = "SHA или kind защищённой image-попытки не совпадает с историей."
	textImageContainsVideoOrPaidRequ = "Image-попытка содержит видео или вложенную неизвестную оплату."
)

// Тексты применения предложения (productionTexts.main.workflow) и журнала замены пакета
// (productionTexts.main.apply).
const (
	textScenarioApprovalStale          = "Утверждение сценария устарело."
	textProposalImagesChanged          = "Изображения предложения изменились."
	textProposalStale                  = "Предложение устарело: изменились материалы или пакет."
	textWorkflowNotCreated             = "Инструмент не создал workflow.json."
	textWorkflowFrameInvalid           = "Неверная опора в workflow."
	textAcceptedFramesChanged          = "Утверждённые опоры изменились."
	textWorkflowMissing                = "Отсутствует workflow.json."
	textFrameOrPromptApprovalStale     = "Утверждение опор или промпта устарело."
	textSpeechInputRequired            = "Речевой план: запрос должен передавать подготовленный WAV из блока «Речь» звуковым входом модели."
	textApplyPackageFolderRequired     = "Нужен отдельный рабочий пакет внутри plan/batches или plan/awaiting."
	textImageContainsLink              = "Защищённая image-попытка содержит ссылку вместо локального файла."
	textImageFileTypeUnknown           = "Защищённая image-попытка содержит неизвестный тип файла."
	textProtectedImageHistoryChanged   = "История защищённых image-попыток изменилась."
	textProtectedImageChanged          = "Защищённая image-попытка или её оригиналы изменились; автоматическое восстановление остановлено."
	textPackageContainsPaidRequest     = "Пакет содержит видео или неизвестную платную попытку; резерв сохранён."
	textApplyProjectUnavailable        = "Проект недоступен по прежнему пути; резерв сохранён."
	textApplyBackupMissing             = "Отсутствует резерв рабочего пакета."
	textApplyPaidBackupBlocksRecovery  = "Резерв содержит платную попытку; автоматическое восстановление остановлено."
	textApplyPaidVideoRequiresRetry    = "После платной отправки видео или неизвестного запроса нужна новая попытка с retry_of."
	textApplyResolveImageAttemptFirst  = "Сначала завершите image-попытку и выберите опору."
	textApplyPreviousUnrecovered       = "Предыдущее применение не восстановлено. Перезапустите приложение."
	textRecoveryRecordInvalid          = "Неверная запись восстановления."
	textProtectedImagesSnapshotInvalid = "Неверный снимок защищённых image-попыток."
	textRecoveryPathMismatch           = "Путь восстановления не совпадает с журналом."
	textRetryFramesUnavailable         = "Новая попытка с теми же опорами доступна только для попытки с описанием и опорами."
	textRetryFramesInPlace             = "Опору и промпт этой попытки можно вернуть на доработку в ней самой."
	textRetryFramesInFlight            = "Дождитесь завершения отправки и получения видео."
	textRetryFramesNotApproved         = "Не все опоры попытки утверждены или их файлы изменились."
	textRetryFramesBusy                = "План занят: дождитесь завершения задания."
	textRetryFirstFrameUnavailable     = "Снимать только с первой опорой можно из попытки с принятым описанием и не меньше чем двумя опорами."
)

// textToolExitCode — toolExitCode: инструмент завершился без текста ошибки; code nil — null.
// textKeyframeCountMismatch — агент вернул не то число опор, которое выбрал пользователь.
// textFixTouchesAccepted — исправление изменило бы постановку принятых планов ids.
func textFixTouchesAccepted(ids []string) string {
	return "Исправление изменит постановку принятых планов " + strings.Join(ids, ", ") + ": внесите его на странице «Сценарий», где видно, что станет с их производством."
}

func textKeyframeCountMismatch(want, got int) string {
	return fmt.Sprintf("Выбрано опор: %d, а в описании %d. Доработайте описание или выберите другое число опор.", want, got)
}

// textKeyframeCountRange — выбранное число опор вне предела провайдера видео.
// textOwnPromptOverLimit — отказ сохранить свой видеопромпт длиннее предела провайдера: тот же
// предел, что у утверждения промпта (shot_workflow approve-prompt).
func textOwnPromptOverLimit(chars, limit int) string {
	return fmt.Sprintf("Промпт длиннее предела провайдера: символов %d при пределе %d. Сократите его.", chars, limit)
}

func textKeyframeCountRange(limit int) string {
	return fmt.Sprintf("Число опор — от 1 до %d: столько кадров принимает провайдер видео проекта.", limit)
}

func textToolExitCode(tool string, code *int) string {
	text := "null"
	if code != nil {
		text = dynvalue.NumberToString(float64(*code))
	}
	return tool + ": код " + text
}

func textRequestShorterThanSpeech(seconds string) string {
	return "Речевой план: длительность запроса должна быть не меньше длины WAV (" + seconds + " с)."
}

// textChooseVideoProvider — у проекта не выбран платный
// провайдер видео.
func textChooseVideoProvider() string {
	return "Выберите поддерживаемого провайдера видео: " + providerTitles(mediaproviders.Video) + "."
}

func textApplyRecoveryFailed(cause, restoreError string) string {
	return "Применение прервано: " + cause + ". Восстановление не завершено: " + restoreError + ". Резерв сохранён."
}

func textApplyRecoveryAllFailed(errors string) string {
	return "Не удалось восстановить применение производства: " + errors
}

// Подписи «Ждут вашего действия» для непринятого предложения (productionTexts.workflow).
const (
	textAttentionStale   = "предложение агента устарело: отклоните его или подготовьте заново"
	textAttentionReady   = "предложение агента ждёт применения или отклонения"
	textAttentionInvalid = "ответ агента не прошёл проверку: просмотрите и отклоните"
	textAttentionFailed  = "задание агента завершилось ошибкой: просмотрите и отклоните"
)

func textFileUnreadable(path string) string {
	return "Не удалось прочитать файл: " + path
}

func textPackageLink(path string) string { return "Пакет содержит ссылку: " + path }

func textShotMissing(shot string) string {
	return "Плана " + shot + " нет в сценарии."
}

// providerTitles — названия провайдеров вида медиа в порядке реестра
// через « или ».
func providerTitles(kind string) string {
	titles := []string{}
	for _, id := range mediaproviders.IDs() {
		// Способ без сервиса — не провайдер: в перечне сервисов его нет.
		if info, _ := mediaproviders.Lookup(id); mediaproviders.Supports(id, kind) && !info.Manual {
			titles = append(titles, info.Title)
		}
	}
	return strings.Join(titles, " или ")
}

func textVideoSettingsRequired() string {
	return textVideoSettingsIncomplete + " проекта: поддерживается провайдер " + providerTitles(mediaproviders.Video) + "."
}

func textSpeechWindowTooLong(seconds, provider string, max float64) string {
	return "Речевой план: окно плана " + seconds + " с длиннее, чем " + provider + " принимает звук (до " + dynvalue.NumberToString(max) + " с). Разделите план на странице «Сценарий»."
}

func textSpeechLengthOutOfRange(seconds string, min, max float64) string {
	return "речевой план: WAV длится " + seconds + " с, а провайдер принимает звук от " + dynvalue.NumberToString(min) + " до " + dynvalue.NumberToString(max) + " с — обрежьте заново в блоке «Речь»"
}

func textAcceptFrameFirstHint(frame string) string {
	return "сначала утвердите опору " + frame + " или отправьте её на доработку"
}

func textResolveSceneChangedPackageFirst(reason string) string {
	return "Сначала решите судьбу попытки: " + reason + "."
}

func textProviderAudioUnsupported(provider string) string {
	if provider == "" {
		provider = "провайдера"
	}
	return "Модели " + provider + " в этом аккаунте не принимают звуковой вход: точный липсинк по WAV недоступен. Чтобы сделать план без синхронизации губ, снимите отметку «Липсинк» у плана на странице «Сценарий»."
}

func textPathOutsideProject(path string) string {
	return "Путь выходит из проекта: " + path
}

func textLinkOutsideProject(path string) string {
	return "Ссылка ведёт за пределы проекта: " + path
}

func textDurationRuleViolation(seconds float64, rule string, window float64) string {
	return "Длительность " + dynvalue.NumberToString(seconds) + " с нарушает правило " + rule + " для окна " + dynvalue.NumberToString(window) + " с."
}

func textFrameFileRequired(frame any) string {
	return dynvalue.ToString(frame) + ": нужен обычный файл изображения."
}

func textFrameFormatRequired(frame any) string {
	return dynvalue.ToString(frame) + ": требуется PNG, JPEG или WebP."
}

func textSpeechDurationRange(min, max float64) string {
	return "Речевой план: длительность запроса должна быть от " + dynvalue.NumberToString(min) + " до " + dynvalue.NumberToString(max) + " с — столько звука принимает провайдер видео."
}

func textVideoAdapterMissing(provider string) string {
	return "Для провайдера видео " + provider + " не подключён исполнитель запроса."
}

func textInputFlagUnknown(flag, flags string) string {
	return "Неизвестный флаг входа " + flag + "; допустимы input и " + flags + "."
}

func textManualFrameRole(id string) string { return "Опора " + id }

// textMethodPromptOverLimit — утверждённый промпт длиннее предела провайдера: перевести попытку на
// провайдера можно только после сокращения.
func textMethodPromptOverLimit(chars, limit int) string {
	return fmt.Sprintf("Видеопромпт длиннее предела провайдера (длина %d, предел %d): чтобы выбрать провайдера, верните промпт на доработку и сократите его.", chars, limit)
}

// textShotFramesFailed — кадры других планов не извлечены: задание описания идёт без них, причину
// агент получает в continuityFrames.problem.
// textPromptFramesFailed — опоры или кадр предшественника не удалось приложить к заданию
// видеопромпта; агент смотрит их по путям сам.
func textPromptFramesFailed(reason string) string {
	return "Не удалось приложить кадры: " + reason + ". Открой их по путям из attachedFrames."
}

func textShotFramesFailed(reason string) string {
	if reason == "" {
		return "Не удалось извлечь кадры других планов."
	}
	return "Не удалось извлечь кадры других планов: " + reason
}

// textShotFrameUnavailable — опора называет кадр плана, у которого нет принятого монтажа.
func textShotFrameUnavailable(shot string) string {
	return "Опора ссылается на кадр плана " + shot + ", но у него нет принятого видео. Доработайте описание."
}

// textShotFrameFailed — кадр, названный опорой, не удалось извлечь при применении описания.
func textShotFrameFailed(shot, reason string) string {
	if reason == "" {
		return "Не удалось извлечь кадр плана " + shot + "."
	}
	return "Не удалось извлечь кадр плана " + shot + ": " + reason
}

// textShotFrameName — подпись кадра другого плана в задании опор провайдера-агента.
func textShotFrameName(shot, position string) string {
	if position == "first" {
		return "Первый кадр плана " + shot
	}
	return "Последний кадр плана " + shot
}

// Тексты сборки запроса видео приложением (request.go).
const (
	textRequestChangeUnavailable = "Изменить запрос можно, пока он ждёт решения «Отправить»."
	textRequestModelRequired     = "Выберите модель запроса."
	textRequestByApp             = "Запрос готовит приложение: «Подготовить запрос» в шаге «Запрос»."
	textModelNoSpeech            = "Модель не принимает срез речи."
)

// textModelNoFrame — модель без входа для опоры плана с назначением role.
func textModelNoFrame(role string, frames int) string {
	return "Модель не примет опоры плана (" + fmt.Sprint(frames) + "): у неё нет входа «" + role + "»."
}

// textModelDuration — модель не даёт видео длительности описания.
func textModelDuration(duration, allowed string) string {
	if allowed == "" {
		return "Модель не даёт видео длиной " + duration + " с."
	}
	return "Модель не даёт видео длиной " + duration + " с: доступно " + allowed + " с."
}

// textModelResolution — модель не даёт разрешение проекта.
func textModelResolution(value, allowed string) string {
	return "Модель не даёт разрешение проекта " + value + ": доступно " + allowed + "."
}

// textModelAspectRatio — модель не даёт пропорции проекта.
func textModelAspectRatio(value, allowed string) string {
	return "Модель не даёт пропорции проекта " + value + ": доступно " + allowed + "."
}

func textStaticKeyframeCountRange(limit int) string {
	return "Плану из опор нужна базовая опора и, если что-то переключается, опоры-состояния: выберите от 1 до " + fmt.Sprint(limit) + " опор или «авто»."
}

// Снимок вида из камеры для опор (composition.go).
const (
	textCompositionUnavailable = "Снимок вида из камеры недоступен: у плана нет камеры на схеме локации, пакета попытки или опоры создаёт не агент."
	textCompositionStale       = "Снимок вида из камеры устарел: точка съёмки, схема или герои изменились. Дождитесь нового снимка в шаге опор или выключите «Схему композиции»."
	textCompositionInvalid     = "Снимок вида из камеры не сохранён: нужен PNG каждого кадра точки съёмки."
)
