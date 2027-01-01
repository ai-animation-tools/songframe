import { productionTexts } from './texts/production';
/** Предметные задания производства; вопросы и решения принадлежат workflow.json пакета. */
import type { AgentJob } from './agents';
import type { Scheme, SchemePoint } from './schemes';
import type { SceneViewpoint, ViewpointPhase } from './viewpoint';

/** Готовый PNG занимает первый кадр. Путь абсолютный в текущем сеансе, координаты панелей — доли ширины и высоты листа. */
export interface ProductionSheet {
  path: string;
  version?: string;
  notes: string;
  panels?: { originalId?: string; source: string; role: string; entity?: string; x: number; y: number; width: number; height: number; crop?: string }[];
}

/** Способ съёмки задаётся при создании попытки. */
export type ProductionAttemptMethod = 'keyframes' | 'references' | 'sheet';

export type ProductionShootingMethod = ProductionAttemptMethod | 'replace' | 'motion';

export interface ProductionShootingOption {
  id: string;
  method: ProductionShootingMethod;
  keyframeCounts?: number[];
  model: string;
  condition: string;
  unavailable: string;
}

export interface ProductionShootingChoices {
  options: ProductionShootingOption[];
  reason: string;
}

export interface ProductionShootingAdvice {
  jobId: string;
  status: 'running' | 'ready' | 'cancelled' | 'failed' | 'invalid' | 'interrupted';
  message: string;
  report: {
    optionId: string | null;
    keyframes: number | null;
    reason: string;
    warning: string | null;
    alternative: { optionId: string; reason: string } | null;
  } | null;
}

export type ProductionPass = 'description' | 'frames' | 'prompt' | 'request';
export interface ProductionFramePrompt {
  id: string;
  role: 'first' | 'middle' | 'last';
  timeSeconds: number;
  prompt: string;
  referencePaths: string[];
  /**
   * Опора повторяет кадр в кадр более раннюю опору (её ID) или кадр принятого плана (путь `<пакет>/continuity/M09-last.png`):
   * промпт пуст, файл приходит копией источника — после утверждения опоры или описания.
   */
  copyOf?: string;
}
/** Кадр принятого плана, которому копия опоры равна кадр в кадр; null — источник копии другая опора. */
export function copyShotFrame(copyOf: string): { shot: string; position: 'first' | 'last' } | null {
  const match = /(?:^|\/)continuity\/(M\d{2}(?:\.\d+)?)-(first|last)\.png$/.exec(copyOf);
  return match ? { shot: match[1], position: match[2] as 'first' | 'last' } : null;
}
/** Ответ на вопрос о применённом описании или видеопромпте, который Go пишет той же операцией (productionWorkflow.applyAnswered). */
export type ProductionApplyAnswer = { verdict: 'approve' | 'revise'; note: string };
/**
 * Свой текст этапа без агента: описание с планом опор, описание с листом или отдельными картинками либо видеопромпт. Go проверяет
 * его теми же правилами, что ответ агента, и применяет к попытке; packageDir не задан — новая попытка с описанием, её способ —
 * method (как у запуска агента).
 */
export type ProductionOwnInput = {
  project: string;
  shot: string;
  packageDir?: string;
  method?: ProductionAttemptMethod;
  /** Явный выбор модели для новой попытки. */
  shootingModel?: string;
  /** Принять текст той же операцией Go: автор своего текста — сам пользователь, отдельного вопроса он не ждёт. */
  approve?: boolean;
} & ProductionOwnText;
/**
 * Свой текст этапа: описание с планом опор, описание по референсам (references — пути картинок от проекта в порядке R01, R02…;
 * роль и сущность каждой Go выводит из пути) или видеопромпт.
 */
export type ProductionOwnText =
  | { stage: 'description'; description: string; requestSeconds: number; keyframes: ProductionFramePrompt[] }
  | { stage: 'description'; description: string; requestSeconds: number; references: string[] }
  | { stage: 'description'; description: string; requestSeconds: number; sheet: ProductionSheet }
  | { stage: 'prompt'; prompt: string };
