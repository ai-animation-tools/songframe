import type { SchemesFile, SchemesView } from './schemes';
import type { ViewFrame } from './viewframe';
import type { SceneViewpoint } from './viewpoint';
import type { DraftKind } from './drafts';
import type { VocalModelId, VocalPreparationView } from './vocals';
import type { SongModelSetup } from './song-models';
import type { AgentAccountResult, AgentCheckResult, AgentEvent, AgentJob, AgentModelsResult, AgentSettings, AgentStartInput } from './agents';
import type {
  ProductionEditInput,
  ProductionEditOptions,
  ProductionExternalEditOptions,
  ProductionFrameCandidate,
  ProductionGenerationMethod,
  ProductionOwnInput,
  ProductionRequestChange,
  ProductionRequestOptions,
  ProductionShootingAdvice,
  ProductionShootingChoices,
  ProductionWorkflowStart,
  ProductionWorkflowView,
  ProductionCompositionImage
} from './production-workflow';
import type { MediaCapabilities, MediaKind, ProviderAuth } from './media-providers';
import type { SavedLookInput, SavedLooksView, ShotLooksView } from './saved-looks';
import type {
  ScenarioCheckFixInput,
  ScenarioCheckFixPreview,
  ScenarioCheckResolveInput,
  ScenarioCheckView,
  ReferenceAdviceView,
  EntityShotsView,
  StoryEdit,
  CastEdit,
  ScenarioWorkflowStart,
  ScenarioWorkflowView
} from './scenario-workflow';
import type { NotificationTarget } from './notifications';
import type { DerivedShotApi } from './derived-shot';
import type { EffectsApi } from './effects';
import type { MontageApi } from './montage';
import type { MontageWindowApi } from './montage-window';
import type { CameraWindowApi } from './camera-window';
import type { ScenarioStatus } from './scenario-status';
import type { ReferenceImageGenerationApi } from './reference-image-generation';
import type { AiAccess } from './ai-access';
import type { VideoReviewApi } from './video-review';
import type { UpdatesApi } from './updates';
import type { ComponentsApi } from './components';
import type {
  KeyframeNoteScope,
  AcceptOptions,
  PackageView,
  SpeechPlan,
  AcceptedFrame,
  AcceptedKit,
  ProjectCheckpointOperation,
  ProjectHistoryStatus,
  ProjectPoint,
  ProjectRestoreResult,
  ProjectScenarioComparison,
  PromptLogRecord,
  PromptLogSummary,
  RestorableSection,
  ShotSpend,
  StaticShotRecipe,
  StaticShotView,
  ProjectSpend,
  SpendRef,
  ResultMedia,
  CleanupAttempt,
  CutPreview,
  AnimaticView,
  AnimaticFragment,
  AppState,
  BriefResult,
  BundleInfo,
  CheckId,
  CheckInfo,
  CheckOptions,
  ExportBundleOptions,
  ProjectSettings,
  ReviewInfo,
  ReviewOptions,
  CastFile,
  CastView,
  CreateProjectInput,
  SpendOutside,
  SpendPage,
  SpendPurchase,
  EnvironmentCheck,
  JobInfo,
  ManualVideo,
  OwnVideoGeneration,
  PickOptions,
  PreviousSessionInfo,
  ProviderBalance,
  RendererErrorReport,
  ProductionView,
  ProductionQuote,
  ProjectStatus,
  ScenarioSaveImpact,
  ScenarioView,
  PreviousFolder,
  ScenesFile,
  ScenesSaveMode,
  SourceManifest,
  SourcesInput,
  SourcesView,
  TimingFile,
  TimingGenerateOptions,
  TimingView,
  ToolResult
} from './types';

/**
 * Контракт window.api — единственный путь интерфейса к Go: каждый метод отображается на сгенерированный binding Wails
 * в адаптере platform/api, а файлы, процессы и задания остаются в Go. Соответствие типов ответам Go проверяет typecheck.
 */
