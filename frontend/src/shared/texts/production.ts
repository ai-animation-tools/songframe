import type { ProductionPass } from '../production-workflow';
import { countLabel, plural } from '../plural';
import { commonTexts } from './common';
import { navigationTexts } from './navigation';

// Фильтр доступности опор узнаёт ошибку настроек по тому же префиксу, что выводится в сообщении.
const videoSettingsIncomplete = 'Заполните настройки генерации видео';
/** Повторяемые подписи домена имеют один источник для таблиц и отдельных блоков. */
const labels = {
  accept: commonTexts.accept,
  send: 'Отправить',
  firstFrame: commonTexts.media.firstFrame,
  lastFrame: 'Последний кадр',
  audio: commonTexts.media.audio,
  video: commonTexts.media.video,
  image: commonTexts.media.image,
  startSeconds: commonTexts.fields.startSeconds,
  endSeconds: commonTexts.fields.endSeconds,
  reopenFrame: 'Вернуть на доработку',
  description: 'Описание плана',
  inputs: 'Входные материалы',
  notCreated: 'Задание не создано',
  showAllShots: 'Показать все планы',
  prepareRetry: 'Подготовить повтор',
  // Кнопка окна предложения агента; уведомления о готовом предложении и об отказе называют её же.
  reviewProposal: 'Посмотреть и решить'
} as const;

/**
 * Граница монтажного участка и длина в кадрах проекта с секундами одной записью: так окно приёмки
 * пишет время в подсказках полей, итоге и строке оригинала. seconds — секунды кадра до тысячных с запятой.
 */
const cutFrameTime = ({ frame, seconds }: { frame: number; seconds: string }): string => `кадр ${frame} — ${seconds} с`;
const cutFramesTime = ({ frames, seconds }: { frames: number; seconds: string }): string => `${countLabel(frames, 'кадр', 'кадра', 'кадров')} — ${seconds} с`;

/** Одинаковые причины в Go и интерфейсе сохраняют один дословный текст. */
const messages = {
  requestProviderMissing: 'В сохранённом запросе не указан провайдер.',
  replacementConsentRequired: 'У плана уже есть принятый комплект. Подтвердите замену в диалоге приёмки.'
} as const;