/** Исходник правки: original — оригинал генерации плана, accepted — принятый ролик комплекта. */
export type ProductionEditVideo = 'original' | 'accepted' | 'external';
/**
 * Видео, которое можно исправить: path — абсолютный путь для плеера, seconds и frameRate — длина и частота кадров по ffprobe;
 * acceptedStart и acceptedEnd — принятый участок оригинала комплекта в секундах оригинала (нет у оригинала попытки и принятого ролика).
 */
export interface ProductionEditSource {
  video: ProductionEditVideo;
  path: string;
  seconds: number;
  frameRate: string;
  acceptedStart?: number | null;
  acceptedEnd?: number | null;
}
/**
 * Пределы режима правки и исходники: у результата попытки один — её оригинал, у принятого комплекта два — оригинал с
 * принятым участком и принятый ролик. maxInputs — сколько картинок и образов вместе принимает режим.
 */
export interface ProductionEditOptions {
  minSeconds: number;
  maxSeconds: number;
  maxInputs: number;
  sources: ProductionEditSource[];
  /** Сущности «В кадре» плана: их изображения из кастинга окно предлагает картинками правки. */
  heroes: { code: string; name: string }[];
}
export type ProductionMotionDirection = 'motion_direction' | 'image_direction';

/** Источник и допустимые режимы для выбранного внешнего файла. */
export interface ProductionExternalEditOptions {
  source: ProductionEditSource;
  heroes: ProductionEditOptions['heroes'];
  windowSeconds: number;
  replace: ProductionExternalEditMode | null;
  motion: (ProductionExternalEditMode & { imageDirectionMaxSeconds?: number }) | null;
}

interface ProductionExternalEditMode {
  minSeconds: number;
  maxSeconds: number;
  unavailableReason?: string;
}
/** Картинка правки: абсолютный путь и код сущности кастинга, если это её изображение. */
export interface ProductionEditImage {
  path: string;
  entity?: string;
}
/**
 * Новая попытка правки готового видео. packageDir — попытка с результатом (video не передаётся: исходник — её оригинал);
 * без него — принятый комплект плана, video обязательно. start и end — участок исходника в секундах; looks — коды героев,
 * чей облик держит сохранённый образ.
 */
export interface ProductionEditInput {
  project: string;
  shot: string;
  packageDir?: string;
  video?: ProductionEditVideo;
  /** Для видео-эталона вместо исходника попытки или комплекта. Без motionDirection заменяется герой в исходной сцене. */
  externalPath?: string;
  motionDirection?: ProductionMotionDirection;
  shootingModel?: string;
  start: number;
  end: number;
  request: string;
  images: ProductionEditImage[];
  looks: string[];
}
export interface ProductionFrameCandidate {
  id: string;
  path: string;
}
/**
 * Изменение подготовленного запроса на вопросе «Отправить»: модель и значения её выбираемых параметров
 * (из ProductionRequestOptions). Go собирает запрос заново, длительность и входы остаются по плану.
 */
export interface ProductionRequestChange {
  /** Только для этой попытки. Без выбора действует разрешение проекта. */
  resolution?: string;
  model: string;
  parameters: Record<string, unknown>;
}
/**
 * Модели команды видео провайдера и параметры, которые пользователь выбирает сам, с текущим запросом попытки.
 * unavailable — почему модель не примет план (опоры, длительность, срез речи, настройки проекта): в окне она выключена.
 * looks — что модель сделает с метками героев видеопромпта: кто потеряет облик или почему сборка остановится.
 */
export interface ProductionRequestOptions {
  /** resolutions — доступные варианты съёмки для этой попытки. */
  models: { id: string; resolutions?: string[]; parameters: { name: string; values: unknown[] }[]; unavailable?: string; looks?: string }[];
  /** Разрешение текущего запроса. */
  resolution?: string;
  /** Модель и выбираемые параметры текущего запроса попытки. */
  model: string;
  parameters: Record<string, unknown>;
  /** В видеопромпте есть метки героев: запрос можно собрать заново без изменений, чтобы он получил новые образы. */
  marked: boolean;
}
/**
 * Картинка из ответа описания попытки «По референсам»: start — кадр принятого предшественника, place — картинка места
 * (изображение сущности кастинга entity или кадр принятого плана), entity — изображение сущности кастинга entity. path — путь от папки проекта.
 */