export interface Api {
  ai: {
    /** Явный выбор и проверенная доступность исполнителей; значения по умолчанию не дают разрешение запуска. */
    access(project: string | null): Promise<AiAccess>;
  };
  referenceImages: ReferenceImageGenerationApi;
  derivedShots: DerivedShotApi;
  /** Эффекты поверх принятых планов (свет, зерно, наезд, реверс): превью кадра, рендер, снятие. */
  effects: EffectsApi;
  montage: MontageApi;
  montageWindow: MontageWindowApi;
  cameraWindow: CameraWindowApi;
  /** Проверка, скачивание и установка новой версии приложения только по действию пользователя. */
  updates: UpdatesApi;
  videoReview: VideoReviewApi;
  notifications: {
    /** Подписка на переход из уведомления; возвращает отключение; объект события в renderer не попадает. */
    onOpen(listener: (target: NotificationTarget) => void): () => void;
  };
  media: {
    /** Читает объявления CLI, не загружает референсы и не отправляет генерацию. */
    capabilities(project: string, kind: MediaKind, provider: string): Promise<MediaCapabilities>;
  };
  productionWorkflow: {
    view(project: string, shot: string, packageDir?: string): Promise<ProductionWorkflowView>;
    start(input: ProductionWorkflowStart): Promise<ProductionWorkflowView>;
    apply(project: string, shot: string, packageDir: string | undefined, id: string): Promise<ProductionWorkflowView>;
    /**
     * Применение описания или видеопромпта и той же операцией Go ответ на вопрос о нём: approve — принять, revise — доработка с
     * замечанием note. Вопрос и ответ пишутся подряд, production.view между ними попытку не читает.
     */
    applyAnswered(
      project: string,
      shot: string,
      packageDir: string | undefined,
      id: string,
      verdict: 'approve' | 'revise',
      note: string
    ): Promise<ProductionWorkflowView>;
    discard(project: string, shot: string, packageDir: string | undefined, id: string): Promise<ProductionWorkflowView>;
    /** Исправления из отказа агента записываются в состояние плана в сценарии, отказ отклоняется; агент не запускается. */
    fixScenario(project: string, shot: string, packageDir: string | undefined, id: string): Promise<ProductionWorkflowView>;
    /** Готовит или открывает финал по показанному черновику. Оплачивается только через отдельное подтверждение. */
    prepareFinal(project: string, shot: string, packageDir: string, resultToken: string): Promise<ProductionWorkflowView>;
    /**
     * Новая попытка с теми же опорами: описание, утверждённые опоры и срез речи выбранной попытки
     * переносятся, видеопромпт — неутверждённым. Вид — новой попытки.
     */
    retryWithFrames(project: string, shot: string, packageDir: string): Promise<ProductionWorkflowView>;
    /**
     * Новая попытка только с первой опорой: описание, первая утверждённая опора и срез речи выбранной
     * попытки переносятся, выбор опор — одна, видеопромпт пишется заново. Вид — новой попытки.
     */
    retryFirstFrame(project: string, shot: string, packageDir: string): Promise<ProductionWorkflowView>;
    generateFrames(project: string, shot: string, packageDir: string): Promise<ProductionWorkflowView>;
    importFrames(project: string, shot: string, packageDir: string, images: ProductionFrameCandidate[]): Promise<ProductionWorkflowView>;
    /** Ручная попытка: собирает без агента пакет для генерации вне приложения (опоры, у речевого плана срез речи, промпт). */
    buildManual(project: string, shot: string, packageDir: string): Promise<ProductionWorkflowView>;
    /**
     * Запрос видео собирает приложение без агента по утверждённым опорам и видеопромпту: модель и параметры — по
     * правилам провайдера, затем вопрос «Отправить». change — изменение на этом вопросе: запрос собирается заново.
     */
    prepareRequest(project: string, shot: string, packageDir: string, change: ProductionRequestChange | null): Promise<ProductionWorkflowView>;
    /** Модели и выбираемые параметры для изменения подготовленного запроса попытки. */
    requestOptions(project: string, shot: string, packageDir: string): Promise<ProductionRequestOptions>;
    /** Способ генерации видео попытки: провайдер проекта или вручную вне приложения; до утверждения видеопромпта. */
    setGenerationMethod(project: string, shot: string, packageDir: string, method: ProductionGenerationMethod): Promise<ProductionWorkflowView>;
    /** Попытка по референсам: утвердить все её референсы; доступ к агенту не нужен. */
    approveReferences(project: string, shot: string, packageDir: string): Promise<ProductionWorkflowView>;
    /** Попытка по референсам: убрать референс id (последний Go не убирает). */
    removeReference(project: string, shot: string, packageDir: string, id: string): Promise<ProductionWorkflowView>;
    /** Попытка по референсам: заменить референс id файлом path (абсолютный путь: свой файл или кадр из «Взять кадр»); замена утверждена. */
    replaceReference(project: string, shot: string, packageDir: string, id: string, path: string): Promise<ProductionWorkflowView>;
    /**
     * Снимок вида из камеры, нарисованный по отпечатку digest вида плана, — схема композиции опор попытки. Отпечаток,
     * разошедшийся с текущим, отклоняется: снимок рисуется заново.
     */
    saveComposition(project: string, shot: string, packageDir: string, digest: string, images: ProductionCompositionImage[]): Promise<ProductionWorkflowView>;
    /** Выключатель «Схема композиции» попытки. */
    setComposition(project: string, shot: string, packageDir: string, enabled: boolean): Promise<ProductionWorkflowView>;
    /** Своё описание с планом опор или свой видеопромпт без агента; с approve Go принимает их той же операцией. */
    saveOwn(input: ProductionOwnInput): Promise<ProductionWorkflowView>;
    /** Изображения, которые может назвать опора своего плана (разрешённые входы плана). */
    referenceImages(project: string, shot: string): Promise<string[]>;
    /** Пределы правки видео и исходники: результат попытки packageDir или, при пустом, принятый комплект плана. */
    editOptions(project: string, shot: string, packageDir: string): Promise<ProductionEditOptions>;
    externalEditOptions(project: string, shot: string, path: string): Promise<ProductionExternalEditOptions>;
    shootingChoices(project: string, shot: string): Promise<ProductionShootingChoices>;
    startShootingAdvice(project: string, shot: string): Promise<ProductionShootingAdvice>;
    shootingAdvice(project: string, shot: string, jobId: string): Promise<ProductionShootingAdvice>;
    /** Новая попытка правки готового видео по окну «Исправить деталь»; платной отправки нет, вид — новой попытки. */
    createEdit(input: ProductionEditInput): Promise<ProductionWorkflowView>;
  };
  scenarioWorkflow: {
    view(project: string): Promise<ScenarioWorkflowView>;
    start(input: ScenarioWorkflowStart): Promise<ScenarioWorkflowView>;
    apply(project: string, id: string): Promise<ScenarioWorkflowView>;
    saveRevisionDraft(project: string, id: string, selected: string, note: string): Promise<ScenarioWorkflowView>;
    approveStory(edit: StoryEdit): Promise<ScenarioWorkflowView>;
    approveCast(edit: CastEdit): Promise<ScenarioWorkflowView>;
    approveCurrent(project: string): Promise<ScenarioWorkflowView>;
    approveScenes(project: string): Promise<ScenarioWorkflowView>;
    discard(project: string, id: string): Promise<ScenarioWorkflowView>;
    /** Последняя проверка сценария агентом и доступность новой; агента не запускает. */
    checkView(project: string): Promise<ScenarioCheckView>;
    /** Запуск проверки сценария агентом; сценарий не меняется. */
    startCheck(project: string): Promise<ScenarioCheckView>;
    /** Правки выбранных проблем проверки и задетые ими планы, без записи. */
    checkFixPreview(project: string, issues: number[]): Promise<ScenarioCheckFixPreview>;
    /** Запись правок проблем проверки в сценарий; принятые планы из keep остаются принятыми. */
    applyCheckFixes(input: ScenarioCheckFixInput): Promise<ScenarioCheckView>;
    /** Отметка проблемы проверки «решено вручную» или её снятие; сценарий не меняется. */
    resolveCheckIssue(input: ScenarioCheckResolveInput): Promise<ScenarioCheckView>;
    /** Последние рекомендации агента по референсам и доступность новых; агента не запускает. */
    adviceView(project: string): Promise<ReferenceAdviceView>;
    /** Запуск рекомендаций по референсам; проект не меняется. */
    startAdvice(project: string): Promise<ReferenceAdviceView>;
    /** Готовые рекомендации текстом Markdown в файл из системного диалога; null — диалог отменён. */
    saveAdvice(project: string): Promise<string | null>;
    /** Таблица «Сущности по планам»: планы, крупные планы, стороны камеры, изображения и образ; только чтение. */
    entityShots(project: string): Promise<EntityShotsView>;
  };
  agents: {
    getSettings(): Promise<AgentSettings | null>;
    getProviderSettings(provider: AgentSettings['provider']): Promise<AgentSettings | null>;
    saveProviderSettings(settings: AgentSettings): Promise<AgentSettings>;
    saveSettings(settings: AgentSettings | null): Promise<AgentSettings | null>;
    /** Проверяет форму без сохранения, генерации и проверки доступа к модели. */
    check(settings: AgentSettings): Promise<AgentCheckResult>;
    /** Получает доступные CLI сведения об аккаунте и лимитах без генерации и сохранения формы. */
    account(settings: AgentSettings): Promise<AgentAccountResult>;
    /** Каталог моделей найденного CLI служебным вызовом; пустой список не запрещает ввод модели вручную. */
    models(settings: AgentSettings): Promise<AgentModelsResult>;
    start(input: AgentStartInput): Promise<AgentJob>;
    cancel(id: string): Promise<AgentJob>;
    get(id: string): Promise<AgentJob | null>;
    list(project?: string): Promise<AgentJob[]>;
    /** Возвращает отключение подписки; объект события Wails в renderer не попадает. */
    onEvent(listener: (event: AgentEvent) => void): () => void;
  };
  app: {
    state(): Promise<AppState>;
  };
  projects: {
    open(path: string): Promise<ProjectStatus>;
    create(input: CreateProjectInput): Promise<ProjectStatus>;
    validateNew(input: CreateProjectInput): Promise<string[]>;
    status(path: string): Promise<ProjectStatus>;
    /** Меняет название без переименования папки и без изменения настроек генерации. */
    rename(path: string, name: string): Promise<ProjectStatus>;
    close(): Promise<void>;
    forget(path: string): Promise<void>;
    /** Название, имя MP4 аниматика, инструкции агенту и блок generation из plan/project.json. */
    settings(project: string): Promise<ProjectSettings>;
    saveSettings(project: string, settings: ProjectSettings): Promise<ProjectSettings>;
    /** Черновик несохранённых правок страницы из каталога состояния приложения (не из проекта); нет — пустая строка. */
    readDraft(project: string, kind: DraftKind): Promise<string>;
    /** Атомарно записывает черновик страницы (JSON) в каталог состояния; файлы проекта не меняются. */
    writeDraft(project: string, kind: DraftKind, content: string): Promise<void>;
    /** Удаляет черновик после сохранения или отказа от правок; отсутствующий — не ошибка. */
    removeDraft(project: string, kind: DraftKind): Promise<void>;
  };
  sheets: import('./sheets').SheetsApi;
  sources: {
    view(project: string): Promise<SourcesView>;
    validate(project: string, input: SourcesInput): Promise<string[]>;
    save(project: string, input: SourcesInput): Promise<SourceManifest>;
  };
  /**
   * Сохранённые образы у референсов «Исходников» в аккаунте провайдера видео проекта. Действия бесплатные;
   * привязки хранятся в каталоге состояния приложения, проект не меняется. Каждое действие возвращает новое
   * состояние целиком.
   */
  savedLooks: {
    /**
     * Статусы образов референсов. Библиотека аккаунта держится в памяти Go около 10 минут: без refresh повторный вызов
     * не ходит к провайдеру, а «устарел» пересчитывается локально. refresh — явное обновление кнопкой: список
     * запрашивается всегда. Сбой списка — в error без отказа; при прежней библиотеке report остаётся с previous и checkedAt.
     */
    view(project: string, refresh?: boolean): Promise<SavedLooksView>;
    /** Создаёт образ из сохранённых снимков референса и привязывает его. */
    create(project: string, reference: string, input: SavedLookInput): Promise<SavedLooksView>;
    /**
     * Привязывает к референсу готовый образ аккаунта. other — пользователь подтвердил образ другого героя (группа other
     * groupAccountLooks): без подтверждения Go такой образ не привязывает.
     */
    bind(project: string, reference: string, look: string, other: boolean): Promise<SavedLooksView>;
    /** Убирает привязку; образ остаётся в аккаунте. */
    unbind(project: string, reference: string): Promise<SavedLooksView>;
    /** Удаляет образ из аккаунта необратимо: вызывать только после отдельного подтверждения пользователя. */
    remove(project: string, look: string): Promise<SavedLooksView>;
    /**
     * Герои «В кадре» плана со статусами образов одним бесплатным списком; сбой списка — в error. method — способ новой
     * попытки: 'references' («По референсам») или 'edit' (правка видео) — модель и предел образов берутся из его режима;
     * без способа — по опорам.
     */
    shot(project: string, shot: string, method?: 'references' | 'edit', shootingModel?: string): Promise<ShotLooksView>;
  };
  timing: {
    vocalsView(project: string): Promise<VocalPreparationView>;
    downloadVocalModel(model: VocalModelId): Promise<JobInfo>;
    separateVocals(project: string, model: VocalModelId): Promise<JobInfo>;
    selectVocal(project: string, id: string): Promise<VocalPreparationView>;
    deleteVocal(project: string, id: string): Promise<VocalPreparationView>;
    songModelSetup(): Promise<SongModelSetup>;
    downloadSongModels(): Promise<JobInfo>;
    start(project: string, options: TimingGenerateOptions): Promise<JobInfo>;
    cancel(jobId: string): Promise<JobInfo>;
    view(project: string): Promise<TimingView>;
    save(project: string, timing: TimingFile): Promise<TimingFile>;
  };
  cast: {
    view(project: string): Promise<CastView>;
    /** Создаёт кастинг из референсов исходников или дополняет существующий. */
    init(project: string): Promise<CastFile>;
    /** Записывает кастинг. Планы, где изменённые начальные состояния не участвуют, остаются принятыми; остальные задетые —
     * «Постановка изменена». */
    save(project: string, cast: CastFile, productionVersion: string): Promise<CastFile>;
    /** Запись кастинга с выбором по плану, как у сценария: планы из keep тоже остаются принятыми или продолжают попытку. */
    saveKeeping(project: string, cast: CastFile, keep: string[], productionVersion: string): Promise<CastFile>;
    /** Какие планы по смыслу затронет сохранение кастинга: только те, где участвуют сущности с изменённым начальным
     * состоянием (или мир). Ничего не пишет. */
    saveImpact(project: string, cast: CastFile): Promise<ScenarioSaveImpact>;
  };
  schemes: {
    /** Схемы локаций, локации кастинга и проблемы; ничего не пишет. */
    view(project: string): Promise<SchemesView>;
    /** Проверяет схемы по кастингу и атомарно записывает plan/schemes.json; отказ оставляет прежний файл. */
    save(project: string, document: SchemesFile): Promise<SchemesFile>;
    /** Факты кадра точки съёмки по схемам и кастингу проекта — то, что получит агент; ничего не пишет. */
    frame(project: string, viewpoint: SceneViewpoint): Promise<ViewFrame>;
  };
  scenario: {
    /** Готовность сценария для страниц, которые работают со сценами. */
    status(project: string): Promise<ScenarioStatus>;
    view(project: string): Promise<ScenarioView>;
    /** Записывает сценарий. Сценарий из одних частей сохраняется черновиком и с проблемами частей (их отдаёт validateScenes);
     * mode=keep оставляет принятые комплекты и пакеты затронутых планов в силе: правка не относится к сюжету. */
    saveScenes(project: string, scenes: ScenesFile, mode: ScenesSaveMode, productionVersion: string): Promise<ScenesFile>;
    /** Запись сценария с выбором по плану: принятые планы из keep остаются принятыми, остальные задетые — «Постановка изменена». */
    saveScenesKeeping(project: string, scenes: ScenesFile, keep: string[], productionVersion: string): Promise<ScenesFile>;
    /** Изменённый список сохраняется вместе с постановкой. При scenes = null меняется только список. */
    saveWithPrevious(
      project: string,
      scenes: ScenesFile | null,
      folders: PreviousFolder[],
      mode: ScenesSaveMode,
      keep: string[],
      productionVersion: string
    ): Promise<ScenesFile>;
    /** Версия учитывает и порядок выбранных папок, если список редактировали. */
    saveImpact(project: string, scenes: ScenesFile, folders?: PreviousFolder[]): Promise<ScenarioSaveImpact>;
    /** Проверка реестра без записи: список проблем. */
    validateScenes(project: string, scenes: ScenesFile): Promise<string[]>;
    brief(project: string, scenes: ScenesFile, shot: string, phase: 'before' | 'after'): Promise<BriefResult>;
  };
  production: {
    view(project: string): Promise<ProductionView>;
    /**
     * Ответ пользователя на вопрос пакета: пишется через shot_workflow decide. Утверждённый видеопромпт уходит в
     * запрос оригиналом, перевод агента только для чтения.
     */
    decide(project: string, packageDir: string, verdict: string, note?: string, decisionToken?: string, noteScope?: KeyframeNoteScope): Promise<void>;
    /** Вернуть утверждённую опору на доработку с замечанием, пока видеопромпт не утверждён. */
    reopenFrame(project: string, packageDir: string, frame: string, note: string, noteScope: KeyframeNoteScope): Promise<void>;
    /** Прежний вариант опоры (имя из variants опоры пакета) снова становится её кандидатом; текущий файл уходит в прежние. */
    restoreFrame(project: string, packageDir: string, frame: string, variant: string): Promise<void>;
    /** Свой файл source (абсолютный путь) вместо утверждённой опоры, без замечания; прежний файл — в прежние варианты. */
    replaceFrame(project: string, packageDir: string, frame: string, source: string): Promise<void>;
    /** Оставить неотправленный пакет в силе для текущей постановки плана: правка сценария не меняет его материалы. */
    keepPackageForScene(project: string, packageDir: string): Promise<void>;
    /** Принятое видео плана остаётся в силе для изменённой постановки: принятый отпечаток в production-status.json становится текущим (только при причине scene_changed). */
    keepAcceptedForScene(project: string, shot: string): Promise<void>;
    /** Необязательное указание к опоре до её создания: записывается как замечание к опорам. */
    addKeyframeNote(project: string, packageDir: string, frame: string, note: string, noteScope: KeyframeNoteScope): Promise<void>;
    /** Включить или снять замечание к опорам пакета. */
    setKeyframeNote(project: string, packageDir: string, id: number, active: boolean): Promise<void>;
    /** Платная отправка подготовленной попытки пакета; разрешение даёт нажатие кнопки. */
    quote(project: string, packageDir: string, expectedSha: string, decisionToken?: string): Promise<ProductionQuote>;
    submit(
      project: string,
      packageDir: string,
      expectedSha: string,
      decisionToken?: string,
      quoteToken?: string,
      unknownCostConsentToken?: string
    ): Promise<JobInfo>;
    /** Продолжает получение по сохранённому ID задания; без ID доступны только два действия ниже. */
    resume(project: string, packageDir: string): Promise<JobInfo>;
    /** Неизвестный исход: файл, скачанный пользователем из истории генераций сервиса, становится оригиналом попытки. */
    attachResult(project: string, packageDir: string, files: string[], partial: boolean): Promise<JobInfo>;
    /** Неизвестный исход: генерации нет в истории сервиса, попытка снова ждёт подтверждения отправки. */
    markNotCreated(project: string, packageDir: string): Promise<void>;
    /** Видео, созданное вне приложения по пакету ручной генерации, становится оригиналом попытки с источником и примечаниями. */
    attachManual(project: string, packageDir: string, result: ManualVideo): Promise<JobInfo>;
    /** Другое видео вместо загруженного вручную и ещё не принятого: прежняя копия в попытке заменяется. */
    replaceManual(project: string, packageDir: string, result: ManualVideo): Promise<JobInfo>;
    /**
     * Своё видео плана: новая попытка без описания и опор попытки, видео MP4 сразу становится её результатом; packageDir — папка
     * попытки. generation — входы генерации и промпт, по которым видео сделано вне приложения; пустые — видео без них.
     */
    attachOwnVideo(project: string, shot: string, result: ManualVideo, generation: OwnVideoGeneration): Promise<{ packageDir: string; job: JobInfo }>;
    /** Выбирает кандидат опоры; художественное утверждение кадра выполняется отдельно. */
    selectImage(project: string, packageDir: string, index: number, expectedResultToken: string): Promise<void>;
    /** У результата повторяет запрос указанной попытки. Из меню плана берёт последний запрос. */
    regenerate(project: string, shot: string, packageDir?: string): Promise<JobInfo>;
    accept(project: string, shot: string, packageDir: string, options: AcceptOptions): Promise<JobInfo>;
    /** Шаг «Сборка» попытки плана из опор: опоры-состояния, моменты смены, параметры и последний предпросмотр. */
    staticShot(project: string, packageDir: string): Promise<StaticShotView>;
    /** Сохраняет моменты смены и параметры сборки из опор; предпросмотр после этого устаревает. */
    saveStaticRecipe(project: string, packageDir: string, recipe: StaticShotRecipe): Promise<StaticShotView>;
    /** Задание сборки предпросмотра из опор из утверждённых опор; пишет только папку попытки. */
    buildStatic(project: string, packageDir: string): Promise<JobInfo>;
    /** Приёмка свежего предпросмотра сборки из опор в assets; replace — согласие заменить принятый комплект. */
    acceptStatic(project: string, shot: string, packageDir: string, replace: boolean, expectedCleanup: CleanupAttempt[]): Promise<JobInfo>;
    contactSheet(project: string, packageDir: string): Promise<JobInfo>;
    /** Строки песни в окне речевого плана и предложенные границы среза. */
    speechPlan(project: string, shot: string, packageDir?: string): Promise<SpeechPlan>;
    /** Источник генерации, опоры, промпт и срез речи принятого плана по его комплекту; null — комплекта из генерации нет. */
    acceptedKit(project: string, shot: string): Promise<AcceptedKit | null>;
    /** Расход плана: попытки, отправки, суммы в исходных единицах, неизвестный расход и стоимость секунды принятого материала. */
    spend(project: string, shot: string): Promise<ShotSpend>;
    /** Расход клипа по всем планам: суммы по единицам с планами, планы без цены и с неизвестным списанием. */
    projectSpend(project: string): Promise<ProjectSpend>;
    /** Указать или исправить стоимость записи, которую не сообщил сервис; amount null снимает её. Пишет только журнал расхода. */
    setSpendAmount(project: string, ref: SpendRef, amount: number | null, unit: string): Promise<void>;
    /** Цена принятого плана, у которого нет записи принятого видео в журнале. */
    priceAccepted(project: string, shot: string, amount: number, unit: string): Promise<void>;
    /** Другие попытки плана, которые удалит приёмка пакета, с оплаченной генерацией или загруженным видео и их ценой. */
    acceptCleanup(project: string, shot: string, packageDir: string): Promise<CleanupAttempt[]>;
    /** Длина, кадр и частота показанного оригинала попытки (ffprobe); null — оригинала нет. */
    resultMedia(project: string, packageDir: string): Promise<ResultMedia | null>;
    /** Длина, кадр и частота оригинала принятого комплекта плана (ffprobe) для «Изменить участок»; null — оригинала нет. */
    kitMedia(project: string, shot: string): Promise<ResultMedia | null>;
    /** Предпросмотр участка так, как его примет приёмка, под звук окна песни; ролик пишется в preview/ попытки. */
    cutPreview(project: string, packageDir: string, options: AcceptOptions): Promise<CutPreview>;
    /** Новый участок принятого плана из оригинала комплекта: без повторной загрузки и новой записи расхода. */
    recut(project: string, shot: string, options: AcceptOptions): Promise<JobInfo>;
    /** Предпросмотр нового участка принятого плана под звук окна песни; ролик — в каталоге состояния приложения. */
    recutPreview(project: string, shot: string, options: AcceptOptions): Promise<CutPreview>;
    /**
     * Кадр frame принятого видео плана без эффекта — PNG полного размера в папке загрузок под именем
     * папки проекта: для референсов и своих опор. Файлы проекта не меняются.
     */
    takeFrame(project: string, shot: string, frame: number): Promise<AcceptedFrame>;
    /** Режет точный WAV липсинка в audio/ пакета; без границ — по разметке «Таймингов». */
    prepareSpeech(project: string, packageDir: string, bounds?: { start: number; end: number }): Promise<PackageView>;
    /** Снова задать вопрос о полученном результате пакета приложения, если ответ уже записан. */
    reopenQuestion(project: string, packageDir: string): Promise<void>;
    /** Удалить пакет попытки целиком, включая оплаченный оригинал; незавершённая отправка не удаляется. */
    discardAttempt(project: string, packageDir: string): Promise<void>;
    /** Пакет для монтажёра: таблица планов, EDL, FCPXML, строки песни; с копированием медиа по желанию. */
    exportBundle(project: string, options: ExportBundleOptions): Promise<JobInfo>;
    listBundles(project: string): Promise<BundleInfo[]>;
    /** Удаляет собранную папку BundleInfo.dir вместе с экспортом и копиями медиа. */
    removeBundle(project: string, path: string): Promise<void>;
  };
  /** Страница «Расход» клипа и покупки по месяцам для курса в долларах (каталог состояния, общий для проектов). */
  spend: {
    /** Записи журнала расходов со статусом, частью сценария и суммой в $ по курсу месяца записи. Только чтение. */
    page(project: string): Promise<SpendPage>;
    /** День записи без даты (ГГГГ-ММ-ДД); дату, поставленную приложением, не меняет. */
    setDate(project: string, ref: SpendRef, date: string): Promise<void>;
    /** Строка расхода вне приложения; возвращает её ID. */
    addOutside(project: string, value: SpendOutside): Promise<string>;
    updateOutside(project: string, id: string, value: SpendOutside): Promise<void>;
    deleteOutside(project: string, id: string): Promise<void>;
    /** Строки ids в показанном порядке — в CSV через системный диалог; null — выбор файла отменён. */
    exportCsv(project: string, ids: string[]): Promise<string | null>;
    /** Покупки по месяцам. */
    purchases(): Promise<SpendPurchase[]>;
    /** Список покупок целиком; возвращает сохранённый с назначенными ID. */
    savePurchases(list: SpendPurchase[]): Promise<SpendPurchase[]>;
  };
  projectHistory: {
    /** Git проекта: несохранённое по разделам и последняя точка; без Git — available=false. */
    status(project: string): Promise<ProjectHistoryStatus>;
    /** «Сохранить точку»: коммит всех изменений с подписью; без изменений ничего не создаёт. */
    save(project: string, message: string): Promise<ProjectHistoryStatus>;
    /** Автоматическая точка перед операцией frontend; сбой Git попадает в status.autoError. */
    checkpoint(project: string, operation: ProjectCheckpointOperation): Promise<void>;
    /** Последние точки от новых к старым. */
    points(project: string): Promise<ProjectPoint[]>;
    /** Возврат файлов-источников раздела к точке; текущее состояние сначала сохраняется точкой. */
    restore(project: string, point: string, section: RestorableSection): Promise<ProjectRestoreResult>;
    /** Сравнение сценария точки с текущим в терминах планов. */
    compareScenario(project: string, point: string): Promise<ProjectScenarioComparison>;
  };
  promptLog: {
    /** Отправки проекта агенту и сервисам генерации, от новых к старым (plan/prompt-log). */
    list(project: string, query: string): Promise<PromptLogSummary[]>;
    /** Полная запись отправки: промпт, контекст, вложения, ответ; null — записи нет. */
    get(project: string, id: string): Promise<PromptLogRecord | null>;
  };
  animatic: {
    view(project: string): Promise<AnimaticView>;
    /** Задание: update_scene_views, затем build_animatic (с --plan-only только проверка входов). */
    build(project: string, planOnly: boolean): Promise<JobInfo>;
    /**
     * Задание просмотра планов from…to под участок песни: update_scene_views, затем build_animatic --from --to.
     * Возвращается отдельный путь результата вместе с заданием и его диапазоном; latest не меняется.
     */
    fragment(project: string, from: string, to: string): Promise<AnimaticFragment>;
  };
  checks: {
    list(): Promise<CheckInfo[]>;
    /** Одна проверка заданием: журнал и код завершения в jobs. */
    run(project: string, id: CheckId, options?: CheckOptions): Promise<JobInfo>;
    /** Все проверки одним заданием, без остановки на первой ошибке. */
    runAll(project: string, options?: CheckOptions): Promise<JobInfo>;
    /** update_scene_views без --check: перерисовывает представления и карточки. */
    updateViews(project: string): Promise<JobInfo>;
    /** Проба стыков build_review в plan/batches/review-<метка>/review.mp4. */
    buildReview(project: string, options: ReviewOptions): Promise<JobInfo>;
    listReviews(project: string): Promise<ReviewInfo[]>;
    /** Удаляет ReviewInfo.video и одноимённый JSON рецепта, сохраняя соседние рабочие файлы. */
    removeReview(project: string, path: string): Promise<void>;
  };
  jobs: {
    /** Задания этого и прошлых сеансов; у прошлых log пуст, хвост журнала даёт get. */
    list(): Promise<JobInfo[]>;
    get(id: string): Promise<JobInfo | null>;
    /** Повторяет только сохранение истории и журнала, не запуская задание заново. */
    saveHistory(id: string): Promise<JobInfo>;
    /** Сведения задания и его журнал с диска одним текстом для копирования. */
    copyText(id: string): Promise<string>;
  };
  diagnostics: {
    /** Необработанная ошибка окна в журнал сбоев localDir/logs/app.log. */
    reportRendererError(report: RendererErrorReport): void;
    /** Сведения об аварийном прошлом сеансе; один раз за запуск, иначе null. */
    crashNotice(): Promise<PreviousSessionInfo | null>;
    /** Сбой прошлого сеанса на весь текущий сеанс (в отличие от одноразового crashNotice): время и версия запуска; null, если сбоя не было. */
    previousSession(): Promise<PreviousSessionInfo | null>;
    /** Отчёт для разработчика через диалог сохранения; путь файла или null при отмене. */
    saveReport(): Promise<string | null>;
  };
  environment: {
    check(onProgress?: (check: EnvironmentCheck) => void): Promise<EnvironmentCheck[]>;
    /** Вход в платного провайдера: приложение открывает страницу авторизации в браузере и ждёт подтверждения. */
    loginProvider(provider: string): Promise<{ ok: boolean; message: string }>;
    /** Идущие входы по id провайдера; пустая строка означает, что адрес ещё готовится. */
    activeLogins(): Promise<Record<string, string>>;
    /** Прервать ожидание входа. */
    cancelLogin(provider: string): Promise<void>;
    /** Адрес авторизации текущего входа: страница показывает его ссылкой, если браузер не открылся. */
    onLoginUrl(listener: (value: { provider: string; url: string }) => void): () => void;
    providerAuth(provider: string): Promise<ProviderAuth>;
    /** Остаток кредитов провайдера (бесплатный запрос к его аккаунту); null — недоступен, это не ошибка. Не кэшируется. */
    providerBalance(provider: string): Promise<ProviderBalance | null>;
  };
  tools: {
    run(project: string, name: string, args: string[]): Promise<ToolResult>;
  };
  dialog: {
    pickFolder(options?: PickOptions): Promise<string | null>;
    pickFiles(options?: PickOptions): Promise<string[]>;
  };
  shell: {
    openPath(path: string): Promise<void>;
    /** Веб-адрес http или https в браузере ОС: встроенное окно внешние ссылки само не открывает. */
    openExternal(url: string): Promise<void>;
    /** Текст небольшого файла (текст песни, идея) для подстановки в форму. */
    readText(path: string): Promise<string>;
    /** Текст буфера обмена ОС для «Вставить» контекстного меню: WebKit не даёт странице читать его сам. */
    clipboardText(): Promise<string>;
    /** Полноэкранный режим окна приложения: полноэкранный просмотр видео растягивает видео сам. */
    setFullscreen(fullscreen: boolean): Promise<void>;
    /** Абсолютный путь в URL локального медиасервера Go для <img>, <audio> и <video>; синхронно. */
    fileUrl(path: string): string;
    /**
     * Файлы, перетащенные с диска на элемент с data-file-drop-target и этим id. Пути приходят
     * событием нативного drop Wails уже после DOM drop; синтетический File пути не даёт.
     */
    onFilesDropped(listener: (drop: FilesDrop) => void): () => void;
    /** Штатное закрытие главного окна ждёт записи. Отказ оставляет редактор открытым. */
    onBeforeClose(save: () => Promise<boolean>): () => void;
  };
  components: ComponentsApi;
}

/** Нативный drop: id целевого элемента и абсолютные пути файлов в порядке ОС. */
export interface FilesDrop {
  targetId: string;
  paths: string[];
}
