/**
 * Единственная реализация window.api: каждый метод контракта shared/api.ts вызывает
 * сгенерированный binding Wails. Ответы Go не перепроверяются вручную — соответствие типов
 * bindings ↔ shared/types проверяет typecheck, а отсутствие null в коллекциях гарантирует
 * wire.Fill на стороне Go. Каркас api-skeleton перечисляет все методы контракта, а тест адаптера
 * проверяет, что каждый из них подключён здесь к binding.
 */
import type { Api } from '@shared/api';
import type {
  AcceptedFrame,
  AcceptedKit,
  ProjectHistoryStatus,
  ProjectPoint,
  ProjectRestoreResult,
  ProjectScenarioComparison,
  PromptLogRecord,
  PromptLogSummary,
  ShotSpend,
  StaticShotView,
  ProjectSpend,
  ResultMedia,
  CleanupAttempt,
  CutPreview,
  AnimaticView,
  AppState,
  BriefResult,
  CheckId,
  SpendPage,
  SpendPurchase,
  EnvironmentCheck,
  GenerationSettings,
  JobInfo,
  JobStepInfo,
  PackageView,
  PickOptions,
  ProductionQuote,
  ProductionView,
  ProjectSettings,
  ProjectStatus,
  ScenarioImpactShot,
  ScenarioSaveImpact,
  SourceManifest,
  SpeechPlan,
  TimingFile
} from '@shared/types';
import type { ScenarioStatus } from '@shared/scenario-status';
import type { SavedLooksView, ShotLooksView } from '@shared/saved-looks';
import type * as status from '../../bindings/songframe/internal/status/models';
import type * as jobs from '../../bindings/songframe/internal/jobs/models';
import type * as checks from '../../bindings/songframe/internal/checks/models';
import type * as songtiming from '../../bindings/songframe/internal/songtiming/models';
import type * as agentModels from '../../bindings/songframe/internal/agents/models';
import type { AgentCheckResult, AgentDiagnosticCode, AgentEvent, AgentJob, AgentSettings } from '@shared/agents';
import type * as videoReviewModels from '../../bindings/songframe/internal/videoreview/models';
import type { VideoReviewFinding, VideoReviewView } from '@shared/video-review';
import type * as covergen from '../../bindings/songframe/internal/covergen/models';
import type * as referenceimage from '../../bindings/songframe/internal/referenceimage/models';
import type { CoverGenerationSession } from '@shared/cover-generation';
import type { ReferenceImageGenerationInput } from '@shared/reference-image-generation';
import type { AiAccess } from '@shared/ai-access';
import type { UpdateView } from '@shared/updates';
import type * as scenarioworkflow from '../../bindings/songframe/internal/scenarioworkflow/models';
import type * as scenesave from '../../bindings/songframe/internal/scenesave/models';
import type {
  EntityShotsView,
  ReferenceAdviceView,
  ScenarioCheckFixPreview,
  ScenarioCheckView,
  ScenarioDocuments,
  ScenarioProposal,
  ScenarioWorkflowView
} from '@shared/scenario-workflow';
import type * as productionworkflow from '../../bindings/songframe/internal/productionworkflow/models';
import type {
  ProductionEditOptions,
  ProductionExternalEditOptions,
  ProductionShootingAdvice,
  ProductionShootingChoices,
  ProductionFramePrompt,
  ProductionPass,
  ProductionProposal,
  ProductionShotFrame,
  ProductionWorkflowRetry,
  ProductionWorkflowView
} from '@shared/production-workflow';
import type { VocalModelId, VocalPreparationView } from '@shared/vocals';
import type { NotificationTarget } from '@shared/notifications';
import type { MontageWindowEvent } from '@shared/montage-window';
import type { CameraWindowEvent } from '@shared/camera-window';
import type { MontageDraft, MontageView } from '@shared/montage';
import type { DerivedShotView } from '@shared/derived-shot';
import type { EffectsView } from '@shared/effects';
import type { Scheme, SchemePoint, SchemesFile, SchemesView } from '@shared/schemes';
import type { SceneViewpoint, ViewpointPhase } from '@shared/viewpoint';
import type { ViewFrame } from '@shared/viewframe';
import type * as mediaapi from '../../bindings/songframe/internal/mediaapi/models';
import type { MediaCapabilities, MediaKind, ProviderAuth } from '@shared/media-providers';
import { componentTexts } from '@shared/texts/component-manager';
import { platformTexts } from '@shared/texts/platform';
import { apiSkeleton, type ApiMethod } from './api-skeleton';
import { fileUrl } from './file-url';

export type { ApiMethod } from './api-skeleton';

/** Ошибка сохраняет технический код и метод для диагностики, не превращая отказ в успешную пустую выдачу. */
export class ApiError extends Error {
  constructor(
    public readonly code: 'TIMEOUT' | 'CONNECTION_FAILED' | 'SERVICE_FAILED',
    public readonly method: string,
    message: string,
    options?: ErrorOptions
  ) {
    super(message, options);
    this.name = 'ApiError';
  }
}

/** Таймаут ограничивает ожидание оболочки; поздний результат не отменяет показанную ошибку и не меняет UI. */
export async function withDeadline<T>(operation: () => Promise<T>, method: string, milliseconds = 10000): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      Promise.resolve().then(operation),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new ApiError('TIMEOUT', method, platformTexts.timeout)), milliseconds);
      })
    ]);
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Перевод ошибок вызова: RuntimeError — ответ работающего Go-сервиса, его текст показывается
 * пользователю как есть; остальное — сбой связи с оболочкой. Диалоги ждут пользователя без срока.
 */
async function call<T>(method: ApiMethod | 'frontendReady', work: () => Promise<T>, deadline = true): Promise<T> {
  try {
    return await (deadline ? withDeadline(work, method) : work());
  } catch (error) {
    if (error instanceof ApiError) throw error;
    if (error instanceof Error && error.name === 'RuntimeError') throw new ApiError('SERVICE_FAILED', method, error.message, { cause: error });
    throw new ApiError('CONNECTION_FAILED', method, platformTexts.connectionFailed, { cause: error });
  }
}

/** Источник событий Go; в тестах подменяется без настоящего runtime. */
export type EventSource = () => Promise<{ on: (name: string, listener: (event: { data: unknown }) => void) => () => void }>;

/**
 * Подписка на событие Go через отложенный import runtime: отписка доступна сразу,
 * поздние события после неё отбрасываются, сбой загрузки runtime уходит в console.error.
 */
export function subscribe<T>(events: EventSource, name: string, listener: (value: T) => void): () => void {
  let disposed = false;
  let unsubscribe: (() => void) | undefined;
  void events()
    .then((source) => {
      if (disposed) return;
      unsubscribe = source.on(name, (event) => {
        if (!disposed) listener(event.data as T);
      });
    })
    .catch((error: unknown) => {
      if (!disposed) console.error(error);
    });
  return () => {
    disposed = true;
    unsubscribe?.();
  };
}

/** Модули bindings загружаются при первом вызове: Storybook и unit-тесты не запускают Wails runtime. */
export interface Bindings {
  app: () => Promise<typeof import('../../bindings/songframe/internal/app/appservice')>;
  shell: () => Promise<typeof import('../../bindings/songframe/internal/app/shellservice')>;
  native: () => Promise<typeof import('../../bindings/songframe/internal/app/nativeservice')>;
  components: () => Promise<typeof import('../../bindings/songframe/internal/app/componentsservice')>;
  jobs: () => Promise<typeof import('../../bindings/songframe/internal/app/jobsservice')>;
  projects: () => Promise<typeof import('../../bindings/songframe/internal/app/projectservice')>;
  timing: () => Promise<typeof import('../../bindings/songframe/internal/app/timingservice')>;
  sheets: () => Promise<typeof import('../../bindings/songframe/internal/app/sheetsservice')>;
  sources: () => Promise<typeof import('../../bindings/songframe/internal/app/sourcesservice')>;
  savedLooks: () => Promise<typeof import('../../bindings/songframe/internal/app/savedlooksservice')>;
  cast: () => Promise<typeof import('../../bindings/songframe/internal/app/castservice')>;
  schemes: () => Promise<typeof import('../../bindings/songframe/internal/app/schemesservice')>;
  scenario: () => Promise<typeof import('../../bindings/songframe/internal/app/scenarioservice')>;
  tools: () => Promise<typeof import('../../bindings/songframe/internal/app/toolsservice')>;
  checks: () => Promise<typeof import('../../bindings/songframe/internal/app/checksservice')>;
  agents: () => Promise<typeof import('../../bindings/songframe/internal/app/agentsservice')>;
  ai: () => Promise<typeof import('../../bindings/songframe/internal/app/aiservice')>;
  scenarioWorkflow: () => Promise<typeof import('../../bindings/songframe/internal/app/scenarioworkflowservice')>;
  productionWorkflow: () => Promise<typeof import('../../bindings/songframe/internal/app/productionworkflowservice')>;
  videoReview: () => Promise<typeof import('../../bindings/songframe/internal/app/videoreviewservice')>;
  referenceImages: () => Promise<typeof import('../../bindings/songframe/internal/app/referenceimagesservice')>;
  environment: () => Promise<typeof import('../../bindings/songframe/internal/app/environmentservice')>;
  media: () => Promise<typeof import('../../bindings/songframe/internal/app/mediaservice')>;
  production: () => Promise<typeof import('../../bindings/songframe/internal/app/productionservice')>;
  spend: () => Promise<typeof import('../../bindings/songframe/internal/app/spendservice')>;
  animatic: () => Promise<typeof import('../../bindings/songframe/internal/app/animaticservice')>;
  promptLog: () => Promise<typeof import('../../bindings/songframe/internal/app/promptlogservice')>;
  projectHistory: () => Promise<typeof import('../../bindings/songframe/internal/app/projecthistoryservice')>;
  montage: () => Promise<typeof import('../../bindings/songframe/internal/app/montageservice')>;
  montageWindow: () => Promise<typeof import('../../bindings/songframe/internal/app/montagewindowservice')>;
  cameraWindow: () => Promise<typeof import('../../bindings/songframe/internal/app/camerawindowservice')>;
  derivedShots: () => Promise<typeof import('../../bindings/songframe/internal/app/derivedshotservice')>;
  effects: () => Promise<typeof import('../../bindings/songframe/internal/app/effectsservice')>;
  updates: () => Promise<typeof import('../../bindings/songframe/internal/app/updatesservice')>;
  events: EventSource;
}