export interface ProductionReferenceProposal {
  id: string;
  role: 'start' | 'place' | 'entity';
  entity?: string;
  path: string;
  /** Абсолютный путь файла для миниатюры (проект, пакет или вложение задания описания); пусто — файла пока нет. */
  preview?: string;
}
export type ProductionStageProposal =
  | {
      schemaVersion: 1;
      stage: 'description';
      description: string;
      requestSeconds: number;
      /** План опор; у попытки «По референсам» его нет, вместо него — references. */
      keyframes?: ProductionFramePrompt[];
      references?: ProductionReferenceProposal[];
    }
  | { schemaVersion: 1; stage: 'frames'; images: ProductionFrameCandidate[] }
  /** prompt — на языке провайдера видео; translation — тот же промпт по-русски, если агент его предложил. */
  | { schemaVersion: 1; stage: 'prompt'; prompt: string; translation?: string };
/**
 * Противоречие сценария из отказа агента. Поле состояния: кадр, сущность и свойство с текущим значением и его источником
 * (source.shot null — начальное состояние кастинга) и предложенным значением fix (null — не исправляется в этом плане).
 * Поле постановки (field) только объясняется.
 */
export type ProductionScenarioProblem =
  | {
      phase: 'before' | 'after';
      entity: string;
      entityName: string;
      property: string;
      propertyLabel: string;
      current: string | null;
      source: { shot: string | null; phase: 'before' | 'after' | null } | null;
      conflict: string;
      fix: string | null;
    }
  | { field: 'action' | 'camera' | 'continuity' | 'references' | 'viewpoint'; conflict: string };
export interface ProductionProposal {
  id: string;
  jobId: string;
  stage: ProductionPass;
  /** cancelled: пользователь остановил задание агента; interrupted: задание оборвалось без его решения. */
  status: 'running' | 'ready' | 'invalid' | 'failed' | 'cancelled' | 'interrupted' | 'applied';
  stale: boolean;
  message?: string;
  /** Текст ответа агента, не прошедшего проверку: показывается вместо предложения вместе с причиной. */
  agentText?: string;
  /** Агент отказался по скиллу (текстом или списком противоречий), а не ошибся форматом; причина в agentText. */
  refused?: boolean;
  /** Противоречия сценария из отказа описания: таблица «было → станет»; исправления вносит fixScenario. */
  problems?: ProductionScenarioProblem[];
  before: string;
  after: ProductionStageProposal | null;
}
export interface ProductionWorkflowStart {
  project: string;
  shot: string;
  packageDir?: string;
  action: 'prepare' | 'revise' | 'continue';
  note?: string;
  /** Явный этап доработки; запрос видео агент не готовит — его собирает prepareRequest. */
  stage?: 'description' | 'prompt';
  /** Число опор описания, выбранное пользователем (1…keyframeLimit); 0 — «авто», без поля при доработке — прежний выбор попытки. */
  keyframes?: number;
  /**
   * Коды героев с сохранёнными образами, выбранных перед описанием, когда образов больше, чем примет модель; без поля —
   * выбора не было (доработка описания соблюдает выбор попытки).
   */
  looks?: string[];
  /**
   * Способ новой попытки с описания (только для 'prepare'): 'references' — по референсам, 'sheet' — по готовому листу; без поля или
   * 'keyframes' — по опорам. Остальные действия идут способом самой попытки.
   */
  method?: ProductionAttemptMethod;
  /** Явный выбор модели для новой попытки. */
  shootingModel?: string;
  sheet?: ProductionSheet;
}
/** Исходные параметры последнего текстового запуска: повтор использует текущий контекст панели. */
export type ProductionWorkflowRetry = Omit<ProductionWorkflowStart, 'project' | 'shot' | 'packageDir'>;
/** Способ генерации видео попытки: провайдер проекта или вручную вне приложения. */
export type ProductionGenerationMethod = 'provider' | 'manual';