/** Тексты производства; целые фразы и параметры сохраняют согласования по @link ../../../docs/ui/texts.md. */
export const productionTexts = {
  /** Готовые сообщения, которые Go возвращает в Error.message и полях API; эти фразы входят в контракт ответов. */
  main: {
    package: {
      descriptionReview: 'описание на согласовании',
      descriptionAccepted: 'описание принято',
      keyframesReview: 'опоры на согласовании',
      promptReview: 'видеопромпт на согласовании',
      promptApproved: 'видеопромпт утверждён',
      requestChoice: 'запрос на подтверждении',
      imageRequestChoice: 'запрос изображения на подтверждении',
      imageSubmitted: 'изображение отправлено, ждём результат',
      imageDownloaded: 'изображение получено, выберите вариант опоры',
      needsRevision: 'требует исправления',
      submitted: 'отправлено, ждём результат',
      downloaded: 'результат получен, ждёт просмотра',
      editReview: 'генерация принята, участок не выбран',
      acceptedPendingMove: 'принята, перенос в assets не завершён',
      requestProviderMissing: messages.requestProviderMissing,
      imageKindRequired: 'Активный запрос опоры должен иметь kind=image.',
      videoReferencesImage: 'Видео-запрос не может ссылаться на попытку изображения.',
      imageHistoryMismatch: 'Активный запрос изображения не совпадает с историей пакета.',
      requestFileMissing: 'В папке запроса нет request.json.',
      packageMaterialsOutside: 'Материалы пакета ссылаются за пределы своей папки.',
      resultFileRequired: 'Результат должен быть обычным файлом в папке запроса.',
      packageFolderRequired: 'Выберите обычную папку рабочего пакета в plan/batches или plan/awaiting.',
      attentionQuestion: ({ name, question }: { name: string; question: string }) => `${name}: ${question || 'вопрос ждёт ответа'}`,
      attentionRevision: ({ name }: { name: string }) => `${name}: замечание записано, доработка с агентом не запущена`,
      attentionPrepared: ({ name }: { name: string }) => `${name}: запрос подготовлен, ждёт подтверждения отправки`,
      attentionUnknownSubmission: ({ name }: { name: string }) => `${name}: исход отправки неизвестен: проверьте историю генераций сервиса`,
      attentionResult: ({ name }: { name: string }) => `${name}: результат получен, ждёт просмотра`,
      attentionImage: ({ name }: { name: string }) => `${name}: изображение получено, выберите опору`,
      retryProviderRequired: ({ shot }: { shot: string }) => `${shot}: сначала выберите провайдера видео в настройках проекта.`,
      retryOriginalProviderMissing: ({ shot }: { shot: string }) => `${shot}: провайдер плана не указан. Подготовьте новый пакет.`,
      retryProviderMismatch: ({ shot, provider, selectedProvider }: { shot: string; provider: string; selectedProvider: string }) =>
        `${shot}: провайдер плана — ${provider}, текущий выбранный — ${selectedProvider}. Для подготовки повтора провайдеры должны совпадать.`,
      retryRequestMissing: ({ shot }: { shot: string }) => `${shot}: нет сохранённого запроса для повтора. Подготовьте новый пакет.`,
      retrySnapshotUnreadable: ({ shot }: { shot: string }) => `${shot}: не удалось прочитать снимок сохранённого запроса.`,
      brokenWorkflowMissing: 'нет workflow.json: папка осталась после прерванной операции',
      acceptedOldScene: 'принят по прежней постановке: нужно новое производство',
      acceptedVideoSaved: 'принят, монтажное видео сохранено',
      acceptedVideoMissing: 'принят, файл монтажного видео отсутствует',
      notStarted: 'постановка есть, работа не начата',
      acceptedDecisionPending: ({ question }: { question: string }) => `принят; новая попытка ждёт решения: ${question}`,
      decisionPending: ({ question }: { question: string }) => `ждёт вашего решения: ${question}`,
      orphanPackages: ({ packages }: { packages: string }) => `Пакеты планов, которых нет в сценарии: ${packages}.`,
      adapterMissing: ({ provider }: { provider: string | null | undefined }) => `Для провайдера ${provider ?? 'не указан'} не подключён исполнитель.`,
      packageBusy: 'Для этого пакета уже выполняется операция. Дождитесь её завершения.',
      sceneChangedBeforeSubmit: ({ reason }: { reason: string }) => `${reason} Оставьте пакет для текущей постановки или подготовьте новый.`,
      requestChanged: 'Показанный запрос изменился. Откройте подтверждение заново.',
      attemptNotPrepared: 'Эта попытка уже отправлялась или не готова к отправке.',
      submitAdapterMissing: ({ provider }: { provider: string | undefined }) => `Для провайдера ${provider ?? 'не указан'} не подключён исполнитель отправки.`,
      questionOrMaterialsChanged: 'Вопрос или материалы изменились. Откройте подтверждение заново.',
      costAndBalanceUnknown: 'Не удалось проверить стоимость и остаток кредитов.',
      materialsChangedDuringQuote: 'Материалы изменились во время проверки стоимости.',
      frameQuestionWriteFailed: ({ frame }: { frame: string }) => `Кандидат сохранён; не удалось записать вопрос об опоре ${frame}.`,
      decisionMaterialsChanged: 'Вопрос или материалы изменились. Обновите пакет перед ответом.',
      refreshQuestion: 'Обновите вопрос перед ответом.',
      separateCostConfirmationRequired: 'Используйте отдельное подтверждение запроса со стоимостью.',
      decideFailed: ({ code }: { code: number | null }) => `shot_workflow decide завершился с кодом ${code}`,
      returnToImageFailed: 'Замечание сохранено; не удалось вернуться к подготовке изображения.',
      frameUnknown: 'Неизвестная опора.',
      frameImageRequired: 'Выберите настоящее изображение PNG, JPEG или WebP.',
      sceneUnchanged: 'Постановка пакета не менялась.',
      submittedOldSceneCannotRestamp: 'Попытка уже отправлялась: её материалы относятся к прежней постановке, оставить их для новой нельзя.',
      restampFailed: 'Не удалось обновить отпечаток постановки в workflow.json пакета.',
      noteUnknown: 'Неизвестное замечание.',
      noteChangeFailed: 'Не удалось изменить замечание.',
      unfinishedAttemptBlocksRemoval: ({ status }: { status: string }) => `В папке есть попытка в состоянии «${status}»: удалять её без результата нельзя.`,
      folderUsedByMontageDraft: ({ draft }: { draft: string }) => `Папка используется сохранённым черновиком монтажа «${draft}». Сначала удалите черновик.`,
      acceptedPackageCannotRemove: 'Принятый пакет не удаляется: комплект уже в assets.',
      submissionBlocksRemoval: 'Отправка ещё не завершена: сначала получите результат, иначе оплаченная генерация потеряется без файла.',
      packageUsedByMontageDraft: ({ draft }: { draft: string }) => `Пакет используется сохранённым черновиком монтажа «${draft}». Сначала удалите черновик.`,
      packageMissingRefresh: 'Пакет не найден. Обновите страницу производства.',
      questionAlreadyAsked: 'Вопрос уже задан.',
      resultQuestionOnly: 'Вернуть можно только вопрос о полученном результате.',
      askFailed: ({ code }: { code: number | null }) => `shot_workflow ask завершился с кодом ${code}`,
      packageMissing: 'Пакет не найден.',
      submittedSpeechImmutable: 'Запрос этой попытки уже отправлен: её WAV менять нельзя. Подготовьте новую попытку.',
      speechBoundsInvalid: 'Конец среза должен быть позже начала, границы — неотрицательные секунды.',
      cutSpeechFailed: ({ code }: { code: number | null }) => `cut_speech завершился с кодом ${code}`,
      speechWavMissing: 'WAV речи не появился в пакете.',
      quoteRequired: 'Сначала откройте запрос и подтвердите актуальную стоимость.',
      quoteMaterialsChanged: 'Показанные материалы изменились: требуется новое подтверждение.',
      quoteExpired: 'Стоимость, остаток или материалы изменились. Откройте подтверждение заново; отправка не выполнялась.',
      imageConfirmationFailed: 'Не удалось записать новое подтверждение изображения. Отправка не выполнялась.',
      submitConfirmationFailed: 'Не удалось записать подтверждение отправки.',
      submitJob: ({ shot }: { shot: string }) => `Отправка ${shot}`,
      submitImageJob: ({ frame }: { frame: string | undefined }) => `Отправка опоры ${frame}`,
      verifyMaterialsStep: 'проверка материалов',
      submitStep: 'отправка',
      recordChargeStep: 'запись расхода',
      submittedStep: 'задание отправлено',
      jobNotCreated: 'Исполнитель не создал задание.',
      retryBusy: 'Повтор уже подготавливается.',
      shotMissingRefresh: ({ shot }: { shot: string }) => `План ${shot} не найден. Обновите страницу производства.`,
      unknownSubmissionBlocksRetry: 'Сначала выясните исход существующей отправки; новая оплата запрещена.',
      retryJob: ({ shot }: { shot: string }) => `Подготовка повтора ${shot}`,
      prepareRetryStep: 'новая попытка без отправки',
      retrievePreviousStep: 'получение прежнего задания',
      resultDownloadedStep: 'результат скачан',
      resultIncomplete: 'Результат не получен полностью. Проверьте состояние задания; вопрос приёмки не создан.',
      reviewResultStep: 'просмотр результата',
      technicalSummaryStep: 'техническая сводка',
      attemptMissing: 'В пакете нет попытки.',
      retrieveAdapterMissing: ({ provider }: { provider: string | undefined }) =>
        `Для провайдера ${provider ?? 'не указан'} не подключён исполнитель получения результата.`,
      requestNotSubmitted: 'Запрос ещё не отправлен.',
      generationIdUnknown:
        'ID задания неизвестен. Проверьте историю генераций сервиса: загрузите найденный результат вручную или отметьте, что задание не создано.',
      restoreSubmissionStep: 'восстановление этапа отправки',
      retrieveJob: ({ shot }: { shot: string }) => `Получение ${shot}`,
      unknownSubmissionOnly: 'Действие доступно только попытке с неизвестным исходом отправки и без ID задания. Обновите пакет.',
      resultFileMissing: 'Выберите файл результата.',
      attachResultStep: 'загрузка результата вручную',
      manualResultJob: ({ shot }: { shot: string }) => `Ручной результат ${shot}`,
      markNotCreatedFailed: 'Не удалось отметить, что задание не создано.',
      returnToRequestFailed: 'Не удалось вернуть пакет к подтверждению запроса.',
      requestQuestionFailed: 'Не удалось записать вопрос о запросе.',
      candidateChanged: 'Кандидат изменился или недоступен. Обновите пакет и просмотрите результат.',
      selectFrameFailed: 'Не удалось выбрать опору.',
      imageAcceptedSeparately: 'Изображение выбирается как кандидат опоры и утверждается отдельно.',
      packageShotMismatch: 'Пакет относится к другому плану.',
      acceptResultChanged: 'Результат изменился. Обновите пакет и просмотрите его перед приёмкой.',
      completeResultRequired: 'Сначала получите полный результат задания.',
      replacementConsentRequired: messages.replacementConsentRequired,
      acceptBoundsInvalid: ({ fps }: { fps: number }) =>
        `Границы участка должны быть конечными неотрицательными секундами на сетке ${countLabel(fps, 'кадр', 'кадра', 'кадров')}/с; секунды кадра достаточно указать до тысячных.`,
      acceptEndInvalid: 'Конец участка должен быть позже начала.',
      acceptSpeechRequired: 'Речевой план: сначала подготовьте WAV речи в блоке «Речь» этой попытки.',
      acceptJob: ({ shot }: { shot: string }) => `Приёмка ${shot}`,
      replaceAssetsStep: 'замена комплекта в assets',
      moveAssetsStep: 'перенос в assets',
      bundleAbsolutePathRequired: 'Укажите абсолютный путь папки пакета.',
      bundlePathInvalid: 'Внутри проекта пакет можно собирать только в plan/batches; иначе выберите папку вне проекта.',
      bundleFolderNotEmpty: ({ path }: { path: string }) => `Папка не пуста: ${path}`,
      bundleViewsStep: commonTexts.runtime.updateViewsStep,
      bundleJob: ({ copy }: { copy: boolean | undefined }) => `Пакет для монтажёра${copy ? ' с медиа' : ''}`,
      bundleExportStep: 'Сборка пакета для монтажёра',
      bundleBusy: 'Пакет ещё собирается. Дождитесь завершения задания.',
      bundleMissing: 'Собранный пакет не найден. Обновите список.',
      scenePackageCannotRemoveAsBundle: 'Нельзя удалить рабочий пакет плана как пакет для монтажёра.',
      contactSheetJob: ({ name }: { name: string }) => `Сводка ${name}`,
      contactSheetStep: 'контактный лист'
    },
    access: {
      savedRequestRequired: 'В пакете нет сохранённого запроса.',
      requestProviderMissing: messages.requestProviderMissing,
      mediaProviderChanged: 'Провайдер медиа изменился. Подготовьте новый запрос для выбранного провайдера.'
    },
    proposal: {
      unknownFields: 'Ответ содержит неизвестные поля.',
      pathRequired: 'Нужен путь файла.',
      pathOutsideProject: ({ path }: { path: string }) => `Путь выходит из проекта: ${path}`,
      parentMissing: 'Не найден родитель пути.',
      linkOutsideProject: ({ path }: { path: string }) => `Ссылка ведёт за пределы проекта: ${path}`,
      durationPositiveIntegerRequired: 'Длительность запроса должна быть положительным целым числом секунд.',
      durationRuleViolation: ({ seconds, rule, window }: { seconds: number; rule: string; window: number }) =>
        `Длительность ${seconds} с нарушает правило ${rule} для окна ${window} с.`,
      frameImageRequired: 'Добавьте изображение хотя бы для одной опоры.',
      frameCandidateInvalid: 'Неверный кандидат опоры.',
      frameCandidateOrderInvalid:
        'Кандидаты должны относиться к неутверждённым опорам плана, без повторов и в порядке плана; нужен абсолютный путь изображения.',
      frameFileRequired: ({ frame }: { frame: unknown }) => `${frame}: нужен обычный файл изображения.`,
      frameFormatRequired: ({ frame }: { frame: unknown }) => `${frame}: требуется PNG, JPEG или WebP.`,
      proposalVersionOrStageInvalid: 'Неверная версия или этап предложения.',
      descriptionInvalid: 'Описание требует текст, длительность и от 1 до 20 опор.',
      speechDurationRange: ({ min, max }: { min: number; max: number }) =>
        `Речевой план: длительность запроса должна быть от ${min} до ${max} с — столько звука принимает провайдер видео.`,
      frameStructureInvalid: 'Неверная структура опоры.',
      framePlanInvalid: 'Неверные ID, роли, порядок, промпт или референсы опор.',
      frameBoundariesInvalid: 'Первая опора должна быть на 0, последняя — на границе запроса.',
      videoPromptRequired: 'Нужен непустой видеопромпт.',
      requestSpecificationRequired: 'Нужна спецификация запроса.',
      requestStructureInvalid: 'Неверная модель, команда, параметры, входы или число результатов.',
      requestReservedParameter: 'Недопустимое техническое поле параметров; файлы задаются только через inputs, промпт — сохранённым файлом.',
      requestDurationMismatch: 'Длительность запроса отличается от согласованного плана опор.',
      requestInputInvalid: 'Неверный вход запроса.',
      requestInputPathInvalid: 'Вход запроса должен ссылаться на объявленный исходник или утверждённую опору.',
      videoAdapterMissing: ({ provider }: { provider: string }) => `Для провайдера видео ${provider} не подключён исполнитель запроса.`,
      inputFlagUnknown: ({ flag, flags }: { flag: string; flags: string }) => `Неизвестный флаг входа ${flag}; допустимы input и ${flags}.`,
      providerUnspecified: 'не указан'
    },
    workflow: {
      sceneChangedReason:
        'постановка плана изменилась после подготовки попытки: оставьте попытку для текущей постановки, доработайте описание или подготовьте новую попытку',
      packageFolderRequired: 'Выберите отдельный пакет в plan/batches или plan/awaiting.',
      fileUnreadable: ({ path }: { path: string }) => `Не удалось прочитать файл: ${path}`,
      packageLink: ({ path }: { path: string }) => `Пакет содержит ссылку: ${path}`,
      shotIdRequired: 'Укажите один явный ID плана Mxx.',
      sceneRegistryInvalid: 'Нет корректного plan/scenes.json.',
      shotMissing: ({ shot }: { shot: string }) => `Плана ${shot} нет в сценарии.`,
      shotWindowInvalid: 'Неверное кадровое окно плана.',
      videoSettingsRequired: ({ providers }: { providers: string }) => `${videoSettingsIncomplete} проекта: поддерживается провайдер ${providers}.`,
      providerLipSyncUnsupported: ({ provider }: { provider: string }) =>
        `Речевой план: ${provider} не синхронизирует губы с заданным звуком. Снимите отметку «Липсинк» у плана на странице «Сценарий» или выберите другого провайдера видео.`,
      speechWindowTooLong: ({ seconds, provider, max }: { seconds: string; provider: string; max: number }) =>
        `Речевой план: окно плана ${seconds} с длиннее, чем ${provider} принимает звук (до ${max} с). Разделите план на странице «Сценарий».`,
      packageMissingOrWrongShot: 'Пакет отсутствует или относится к другому плану.',
      jobInterrupted: commonTexts.proposal.interrupted,
      jobCancelled: commonTexts.proposal.cancelled,
      proposalIncomplete: 'Агент не завершил подготовку предложения.',
      agentRefused: 'Агент отказался подготовить предложение. Возможно, в сценарии есть противоречия.',
      videoSettingsIncomplete,
      operationBusy: 'идёт задание агента или операция попытки',
      resolveProposalFirst: 'сначала примените или отклоните текущее предложение',
      resolvePackageQuestionFirst: 'сначала ответьте на вопрос согласования на шаге плана',
      speechLengthOutOfRange: ({ seconds, min, max }: { seconds: string; min: number; max: number }) =>
        `речевой план: WAV длится ${seconds} с, а провайдер принимает звук от ${min} до ${max} с — обрежьте заново в блоке «Речь»`,
      resolveImageFirst: 'сначала завершите согласование или получение изображения',
      approveScenarioFirst: 'сценарий не утверждён в приложении: утвердите кастинг, части и планы на странице «Сценарий»',
      acceptedDescriptionAndFramesRequired: 'нужна выбранная попытка с принятым описанием и опорами',
      sentAttemptNeedsRetry: 'попытка уже отправлена: дальше только повтор или возврат с замечанием',
      speechRequiredHint: 'речевой план: сначала подготовьте WAV речи в блоке «Речь»',
      framesAcceptedPromptNext: 'опоры приняты, видеопромпт готовится этой кнопкой после принятия описания',
      createAndAcceptFramesFirst: 'сначала создайте и примите опоры',
      applyAndAcceptDescriptionFirst: 'сначала примените и примите описание плана',
      acceptedDescriptionRequired: 'нужна выбранная попытка с принятым описанием',
      attemptAlreadySent: 'попытка уже отправлена',
      framesAlreadyAccepted: 'опоры уже приняты',
      acceptFrameFirstHint: ({ frame }: { frame: string | null }) => `сначала утвердите опору ${frame} или отправьте её на доработку`,
      framePlanMissing: 'в попытке нет плана опор: примените описание с промптами опор',
      acceptDescriptionFirst: 'сначала примите описание плана',
      startParametersInvalid: 'Неверные параметры подготовки производства.',
      currentImageUnresolved: 'Сначала завершите согласование или получение текущего изображения. Новая отправка автоматически не создаётся.',
      waitForJob: 'Дождитесь завершения текущего задания.',
      resolveProposalFirstError: commonTexts.proposal.resolveCurrent,
      scenarioAndSettingsRequired: 'Сначала утвердите актуальный сценарий и настройки генерации.',
      packageUnavailable: 'Выберите доступную попытку.',
      resolveQuestionFirst: 'Сначала ответьте на текущий вопрос согласования.',
      descriptionOrFramesReviewRequired: 'На этом этапе требуется согласование описания или опор.',
      stageUnavailable: 'Запрошенный этап ещё не доступен.',
      resolveSceneChangedPackageFirst: ({ reason }: { reason: string }) => `Сначала решите судьбу попытки: ${reason}.`,
      continuityFailed: 'Не удалось получить врезку непрерывности.',
      providerCapabilitiesMissing: 'Выбранный провайдер видео не объявляет возможности.',
      providerModelsFailed: ({ provider, problem }: { provider: string | undefined; problem: string | null }) =>
        `Не удалось получить актуальные модели ${provider ?? 'провайдера видео'}: ${problem || 'нет объявлений аккаунта'}`,
      speechRequired: 'Речевой план: сначала подготовьте WAV речи в блоке «Речь».',
      providerAudioUnsupported: ({ provider }: { provider: string | undefined }) =>
        `Модели ${provider ?? 'провайдера'} в этом аккаунте не принимают звуковой вход: точный липсинк по WAV недоступен. Чтобы сделать план без синхронизации губ, снимите отметку «Липсинк» у плана на странице «Сценарий».`,
      inputsChangedDuringPreparation: 'Входные материалы изменились во время подготовки задания.',
      acceptFrameFirst: ({ frame }: { frame: string | null }) => `Сначала утвердите опору ${frame} или отправьте её на доработку.`,
      allFramesCreated: 'Все опоры уже созданы.',
      imageProviderRequired: ({ providers }: { providers: string }) => `Выберите провайдера генерации изображений в настройках проекта: ${providers}.`,
      imageAdapterMissing: ({ provider }: { provider: string }) => `Исполнитель изображений ${provider} не подключён.`,
      discardUnavailable: 'Предложение недоступно для отклонения; выполняющееся задание сначала отмените.',
      proposalDiscarded: 'Предложение отклонено пользователем.',
      applyUnavailable: 'Применимо только завершённое актуальное предложение.',
      applyAnswerInvalid: 'Ответ при применении — принять текст или доработать его с замечанием.',
      applyAnswerUnavailable: 'Ответить сразу при применении можно только на описание и видеопромпт.',
      scenarioApprovalStale: 'Утверждение сценария устарело.',
      agentResultMissing: 'Нет успешного результата агента.',
      proposalImagesChanged: 'Изображения предложения изменились.',
      proposalStale: 'Предложение устарело: изменились материалы или пакет.',
      toolExitCode: ({ tool, code }: { tool: string; code: number | null }) => `${tool}: код ${code}`,
      workflowNotCreated: 'Инструмент не создал workflow.json.',
      workflowFrameInvalid: 'Неверная опора в workflow.',
      acceptedFramesChanged: 'Утверждённые опоры изменились.',
      workflowMissing: 'Отсутствует workflow.json.',
      frameOrPromptApprovalStale: 'Утверждение опор или промпта устарело.',
      speechInputRequired: 'Речевой план: запрос должен передавать подготовленный WAV из блока «Речь» звуковым входом модели.',
      requestShorterThanSpeech: ({ seconds }: { seconds: string }) => `Речевой план: длительность запроса должна быть не меньше длины WAV (${seconds} с).`
    },
    apply: {
      packageFolderRequired: 'Нужен отдельный рабочий пакет внутри plan/batches или plan/awaiting.',
      workflowCorrupt: 'Повреждён workflow рабочего пакета.',
      activeImageHistoryMissing: 'Активная image-попытка отсутствует в истории.',
      imageHistoryCorrupt: 'Повреждена история запросов изображений.',
      imageHistoryEntryInvalid: 'Неверная запись истории image-попытки.',
      imageFolderUnavailable: 'Папка image-попытки недоступна внутри пакета.',
      imageFoldersOverlap: 'Папки image-попыток пересекаются.',
      imageReplacesVideoRequest: 'Image-попытка не должна заменять video request_dir.',
      imageHashOrKindMismatch: 'SHA или kind защищённой image-попытки не совпадает с историей.',
      imageContainsVideoOrPaidRequest: 'Image-попытка содержит видео или вложенную неизвестную оплату.',
      imageContainsLink: 'Защищённая image-попытка содержит ссылку вместо локального файла.',
      imageFileTypeUnknown: 'Защищённая image-попытка содержит неизвестный тип файла.',
      protectedImageHistoryChanged: 'История защищённых image-попыток изменилась.',
      protectedImageChanged: 'Защищённая image-попытка или её оригиналы изменились; автоматическое восстановление остановлено.',
      packageContainsPaidRequest: 'Пакет содержит видео или неизвестную платную попытку; резерв сохранён.',
      projectUnavailable: 'Проект недоступен по прежнему пути; резерв сохранён.',
      backupMissing: 'Отсутствует резерв рабочего пакета.',
      paidPackageBlocksRecovery: 'Пакет уже содержит платную попытку; автоматическое восстановление остановлено, резерв сохранён.',
      paidBackupBlocksRecovery: 'Резерв содержит платную попытку; автоматическое восстановление остановлено.',
      paidVideoRequiresRetry: 'После платной отправки видео или неизвестного запроса нужна новая попытка с retry_of.',
      resolveImageAttemptFirst: 'Сначала завершите image-попытку и выберите опору.',
      previousApplyUnrecovered: 'Предыдущее применение не восстановлено. Перезапустите приложение.',
      applyRecoveryFailed: ({ error, restoreError }: { error: string; restoreError: string }) =>
        `Применение прервано: ${error}. Восстановление не завершено: ${restoreError}. Резерв сохранён.`,
      recoveryRecordInvalid: 'Неверная запись восстановления.',
      protectedImagesSnapshotInvalid: 'Неверный снимок защищённых image-попыток.',
      recoveryPathMismatch: 'Путь восстановления не совпадает с журналом.',
      recoveryFailed: ({ errors }: { errors: string }) => `Не удалось восстановить применение производства: ${errors}`
    },
    imageRequest: {
      providerRequired: ({ provider }: { provider: string }) => `Выберите ${provider} для изображений в настройках проекта.`,
      oneFrameRequired: 'Один платный запрос подготавливается для одной опоры.',
      seriesUnsupported: ({ series }: { series: string }) => `Для одной опоры выберите обычный режим без серии ${series}.`,
      referenceUnavailable: ({ path }: { path: string }) => `Недоступен референс опоры: ${path}`
    },
    images: {
      frameDescriptionsRequired: commonTexts.generation.frameDescriptionsRequired,
      referenceUnavailable: ({ path }: { path: string }) => `Недоступен референс опоры: ${path}`,
      approvedFrameUnavailable: ({ frame }: { frame: string }) => `Недоступна утверждённая опора ${frame}.`,
      jobTitle: ({ shot, frames, provider }: { shot: string; frames: string; provider: string }) => `Опоры ${shot}: ${frames} · ${provider}`,
      jobIncomplete: 'Задание опор не завершено успешно.',
      jobRequestMismatch: 'Задание опор относится к другому согласованному запросу.',
      jobRecordCorrupt: 'Повреждена запись задания опор.',
      referencesChanged: 'Референсы изменились: подготовьте опоры заново.',
      fileListMissing: ({ provider }: { provider: string }) => `${provider} не вернул список файлов опор.`,
      resultContractInvalid: 'Неверный контракт результата опор.',
      frameEntryInvalid: 'Неверная запись опоры.',
      framePathInvalid: 'Неверный путь опоры.',
      frameImageRequired: ({ frame }: { frame: unknown }) => `Опора ${frame}: нужен настоящий файл изображения в папке кандидатов.`,
      frameExtensionMismatch: ({ frame }: { frame: unknown }) =>
        `Опора ${frame}: расширение не соответствует фактическому формату изображения. Исходный файл сохранён.`,
      framesIncomplete: ({ provider }: { provider: string }) => `${provider} вернул не все согласованные опоры.`,
      framesModerated: ({ provider }: { provider: string }) =>
        `${provider} сообщил, что генератор изображений отклонил опору по правилам содержания. Переформулируйте опору нейтрально: опишите, что видно в кадре, без угрозы.`,
      workDirectoryUnavailable: 'Рабочая папка опор недоступна. Подготовьте новое задание.',
      requestHashCorrupt: 'Повреждён SHA запроса опор.'
    },
    acceptance: {
      sceneComparisonFailed: ({ error }: { error: string }) => `Постановку планов не удалось сверить с принятыми комплектами: ${error}`,
      productionStatusCorrupt: ({ path }: { path: string }) => `${path} повреждён: исправьте файл, чтобы записать принятые отпечатки.`
    },
    speech: {
      sceneRegistryUnreadable: 'Не удалось прочитать сценарий.',
      shotMissing: ({ shot }: { shot: string }) => `${shot}: плана нет в сценарии.`
    }
  },
  verdictLabels: {
    approve: labels.accept,
    revise: 'Доработать',
    send: labels.send,
    accept: labels.accept,
    retry: 'Сгенерировать заново',
    review: 'Собрать пробу стыков'
  },
  verdictHints: {
    approve: 'Подтверждает показанные материалы и открывает следующий этап.',
    revise: 'Открывает поле замечания: агент доработает материал по нему.',
    send: 'Открывает проверку стоимости и отдельное подтверждение платной отправки.',
    accept: 'Переносит результат в assets как принятый комплект плана.',
    retry: 'Готовит новую попытку по тому же запросу; оплата подтверждается отдельно.',
    review: 'Открывает «Монтаж пробы» с соседними планами: выберите в материалах результат этой попытки. Вопрос остаётся открытым.'
  },
  filterLabels: {
    all: 'Все планы',
    attention: 'Ждут вашего действия',
    progress: 'В работе',
    planned: 'Не начатые',
    completed: 'Принятые',
    stale: 'Постановка изменена'
  },
  filterEmptyHints: {
    all: 'Сценарий пуст. Создайте его на странице «Сценарий».',
    attention:
      'Ни одна попытка не ждёт вашего действия. Здесь появятся планы с открытым вопросом, подготовленным запросом, незапущенной доработкой или полученным результатом.',
    progress: 'Нет планов в работе. Они появятся после подготовки описания или повтора по сохранённому запросу.',
    planned: 'Нет не начатых планов: у каждого есть попытка или принятый комплект.',
    completed: 'Принятых планов ещё нет. Они появятся после приёмки результата в assets.',
    stale: 'Нет планов, принятых по прежней постановке. Они появятся, если сохранить правку постановки принятого плана на странице «Сценарий».'
  },
  passLabels: { description: 'Описание', frames: 'Опорные кадры', prompt: 'Видеопромпт', request: 'Запрос' },
  proposalLabels: {
    running: 'Агент готовит предложение',
    ready: 'Готово к просмотру',
    invalid: 'Результат требует исправления',
    failed: 'Задание завершилось с ошибкой',
    cancelled: 'Подготовка остановлена',
    interrupted: 'Задание прервано',
    applied: commonTexts.proposal.applied
  },
  attemptLabels: {
    prepared: 'попытка подготовлена',
    submitting: 'отправляется',
    submission_unknown: 'исход отправки неизвестен',
    submitted: 'отправлено',
    running: 'генерируется',
    watermark_free_pending: 'ждём ссылку на результат',
    outputs_pending: 'ждём результаты',
    download_pending: 'ждём скачивания',
    downloading: 'скачивается',
    downloaded: 'скачано',
    failed: 'заказ завершён с ошибкой'
  },
  inputRoles: {
    first: labels.firstFrame,
    middle: 'Промежуточный кадр',
    last: labels.lastFrame,
    reference: 'Референс',
    edit_source: 'Исходное видео правки',
    audio: labels.audio,
    video: labels.video
  },
  inputSlots: { first_image: labels.firstFrame, tail_image: labels.lastFrame, image: labels.image, audio: labels.audio, video: labels.video },
  revisionExamples: {
    description_review: 'Например: герой должен выйти из дома, а не остаться у окна.',
    keyframes_review: 'Например: в первом опорном кадре сохранить одежду героя из предыдущего плана.',
    prompt_review: 'Например: камера медленно приближается к герою, без смены ракурса.',
    request_choice: 'Например: заменить последнюю опору и уточнить движение камеры перед отправкой.',
    image_request_choice: 'Например: уточнить позу героя и освещение в запросе изображения.',
    downloaded: 'Например: герой не садится, а остаётся у окна; камера снимает сбоку.'
  },
  /**
   * Решение на шаге «Результат»: «Принять» отдельно, под ним три равных ответа на «Что не так?» с последствием
   * каждого. Последствия зависят от способа попытки: повтор берёт тот же запрос, а доработка — новое видео с нуля.
   */
  resultDecision: {
    hint: '«Принять» открывает приёмку: выберете участок, и видео станет принятым комплектом плана. Если что-то не так, выберите ниже, как исправлять: от этого зависит, останется ли полученное видео.',
    wrong: 'Что не так?',
    edit: 'Исправить деталь',
    editEffect: 'Сервис изменит в этом видео только то, что вы назовёте, а героев, движение и камеру оставит. Получится новая попытка; эта не меняется.',
    retry: 'Сгенерировать заново',
    retryEffect: ({ inputs }: { inputs: 'frames' | 'references' | 'edit' | 'sheet' }) =>
      `Тот же запрос ещё раз: ${inputs === 'sheet' ? 'тот же лист' : inputs === 'references' ? 'те же картинки' : inputs === 'edit' ? 'то же исходное видео' : 'те же опоры'} и видеопромпт. Видео получится другим, оплата подтверждается отдельно.`,
    revise: 'Переписать постановку',
    reviseSheetEffect: 'Агент перепишет описание по вашему замечанию. Затем нужно заново утвердить видеопромпт для листа и заказать видео.',
    reviseEffect: ({ references }: { references: boolean }) =>
      `Агент перепишет описание по вашему замечанию, затем заново ${references ? 'картинки, видеопромпт' : 'опоры, видеопромпт'} и генерация: видео создаётся с нуля, полученное в него не перейдёт.`,
    reviseNow: 'Переписать с агентом',
    reviseConfirmTitle: 'Записать ответ «Переписать постановку» и запустить агента?',
    reviseConfirmDescription:
      'На вопрос о результате сразу запишется ответ с вашим замечанием. Затем агент перепишет описание плана, и видео будет создано заново: полученное в него не перейдёт.',
    noteHint:
      'Опишите, что изменить в постановке: агент начнёт сразу после нажатия кнопки. Чтобы поменять одну деталь в этом видео, а остальное оставить, нажмите «Исправить деталь».',
    reviewHint: 'Открывает «Монтаж пробы» с соседними планами: выберите в материалах результат этой попытки. Решение о результате это не меняет.'
  },
  frameRoleLabels: { first: 'первый кадр', middle: 'промежуточный', last: 'последний кадр' },

  derivedShotNotice: {
    description: 'План собирается из материала {source}. Соберите предпросмотр по явному рецепту и примите результат.'
  },
  planPath: {
    titles: {
      edit: 'Правка',
      videoGuide: 'Видео-эталон',
      description: 'Описание',
      frames: 'Опоры',
      references: 'Референсы',
      prompt: 'Видеопромпт',
      speech: 'Срез речи',
      request: 'Запрос',
      manual: 'Ручная генерация',
      ownVideo: 'Своё видео',
      generation: 'Генерация',
      assemble: 'Сборка',
      result: 'Результат'
    },
    after: {
      edit: 'Откроется первым',
      description: 'Откроется первым',
      frames: 'После описания',
      references: 'После описания',
      prompt: 'После опор',
      promptByReferences: 'После референсов',
      promptByEdit: 'После правки',
      speech: 'После видеопромпта',
      request: 'После видеопромпта',
      manual: 'После среза речи',
      generation: 'После отправки',
      assemble: 'После опор',
      result: 'После генерации',
      staticResult: 'После сборки'
    },
    framesSummary: ({ approved, frames }: { approved: number; frames: number }) => `Утверждено ${approved} из ${frames}`,
    referencesSummary: ({ approved, references }: { approved: number; references: number }) => `Утверждено ${approved} из ${references}`,
    /** Итог шага «Правка»: участок и откуда он взят, число картинок и образов (нет — не упоминаются). */
    editSummary: ({ seconds, from, images, looks }: { seconds: string; from: string; images: number; looks: number }) =>
      `Участок ${seconds} с ${from}${images ? `, картинок: ${images}` : ''}${looks ? `, образов: ${looks}` : ''}`,
    editFromOriginal: 'из оригинала комплекта',
    editFromGuide: 'из видео-эталона',
    editFromAccepted: 'из принятого ролика',
    editFromAttempt: ({ number }: { number: string | null }) => (number ? `из попытки ${number}` : 'из попытки'),
    descriptionSheetSummary: (seconds?: number | null) => `По листу${seconds ? `, запрос на ${seconds} с` : ''}`,
    descriptionReferencesSummary: ({ references, seconds }: { references: number; seconds: number | null | undefined }) =>
      `Принято: референсов ${references}${seconds ? `, запрос на ${seconds} с` : ''}`,
    descriptionSummary: ({ frames, seconds }: { frames: number; seconds: number | null | undefined }) =>
      `Принято: опор ${frames}${seconds ? `, запрос на ${seconds} с` : ''}`,
    promptSummary: ({ characters }: { characters: number }) => `Утверждён, символов: ${characters}`,
    speechSummary: ({ start, end, seconds }: { start: string; end: string; seconds: string }) => `Срез готов: ${start}–${end} (${seconds})`,
    requestSummary: ({ charge }: { charge: string }) => `Заказ принят · ${charge}`,
    generationSummary: 'Видео получено',
    manualSummary: 'Видео загружено',
    uploadOwnVideo: 'загрузите своё видео MP4',
    buildManual: 'соберите пакет для ручной генерации',
    uploadManual: 'создайте видео по пакету и загрузите его',
    manualUploading: 'видео загружается в попытку',
    resultSummary: 'Принят',
    assembleSummary: 'Собран из опор',
    assemble: 'соберите предпросмотр из опор и примите его',
    now: ({ text }: { text: string }) => `Сейчас: ${text}`,
    finished: 'План принят',
    agentWorking: 'ждём агента',
    frameWorking: 'создаётся опора',
    proposalReady: 'посмотрите предложение агента и решите',
    proposalProblem: 'предложение агента требует внимания',
    questionOpen: 'ответьте на вопрос этого шага',
    frameQuestion: ({ frame }: { frame: string }) => `решите по опоре ${frame}`,
    prepareDescription: 'подготовьте описание с агентом',
    approveReferences: 'утвердите референсы',
    framesBlocked: 'посмотрите причину на шаге «Опоры»',
    importFrame: ({ frame }: { frame: string }) => `загрузите свой файл или устраните причину, указанную на карточке ${frame}`,
    chooseFrame: ({ frame }: { frame: string }) => `создайте опору ${frame} или загрузите свой файл`,
    preparePrompt: 'подготовьте видеопромпт с агентом',
    prepareSpeech: 'подготовьте срез речи',
    prepareRequest: 'подготовьте запрос',
    sendRequest: 'проверьте запрос и отправьте',
    checkingRequest: 'проверяем запрос перед отправкой',
    sendingRequest: 'отправляем запрос',
    waitService: 'получаем результат заказа',
    receiveResult: 'продолжите получение результата',
    unknownSubmission: 'выясните исход отправки',
    reviewResult: 'посмотрите результат и решите',
    generationWait: 'Сервис принял заказ. Если закрыть приложение, получение можно будет продолжить без повторной оплаты.',
    submissionWait: 'Запрос отправляется. Не закрывайте приложение, пока отправка не завершится: иначе её исход останется неизвестным.',
    resultQuestion: 'Что делаем с результатом?',
    moreActions: 'Другие действия',
    newAttempt: 'Новая попытка с описания',
    retryWithFrames: 'Новая попытка с теми же опорами',
    retryWithFramesHint:
      'Описание, утверждённые опоры и срез речи переносятся в новую попытку, видеопромпт — для повторного утверждения. В ней можно вернуть опору на доработку или изменить промпт. Эта попытка не меняется.',
    retryFirstFrame: 'Новая попытка только с первой опорой',
    retryFirstFrameHint:
      'Описание, первая утверждённая опора и срез речи переносятся в новую попытку, остальные опоры — нет. Видео снимается с одной опорой, конец плана видеопромпт описывает словами; промпт для одной опоры пишется заново. Помогает, когда первая и последняя опоры почти одинаковы и видео выходит застывшим или когда остальные опоры не удаются: утверждать их не нужно. Эта попытка не меняется.',
    ownVideo: 'Загрузить своё видео',
    retryFromRequest: 'Повторить по сохранённому запросу',
    deleteAttempt: 'Удалить попытку',
    attempt: ({ number }: { number: string }) => `Попытка ${number}`
  },
  productionPage: {
    deleteFolder: 'Удалить папку',
    deleteFolderDescription: ({ relative }: { relative: string }) =>
      `Папка ${relative} будет удалена безвозвратно вместе со всем содержимым. Принятый комплект плана и исходники не затрагиваются.`,
    brokenHint: ({ relative, reason }: { relative: string; reason: string }) => `Повреждённая папка ${relative}. Причина — ${reason}.`,
    paidProviderMissing: `Программа платного провайдера генерации не найдена: отправка и получение результатов недоступны, подготовка и согласования работают.`,
    packageLabel: 'Попытка',
    newPreparation: `Новая попытка`,
    attemptStage: ({ relative, stage }: { relative: string; stage: string }) => `${relative} · ${stage}`,
    summaryStarted: 'Сводка запущена',
    resumeStarted: 'Получение результата запущено',
    importStarted: 'Загрузка результата запущена',
    submissionReset: 'Попытка снова ждёт подтверждения отправки',
    chooseShot: `Выберите план.`,
    retryStarted: 'Подготовка повтора запущена',
    acceptanceStarted: 'Приёмка запущена',
    recutStarted: 'Новый участок собирается'
  },
  decisions: {
    requestHashMissing: 'У показанного запроса нет SHA256. Обновите попытку перед отправкой.',
    quoteRequired: 'Перед отправкой обновите и подтвердите стоимость запроса.',
    consentMismatch: 'Согласие относится к другой проверке стоимости. Подтвердите запрос заново.',
    resultUnconfirmed: 'Результат не подтверждён. Обновите попытку и откройте приёмку заново.',
    replacementRequired: messages.replacementConsentRequired
  },
  useProductionPage: {
    jobFailed: ({ title, error, code }: { title: string; error: string | undefined; code: number | null }) =>
      `${title}: ${error ?? `завершилось с кодом ${code}`}`,
    jobDone: ({ title }: { title: string }) => `${title}: выполнено.`,
    launchingAction: 'Запуск действия…',
    revisionNoteRequired: 'Для возврата напишите замечание: что исправить.',
    submissionUnknown: 'Исход отправки ещё неизвестен. Продолжите получение по существующему ID.',
    frameNoteSaved: ({ frame }: { frame: string }) => `Замечание к ${frame} сохранено. Создайте опору заново кнопкой «Создать ${frame}» на шаге «Опоры».`,
    revisionSaved: 'Замечание сохранено. Нажмите «Запустить доработку с агентом» на текущем шаге.',
    revisionStarted: 'Замечание сохранено, агент начал доработку.',
    frameApproved: ({ frame }: { frame: string }) => `Опора ${frame} утверждена.`,
    answerSaved: ({ label }: { label: string }) => `Ответ записан: ${label}`,
    frameRestored: ({ frame }: { frame: string }) => `Прежний вариант ${frame} возвращён кандидатом: утвердите его или отправьте на доработку.`,
    frameReplaced: ({ frame }: { frame: string }) =>
      `Свой файл поставлен кандидатом ${frame}, прежний — в прежних вариантах: утвердите его или отправьте на доработку.`,
    frameReopened: ({ frame }: { frame: string }) => `Опора ${frame} возвращена на доработку. Создайте её заново кнопкой «Создать ${frame}» на шаге «Опоры».`,
    sceneRetained: 'Попытка оставлена для текущей постановки: подготовку и отправку можно продолжать.',
    acceptedKept: ({ shot }: { shot: string }) => `${shot}: принятое видео оставлено для текущей постановки.`,
    frameNoteActivated: 'Замечание к опорам снова действует.',
    frameNoteDeactivated: 'Замечание снято: агент больше не получит его при создании опор.',
    candidateUnconfirmed: 'Результат не подтверждён. Обновите попытку перед выбором опоры.',
    candidateSelected: 'Изображение выбрано как опора. Утвердите опоры отдельно.',
    requestStarted: ({ shot }: { shot: string }) => `Началась проверка запроса ${shot} перед отправкой. Не закрывайте приложение до окончания отправки.`,
    attemptDeleted: ({ relative }: { relative: string }) => `Попытка ${relative} удалена`,
    attemptRetried: ({ relative }: { relative: string }) => `Новая попытка с опорами из ${relative} создана`,
    attemptFirstFrame: ({ relative }: { relative: string }) => `Новая попытка с первой опорой из ${relative} создана`,
    folderDeleted: ({ relative }: { relative: string }) => `Папка ${relative} удалена`
  },
  useProductionWorkflow: {
    ownSaved: 'Сохранено и принято.',
    proposalReady: ({ stage }: { stage: string }) => `${stage}: предложение агента готово. Откройте «${labels.reviewProposal}».`,
    proposalRefused: ({ stage }: { stage: string }) =>
      `${stage}: агент отказался подготовить предложение. Возможно, в сценарии есть противоречия. Причина — в «${labels.reviewProposal}».`,
    proposalInvalid: ({ stage, message }: { stage: string; message?: string }) =>
      `${stage}: результат агента требует исправления.${message ? ` ${message}` : ''}`,
    proposalFailed: ({ stage, failed, message }: { stage: string; failed: boolean; message?: string }) =>
      `${stage}: задание агента ${failed ? 'завершилось с ошибкой' : 'прервано'}.${message ? ` ${message}` : ''}`,
    jobFailed: ({ task, failed }: { task: string; failed: boolean }) => `${task}: задание агента ${failed ? 'завершилось с ошибкой' : 'прервано'}.`,
    proposalCancelled: ({ stage }: { stage: string }) => `${stage}: подготовка остановлена.`,
    applied: commonTexts.proposal.appliedSentence,
    discarded: 'Предложение отклонено.',
    scenarioFixed: 'Исправления внесены в сценарий.',
    requestChanged: 'Запрос изменён: проверьте его и стоимость перед отправкой.'
  },
  useRequestQuote: {
    quoteMismatch: 'Оценка относится к другому запросу. Откройте попытку заново.'
  },
  acceptResultDialog: {
    sheetPending: 'Ищем начало сцены после листа…',
    sheetStart: (frame: { frame: number; seconds: string }) => `Предлагаем начать после листа с отметки «${cutFrameTime(frame)}». Границы можно изменить.`,
    title: ({ shot }: { shot: string }) => `Принять результат ${shot}`,
    replace: 'Заменить комплект',
    accept: labels.accept,
    pending: 'Дождитесь завершения приёмки.',
    fullMismatch: 'Выберите участок оригинала и подгоните его под окно плана.',
    cutInputsInvalid: 'Исправьте отмеченные поля участка.',
    resultUnconfirmed: 'Данные показанного результата не подтверждены: обновите попытку и откройте приёмку заново.',
    speechRequired: 'Это речевой план: сначала подготовьте WAV речи в блоке «Речь» этой попытки.',
    replacementRequired: 'Отметьте «Заменить принятый комплект этим результатом».',
    replacementDescription: ({ shot }: { shot: string }) =>
      `У плана ${shot} уже есть принятый комплект. Новый результат займёт его место в assets/shots, а прежний комплект целиком переедет в assets/replaced/${shot}: оригинал, монтаж, опоры и промпт сохранятся, но в сборку он больше не войдёт. Аниматик после замены нужно пересобрать.`,
    replaceCheckbox: 'Заменить принятый комплект этим результатом',
    durationMismatch: ({ original, window }: { original: { frames: number; seconds: string }; window: { frames: number; seconds: string } }) =>
      `Длина оригинала (${cutFramesTime(original)}) не совпадает с окном плана (${cutFramesTime(window)}), поэтому принять его целиком нельзя. Подгоните участок под окно плана.`,
    frameMismatch: ({ width, height, rate, fps }: { width: number; height: number; rate: string; fps: number }) =>
      `Видео ${width}×${height}, ${rate} к/с не совпадает с кадром проекта 1920×1080 и частотой ${fps} к/с, поэтому принять его целиком нельзя. При сборке участка видео будет приведено к кадру и частоте проекта.`,
    section: 'Монтажный участок',
    full: `Оригинал целиком совпадает с окном плана`,
    cut: `Участок оригинала (кадры проекта, конец исключительно)`,
    cutStart: 'Начало, кадр',
    cutEnd: 'Конец, кадр',
    speed: 'Скорость',
    speedHint: 'множитель, например 1 или 0,8',
    speedParts: 'Скорость по частям',
    speedPartsHint: 'Своя скорость у каждой части участка: например, замедлить неподвижное начало и оставить рывок в реальной скорости.',
    partEnd: ({ index }: { index: number }) => `Конец части ${index}, кадр`,
    partSpeed: ({ index }: { index: number }) => `Скорость части ${index}`,
    partLast: (end: { frame: number; seconds: string }) => `до конца участка, ${cutFrameTime(end)}`,
    addPart: 'Добавить часть',
    addPartHint: 'Разделить последнюю часть пополам: у новой части та же скорость',
    removePart: ({ index }: { index: number }) => `Убрать часть ${index}`,
    partsMinimum: 'Частей не меньше двух: для одной скорости выключите «Скорость по частям».',
    holdFirst: 'Удержать первый кадр, кадров',
    holdLast: 'Удержать последний кадр, кадров',
    fitEnd: 'Подогнать конец под окно',
    fitEndHint:
      'Подставить конец участка, при котором с этими началом, скоростью и удержаниями план совпадёт с окном; если точного конца при этой скорости нет, недостающие кадры добавятся к удержанию последнего кадра',
    fitEndHeld: ({ frames, speed }: { frames: number; speed: string }) =>
      `Точного конца при скорости ${speed} нет: не хватало ${countLabel(frames, 'кадра', 'кадров', 'кадров')} — ${frames === 1 ? 'он добавлен' : 'они добавлены'} к удержанию последнего кадра.`,
    fitEndNoWindow: 'Длина окна плана неизвестна.',
    fitEndInvalid: 'Укажите скорость дробью, например 1 или 0,8, и удержания целыми кадрами; концы частей — по возрастанию.',
    fitEndHolds: 'Удержания уже занимают всё окно плана: уменьшите их.',
    fitEndParts: 'Части до последней вместе с удержаниями уже занимают всё окно плана: сократите их или уменьшите удержания.',
    fitEndOriginal: ({ needed, original }: { needed: { frame: number; seconds: string }; original: { frames: number; seconds: string } }) =>
      `Оригинала не хватает: нужен конец ${cutFrameTime(needed)}, а в оригинале ${cutFramesTime(original)}. Сдвиньте начало раньше, увеличьте скорость или удержите кадр.`,
    fitSpeed: 'Подогнать скорость под окно',
    fitSpeedHint:
      'Подставить скорость до сотых, при которой участок с этими началом, концом и удержаниями займёт окно плана; если точной скорости нет, недостающие кадры добавятся к удержанию последнего кадра',
    fitSpeedHeld: ({ frames, speed }: { frames: number; speed: string }) =>
      `Точной скорости до сотых нет: при ${speed} не хватало ${countLabel(frames, 'кадра', 'кадров', 'кадров')} — ${frames === 1 ? 'он добавлен' : 'они добавлены'} к удержанию последнего кадра.`,
    fitSpeedInvalid: 'Поставьте конец участка позже начала (концы частей — по возрастанию), удержания — целыми кадрами.',
    fitSpeedParts: 'Части до последней вместе с удержаниями уже занимают всё окно плана: сократите их или уменьшите удержания.',
    speedOutsideCalm: ({ speeds }: { speeds: string }) =>
      `Скорость ${speeds} — вне спокойного диапазона 0,7–1,2: замедление и ускорение заметны на быстром движении. Посмотрите участок под песню перед приёмкой.`,
    original: (original: { frames: number; seconds: string }) =>
      `Оригинал в кадрах проекта: ${cutFramesTime(original)}. Конец участка — не дальше кадра ${original.frames}.`,
    fromStart: 'От начала оригинала',
    fromStartHint: 'Поставить участок длиной в окно плана с начала оригинала, с этими скоростью и удержаниями',
    toEnd: 'До конца оригинала',
    toEndHint: 'Поставить участок длиной в окно плана так, чтобы он кончался концом оригинала, с этими скоростью и удержаниями',
    edgeParts: 'При скорости по частям участок к краю не ставится: двигайте границы частей вручную или выключите «Скорость по частям».',
    edgeNoOriginal: 'Длина оригинала неизвестна.',
    edgeOriginal: ({ needed, original }: { needed: { frames: number; seconds: string }; original: { frames: number; seconds: string } }) =>
      `Оригинала не хватает: участку под окно нужно ${cutFramesTime(needed)}, а в оригинале ${cutFramesTime(original)}. Увеличьте скорость или удержите кадр.`,
    beyondOriginal: (end: { frame: number; seconds: string }) =>
      `Конец участка дальше оригинала. Последний допустимый конец: ${cutFrameTime(end)}. Сборка такой участок не примет.`,
    setLastEnd: ({ frame }: { frame: number }) => `Поставить кадр ${frame}`,
    beyondReason: 'Конец участка дальше оригинала: поправьте его.',
    edgeInvalid: 'Укажите скорость дробью, например 1 или 0,8, и удержания целыми кадрами.',
    edgeHeld: ({ frames }: { frames: number }) =>
      `Точно в окно при этой скорости не попасть: не хватало ${countLabel(frames, 'кадра', 'кадров', 'кадров')} — ${frames === 1 ? 'он добавлен' : 'они добавлены'} к удержанию последнего кадра.`,
    unavailable: ({ labels, reason }: { labels: string[]; reason: string }) =>
      `${labels.map((label) => `«${label}»`).join(', ')} — ${labels.length === 1 ? 'недоступна' : 'недоступны'}: ${reason}`,
    recutTitle: ({ shot }: { shot: string }) => `Изменить участок ${shot}`,
    recutConfirm: 'Изменить участок',
    recutConsequences:
      'Новый участок соберётся из оригинала принятого комплекта: без повторной загрузки и новой записи расхода. Заменятся только принятое видео и рецепт участка; оригинал, опоры, промпт и сведения о получении видео останутся. Эффект плана устареет и подождёт на странице «Эффекты» с прежними параметрами; аниматик нужно пересобрать.',
    preview: 'Показать участок под песню',
    previewHint: 'Собрать участок с этими границами, скоростью и удержаниями так, как его примет приёмка, и наложить звук окна песни',
    previewMismatch: 'Участок должен давать ровно окно плана: поправьте его по итогу участка.',
    previewLoading: 'Участок собирается.',
    previewProgress: ({ seconds }: { seconds: number }) => `Участок собирается… ${seconds} с`,
    previewStale:
      'Ролик ниже собран с прежними границами, скоростью или удержаниями. Чтобы увидеть участок с новыми значениями, нажмите «Показать участок под песню» ещё раз.',
    previewNoAudio: 'Файла песни нет: участок показан без звука.',
    previewLabel: 'Участок в плане под песню',
    previewLines: 'Строки песни в окне плана',
    previewNoLines: 'В окне плана нет строк песни.',
    previewLine: ({ text, start }: { text: string; start: string }) => `${start} с — ${text}`,
    /** Подсказка под границей участка: её кадр и секунды; за оригиналом — ошибка поля. */
    cutFrame: cutFrameTime,
    cutFrameBeyond: (frame: { frame: number; seconds: string }) => `${cutFrameTime(frame)}, дальше оригинала`,
    cutResultFit: (length: { frames: number; seconds: string }) => `В плане: ${cutFramesTime(length)}, ровно окно плана.`,
    cutResultShort: ({ frames, window, missing }: { frames: number; window: number; missing: number }) =>
      `В плане: ${frames} из ${countLabel(window, 'кадра', 'кадров', 'кадров')} окна — не хватает ${missing}: нажмите «Подогнать конец под окно» или «Подогнать скорость под окно», либо удержите последний кадр.`,
    cutResultLong: ({ frames, window, extra }: { frames: number; window: number; extra: number }) =>
      `В плане: ${countLabel(frames, 'кадр', 'кадра', 'кадров')} вместо ${window} в окне — лишних ${extra}: нажмите «Подогнать конец под окно» или «Подогнать скорость под окно».`,
    cutResultLength: (length: { frames: number; seconds: string }) => `В плане: ${cutFramesTime(length)}.`,
    cutResultInvalid:
      'Длину результата не посчитать: конец участка должен быть позже начала, концы частей — по возрастанию и раньше конца участка, скорость — положительная дробь, например 1 или 0,8.',
    consequences: `Оригинал, принятый монтаж, кадры, промпт и сведения о приёмке будут сохранены в комплекте плана. Попытки с подготовленными неотправленными запросами сохранятся. Приложение удалит остальные доступные для очистки попытки и обновит карточки и списки.`,
    /** Перечень удаляемых попыток, за которые заплачено (production.acceptCleanup): называется до нажатия «Принять». */
    cleanupHeading: 'При приёмке удалятся эти оплаченные попытки',
    cleanupItem: ({ label, parts, price }: { label: string; parts: string; price: string }) => `${label}: ${parts} — ${price}`,
    cleanupParts: ({ video, uploaded, images }: { video: boolean; uploaded: boolean; images: number }) =>
      [
        video ? 'оригинал генерации' : '',
        uploaded ? 'загруженное видео' : '',
        images ? countLabel(images, 'оплаченная опора', 'оплаченные опоры', 'оплаченных опор') : ''
      ]
        .filter(Boolean)
        .join(', '),
    /** amounts — известные суммы через « + »; unknown — часть суммы неизвестна. */
    cleanupPrice: ({ amounts, unknown }: { amounts: string; unknown: boolean }) =>
      amounts ? (unknown ? `не меньше ${amounts}` : amounts) : 'сумма неизвестна',
    cleanupFooter:
      'Кредиты не возвращаются, а папки попыток не хранятся в истории проекта. Номер генерации останется в журнале расхода: по нему оригинал можно скачать заново из истории сервиса, пока сервис её хранит. Нужный оригинал скопируйте до приёмки.'
  },
  keyframeNoteScopeField: {
    following: 'Учесть и для следующих опор',
    followingHint: 'Замечание передаётся агенту при создании этой опоры и опор после неё по порядку; более ранним опорам — нет.',
    singleHint: 'Замечание передаётся агенту только при создании этой опоры.',
    lastHint: 'Это последняя опора попытки: следующих опор нет, замечание передаётся агенту только при её создании.'
  },
  keyframeNotes: {
    heading: ({ active }: { active: number }) => `Замечания к опорам · ${active}`,
    description: ({ inactive }: { inactive: number }) =>
      `Агент получает их в задании создания опоры. Замечание «только Kxx» учитывается при создании этой опоры, «Kxx и следующие» — также при создании опор после неё по порядку, но не более ранних.${inactive ? ` Снятых замечаний: ${inactive}, они больше не передаются.` : ''}`,
    allFrames: 'все',
    followingFrames: ({ frame }: { frame: string }) => `${frame} и следующие опоры`,
    allFramesLabel: 'все опоры',
    singleFrame: ({ frame }: { frame: string }) => `только ${frame}`,
    singleFrameLabel: 'только одна опора',
    removeFrame: ({ frame }: { frame: string }) => `Снять замечание к ${frame}`,
    removeAll: 'Снять замечание ко всем опорам',
    removeHint: 'Снять замечание: агент перестанет его получать'
  },
  inputLimits: {
    shotFramesTitle: 'Не все кадры из «Непрерывности» доступны как референсы',
    shotFrames: ({ frames, limit }: { frames: { shot: string; position: 'first' | 'last' }[]; limit: number }) => {
      const shots = [...new Set(frames.map((frame) => frame.shot))];
      const named = shots.map((shot) => {
        const positions = frames.filter((frame) => frame.shot === shot).map((frame) => frame.position);
        return positions.length > 1 ? `${shot} — оба кадра` : `${shot} — ${positions[0] === 'first' ? 'первый' : 'последний'} кадр`;
      });
      return `Для опор агент может использовать не больше ${countLabel(limit, 'кадра', 'кадров', 'кадров')} других планов. Вне списка — ${named.join(', ')}. Чтобы включить их, уберите менее важные планы из «Непрерывности». Дополнительные кадры для просмотра движения в этот лимит не входят.`;
    },
    referencesTitle: ({ frame, kept, total }: { frame: string; kept: number; total: number }) =>
      `${frame}: войдут ${kept} из ${countLabel(total, 'референса', 'референсов', 'референсов')}`,
    references: ({ names, limit, mandatory, provider }: { names: string[]; limit: number; mandatory: number; provider: string }) =>
      `${provider} принимает не больше ${countLabel(limit, 'картинки', 'картинок', 'картинок')}, ${mandatory} из них занимают утверждённые опоры, прежний вариант и схема композиции. Не войдут: ${names.join(', ')}. Если они нужны этой опоре, уберите из её референсов в описании менее важные.`
  },
  promptLimit: {
    title: 'Видеопромпт длиннее предела провайдера',
    description: ({ chars, limit, provider }: { chars: number; limit: number; provider: string }) =>
      `${countLabel(chars, 'символ', 'символа', 'символов')} при пределе ${limit} у ${provider}. Утвердить такой промпт нельзя: верните его агенту на доработку.`,
    approveReason: ({ chars, limit }: { chars: number; limit: number }) => `Промпт длиннее предела провайдера: ${chars} из ${limit} символов.`,
    reviseNote: ({ chars, limit }: { chars: number; limit: number }) =>
      `Сократи видеопромпт до ${limit} символов (сейчас ${chars}), сохранив действие, опоры и важные детали.`
  },
  promptVariants: {
    view: 'Вариант видеопромпта',
    original: 'Оригинал',
    translation: 'Перевод',
    originalHint: 'Промпт на языке провайдера видео, как его написал агент. Он утверждается и уходит в запрос',
    translationHint: 'Тот же промпт по-русски, только для чтения',
    sentTranslationHint:
      'Промпт утверждён раньше с переводом к отправке. Чтобы отправить оригинал, верните видеопромпт на доработку и утвердите заново: утверждается оригинал.',
    selected: ({ translation }: { translation: boolean }) => `К отправке: ${translation ? 'перевод' : 'оригинал'}`,
    sent: ({ translation }: { translation: boolean }) => `Отправлен: ${translation ? 'перевод' : 'оригинал'}`
  },
  videoDraft: {
    choice: 'Съёмка для этой попытки',
    draft: 'Черновик 480p',
    direct: 'Сразу в 1080p',
    draftHint:
      'Черновик 480p подходит для просмотра и пробы стыков. Принять его в клип нельзя. Пока сервис разрешает, по нему можно отдельно заказать финал 1080p. Точное совпадение не гарантировано.',
    directHint: 'Сервис сразу снимет видео в 1080p. Черновик для этого не нужен.',
    resultHint:
      'Черновик можно посмотреть с соседними планами. Для приёмки нужен финал. Перед отправкой вы отдельно подтвердите его стоимость. Движение и кадрирование могут измениться.',
    expires: (tip: string) => `Срок заказа финала по данным сервиса — ${tip}`,
    unknownExpiry: 'Сервис не указал срок заказа финала.',
    manual: 'Загруженное вручную видео нельзя связать с работой сервиса для заказа финала.',
    recheck: (problem: string) => `По последним данным финал недоступен. ${problem} Перед заказом приложение проверит доступность ещё раз.`,
    reviseHint: 'Опишите, что изменить в постановке. Агент начнёт работу после подтверждения.',
    order: 'Заказать финал 1080p',
    orderHint: 'Открыть попытку финала по этому черновику. Кредиты пока не списываются.',
    source: (id: string) => `Черновик 480p · задание ${id}`,
    final: 'Финал 1080p по черновику',
    finalHint:
      'Сервис получит ссылку на выбранную работу. Исходный промпт и материалы показаны для справки. Для изменения промпта начните новую съёмку. Движение и кадрирование финала могут отличаться от черновика.',
    confirm: 'Подтвердите заказ финала 1080p',
    confirmHint: 'Проверьте выбранный черновик и стоимость. Подтверждение разрешает один заказ финала.',
    requestHint: '«Отправить» откроет отдельное подтверждение стоимости финала.',
    prompt: 'Промпт черновика',
    inputs: 'Материалы черновика'
  },
  requestChangeDialog: {
    open: 'Изменить',
    openHint: 'Выбрать другую модель или параметры: приложение соберёт запрос заново, агент не нужен',
    title: ({ shot }: { shot: string }) => `Изменить запрос ${shot}`,
    description:
      'Изменения действуют только для этой попытки. Длительность, пропорции и материалы останутся прежними. Перед отправкой вы увидите параметры и стоимость запроса.',
    model: 'Модель',
    modelHint: 'Модели, которые не примут опоры, длительность или настройки плана, выключены с причиной.',
    confirm: 'Изменить запрос',
    loading: 'Загружаются модели провайдера.',
    rebuilding: 'Пересборка запроса',
    unchanged: 'Выберите другую модель или значение параметра.',
    noParameters: 'У этой модели нет параметров для выбора.',
    yes: 'Да',
    no: 'Нет'
  },
  keyframeReopenDialog: {
    title: ({ frame }: { frame: string }) => `Вернуть опору ${frame} на доработку`,
    description: ({ frame }: { frame: string }) =>
      `Утверждение ${frame} будет снято, файл кандидата уйдёт в прежние варианты. Опору нужно создать заново кнопкой «Создать ${frame}» на шаге «Опоры», затем снова утвердить; видеопромпт после этого согласуется заново. Чтобы поставить свой файл, закройте окно и нажмите «Свой файл» на карточке опоры.`,
    confirm: labels.reopenFrame,
    note: 'Что исправить в опоре',
    placeholder: 'Например: сохранить одежду героя из предыдущего плана, свет — тёплый вечерний.',
    hint: 'Необязательно. Замечание сохраняется в попытке и передаётся агенту при создании опоры; без него опора создаётся по действующим замечаниям.'
  },
  packageCard: {
    retry: ({ attempt }: { attempt: string | undefined }) => `повтор ${attempt}`,
    lastAnswer: ({ label, note }: { label: string | null | undefined; note?: string }) => `последний ответ: ${label ?? ''}${note ? ` («${note}»)` : ''}`,
    description: labels.description,
    promptTitle: ({ approved, characters }: { approved: boolean; characters: number }) =>
      `Видеопромпт ${approved ? '· принят' : '· не принят'} · ${countLabel(characters, 'символ', 'символа', 'символов')}`,
    discard: 'Отказаться от попытки',
    delete: 'Удалить попытку',
    /** uploaded — в попытке видео, загруженное пользователем: оно удаляется, а его стоимость уходит из расхода плана. */
    discardFolder: ({ relative, paid, uploaded }: { relative: string; paid: boolean; uploaded?: { cost: string | null } | null }) =>
      `Папка ${relative} будет удалена безвозвратно вместе с запросом, опорами и промптом${paid ? ', включая оплаченный оригинал генерации: кредиты не возвращаются' : ''}${uploaded ? `, включая загруженное видео${uploaded.cost ? `; его стоимость (${uploaded.cost}) уйдёт из расхода плана` : ''}` : ''}. Принятый комплект плана и исходники не затрагиваются; после удаления снова доступны новая подготовка и «Подготовить повтор».`
  },
  packageDecision: {
    /** Подтверждение «Доработать с агентом»: ответ записывается сразу, затем запускается агент. */
    reviseConfirmTitle: 'Записать ответ «Доработать» и запустить агента?',
    reviseConfirmDescription:
      'На вопрос шага сразу запишется ответ «Доработать» с вашим замечанием. Затем агент доработает результат и подготовит новое предложение.',
    reviseConfirm: 'Записать и доработать',
    approveHint: ({ frame }: { frame: string }) =>
      `Утверждает опору ${frame}: она станет референсом следующих опор, приложение спросит о следующем готовом кандидате.`,
    reviseHint: ({ frame }: { frame: string }) =>
      `Снимает кандидата ${frame} и сохраняет замечание; опору создайте заново кнопкой «Создать ${frame}» на шаге «Опоры».`,
    approve: ({ frame }: { frame: string }) => `Утвердить ${frame}`,
    approveDescription: 'Утвердить описание',
    approveDescriptionHint: 'Утверждает описание и предложенные картинки: следующий шаг — «Референсы», где их можно убрать или заменить.',
    revise: ({ frame }: { frame: string }) => `Доработать ${frame}`,
    frame: ({ frame }: { frame: string }) => `Опора ${frame}`,
    candidateHint: ({ frame }: { frame: string }) =>
      `Кандидат ${frame} показан на карточке опоры выше (щелчок открывает его крупно). Опоры утверждаются по одной: «Утвердить ${frame}» утверждает только её, «Доработать ${frame}» снимает кандидата, а обязательное замечание получит агент при повторном создании опоры кнопкой «Создать ${frame}» на шаге «Опоры».`,
    workflowHint: `Эту попытку ведёт приложение: нажатие кнопки сразу записывает ответ и выполняет действие. «Отправить» открывает подтверждение стоимости перед списанием, «Принять» открывает приёмку. «Доработать» открывает поле замечания: агент получит его и доработает материал. Текст запроса здесь не редактируется.`,
    frameNote: ({ frame }: { frame: string }) => `Что исправить в опоре ${frame}`,
    note: 'Что нужно исправить',
    frameExample: 'Например: сохранить одежду героя из предыдущего плана, камера ниже, свет тёплый вечерний.',
    example: 'Например: укажите, что изменить в показанных материалах и каким должен быть результат.',
    frameNoteHint: ({ frame }: { frame: string }) =>
      `Обязательно для «Доработать ${frame}». Замечание сохранится в списке замечаний к опорам и будет передано агенту при создании ${frame}.`,
    noteHint: 'Опишите нужные изменения: агент начнёт доработку сразу после нажатия кнопки. Изображения и видео согласуются отдельно.',
    submissionUnknown: 'Исход отправки этой попытки ещё не известен: дождитесь его или разберите в блоке получения выше.',
    frameNoteRequired: ({ frame }: { frame: string }) => `Опишите в поле выше, что исправить в опоре ${frame}.`,
    noteRequired: 'Опишите в поле выше, что нужно исправить.',
    noteFilled: 'Сначала отправьте или очистите замечание.'
  },
  shotFrame: {
    open: 'Взять кадр',
    openHint: ({ id }: { id: string }) => `Поставить кандидатом ${id} кадр принятого плана, например последний кадр предыдущего для непрерывного стыка`,
    noShots: 'В клипе ещё нет принятых планов с видео: кадр взять не из чего.',
    /** Кадр для окна «Исправить деталь»: он становится картинкой правки, а не кандидатом опоры. */
    openHintEdit: 'Добавить картинкой правки кадр принятого плана, например соседнего',
    openHintSheet: 'Добавить в библиотеку редактора кадр принятого плана',
    titleSheet: 'Кадр принятого плана для листа',
    introSheet: 'Кадр без эффектов сохранится в загрузках и попадёт в библиотеку редактора. Можно выбрать другой план и номер кадра.',
    titleEdit: 'Кадр принятого плана для правки',
    introEdit: 'Кадр берётся из принятого участка без эффектов и добавляется картинкой правки видео.',
    title: ({ id }: { id: string }) => `Кадр принятого плана для ${id}`,
    intro: ({ id }: { id: string }) =>
      `Кадр берётся из принятого участка без эффектов и становится кандидатом ${id}, как свой файл: его нужно утвердить. Прежняя опора уходит в прежние варианты.`,
    shot: 'План',
    shotOption: ({ id, title }: { id: string; title: string }) => (title ? `${id} · ${title}` : id),
    frame: 'Номер кадра',
    frameInteger: 'Введите целый номер кадра.',
    frameInvalid: 'Исправьте номер кадра.',
    frameRange: ({ last }: { last: number }) => `От 0 до ${last}`,
    first: 'Первый',
    last: 'Последний',
    position: ({ frame, seconds }: { frame: number; seconds: string }) => `Кадр ${frame} · ${seconds} с принятого участка`,
    preview: ({ shot }: { shot: string }) => `Кадр плана ${shot}`,
    saving: 'Кадр сохраняется'
  },
  packageKeyframes: {
    /** Прежние варианты опоры: доработка или свой файл не стирают прежний, его можно вернуть кандидатом. */
    variants: ({ count }: { count: number }) => `Прежние варианты: ${count}`,
    variantsHint: ({ id }: { id: string }) => `Варианты ${id}, заменённые доработкой или своим файлом: любой можно вернуть кандидатом`,
    variantsTitle: ({ id }: { id: string }) => `Прежние варианты ${id}`,
    variantsIntro: ({ id }: { id: string }) =>
      `Хранятся пять последних вариантов. Возвращённый вариант станет кандидатом ${id} и потребует утверждения, а текущая опора сама уйдёт в прежние варианты. Если ${id} уже утверждена, видеопромпт согласуется заново.`,
    variantLabel: ({ id, time }: { id: string; time: string }) => `${id}, заменён ${time}`,
    variantSaved: ({ time }: { time: string }) => `Заменён ${time}`,
    variantCurrent: ({ id }: { id: string }) => `Текущая ${id}`,
    variantsGalleryKind: 'Прежний вариант опоры',
    restore: 'Вернуть этот вариант',
    restoreHint: ({ id }: { id: string }) => `Сделать этот вариант кандидатом ${id}; текущая опора уйдёт в прежние варианты`,
    copyRestore: ({ id, source }: { id: string; source: string }) => `${id} повторяет ${source}: прежний вариант возвращают у ${source}`,
    reopenHint: ({ id }: { id: string }) => `Снять утверждение ${id} и создать опору заново, при необходимости с замечанием`,
    replace: 'Свой файл',
    replaceHint: ({ id }: { id: string }) =>
      `Поставить свой файл кандидатом ${id} без замечания: прежняя опора уйдёт в прежние варианты, видеопромпт согласуется заново`,
    replaceTitle: ({ id }: { id: string }) => `Изображение опоры ${id}`,
    /** Опора плана, повторяющая другую кадр в кадр (copyOf): её не создают, а копируют файлом источника. */
    copyOf: ({ source }: { source: string }) => `Копия ${source}`,
    copyPending: ({ source }: { source: string }) => `Появится после утверждения ${source}`,
    copyReopen: ({ id, source }: { id: string; source: string }) =>
      `${id} повторяет ${source}: верните на доработку ${source}, копия обновится после её утверждения`,
    /** Опора — кадр принятого монтажа другого плана (copyOf с путём кадра): её задаёт описание. */
    shotFrame: ({ shot, position }: { shot: string; position: 'first' | 'last' }) =>
      position === 'first' ? `Первый кадр плана ${shot}` : `Последний кадр плана ${shot}`,
    shotFramePending: 'Появится после утверждения описания',
    shotFrameReopen: ({ id }: { id: string }) => `${id} взята из принятого монтажа другого плана: чтобы её заменить, доработайте описание`,
    missing: 'не создана',
    candidate: 'кандидат ждёт решения',
    pending: 'вопрос ниже: утвердить?',
    approved: 'утверждена',
    promptApproved: 'Видеопромпт уже утверждён по этим опорам: исправленную опору создайте в новой попытке («Подготовить повтор»).',
    requestPrepared: 'Запрос видео уже подготовлен по этим опорам: исправленную опору создайте в новой попытке.',
    imagePending: 'Сначала завершите отправку изображения и выберите её результат.',
    candidateLabel: ({ id, role, timeSeconds, approved }: { id: string; role: string; timeSeconds: number; approved: boolean }) =>
      `${id} · ${role} · ${timeSeconds} с · ${approved ? 'утверждена' : 'кандидат, не принят'}`,
    heading: ({
      approved,
      frames,
      requestSeconds,
      windowSeconds
    }: {
      approved: number;
      frames: number;
      requestSeconds?: number | null;
      windowSeconds?: number;
    }) => `Опоры · утверждено ${approved} из ${frames}${requestSeconds ? ` · запрос ${requestSeconds} с на окно ${windowSeconds} с` : ''}`,
    hint: `Опоры создаются и утверждаются по одной; утверждённые передаются агенту референсами следующих. Щелчок по миниатюре открывает её крупно.`,
    fileMissing: commonTexts.media.fileMissing,
    notCreated: 'ещё не создана',
    frameCaption: ({ role, timeSeconds }: { role: string; timeSeconds: number }) => `${role} · ${timeSeconds} с`,
    reopen: labels.reopenFrame,
    galleryKind: commonTexts.media.keyframe
  },
  packageRequest: {
    probeTitle: 'Проба в меньшем разрешении',
    probeAdvice:
      'Чтобы сначала оценить движение, нажмите «Изменить». У совместимых моделей можно выбрать черновик 480p для одной попытки. Перед отправкой проверьте модель и стоимость.',
    technical: 'Технические подробности',
    command: 'Команда',
    apiParameters: 'Параметры API',
    sendHint: 'Платная отправка из приложения',
    providerMissing: ({ providerTitle }: { providerTitle: string }) => `${providerTitle} не найден: проверьте его на странице «Инструменты».`,
    provider: 'Провайдер генерации',
    image: 'Запрос изображения',
    video: 'Запрос видео',
    parameter: `Параметр`,
    value: `Значение`,
    executor: `Исполнитель`,
    unspecified: 'не указан',
    frame: `Опорный кадр`,
    model: `Модель`,
    inputs: labels.inputs,
    attempt: `Попытка`,
    attemptStatus: ({ status, generationId }: { status: string; generationId: string | null }) => `${status}${generationId ? ` · ID ${generationId}` : ''}`,
    hash: `Хеш запроса (SHA-256)`,
    send: labels.send
  },
  packageResult: {
    decisionRequired: 'Сначала ответьте на вопрос попытки.',
    selectionUnavailable: 'Попытка уже не ждёт выбора варианта опоры.',
    resultUnconfirmed: 'Данные показанного результата не подтверждены: обновите страницу.',
    candidateLabel: ({ frame, variant }: { frame: string; variant: number }) => `${frame}вариант ${variant} · кандидат, не принят`,
    summaryLabel: ({ filename }: { filename: string | number }) => `Техническая сводка · ${filename}`,
    heading: `Результат`,
    galleryKind: 'Вариант опорного кадра',
    select: `Выбрать как опору`,
    selectionHint: `Выбор сохраняет оригинал кандидатом опоры. Утвердить её нужно отдельно: приложение задаст вопрос об этой опоре.`,
    summary: 'Техническая сводка',
    createSummary: `Сделать техническую сводку`
  },
  packageResume: {
    interrupted: 'Копирование прервалось. Выберите те же оригиналы в том же порядке, чтобы завершить загрузку.',
    partialTitle: 'Все готовые варианты выбраны?',
    partialConfirm: 'Заказ завершён, выбраны все',
    partial: ({ count, ordered }: { count: number; ordered: number }) =>
      `Выбрано файлов — ${count} из ${ordered}. Подтвердите, только если в истории сервиса заказ завершён и других готовых вариантов нет. Позже добавить пропущенный оригинал к этой попытке не получится.`,
    orderFailed:
      'Заказ завершён с ошибкой. Получить результат нельзя. Чтобы начать заново, выберите «Другие действия» → «Новая попытка с описания». Для новой отправки потребуется отдельно подтвердить стоимость.',
    saved: (count: number) => `Сохранено файлов: ${count}. Продолжение не создаст новый заказ и не потребует повторной оплаты.`,
    finishReset: 'Завершить возврат к запросу',
    resetPending: 'Отсутствие генерации уже отмечено. Завершите возврат к запросу: перед отправкой потребуются новая оценка стоимости и подтверждение.',
    unknownDescription: ({ title, history }: { title: string; history: string }) =>
      `Исход отправки неизвестен: ${title} мог создать задание и списать кредиты, но приложение не получило ID задания, а узнать его позже нельзя. Проверьте сами: откройте ${history} и найдите генерацию с промптом этой попытки, созданную во время её отправки.`,
    recoveryDescription:
      'Нашли — скачайте оригинал и загрузите его сюда: он станет результатом попытки без новой оплаты. Не нашли — отметьте, что задание не создано, и отправьте запрос заново с новым подтверждением стоимости. Если генерация ещё в работе, дождитесь её завершения в истории.',
    providerMissing: ({ title }: { title: string }) => `Программа ${title} не найдена: проверьте её на странице «Инструменты».`,
    service: 'сервиса',
    imageHistory: 'Изображение из истории генераций',
    videoHistory: 'Видео из истории генераций',
    image: labels.image,
    video: 'Видео MP4',
    receivingImage: ({ frameId }: { frameId: string | undefined }) => `Получение изображения${frameId ? ` · опора ${frameId}` : ''}`,
    receivingVideo: 'Получение видео',
    history: ({ title }: { title: string }) => `историю генераций ${title}`,
    upload: `Загрузить результат вручную`,
    notCreated: labels.notCreated,
    notCreatedTitle: 'Задание не создано?',
    notCreatedConfirm: labels.notCreated,
    notCreatedDescription: ({ title }: { title: string }) =>
      `Отмечайте, только если генерации нет в истории ${title}. Попытка снова станет неотправленной, и на вопрос об отправке можно будет ответить заново: потребуется новая оценка стоимости и отдельное подтверждение.`,
    duplicateWarning: `Если задание всё-таки было создано, повторная отправка спишет кредиты ещё раз.`,
    resume: `Продолжить получение`
  },
  packageRevisionNotice: {
    frameTitle: `Опора возвращена на доработку`,
    frameDescription:
      'Замечание сохранено в списке «Замечания к опорам» и будет передано агенту при создании опоры. Создайте её заново кнопкой «Создать …» на шаге «Опоры». Доработка с агентом нужна, только если надо изменить само описание или промпты опор.',
    openPreparation: `Доработать описание`,
    title: `Попытка возвращена с замечанием`,
    description: 'Замечание сохранено в попытке. Если агент ещё не запускался, откройте доработку и запустите её на текущем шаге.',
    openRevision: `Открыть доработку`
  },
  packageSceneChanged: {
    sentReason: 'Попытка уже отправлялась по прежней постановке: подготовьте новую попытку.',
    blockedDescription: ({ reason }: { reason: string }) => `${reason} Пока это не решено, опоры, промпт и отправка для попытки недоступны.`,
    retain: `Оставить попытку для текущей постановки`,
    revise: `Доработать описание`,
    questionReason: 'У попытки есть неотвеченный вопрос: сначала ответьте на него.',
    newAttemptHint: 'Описание этой попытки не дорабатывается, пока открыт её вопрос. Новая попытка возьмёт текущую постановку, эта попытка останется как есть.',
    confirmTitle: 'Оставить попытку для текущей постановки?',
    description:
      'Описание, опоры, видеопромпт и подготовленный запрос останутся как есть и будут считаться соответствующими текущему сценарию плана. Выбирайте это, если правка сценария их не меняет: например, сокращены формулировки или исправлена опечатка. Если изменились действие, положение героев или их состояние в кадре, лучше доработать описание.',
    confirm: 'Оставить попытку'
  },
  productionFrameGenerationButton: {
    unavailable: ({ problem, choices }: { problem: string; choices: string }) => `${problem} Выберите ${choices} в настройках проекта.`,
    create: ({ frame, title }: { frame: string | null | undefined; title: string }) => `${frame ? `Создать ${frame}` : 'Создать опоры'} в ${title}`,
    /** Подтверждение генерации исполнителем: случайный клик не должен расходовать его лимит. */
    confirmTitle: ({ frame, title }: { frame: string | null | undefined; title: string }) => `${frame ? `Создать ${frame}` : 'Создать опоры'} в ${title}?`,
    confirmDescription: ({ frame, title }: { frame: string | null | undefined; title: string }) =>
      `${title} сгенерирует ${frame ? `изображение опоры ${frame}` : 'изображения опор'} по утверждённому описанию. Готовые изображения сразу станут кандидатами опор, утверждать их — вам. Генерация расходует лимит ${title}.`,
    confirm: ({ frame }: { frame: string | null | undefined }) => (frame ? `Создать ${frame}` : 'Создать опоры'),
    prepareRequest: ({ frame, title }: { frame?: string | null; title: string }) => `Подготовить запрос изображения${frame ? ` ${frame}` : ''} (${title})`,
    alternatives: ({ preceding, last }: { preceding: string; last: string | undefined }) => `${preceding} или ${last}`,
    provider: 'провайдера',
    unsupported: ({ provider }: { provider: string }) => `Провайдер изображений «${provider}» не поддерживается.`,
    missing: 'Провайдер изображений не задан.',
    createFrames: `Создать опоры`
  },
  frameActions: {
    title: ({ id }: { id: string }) => `Изображение опоры ${id}`,
    images: commonTexts.files.images,
    own: 'Свой файл',
    other: 'Другой файл',
    instructionOpen: 'Добавить указание',
    instruction: 'Указание агенту',
    instructionHint: 'Необязательно. Сохранится в замечаниях к опорам; у платного провайдера войдёт в промпт, который вы подтверждаете перед отправкой.',
    noPrompt: ({ id }: { id: string }) => `У опоры ${id} нет промпта. Загрузите её своим файлом или добавьте промпт в описании.`
  },
  staticShot: {
    heading: 'Сборка видео из опор',
    explanation:
      'Видео собирается из утверждённых опор без генерации и оплаты: базовая опора видна с начала плана, каждое состояние, если оно есть, сменяет предыдущее с указанного кадра. Обычно меняется только отличающаяся часть кадра; с растворением состояние плавно сменяет весь кадр (день в закат). Наезд, отъезд и панораму по опоре шире кадра задают параметры сборки. Опоры не изменяются.',
    loading: 'Загружаю сборку',
    states: 'Состояния',
    base: 'Базовая опора',
    state: ({ index }: { index: number }) => `Состояние ${index}`,
    fromFrame: 'С кадра',
    fromHint: ({ seconds }: { seconds: string }) => `с ${seconds}`,
    baseHint: 'Видна с начала плана',
    galleryKind: 'Опора сборки',
    dissolve: 'Растворение всего кадра, с',
    dissolveOff: '0 — меняется только отличие от базовой опоры',
    dissolveOn: ({ frames }: { frames: number }) => `Весь кадр сменяется за ${frames} кадров`,
    dissolveNumber: ({ frame }: { frame: string }) => `${frame}: растворение — число секунд не меньше 0`,
    dissolveEnd: ({ frame, end, last }: { frame: string; end: number; last: boolean }) =>
      last
        ? `${frame}: растворение должно закончиться не позже конца плана (${end} кадров)`
        : `${frame}: растворение должно закончиться не позже кадра смены следующей опоры (${end})`,
    planLength: ({ frames, seconds }: { frames: number; seconds: string }) => `В плане ${frames} кадров (${seconds}).`,
    params: 'Параметры сборки',
    paramsHint: 'Значения по умолчанию подходят для большинства кадров. Меняйте их, если смена задевает лишнее или видна граница.',
    range: ({ min, max }: { min: number; max: number }) => `Допустимо от ${min} до ${max}.`,
    build: 'Собрать предпросмотр',
    rebuild: 'Собрать заново',
    preview: 'Предпросмотр',
    previewVideo: 'Предпросмотр сборки из опор',
    fresh: 'Собран по текущим опорам и параметрам',
    stale: 'Устарел: опоры или параметры изменились',
    accept: 'Принять',
    acceptHint: 'Предпросмотр станет принятым видео плана. При очистке попыток сохранятся подготовленные неотправленные запросы.',
    accepted: 'План из опор принят',
    saved: 'Параметры сборки сохранены',
    dirty: 'Есть несохранённые правки',
    busy: 'Идёт операция со сборкой',
    noChanges: 'Правок нет',
    previewMissing: 'Сначала соберите предпросмотр',
    previewStale: 'Предпросмотр устарел: соберите его заново по текущим значениям',
    frameInteger: ({ frame }: { frame: string }) => `${frame}: кадр смены — целое число`,
    baseFromZero: 'Базовая опора видна с первого кадра плана',
    frameOrder: ({ frame, frames }: { frame: string; frames: number }) =>
      `${frame}: кадр смены должен быть позже предыдущего и раньше конца плана (${frames} кадров)`,
    paramRange: ({ title, min, max }: { title: string; min: number; max: number }) => `«${title}»: число от ${min} до ${max}`,
    retry: 'Повторить',
    confirmAcceptance: ({ shot }: { shot: string }) => `Принять сборку ${shot}`,
    replaceTitle: 'Заменить принятое видео',
    replaceDescription: ({ shot }: { shot: string }) =>
      `У ${shot} уже есть принятое видео. Прежний комплект переедет в assets/replaced, новый займёт его место.`,
    replace: 'Заменить',
    badge: 'Сборка из опор',
    badgeHint: 'Видео собирается приложением из опор-состояний: видеопромпта и платного запроса нет.'
  },
  shotSpend: {
    heading: 'Расход',
    /** Попытки (удалённые отдельно), отправки сервису и ручные генерации: ручная — не отправка, её загрузил пользователь. */
    sends: ({ attempts, removed, videos, images, manual }: { attempts: number; removed: number; videos: number; images: number; manual: number }) => {
      const sent = [videos - manual ? `видео: ${videos - manual}` : '', images ? `изображений: ${images}` : ''].filter(Boolean).join(', ');
      return [
        `${countLabel(attempts, 'попытка', 'попытки', 'попыток')}${removed ? `, удалено: ${removed}` : ''}`,
        sent ? `отправлено ${sent}` : '',
        manual ? `загружено вручную: ${manual}` : ''
      ]
        .filter(Boolean)
        .join(' · ');
    },
    /** Сумма в исходной единице: «24,5 кредита», «120 ₽», «3 ед.». */
    amount: ({ amount, unit }: { amount: number; unit: string | null }) => {
      const rounded = Math.round(amount * 100) / 100;
      const number = String(rounded).replace('.', ',');
      if (unit === 'credits') return `${number} ${plural(rounded, 'кредит', 'кредита', 'кредитов')}`;
      if (unit === 'RUB') return `${number} ₽`;
      if (unit === 'USD') return `${number} $`;
      return `${number} ${unit ?? 'ед.'}`;
    },
    manualSource: 'вне приложения',
    spent: 'Известный расход',
    noKnown: 'Сумма неизвестна',
    unknown: ({ count }: { count: number }) =>
      `Списание неизвестно у ${count} ${plural(count, 'отправки', 'отправок', 'отправок')}: фактический расход больше указанного`,
    unknownHint: 'Исход отправки неизвестен или сервис не сообщил списание. Такой расход не считается нулём; сумму можно указать самому.',
    unpriced: ({ count }: { count: number }) => `Цена не указана у ${count} ${plural(count, 'видео', 'видео', 'видео')}: фактический расход больше указанного`,
    open: 'Расход',
    openHint: 'Из чего сложилась стоимость плана: видео, отклонённые варианты и опоры. Здесь же указывается или исправляется своя цена',
    title: ({ shot }: { shot: string }) => `Расход ${shot}`,
    close: 'Закрыть',
    chipUnpriced: 'Цена не указана',
    chipUnpricedHint: 'Видео сделано вне приложения, а его цена не указана. Укажите её в окне «Расход»',
    chipUnknown: 'Списание неизвестно',
    chipUnknownHint: 'Сервис не сообщил, сколько списал. Сумму можно указать в окне «Расход»',
    chipNone: 'Без расхода',
    chipNoneHint: 'Платных отправок не было, цена своих опор не указана',
    chipSource: ({ source }: { source: string }) => `Источник: ${source}`,
    videos: 'Видео',
    frames: 'Опоры',
    videoSent: ({ source }: { source: string }) => `Видео · ${source}`,
    videoManual: 'Видео вне приложения',
    videoKit: 'Принятое видео',
    imageSent: ({ source }: { source: string }) => `Опора · ${source}`,
    ownFrame: ({ frame }: { frame: string }) => `Своя опора ${frame}`,
    draftSource: 'Черновик принятого финала',
    acceptedMark: 'принято',
    rejectedMark: 'отклонено',
    removed: 'попытка удалена',
    userAmount: 'указано вами',
    estimated: 'по оценке: сервис не сообщил списание, учтена цена, одобренная перед отправкой',
    noPrice: 'Цена не указана',
    unknownCharge: 'Списание неизвестно',
    ownNoPrice: 'Цена не указана',
    edit: 'Изменить',
    set: 'Указать',
    save: 'Сохранить',
    clear: 'Снять цену',
    cancel: 'Отмена',
    amountLabel: ({ label }: { label: string }) => `Стоимость: ${label}`,
    missing: 'План принят до начала учёта расхода: записи принятого видео нет. Укажите его цену, если она известна.',
    local: 'Видео собрано приложением из опор: без оплаты. В расход плана входят только опоры.',
    priceAccepted: 'Указать цену принятого видео',
    saved: 'Стоимость сохранена',
    acceptedTotal: ({ seconds, rejected }: { seconds: string; rejected: number }) =>
      `Принято ${seconds} с материала · ${rejected ? `отклонено вариантов: ${rejected}` : 'без отклонённых вариантов'}`,
    perSecond: 'Секунда принятого материала',
    loadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать расход плана: ${reason}`
  },
  fragmentPreview: {
    open: 'Фрагмент под музыку',
    openHint: 'Собрать подряд идущие планы под их участок песни, без генерации и без изменения приёмки',
    title: 'Фрагмент под музыку',
    description:
      'Принятые планы войдут своим видео, остальные — утверждёнными опорами или карточкой плана. Звук — участок песни от начала первого плана до конца последнего. Генерация не запускается, приёмка и аниматик не меняются.',
    from: 'Первый план',
    to: 'Последний план',
    window: ({ start, end }: { start: string; end: string }) => `Участок песни: ${start}–${end}`,
    build: 'Собрать',
    rebuild: 'Собрать заново',
    close: 'Закрыть',
    running: 'Фрагмент собирается: карточки, затем видео под песню',
    runningReason: 'Дождитесь окончания сборки фрагмента.',
    ready: 'Фрагмент собран',
    video: 'Видео фрагмента'
  },
  productionProposalDialog: {
    open: labels.reviewProposal,
    title: ({ stage }: { stage: string }) => `Предложение для производства · ${stage}`,
    applying: commonTexts.proposal.applying,
    close: `Закрыть, решу позже`
  },
  productionProposalPreview: {
    /** Подтверждения действий окна предложения, которые записывают проект и сразу запускают агента. */
    reviseConfirmTitle: 'Применить предложение и доработать?',
    reviseConfirmDescription:
      'Предложение будет сразу применено к попытке вместе с вашим замечанием. Затем агент доработает результат по замечанию и подготовит новое предложение. Применение не утверждает опоры и промпт.',
    reviseConfirm: 'Применить и доработать',
    fixConfirmTitle: 'Исправить сценарий и подготовить заново?',
    fixConfirmDescription:
      'Значения «Станет» из карточек противоречий сразу запишутся в сценарий этого плана, как при сохранении на странице «Сценарий», а ответ агента с противоречиями будет отклонён. Следующие планы унаследуют новые значения, кастинг и другие планы не изменятся. Затем агент заново подготовит описание плана.',
    fixConfirm: 'Исправить и подготовить',
    promptTitle: ({ characters }: { characters: number }) => `Видеопромпт · ${countLabel(characters, 'символ', 'символа', 'символов')}`,
    time: ({ timeSeconds }: { timeSeconds: number }) => `${timeSeconds} с от начала плана`,
    references: ({ filenames }: { filenames: string }) => `Референсы: ${filenames}`,
    copyOf: ({ source }: { source: string }) => `Копия ${source} кадр в кадр: опору не создают, приложение возьмёт файл ${source} после его утверждения.`,
    copyOfShotFrame: ({ shot, position }: { shot: string; position: 'first' | 'last' }) =>
      `${position === 'first' ? 'Первый' : 'Последний'} кадр принятого плана ${shot} кадр в кадр: опору не создают, приложение возьмёт этот кадр при утверждении описания.`,
    candidate: ({ id }: { id: string }) => `${id} · кандидат, не принят`,
    galleryKind: 'Кандидат опоры',
    firstDescription:
      'В попытке ещё нет описания и плана опор: это первое предложение для него. После применения здесь будет текущее описание для сравнения со следующими.',
    firstPrompt: 'В попытке ещё нет видеопромпта: это первое предложение. После применения здесь будет текущий текст.',
    refused: `Агент отказался подготовить предложение. Возможно, в сценарии есть противоречия.`,
    refusedHint:
      'Противоречие сценария исправьте на странице «Сценарий» и подготовьте заново. Если отказ вызвало замечание к доработке, отклоните предложение: сохранённое замечание откроется на шаге, его можно исправить и снова доработать с агентом.',
    refusalReason: 'Причина отказа',
    problems: ({ count }: { count: number }) => `Противоречия сценария: ${count}`,
    problemPhase: { before: 'Первый кадр', after: 'Последний кадр' },
    problemField: {
      action: 'Действие плана',
      camera: 'Камера плана',
      continuity: 'Непрерывность плана',
      references: 'Сущности в кадре',
      viewpoint: 'Точка съёмки плана'
    },
    problemNow: 'Сейчас',
    problemEmpty: 'не задано',
    problemSource: ({ shot, phase }: { shot: string | null; phase: 'before' | 'after' | null }) =>
      shot === null ? 'из начального состояния кастинга' : `задано на ${phase === 'after' ? 'последнем' : 'первом'} кадре ${shot}`,
    problemConflict: 'Противоречие',
    problemFix: 'Станет',
    problemNoFix: 'В этом плане не исправить: правьте сценарий или кастинг по объяснению агента',
    fix: 'Исправить сценарий',
    fixAndPrepare: 'Исправить сценарий и подготовить заново',
    fixHint: ({ count }: { count: number }) =>
      `Записать ${count} ${count === 1 ? 'значение' : count < 5 ? 'значения' : 'значений'} «Станет» в состояние этого плана на странице «Сценарий». Кастинг и другие планы не меняются`,
    fixStaleReason: 'Сценарий изменился после ответа агента: подготовьте описание заново',
    noProposal: `Агент не подготовил предложение`,
    agentAnswer: 'Ответ агента',
    validationReason: 'Причина проверки',
    pending: 'Предложение ещё не получено.',
    description: labels.description,
    duration: 'Длительность запроса',
    seconds: ({ requestSeconds }: { requestSeconds: number }) => `${requestSeconds} с`,
    frames: ({ frames }: { frames: number }) => `Опоры · ${frames}`,
    referencesTitle: ({ count }: { count: number }) => `Референсы · ${count}`,
    reference: ({ id, name, file }: { id: string; name: string; file: string }) => `${id} · ${name} — ${file}`,
    referenceGalleryKind: 'Референс',
    referenceNoPreview: 'Кадр появится после применения описания',
    staleReason: 'Исходные материалы изменились: отклоните предложение и подготовьте новое.',
    invalidReason: 'Агент не подготовил годное предложение: отклоните его и запустите агента заново.',
    emptyReason: 'В предложении нет материалов для применения.',
    discard: commonTexts.proposal.discard,
    discardDescription: 'Предложение будет отклонено без применения к попытке.',
    discardConfirm: commonTexts.proposal.discardConfirm,
    apply: 'Принять',
    title: ({ stage }: { stage: string }) => `Предложение агента · ${stage}`,
    notice: ({ stale, message, status, stage }: { stale: boolean; message?: string; status: string; stage?: ProductionPass }) => {
      if (stale) return 'Исходные материалы изменились. Подготовьте новое предложение.';
      const state = message ?? `${status}.`;
      if (!stage) return state;
      const effect = {
        description: '«Принять» сразу утверждает описание.',
        prompt: '«Принять» сразу утверждает видеопромпт.',
        frames: 'После применения выберите опору отдельно.',
        request: '«Принять» сохраняет запрос.'
      }[stage];
      return `${state} ${effect} Для платной отправки нужно отдельное подтверждение.`;
    },
    current: 'Сейчас в попытке',
    currentFrame: ({ id, role, seconds, state }: { id: string; role: string; seconds: string; state: string }) => `${id} · ${role} · ${seconds} с — ${state}`,
    currentFrameState: { approved: 'утверждена', candidate: 'ждёт решения', missing: 'ещё не создана' },
    currentFramesEmpty: 'Опор в попытке ещё нет.',
    currentHint: 'Что уже сохранено и будет заменено',
    proposed: 'Предложение агента',
    proposedHint: 'Станет материалами попытки после «Принять»'
  },
  productionShotCard: {
    primary: (name: string) => `Главный объект — ${name}`,
    participants: (names: string[], hasPrimary: boolean) => `${hasPrimary ? 'Также в кадре' : 'В кадре'} — ${names.join(', ')}`,
    /** Подпись под видео принятого участка: что взято из оригинала и какой длины получилось. */
    recipe: {
      still: ({ time }: { time: string }) => `стоп-кадр оригинала на ${time} с`,
      interval: ({ start, end }: { start: string; end: string }) => `участок оригинала ${start}–${end} с`,
      wholeOriginal: 'оригинал целиком',
      speed: ({ speed }: { speed: string }) => `скорость ${speed}`,
      speedParts: ({ parts }: { parts: string }) => `скорость по частям: ${parts}`,
      speedPart: ({ speed, start, end }: { speed: string; start: string; end: string }) => `${speed} на ${start}–${end} с`,
      holdFirst: ({ duration }: { duration: string | number }) => `удержание первого кадра ${duration} с`,
      holdLast: ({ duration }: { duration: string | number }) => `удержание последнего кадра ${duration} с`,
      /** Тот же вид, что параметры оригинала под соседним плеером; размер «?», пока видео не загрузилось. */
      media: ({ width, height, fps, frames, duration }: { width: number | null; height: number | null; fps: number; frames: number; duration: string }) =>
        `${width ?? '?'}×${height ?? '?'}, ${fps}/1 FPS, кадров: ${frames}, ${duration} с`
    },
    openPackage: 'Открыть попытку',
    retryHint: 'Создать новую попытку по сохранённому запросу без отправки и оплаты',
    submissionUnknown: 'Исход отправки попытки этого плана ещё не известен: сначала выясните его на шаге плана.',
    title: ({
      title,
      start,
      end,
      seconds,
      frames,
      lipsync
    }: {
      title: string;
      start: string;
      end: string;
      seconds: string;
      frames?: number;
      lipsync: boolean;
    }) => `${title} · ${start}–${end} · ${seconds} с${frames ? ' · ' + countLabel(frames, 'кадр', 'кадра', 'кадров') : ''}${lipsync ? ' · липсинк' : ''}`,
    stale:
      'Постановка плана изменилась после приёмки: комплект в assets принят по прежней постановке. Начните новую попытку в меню плана и примите новый результат.',
    keepAccepted: 'Оставить видео для текущей постановки',
    keepAcceptedConfirmTitle: 'Оставить видео для текущей постановки?',
    keepAcceptedDescription:
      'Принятое видео, опоры и промпт останутся как есть, а план снова будет считаться принятым — по текущему сценарию. Выбирайте это, если видео уже показывает то, что теперь написано в постановке: например, формулировки уточнены под снятый ролик. Если изменились действие, положение героев или их состояние в кадре, план нужно снять заново. Вернуть решение можно в «Истории проекта» на странице «Проект».',
    keepAcceptedConfirm: 'Оставить видео',
    pending: ({ attempt, question }: { attempt: string; question: string }) => `${attempt} ждёт вашего решения: ${question}`,
    accepted: `Принятые материалы`,
    acceptedVideo: `Принятый участок`,
    originalVideo: `Оригинал генерации`,
    /** Файл, который пользователь загрузил как своё видео: смонтирован вне приложения, а не скачан у сервиса. */
    uploadedVideo: `Загруженное видео`,
    missingVideo: `Файл принятого монтажного видео отсутствует. Приёмка сохранена; восстановите файл перед сборкой с этим видео.`,
    retry: labels.prepareRetry
  },
  acceptedKit: {
    heading: 'Принятый комплект',
    source: 'Как получено видео',
    provider: ({ provider, id }: { provider: string; id: string | null }) => `Сервис: ${provider}${id ? ` · генерация ${id}` : ''}`,
    noSource: 'Сведений об источнике в комплекте нет.',
    ownVideo: 'Своё видео плана: снято или сделано вне приложения, без описания, опор и видеопромпта.',
    /** Своё видео, для которого при загрузке указаны входы генерации или промпт. */
    ownVideoGenerated: 'Своё видео плана: сделано вне приложения; опоры и видеопромпт указаны при загрузке.',
    images: 'Опоры',
    editSource: 'Исходное видео правки',
    editSourceHint: 'Видео, которое сервис использовал как исходник при генерации',
    editImages: 'Изображения для генерации',
    editImage: ({ index, role }: { index: number; role: string | null }) => `Изображение ${index}${role ? ` · ${role}` : ''}`,
    ownEditSourceHint: 'Видео, которое правили в сервисе или в видеоредакторе: загруженное видео смонтировано из него',
    image: ({ index, role }: { index: number; role: string }) => `Опора ${index} · ${role}`,
    prompt: 'Видеопромпт',
    copy: 'Скопировать',
    copyHint: 'Скопировать показанный вариант видеопромпта принятого плана',
    openFolder: commonTexts.openFolder,
    openFolderHint: 'Показать папку принятого комплекта плана в файловом менеджере',
    recut: 'Изменить участок',
    recutHint: 'Выбрать другой участок того же оригинала: начало, конец, скорость и удержания, без повторной загрузки видео',
    recutUnavailable: 'Участок меняется только у плана, принятого участком из видео генерации или своего видео.',
    speech: 'Срез речи',
    takeFrame: 'Взять текущий кадр',
    takeFrameHint:
      'Сохранить кадр, на котором стоит плеер «Принятый участок» над кнопкой, в PNG полного размера в папку загрузок — для референса или своей опоры следующего плана. Кадр берётся из принятого участка без эффектов: свет и дождь плана в него не попадают',
    takeFrameNoVideo: 'У плана нет принятого видео с частотой и числом кадров.',
    takeFrameBusy: 'Кадр сохраняется',
    frameTaken: ({ frame, seconds, path }: { frame: number; seconds: string; path: string }) =>
      `Кадр ${frame} (${seconds} с) принятого участка без эффектов сохранён: ${path}`,
    frameFolderHint: 'Показать папку с сохранёнными кадрами клипа в файловом менеджере',
    loadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать принятый комплект: ${reason}`
  },
  productionShotList: {
    showAll: labels.showAllShots,
    derivedFrom: ({ derivedFrom }: { derivedFrom: string }) => `из ${derivedFrom}`,
    derivedHint: ({ derivedFrom }: { derivedFrom: string }) => `План собирается из материала ${derivedFrom}`,
    proposal: 'предложение агента',
    invalidProposal: 'предложение: отклоните',
    missingVideo: commonTexts.media.videoMissing,
    attention: ({ attention }: { attention: string }) => `ждёт вас: ${attention}`,
    attentionLabel: 'Ждёт вашего действия'
  },
  productionSpeechPanel: {
    seconds: (value: number) => `${value.toFixed(2).replace('.', ',')} с`,
    invalidRange: 'Укажите начало и конец среза в секундах; конец позже начала.',
    duration: ({ min, max }: { min: number; max: number }) => `Провайдер видео принимает звук длиной от ${min} до ${max} с.`,
    sent: 'Запрос этой попытки уже отправлен: её WAV менять нельзя.',
    prepared: ({ shot, seconds }: { shot: string; seconds: string }) => `WAV речи ${shot} подготовлен: ${seconds}.`,
    heading: navigationTexts.blocks.productionLipSync,
    description: `Губы синхронизируются с точным фрагментом песни. Срез берётся из исходного трека без обработки и начинается с начала окна плана, поэтому в монтаже губы совпадут с песней. Он уходит в запрос звуковым входом и сохраняется в комплекте при приёмке. Прослушайте срез перед подготовкой запроса.`,
    window: ({ start, end }: { start: string; end: string }) => `Окно плана: ${start}–${end}`,
    emptyLine: 'строка без текста',
    noTiming: `В окне плана нет строк разметки: задайте границы среза вручную.`,
    ready: ({ start, end, seconds }: { start: string; end: string; seconds: string }) => `Подготовлен срез ${start}–${end} (${seconds}).`,
    cutStart: labels.startSeconds,
    cutEnd: labels.endSeconds,
    recut: 'Обрезать заново',
    prepare: 'Подготовить WAV',
    timing: `Границы по разметке`,
    listen: 'Слушать участок',
    stop: 'Остановить',
    position: 'Время песни',
    noTrack: 'Трек песни не найден: добавьте его на странице «Исходники».',
    listenFailed: ({ reason }: { reason: string }) => `Не удалось воспроизвести трек песни: ${reason}`
  },
  manualGeneration: {
    heading: 'Ручная генерация',
    description: 'У провайдера видео проекта нет синхронизации губ. Видео для этого плана создаётся вне приложения — по опоре, срезу речи и видеопромпту.',
    build: 'Собрать пакет',
    buildHint: 'Скопировать утверждённые опору, срез речи и видеопромпт в папку попытки',
    descriptionChosen: 'Для этой попытки выбран способ «Вручную вне приложения»: видео создаётся по утверждённым опорам и видеопромпту в любом сервисе.',
    buildHintChosen: 'Скопировать утверждённые опоры и видеопромпт (у речевого плана — и срез речи) в папку попытки',
    genericInstruction: 'Как сделать видео:',
    genericSteps: [
      'Откройте папку пакета: опоры лежат в ней по порядку плана.',
      'В сервисе генерации загрузите опоры как первый, промежуточные и последний кадры и вставьте видеопромпт.',
      'Скачайте готовое видео и загрузите его ниже, указав источник.'
    ],
    built: 'Пакет для ручной генерации собран в папке попытки.',
    input: ({ role, name }: { role: string; name: string }) => `${role} — ${name}`,
    speechInput: ({ role, name, seconds }: { role: string; name: string; seconds: string }) => `${role} — ${name}, ${seconds}`,
    promptInput: 'Видеопромпт — prompt.txt',
    openFolder: 'Открыть папку',
    prompt: 'Видеопромпт',
    copy: 'Скопировать',
    copyHint: 'Скопировать видеопромпт, чтобы вставить его в форму сервиса',
    instruction: ({ provider }: { provider: string }) => `Как сделать видео в ${provider}:`,
    zone: 'Видео результата',
    chosen: ({ name }: { name: string }) => `Видео выбрано: ${name}`,
    replace: 'Выбрать другое',
    source: 'Источник',
    sourceHint: ({ example }: { example: string | null }) => `Например: ${example ? `${example}, ` : ''}своё видео`,
    cost: 'Стоимость',
    costHint: 'Необязательно',
    unit: 'Единица',
    units: { credits: 'кредиты', RUB: '₽', USD: '$' },
    note: 'Примечание',
    noteHint: 'Нюансы генерации для истории: настройки, сколько было попыток, что меняли',
    upload: 'Загрузить видео',
    fileRequired: 'Перетащите или выберите видео результата.',
    sourceRequired: 'Укажите источник видео.',
    costInvalid: 'Стоимость — целое неотрицательное число.',
    started: 'Загрузка видео запущена',
    record: ({ source, cost, at, name }: { source: string; cost: string | null; at: string; name: string }) =>
      `Источник: ${source}${cost ? ` · Стоимость: ${cost}` : ''} · Загружено ${at} из ${name}`,
    /** Стоимость в записи: «75 кредитов», «120 ₽», «1,5 $». */
    costValue: ({ amount, unit }: { amount: number; unit: 'credits' | 'RUB' | 'USD' }) => {
      const number = String(amount).replace('.', ',');
      return unit === 'credits' ? `${number} ${plural(amount, 'кредит', 'кредита', 'кредитов')}` : `${number} ${unit === 'RUB' ? '₽' : '$'}`;
    },
    builtSpeech: 'Пакет для ручной генерации уже собран: WAV этой попытки менять нельзя.',
    ownVideoPending: 'Видео этой попытки ещё не загружено. Выберите файл MP4 и укажите источник.'
  },
  ownVideo: {
    open: 'Загрузить своё видео',
    openHint: 'Готовое видео MP4, снятое или сделанное вне приложения, сразу станет результатом новой попытки: описание, опоры и видеопромпт не нужны',
    title: ({ shot }: { shot: string }) => `Своё видео ${shot}`,
    intro:
      'Видео станет результатом новой попытки этого плана: описание, опоры и видеопромпт не нужны. После загрузки сразу откроется приёмка: участок под окно плана и, если у плана уже есть принятое видео, его замена.',
    format: 'Принимается только MP4. Видео другого формата, например MOV с телефона, сначала перекодируйте в MP4.',
    sourceHint: 'Например: снято на телефон, сделано в видеоредакторе',
    started: 'Загрузка своего видео запущена',
    replace: 'Загрузить другой файл',
    replaceHint:
      'Заменить загруженный файл другим, пока результат не принят: описание, опоры и промпт попытки останутся. Принятое видео плана меняет только «Принять»',
    replaceTitle: ({ shot }: { shot: string }) => `Другое видео ${shot}`,
    replaceIntro: 'Загруженное видео будет заменено выбранным. Описание, опоры и промпт попытки останутся. После загрузки сразу откроется приёмка.',
    /** Непринятый результат другой попытки: приёмка этого видео очищает рабочие попытки плана вместе с ним. */
    unaccepted: ({ attempts }: { attempts: string }) =>
      `Непринятый результат есть и в другой попытке плана: ${attempts}. При приёмке этого видео вы можете потерять тот результат. Если он нужен, сначала посмотрите и сохраните его.`,
    unacceptedAttempt: ({ label, paid }: { label: string; paid: boolean }) => (paid ? `${label} (оплаченная генерация)` : label),
    replaceStarted: 'Замена видео запущена',
    /** Необязательный раздел окна: входы генерации и промпт, по которым видео сделано вне приложения. */
    generation: {
      heading: 'Как сделано видео',
      optional: 'необязательно',
      intro:
        'Если видео сделано по изображениям, например на сайте сервиса генерации, укажите их по порядку и промпт: комплект плана сохранит их как у обычной генерации. Референсы можно ставить в любое место списка, а видео, которое правили в сервисе, указать отдельно. Для видео, снятого на телефон, раздел не нужен.',
      /** Заметный статус в заголовке раздела: что уже указано. */
      filled: ({ inputs, prompt, editSource = false }: { inputs: number; prompt: boolean; editSource?: boolean }) =>
        [editSource ? 'исходное видео' : '', inputs ? countLabel(inputs, 'изображение', 'изображения', 'изображений') : '', prompt ? 'промпт' : '']
          .filter(Boolean)
          .join(' и '),
      inputs: 'Входы генерации',
      input: ({ index }: { index: number }) => `Вход ${index}`,
      role: 'Роль',
      roles: { first: 'Первый кадр', middle: 'Промежуточный', last: 'Последний кадр', reference: 'Референс' },
      add: 'Добавить изображение',
      addHint: 'Изображения PNG, JPG или WebP, по которым сделано видео; новые встают в конец списка',
      zone: 'Добавить изображение',
      moveUp: ({ name }: { name: string }) => `Поднять ${name}`,
      moveDown: ({ name }: { name: string }) => `Опустить ${name}`,
      alreadyFirst: 'Вход уже первый',
      alreadyLast: 'Вход уже последний',
      remove: ({ name }: { name: string }) => `Убрать ${name}`,
      limit: ({ limit }: { limit: number }) => `Входов генерации не больше ${limit}`,
      firstNotFirst: '«Первый кадр» может быть только у первого кадра (референсы не считаются): поменяйте роль или порядок',
      lastNotLast: '«Последний кадр» может быть только у последнего кадра (референсы не считаются): поменяйте роль или порядок',
      /** Необязательное исходное видео правки: то, что правили в сервисе. */
      editSource: {
        label: 'Исходное видео правки',
        hint: 'Если видео получено правкой другого видео — в сервисе или в видеоредакторе, — выберите то видео, которое правили: MP4, один файл',
        /** Под кнопками оригиналов попыток плана: зачем выбирать оригинал, из которого собрано видео. */
        originalsHint: 'Видео собрано из оригинала попытки этого плана? Выберите его, чтобы сохранить в комплекте при очистке попыток.',
        original: ({ label, paid }: { label: string; paid: boolean }) => `Оригинал: ${label}${paid ? ' (оплаченная генерация)' : ''}`,
        originalHint: ({ label }: { label: string }) => `Взять исходником скачанный оригинал видео: ${label}`,
        add: 'Выбрать видео',
        chosen: ({ name }: { name: string }) => `Выбрано: ${name}`,
        chosenOriginal: ({ label }: { label: string }) => `Выбран оригинал: ${label}`,
        replace: 'Заменить',
        remove: 'Убрать'
      },
      prompt: 'Промпт',
      promptHint: 'Текст, по которому сделано видео; можно оставить пустым'
    }
  },
  productionToolbar: {
    heading: navigationTexts.pages.production,
    accepted: ({ completed, total }: { completed: number; total: number }) => `принято ${completed} из ${total}`,
    attention: ({ attention }: { attention: number }) => `ждут вас: ${attention}`,
    attentionHint: 'Планы, у которых попытка ждёт вашего действия; щелчок показывает их',
    stale: ({ stale }: { stale: number }) => `постановка изменена: ${stale}`,
    staleHint: 'Планы, принятые по прежней постановке: им нужно новое производство; щелчок показывает их',
    show: 'Показать',
    refresh: commonTexts.refresh
  },
  ownDescriptionDialog: {
    frameTime: ({ seconds }: { seconds: string | number }) => `${seconds} с`,
    writeOwn: 'Написать самому',
    writeOwnHint: 'Описание и опоры без агента: текст, длительность запроса и план опор задаёте вы',
    writeOwnReferencesHint: 'Описание без агента: текст, длительность запроса и картинки запроса задаёте вы',
    editReferencesHint: 'Исправить описание и картинки запроса вручную. Сохранение сразу принимает их; картинки придётся утвердить заново',
    images: 'Картинки запроса',
    imagesHint:
      'По порядку станут R01, R02… — так их называет видеопромпт. Картинка локации — место плана, кадр предыдущего плана первым — его начало, остальные — герои и предметы. Нужна хотя бы одна картинка места',
    referencesRequired: 'Выберите хотя бы одну картинку запроса.',
    edit: 'Изменить',
    editHint: 'Исправить описание и план опор вручную. Сохранение сразу принимает их; изменённые опоры придётся создать заново',
    title: ({ shot }: { shot: string }) => `Описание ${shot}`,
    description: 'Описание плана',
    descriptionHint: 'Что происходит в плане. Раздел «События плана» поможет видеопромпту и проверке видео',
    requestSeconds: 'Длительность запроса, с',
    sheetSecondsInvalid: 'Для заказа по листу нужна хотя бы одна секунда сцены и одна секунда на переход.',
    sheetSecondsHint: ({ window }: { window: string }) => `Окно плана ${window} с. В длительность заказа включена 1 с на переход от листа к сцене.`,
    requestSecondsHint: ({ window }: { window: string }) => `Окно плана ${window} с. Длительность — целое число секунд по правилу проекта`,
    frames: 'Опоры',
    framesHint: 'Первая опора — начало плана, последняя — конец запроса, промежуточные — между ними. Одна опора — только начало плана',
    frameTitle: ({ id, role }: { id: string; role: 'first' | 'middle' | 'last' }) =>
      `${id} · ${role === 'first' ? 'начало' : role === 'last' ? 'конец' : 'промежуточная'}`,
    staticFramesHint: 'K01 — первое состояние с начала плана, каждая следующая опора — новое состояние со своего времени внутри плана. Конечной опоры нет',
    stateTitle: ({ id, first }: { id: string; first: boolean }) => `${id} · ${first ? 'первое состояние' : 'состояние'}`,
    stateTimeInvalid: ({ id }: { id: string }) => `Время ${id} должно быть позже предыдущей опоры и раньше конца плана.`,
    time: 'Время, с',
    prompt: 'Промпт изображения',
    promptHint: 'Необязательно: без промпта опору не создать, её загружают своим файлом',
    references: 'Референсы',
    addFrame: 'Добавить опору',
    removeFrame: ({ id }: { id: string }) => `Удалить ${id}`,
    save: 'Сохранить и принять',
    saveHint: 'Приложение проверит описание теми же правилами, что ответ агента, запишет его в попытку и примет',
    manualSingle: 'Видео этого плана создаётся вне приложения по одной опоре',
    limit: ({ limit }: { limit: number }) => `Провайдер видео принимает не больше ${countLabel(limit, 'опоры', 'опор', 'опор')}`,
    descriptionRequired: 'Напишите описание плана.',
    secondsInvalid: 'Укажите длительность запроса целым числом секунд больше нуля.',
    frameTimeInvalid: ({ id }: { id: string }) => `Время ${id} должно лежать строго между соседними опорами.`
  },
  composition: {
    label: 'Схема композиции',
    hint: 'Снимок вида из камеры точки съёмки уходит агенту вместе с опорой: по нему генератор держит ракурс, высоту камеры, горизонт и места героев. Выключите, если болванка мешает кадру',
    usedHint: 'Снимок вида из камеры, по которому агент создавал опоры. Выключатель вернётся вместе с опорой, отправленной на доработку',
    ready: 'снимок готов',
    updating: 'снимок обновляется',
    off: 'выключена: опоры создаются по тексту и фактам кадра',
    phases: { start: 'Первый кадр', end: 'Последний кадр' } as Record<'start' | 'end', string>,
    galleryKind: 'Схема композиции',
    compareLabel: ({ phase }: { phase: string }) => `Схема композиции: ${phase}`
  },
  sheet: {
    method: 'По листу',
    hint: 'Лист займёт первый кадр видео. Для точного продолжения предыдущего плана выберите опоры.',
    model: (model: string) => `Модель для листа — ${model}.`,
    label: 'Лист референсов',
    pick: 'Выбрать PNG',
    replace: 'Заменить лист',
    required: 'Сначала выберите лист в формате PNG.',
    notes: 'Назначение панелей',
    notesHint: 'Необязательно. Например, слева — место действия, справа — герой и его одежда.',
    writeHint: 'Задать описание и длительность запроса по выбранному листу',
    prepareHint: 'Агент опишет постановку с учётом листа и назначения панелей',
    promptHint: 'Опишите движение и события плана. Уточните, что взять с каждой панели листа. При сохранении вы утверждаете этот текст для запроса.',
    requestHint: 'Приложение подберёт модель и подготовит запрос по листу и утверждённому видеопромпту. Отправку вы подтвердите отдельно.',
    note: 'Что исправить в описании по листу',
    editHint: 'Изменить описание, длительность или лист. Видеопромпт нужно будет сверить заново.',
    saveHint: 'При сохранении в попытку попадут копия PNG, назначение панелей и описание. Перед запросом сверьте с ними видеопромпт.',
    approveHint: 'Принять описание и лист и перейти к видеопромпту',
    risk: 'Лист занимает первый кадр. Если его придётся вырезать, начало действия может потеряться.',
    duration: (order: number, window: number) =>
      `Заказ на ${order} с, окно песни ${window.toLocaleString('ru-RU', { maximumFractionDigits: 3 })} с. ${order > window ? 'Запас' : order === window ? 'Нет запаса' : 'Не хватает'}${order !== window ? ` ${Math.abs(order - window).toLocaleString('ru-RU', { maximumFractionDigits: 3 })} с` : ''}.`
  },
  /** Выбор способа новой попытки перед описанием. */
  referencesMethod: {
    heading: 'Как делать видео',
    keyframes: 'По опорам',
    keyframesHint: 'Опоры задают точный первый и последний кадр: надёжный стык, но вода, ветер и дождь движутся сдержаннее',
    references: 'По референсам',
    referencesHint: 'Видео по картинкам места и героев без опор: живее движение, стык с предыдущим планом — приблизительный',
    videoGuide: 'По видео-эталону',
    videoGuideHint: 'Замените героя в своём ролике или перенесите его движение на новое изображение'
  },
  shootingChoice: {
    model: 'Модель видео',
    auto: 'Автоматически',
    autoHint: 'Модель будет выбрана после проверки материалов и параметров плана.',
    loading: 'Читаем доступные модели видео.',
    choiceError: ({ reason }: { reason: string }) => `Не удалось получить сведения о моделях. ${reason}`,
    changed: 'Выбранный вариант больше недоступен. Выберите другую модель или вернитесь к автоматическому выбору.',
    ask: 'Спросить агента',
    askHint: 'Агент предложит способ съёмки и модель для этого плана',
    confirmTitle: 'Спросить агента о съёмке плана?',
    confirmText: 'Агент учтёт постановку, стыки, героев, доступные материалы и модели. Вы сами решите, применять ли его совет к попытке.',
    noOptions: 'Для консультации нужна хотя бы одна доступная пара способа и модели.',
    running: 'Агент готовит совет о съёмке',
    stop: 'Остановить консультацию',
    stopped: 'Консультация остановлена.',
    failed: 'Совет агента недоступен. Можно продолжить вручную.',
    outdated: 'Предложенный вариант больше недоступен. Можно выбрать способ вручную или запросить новый совет.',
    recommendation: 'Совет агента',
    withKeyframes: (option: string, count: number) => `${option} · Опор: ${count}`,
    namedOption: ({ method, model }: { method: string; model: string }) => `${method} · ${model}`,
    alternative: ({ option }: { option: string }) => `Другой вариант — ${option}`,
    apply: 'Применить совет',
    applied: 'Совет применён к выбору новой попытки. Выбор можно изменить вручную.',
    dismiss: 'Отклонить совет'
  },
  videoGuide: {
    configure: 'Настроить видео-эталон',
    title: ({ shot }: { shot: string }) => `Видео-эталон для ${shot}`,
    heading: 'Что взять из ролика',
    replace: 'Заменить героя',
    replaceHint: 'Фото задаёт нового героя. Действие, сцена и камера остаются по ролику.',
    motion: 'Перенести движение',
    motionHint: 'Ролик задаёт движение, фото — героя и сцену. Длительность берётся из участка, звук выключен.',
    modeRequired: 'Выберите замену героя или перенос движения.',
    modeUnavailable: 'Этот способ недоступен у провайдера видео проекта. Выберите другой способ.',
    direction: 'Ориентация героя',
    orientationLabel: (direction: string) => `Ориентация героя: ${direction.toLocaleLowerCase('ru-RU')}`,
    motionDirection: 'По видео',
    imageDirection: 'По фото',
    pickVideo: 'Выбрать ролик',
    replaceVideo: 'Выбрать другой ролик',
    videoTitle: 'Исходный ролик для видео-эталона',
    videoHeading: 'Исходный ролик',
    videoRequired: 'Выберите исходный ролик.',
    videoLoading: 'Читаем сведения о ролике.',
    videoError: ({ reason }: { reason: string }) => `Не удалось прочитать исходный ролик. ${reason}`,
    videoPreviewError: 'Встроенный плеер не открыл этот ролик. Укажите начало вручную или выберите другой файл.',
    videoFilename: ({ name }: { name: string }) => `Файл: ${name}`,
    metadata: ({ seconds, fps }: { seconds: string; fps: string }) => `Длина ролика ${seconds} с, частота ${fps} кадр/с.`,
    segment: 'Участок видео-эталона',
    invalidStart: 'Укажите начало участка в пределах ролика.',
    shortSource: (seconds: string) => `Ролик короче плана. Выберите видео длиной не менее ${seconds} с.`,
    lateStart: (seconds: string) => `До конца ролика не хватает времени для плана длиной ${seconds} с. Укажите более раннее начало.`,
    window: (seconds: string) => `Длительность плана — ${seconds} с. Конец участка рассчитывается автоматически.`,
    image: 'Фото героя',
    imageRequired: 'Выберите одно фото героя из кастинга или с диска.',
    castNone: 'У героев «В кадре» нет фото в кастинге. Выберите файл с диска.',
    castError: 'Не удалось прочитать фотографии из кастинга. Можно выбрать файл с диска.',
    useImage: 'Выбрать фото',
    imageSelected: 'Выбрано',
    useImageHint: ({ name }: { name: string }) => `Использовать фото «${name}»`,
    pickImage: 'Выбрать фото с диска',
    instruction: 'Что должно получиться',
    instructionRequired: 'Коротко опишите, что должно получиться.',
    replaceInstruction: 'Например, замените танцора героем с фото, сохранив хореографию и ракурс.',
    motionInstruction: 'Например, герой с фото повторяет танец из ролика.',
    next: 'Создать попытку',
    nextHint: 'На следующем шаге можно использовать эту фразу как свой видеопромпт или поручить подготовку агенту.',
    started: 'Попытка по видео-эталону создана. Подготовьте видеопромпт.',
    promptHint: 'Доработайте свою фразу для выбранного ролика и фото. При сохранении вы утверждаете этот текст для запроса.',
    promptAfter: 'После выбора видео-эталона',
    source: 'внешний ролик',
    photo: 'Фото героя',
    acceptedSource: 'Видео-эталон'
  },
  packageReferences: {
    heading: ({ approved, references }: { approved: number; references: number }) => `Референсы: утверждено ${approved} из ${references}`,
    hint: 'Картинки, по которым сервис построит видео. Агент предложил их в описании: утвердите, уберите лишние или замените своим файлом.',
    start: 'Начало',
    place: 'Место',
    placeOf: ({ name }: { name: string }) => `Место: ${name}`,
    title: ({ id, name }: { id: string; name: string }) => `${id} · ${name}`,
    galleryKind: 'Референс',
    approved: 'утверждён',
    candidate: 'кандидат',
    fileMissing: 'Файл не найден',
    approve: 'Утвердить референсы',
    approveHint: 'Утверждает все показанные референсы и открывает видеопромпт',
    own: 'Свой файл',
    generate: 'Сгенерировать',
    generateHint: ({ id }: { id: string }) =>
      `Нарисовать новую картинку вместо ${id} по ней самой: например, то же место без лишних людей. Принятая картинка сразу утверждается`,
    generatePlacePrompt:
      'Сохрани кадр в точности, примени точечные правки: убери персонажей, животных, транспорт. Освещение, ракурс и кадрирование — как на изображении.',
    generateAccepted: 'Принятое изображение заменит референс попытки и сразу будет утверждено.',
    ownHint: ({ id }: { id: string }) => `Заменить ${id} своим изображением: замена сразу утверждается`,
    pickTitle: ({ id }: { id: string }) => `Изображение референса ${id}`,
    remove: 'Убрать',
    removeHint: ({ id }: { id: string }) => `Убрать ${id} из референсов попытки`,
    lastReason: 'Последний референс не убрать: для видео нужна хотя бы одна картинка.',
    placeReason: 'Единственную картинку места не убрать: без неё модель придумает место сама. Замените её своим файлом или кадром.',
    loadingReason: 'Дождитесь загрузки состояния плана.',
    allApproved: 'Референсы утверждены.',
    removed: ({ id }: { id: string }) => `Референс ${id} убран.`,
    replaced: ({ id }: { id: string }) => `Референс ${id} заменён.`
  },
  generationMethod: {
    heading: 'Способ генерации видео',
    provider: 'Провайдер проекта',
    providerNamed: ({ provider }: { provider: string }) => `Провайдер проекта — ${provider}`,
    providerHint: 'Приложение подготовит запрос и отправит его провайдеру видео после согласования цены',
    manual: 'Вручную вне приложения',
    manualHint: 'Приложение соберёт пакет из утверждённых опор и видеопромпта; видео вы создадите сами в любом сервисе и загрузите в попытку',
    hint: 'Способ можно сменить, пока запрос не подготовлен. От него зависят предел длины видеопромпта и обозначения входов',
    saved: 'Способ генерации сохранён.',
    chosenManual: 'Видео этой попытки создаётся вручную вне приложения'
  },
  editVideo: {
    open: 'Исправить деталь',
    openHint:
      'Начать новую попытку: сервис изменит в готовом видео то, что вы назовёте, а героев, движение и камеру оставит. Эта попытка и принятое видео не меняются',
    title: ({ shot }: { shot: string }) => `Исправить деталь в видео ${shot}`,
    intro:
      'Сервис изменит в готовом видео только то, что вы опишете, а остальное оставит. Результат станет новой попыткой плана: видеопромпт и запрос вы проверите, как обычно, и отправите сами.',
    start: 'Начать правку',
    started: 'Создана новая попытка правки: подготовьте видеопромпт.',
    loading: 'Читаем сведения о видео.',
    loadFailed: ({ reason }: { reason: string }) => `Не удалось прочитать видео для правки: ${reason}`,
    noSources: 'Исправлять нечего: готового видео у этого плана нет.',
    busyReason: 'Дождитесь окончания операции.',
    choice: {
      heading: 'Какое видео исправить',
      original: 'Участок оригинала',
      originalHint:
        'Оригинал, из которого принят участок комплекта: скачанная генерация или загруженное своё видео. Скорость и удержания принятого участка в него не входят.',
      accepted: 'Принятый ролик',
      acceptedHint:
        'Скорость и удержания уже в видео: сервис дорисует их по замедленным и застывшим кадрам, и принятый участок потом из оригинала не пересобрать.',
      required: 'Выберите, какое видео исправить.'
    },
    attemptSource: 'Исправляется оригинал этой попытки: полученное видео без обрезки и скорости.',
    source: {
      heading: 'Исходное видео',
      player: ({ shot }: { shot: string }) => `Исходное видео правки ${shot}`,
      length: ({ seconds }: { seconds: string }) => `Длина ролика: ${seconds} с`
    },
    segment: {
      heading: 'Участок для правки',
      start: 'Начало, с',
      end: 'Конец, с',
      setStart: 'Начало — здесь',
      setStartHint: 'Поставить начало участка на текущее время плеера',
      setEnd: 'Конец — здесь',
      setEndHint: 'Поставить конец участка на текущее время плеера',
      summary: ({ seconds, min, max }: { seconds: string; min: string; max: string }) => `Участок: ${seconds} с. Допустимо от ${min} до ${max} с.`,
      invalid: 'Укажите начало и конец участка: начало раньше конца, оба в пределах ролика.',
      short: ({ min, max }: { min: string; max: string }) => `Участок короче допустимого: нужно от ${min} до ${max} с.`,
      long: ({ min, max }: { min: string; max: string }) => `Участок длиннее допустимого: нужно от ${min} до ${max} с.`
    },
    request: {
      label: 'Что исправить',
      hint: 'По-русски, одно-два изменения. Что сохранить, писать не нужно: героев, движение и камеру сервис оставит.',
      required: 'Опишите, что исправить.'
    },
    inputs: {
      heading: 'Картинки и образы',
      hint: 'Необязательно. Картинка показывает сервису, что добавить или как это должно выглядеть; образ героя держит его облик.',
      counter: ({ count, max }: { count: number; max: number }) => `Картинок и образов: ${count} из ${max}`,
      limit: ({ max }: { max: number }) => `Больше ${max} картинок и образов режим правки не принимает.`,
      cast: 'Из кастинга плана',
      castNone: 'У героев «В кадре» нет изображений в кастинге: добавьте свой файл или возьмите кадр.',
      looksLoading: 'Образы героев читаются.',
      looksFailed: ({ reason }: { reason: string }) => `Статусы образов не прочитаны: ${reason}`,
      add: 'Добавить',
      addLook: 'Добавить образ',
      addHint: ({ name }: { name: string }) => `Добавить изображение «${name}» картинкой правки`,
      addLookHint: ({ name }: { name: string }) => `Добавить сохранённый образ «${name}»: он держит облик героя в правке`,
      look: 'Образ',
      picture: 'Картинка',
      remove: 'Убрать',
      removeHint: ({ name }: { name: string }) => `Убрать «${name}» из правки`,
      own: 'Свой файл',
      ownHint: 'Добавить картинку правки из своего файла',
      pickTitle: 'Картинки правки',
      added: 'Добавлено',
      empty: 'Ничего не добавлено.',
      castImage: ({ name, index }: { name: string; index: number }) => `${name} · изображение ${index}`,
      ownImage: ({ name }: { name: string }) => `Свой файл · ${name}`,
      frameImage: 'Взятый кадр'
    }
  },
  packageEdit: {
    heading: 'Что исправляем',
    from: ({ source }: { source: string }) => `Исходное видео: ${source}.`,
    fromKitOriginal: 'оригинал принятого комплекта',
    fromKitAccepted: 'принятый ролик комплекта',
    fromAttempt: ({ number }: { number: string | null }) => (number ? `оригинал попытки ${number}` : 'оригинал попытки'),
    segment: ({ start, end, seconds }: { start: string; end: string; seconds: string }) => `Участок: ${start}–${end} с (${seconds} с)`,
    player: 'Участок исходного видео правки',
    cutMissing: 'Файла участка исходного видео нет.',
    request: 'Что исправить',
    images: 'Картинки правки',
    looks: 'Образы героев',
    imageTitle: ({ id, name }: { id: string; name: string }) => `${id} · ${name}`,
    galleryKind: 'Картинка правки',
    help: 'Справка «Исправить деталь»',
    marks: 'Метки в видеопромпте: исходное видео — [#V01], картинки — [#R01]…, герои — [@код].'
  },
  ownPromptDialog: {
    writeOwnHint: 'Видеопромпт без агента: текст пишете вы, сохранение сразу утверждает его',
    editHint: 'Исправить видеопромпт самому, без агента. Сохранение сразу утверждает его; подготовленный запрос придётся собрать заново',
    title: ({ shot }: { shot: string }) => `Видеопромпт ${shot}`,
    prompt: 'Видеопромпт',
    chars: ({ chars, limit }: { chars: number; limit: number | null | undefined }) => (limit ? `Символов: ${chars} из ${limit}` : `Символов: ${chars}`),
    saveHint: 'Опишите движение и события плана по утверждённым опорам. Приложение запишет промпт в попытку и утвердит его',
    required: 'Напишите видеопромпт.',
    marks: {
      heading: 'Метки входов',
      hint: 'Метка вставляется в позицию курсора; при сборке запроса приложение заменит её обозначением сервиса.',
      video: 'Исходное видео',
      videoHint: 'Вставить метку [#V01] исходного видео правки',
      picture: ({ id, name }: { id: string; name: string }) => `${id} · ${name}`,
      pictureHint: ({ id }: { id: string }) => `Вставить метку [#${id}] картинки`
    }
  },
  productionWorkflowPanel: {
    noteReason: 'Опишите в поле выше, что агенту нужно исправить.',
    loadingReason: 'Дождитесь загрузки состояния плана.',
    prepareHint: 'Агент опишет постановку плана и предложит опоры. Деньги на этом шаге не тратятся',
    continueHint: 'Агент подготовит следующий шаг; решение по нему принимаете вы',
    noteRequired: 'Напишите, что агенту нужно исправить.',
    savedNote: 'Сохранённое замечание для доработки',
    note: 'Что исправить в текущем этапе',
    noteHint: 'Можно уточнить текст перед запуском. Генерация изображения или видео согласуется отдельно.',
    revise: `Запустить доработку с агентом`,
    reviseNow: `Доработать с агентом`,
    prepare: `Подготовить описание`,
    continuePrompt: `Подготовить видеопромпт`,
    /** Видеопромпт, перенесённый новой попыткой с теми же опорами: утверждается как есть, агент его только переписывает. */
    carriedFrom: ({ number }: { number: string }) => `Перенесён из попытки ${number}`,
    carriedHint:
      'Новая попытка с теми же опорами взяла видеопромпт прежней попытки. Он ещё не утверждён: утвердите его как есть, измените или перепишите с агентом',
    approveCarried: 'Утвердить видеопромпт',
    approveCarriedHint: 'Утвердить показанный видеопромпт без изменений: агент не запускается, деньги не тратятся. Дальше готовится запрос',
    carriedApproved: 'Видеопромпт утверждён',
    rewriteCarried: 'Переписать с агентом',
    rewriteCarriedHint: 'Агент напишет новый видеопромпт по утверждённым опорам; принятое предложение заменит перенесённый текст',
    rewriteCarriedTitle: 'Переписать видеопромпт с агентом?',
    rewriteCarriedDescription:
      'Агент напишет новый видеопромпт по утверждённым опорам и вашим указаниям. Если вы примете его предложение, перенесённый текст будет заменён.',
    prepareRequest: `Подготовить запрос`,
    prepareRequestHint: 'Приложение соберёт запрос по утверждённым опорам и видеопромпту: модель и параметры — по правилам провайдера. Запрос не отправляется',
    reviseOpen: `Доработать с агентом`,
    revisePromptHint: 'Агент перепишет видеопромпт по вашему замечанию. Текущий промпт и подготовленный запрос остаются, пока вы не примете его предложение',
    /** Доработка называет этап, который агент переделает, а поле замечания — что именно исправить. */
    reviseOpenFor: {
      description: 'Доработать описание',
      frames: 'Доработать с агентом',
      prompt: 'Доработать видеопромпт'
    },
    noteFor: {
      description: 'Что исправить в описании и плане опор',
      frames: 'Что исправить в текущем этапе',
      prompt: 'Что исправить в видеопромпте'
    },
    noteForReferences: 'Что исправить в описании и референсах',
    instructionOpen: `Добавить указания`,
    instruction: `Указания агенту`,
    instructionHint: `Необязательно. Агент учтёт их при подготовке видеопромпта.`,
    frameHint: ({ nextFrame }: { nextFrame: string }) =>
      `Создаёт кандидата опоры ${nextFrame} по принятому описанию; утверждённые опоры и действующие замечания передаются в задание`,
    createHint: 'Создаёт кандидата следующей опоры по принятому описанию',
    keyframes: 'Опор',
    keyframesAuto: 'Авто',
    keyframesHint: ({ limit }: { limit: number }) =>
      `Сколько опорных кадров будет в описании. «Авто» — решает агент; одна опора — только начало плана; провайдер видео принимает до ${limit}`,
    keyframesManual: 'Одна опора: видео этого плана создаётся вне приложения по одному изображению'
  },
  regenerateDialog: {
    title: ({ shot }: { shot: string }) => `Подготовить повтор ${shot}`,
    confirm: labels.prepareRetry,
    fromResult: ({ attempt }: { attempt: string }) => `Источник запроса — «${attempt}». В новую попытку перейдут её видеопромпт и входные файлы.`,
    fromPlan: 'Для новой попытки приложение возьмёт последний подготовленный запрос плана. Если его нет, использует запрос принятого комплекта.',
    description: `Запрос не отправляется, кредиты не списываются. Перед платной отправкой приложение покажет новую таблицу параметров, входы и SHA256 запроса для отдельного подтверждения.`
  },
  requestModelSelection: {
    replaced: ({ preferredModel, selectedModel, reason }: { preferredModel: string | null; selectedModel: string; reason: string }) =>
      `Предпочтительная модель ${preferredModel} заменена на ${selectedModel}. ${reason}`,
    selected: ({ selectedModel, reason }: { selectedModel: string; reason: string }) => `Выбрана модель ${selectedModel}. ${reason}`
  },
  requestParameters: {
    heading: `Параметры запроса`,
    empty: `Дополнительные параметры не заданы.`,
    looks: 'Образы'
  },
  requestPrompt: {
    heading: `Промпт запроса`
  },
  sendRequestDialog: {
    imageUnavailable: 'Не удалось открыть изображение.',
    consentGiven: 'Согласие на этот запрос уже дано.',
    service: 'сервисе',
    sending: 'Запрос уже отправляется.',
    quotePending: 'Дождитесь проверки стоимости.',
    quoteRequired: 'Оценки нет. Нажмите «Обновить оценку».',
    insufficient: commonTexts.generation.insufficientCredits,
    unknownBalance: 'Оценка недоступна. Нажмите «Я согласен», чтобы разрешить один запрос.',
    balanceUnconfirmed: 'Остаток кредитов не подтверждён. Обновите оценку.',
    hashMissing: 'У запроса нет хеша: подготовьте запрос заново.',
    quoteMismatch: 'Оценка относится к другой версии запроса. Обновите оценку.',
    title: commonTexts.generation.confirmPrompt,
    sendPending: 'Дождитесь окончания отправки запроса.',
    confirm: 'Отправить и списать кредиты',
    description: `Проверьте промпт и материалы перед отправкой платного запроса. Подтверждение разрешает одну попытку генерации.`,
    requestSummary: ({
      shot,
      image,
      frameId,
      provider,
      command,
      model
    }: {
      shot: string;
      image: string | boolean | undefined;
      frameId: string | undefined;
      provider: string | undefined;
      command: string | undefined;
      model: string;
    }) => `План ${shot}${image ? `, опора ${frameId}` : ''}, провайдер ${provider ?? 'не указан'}${command ? `, команда ${command}` : ''}, модель ${model}.`,
    paymentDescription: ({ providerTitle }: { providerTitle: string }) =>
      `Оплата кредитами аккаунта ${providerTitle}. Списание может отличаться от оценки. Приложение отправит один запрос и сохранит полученный результат в попытке.`,
    checking: ({ providerTitle }: { providerTitle: string }) => `Оцениваем стоимость запроса и проверяем остаток кредитов в ${providerTitle}.`,
    agreed: `Вы согласились отправить этот запрос с неизвестной стоимостью.`,
    agree: `Я согласен`,
    refresh: `Обновить оценку`,
    sendError: ({ sendError }: { sendError: string }) =>
      `${sendError} Закройте диалог для проверки состояния попытки или обновите оценку для нового подтверждения.`,
    hash: ({ sha256 }: { sha256: string | null }) => `Хеш запроса (SHA-256): ${sha256 ?? ''}`
  },
  input: {
    keyframeSlot: 'Ключевой кадр',
    input: 'Входной материал',
    sceneChanged:
      'Постановка или унаследованное состояние плана изменились после подготовки попытки: описание, опоры и промпт могут не соответствовать сценарию.'
  },
  workflow: {
    derived: ({ source }: { source: string }) => `План собирается из материала ${source}: описание, опоры и генерация для него не нужны.`,
    stale: 'предложение агента устарело: отклоните его или подготовьте заново',
    ready: 'предложение агента ждёт применения или отклонения',
    invalid: 'ответ агента не прошёл проверку: просмотрите и отклоните',
    failed: 'задание агента завершилось ошибкой: просмотрите и отклоните'
  }
} as const;