export const nativeBindings: Bindings = {
  app: () => import('../../bindings/songframe/internal/app/appservice'),
  shell: () => import('../../bindings/songframe/internal/app/shellservice'),
  native: () => import('../../bindings/songframe/internal/app/nativeservice'),
  components: () => import('../../bindings/songframe/internal/app/componentsservice'),
  jobs: () => import('../../bindings/songframe/internal/app/jobsservice'),
  projects: () => import('../../bindings/songframe/internal/app/projectservice'),
  timing: () => import('../../bindings/songframe/internal/app/timingservice'),
  sheets: () => import('../../bindings/songframe/internal/app/sheetsservice'),
  sources: () => import('../../bindings/songframe/internal/app/sourcesservice'),
  savedLooks: () => import('../../bindings/songframe/internal/app/savedlooksservice'),
  cast: () => import('../../bindings/songframe/internal/app/castservice'),
  schemes: () => import('../../bindings/songframe/internal/app/schemesservice'),
  scenario: () => import('../../bindings/songframe/internal/app/scenarioservice'),
  tools: () => import('../../bindings/songframe/internal/app/toolsservice'),
  checks: () => import('../../bindings/songframe/internal/app/checksservice'),
  agents: () => import('../../bindings/songframe/internal/app/agentsservice'),
  ai: () => import('../../bindings/songframe/internal/app/aiservice'),
  scenarioWorkflow: () => import('../../bindings/songframe/internal/app/scenarioworkflowservice'),
  productionWorkflow: () => import('../../bindings/songframe/internal/app/productionworkflowservice'),
  videoReview: () => import('../../bindings/songframe/internal/app/videoreviewservice'),
  referenceImages: () => import('../../bindings/songframe/internal/app/referenceimagesservice'),
  environment: () => import('../../bindings/songframe/internal/app/environmentservice'),
  media: () => import('../../bindings/songframe/internal/app/mediaservice'),
  production: () => import('../../bindings/songframe/internal/app/productionservice'),
  spend: () => import('../../bindings/songframe/internal/app/spendservice'),
  animatic: () => import('../../bindings/songframe/internal/app/animaticservice'),
  promptLog: () => import('../../bindings/songframe/internal/app/promptlogservice'),
  projectHistory: () => import('../../bindings/songframe/internal/app/projecthistoryservice'),
  montage: () => import('../../bindings/songframe/internal/app/montageservice'),
  montageWindow: () => import('../../bindings/songframe/internal/app/montagewindowservice'),
  cameraWindow: () => import('../../bindings/songframe/internal/app/camerawindowservice'),
  derivedShots: () => import('../../bindings/songframe/internal/app/derivedshotservice'),
  effects: () => import('../../bindings/songframe/internal/app/effectsservice'),
  updates: () => import('../../bindings/songframe/internal/app/updatesservice'),
  events: async () => {
    const { Events } = await import('@wailsio/runtime');
    return { on: Events.On };
  }
};

/**
 * Go-перечисления (jobs.Kind, Status, StepStatus) генерируются как TS enum с теми же строками,
 * а контракт объявляет строковые объединения; значения совпадают, сужается только тип.
 * Необязательные error, storageError и modelDownload Go опускает (omitempty, указатели); генератор пишет их
 * как `?: T | null`, а контракт — как `?: T`, поэтому поля копируются только при наличии.
 */
function toJob({ modelDownload, error, storageError, ...info }: jobs.Info): JobInfo {
  const job: JobInfo = {
    ...info,
    kind: info.kind as JobInfo['kind'],
    status: info.status as JobInfo['status'],
    steps: info.steps.map((step) => ({ ...step, status: step.status as JobStepInfo['status'] }))
  };
  if (error != null) job.error = error;
  if (storageError != null) job.storageError = storageError;
  if (modelDownload) job.modelDownload = { ...modelDownload, model: modelDownload.model as NonNullable<JobInfo['modelDownload']>['model'] };
  return job;
}

/**
 * Вид сценарного прохода: проход, статус предложения и задания агента Go хранит строками,
 * документы предложения — JSON { cast, treatment, scenes } в формате файлов проекта. Необязательное message
 * Go опускает (omitempty), поэтому оно копируется только при наличии.
 */
function toWorkflowView({ proposal, job, ...view }: scenarioworkflow.View): ScenarioWorkflowView {
  let next: ScenarioProposal | null = null;
  if (proposal) {
    const { message, ...rest } = proposal;
    next = {
      ...rest,
      pass: proposal.pass as ScenarioProposal['pass'],
      status: proposal.status as ScenarioProposal['status'],
      before: proposal.before as ScenarioDocuments,
      after: proposal.after as ScenarioDocuments
    };
    if (message) next.message = message;
  }
  return {
    ...view,
    changedInputs: view.changedInputs as ScenarioWorkflowView['changedInputs'],
    proposal: next,
    job: job ? (job as unknown as AgentJob) : null
  };
}

/**
 * Вид проверки сценария: статус, группа и важность проблем Go хранит строками, отчёт проверен
 * разбором ответа агента; адаптер только сужает типы.
 */
function toAdviceView({ job, report, ...view }: scenarioworkflow.AdviceView): ReferenceAdviceView {
  return {
    ...view,
    status: view.status as ReferenceAdviceView['status'],
    report: report ? (report as ReferenceAdviceView['report']) : null,
    job: job ? toAgentJob(job) : null
  };
}

function toCheckView({ job, report, ...view }: scenarioworkflow.CheckView): ScenarioCheckView {
  return {
    ...view,
    status: view.status as ScenarioCheckView['status'],
    report: report ? (report as ScenarioCheckView['report']) : null,
    job: job ? toAgentJob(job) : null
  };
}

/**
 * Вид прохода агента производства: план опор, ID опор и предложение — документы пакета и
 * локальной записи, которые Go передаёт сырыми JSON-значениями; провайдеры — значения настроек
 * проекта как есть (поле отсутствует без значения). Адаптер только сужает типы.
 */
function toProductionWorkflowView({
  imageProvider,
  videoProvider,
  nextStage,
  reviseStage,
  generationMethod,
  sheet,
  framePrompts,
  nextFrame,
  approvedFrameIds,
  proposal,
  retry,
  job,
  composition,
  droppedShotFrames,
  ...view
}: productionworkflow.View): ProductionWorkflowView {
  return {
    ...view,
    // Наборы действий и способов проверены Go при чтении параметров сохранённого повтора.
    ...(retry ? { retry: retry as ProductionWorkflowRetry } : {}),
    ...(sheet ? { sheet } : {}),
    // Позиция и причина кадра — закрытые наборы shotFrames в Go, там они строки.
    ...(droppedShotFrames
      ? {
          droppedShotFrames: {
            ...droppedShotFrames,
            frames: droppedShotFrames.frames.map((frame) => ({
              ...frame,
              position: frame.position as ProductionShotFrame['position'],
              reason: frame.reason as ProductionShotFrame['reason']
            }))
          }
        }
      : {}),
    // Точка съёмки и схема приходят JSON как записаны в проекте: их форму проверяет сохранение сценария и схем.
    ...(composition
      ? {
          composition: {
            ...composition,
            phases: composition.phases as ViewpointPhase[],
            viewpoint: composition.viewpoint as SceneViewpoint,
            scheme: composition.scheme as Scheme,
            // Go Point — массив ровно из двух чисел (длина, ширина).
            sizes: composition.sizes as Record<string, SchemePoint>,
            frames: composition.frames.map((frame) => ({ ...frame, phase: frame.phase as ViewpointPhase }))
          }
        }
      : {}),
    ...(nextStage ? { nextStage: nextStage as ProductionPass } : {}),
    ...(reviseStage ? { reviseStage: reviseStage as NonNullable<ProductionWorkflowView['reviseStage']> } : {}),
    ...(generationMethod === 'manual' || generationMethod === 'references' || generationMethod === 'sheet' || generationMethod === 'edit'
      ? { generationMethod }
      : {}),
    ...(imageProvider === undefined ? {} : { imageProvider: imageProvider as string }),
    ...(videoProvider === undefined ? {} : { videoProvider: videoProvider as string }),
    framePrompts: framePrompts as ProductionFramePrompt[],
    nextFrame: nextFrame as string | null,
    approvedFrameIds: approvedFrameIds as string[],
    proposal: proposal as ProductionProposal | null,
    job: job === null ? null : toAgentJob(job)
  };
}

/** ID моделей вокала — закрытый набор VOCAL_MODELS; Go хранит их строкой. */
const toVocals = (view: songtiming.VocalPreparationView): VocalPreparationView => ({
  ...view,
  models: view.models.map((model) => ({ ...model, id: model.id as VocalModelId })),
  results: view.results.map((result) => ({ ...result, modelId: result.modelId as VocalModelId }))
});

/** Состояние проекта — закрытый набор строк computeStatus; Go хранит его строкой. */
const toStatus = (value: status.ProjectStatus): ProjectStatus => ({ ...value, state: value.state as ProjectStatus['state'] });

/**
 * Пути ключей generation со значением undefined. Такой ключ означает удаление поля
 * при записи (сброс модели или разрешения); JSON-мост Wails его теряет, поэтому Go получает пути списком.
 */
export function undefinedPaths(value: unknown, prefix: string[] = []): string[][] {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return [];
  return Object.entries(value).flatMap(([key, item]) => (item === undefined ? [[...prefix, key]] : undefinedPaths(item, [...prefix, key])));
}

/** generation — блок plan/project.json как есть (json.RawMessage), null — блока нет или он не объект. */
const toSettings = (value: { agentInstructions: string; name: string; animaticVideo: string; generation: unknown }): ProjectSettings => ({
  ...value,
  generation: value.generation as GenerationSettings | null
});