/**
 * Снимок вида из камеры — схема композиции опор плана с точкой съёмки. Go отдаёт всё, из чего снимок рисуется, и
 * отпечаток этих данных; интерфейс рисует кадры phases и сохраняет их (productionWorkflow.saveComposition). frames —
 * сохранённые свежие снимки; пусто — снимка нет или он устарел. enabled — выключатель «Схема композиции» попытки.
 */
export interface ProductionComposition {
  enabled: boolean;
  digest: string;
  phases: ViewpointPhase[];
  viewpoint: SceneViewpoint;
  scheme: Scheme;
  heights: Record<string, number>;
  vehicles: string[];
  /** Длина и ширина машин, заданные в кастинге, м; у машины без размеров — типовые. */
  sizes: Record<string, SchemePoint>;
  /** version — отпечаток снимка: файл перерисовывается под тем же путём, и адрес картинки получает версию. */
  frames: { phase: ViewpointPhase; path: string; version: string }[];
}

/** Снимок кадра phase для сохранения: PNG в base64. */
export interface ProductionCompositionImage {
  phase: ViewpointPhase;
  data: string;
}

export interface ProductionWorkflowView {
  project: string;
  shot: string;
  packageDir: string | null;
  busy: boolean;
  stage: string | null;
  /** Следующий проход по попытке: им интерфейс называет следующее действие; request собирает приложение без агента. */
  nextStage?: ProductionPass | null;
  /** Опора открытого вопроса: её кандидата можно заменить своим файлом без замечания. */
  replaceFrame?: string | null;
  canPrepare: boolean;
  canContinue: boolean;
  canRevise: boolean;
  /** Этап, который переделает доработка, пока она доступна (canRevise): в его шаге пути она показывается и по нему называется. */
  reviseStage?: Exclude<ProductionPass, 'request'> | null;
  canGenerateFrames: boolean;
  /** Попытка пакета уже оплачена: подготовка продолжается только новой попыткой или возвратом с замечанием. */
  paid: boolean;
  /** Почему действие подготовки недоступно; пусто, когда оно доступно. */
  reasons: {
    prepare: string | null;
    continue: string | null;
    /** Общее препятствие для создания и импорта опор. */
    frames: string | null;
    /** Только создание следующей опоры. Импорт доступен. */
    generateFrame?: string | null;
    manual?: string | null;
    references?: string | null;
    edit?: string | null;
  };
  /** Видео создаётся вне приложения по пакету ручной генерации: речевой план без липсинка (singleFrame) или выбранный способ попытки. */
  manual?: boolean;
  /** Речевой план у провайдера без липсинка: всегда вручную и по одной опоре K01. */
  singleFrame?: boolean;
  /** План из опор: опор от одной (база и необязательные состояния), предел провайдера видео к выбору их числа не относится. */
  staticShot?: boolean;
  /**
   * Способ генерации, выбранный для попытки: вручную вне приложения, по референсам (без опор) или правка готового видео;
   * нет — по опорам провайдером проекта.
   */
  generationMethod?: 'manual' | 'references' | 'edit' | 'sheet';
  /** Лист попытки или текущего предложения описания. Отсутствие модели не мешает сохранить постановку. */
  sheet?: ProductionSheet;
  sheetAvailable?: boolean;
  sheetModel?: string;
  sheetReason?: string;
  /** У плана есть правка готового видео («Исправить деталь»); почему сейчас нельзя — reasons.edit. */
  editAvailable?: boolean;
  /** Условия съёмки по внешнему видео-эталону для новой попытки плана. */
  externalEditAvailable?: boolean;
  externalEditUnavailableReason?: string;
  /** Новую попытку плана можно сделать по референсам. */
  referencesAvailable?: boolean;
  /** Референсы попытки по референсам можно утвердить, убрать или заменить сейчас; иначе причина — reasons.references. */
  canEditReferences?: boolean;
  /** Пакет ручной генерации можно собрать сейчас; причина недоступности — reasons.manual. */
  canBuildManual?: boolean;
  /** Предел длины видеопромпта провайдера в символах: длиннее него промпт не утверждается; нет — предела нет (в том числе у ручной генерации). */
  promptMaxChars?: number;
  /** План собирается из материала другого плана (derived_from или комплект derived_video): подготовка и генерация заблокированы. */
  derivedFrom: string | null;
  /** Backend опор выбран в проекте независимо от текстового агента. */
  imageProvider?: string;
  /** Провайдер видео проекта: по нему интерфейс подписывает команды черновика запроса. */
  videoProvider?: string;
  framePrompts: ProductionFramePrompt[];
  /** Опора, которую создаст следующее задание: опоры генерируются и согласуются по одной. */
  nextFrame: string | null;
  /** Утверждённые опоры пакета: для них импорт своих файлов недоступен до возврата на доработку. */
  approvedFrameIds: string[];
  problems: string[];
  proposal: ProductionProposal | null;
  /** Параметры текстового запуска предложения; у прежних записей выбор входов выполняется заново. */
  retry?: ProductionWorkflowRetry;
  job: AgentJob | null;
  /** Снимок вида из камеры для опор; нет — у плана нет камеры на схеме локации, попытки или опоры создаёт не агент. */
  composition?: ProductionComposition;
  /** Кадры сверх лимита референсов для опор. Поля нет, если все кадры доступны. */
  droppedShotFrames?: ProductionDroppedShotFrames;
  /** Референсы следующей опоры, которые не войдут во вход генератора опор агента; нет — все входят или предела нет. */
  frameReferences?: ProductionFrameReferences | null;
}