/**
 * Агент, состояние задания, права и код диагностики — закрытые наборы строк реестра и контракта;
 * Go хранит их строкой, поэтому сужается только тип. Необязательный diagnostic Go опускает.
 */
const toAgentSettings = (value: agentModels.Settings): AgentSettings => ({ ...value, provider: value.provider as AgentSettings['provider'] });
const toAgentSettingsOrNull = (value: agentModels.Settings | null): AgentSettings | null => (value === null ? null : toAgentSettings(value));
const toAgentCheck = (value: agentModels.CheckResult): AgentCheckResult => ({
  ...value,
  availability: value.availability as AgentCheckResult['availability'],
  authorization: value.authorization as AgentCheckResult['authorization']
});
/** Номер вызова environment.check: события прогресса относятся к своему вызову. */
let environmentRequest = 0;

/** Строка «Среды» Go: необязательные поля опускаются, статус — значение контракта. */
function toEnvironmentCheck(check: mediaapi.EnvironmentCheck): EnvironmentCheck {
  const { elapsedMs, status, bundled, external, loginProvider, ...rest } = check;
  return {
    ...rest,
    ...(elapsedMs === undefined || elapsedMs === null ? {} : { elapsedMs }),
    ...(status ? { status: status as NonNullable<EnvironmentCheck['status']> } : {}),
    ...(bundled === undefined || bundled === null ? {} : { bundled }),
    ...(external === undefined || external === null ? {} : { external }),
    ...(loginProvider ? { loginProvider } : {})
  };
}

/** Состояние входа: Go отдаёт строку состояния из закрытого набора контракта. */
function toProviderAuth(auth: agentModels.ProviderAuth): ProviderAuth {
  return { ...auth, status: auth.status as ProviderAuth['status'] };
}

/**
 * Объявления моделей: arguments, slots и limits Go передаёт JSON как есть (json.RawMessage), поэтому
 * сужается только их тип. Остальные поля модели, включая выбираемые параметры (choices) и новые поля
 * Go, передаются как есть; образы модели (appearance) интерфейсу не нужны и отбрасываются явно.
 */
function toMediaCapabilities(caps: mediaapi.Capabilities): MediaCapabilities {
  return {
    ...caps,
    kind: caps.kind as MediaKind,
    models: caps.models.map(({ appearance: _appearance, ...model }) => ({
      ...model,
      arguments: model.arguments as MediaCapabilities['models'][number]['arguments'],
      slots: model.slots as MediaCapabilities['models'][number]['slots'],
      limits: model.limits as Record<string, unknown>
    }))
  };
}

function toAgentJob({ diagnostic, ...job }: agentModels.Job): AgentJob {
  return {
    ...job,
    schemaVersion: job.schemaVersion as AgentJob['schemaVersion'],
    provider: job.provider as AgentJob['provider'],
    permissions: job.permissions as AgentJob['permissions'],
    status: job.status as AgentJob['status'],
    ...(diagnostic ? { diagnostic: diagnostic as AgentDiagnosticCode } : {})
  };
}

/**
 * Статус, провайдер и вердикт цены — закрытые наборы строк CoverGenerationSession; параметры запроса
 * Go отдаёт объектом request.json как есть (json.RawMessage), поэтому сужается только тип.
 */
const toCoverSession = ({ parameters, ...session }: covergen.Session): CoverGenerationSession => ({
  ...session,
  ...(session.view ? { view: session.view as CoverGenerationSession['view'] } : { view: undefined }),
  status: session.status as CoverGenerationSession['status'],
  provider: session.provider as CoverGenerationSession['provider'],
  quote: session.quote ? { ...session.quote, verdict: session.quote.verdict as NonNullable<CoverGenerationSession['quote']>['verdict'] } : null,
  ...(parameters ? { parameters: parameters as Record<string, unknown> } : {})
});
/** Необязательный SHA опоры передаётся только при наличии: отсутствие поля и null в Go равнозначны. */
const toGenerationInput = (input: ReferenceImageGenerationInput): referenceimage.GenerationInput => ({
  ...(input.view ? { view: input.view } : {}),
  images: input.images.map((image) => ({ path: image.path, label: image.label, ...(image.sha256 === undefined ? {} : { sha256: image.sha256 }) }))
});

// Оценка сохранения сценария и кастинга: состояние плана Go хранит строкой — сужается только тип.
const impactOf = (impact: scenesave.VersionedImpact): ScenarioSaveImpact => ({
  ...impact,
  shots: impact.shots.map((shot) => ({ ...shot, state: shot.state as ScenarioImpactShot['state'] }))
});
/**
 * Состояние проверки, вердикт и версия отчёта — закрытые наборы строк контракта VideoReviewView;
 * Go хранит их строкой и числом, поэтому сужается только тип. Задание агента — общий toAgentJob.
 */
const toVideoReview = (view: videoReviewModels.View): VideoReviewView => ({
  ...view,
  status: view.status as VideoReviewView['status'],
  job: view.job === null ? null : toAgentJob(view.job),
  report:
    view.report === null
      ? null
      : {
          ...view.report,
          schemaVersion: view.report.schemaVersion as 1,
          findings: view.report.findings.map((finding) => ({ ...finding, verdict: finding.verdict as VideoReviewFinding['verdict'] }))
        }
});

const pickOptions = (options?: PickOptions) => ({ title: options?.title ?? '', filters: options?.filters ?? [], multiple: options?.multiple ?? false });

/** Заголовок связывает системный диалог с карточкой: одинаковые кнопки не должны путать FFmpeg и ORT. */
function componentFolderTitle(component?: string): string {
  if (component === 'ffmpeg') return componentTexts.selectFFmpegFolder;
  if (component === 'ort-cpu') return componentTexts.selectORTFolder;
  if (component === 'ctc-ru' || component === 'ctc-vocab') return componentTexts.selectCTCFolder;
  return componentTexts.selectManagedFolder;
}

/**
 * Собирает window.api поверх bindings. Базовый адрес файлов загружается вместе с первым
 * app.state: страницы обращаются к fileUrl только после старта, поэтому он синхронен.
 */
export function createApi(b: Bindings): Api {
  const api = apiSkeleton();
  let fileBase: { url: string; windows: boolean } | null = null;
  let fileBaseLoad: Promise<void> | null = null;
  /**
   * Базовый адрес файлов читается один раз; одновременные вызовы ждут общий запрос, а ошибка
   * не запоминается — следующий вызов повторит чтение.
   */
  const loadFileBase = (): Promise<void> => {
    if (fileBase !== null) return Promise.resolve();
    fileBaseLoad ??= (async () => {
      fileBase = await (await b.shell()).FileBase();
    })().finally(() => {
      fileBaseLoad = null;
    });
    return fileBaseLoad;
  };
  /**
   * Сообщения окна плеера уходят в Go строго по очереди: вызовы binding Wails выполняются
   * параллельно, а окно должно получать их в порядке отправки (state после state, frame после frame).
   */
  let montageQueue: Promise<void> = Promise.resolve();

  api.app.state = () =>
    call('app.state', async () => {
      await loadFileBase();
      const state = await (await b.app()).State();
      // Платформа — закрытый набор значений Go (runtime.GOOS, Windows → win32); тип строки не сужается генератором.
      return { ...state, platform: state.platform as AppState['platform'] } satisfies AppState;
    });

  api.dialog.pickFolder = (options) => call('dialog.pickFolder', async () => (await b.native()).PickFolder(pickOptions(options)), false);
  api.dialog.pickFiles = (options) => call('dialog.pickFiles', async () => (await b.native()).PickFiles(pickOptions(options)), false);

  api.shell.openPath = (path) => call('shell.openPath', async () => (await b.shell()).OpenPath(path));
  api.shell.openExternal = (url) => call('shell.openExternal', async () => (await b.shell()).OpenExternal(url));
  api.shell.readText = (path) => call('shell.readText', async () => (await b.shell()).ReadText(path));
  api.shell.clipboardText = () => call('shell.clipboardText', async () => (await b.shell()).ClipboardText());
  api.shell.setFullscreen = (fullscreen) => call('shell.setFullscreen', async () => (await b.shell()).SetFullscreen(fullscreen));
  api.shell.fileUrl = (path) => {
    if (fileBase === null) throw new ApiError('CONNECTION_FAILED', 'shell.fileUrl', platformTexts.connectionFailed);
    return fileUrl(fileBase.url, path, fileBase.windows);
  };
  // Один слушатель живёт до конца сеанса окна: запрос, уже посланный Go,
  // требует ответа даже при смене редактора. Включение и снятие идут по порядку.
  const beforeClose = new Set<() => Promise<boolean>>();
  let listening = false;
  let guard = Promise.resolve();
  const updateGuard = () => {
    guard = guard
      .then(async () => {
        const native = await b.native();
        if (!listening && beforeClose.size) {
          const events = await b.events();
          events.on('native:before-close', () => {
            void Promise.all(Array.from(beforeClose, (save) => save()))
              .then(
                (results) => results.every(Boolean),
                () => false
              )
              .then((saved) => native.FinishClose(saved))
              .catch(console.error);
          });
          listening = true;
        }
        await native.GuardClose(beforeClose.size > 0);
      })
      .catch(console.error);
  };
  api.shell.onBeforeClose = (save) => {
    beforeClose.add(save);
    updateGuard();
    return () => {
      beforeClose.delete(save);
      updateGuard();
    };
  };
  api.shell.onFilesDropped = (listener) =>
    subscribe<{ targetID: string; paths: string[] }>(b.events, 'native:files-dropped', (drop) => listener({ targetId: drop.targetID, paths: drop.paths }));

  api.montageWindow.open = (session) => call('montageWindow.open', async () => (await b.montageWindow()).Open(session));
  api.montageWindow.close = (session) => call('montageWindow.close', async () => (await b.montageWindow()).Close(session));
  // send контракта синхронный: ошибка доставки не возвращается вызывающему, а уходит в журнал.
  api.montageWindow.send = (message) => {
    montageQueue = montageQueue
      .then(() => call('montageWindow.send', async () => (await b.montageWindow()).Send(message)))
      .catch((error: unknown) => console.error(error));
  };
  /**
   * Окно плеера не проходит app.state (оно вне AppProvider), а его плеер строит адреса кадров
   * синхронным shell.fileUrl. Поэтому сообщения доставляются после загрузки базового адреса
   * файлов — в порядке прихода, и ни одно не приходит после отписки.
   */
  api.montageWindow.onMessage = (listener) => {
    let active = true;
    const base = loadFileBase().catch((error: unknown) => console.error(error));
    const stop = subscribe<MontageWindowEvent>(b.events, 'montage-window:message', (event) => {
      void base.then(() => {
        if (active) listener(event);
      });
    });
    return () => {
      active = false;
      stop();
    };
  };
  api.montageWindow.onClosed = (listener) => subscribe<string>(b.events, 'montage-window:closed', listener);

  // Окно вида из камеры адресов файлов не строит: сообщения доставляются сразу, в порядке прихода.
  let cameraQueue: Promise<void> = Promise.resolve();
  api.cameraWindow.open = (session) => call('cameraWindow.open', async () => (await b.cameraWindow()).Open(session));
  api.cameraWindow.close = (session) => call('cameraWindow.close', async () => (await b.cameraWindow()).Close(session));
  api.cameraWindow.send = (message) => {
    cameraQueue = cameraQueue
      .then(() => call('cameraWindow.send', async () => (await b.cameraWindow()).Send(message)))
      .catch((error: unknown) => console.error(error));
  };
  api.cameraWindow.onMessage = (listener) => subscribe<CameraWindowEvent>(b.events, 'camera-window:message', listener);
  api.cameraWindow.onClosed = (listener) => subscribe<string>(b.events, 'camera-window:closed', listener);

  api.diagnostics.reportRendererError = (report) => {
    void call('diagnostics.reportRendererError', async () => (await b.native()).ReportRendererError(report)).catch((error: unknown) => console.error(error));
  };
  api.diagnostics.crashNotice = () => call('diagnostics.crashNotice', async () => (await b.native()).CrashNotice());
  api.diagnostics.previousSession = () => call('diagnostics.previousSession', async () => (await b.native()).PreviousSession());
  api.diagnostics.saveReport = () => call('diagnostics.saveReport', async () => (await b.native()).SaveReport(), false);

  api.projects.open = (path) => call('projects.open', async () => toStatus(await (await b.projects()).Open(path)));
  api.projects.status = (path) => call('projects.status', async () => toStatus(await (await b.projects()).Status(path)));
  api.projects.close = () => call('projects.close', async () => (await b.projects()).Close());
  api.projects.forget = (path) => call('projects.forget', async () => (await b.projects()).Forget(path));
  // Создание копирует шаблон и запускает git init: длительность зависит от диска, срок ожидания не ставится.
  api.projects.create = (input) => call('projects.create', async () => toStatus(await (await b.projects()).Create(input)), false);
  api.projects.validateNew = (input) => call('projects.validateNew', async () => (await b.projects()).ValidateNew(input));
  api.projects.rename = (path, name) => call('projects.rename', async () => toStatus(await (await b.projects()).Rename(path, name)));
  api.projects.settings = (project) => call('projects.settings', async () => toSettings(await (await b.projects()).Settings(project)));
  // Очередь страховки ждёт фактического завершения: тайм-аут не отменяет запись на диске.
  api.projects.readDraft = (project, kind) => call('projects.readDraft', async () => (await b.projects()).ReadDraft(project, kind), false);
  api.projects.writeDraft = (project, kind, content) => call('projects.writeDraft', async () => (await b.projects()).WriteDraft(project, kind, content), false);
  api.projects.removeDraft = (project, kind) => call('projects.removeDraft', async () => (await b.projects()).RemoveDraft(project, kind), false);
  api.projects.saveSettings = (project, settings) =>
    call('projects.saveSettings', async () =>
      toSettings(await (await b.projects()).SaveSettings(project, { ...settings, unset: undefinedPaths(settings.generation) }))
    );

  api.sheets = {
    open: (...args) => call('sheets.open', async () => (await b.sheets()).Open(...args), false),
    import: (...args) => call('sheets.import', async () => (await b.sheets()).Import(...args), false),
    save: (...args) => call('sheets.save', async () => (await b.sheets()).Save(...args), false),
    export: (...args) => call('sheets.export', async () => (await b.sheets()).Export(...args), false)
  };
  api.sources.view = (project) =>
    call('sources.view', async () => {
      const view = await (await b.sources()).View(project);
      // manifest — source/manifest.json как есть (json.RawMessage) или null для непригодной описи.
      return { ...view, manifest: view.manifest as SourceManifest | null };
    });
  api.sources.validate = (project, input) => call('sources.validate', async () => (await b.sources()).Validate(project, input));
  // Сохранение копирует трек и изображения: ожидание не ограничено, чтобы не показать ложную ошибку.
  api.sources.save = (project, input) => call('sources.save', async () => (await (await b.sources()).Save(project, input)) as SourceManifest, false);

  // Список библиотеки и действия образов идут к сервису провайдера: срок ожидания задаёт Go (до 90 с на
  // загрузку снимков), поэтому общий предел вызова здесь не ставится.
  api.savedLooks.view = (project, refresh) =>
    call('savedLooks.view', async () => (await (await b.savedLooks()).View(project, refresh ?? false)) as SavedLooksView, false);
  api.savedLooks.create = (project, reference, input) =>
    call('savedLooks.create', async () => (await (await b.savedLooks()).Create(project, reference, input)) as SavedLooksView, false);
  api.savedLooks.bind = (project, reference, look, other) =>
    call('savedLooks.bind', async () => (await (await b.savedLooks()).Bind(project, reference, look, other)) as SavedLooksView, false);
  api.savedLooks.unbind = (project, reference) =>
    call('savedLooks.unbind', async () => (await (await b.savedLooks()).Unbind(project, reference)) as SavedLooksView, false);
  api.savedLooks.remove = (project, look) =>
    call('savedLooks.remove', async () => (await (await b.savedLooks()).Remove(project, look)) as SavedLooksView, false);
  api.savedLooks.shot = (project, shot, method, shootingModel) =>
    call('savedLooks.shot', async () => (await (await b.savedLooks()).Shot(project, shot, method ?? '', shootingModel ?? '')) as ShotLooksView, false);

  api.timing.view = (project) =>
    call('timing.view', async () => {
      const view = await (await b.timing()).View(project);
      // timing — plan/audio/timing.json как есть (json.RawMessage); как viewTiming, Go отдаёт null при непригодной структуре.
      return { ...view, timing: view.timing as TimingFile | null };
    });
  // Документ разметки передаётся как JSON без изменения неизвестных полей (json.RawMessage в Go).
  api.timing.save = (project, timing) => call('timing.save', async () => (await (await b.timing()).Save(project, timing)) as TimingFile);
  api.timing.vocalsView = (project) => call('timing.vocalsView', async () => toVocals(await (await b.timing()).VocalsView(project)));
  api.timing.downloadVocalModel = (model) => call('timing.downloadVocalModel', async () => toJob(await (await b.timing()).DownloadVocalModel(model)));
  api.timing.separateVocals = (project, model) => call('timing.separateVocals', async () => toJob(await (await b.timing()).SeparateVocals(project, model)));
  // Выбор и удаление пересчитывают SHA большого WAV и трека; корзина ОС может ждать дольше обычного вызова.
  api.timing.selectVocal = (project, id) => call('timing.selectVocal', async () => toVocals(await (await b.timing()).SelectVocal(project, id)), false);
  api.timing.deleteVocal = (project, id) => call('timing.deleteVocal', async () => toVocals(await (await b.timing()).DeleteVocal(project, id)), false);
  api.timing.songModelSetup = () => call('timing.songModelSetup', async () => (await b.timing()).SongModelSetup());
  api.timing.downloadSongModels = () => call('timing.downloadSongModels', async () => toJob(await (await b.timing()).DownloadSongModels()));
  api.timing.start = (project, options) => call('timing.start', async () => toJob(await (await b.timing()).Start(project, options)), false);
  api.timing.cancel = (id) => call('timing.cancel', async () => toJob(await (await b.timing()).Cancel(id)));

  // Документы сценария Go принимает и отдаёт как json.RawMessage (any в bindings): порядок ключей
  // и лишние поля сохраняются, а тип документа задаёт контракт. Закрытые строковые наборы
  // (готовность реестра, состояние плана, фаза) Go хранит строкой — сужается только тип.
  api.cast.view = (project) => call('cast.view', async () => (await b.cast()).View(project));
  api.cast.init = (project) => call('cast.init', async () => (await b.cast()).Init(project));
  api.cast.save = (project, cast, productionVersion) => call('cast.save', async () => (await b.cast()).Save(project, cast, productionVersion));
  api.cast.saveKeeping = (project, cast, keep, productionVersion) =>
    call('cast.saveKeeping', async () => (await b.cast()).SaveKeeping(project, cast, keep, productionVersion));
  api.cast.saveImpact = (project, cast) => call('cast.saveImpact', async () => impactOf(await (await b.cast()).SaveImpact(project, cast)));
  // Точки Go приходят как number[]: формат гарантирует две координаты, сужение типа без проверки.
  api.schemes.view = (project) => call('schemes.view', async () => (await (await b.schemes()).View(project)) as unknown as SchemesView);
  api.schemes.save = (project, document) => call('schemes.save', async () => (await (await b.schemes()).Save(project, document)) as unknown as SchemesFile);
  api.schemes.frame = (project, viewpoint) =>
    call('schemes.frame', async () => (await (await b.schemes()).Frame(project, viewpoint as never)) as unknown as ViewFrame);

  api.scenario.status = (project) => call('scenario.status', async () => (await (await b.scenario()).Status(project)) as ScenarioStatus);
  api.scenario.view = (project) => call('scenario.view', async () => (await b.scenario()).View(project));
  api.scenario.saveScenes = (project, scenes, mode, productionVersion) =>
    call('scenario.saveScenes', async () => (await b.scenario()).SaveScenes(project, scenes, mode, productionVersion));
  api.scenario.saveScenesKeeping = (project, scenes, keep, productionVersion) =>
    call('scenario.saveScenesKeeping', async () => (await b.scenario()).SaveScenesKeeping(project, scenes, keep, productionVersion));
  api.scenario.saveWithPrevious = (project, scenes, folders, mode, keep, version) =>
    call('scenario.saveWithPrevious', async () => (await b.scenario()).SaveWithPrevious(project, scenes, folders, mode, keep, version));
  api.scenario.saveImpact = (project, scenes, folders) =>
    call('scenario.saveImpact', async () => {
      const service = await b.scenario();
      return impactOf(folders ? await service.PreviousImpact(project, scenes, folders) : await service.SaveImpact(project, scenes));
    });
  api.scenario.validateScenes = (project, scenes) => call('scenario.validateScenes', async () => (await b.scenario()).ValidateScenes(project, scenes));
  api.scenario.brief = (project, scenes, shot, phase) =>
    call('scenario.brief', async () => {
      const brief = await (await b.scenario()).Brief(project, scenes, shot, phase);
      return { ...brief, phase: brief.phase as BriefResult['phase'] };
    });

  // Инструменты Go выполняет в процессе приложения; ToolResult несёт код выхода, stdout и stderr
  // инструмента. Неизвестное имя — ошибка Go-сервиса своим текстом.
  api.tools.run = (project, name, args) => call('tools.run', async () => (await b.tools()).Run(project, name, args), false);

  // Проверки — задания общего менеджера. CheckId Go генерирует TS enum с теми же строками, поэтому
  // сужается только тип. Пробы стыков — задание build_review; список и удаление читают plan/batches.
  api.checks.list = () => call('checks.list', async () => (await (await b.checks()).List()).map((info) => ({ ...info, id: info.id as CheckId })));
  api.checks.run = (project, id, options) => call('checks.run', async () => toJob(await (await b.checks()).Run(project, id as checks.ID, options ?? {})));
  api.checks.runAll = (project, options) => call('checks.runAll', async () => toJob(await (await b.checks()).RunAll(project, options ?? {})));
  api.checks.updateViews = (project) => call('checks.updateViews', async () => toJob(await (await b.checks()).UpdateViews(project)));
  api.checks.buildReview = (project, options) => call('checks.buildReview', async () => toJob(await (await b.checks()).BuildReview(project, options)));
  api.checks.listReviews = (project) => call('checks.listReviews', async () => (await b.checks()).ListReviews(project));
  api.checks.removeReview = (project, path) => call('checks.removeReview', async () => (await b.checks()).RemoveReview(project, path));

  // Аниматик: сборка — задание update_scene_views + build_animatic; статус и вид медиа плана Go
  // отдаёт строками контракта, адаптер только сужает тип.
  // Журнал отправок: только чтение plan/prompt-log; Go отдаёт [] вместо null.
  api.promptLog.list = (project, query) => call('promptLog.list', async () => (await (await b.promptLog()).List(project, query)) as PromptLogSummary[]);
  api.promptLog.get = (project, id) => call('promptLog.get', async () => ((await (await b.promptLog()).Get(project, id)) ?? null) as PromptLogRecord | null);
  // История проекта в Git: сохранение и возврат могут идти долго (медиа через Git LFS), поэтому без срока.
  api.projectHistory.status = (project) =>
    call('projectHistory.status', async () => (await (await b.projectHistory()).Status(project)) as ProjectHistoryStatus);
  api.projectHistory.save = (project, message) =>
    call('projectHistory.save', async () => (await (await b.projectHistory()).Save(project, message)) as ProjectHistoryStatus, false);
  api.projectHistory.checkpoint = (project, operation) =>
    call('projectHistory.checkpoint', async () => (await b.projectHistory()).Checkpoint(project, operation), false);
  api.projectHistory.points = (project) => call('projectHistory.points', async () => (await (await b.projectHistory()).Points(project)) as ProjectPoint[]);
  api.projectHistory.restore = (project, point, section) =>
    call('projectHistory.restore', async () => (await (await b.projectHistory()).Restore(project, point, section)) as ProjectRestoreResult, false);
  api.projectHistory.compareScenario = (project, point) =>
    call('projectHistory.compareScenario', async () => (await (await b.projectHistory()).CompareScenario(project, point)) as ProjectScenarioComparison);
  api.animatic.view = (project) => call('animatic.view', async () => (await (await b.animatic()).View(project)) as AnimaticView);
  api.animatic.build = (project, planOnly) => call('animatic.build', async () => toJob(await (await b.animatic()).Build(project, planOnly ?? false)));
  api.animatic.fragment = (project, from, to) =>
    call('animatic.fragment', async () => {
      const fragment = await (await b.animatic()).Fragment(project, from, to);
      return { ...fragment, job: toJob(fragment.job) };
    });

  // Ручной монтаж. Черновик Go принимает и отдаёт сырым JSON (проверяет и нормализует
  // его сам), поэтому адаптер только сужает типы. Экспорт и применение
  // лишь ставят задание; выбор файла пробы ждёт пользователя и идёт без срока оболочки.
  api.montage = {
    view: (project) => call('montage.view', async () => (await (await b.montage()).View(project)) as unknown as MontageView),
    load: (project, id) => call('montage.load', async () => (await (await b.montage()).Load(project, id)) as unknown as MontageDraft),
    save: (project, draft, id) => call('montage.save', async () => (await b.montage()).Save(project, draft, id ?? null), false),
    remove: (project, id) => call('montage.remove', async () => (await b.montage()).Remove(project, id), false),
    export: (project, draft) =>
      call('montage.export', async () => {
        const exported = await (await b.montage()).Export(project, draft);
        return { ...exported, job: toJob(exported.job) };
      }),
    apply: (project, draft) => call('montage.apply', async () => toJob(await (await b.montage()).Apply(project, draft))),
    saveVideo: (project, video) => call('montage.saveVideo', async () => (await b.montage()).SaveVideo(project, video), false)
  };

  // Производные планы. Рецепт и вид проверяет Go, адаптер только
  // сужает типы и приводит задание к JobInfo контракта. Сборка и приёмка лишь ставят задание, но
  // сначала сверяют байты пробы, поэтому идут без срока оболочки.
  const derivedView = async (view: Promise<unknown>): Promise<DerivedShotView> => {
    const value = (await view) as DerivedShotView & { job: Parameters<typeof toJob>[0] | null };
    return { ...value, job: value.job ? toJob(value.job) : null };
  };
  // Обновление приложения. Go возвращает вид без путей; статус — строка UpdateStatus контракта.
  // Проверка, скачивание пакета в сотни мегабайт и установка идут без срока оболочки: у Go
  // свои сроки (20 с и 30 мин), а страница опрашивает view во время скачивания.
  const updateView = async (view: Promise<{ status: string }>): Promise<UpdateView> => (await view) as UpdateView;
  api.updates = {
    view: () => call('updates.view', async () => updateView((await b.updates()).View())),
    check: () => call('updates.check', async () => updateView((await b.updates()).Check()), false),
    download: () => call('updates.download', async () => updateView((await b.updates()).Download()), false),
    install: () => call('updates.install', async () => updateView((await b.updates()).Install()), false)
  };

  api.derivedShots = {
    view: (project, shot) => call('derivedShots.view', async () => derivedView((await b.derivedShots()).View(project, shot))),
    save: (project, shot, recipe) => call('derivedShots.save', async () => derivedView((await b.derivedShots()).Save(project, shot, recipe)), false),
    build: (project, shot, recipe) => call('derivedShots.build', async () => derivedView((await b.derivedShots()).Build(project, shot, recipe)), false),
    accept: (project, shot, previewId, resultToken, targetVersion, replace = false) =>
      call(
        'derivedShots.accept',
        async () => derivedView((await b.derivedShots()).Accept(project, shot, previewId, resultToken, targetVersion, replace)),
        false
      )
  };

  // Эффекты плана: Go отдаёт снимок страницы целиком; рендер — задание, превью — data: URL кадра.
  const effectsView = async (view: Promise<EffectsView>): Promise<EffectsView> => await view;
  api.effects = {
    view: (project) => call('effects.view', async () => effectsView((await b.effects()).View(project))),
    preview: (project, shot, steps, frame, width) =>
      call('effects.preview', async () => (await b.effects()).Preview(project, shot, steps, frame, width), false),
    render: (project, shot, steps) => call('effects.render', async () => toJob(await (await b.effects()).Render(project, shot, steps)), false),
    remove: (project, shot) => call('effects.remove', async () => effectsView((await b.effects()).Remove(project, shot)), false)
  };

  // Сценарный проход агента. Go отдаёт статусы, проход и документы предложения строками и JSON
  // файлов проекта; адаптер только сужает типы. Записывающие действия ждут Go без срока оболочки:
  // start проверяет вход CLI, а apply гоняет проверки staging-копии и на клипе в 40 планов идёт
  // около минуты — 10 с срока показывали ошибку, хотя Go успешно публиковал сценарий.
  const workflow = async (view: Promise<scenarioworkflow.View>): Promise<ScenarioWorkflowView> => toWorkflowView(await view);
  api.scenarioWorkflow = {
    view: (project) => call('scenarioWorkflow.view', async () => workflow((await b.scenarioWorkflow()).View(project))),
    start: ({ imagePaths = [], ...input }) =>
      call('scenarioWorkflow.start', async () => workflow((await b.scenarioWorkflow()).Start(input, imagePaths)), false),
    apply: (project, id) => call('scenarioWorkflow.apply', async () => workflow((await b.scenarioWorkflow()).Apply(project, id)), false),
    saveRevisionDraft: (project, id, selected, note) =>
      call('scenarioWorkflow.saveRevisionDraft', async () => workflow((await b.scenarioWorkflow()).SaveRevisionDraft(project, id, selected, note)), false),
    approveStory: (edit) => call('scenarioWorkflow.approveStory', async () => workflow((await b.scenarioWorkflow()).ApproveStory(edit)), false),
    approveCast: (edit) => call('scenarioWorkflow.approveCast', async () => workflow((await b.scenarioWorkflow()).ApproveCast(edit)), false),
    approveCurrent: (project) => call('scenarioWorkflow.approveCurrent', async () => workflow((await b.scenarioWorkflow()).ApproveCurrent(project)), false),
    approveScenes: (project) => call('scenarioWorkflow.approveScenes', async () => workflow((await b.scenarioWorkflow()).ApproveScenes(project)), false),
    discard: (project, id) => call('scenarioWorkflow.discard', async () => workflow((await b.scenarioWorkflow()).Discard(project, id)), false),
    checkView: (project) => call('scenarioWorkflow.checkView', async () => toCheckView(await (await b.scenarioWorkflow()).CheckView(project))),
    // Подготовка уменьшает изображения кастинга (несколько секунд на клипе), поэтому без срока оболочки.
    startCheck: (project) => call('scenarioWorkflow.startCheck', async () => toCheckView(await (await b.scenarioWorkflow()).StartCheck(project)), false),
    adviceView: (project) => call('scenarioWorkflow.adviceView', async () => toAdviceView(await (await b.scenarioWorkflow()).AdviceView(project))),
    startAdvice: (project) => call('scenarioWorkflow.startAdvice', async () => toAdviceView(await (await b.scenarioWorkflow()).StartAdvice(project)), false),
    // Системный диалог ждёт человека: без срока оболочки.
    saveAdvice: (project) => call('scenarioWorkflow.saveAdvice', async () => (await (await b.scenarioWorkflow()).SaveAdvice(project)) ?? null, false),
    // Go отдаёт стороны и статусы образа строками; адаптер только сужает типы.
    entityShots: (project) => call('scenarioWorkflow.entityShots', async () => (await (await b.scenarioWorkflow()).EntityShots(project)) as EntityShotsView),
    checkFixPreview: (project, issues) =>
      call('scenarioWorkflow.checkFixPreview', async () => (await (await b.scenarioWorkflow()).CheckFixPreview(project, issues)) as ScenarioCheckFixPreview),
    applyCheckFixes: (input) =>
      call('scenarioWorkflow.applyCheckFixes', async () => toCheckView(await (await b.scenarioWorkflow()).ApplyCheckFixes(input)), false),
    resolveCheckIssue: (input) =>
      call('scenarioWorkflow.resolveCheckIssue', async () => toCheckView(await (await b.scenarioWorkflow()).ResolveCheckIssue(input)))
  };

  api.jobs.list = () => call('jobs.list', async () => (await (await b.jobs()).List()).map(toJob));
  api.jobs.get = (id) =>
    call('jobs.get', async () => {
      const info = await (await b.jobs()).Get(id);
      return info === null ? null : toJob(info);
    });
  api.jobs.copyText = (id) => call('jobs.copyText', async () => (await b.jobs()).CopyText(id));
  api.jobs.saveHistory = (id) => call('jobs.saveHistory', async () => toJob(await (await b.jobs()).SaveHistory(id)));

  // Диагностика, аккаунт, модели и запуск вызывают CLI (до 10 с на команду): срок ожидания оболочки
  // не ставится, чтобы медленный CLI не показал ложную ошибку связи. Отказ Go приходит текстом
  // «[КОД] причина».
  api.ai.access = (project) =>
    call(
      'ai.access',
      async () => {
        const access = await (await b.ai()).Access(project);
        return { ...access, agent: { ...access.agent, provider: access.agent.provider as AiAccess['agent']['provider'] } } satisfies AiAccess;
      },
      false
    );
  api.agents.getSettings = () => call('agents.getSettings', async () => toAgentSettingsOrNull(await (await b.agents()).GetSettings()));
  api.agents.getProviderSettings = (provider) =>
    call('agents.getProviderSettings', async () => toAgentSettingsOrNull(await (await b.agents()).GetProviderSettings(provider)));
  api.agents.saveProviderSettings = (settings) =>
    call('agents.saveProviderSettings', async () => toAgentSettings(await (await b.agents()).SaveProviderSettings(settings)));
  api.agents.saveSettings = (settings) => call('agents.saveSettings', async () => toAgentSettingsOrNull(await (await b.agents()).SaveSettings(settings)));
  api.agents.check = (settings) => call('agents.check', async () => toAgentCheck(await (await b.agents()).Check(settings)), false);
  api.agents.account = (settings) =>
    call(
      'agents.account',
      async () => {
        const account = await (await b.agents()).Account(settings);
        return { ...account, provider: account.provider as AgentSettings['provider'], diagnostic: toAgentCheck(account.diagnostic) };
      },
      false
    );
  api.agents.models = (settings) => call('agents.models', async () => (await b.agents()).Models(settings), false);
  api.agents.start = (input) => call('agents.start', async () => toAgentJob(await (await b.agents()).Start(input)), false);
  api.agents.cancel = (id) => call('agents.cancel', async () => toAgentJob(await (await b.agents()).Cancel(id)));
  api.agents.get = (id) =>
    call('agents.get', async () => {
      const job = await (await b.agents()).Get(id);
      return job === null ? null : toAgentJob(job);
    });
  api.agents.list = (project) => call('agents.list', async () => (await (await b.agents()).List(project ?? null)).map(toAgentJob));
  // Событие несёт AgentEvent контракта как есть (agents.Event в Go).
  api.agents.onEvent = (listener) => subscribe<AgentEvent>(b.events, 'agents:event', listener);

  // Запуск сначала проверяет доступ к агенту (вызов CLI до 10 с), поэтому без срока ожидания
  // оболочки; подготовка кадров и задание агента идут в Go в фоне, состояние читается через view.
  api.videoReview.view = (project, packageDir) => call('videoReview.view', async () => toVideoReview(await (await b.videoReview()).View(project, packageDir)));
  api.videoReview.start = (project, packageDir) =>
    call('videoReview.start', async () => toVideoReview(await (await b.videoReview()).Start(project, packageDir)), false);
  api.videoReview.cancel = (project, packageDir) =>
    call('videoReview.cancel', async () => toVideoReview(await (await b.videoReview()).Cancel(project, packageDir)));

  // Референсы: создание, подготовка и запуск сначала проверяют доступ к провайдеру
  // изображений (диагностика до 10 с), подготовка ждёт каталог моделей и цену, поэтому без срока
  // ожидания оболочки; генерация идёт в Go в фоне, состояние читается через view. Закрытие ждёт
  // остановки работы сессии.
  api.referenceImages.list = (project) => call('referenceImages.list', async () => (await b.referenceImages()).List(project));
  api.referenceImages.resume = (project, sessionId, attemptId) =>
    call('referenceImages.resume', async () => toCoverSession(await (await b.referenceImages()).Resume(project, sessionId, attemptId)), false);
  api.referenceImages.inspect = (input) => call('referenceImages.inspect', async () => (await b.referenceImages()).Inspect(toGenerationInput(input)));
  api.referenceImages.create = (project, prompt, input) =>
    call(
      'referenceImages.create',
      async () => toCoverSession(await (await b.referenceImages()).Create(project, prompt, input ? toGenerationInput(input) : null)),
      false
    );
  api.referenceImages.prepare = (id, place = { page: 'cast' }) =>
    call('referenceImages.prepare', async () => toCoverSession(await (await b.referenceImages()).Prepare(id, place)), false);
  api.referenceImages.generate = (id, requestSha, approval) =>
    call('referenceImages.generate', async () => toCoverSession(await (await b.referenceImages()).Generate(id, requestSha, approval)), false);
  api.referenceImages.view = (id) => call('referenceImages.view', async () => toCoverSession(await (await b.referenceImages()).View(id)));
  api.referenceImages.close = (id) => call('referenceImages.close', async () => (await b.referenceImages()).Close(id), false);
  api.referenceImages.accept = (id) =>
    call('referenceImages.accept', async () => {
      const result = await (await b.referenceImages()).Accept(id);
      return { ...result, view: result.view as CoverGenerationSession['view'] };
    });
  api.referenceImages.attach = (id, entityId, view) => call('referenceImages.attach', async () => (await b.referenceImages()).Attach(id, entityId, view ?? ''));
  api.referenceImages.context = (project, drafts) => call('referenceImages.context', async () => (await b.referenceImages()).Context(project, drafts ?? null));

  // Строки «Среды»: события environment:progress относятся к вызову по requestId; подписка
  // создаётся до вызова и живёт только до его окончания, чужие и запоздалые события отбрасываются.
  // Проверка входа и вход ждут сервис провайдера (до 135 с и до 5,5 мин), поэтому без срока
  // ожидания оболочки.
  api.environment.check = (onProgress) =>
    call(
      'environment.check',
      async () => {
        const requestId = `${Date.now()}-${++environmentRequest}`;
        let off: (() => void) | undefined;
        if (onProgress) {
          const source = await b.events();
          off = source.on('environment:progress', (event) => {
            const value = event.data as { requestId: string; check: mediaapi.EnvironmentCheck };
            if (value.requestId === requestId) onProgress(toEnvironmentCheck(value.check));
          });
        }
        try {
          return (await (await b.environment()).Check(requestId)).map(toEnvironmentCheck);
        } finally {
          off?.();
        }
      },
      false
    );
  api.environment.providerAuth = (provider) =>
    call('environment.providerAuth', async () => toProviderAuth(await (await b.environment()).ProviderAuth(provider)), false);
  api.environment.providerBalance = (provider) => call('environment.providerBalance', async () => (await b.environment()).ProviderBalance(provider), false);
  api.environment.loginProvider = (provider) => call('environment.loginProvider', async () => (await b.environment()).LoginProvider(provider), false);
  api.environment.activeLogins = () => call('environment.activeLogins', async () => (await b.environment()).ActiveLogins());
  api.environment.cancelLogin = (provider) => call('environment.cancelLogin', async () => (await b.environment()).CancelLogin(provider));
  api.environment.onLoginUrl = (listener) => subscribe<{ provider: string; url: string }>(b.events, 'environment:loginUrl', listener);
  // Каталог моделей ждёт сервис провайдера до 35 с: срок ожидания оболочки не ставится.
  api.media.capabilities = (project, kind, provider) =>
    call('media.capabilities', async () => toMediaCapabilities(await (await b.media()).Capabilities(project, kind, provider)), false);

  // Производство. Документы пакета (workflow.json, timing, решения, предложения) Go передаёт как
  // есть сырыми JSON-значениями (json.RawMessage → any в bindings), поэтому ответ сужается до
  // типов контракта без проверки — их форму задаёт файл проекта. Отправка,
  // получение, приёмка и повтор ждут оценку и сервис провайдера: без срока ожидания оболочки.
  const production = async () => b.production();
  api.production.view = (project) => call('production.view', async () => (await (await production()).View(project)) as unknown as ProductionView);
  api.production.decide = (project, packageDir, verdict, note, decisionToken, noteScope) =>
    call('production.decide', async () => (await production()).Decide(project, packageDir, verdict, note ?? '', decisionToken ?? '', noteScope ?? ''), false);
  api.production.reopenFrame = (project, packageDir, frame, note, noteScope) =>
    call('production.reopenFrame', async () => (await production()).ReopenFrame(project, packageDir, frame, note, noteScope), false);
  api.production.restoreFrame = (project, packageDir, frame, variant) =>
    call('production.restoreFrame', async () => (await production()).RestoreFrame(project, packageDir, frame, variant), false);
  api.production.replaceFrame = (project, packageDir, frame, source) =>
    call('production.replaceFrame', async () => (await production()).ReplaceFrame(project, packageDir, frame, source), false);
  // Подтверждение постановки меняет файлы, а для принятого плана сначала сохраняет точку Git.
  // Срок оболочки не отменяет Go и провоцирует повтор уже выполняющейся записи: ждём её итог.
  api.production.keepPackageForScene = (project, packageDir) =>
    call('production.keepPackageForScene', async () => (await production()).KeepPackageForScene(project, packageDir), false);
  api.production.keepAcceptedForScene = (project, shot) =>
    call('production.keepAcceptedForScene', async () => (await production()).KeepAcceptedForScene(project, shot), false);
  api.production.addKeyframeNote = (project, packageDir, frame, note, noteScope) =>
    call('production.addKeyframeNote', async () => (await production()).AddKeyframeNote(project, packageDir, frame, note, noteScope));
  api.production.setKeyframeNote = (project, packageDir, id, active) =>
    call('production.setKeyframeNote', async () => (await production()).SetKeyframeNote(project, packageDir, id, active));
  api.production.quote = (project, packageDir, expectedSha, decisionToken) =>
    call(
      'production.quote',
      async () => {
        const quote = await (await production()).Quote(project, packageDir, expectedSha, decisionToken ?? '');
        return {
          ...quote,
          verdict: quote.verdict as ProductionQuote['verdict'],
          looks: quote.looks.map((look) => ({ ...look, status: look.status as ProductionQuote['looks'][number]['status'] }))
        };
      },
      false
    );
  api.production.submit = (project, packageDir, expectedSha, decisionToken, quoteToken, unknownCostConsentToken) =>
    call(
      'production.submit',
      async () =>
        toJob(await (await production()).Submit(project, packageDir, expectedSha, decisionToken ?? '', quoteToken ?? '', unknownCostConsentToken ?? '')),
      false
    );
  api.production.resume = (project, packageDir) => call('production.resume', async () => toJob(await (await production()).Resume(project, packageDir)), false);
  api.production.attachResult = (project, packageDir, files, partial) =>
    call('production.attachResult', async () => toJob(await (await production()).AttachResult(project, packageDir, files, partial)), false);
  api.production.attachManual = (project, packageDir, result) =>
    call('production.attachManual', async () => toJob(await (await production()).AttachManual(project, packageDir, result)), false);
  api.production.replaceManual = (project, packageDir, result) =>
    call('production.replaceManual', async () => toJob(await (await production()).ReplaceManual(project, packageDir, result)), false);
  api.production.attachOwnVideo = (project, shot, result, generation) =>
    call(
      'production.attachOwnVideo',
      async () => {
        const started = await (await production()).AttachOwnVideo(project, shot, result, generation);
        return { ...started, job: toJob(started.job) };
      },
      false
    );
  api.production.markNotCreated = (project, packageDir) =>
    call('production.markNotCreated', async () => (await production()).MarkNotCreated(project, packageDir), false);
  api.production.selectImage = (project, packageDir, index, expectedResultToken) =>
    call('production.selectImage', async () => (await production()).SelectImage(project, packageDir, index, expectedResultToken), false);
  api.production.regenerate = (project, shot, packageDir = '') =>
    call('production.regenerate', async () => toJob(await (await production()).Regenerate(project, shot, packageDir)), false);
  api.production.accept = (project, shot, packageDir, options) =>
    call('production.accept', async () => toJob(await (await production()).Accept(project, shot, packageDir, options)), false);
  api.production.staticShot = (project, packageDir) =>
    call('production.staticShot', async () => (await (await production()).StaticShot(project, packageDir)) as StaticShotView);
  api.production.saveStaticRecipe = (project, packageDir, recipe) =>
    call('production.saveStaticRecipe', async () => (await (await production()).SaveStaticRecipe(project, packageDir, recipe)) as StaticShotView, true);
  // Сборка предпросмотра и приёмка плана из опор — задания с рендером FFmpeg: срок оболочки не ставится.
  api.production.buildStatic = (project, packageDir) =>
    call('production.buildStatic', async () => toJob(await (await production()).BuildStatic(project, packageDir)), false);
  api.production.acceptStatic = (project, shot, packageDir, replace, expectedCleanup) =>
    call('production.acceptStatic', async () => toJob(await (await production()).AcceptStatic(project, shot, packageDir, replace, expectedCleanup)), false);
  // Сводка пакета — задание contact_sheet; срез речи режет cut_speech (до минуты на длинной песне),
  // поэтому срок ожидания оболочки не ставится.
  api.production.contactSheet = (project, packageDir) =>
    call('production.contactSheet', async () => toJob(await (await production()).ContactSheet(project, packageDir)), false);
  api.production.prepareSpeech = (project, packageDir, bounds) =>
    call(
      'production.prepareSpeech',
      async () => (await (await production()).PrepareSpeech(project, packageDir, bounds ?? null)) as unknown as PackageView,
      false
    );
  api.production.spend = (project, shot) => call('production.spend', async () => (await (await production()).Spend(project, shot)) as ShotSpend);
  api.production.projectSpend = (project) => call('production.projectSpend', async () => (await (await production()).ProjectSpend(project)) as ProjectSpend);
  api.production.setSpendAmount = (project, ref, amount, unit) =>
    call('production.setSpendAmount', async () => (await production()).SetSpendAmount(project, ref, amount, unit), true);
  api.production.priceAccepted = (project, shot, amount, unit) =>
    call('production.priceAccepted', async () => (await production()).PriceAccepted(project, shot, amount, unit), true);
  api.production.acceptCleanup = (project, shot, packageDir) =>
    call('production.acceptCleanup', async () => (await (await production()).AcceptCleanup(project, shot, packageDir)) as CleanupAttempt[]);
  api.production.resultMedia = (project, packageDir) =>
    call('production.resultMedia', async () => (await (await production()).ResultMedia(project, packageDir)) as ResultMedia | null);
  api.production.kitMedia = (project, shot) =>
    call('production.kitMedia', async () => (await (await production()).KitMedia(project, shot)) as ResultMedia | null);
  // Предпросмотр участка кодирует ролик FFmpeg и накладывает звук окна: на длинном оригинале это дольше срока оболочки,
  // а панель сама показывает ход сборки. Со сроком окно сообщало об ошибке, хотя Go собирал участок.
  api.production.cutPreview = (project, packageDir, options) =>
    call('production.cutPreview', async () => (await (await production()).CutPreview(project, packageDir, options)) as CutPreview, false);
  api.production.recut = (project, shot, options) =>
    call('production.recut', async () => toJob(await (await production()).Recut(project, shot, options)), false);
  api.production.takeFrame = (project, shot, frame) =>
    call('production.takeFrame', async () => (await (await production()).TakeFrame(project, shot, frame)) as AcceptedFrame, false);
  api.production.recutPreview = (project, shot, options) =>
    call('production.recutPreview', async () => (await (await production()).RecutPreview(project, shot, options)) as CutPreview, false);
  api.production.acceptedKit = (project, shot) =>
    call('production.acceptedKit', async () => ((await (await production()).AcceptedKit(project, shot)) ?? null) as unknown as AcceptedKit | null);
  api.production.speechPlan = (project, shot, packageDir) =>
    call('production.speechPlan', async () => (await (await production()).SpeechPlan(project, shot, packageDir ?? '')) as unknown as SpeechPlan);
  api.production.reopenQuestion = (project, packageDir) =>
    call('production.reopenQuestion', async () => (await production()).ReopenQuestion(project, packageDir));
  api.production.discardAttempt = (project, packageDir) =>
    call('production.discardAttempt', async () => (await production()).DiscardAttempt(project, packageDir));
  api.production.exportBundle = (project, options) =>
    call('production.exportBundle', async () => toJob(await (await production()).ExportBundle(project, options)), false);
  api.production.listBundles = (project) => call('production.listBundles', async () => (await production()).ListBundles(project));
  api.production.removeBundle = (project, path) => call('production.removeBundle', async () => (await production()).RemoveBundle(project, path));
  // Проход агента производства. start ждёт врезки непрерывности и каталог моделей провайдера
  // (до 35 с), поэтому срок ожидания оболочки не ставится; пакет "" — новая подготовка.
  const productionWorkflow = async (view: Promise<productionworkflow.View>): Promise<ProductionWorkflowView> => toProductionWorkflowView(await view);
  api.productionWorkflow.view = (project, shot, packageDir) =>
    call('productionWorkflow.view', async () => productionWorkflow((await b.productionWorkflow()).View(project, shot, packageDir ?? '')));
  api.productionWorkflow.start = (input) =>
    call('productionWorkflow.start', async () => productionWorkflow((await b.productionWorkflow()).Start(input)), false);
  // apply запускает shot_workflow, поэтому тоже без срока ожидания оболочки.
  api.productionWorkflow.apply = (project, shot, packageDir, id) =>
    call('productionWorkflow.apply', async () => productionWorkflow((await b.productionWorkflow()).Apply(project, shot, packageDir ?? '', id)), false);
  api.productionWorkflow.applyAnswered = (project, shot, packageDir, id, verdict, note) =>
    call(
      'productionWorkflow.applyAnswered',
      async () => productionWorkflow((await b.productionWorkflow()).ApplyAnswered(project, shot, packageDir ?? '', id, verdict, note)),
      false
    );
  api.productionWorkflow.discard = (project, shot, packageDir, id) =>
    call('productionWorkflow.discard', async () => productionWorkflow((await b.productionWorkflow()).Discard(project, shot, packageDir ?? '', id)));
  api.productionWorkflow.prepareFinal = (project, shot, packageDir, resultToken) =>
    call(
      'productionWorkflow.prepareFinal',
      async () => productionWorkflow((await b.productionWorkflow()).PrepareFinal(project, shot, packageDir, resultToken)),
      false
    );
  api.productionWorkflow.retryWithFrames = (project, shot, packageDir) =>
    call('productionWorkflow.retryWithFrames', async () => productionWorkflow((await b.productionWorkflow()).RetryWithFrames(project, shot, packageDir)));
  api.productionWorkflow.retryFirstFrame = (project, shot, packageDir) =>
    call('productionWorkflow.retryFirstFrame', async () => productionWorkflow((await b.productionWorkflow()).RetryFirstFrame(project, shot, packageDir)));
  // Исправление сценария ждёт точку Git перед записью, как apply: показываем фактический итог Go.
  api.productionWorkflow.fixScenario = (project, shot, packageDir, id) =>
    call(
      'productionWorkflow.fixScenario',
      async () => productionWorkflow((await b.productionWorkflow()).FixScenario(project, shot, packageDir ?? '', id)),
      false
    );
  // Платная опора ждёт каталог моделей и подготовку запроса провайдера, поэтому срока ожидания нет.
  api.productionWorkflow.generateFrames = (project, shot, packageDir) =>
    call('productionWorkflow.generateFrames', async () => productionWorkflow((await b.productionWorkflow()).GenerateFrames(project, shot, packageDir)), false);
  api.productionWorkflow.importFrames = (project, shot, packageDir, images) =>
    call('productionWorkflow.importFrames', async () => productionWorkflow((await b.productionWorkflow()).ImportFrames(project, shot, packageDir, images)));
  api.productionWorkflow.buildManual = (project, shot, packageDir) =>
    call('productionWorkflow.buildManual', async () => productionWorkflow((await b.productionWorkflow()).BuildManual(project, shot, packageDir)));
  // Подготовка читает объявления моделей провайдера и выполняет media_request prepare: срока ожидания оболочки нет.
  api.productionWorkflow.prepareRequest = (project, shot, packageDir, change) =>
    call(
      'productionWorkflow.prepareRequest',
      async () => productionWorkflow((await b.productionWorkflow()).PrepareRequest(project, shot, packageDir, change)),
      false
    );
  api.productionWorkflow.requestOptions = (project, shot, packageDir) =>
    call('productionWorkflow.requestOptions', async () => (await b.productionWorkflow()).RequestOptions(project, shot, packageDir), false);
  api.productionWorkflow.setGenerationMethod = (project, shot, packageDir, method) =>
    call('productionWorkflow.setGenerationMethod', async () =>
      productionWorkflow((await b.productionWorkflow()).SetGenerationMethod(project, shot, packageDir, method))
    );
  // Окно «Исправить деталь» читает пределы режима и длину исходников (ffprobe), а создание вырезает участок ffmpeg: срока ожидания оболочки нет.
  api.productionWorkflow.editOptions = (project, shot, packageDir) =>
    call(
      'productionWorkflow.editOptions',
      async () => (await (await b.productionWorkflow()).EditOptions(project, shot, packageDir)) as ProductionEditOptions,
      false
    );
  api.productionWorkflow.externalEditOptions = (project, shot, path) =>
    call(
      'productionWorkflow.externalEditOptions',
      async () => (await (await b.productionWorkflow()).ExternalEditOptions(project, shot, path)) as ProductionExternalEditOptions,
      false
    );
  api.productionWorkflow.shootingChoices = (project, shot) =>
    call(
      'productionWorkflow.shootingChoices',
      async () => (await (await b.productionWorkflow()).ShootingChoices(project, shot)) as ProductionShootingChoices,
      false
    );
  api.productionWorkflow.startShootingAdvice = (project, shot) =>
    call(
      'productionWorkflow.startShootingAdvice',
      async () => (await (await b.productionWorkflow()).StartShootingAdvice(project, shot)) as ProductionShootingAdvice,
      false
    );
  api.productionWorkflow.shootingAdvice = (project, shot, id) =>
    call(
      'productionWorkflow.shootingAdvice',
      async () => (await (await b.productionWorkflow()).ShootingAdvice(project, shot, id)) as ProductionShootingAdvice,
      false
    );
  api.productionWorkflow.createEdit = (input) =>
    call('productionWorkflow.createEdit', async () => productionWorkflow((await b.productionWorkflow()).CreateEdit(input)), false);
  api.productionWorkflow.approveReferences = (project, shot, packageDir) =>
    call('productionWorkflow.approveReferences', async () => productionWorkflow((await b.productionWorkflow()).ApproveReferences(project, shot, packageDir)));
  api.productionWorkflow.removeReference = (project, shot, packageDir, id) =>
    call('productionWorkflow.removeReference', async () => productionWorkflow((await b.productionWorkflow()).RemoveReference(project, shot, packageDir, id)));
  api.productionWorkflow.replaceReference = (project, shot, packageDir, id, path) =>
    call('productionWorkflow.replaceReference', async () =>
      productionWorkflow((await b.productionWorkflow()).ReplaceReference(project, shot, packageDir, id, path))
    );
  api.productionWorkflow.saveComposition = (project, shot, packageDir, digest, images) =>
    call('productionWorkflow.saveComposition', async () =>
      productionWorkflow((await b.productionWorkflow()).SaveComposition(project, shot, packageDir, digest, images))
    );
  api.productionWorkflow.setComposition = (project, shot, packageDir, enabled) =>
    call('productionWorkflow.setComposition', async () =>
      productionWorkflow((await b.productionWorkflow()).SetComposition(project, shot, packageDir, enabled))
    );
  api.productionWorkflow.saveOwn = (input) =>
    call('productionWorkflow.saveOwn', async () => productionWorkflow((await b.productionWorkflow()).SaveOwn(input)), false);
  api.productionWorkflow.referenceImages = (project, shot) =>
    call('productionWorkflow.referenceImages', async () => (await b.productionWorkflow()).ReferenceImages(project, shot));
  api.spend.page = (project) => call('spend.page', async () => (await (await b.spend()).Page(project)) as unknown as SpendPage);
  api.spend.setDate = (project, ref, date) => call('spend.setDate', async () => (await b.spend()).SetDate(project, ref, date), true);
  api.spend.addOutside = (project, value) => call('spend.addOutside', async () => (await b.spend()).AddOutside(project, value), true);
  api.spend.updateOutside = (project, id, value) => call('spend.updateOutside', async () => (await b.spend()).UpdateOutside(project, id, value), true);
  api.spend.deleteOutside = (project, id) => call('spend.deleteOutside', async () => (await b.spend()).DeleteOutside(project, id), true);
  // Системный диалог сохранения ждёт пользователя: срок оболочки не ставится.
  api.spend.exportCsv = (project, ids) => call('spend.exportCsv', async () => (await b.spend()).ExportCSV(project, ids), false);
  api.spend.purchases = () => call('spend.purchases', async () => (await (await b.spend()).Purchases()) as SpendPurchase[]);
  api.spend.savePurchases = (list) => call('spend.savePurchases', async () => (await (await b.spend()).SavePurchases(list)) as SpendPurchase[], true);

  api.notifications.onOpen = (listener) => subscribe<NotificationTarget>(b.events, 'notifications:open', listener);

  api.components = {
    state: () => call('components.state', async () => (await b.components()).State()),
    connect: (component) =>
      call(
        'components.connect',
        async () => {
          const path = await (await b.native()).PickComponentFile(component);
          return path === null ? null : (await b.components()).Connect(component, path);
        },
        false
      ),
    download: (components) => call('components.download', async () => (await b.components()).Download(components), false),
    configure: (selection) => call('components.configure', async () => (await b.components()).Configure(selection)),
    check: (operations, force) => call('components.check', async () => (await b.components()).Check(operations, force), false),
    cancel: () => call('components.cancel', async () => (await b.components()).Cancel()),
    catalog: () => call('components.catalog', async () => (await b.components()).Catalog()),
    installation: () => call('components.installation', async () => (await b.components()).Installation()),
    install: (request) => call('components.install', async () => (await b.components()).Install(request), false),
    cancelInstall: () => call('components.cancelInstall', async () => (await b.components()).CancelInstall()),
    chooseDirectory: (component) =>
      call(
        'components.chooseDirectory',
        async () => (await b.native()).PickFolder({ title: componentFolderTitle(component), filters: [], multiple: false }),
        false
      ),
    chooseFile: (component) =>
      call(
        'components.chooseFile',
        async () => {
          const title = componentTexts.selectOfflineFile(componentTexts.names[component] ?? component);
          const [path] = await (await b.native()).PickFiles({ title, filters: [], multiple: false });
          return path ?? null;
        },
        false
      )
  };
  return api;
}

/** Единственная установка window.api; код UI не получает файловую систему или возможность запускать процессы. */
export function installApi(bindings: Bindings = nativeBindings): void {
  window.api = createApi(bindings);
}

/** Подтверждает React mount после State; обычный запуск ничего не закрывает, smoke завершает нативную проверку. */
export function signalFrontendReady(bindings: Bindings = nativeBindings): Promise<void> {
  return call('frontendReady', async () => (await bindings.app()).FrontendReady());
}

declare global {
  interface Window {
    api: Api;
  }
}