/** Кадр другого плана: первый или последний кадр его принятого монтажа и откуда связь. */
export interface ProductionShotFrame {
  shot: string;
  position: 'first' | 'last';
  reason: 'state_from' | 'continuity';
}

/** Лимит референсов из других планов и кадры сверх него. Выборка движения учитывается отдельно. */
export interface ProductionDroppedShotFrames {
  limit: number;
  frames: ProductionShotFrame[];
}

/**
 * Референсы следующей опоры frame сверх предела генератора опор агента: limit — сколько картинок он принимает,
 * mandatory — сколько из них занимают обязательные (утверждённые опоры, прежний вариант, схема композиции),
 * total — разных референсов опоры, dropped — не вошедшие в порядке плана опор.
 */
export interface ProductionFrameReferences {
  frame: string;
  limit: number;
  mandatory: number;
  total: number;
  dropped: { path: string; name: string }[];
}

export interface ProductionImagesInput {
  project: string;
  shot: string;
  packageDir: string;
  frames: ProductionFramePrompt[];
  /** Действующие замечания пользователя к создаваемой опоре. */
  notes?: string[];
  /** Утверждённые опоры пакета: референсы согласованности следующих кадров (абсолютные пути). */
  approvedFrames?: { id: string; role: ProductionFramePrompt['role']; path: string }[];
}

/** Причина блокировки подготовки и повтора для плана, который собирается из материала другого плана. */
export function derivedShotReason(source: string): string {
  return productionTexts.workflow.derived({ source });
}

/** Предложение агента, которое ещё ждёт решения: отметка плана в списке «Производства». */
export interface ProductionProposalSummary {
  stage: ProductionPass;
  status: 'ready' | 'invalid' | 'failed';
  stale: boolean;
  /** Пакет предложения; null — новая подготовка. */
  packageDir: string | null;
}

/** Что сказать о непринятом предложении в списке планов: по этому тексту план попадает в «Ждут вашего действия». */
export function proposalAttention(proposal: ProductionProposalSummary): string {
  if (proposal.stale) return productionTexts.workflow.stale;
  if (proposal.status === 'ready') return productionTexts.workflow.ready;
  if (proposal.status === 'invalid') return productionTexts.workflow.invalid;
  return productionTexts.workflow.failed;
}
