import { sheetStoryApi } from './sheetStories';
/**
 * Локальная модель целой страницы «Производство»: снимок производства, задания и переходы ответов существуют только в памяти.
 * Выбор image original, утверждение опоры и приёмка комплекта остаются отдельными методами API, как в Go.
 */
import { useSyncExternalStore, type ReactElement } from 'react';
import { Button, Paper, Stack, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import type { VideoReviewView } from '@shared/video-review';
import { videoReviewTexts } from '@shared/texts/video-review';
import type { Api } from '@shared/api';
import type {
  AcceptOptions,
  AcceptedKit,
  AppState,
  ShotSpend,
  BrokenPackage,
  EffectParamSpec,
  JobInfo,
  PackageView,
  ProductionView,
  ResultMedia,
  ShotProduction,
  StaticShotView
} from '@shared/types';
import type {
  ProductionEditOptions,
  ProductionExternalEditOptions,
  ProductionFramePrompt,
  ProductionProposal,
  ProductionRequestOptions,
  ProductionShootingAdvice,
  ProductionShootingOption,
  ProductionWorkflowView
} from '@shared/production-workflow';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { productionTexts } from '@shared/texts/production';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { ProductionPage } from '../pages/ProductionPage/ProductionPage';
import { storyAccess } from './commonStories';
import { assertDeliveryAcceptOptions, DELIVERY_PROJECT, deliveryJob, deliveryPackage, deliveryQuote, finalPackage } from './deliveryStories';
import { createDerivedScenario, type DerivedScenarioOptions } from './derivedStories';
import { fragmentModel } from './fragmentStories';
import { keyframePackage, keyframeQuestion } from './keyframeStories';
import { productionShot } from './productionShotStories';
import { workflowAgentJob, workflowProposal, workflowView } from './productionWorkflowStories';
import { reviewView } from './videoReviewStories';
import { createStoryApi, STORY_IMAGE_PATH, STORY_VIDEO_PATH, type StoryOptions } from './storybook';
import { createSpendModel } from './spendStories';
import { createSavedLooksModel, type SavedLooksStoryOptions } from './savedLooksStories';

export const PAGE_PROJECT = DELIVERY_PROJECT;
export const PAGE_READ_ERROR = 'Не удалось прочитать состояние производства: plan/project.json занят. Опрос повторит чтение.';
export const PAGE_ACTION_ERROR = 'Не удалось записать ответ: workflow.json пакета занят. Вопрос и материалы сохранены; повторите ответ.';
/** Задание приёмки завершается через этот интервал: страница узнаёт итог только следующим опросом. */
export const PAGE_ACCEPT_MS = 2500;
export const PAGE_REVIEW_ERROR = 'Проверка видео не завершилась. Оригинал и опоры сохранены; повторите анализ.';
const DATE = '2026-10-30T09:00:00.000Z';

const appState: AppState = {
  packaged: false,
  problems: [],
  localDir: '/mock/state',
  current: PAGE_PROJECT,
  history: [],
  platform: 'linux'
};
// Один объект контекста на все истории: useProductionPage берёт проект из state.current, callbacks стабильны.
const pageApp: StoryOptions['app'] = { state: appState, online: true, aiAccess: storyAccess, agentProvider: 'codex' };

/** Пакет фабрики относится к M02; для другого плана меняются ID плана в путях и вопросах, сами материалы остаются. */
export function packageForShot(pkg: PackageView, shot: string): PackageView {
  const replaced = JSON.parse(JSON.stringify(pkg).replaceAll('M02', shot)) as PackageView;
  return { ...replaced, shot };
}

/**
 * Попытка по референсам: опор нет, у описания принятый кадр предшественника (R01, начало), изображение героя (R02) и
 * картинка места из кастинга (R03). Референсы по умолчанию кандидаты; approved утверждает все.
 */
export function referencesPackage(approved = false, overrides: Partial<PackageView> = {}): PackageView {
  const base = packageForShot(keyframePackage(), 'M02');
  const reference = (id: string, role: 'start' | 'place' | 'entity', entity: string | null): NonNullable<PackageView['references']>[number] => ({
    id,
    role,
    entity,
    source: role === 'start' ? 'assets/shots/M01/video.mp4' : `source/${entity}.png`,
    imagePath: `${STORY_IMAGE_PATH}?reference=${id}`,
    version: `sha-${id}`,
    approved
  });
  return {
    ...base,
    stage: 'description_review',
    stageLabel: approved ? 'Референсы утверждены' : 'Референсы на согласовании',
    keyframes: [],
    keyframeNotes: [],
    generationMethod: 'references',
    references: [reference('R01', 'start', null), reference('R02', 'entity', 'hero'), reference('R03', 'place', 'gate')],
    description: 'Герой останавливается у ворот и смотрит на свет в окне.',
    pendingDecision: null,
    decision: { stage: 'description_review', verdict: 'approve', at: DATE },
    ...overrides
  };
}

/**
 * Попытка правки готового видео: описания и опор нет, исходник — участок оригинала принятого комплекта, к правке добавлены
 * картинка героя (R01) и просьба. По умолчанию видеопромпт ещё не подготовлен (следующий шаг — «Видеопромпт»).
 */
export function editPackage(overrides: Partial<PackageView> = {}): PackageView {
  const base = packageForShot(keyframePackage(), 'M02');
  return {
    ...base,
    stage: 'keyframes_review',
    stageLabel: 'Правка создана: ждёт видеопромпт',
    keyframes: [],
    keyframeNotes: [],
    generationMethod: 'edit',
    references: [
      {
        id: 'R01',
        role: 'entity',
        entity: 'hero',
        source: 'source/hero.png',
        imagePath: `${STORY_IMAGE_PATH}?reference=R01`,
        version: 'sha-R01',
        approved: true
      }
    ],
    edit: {
      from: 'kit',
      package: null,
      video: 'original',
      source: 'assets/shots/M02/original.mp4',
      startSeconds: 1,
      endSeconds: 7,
      seconds: 6,
      path: STORY_VIDEO_PATH,
      request: 'Убрать шарф с героя',
      looks: []
    },
    description: null,
    prompt: null,
    request: null,
    pendingDecision: null,
    decision: null,
    ...overrides
  };
}

/**
 * Пределы режима правки истории, исходники и герои «В кадре»: у комплекта оригинал с принятым участком и принятый ролик, у попытки —
 * её оригинал.
 */
export function storyEditOptions(kit: boolean, maxInputs = 3, heroes: { code: string; name: string }[] = []): ProductionEditOptions {
  return {
    minSeconds: 3,
    maxSeconds: 10,
    maxInputs,
    sources: kit
      ? [
          { video: 'original', path: STORY_VIDEO_PATH, seconds: 15, frameRate: '30/1', acceptedStart: 4, acceptedEnd: 8 },
          { video: 'accepted', path: STORY_VIDEO_PATH, seconds: 6.5, frameRate: '30/1' }
        ]
      : [{ video: 'original', path: STORY_VIDEO_PATH, seconds: 8, frameRate: '30/1' }],
    heroes: heroes.map(({ code, name }) => ({ code, name }))
  };
}

export const GUIDE_SIZE_ERROR = 'Размер видео 1440×1440. Выберите ролик 1920×1080, как в настройках проекта.';

/** Сначала выбирают квадратный ролик, затем подходящий эталон. */
export function guidePicker() {
  let first = true;
  return () => {
    const path = first ? '/mock/story-derived-source-150.mp4' : STORY_VIDEO_PATH;
    first = false;
    return path;
  };
}

export function storyVideoGuideOptions(path: string, windowSeconds = 5): ProductionExternalEditOptions {
  const unavailableReason = path !== STORY_VIDEO_PATH ? GUIDE_SIZE_ERROR : undefined;
  return {
    source: { video: 'external', path, seconds: unavailableReason ? 5 : 8, frameRate: '30/1' },
    windowSeconds,
    heroes: [{ code: 'hero', name: 'Фёдор' }],
    replace: { minSeconds: 3, maxSeconds: 10, unavailableReason },
    motion: { minSeconds: 3, maxSeconds: 30.5, imageDirectionMaxSeconds: 10, unavailableReason }
  };
}

export function pageShot(id: string, overrides: Partial<ShotProduction> = {}): ShotProduction {
  return productionShot({
    id,
    asset: { dir: `${PAGE_PROJECT}/assets/shots/${id}`, video: STORY_VIDEO_PATH, original: STORY_VIDEO_PATH },
    ...overrides
  });
}

/** Отказ Go для файла не MP4 (production.CheckManualResult). */
export const OWN_VIDEO_FORMAT_ERROR = 'Нужно видео в формате MP4, а выбранный файл в другом формате. Перекодируйте его в MP4 и загрузите снова.';

/**
 * Модели команды видео провайдера test для запроса без агента: первая — по правилам провайдера для двух опор,
 * вторая — с выбираемым параметром, третья плану не подходит (productionWorkflow.requestOptions).
 */
export const REQUEST_MODELS: ProductionRequestOptions['models'] = [
  { id: 'test-video-fast', parameters: [] },
  { id: 'test-video-pro', parameters: [{ name: 'enable_audio', values: [false, true] }] },
  { id: 'test-video-draft', resolutions: ['1080p', '480p'], parameters: [] },
  { id: 'test-video-short', parameters: [], unavailable: 'Модель не даёт видео длиной 5 с: доступно 10 с.' }
];

/** Отпечаток снимка вида из камеры истории. */
const STORY_COMPOSITION_DIGEST = 'story-composition';

/**
 * Снимок вида из камеры попытки: камера на юге у причала, лодка — машина нет; снимок уже сохранён, поэтому
 * интерфейс не рисует его заново, а показывает миниатюру.
 */
function storyComposition(enabled: boolean, saved: boolean): NonNullable<ProductionWorkflowView['composition']> {
  return {
    enabled,
    digest: STORY_COMPOSITION_DIGEST,
    phases: ['start'],
    viewpoint: { location: 'pier', side: 'south', size: 'wide', camera: { start: [0, 0] }, subjects: [{ entity: 'hero', start: [0, 10] }] },
    scheme: {
      id: 's1',
      location: 'pier',
      title: 'Причал',
      objects: [{ id: 'o1', name: 'Настил', shape: { type: 'rect', center: [0, 14], size: [12, 3] }, height: 1 }]
    },
    heights: { hero: 1.8 },
    vehicles: [],
    sizes: {},
    frames: saved ? [{ phase: 'start', path: `${STORY_IMAGE_PATH}?composition=start`, version: STORY_COMPOSITION_DIGEST }] : []
  };
}

export interface ProductionPageModelOptions {
  shots: () => ShotProduction[];
  broken?: () => BrokenPackage[];
  problems?: string[];
  /** FFmpeg/ffprobe не найдены: проверка видео объясняет причину, просмотр остаётся доступен. */
  ffmpegMissing?: boolean;
  /** Первое чтение: обычное, отложенное (общий индикатор загрузки) или с ошибкой (повтор — штатным опросом). */
  firstRead?: 'ready' | 'delayed' | 'failed';
  /** Номера отказавших чтений и задержка фоновых результатов для проверки сохранности открытого ввода. */
  failReads?: number[];
  /** Сервис видео недоступен, пользователь уже скачал файл. */
  offlineVideo?: boolean;
  /** При пересмотре сценария Go отказывает до создания попытки. */
  scenarioReview?: boolean;
  ownVideoMs?: number;
  regenerateMs?: number;
  /** Первая запись ответа завершается ошибкой без изменения снимка. */
  failFirstAction?: boolean;
  /** Первая запись указания к опоре отказывает до запуска, оставляя ввод страницы. */
  failFirstFrameInstruction?: boolean;
  /** Ошибка относится к первому завершению анализа каждого пакета, а не к чтению всей страницы. */
  videoReview?: { failFirstRun?: boolean; runMs?: number };
  /** Идёт получение результата: Go сообщает о занятой попытке. */
  receiving?: boolean;
  /** Провайдер видео без липсинка: речевой план идёт ручной генерацией по пакету, с пошаговой инструкцией в реестре. */
  manual?: boolean;
  /** Предел длины видеопромпта провайдера (ProductionWorkflowView.promptMaxChars). */
  promptMaxChars?: number;
  /** Сведения принятого комплекта плана (production.acceptedKit); без модели — комплект без сведений генерации. */
  acceptedKit?: (shot: string) => AcceptedKit | null;
  /** Ответ при открытии приёмки результата попытки. */
  resultMedia?: ResultMedia;
  /** Параметры оригинала принятого комплекта (production.kitMedia); без модели — длина оригинала неизвестна. */
  kitMedia?: (shot: string) => ResultMedia | null;
  /** Первый новый участок завершается отказом задания и сохраняет прежний комплект. */
  failRecut?: boolean;
  /** Первая публикация приёмки отказывает уже после запуска задания. */
  failFirstAcceptance?: boolean;
  /** Изменение источника производного плана при открытой странице. */
  derived?: DerivedScenarioOptions;
  /** Расход плана (production.spend); без модели — отправок нет и блок «Расход» не показывается. */
  spend?: (shot: string) => ShotSpend | null;
  /** Создание опоры оставляет задание агента идущим: вид попытки показывает идущее предложение опор и задание. */
  frameJob?: boolean;
  /** Отказ при подготовке платной опоры после получения каталога. */
  frameRequestError?: string;
  /** Каталог получен, но ни одна модель не принимает весь набор опор и настройки видео. */
  videoRequestError?: string;
  /** Поля вида прохода агента поверх вычисленных моделью: задание, предложение, доступная доработка. */
  workflowView?: (shot: string, packageDir: string | undefined) => Partial<ProductionWorkflowView>;
  /**
   * У плана точка съёмки с камерой: вид попытки отдаёт снимок вида из камеры (ProductionWorkflowView.composition),
   * снимок сохранён и включён, выключатель записывается в модель. 'missing' — снимка ещё нет: интерфейс рисует и
   * сохраняет его сам, модель запоминает размер PNG.
   */
  composition?: boolean | 'missing';
  /** Причина превышения лимита только при включённой схеме следующей опоры. */
  compositionLimit?: string;
  /** Причина, которая остаётся у следующей опоры даже без схемы. */
  frameLimit?: string;
  /** Сохранённые образы провайдера видео (savedLooks): без модели провайдер образов не хранит. */
  savedLooks?: SavedLooksStoryOptions;
  /** Провайдер видео делает видео по референсам: новую попытку можно начать этим способом, у попыток по референсам редактируются картинки. */
  references?: boolean;
  /** Провайдер видео правит готовое видео: у планов есть «Исправить деталь», окно получает пределы режима и создаёт попытки правки. */
  edit?: { maxInputs?: number; runMs?: number };
  videoGuide?: boolean;
  shooting?: { options: ProductionShootingOption[]; report: ProductionShootingAdvice['report']; holdFirst?: boolean };
}

interface PageModel {
  view: ProductionView;
  jobs: JobInfo[];
  reads: number;
  decisions: number;
  selections: number;
  accepts: number;
  /** Новых участков принятого плана (production.recut) и последний переданный участок. */
  recuts: number;
  recutOptions: AcceptOptions | null;
  /** Кадры принятого видео, взятые «Взять кадр»: план и номер кадра. */
  takenFrames: string[];
  submissions: number;
  frameImports: number;
  frameNotes: string[];
  frameRuns: number;
  discards: number;
  /** Новых попыток с теми же опорами (productionWorkflow.retryWithFrames). */
  frameRetries: number;
  /** Новых попыток только с первой опорой (productionWorkflow.retryFirstFrame). */
  firstFrameRetries: number;
  reviewStarts: number;
  reviewCancels: number;
  manualBuilds: number;
  manualUploads: number;
  manualReplacements: number;
  /** Загрузок своего видео плана (production.attachOwnVideo). */
  ownVideos: number;
  /** Входы генерации своего видео по загрузкам: «роль:имя файла» через запятую и «промпт», если он указан. */
  ownVideoGenerations: string[];
  /** Свои описания, сохранённые без агента: описание и число опор каждого. */
  ownSaves: string[];
  /** Выбранные способы генерации попыток по порядку. */
  methodChanges: string[];
  /** Запуски агента productionWorkflow.start: действие и способ новой попытки («prepare:references»). */
  attemptStarts: string[];
  lastStartParameters: string;
  /** Созданные правки по порядку: исходник, участок, число картинок и образов и просьба (productionWorkflow.createEdit). */
  edits: string[];
  /** Действия над референсами попытки по порядку: «утвердить», «убрать R02», «заменить R01». */
  referenceActions: string[];
  /** Положения выключателя «Схема композиции» по порядку (productionWorkflow.setComposition). */
  compositionChanges: boolean[];
  /** Сохранённые снимки вида из камеры: размер PNG каждого кадра в байтах (productionWorkflow.saveComposition). */
  compositionSaves: number[];
  /** Запросы, собранные приложением без агента: модель и выбранные параметры каждого. */
  requestBuilds: string[];
  /** Папки, открытые в файловом менеджере (shell.openPath), по порядку. */
  openedPaths: string[];
  /** Сборок предпросмотра из опор (production.buildStatic). */
  staticBuilds: number;
  /** Сохранённые рецепты сборки из опор по папке попытки: кадры смены и параметры. */
  staticRecipes: Map<string, { from: number[]; dissolve: number[]; params: Record<string, number> }>;
  /** Последний предпросмотр сборки из опор по папке попытки: собран ли по текущему рецепту и его версия. */
  staticPreviews: Map<string, { fresh: boolean; version: string }>;
  /** Папка попытки каждого задания сборки и приёмки плана из опор: по ней снимок называет идущее задание. */
  staticJobs: Map<string, string>;
  subscribe(listener: () => void): () => void;
  revision(): number;
}
const models = new WeakMap<Api, PageModel>();

/** Параметры сборки из опор, как internal/effects.StaticParams. */
export const STATIC_STORY_SPECS: EffectParamSpec[] = [
  {
    name: 'threshold',
    title: 'Порог различия опор',
    min: 0,
    max: 0.5,
    default: 0.012,
    step: 0.001,
    hint: 'Насколько опора состояния должна отличаться от базовой, чтобы место считалось изменившимся. Меньше — подхватываются слабые отличия (свечение лампы), больше — только заметные.'
  },
  {
    name: 'dilate',
    title: 'Расширение области смены, пиксели',
    min: 0,
    max: 64,
    default: 14,
    step: 1,
    hint: 'На сколько расширить найденную область смены. Больше — смена захватывает края предметов целиком и не оставляет обрывков прежнего состояния.'
  },
  {
    name: 'feather',
    title: 'Растушёвка области смены, пиксели',
    min: 0,
    max: 64,
    default: 12,
    step: 1,
    hint: 'Мягкость границы области смены. Больше — граница незаметнее, меньше — резче.'
  },
  {
    name: 'transition',
    title: 'Переход при смене, кадры',
    min: 0,
    max: 30,
    default: 3,
    step: 1,
    hint: 'Длина перехода между состояниями. 0 — смена мгновенная, несколько кадров — короткое растворение.'
  },
  {
    name: 'push_in',
    title: 'Наезд (+) или отъезд (−) за план, доля',
    min: -0.3,
    max: 0.3,
    default: 0.03,
    step: 0.005,
    hint: 'Медленное движение камеры за план, чтобы кадр не выглядел фотографией: 0,03 — наезд на 3% к центру наезда, −0,05 — отъезд: план начинается приближенным на 5% и к концу раскрывается до всей опоры; 0 — кадр неподвижен. Шире опоры отъезд не раскроет, а сильное приближение (больше 0,1 по модулю) смягчает картинку.'
  },
  {
    name: 'push_end',
    title: 'Конец движения камеры, доля плана',
    min: 0.05,
    max: 1,
    default: 1,
    step: 0.01,
    hint: 'К какой доле плана наезд, отъезд или панорама заканчивается, дальше кадр стоит: 1 — движение идёт весь план, 0,25 — набирает всю силу за первую четверть. Меньше 1 — когда движение должно успеть до смены опоры, например до перехода в белый кадр.'
  },
  {
    name: 'center_x',
    title: 'Центр наезда по горизонтали',
    min: 0,
    max: 1,
    default: 0.5,
    step: 0.01,
    hint: 'К какой точке идёт наезд или от какой раскрывается отъезд, по горизонтали: 0 — левый край, 0,5 — центр, 1 — правый край.'
  },
  {
    name: 'center_y',
    title: 'Центр наезда по вертикали',
    min: 0,
    max: 1,
    default: 0.5,
    step: 0.01,
    hint: 'К какой точке идёт наезд или от какой раскрывается отъезд, по вертикали: 0 — верх, 0,5 — центр, 1 — низ.'
  },
  {
    name: 'pan_from',
    title: 'Панорама: начало, доля',
    min: 0,
    max: 1,
    default: 0.5,
    step: 0.01,
    hint: 'Где окно кадра стоит на широкой опоре в начале плана: 0 — у левого края (у опоры выше кадра — у верхнего), 1 — у правого (нижнего), 0,5 — по центру. Работает только у опоры шире или выше кадра 16:9, например у своей загруженной панорамы: у обычной опоры окну некуда ехать.'
  },
  {
    name: 'pan_to',
    title: 'Панорама: конец, доля',
    min: 0,
    max: 1,
    default: 0.5,
    step: 0.01,
    hint: 'Где окно кадра стоит, когда движение закончилось («Конец движения камеры»): кадр медленно проезжает по опоре от начала к концу. Равно началу — панорамы нет; 0 → 1 — проезд слева направо через всю опору.'
  }
];

export function productionPageOptions(options: ProductionPageModelOptions, route = '/project/production', workspaceWidth?: number): StoryOptions {
  return {
    shell: 'page',
    route,
    ...(workspaceWidth ? { workspaceWidth } : {}),
    app: options.offlineVideo
      ? { ...pageApp, online: false, aiAccess: { ...storyAccess, video: { ...storyAccess.video, available: false, message: 'Войдите в сервис видео.' } } }
      : pageApp,
    createApi: () => {
      const listeners = new Set<() => void>();
      const timers = new Map<ReturnType<typeof setTimeout>, () => void>();
      let version = 0;
      let disposed = false;
      const pickGuide = guidePicker();
      let failedAction = false;
      let failedFrameInstruction = false;
      let question = 0;
      // Расход планов: сводки из options.spend, правка в окне «Расход» меняет их и бейджи вида.
      const spends = createSpendModel(
        Object.fromEntries(
          options
            .shots()
            .map((shot) => [shot.id, options.spend?.(shot.id) ?? null] as const)
            .filter((item): item is readonly [string, ShotSpend] => item[1] !== null)
        )
      );
      const publish = (): void => {
        version++;
        listeners.forEach((listener) => listener());
      };
      const later = (ms: number, action: () => void, cancel = (): void => {}): ReturnType<typeof setTimeout> => {
        const timer = setTimeout(() => {
          timers.delete(timer);
          if (!disposed) action();
        }, ms);
        timers.set(timer, cancel);
        return timer;
      };
      const wait = (ms: number): Promise<void> => new Promise((resolve) => later(ms, resolve, resolve));
      let adviceRuns = 0;
      const shootingModels = new Map<string, string>();
      const reviewReason = options.scenarioReview ? 'Утвердите кастинг, части и планы на странице «Сценарий».' : null;
      const model: PageModel = {
        view: {
          shots: options.shots(),
          broken: options.broken?.() ?? [],
          problems: options.problems ?? (reviewReason ? [reviewReason] : []),
          tools: { providers: { test: true } }
        },
        jobs: [],
        staticBuilds: 0,
        staticRecipes: new Map(),
        staticPreviews: new Map(),
        staticJobs: new Map(),
        reads: 0,
        decisions: 0,
        selections: 0,
        accepts: 0,
        recuts: 0,
        recutOptions: null,
        takenFrames: [],
        submissions: 0,
        frameImports: 0,
        frameNotes: [],
        frameRuns: 0,
        discards: 0,
        frameRetries: 0,
        firstFrameRetries: 0,
        reviewStarts: 0,
        reviewCancels: 0,
        manualBuilds: 0,
        manualUploads: 0,
        manualReplacements: 0,
        ownVideos: 0,
        ownVideoGenerations: [],
        ownSaves: [],
        methodChanges: [],
        attemptStarts: [],
        lastStartParameters: '',
        edits: [],
        referenceActions: [],
        compositionChanges: [],
        compositionSaves: [],
        requestBuilds: [],
        openedPaths: [],
        subscribe(listener) {
          listeners.add(listener);
          return () => {
            listeners.delete(listener);
          };
        },
        revision: () => version
      };
      const checked = (project: string): void => {
        if (disposed || project !== PAGE_PROJECT) throw new Error('Проект истории изменился.');
      };
      const find = (project: string, dir: string): { shot: ShotProduction; pkg: PackageView } => {
        checked(project);
        for (const shot of model.view.shots) {
          const pkg = shot.packages.find((item) => item.dir === dir);
          if (pkg) return { shot, pkg };
        }
        throw new Error('Пакет не найден: обновите страницу.');
      };
      // Шаг «Сборка» плана из опор: опоры попытки, кадры смены по рецепту или по времени опор, предпросмотр.
      const staticView = (shot: ShotProduction, pkg: PackageView): StaticShotView => {
        const fps = 30;
        const frames = Math.round((shot.end - shot.start) * fps);
        const recipe = model.staticRecipes.get(pkg.dir);
        const states = pkg.keyframes.map((frame, index) => ({
          frame: frame.id,
          timeSeconds: frame.time_seconds,
          fromFrame: recipe?.from[index] ?? Math.round(frame.time_seconds * fps),
          dissolveFrames: recipe?.dissolve[index] ?? 0,
          path: frame.imagePath ?? '',
          approved: frame.approved
        }));
        const preview = model.staticPreviews.get(pkg.dir);
        return {
          shot: shot.id,
          fps,
          frames,
          states,
          params: { ...Object.fromEntries(STATIC_STORY_SPECS.map((spec) => [spec.name, spec.default])), ...recipe?.params },
          specs: STATIC_STORY_SPECS,
          problem:
            states.length < 1
              ? 'Нужна базовая опора K01: подготовьте описание.'
              : states.every((state) => state.approved)
                ? ''
                : 'Сначала утвердите все опоры: сборка берёт только утверждённые.',
          preview: preview ? { path: STORY_VIDEO_PATH, fresh: preview.fresh, version: preview.version } : null,
          saved: !!recipe,
          jobId: model.jobs.find((job) => job.status === 'running' && model.staticJobs.get(job.id) === pkg.dir)?.id ?? ''
        };
      };
      // Как хеш workflow в Go: токен есть у каждого пакета и меняется при любой записи.
      let writes = 0;
      const touch = (pkg: PackageView): void => {
        pkg.decisionToken = `workflow-${++writes}`;
      };
      for (const shot of model.view.shots) shot.packages.forEach(touch);
      const ask = (shot: ShotProduction, pkg: PackageView, pending: PackageView['pendingDecision']): void => {
        question++;
        pkg.pendingDecision = pending;
        touch(pkg);
        shot.attention = shot.packages.find((item) => item.pendingDecision)?.pendingDecision?.question ?? null;
      };
      // Отчёт принадлежит пакету, поэтому выбор другого плана или повторное открытие не сбрасывают его.
      const reviews = new Map<string, { view: VideoReviewView; runs: number; timer: ReturnType<typeof setTimeout> | null }>();
      const reviewEntry = (pkg: PackageView) => {
        let entry = reviews.get(pkg.dir);
        if (!entry) {
          entry = { view: { ...reviewView('idle'), frames: [], durationSeconds: null }, runs: 0, timer: null };
          reviews.set(pkg.dir, entry);
        }
        return entry;
      };
      const reviewRunning = (view: VideoReviewView): boolean => view.status === 'preparing' || view.status === 'running';
      const reviewSnapshot = (pkg: PackageView): VideoReviewView => {
        const entry = reviewEntry(pkg);
        const reason = options.ffmpegMissing
          ? videoReviewTexts.main.toolsMissing
          : pkg.request?.kind !== 'video' ||
              !['downloaded', 'edit_review', 'accepted'].includes(pkg.stage) ||
              pkg.request.downloads.length !== 1 ||
              !pkg.resultToken
            ? videoReviewTexts.main.videoRequired
            : !pkg.keyframes.some((frame) => frame.approved && frame.imagePath)
              ? videoReviewTexts.main.referencesRequired
              : [...reviews.values()].some(({ view }) => reviewRunning(view)) || model.jobs.some((job) => job.status === 'running')
                ? videoReviewTexts.main.busy
                : null;
        return structuredClone({ ...entry.view, canStart: !reason, reason });
      };
      const cancelReviewTimer = (entry: ReturnType<typeof reviewEntry>): void => {
        if (entry.timer !== null) {
          clearTimeout(entry.timer);
          timers.delete(entry.timer);
          entry.timer = null;
        }
      };
      // Попытки со способом «Вручную вне приложения» (productionWorkflow.setGenerationMethod).
      const manualMethods = new Set<string>();
      // Попытки с выключенной «Схемой композиции» (productionWorkflow.setComposition).
      const compositionOff = new Set<string>();
      // План опор своих описаний по папке попытки: опора без промпта создаётся только своим файлом.
      const ownFramePrompts = new Map<string, ProductionFramePrompt[]>();
      // Свой файл опоры становится предложением только на время между импортом и применением.
      const frameImports = new Map<string, ProductionProposal>();
      // Попытки с идущим заданием на опору (options.frameJob): задание не завершается, пока история открыта.
      const frameJobs = new Set<string>();
      const workflowSnapshot = (project: string, shot: string, packageDir: string | undefined) => {
        checked(project);
        const pkg = model.view.shots.flatMap((item) => item.packages).find((item) => item.dir === packageDir);
        // Как в Go: следующая опора доступна, пока к попытке нет открытого вопроса.
        const nextFrame = pkg && !pkg.pendingDecision ? (pkg.keyframes.find((frame) => !frame.approved && !frame.imagePath)?.id ?? null) : null;
        // Как в Go, пустой промпт своего описания запрещает только создание опоры.
        const framePrompts = (packageDir && ownFramePrompts.get(packageDir)) || [];
        const prompt = framePrompts.find((item) => item.id === nextFrame);
        const limit = pkg && options.composition && !compositionOff.has(pkg.dir) ? options.compositionLimit : options.frameLimit;
        const generateFrame = prompt && !prompt.prompt.trim() ? productionTexts.frameActions.noPrompt({ id: prompt.id }) : nextFrame ? (limit ?? null) : null;
        // Как Go: пакет ручной генерации собирается после утверждённого промпта и, у речевого плана, готового среза, один раз на попытку.
        const chosen = !!packageDir && manualMethods.has(packageDir);
        const manualReason = !pkg
          ? null
          : pkg.request
            ? 'Пакет для ручной генерации уже собран.'
            : chosen && !pkg.prompt?.approved
              ? 'Сначала утвердите видеопромпт.'
              : options.manual && !pkg.speech
                ? 'Сначала подготовьте WAV в блоке «Речь».'
                : null;
        const manual = !!options.manual || chosen;
        // Как Go: после утверждённых опор и промпта следующий шаг — запрос, его собирает приложение без агента.
        const bySheet = pkg?.generationMethod === 'sheet';
        const byReferences = pkg?.generationMethod === 'references';
        const byEdit = pkg?.generationMethod === 'edit';
        const refsApproved = !!pkg?.references?.length && pkg.references.every((reference) => reference.approved);
        const requestNext =
          !!pkg &&
          !manual &&
          !pkg.request &&
          !pkg.pendingDecision &&
          !!pkg.prompt?.approved &&
          (byEdit || bySheet ? true : byReferences ? refsApproved : pkg.keyframes.length > 0 && pkg.keyframes.every((frame) => frame.approved));
        // Как Go: референсы меняются после утверждения описания и до видеопромпта.
        const referencesEditable = byReferences && !pkg?.pendingDecision && !pkg?.prompt?.approved && !pkg?.request;
        const framesApproved = !!pkg?.keyframes.length && pkg.keyframes.every((frame) => frame.approved);
        // Как Go (StageFor): после утверждённых опор, референсов или у правки без вопроса следующий этап — видеопромпт;
        // у новой попытки с теми же опорами так ждёт утверждения перенесённый текст.
        const promptNext =
          (byReferences ? refsApproved : byEdit || bySheet || framesApproved) && !pkg?.pendingDecision && !pkg?.prompt?.approved && !pkg?.request;
        // Как Go: утверждённый видеопромпт дорабатывается агентом, пока запрос не отправлен, — и при вопросе об отправке
        // подготовленного запроса; до принятия предложения промпт и запрос остаются.
        const promptRevision =
          !!pkg?.prompt?.approved &&
          ['prompt_review', 'request_choice'].includes(pkg.stage) &&
          (!pkg.pendingDecision || (pkg.pendingDecision.stage === 'request_choice' && pkg.request?.attemptStatus === 'prepared'));
        // Как Go: правка недоступна, пока у плана идёт операция или ждёт вопрос; у комплекта без попытки — всегда доступна.
        const editReason = !pkg ? null : pkg.pendingDecision && pkg.pendingDecision.stage !== 'downloaded' ? 'Сначала ответьте на вопрос попытки.' : null;
        return workflowView({
          ...(options.references ? { referencesAvailable: true } : {}),
          ...(promptNext ? { nextStage: 'prompt' as const, canContinue: true } : {}),
          ...(bySheet ? { generationMethod: 'sheet' as const, sheet: pkg.sheet } : {}),
          ...(byReferences ? { generationMethod: 'references' as const, canEditReferences: referencesEditable } : {}),
          ...(byEdit ? { generationMethod: 'edit' as const, canRevise: !!pkg?.prompt && !pkg.request } : {}),
          ...(options.edit ? { editAvailable: true } : {}),
          ...(options.videoGuide && !pkg ? { externalEditAvailable: true } : {}),
          ...(promptRevision && !byEdit ? { canRevise: true, reviseStage: 'prompt' as const } : {}),
          ...(requestNext ? { nextStage: 'request' as const, canContinue: true } : {}),
          ...(manual ? { manual: true, canBuildManual: !!pkg && !manualReason, videoProvider: TEST_PROVIDER } : {}),
          ...(options.manual ? { singleFrame: true } : {}),
          ...(chosen ? { generationMethod: 'manual' as const } : {}),
          ...(options.composition && pkg
            ? { composition: storyComposition(!compositionOff.has(pkg.dir), options.composition !== 'missing' || model.compositionSaves.length > 0) }
            : {}),
          // У ручной генерации предела промпта нет: у формы сервиса свои правила.
          ...(options.promptMaxChars && !manual ? { promptMaxChars: options.promptMaxChars, videoProvider: TEST_PROVIDER } : {}),
          project: PAGE_PROJECT,
          shot,
          packageDir: packageDir ?? null,
          busy: !!options.receiving,
          canPrepare: !packageDir && !reviewReason,
          canGenerateFrames: !!nextFrame && !generateFrame,
          replaceFrame: pkg?.pendingDecision?.frame,
          nextFrame,
          framePrompts,
          proposal:
            (packageDir && frameImports.get(packageDir)) ||
            (packageDir && frameJobs.has(packageDir) ? workflowProposal('frames', { status: 'running', after: null }) : null),
          job: packageDir && frameJobs.has(packageDir) ? workflowAgentJob({ id: 'job-frames-1', task: `Создание опоры ${shot}` }) : null,
          reasons: packageDir
            ? {
                prepare: null,
                continue: requestNext || promptNext ? null : 'Сначала ответьте на вопрос пакета.',
                frames: nextFrame ? null : 'Сначала ответьте на вопрос пакета.',
                generateFrame,
                ...(manual ? { manual: manualReason } : {}),
                // Как Go: без режима правки причина тоже есть — в решении о результате кнопка выключена с ней.
                ...(options.edit
                  ? editReason
                    ? { edit: editReason }
                    : {}
                  : { edit: 'Правка видео недоступна: провайдер видео проекта не правит готовые ролики.' }),
                ...(byReferences && !referencesEditable
                  ? { references: 'Референсы меняются после утверждения описания и до видеопромпта; дальше — доработка описания или новая попытка.' }
                  : {})
              }
            : { ...workflowView().reasons, prepare: reviewReason },
          ...options.workflowView?.(shot, packageDir)
        });
      };
      const derived = createDerivedScenario({ ...options.derived, view: { project: PAGE_PROJECT, ...options.derived?.view } });
      // Фрагмент под музыку: задание tool и видео витрины; список заданий страницы остаётся своим.
      const fragment = fragmentModel();
      // После приёмки видео или сборки из опор подготовленные запросы по-прежнему ждут решения.
      const publishKit = (shot: ShotProduction, video: string): void => {
        const packages = shot.packages.filter((item) => item.request?.attemptStatus === 'prepared');
        const waiting = packages.find((item) => item.pendingDecision);
        Object.assign(shot, {
          state: 'completed',
          stageLabel: 'Принят',
          attention: waiting?.pendingDecision?.question ?? null,
          attentionDir: waiting?.dir,
          packages,
          asset: { dir: `${PAGE_PROJECT}/assets/shots/${shot.id}`, video, original: STORY_VIDEO_PATH }
        } satisfies Partial<ShotProduction>);
        publish();
      };
      // Как Go: другие попытки плана с оплаченной генерацией или загруженным видео, сумма — списание попытки.
      const cleanupFor = (shot: string, dir: string) =>
        (model.view.shots.find((item) => item.id === shot)?.packages ?? [])
          .filter(
            (item) =>
              item.dir !== dir &&
              item.request?.attemptStatus !== 'prepared' &&
              (item.request?.generationId || item.request?.creditsConsumed != null || item.request?.manualGeneration)
          )
          .map((item) => ({
            dir: item.dir,
            relative: item.relative,
            paidVideo: !item.request?.manualGeneration,
            uploadedVideo: !!item.request?.manualGeneration,
            paidImages: 0,
            totals:
              item.request?.creditsConsumed != null ? [{ provider: item.request.provider ?? null, unit: 'credits', amount: item.request.creditsConsumed }] : [],
            unknown: item.request?.creditsConsumed == null
          }));
      const session = createStoryApi({
        sheets: sheetStoryApi(),
        animatic: fragment.overrides.animatic,
        // Имена сущностей на карточках референсов берутся из кастинга проекта.
        ...(options.references || options.edit || options.videoGuide
          ? {
              cast: {
                view: async () => ({
                  cast: {
                    schema_version: 1 as const,
                    entities: [
                      {
                        id: 'hero',
                        kind: 'character',
                        name: 'Фёдор',
                        short_name: 'Фёдор',
                        role: '',
                        appearance: '',
                        images: options.edit || options.videoGuide ? ['source/hero.png'] : [],
                        initial_state: {}
                      },
                      {
                        id: 'friend',
                        kind: 'character',
                        name: 'Игорь',
                        short_name: 'Игорь',
                        role: '',
                        appearance: '',
                        images: options.edit ? ['source/friend.png'] : [],
                        initial_state: {}
                      },
                      { id: 'gate', kind: 'location', name: 'Старые ворота', short_name: 'Ворота', role: '', appearance: '', images: [], initial_state: {} }
                    ],
                    properties: {}
                  },
                  manifest: null,
                  imagePaths: (options.edit || options.videoGuide
                    ? { 'source/hero.png': `${STORY_IMAGE_PATH}?cast=hero`, 'source/friend.png': `${STORY_IMAGE_PATH}?cast=friend` }
                    : {}) as Record<string, string>,
                  problems: []
                })
              }
            }
          : {}),
        ...(options.savedLooks
          ? { savedLooks: createSavedLooksModel(options.savedLooks, () => (options.savedLooks?.heroes ?? []).map((hero) => hero.code)) }
          : {}),
        ...(options.shooting ? { agents: { cancel: async (id: string) => workflowAgentJob({ id, status: 'cancelled' }) } } : {}),
        production: {
          acceptedKit: async (_project, shot) => {
            const kit = options.acceptedKit?.(shot);
            return kit ? structuredClone({ ...kit, version: model.view.shots.find((item) => item.id === shot)?.asset?.version }) : null;
          },
          kitMedia: async (_project, shot) => options.kitMedia?.(shot) ?? null,
          // Своё видео с телефона: другой кадр и частота, окно приёмки предлагает только участок.
          resultMedia: async (_project, dir) =>
            model.view.shots.flatMap((item) => item.packages).find((item) => item.dir === dir)?.request?.ownVideo
              ? { seconds: 4, width: 1080, height: 1920, frameRate: '30000/1001' }
              : (options.resultMedia ?? null),
          acceptCleanup: async (_project, shot, dir) => cleanupFor(shot, dir),
          spend: async (_project, shot) => spends.spend(shot),
          projectSpend: async () => spends.project(),
          setSpendAmount: async (_project, ref, amount, unit) => {
            spends.setAmount(ref, amount, unit);
            publish();
          },
          priceAccepted: async (_project, shot, amount, unit) => {
            spends.priceAccepted(shot, amount, unit);
            publish();
          },
          addKeyframeNote: async (project, dir, frame, note, scope) => {
            const { pkg } = find(project, dir);
            if (options.failFirstFrameInstruction && !failedFrameInstruction) {
              failedFrameInstruction = true;
              throw new Error('Не удалось сохранить указание к опоре.');
            }
            pkg.keyframeNotes = [...pkg.keyframeNotes, { id: pkg.keyframeNotes.length + 1, frame, note, scope, active: true }];
            model.frameNotes = [...model.frameNotes, `${frame}/${scope}: ${note}`];
            publish();
          },
          // Как Go: принятое видео остаётся в силе только при изменении постановки самого плана.
          keepAcceptedForScene: async (project, shotId) => {
            checked(project);
            const shot = model.view.shots.find((item) => item.id === shotId);
            if (!shot || shot.state !== 'stale' || shot.staleCode !== 'scene_changed')
              throw new Error('Принятое видео плана уже соответствует постановке или устарело по другой причине: обновите страницу.');
            Object.assign(shot, { state: 'completed', stageLabel: 'Готово', staleReason: null, staleCode: undefined });
            publish();
          },
          quote: async (project, dir, sha, decisionToken) => {
            const { pkg } = find(project, dir);
            if (!pkg.request || pkg.request.sha256 !== sha || pkg.decisionToken !== decisionToken) throw new Error('Запрос изменился.');
            return deliveryQuote(pkg, { priceInfo: 'По таблице от 29.11.2026.' });
          },
          submit: async () => {
            model.submissions++;
            publish();
            throw new Error('Платная отправка не входит в сценарий проверки видео.');
          },
          view: async (project) => {
            checked(project);
            model.reads++;
            publish();
            if (options.firstRead === 'delayed' && model.reads === 1) await wait(1500);
            if ((options.firstRead === 'failed' && model.reads === 1) || options.failReads?.includes(model.reads)) throw new Error(PAGE_READ_ERROR);
            // Бейдж расхода Go кладёт в вид; модель расхода — отдельно, как журнал.
            return structuredClone({
              ...model.view,
              shots: model.view.shots.map((shot) => ({ ...shot, spend: shot.derivedFrom ? null : spends.badge(shot.id) }))
            });
          },
          decide: async (project, dir, verdict, note, decisionToken) => {
            const { shot, pkg } = find(project, dir);
            // Как shot_workflow decide: без открытого вопроса ответ относится к этапу попытки — так утверждается
            // перенесённый видеопромпт новой попытки с теми же опорами.
            const pending = pkg.pendingDecision ?? { stage: pkg.stage, question: '', options: [verdict], asked_at: DATE };
            if (!pending.options.includes(verdict)) throw new Error('Этот ответ отсутствует в показанном вопросе.');
            if (decisionToken && decisionToken !== pkg.decisionToken) throw new Error(productionTexts.main.package.decisionMaterialsChanged);
            if (!decisionToken) throw new Error(productionTexts.main.package.refreshQuestion);
            model.decisions++;
            publish();
            if (options.failFirstAction && !failedAction) {
              failedAction = true;
              throw new Error(PAGE_ACTION_ERROR);
            }
            // Оба ответа закрывают вопрос. Окно приёмки или повтора открывает сама страница.
            if (pending.stage === 'downloaded' && (verdict === 'retry' || verdict === 'accept')) {
              pkg.decision = { stage: pending.stage, verdict, note, at: DATE };
              ask(shot, pkg, null);
              publish();
              return;
            }
            // Как Go: принятое описание переводит попытку к опорам, первая из них становится следующей.
            // Как approve-prompt: утверждённый промпт ведёт к запросу; предел провайдера Go проверяет и здесь, кроме ручной попытки.
            if (pending.stage === 'prompt_review' && verdict === 'approve' && pkg.prompt) {
              // Как decide без варианта: утверждается и уходит в запрос оригинал, перевод только для чтения.
              const variants = pkg.prompt.variants;
              const selected = 'original' as const;
              const text = variants ? variants.original : pkg.prompt.text;
              if (options.promptMaxChars && !manualMethods.has(pkg.dir) && Array.from(text).length > options.promptMaxChars)
                throw new Error('Промпт длиннее предела провайдера: верните его на доработку.');
              pkg.decision = { stage: pending.stage, verdict, note, at: DATE };
              const path = pkg.prompt.path.replace(/video-prompt\.ru\.txt$/, 'video-prompt.txt');
              pkg.prompt = { ...pkg.prompt, approved: true, path, text, ...(variants ? { variants: { ...variants, selected } } : {}) };
              ask(shot, pkg, null);
              pkg.stageLabel = 'Видеопромпт утверждён';
              shot.stageLabel = pkg.stageLabel;
              publish();
              return;
            }
            if (pending.stage === 'description_review' && verdict === 'approve') {
              pkg.decision = { stage: pending.stage, verdict, note, at: DATE };
              pkg.stage = pkg.sheet ? 'description_review' : 'keyframes_review';
              ask(shot, pkg, null);
              pkg.stageLabel = 'Описание утверждено';
              shot.stageLabel = pkg.stageLabel;
              publish();
              return;
            }
            const frame = pending.frame;
            // Модель записывает только ответы об описании и опорах; прочие переходы показаны историями своих блоков.
            if (!frame || (verdict !== 'approve' && verdict !== 'revise')) throw new Error(`Ответ «${verdict}» на этой странице витрины не моделируется.`);
            pkg.decision = { stage: pending.stage, verdict, note, at: DATE };
            if (verdict === 'approve') pkg.keyframes = pkg.keyframes.map((item) => (item.id === frame ? { ...item, approved: true } : item));
            const next = verdict === 'approve' ? pkg.keyframes.find((item) => !item.approved && item.imagePath) : undefined;
            ask(shot, pkg, next ? keyframeQuestion(next.id, question + 1) : null);
            pkg.stageLabel = next ? 'Опоры на согласовании' : verdict === 'approve' ? 'Опоры утверждены' : 'Опора возвращена на доработку';
            shot.stageLabel = pkg.stageLabel;
            publish();
          },
          selectImage: async (project, dir, index, token) => {
            const { shot, pkg } = find(project, dir);
            const path = pkg.request?.downloads[index];
            const frame = pkg.request?.frameId;
            if (pkg.stage !== 'image_downloaded' || pkg.pendingDecision || !pkg.resultToken || token !== pkg.resultToken || !path || !frame)
              throw new Error('Выбранный оригинал не подтверждён: обновите пакет.');
            model.selections++;
            // Оригинал становится только кандидатом: утверждение задаётся отдельным вопросом об опоре.
            pkg.stage = 'keyframes_review';
            pkg.stageLabel = 'Опоры на согласовании';
            // Оригиналы остаются в пакете, поэтому токен результата сохраняется; меняется только токен решения.
            pkg.keyframes = pkg.keyframes.map((item) => (item.id === frame ? { ...item, imagePath: path, approved: false } : item));
            ask(shot, pkg, keyframeQuestion(frame, question + 1));
            shot.stageLabel = pkg.stageLabel;
            publish();
          },
          // Как internal/staticshot: моменты смены по времени опор, пока рецепт не сохранён; предпросмотр
          // устаревает при сохранении нового рецепта; приёмка — заданием, только свежего предпросмотра.
          staticShot: async (project, dir) => {
            const { shot, pkg } = find(project, dir);
            return structuredClone(staticView(shot, pkg));
          },
          saveStaticRecipe: async (project, dir, recipe) => {
            const { shot, pkg } = find(project, dir);
            if (recipe.states.map((state) => state.frame).join() !== pkg.keyframes.map((frame) => frame.id).join())
              throw new Error('Рецепт сборки относится к другим опорам: обновите страницу.');
            model.staticRecipes.set(dir, {
              from: recipe.states.map((state) => state.from_frame),
              dissolve: recipe.states.map((state) => state.dissolve_frames ?? 0),
              params: { ...recipe.params }
            });
            const preview = model.staticPreviews.get(dir);
            if (preview) model.staticPreviews.set(dir, { ...preview, fresh: false });
            publish();
            return structuredClone(staticView(shot, pkg));
          },
          buildStatic: async (project, dir) => {
            const { shot } = find(project, dir);
            if (model.jobs.some((job) => job.status === 'running')) throw new Error('Пакет занят: дождитесь окончания операции.');
            model.staticBuilds++;
            const job = deliveryJob('tool', {
              id: `static-${shot.id}-${model.staticBuilds}`,
              project: PAGE_PROJECT,
              title: `Сборка ${shot.id}`,
              startedAt: DATE
            });
            model.jobs = [...model.jobs, job];
            model.staticJobs.set(job.id, dir);
            publish();
            later(PAGE_ACCEPT_MS, () => {
              model.jobs = model.jobs.map((item) => (item.id === job.id ? { ...item, status: 'done', code: 0, finishedAt: DATE } : item));
              model.staticPreviews.set(dir, { fresh: true, version: `build-${model.staticBuilds}` });
              publish();
            });
            return structuredClone(job);
          },
          acceptStatic: async (project, shotId, dir, replace, expected) => {
            const { shot } = find(project, dir);
            if (shot.id !== shotId) throw new Error('Попытка относится к другому плану.');
            if (JSON.stringify(expected) !== JSON.stringify(cleanupFor(shotId, dir))) throw new Error('Список удаляемых попыток изменился.');
            if (!model.staticPreviews.get(dir)?.fresh) throw new Error('Сначала соберите предпросмотр по текущим опорам и параметрам.');
            if (shot.asset && !replace) throw new Error('Подтвердите замену принятого видео.');
            model.accepts++;
            const job = deliveryJob('accept', {
              id: `accept-${shot.id}-${model.accepts}`,
              project: PAGE_PROJECT,
              title: `Приёмка ${shot.id}`,
              startedAt: DATE
            });
            model.jobs = [...model.jobs, job];
            model.staticJobs.set(job.id, dir);
            publish();
            later(PAGE_ACCEPT_MS, () => {
              model.jobs = model.jobs.map((item) => (item.id === job.id ? { ...item, status: 'done', code: 0, finishedAt: DATE } : item));
              publishKit(shot, STORY_VIDEO_PATH);
            });
            return structuredClone(job);
          },
          accept: async (project, shotId, dir, acceptOptions) => {
            const { shot, pkg } = find(project, dir);
            if (shot.id !== shotId || !pkg.resultToken || acceptOptions.expectedResultToken !== pkg.resultToken)
              throw new Error('Показанный результат изменился: откройте приёмку заново.');
            if (shot.asset && !acceptOptions.replaceExisting) throw new Error('Отметьте замену принятого комплекта.');
            assertDeliveryAcceptOptions(acceptOptions);
            if (model.jobs.some((job) => job.status === 'running')) throw new Error('Приёмка уже выполняется.');
            model.accepts++;
            const job = deliveryJob('accept', {
              id: `accept-${shot.id}-${model.accepts}`,
              project: PAGE_PROJECT,
              title: `Приёмка ${shot.id}`,
              startedAt: DATE
            });
            model.jobs = [...model.jobs, job];
            publish();
            later(PAGE_ACCEPT_MS, () => {
              if (options.failFirstAcceptance && model.accepts === 1) {
                model.jobs = model.jobs.map((item) =>
                  item.id === job.id ? { ...item, status: 'failed', code: 1, finishedAt: DATE, error: 'Не удалось опубликовать комплект.' } : item
                );
                publish();
                return;
              }
              model.jobs = model.jobs.map((item) => (item.id === job.id ? { ...item, status: 'done', code: 0, finishedAt: DATE } : item));
              publishKit(shot, '/mock/story-derived-source-150.mp4');
            });
            return structuredClone(job);
          },
          // Как Go: кадр принятого видео по номеру в пределах числа кадров — в папку загрузок под именем проекта.
          takeFrame: async (project, shotId, frame) => {
            const shot = model.view.shots.find((item) => item.id === shotId);
            const edit = shot?.asset?.edit;
            if (!edit) throw new Error(`Комплект плана ${shotId} повреждён: нет принятого монтажа accepted_edit.`);
            if (!Number.isInteger(frame) || frame < 0 || frame >= edit.frames) throw new Error(`Кадра ${frame} в принятом видео нет: кадров ${edit.frames}.`);
            model.takenFrames.push(`${shotId}:${frame}`);
            publish();
            const folder = `/mock/Загрузки/${project.split('/').at(-1)}`;
            return { path: `${folder}/${shotId}-кадр-${String(frame).padStart(4, '0')}.png`, folder, frame };
          },
          // Как Go: предпросмотр нового участка проверяет границы и отдаёт ролик витрины ровно в окно плана.
          recutPreview: async (_project, shotId, recutOptions) => {
            const shot = model.view.shots.find((item) => item.id === shotId);
            if (!shot?.asset?.original) throw new Error('У плана нет принятого комплекта с оригиналом: обновите страницу.');
            assertDeliveryAcceptOptions(recutOptions);
            return { path: STORY_VIDEO_PATH, frames: Math.round((shot.end - shot.start) * 30), audio: true, lines: [], lyricProblem: null };
          },
          // Новый участок: задание, после done — рецепт участка комплекта по переданным границам.
          recut: async (_project, shotId, recutOptions) => {
            const shot = model.view.shots.find((item) => item.id === shotId);
            if (!shot?.asset) throw new Error('У плана нет принятого комплекта с оригиналом: обновите страницу.');
            assertDeliveryAcceptOptions(recutOptions);
            if (model.jobs.some((job) => job.status === 'running')) throw new Error('У плана уже идёт задание: дождитесь его завершения.');
            model.recuts++;
            model.recutOptions = { ...recutOptions };
            const job = deliveryJob('accept', { id: `recut-${shot.id}-${model.recuts}`, project: PAGE_PROJECT, title: `Участок ${shot.id}`, startedAt: DATE });
            model.jobs = [...model.jobs, job];
            publish();
            later(PAGE_ACCEPT_MS, () => {
              if (options.failRecut) {
                model.jobs = model.jobs.map((item) =>
                  item.id === job.id
                    ? { ...item, status: 'failed', error: 'Не удалось опубликовать новый участок. Прежний комплект сохранён.', code: 1, finishedAt: DATE }
                    : item
                );
                publish();
                return;
              }
              model.jobs = model.jobs.map((item) => (item.id === job.id ? { ...item, status: 'done', code: 0, finishedAt: DATE } : item));
              const edit = shot.asset?.edit;
              if (shot.asset && edit) {
                shot.asset = {
                  ...shot.asset,
                  version: `accepted-recut-${model.recuts}`,
                  edit: {
                    ...edit,
                    sourceInterval: [recutOptions.cutStart ?? 0, recutOptions.cutEnd ?? 0],
                    speed: recutOptions.speed ?? '1',
                    holdFirst: (recutOptions.holdFirst ?? 0) / 30,
                    holdLast: (recutOptions.holdLast ?? 0) / 30
                  }
                };
              }
              publish();
            });
            return structuredClone(job);
          },
          // Загрузка видео ручной генерации: оригинал и сведения записываются сразу, затем вопрос о результате.
          // Как Go: замена загруженного вручную видео до приёмки снимает прежнее и загружает новое тем же путём.
          replaceManual: async (project, dir, video) => {
            const { pkg } = find(project, dir);
            if (pkg.request?.mode !== 'manual' || !pkg.request.manualResult || pkg.stage === 'accepted')
              throw new Error('Заменить можно только видео, загруженное вручную и ещё не принятое.');
            pkg.request = { ...pkg.request, attemptStatus: 'manual_pending', manualResult: false, downloads: [], manualGeneration: undefined };
            // Как Go: сводка прежнего видео удаляется и собирается заново под тем же именем.
            pkg.preview = [];
            model.manualReplacements++;
            // Как при чтении latest.json после замены оригинала, отчёт остаётся доступен для сравнения.
            const review = reviews.get(dir);
            if (review?.view.report) review.view.stale = true;
            return session.api.production.attachManual(project, dir, video);
          },
          // Файл из истории завершает исходную попытку. Решение о приёмке остаётся открытым.
          attachResult: async (project, dir, files) => {
            const { shot, pkg } = find(project, dir);
            const request = pkg.request;
            if (request?.attemptStatus !== 'submission_unknown' || request.generationId || files.length !== 1 || files[0] !== STORY_VIDEO_PATH)
              throw new Error('Ожидался файл из истории заказа без ID.');
            const result = deliveryPackage();
            pkg.request = { ...request, attemptStatus: 'downloaded', manualResult: true, downloads: files };
            pkg.stage = result.stage;
            pkg.stageLabel = result.stageLabel;
            shot.stageLabel = result.stageLabel;
            pkg.resultToken = result.resultToken;
            ask(shot, pkg, result.pendingDecision);
            publish();
            return deliveryJob('submit', { project, status: 'done', code: 0, finishedAt: DATE });
          },
          attachManual: async (project, dir, video) => {
            const { shot, pkg } = find(project, dir);
            if (pkg.request?.mode !== 'manual' || pkg.request.attemptStatus !== 'manual_pending') throw new Error('Пакет ручной генерации не ждёт видео.');
            if (!video.source.trim()) throw new Error('Укажите источник видео.');
            model.manualUploads++;
            pkg.request = {
              ...pkg.request,
              attemptStatus: 'downloaded',
              manualResult: true,
              downloads: [video.file],
              manualGeneration: {
                source: video.source,
                original_name: video.file.split('/').pop() ?? video.file,
                attached_at: DATE,
                cost: video.costAmount === null || !video.costUnit ? null : { amount: video.costAmount, unit: video.costUnit },
                description: video.note || null
              }
            };
            pkg.stage = 'downloaded';
            pkg.stageLabel = 'Результат получен';
            pkg.resultToken = `manual-result-${model.manualUploads}`;
            // Сводка нового видео лежит под прежним именем: адрес различается только токеном результата.
            pkg.preview = [STORY_IMAGE_PATH];
            ask(shot, pkg, {
              stage: 'downloaded',
              question: 'Принять полученный результат?',
              options: ['accept', 'retry', 'review', 'revise'],
              asked_at: DATE
            });
            shot.stageLabel = pkg.stageLabel;
            publish();
            return deliveryJob('submit', { id: `manual-${shot.id}-${model.manualUploads}`, project: PAGE_PROJECT, status: 'done', code: 0, finishedAt: DATE });
          },
          // Как Go: своё видео — новая попытка без описания и опор попытки; входы генерации и промпт, если их указали, попадают
          // в пакет. Вопрос о результате тот же, что после загрузки.
          attachOwnVideo: async (project, shotId, video, generation) => {
            checked(project);
            const shot = model.view.shots.find((item) => item.id === shotId);
            if (!shot) throw new Error('План не найден.');
            if (!/\.mp4$/i.test(video.file)) throw new Error(OWN_VIDEO_FORMAT_ERROR);
            if (!video.source.trim()) throw new Error('Укажите источник видео.');
            if (reviewReason) throw new Error(reviewReason);
            model.ownVideos++;
            model.ownVideoGenerations.push(
              [
                generation.editSource ? `edit_source:${generation.editSource.split('/').pop()}` : '',
                generation.inputs.map((input) => `${input.role}:${input.file.split('/').pop()}`).join(', '),
                generation.prompt ? 'промпт' : ''
              ]
                .filter(Boolean)
                .join(' + ') || 'нет'
            );
            const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
            const dir = `${PAGE_PROJECT}/${relative}`;
            const pkg = keyframePackage({
              dir,
              relative,
              shot: shot.id,
              stage: 'downloaded',
              stageLabel: 'Результат получен',
              keyframes: [],
              keyframeNotes: [],
              pendingDecision: null,
              timing: { frames: Math.round((shot.end - shot.start) * 30), window_seconds: shot.end - shot.start, request_seconds: null },
              resultToken: `own-video-${model.ownVideos}`,
              request: {
                dir: `${dir}/request-01`,
                kind: 'video',
                provider: 'manual',
                mode: 'manual',
                ownVideo: true,
                sha256: 'c'.repeat(64),
                model: '',
                parameters: {},
                inputs: generation.inputs.map((input) => ({ slot: 'image', role: input.role, path: input.file, imagePath: input.file })),
                attemptStatus: 'downloaded',
                promptText: generation.prompt,
                generationId: null,
                manualResult: true,
                creditsConsumed: null,
                downloads: [video.file],
                manualGeneration: {
                  source: video.source,
                  original_name: video.file.split('/').pop() ?? video.file,
                  attached_at: DATE,
                  cost: video.costAmount === null || !video.costUnit ? null : { amount: video.costAmount, unit: video.costUnit },
                  description: video.note || null
                }
              }
            });
            shot.packages = [...shot.packages, pkg];
            shot.state = 'progress';
            ask(shot, pkg, {
              stage: 'downloaded',
              question: 'Принять полученный результат?',
              options: ['accept', 'retry', 'review', 'revise'],
              asked_at: DATE
            });
            shot.stageLabel = pkg.stageLabel;
            publish();
            const job = deliveryJob('submit', {
              id: `own-video-${shot.id}-${model.ownVideos}`,
              project: PAGE_PROJECT,
              status: 'done',
              code: 0,
              finishedAt: DATE
            });
            if (options.ownVideoMs) {
              // Папка уже видна, но байты результата появятся только после завершения фонового копирования.
              const resultToken = pkg.resultToken;
              pkg.resultToken = undefined;
              pkg.request!.attemptStatus = 'downloading';
              Object.assign(job, { status: 'running', code: null, finishedAt: null });
              model.jobs.push(job);
              later(options.ownVideoMs, () => {
                pkg.resultToken = resultToken;
                pkg.request!.attemptStatus = 'downloaded';
                Object.assign(job, { status: 'done', code: 0, finishedAt: DATE });
                publish();
              });
            }
            return { packageDir: dir, job: structuredClone(job) };
          },
          // Повтор создаёт подготовленную попытку; платная отправка в эту модель не входит.
          regenerate: async (project, shotId, packageDir) => {
            checked(project);
            const shot = model.view.shots.find((item) => item.id === shotId);
            // В сценариях повтора запросы расположены от последнего подготовленного к первому.
            const source = shot?.packages.find((pkg) => (packageDir ? pkg.dir === packageDir : pkg.request?.kind === 'video'));
            if (!shot || !source?.request) throw new Error('Нет сохранённого запроса для повтора.');
            const dir = `${PAGE_PROJECT}/plan/batches/${shotId}-attempt-${String(shot.packages.length + 1).padStart(2, '0')}`;
            const job = deliveryJob('regenerate', { id: `retry-${model.jobs.length + 1}`, project, title: `Подготовка повтора ${shotId}` });
            model.jobs.push(job);
            later(options.regenerateMs ?? 800, () => {
              const pkg = structuredClone(source);
              Object.assign(pkg, {
                dir,
                relative: dir.slice(PAGE_PROJECT.length + 1),
                retryOf: source.relative,
                resultToken: undefined,
                decision: null,
                stage: 'request_choice',
                stageLabel: 'Запрос готов'
              });
              Object.assign(pkg.request!, { dir: `${dir}/request`, attemptStatus: 'prepared', generationId: null, creditsConsumed: null, downloads: [] });
              for (const input of pkg.request!.inputs) input.imagePath = `${pkg.request!.dir}/${input.path}`;
              shot.packages.unshift(pkg);
              ask(shot, pkg, {
                stage: 'request_choice',
                question: 'Отправить запрос?',
                options: ['send', 'revise'],
                asked_at: DATE
              });
              Object.assign(job, { status: 'done', code: 0, finishedAt: DATE, log: JSON.stringify({ package: dir }) });
              publish();
            });
            publish();
            return structuredClone(job);
          },
          discardAttempt: async (project, dir) => {
            checked(project);
            const broken = model.view.broken.findIndex((item) => item.dir === dir);
            if (broken !== -1) {
              model.view.broken.splice(broken, 1);
              publish();
              return;
            }
            const { shot, pkg } = find(project, dir);
            shot.packages = shot.packages.filter((item) => item !== pkg);
            shot.attention = shot.packages.find((item) => item.pendingDecision)?.pendingDecision?.question ?? null;
            model.discards++;
            publish();
          }
        },
        videoReview: {
          view: async (project, dir) => reviewSnapshot(find(project, dir).pkg),
          start: async (project, dir) => {
            const { pkg } = find(project, dir);
            const snapshot = reviewSnapshot(pkg);
            if (!snapshot.canStart) throw new Error(snapshot.reason ?? videoReviewTexts.main.busy);
            const entry = reviewEntry(pkg);
            entry.runs++;
            model.reviewStarts++;
            entry.view = { ...reviewView('preparing'), report: null, frames: [], durationSeconds: null, canStart: false };
            publish();
            // Таймеры принадлежат сессии истории и отменяются вместе с анализом; настоящий API не используется.
            entry.timer = later(200, () => {
              entry.view = { ...entry.view, status: 'running' };
              entry.timer = later(options.videoReview?.runMs ?? 1800, () => {
                entry.timer = null;
                entry.view = reviewView(options.videoReview?.failFirstRun && entry.runs === 1 ? 'failed' : 'completed');
                if (entry.view.status === 'failed') entry.view.error = PAGE_REVIEW_ERROR;
                if (entry.view.report) entry.view.report.summary = `${pkg.shot}: ${entry.view.report.summary}`;
                publish();
              });
              publish();
            });
            return reviewSnapshot(pkg);
          },
          cancel: async (project, dir) => {
            const { pkg } = find(project, dir);
            const entry = reviewEntry(pkg);
            if (reviewRunning(entry.view)) {
              cancelReviewTimer(entry);
              entry.view = { ...entry.view, status: 'cancelled', error: videoReviewTexts.main.cancelled };
              model.reviewCancels++;
              publish();
            }
            return reviewSnapshot(pkg);
          }
        },
        jobs: {
          list: async () => structuredClone(model.jobs),
          // Задания страницы (приёмка, сборка) отвечает модель, остальные — модель фрагмента.
          get: async (id) => structuredClone(model.jobs.find((job) => job.id === id) ?? (await fragment.overrides.jobs.get(id)))
        },
        productionWorkflow: {
          // Подготовка агентом показана отдельной группой историй; здесь есть только свой файл опоры, идущий мимо агента.
          view: async (project, shot, packageDir) => workflowSnapshot(project, shot, packageDir),
          // Запуск агента здесь не моделируется: фиксируется только действие и способ новой попытки, как их принял бы Go.
          start: async (input) => {
            model.attemptStarts = [...model.attemptStarts, `${input.action}:${input.method ?? 'по умолчанию'}`];
            const { action, note, stage, keyframes, looks, method, sheet, shootingModel } = input;
            model.lastStartParameters = JSON.stringify({ action, note, stage, keyframes, looks, method, sheet, shootingModel });
            publish();
            return workflowSnapshot(input.project, input.shot, input.packageDir);
          },
          shootingChoices: async (project) => {
            checked(project);
            return { options: structuredClone(options.shooting?.options ?? []), reason: '' };
          },
          startShootingAdvice: async (project) => {
            checked(project);
            if (!options.shooting) throw new Error('В истории не задан ответ агента.');
            adviceRuns++;
            return { jobId: `shooting-${adviceRuns}`, status: 'running', message: '', report: null };
          },
          shootingAdvice: async (project, _shot, jobId) => {
            checked(project);
            if (!options.shooting) throw new Error('В истории не задан ответ агента.');
            if (options.shooting.holdFirst && jobId === 'shooting-1') return { jobId, status: 'running', message: '', report: null };
            return { jobId, status: 'ready', message: '', report: structuredClone(options.shooting.report) };
          },
          // Как Go: пределы режима правки и исходники — оригинал попытки или оригинал с принятым участком и принятый ролик комплекта.
          editOptions: async (project, _shot, dir) => {
            checked(project);
            if (!options.edit) throw new Error('Правка видео недоступна: провайдер видео проекта не правит готовые ролики.');
            return structuredClone(storyEditOptions(!dir, options.edit.maxInputs, options.savedLooks?.heroes));
          },
          externalEditOptions: async (project, _shot, path) => {
            checked(project);
            if (!options.videoGuide) throw new Error('Внешний эталон недоступен.');
            return storyVideoGuideOptions(path);
          },
          createEdit: async (input) => {
            // Долгая локальная подготовка отвечает тем же видом после завершения; окно ждёт фактический итог.
            if (options.edit?.runMs) await wait(options.edit.runMs);
            const { shot } = (() => {
              checked(input.project);
              const found = model.view.shots.find((item) => item.id === input.shot);
              if (!found) throw new Error('План не найден: обновите страницу.');
              return { shot: found };
            })();
            const external = !!input.externalPath;
            const guide = input.externalPath ? storyVideoGuideOptions(input.externalPath) : null;
            const limits = guide
              ? {
                  minSeconds: input.motionDirection ? guide.motion!.minSeconds : guide.replace!.minSeconds,
                  maxSeconds:
                    input.motionDirection === 'image_direction'
                      ? (guide.motion!.imageDirectionMaxSeconds ?? guide.motion!.maxSeconds)
                      : input.motionDirection === 'motion_direction'
                        ? guide.motion!.maxSeconds
                        : guide.replace!.maxSeconds,
                  maxInputs: 1
                }
              : storyEditOptions(!input.packageDir, options.edit?.maxInputs);
            const length = input.end - input.start;
            if (guide && (input.start < 0 || input.end > guide.source.seconds || Math.abs(length - guide.windowSeconds) > 1e-6))
              throw new Error('Участок видео-эталона должен совпадать с длительностью плана.');
            if (length < limits.minSeconds || length > limits.maxSeconds)
              throw new Error(`Участок исходного видео должен быть от ${limits.minSeconds} до ${limits.maxSeconds} с, а выбрано ${length.toFixed(1)} с.`);
            if (input.images.length + input.looks.length > limits.maxInputs)
              throw new Error(`Режим правки принимает не больше ${limits.maxInputs} картинок и образов вместе.`);
            if (external && (input.images.length !== 1 || input.looks.length)) throw new Error('Выберите одно фото для видео-эталона.');
            if (!external && !input.packageDir && !input.video) throw new Error('Выберите, какое видео исправлять: участок оригинала или принятый ролик.');
            const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
            const created = editPackage({
              dir: `${PAGE_PROJECT}/${relative}`,
              relative,
              shot: shot.id,
              ...(external ? { stageLabel: 'Видео-эталон выбран: ждёт видеопромпт' } : {}),
              references: input.images.map((image, index) => ({
                id: `R0${index + 1}`,
                role: 'entity' as const,
                entity: image.entity ?? null,
                source: image.path,
                imagePath: `${STORY_IMAGE_PATH}?edit=${index + 1}`,
                version: `sha-edit-${index + 1}`,
                approved: true
              })),
              edit: {
                from: external ? 'external' : input.packageDir ? 'attempt' : 'kit',
                package: input.packageDir ? (shot.packages.find((item) => item.dir === input.packageDir)?.relative ?? null) : null,
                video: external ? 'external' : (input.video ?? 'original'),
                ...(input.motionDirection ? { motionDirection: input.motionDirection } : {}),
                source: external ? '' : `assets/shots/${shot.id}/original.mp4`,
                startSeconds: input.start,
                endSeconds: input.end,
                seconds: length,
                path: external ? '/mock/story-derived-source-150.mp4' : STORY_VIDEO_PATH,
                request: input.request,
                looks: input.looks.map((code) => ({ code, name: code }))
              }
            });
            shot.packages = [...shot.packages, created];
            if (input.shootingModel) shootingModels.set(created.dir, input.shootingModel);
            shot.stageLabel = created.stageLabel;
            touch(created);
            model.edits = [
              ...model.edits,
              `${external ? (input.motionDirection ?? 'замена') : (input.video ?? 'попытка')} ${input.start}–${input.end} с, картинок ${input.images.length}, образов ${input.looks.length}: ${input.request}`
            ];
            publish();
            return workflowSnapshot(input.project, input.shot, created.dir);
          },
          // Как Go: референсы попытки по референсам — утвердить все, убрать (кроме последнего) или заменить файлом; замена утверждена.
          approveReferences: async (project, shot, dir) => {
            const { pkg } = find(project, dir);
            if (!pkg.references) throw new Error('Эта попытка делается по опорам: референсов у неё нет.');
            pkg.references = pkg.references.map((reference) => ({ ...reference, approved: true }));
            model.referenceActions = [...model.referenceActions, 'утвердить'];
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          removeReference: async (project, shot, dir, id) => {
            const { pkg } = find(project, dir);
            if (!pkg.references?.some((reference) => reference.id === id)) throw new Error('Референса нет в попытке.');
            if (pkg.references.length === 1) throw new Error('Последний референс не убрать: запросу нужна хотя бы одна картинка.');
            const place = (reference: { role: string }) => reference.role === 'start' || reference.role === 'place';
            const removed = pkg.references.find((reference) => reference.id === id)!;
            if (place(removed) && pkg.references.filter(place).length === 1)
              throw new Error('Это единственная картинка места: без неё модель придумает место сама. Замените её своим файлом или кадром, а не убирайте.');
            pkg.references = pkg.references.filter((reference) => reference.id !== id);
            model.referenceActions = [...model.referenceActions, `убрать ${id}`];
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          replaceReference: async (project, shot, dir, id, path) => {
            const { pkg } = find(project, dir);
            if (!pkg.references?.some((reference) => reference.id === id)) throw new Error('Референса нет в попытке.');
            pkg.references = pkg.references.map((reference) =>
              reference.id === id
                ? { ...reference, source: path, imagePath: `${STORY_IMAGE_PATH}?replaced=${id}`, version: `sha-replaced-${id}`, approved: true }
                : reference
            );
            model.referenceActions = [...model.referenceActions, `заменить ${id}`];
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          // Как Go: следующая попытка плана получает описание, утверждённые опоры и перенесённый промпт на этапе
          // prompt_review без вопроса: его утверждают как есть или переписывают с агентом.
          retryWithFrames: async (project, shotId, dir) => {
            const { shot, pkg } = find(project, dir);
            if (!pkg.keyframes.length || !pkg.keyframes.every((frame) => frame.approved))
              throw new Error('Не все опоры попытки утверждены или их файлы изменились.');
            const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
            const created: PackageView = {
              ...structuredClone(pkg),
              dir: `${PAGE_PROJECT}/${relative}`,
              relative,
              retryOf: pkg.dir,
              stage: 'prompt_review',
              stageLabel: 'Видеопромпт на согласовании',
              prompt: pkg.prompt ? { ...pkg.prompt, path: `${PAGE_PROJECT}/${relative}/video-prompt.txt`, approved: false } : null,
              request: null,
              decision: null,
              pendingDecision: null
            };
            shot.packages = [...shot.packages, created];
            touch(created);
            shot.stageLabel = created.stageLabel;
            model.frameRetries++;
            publish();
            return workflowSnapshot(project, shotId, created.dir);
          },
          // Как Go: следующая попытка плана получает описание и первую утверждённую опору, выбор одной опоры и
          // ждёт видеопромпт; прежняя не меняется.
          retryFirstFrame: async (project, shotId, dir) => {
            const { shot, pkg } = find(project, dir);
            if (pkg.keyframes.length < 2 || !pkg.keyframes[0].approved) throw new Error('Первая опора попытки не утверждена или её файл изменился.');
            const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
            const created: PackageView = {
              ...structuredClone(pkg),
              dir: `${PAGE_PROJECT}/${relative}`,
              relative,
              retryOf: pkg.dir,
              stage: 'keyframes_review',
              stageLabel: 'Опоры утверждены',
              keyframes: structuredClone(pkg.keyframes.slice(0, 1)),
              prompt: null,
              request: null,
              decision: null,
              pendingDecision: null
            };
            shot.packages = [...shot.packages, created];
            shot.stageLabel = created.stageLabel;
            model.firstFrameRetries++;
            publish();
            return workflowSnapshot(project, shotId, created.dir);
          },
          generateFrames: async (project, shot, dir) => {
            find(project, dir);
            if (options.frameRequestError) throw new Error(options.frameRequestError);
            model.frameRuns++;
            if (options.frameJob) frameJobs.add(dir);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          // Как Go: снимок по чужому отпечатку отклоняется; в истории снимок уже сохранён.
          saveComposition: async (project, shot, dir, digest, images) => {
            const { pkg } = find(project, dir);
            if (digest !== STORY_COMPOSITION_DIGEST) throw new Error('Снимок вида из камеры устарел.');
            model.compositionSaves = images.map((image) => atob(image.data).length);
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          setComposition: async (project, shot, dir, enabled) => {
            const { pkg } = find(project, dir);
            if (enabled) compositionOff.delete(dir);
            else compositionOff.add(dir);
            model.compositionChanges = [...model.compositionChanges, enabled];
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          // Как Go: способ попытки меняется, пока запрос не подготовлен; на провайдера — только промпт в пределах его длины.
          setGenerationMethod: async (project, shot, dir, method) => {
            const { pkg } = find(project, dir);
            if (options.manual || pkg.request) throw new Error('Способ генерации этой попытки сменить нельзя.');
            const chars = Array.from(pkg.prompt?.text ?? '').length;
            if (method === 'provider' && pkg.prompt?.approved && options.promptMaxChars && chars > options.promptMaxChars)
              throw new Error(
                `Видеопромпт длиннее предела провайдера (длина ${chars}, предел ${options.promptMaxChars}): чтобы выбрать провайдера, верните промпт на доработку и сократите его.`
              );
            if (method === 'manual') manualMethods.add(dir);
            else manualMethods.delete(dir);
            model.methodChanges = [...model.methodChanges, method];
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          // Как Go: запрос собирает приложение по утверждённым опорам и промпту; «Изменить» — только на вопросе «Отправить».
          prepareRequest: async (project, shotId, dir, change) => {
            const { shot, pkg } = find(project, dir);
            if (change && pkg.pendingDecision?.stage !== 'request_choice') throw new Error('Изменить запрос можно, пока он ждёт решения «Отправить».');
            if (!change && (pkg.pendingDecision || pkg.request || !pkg.prompt?.approved || !pkg.keyframes.every((frame) => frame.approved)))
              throw new Error('Сначала утвердите опоры и видеопромпт.');
            if (options.videoRequestError) throw new Error(options.videoRequestError);
            const number = model.requestBuilds.length + 1;
            const requestDir = `${pkg.dir}/request-0${number}`;
            const external = pkg.edit?.from === 'external' ? pkg.edit : null;
            const motion = external?.motionDirection;
            const chosen = change?.model ?? shootingModels.get(dir) ?? (motion ? 'test-motion' : external ? 'test-edit' : REQUEST_MODELS[0].id);
            const baseParameters = motion
              ? { motionDirection: motion, keepOriginalSound: false, resolution: '1080p' }
              : external
                ? { duration: Math.round(external.seconds), aspect_ratio: 'auto', single_take: true, sound: false, resolution: '1080p' }
                : { duration: (pkg.timing?.request_seconds ?? 5) + (pkg.sheet ? 1 : 0) };
            const parameters = change?.parameters ?? {};
            pkg.stage = 'request_choice';
            pkg.stageLabel = 'Запрос подготовлен';
            pkg.request = {
              dir: requestDir,
              kind: 'video',
              provider: TEST_PROVIDER,
              command: motion ? 'motion_control' : external ? 'edit_video' : 'image_to_video',
              sha256: String(number).repeat(64),
              model: chosen,
              parameters: {
                ...baseParameters,
                ...parameters,
                ...(change?.resolution ? { resolution: change.resolution } : {})
              },
              ...(change?.resolution === '480p' ? { draft: {} } : {}),
              ...(pkg.sheet ? { sheet: { ...pkg.sheet, path: 'inputs/story-image.png' } } : {}),
              inputs: pkg.sheet
                ? [{ slot: 'first_image', role: 'first', path: 'inputs/story-image.png', imagePath: requestDir + '/inputs/story-image.png' }]
                : pkg.generationMethod === 'edit'
                  ? [
                      { slot: motion ? 'video' : 'video_1', role: 'Исходное видео правки', path: 'inputs/01.mp4', imagePath: STORY_VIDEO_PATH },
                      ...(pkg.references ?? []).map((reference, index) => ({
                        slot: motion ? 'image' : `image_${index + 1}`,
                        role: 'Референс',
                        path: `inputs/0${index + 2}.png`,
                        imagePath: external ? STORY_IMAGE_PATH : (reference.imagePath ?? STORY_IMAGE_PATH)
                      }))
                    ]
                  : pkg.keyframes.map((frame, index) => ({
                      slot: index ? 'last_frame' : 'first_frame',
                      role: index ? 'Последний кадр' : 'Первый кадр',
                      path: `inputs/0${index + 1}.png`,
                      imagePath: `${STORY_IMAGE_PATH}?frame=${frame.id}`
                    })),
              attemptStatus: 'prepared',
              promptText: pkg.prompt?.text ?? null,
              generationId: null,
              manualResult: false,
              creditsConsumed: null,
              downloads: []
            };
            ask(shot, pkg, {
              stage: 'request_choice',
              question: 'Отправить запрос?',
              options: ['send', 'revise'],
              asked_at: DATE
            });
            shot.stageLabel = pkg.stageLabel;
            const chosenParameters = Object.entries(parameters).map(([name, value]) => `${name}=${String(value)}`);
            model.requestBuilds = [...model.requestBuilds, [chosen, ...chosenParameters].join(' ')];
            publish();
            return workflowSnapshot(project, shotId, dir);
          },
          prepareFinal: async (project, shotId, dir, token) => {
            const { shot, pkg } = find(project, dir);
            const draft = pkg.request?.draft;
            if (shotId !== shot.id || !draft || !token || token !== pkg.resultToken) throw new Error('Показанный черновик изменился.');
            const previous = shot.packages.find((item) => item.request?.finalSource === pkg.request?.generationId);
            if (previous) return workflowSnapshot(project, shotId, previous.dir);
            if (pkg.request?.manualResult) throw new Error(productionTexts.videoDraft.manual);
            const created = finalPackage(pkg);
            shot.packages.push(created);
            ask(shot, created, created.pendingDecision);
            shot.stageLabel = created.stageLabel;
            publish();
            return workflowSnapshot(project, shotId, created.dir);
          },
          requestOptions: async (project, _shot, dir) => {
            const { pkg } = find(project, dir);
            const current = REQUEST_MODELS.find((item) => item.id === pkg.request?.model);
            const selectable = new Set(current?.parameters.map((item) => item.name));
            return {
              models: structuredClone(REQUEST_MODELS),
              resolution: String(pkg.request?.parameters.resolution ?? '1080p'),
              model: pkg.request?.model ?? '',
              parameters: Object.fromEntries(Object.entries(pkg.request?.parameters ?? {}).filter(([name]) => selectable.has(name))),
              marked: false
            };
          },
          buildManual: async (project, shot, dir) => {
            const { pkg } = find(project, dir);
            const chosen = manualMethods.has(dir);
            if ((!options.manual && !chosen) || pkg.request || (options.manual && !pkg.speech) || (chosen && !pkg.prompt?.approved))
              throw new Error('Пакет для ручной генерации сейчас собрать нельзя.');
            const requestDir = `${pkg.dir}/request-01`;
            model.manualBuilds++;
            pkg.stage = 'request_choice';
            pkg.stageLabel = 'Пакет для ручной генерации собран';
            pkg.request = {
              dir: requestDir,
              kind: 'video',
              provider: TEST_PROVIDER,
              mode: 'manual',
              sha256: 'b'.repeat(64),
              model: '',
              parameters: { duration: pkg.timing?.request_seconds ?? 5 },
              // Входы — утверждённые опоры по порядку, у речевого плана затем срез речи.
              inputs: [
                ...(options.manual ? pkg.keyframes.slice(0, 1) : pkg.keyframes).map((frame, index) => ({
                  slot: 'image',
                  role: `Опора ${frame.id}`,
                  path: `inputs/0${index + 1}.png`,
                  imagePath: `${requestDir}/inputs/0${index + 1}.png`
                })),
                ...(options.manual ? [{ slot: 'audio', role: 'Срез речи', path: 'inputs/02.wav', imagePath: `${requestDir}/inputs/02.wav` }] : [])
              ],
              attemptStatus: 'manual_pending',
              promptText: pkg.prompt?.text ?? null,
              generationId: null,
              manualResult: false,
              creditsConsumed: null,
              downloads: []
            };
            touch(pkg);
            publish();
            return workflowSnapshot(project, shot, dir);
          },
          importFrames: async (project, shot, dir, images) => {
            find(project, dir);
            model.frameImports++;
            frameImports.set(
              dir,
              workflowProposal('frames', { id: `page-import-${model.frameImports}`, jobId: '', after: { schemaVersion: 1, stage: 'frames', images } })
            );
            return workflowSnapshot(project, shot, dir);
          },
          referenceImages: async (project) => {
            checked(project);
            return ['source/heroes/story-image.png', 'source/places/story-image.png'];
          },
          // Как Go: своё описание проверяется правилами ответа агента и записывается в новую попытку с вопросом описания;
          // с approve этот вопрос сразу принимается.
          saveOwn: async (input) => {
            checked(input.project);
            // Как Go с approve: вопрос о своём тексте принимается той же операцией, ответом на открытый вопрос.
            const approveOwn = async (dir: string): Promise<void> => {
              if (!input.approve) return;
              const { pkg } = find(input.project, dir);
              await session.api.production.decide(input.project, dir, 'approve', '', pkg.decisionToken);
            };
            const shot = model.view.shots.find((item) => item.id === input.shot);
            if (input.stage === 'prompt') {
              const pkg = shot?.packages.find((item) => item.dir === input.packageDir);
              if (!shot || !pkg || !pkg.keyframes.every((frame) => frame.approved)) throw new Error('Сначала утвердите все опоры.');
              if (options.promptMaxChars && Array.from(input.prompt).length > options.promptMaxChars) throw new Error('Промпт длиннее предела провайдера.');
              pkg.prompt = { path: `${pkg.dir}/video-prompt.txt`, approved: false, text: input.prompt };
              pkg.request = null;
              pkg.stage = 'prompt_review';
              pkg.stageLabel = 'Видеопромпт на согласовании';
              ask(shot, pkg, { stage: 'prompt_review', question: 'Утвердить видеопромпт?', options: ['approve', 'revise'], asked_at: DATE });
              shot.stageLabel = pkg.stageLabel;
              model.ownSaves = [...model.ownSaves, `промпт ${Array.from(input.prompt).length}`];
              publish();
              await approveOwn(pkg.dir);
              return workflowSnapshot(input.project, input.shot, pkg.dir);
            }
            if (!shot) throw new Error('Своё описание этого плана в витрине не моделируется.');
            if ('references' in input) {
              // Как Go: картинки по порядку становятся R01…, картинка места — место; без неё текст отклоняется.
              if (!input.references.some((path) => path.includes('/places/')))
                throw new Error(
                  'Среди картинок нет места: нужен кадр «Начало» или картинка места (изображение локации из кастинга или кадр принятого плана того же места).'
                );
              const existing = input.packageDir ? shot.packages.find((item) => item.dir === input.packageDir) : undefined;
              const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
              const pkg = existing ?? { ...referencesPackage(), dir: `${PAGE_PROJECT}/${relative}`, relative };
              pkg.stage = 'description_review';
              pkg.stageLabel = 'Описание на согласовании';
              pkg.description = input.description;
              pkg.timing = pkg.timing ? { ...pkg.timing, request_seconds: input.requestSeconds } : pkg.timing;
              pkg.references = input.references.map((path, index) => ({
                id: `R0${index + 1}`,
                role: path.includes('/places/') ? ('place' as const) : ('entity' as const),
                entity:
                  path
                    .split('/')
                    .at(-1)
                    ?.replace(/\.png$/, '') ?? null,
                source: path,
                imagePath: `${STORY_IMAGE_PATH}?reference=R0${index + 1}`,
                version: `sha-own-${index}`,
                approved: false
              }));
              if (!existing) {
                shot.packages = [...shot.packages, pkg];
                if (input.shootingModel) shootingModels.set(pkg.dir, input.shootingModel);
              }
              shot.state = 'progress';
              ask(shot, pkg, { stage: 'description_review', question: 'Утвердить описание?', options: ['approve', 'revise'], asked_at: DATE });
              shot.stageLabel = pkg.stageLabel;
              model.ownSaves = [...model.ownSaves, `${input.description} (${input.method ?? 'попытка'}: ${input.references.join(', ')})`];
              publish();
              await approveOwn(pkg.dir);
              return workflowSnapshot(input.project, input.shot, pkg.dir);
            }
            const frames = 'keyframes' in input ? input.keyframes : [];
            if ('keyframes' in input && frames.at(-1)?.timeSeconds !== input.requestSeconds) throw new Error('Последняя опора должна стоять в конце запроса.');
            const existing = input.packageDir ? shot.packages.find((item) => item.dir === input.packageDir) : undefined;
            const relative = `plan/batches/${shot.id}-attempt-0${shot.packages.length + 1}`;
            const pkg =
              existing ??
              keyframePackage({
                dir: `${PAGE_PROJECT}/${relative}`,
                relative,
                shot: shot.id,
                keyframeNotes: [],
                timing: { frames: Math.round((shot.end - shot.start) * 30), window_seconds: shot.end - shot.start, request_seconds: input.requestSeconds }
              });
            pkg.stage = 'description_review';
            pkg.stageLabel = 'Описание на согласовании';
            pkg.description = input.description;
            pkg.timing = pkg.timing ? { ...pkg.timing, request_seconds: input.requestSeconds } : pkg.timing;
            if ('sheet' in input) {
              if ((!existing && input.method !== 'sheet') || !input.sheet.path || pkg.request) throw new Error('Проверьте лист перед сохранением.');
              pkg.generationMethod = 'sheet';
              pkg.sheet = { ...input.sheet, path: pkg.dir + '/story-image.png' };
              if (pkg.prompt) pkg.prompt.approved = false;
            }
            pkg.keyframes = frames.map((frame) => ({
              id: frame.id,
              role: frame.role,
              time_seconds: frame.timeSeconds,
              imagePath: null,
              approved: false
            }));
            ownFramePrompts.set(pkg.dir, frames);
            if (!existing) {
              shot.packages = [...shot.packages, pkg];
              if (input.shootingModel) shootingModels.set(pkg.dir, input.shootingModel);
            }
            shot.state = 'progress';
            ask(shot, pkg, { stage: 'description_review', question: 'Утвердить описание?', options: ['approve', 'revise'], asked_at: DATE });
            shot.stageLabel = pkg.stageLabel;
            model.ownSaves = [...model.ownSaves, `${input.description} (${'sheet' in input ? 'sheet' : frames.length})`];
            publish();
            await approveOwn(pkg.dir);
            return workflowSnapshot(input.project, input.shot, pkg.dir);
          },
          // Применение записывает кандидата и задаёт вопрос: утверждение остаётся отдельным ответом.
          apply: async (project, shotId, dir, id) => {
            const { shot, pkg } = find(project, dir ?? '');
            const proposal = frameImports.get(pkg.dir);
            if (proposal?.id !== id || proposal.after?.stage !== 'frames') throw new Error('Предложение больше нельзя применить.');
            const [image] = proposal.after.images;
            frameImports.delete(pkg.dir);
            pkg.keyframes = pkg.keyframes.map((item) => (item.id === image.id ? { ...item, imagePath: image.path, approved: false } : item));
            ask(shot, pkg, keyframeQuestion(image.id, question + 1));
            publish();
            return workflowSnapshot(project, shotId, pkg.dir);
          }
        },
        // Видео выбирается окном с фильтром MP4 (своё видео, ручная генерация), иначе — изображение опоры.
        dialog: {
          pickFiles: async (request) => {
            if (request?.filters?.some((filter) => filter.extensions.includes('mp4'))) return [options.videoGuide ? pickGuide() : STORY_VIDEO_PATH];
            return [options.manual || manualMethods.size ? STORY_VIDEO_PATH : STORY_IMAGE_PATH];
          }
        },
        shell: {
          openPath: async (path) => {
            model.openedPaths.push(path);
            publish();
          },
          fileUrl: fragment.overrides.shell.fileUrl
        },
        derivedShots: derived.api.derivedShots
      });
      models.set(session.api, model);
      session.onCleanup(
        registerMediaProviderForTests(
          TEST_PROVIDER,
          options.manual
            ? {
                ...testProviderInfo,
                lipSync: null,
                manualLipSync: {
                  url: 'https://example.test/avatar',
                  steps: ['Откройте сайт {url} и выберите режим с липсинком.', 'Загрузите изображение {image} и звук {audio}.', 'Вставьте видеопромпт.'],
                  sourceExample: 'Тестовый сервис на сайте'
                }
              }
            : testProviderInfo
        )
      );
      session.onCleanup(derived.dispose);
      session.onCleanup(fragment.dispose);
      session.onCleanup(() => {
        disposed = true;
        for (const [timer, cancel] of timers) {
          clearTimeout(timer);
          cancel();
        }
        timers.clear();
        reviews.clear();
        listeners.clear();
      });
      return session;
    }
  };
}

export interface StoryLink {
  label: string;
  to: string;
}

/** Целая страница и служебная строка модели; ссылки повторяют переход из уведомления на уже открытой странице. */
export function ProductionPageStory({ links = [] }: { links?: StoryLink[] }): ReactElement {
  const model = models.get(window.api);
  if (!model) throw new Error('Storybook: история страницы требует productionPageOptions.');
  useSyncExternalStore(model.subscribe, model.revision);
  const navigate = useNavigate();
  const approved = model.view.shots.flatMap((shot) =>
    shot.packages.flatMap((pkg) => pkg.keyframes.filter((frame) => frame.approved).map((frame) => `${shot.id}:${frame.id}`))
  );
  return (
    <>
      <ProductionPage />
      <Paper variant="outlined" sx={{ p: 1.5, mt: 2 }}>
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
          {links.map((link) => (
            <Button key={link.to} size="small" variant="outlined" onClick={() => navigate(link.to)}>
              {link.label}
            </Button>
          ))}
          <Typography data-testid="production-last-start">{model.lastStartParameters}</Typography>
          <Typography variant="caption" color="text.secondary" data-testid="production-model">
            Чтений: {model.reads}. Ответов: {model.decisions}. Выборов оригинала: {model.selections}. Утверждено опор: {approved.join(', ') || 'нет'}. Приёмок
            комплекта: {model.accepts}. Отправок генерации: {model.submissions}. Своих файлов опор: {model.frameImports}. Указаний к опорам:{' '}
            {model.frameNotes.join(', ') || 'нет'}. Созданий опор: {model.frameRuns}. Удалений попыток: {model.discards}. Попыток с теми же опорами:{' '}
            {model.frameRetries}. Попыток с первой опорой: {model.firstFrameRetries}. Пакетов ручной генерации: {model.manualBuilds}. Загрузок видео:{' '}
            {model.manualUploads}. Замен видео: {model.manualReplacements}. Своих видео: {model.ownVideos}. Входов своих видео:{' '}
            {model.ownVideoGenerations.join('; ') || 'нет'}. Своих описаний: {model.ownSaves.join(', ') || 'нет'}. Способов генерации:{' '}
            {model.methodChanges.join(', ') || 'нет'}. Запусков агента: {model.attemptStarts.join(', ') || 'нет'}. Действий с референсами:{' '}
            {model.referenceActions.join(', ') || 'нет'}. Правок: {model.edits.join('; ') || 'нет'}. Схема композиции:{' '}
            {model.compositionChanges.map((enabled) => (enabled ? 'вкл' : 'выкл')).join(', ') || 'нет'}. Снимков: {model.compositionSaves.length}. Запросов
            приложения: {model.requestBuilds.join(', ') || 'нет'}. Открытых папок: {model.openedPaths.join(', ') || 'нет'}. Сборок из опор: {model.staticBuilds}
            . Новых участков: {model.recuts}
            {model.recutOptions ? ` (${JSON.stringify(model.recutOptions)})` : ''}. Взятых кадров: {model.takenFrames.join(', ') || 'нет'}.
          </Typography>
          <Typography variant="caption" color="text.secondary" data-testid="production-review-model">
            Проверок видео: {model.reviewStarts}. Отмен проверок: {model.reviewCancels}.
          </Typography>
        </Stack>
      </Paper>
    </>
  );
}

/** Снимок длинного проекта: длинные названия, этапы и пути пакетов проверяют переносы и прокрутку. */
export function longPageShots(count = 24): ShotProduction[] {
  const states: ShotProduction['state'][] = ['completed', 'progress', 'planned', 'stale'];
  return Array.from({ length: count }, (_, index) => {
    const id = `M${String(index + 1).padStart(2, '0')}`;
    const state = states[index % states.length];
    const pkg = state === 'progress' ? longPackage(id) : null;
    return pageShot(id, {
      title: `${id}: длинное название плана у старых ворот, где герой долго смотрит на освещённое окно и вспоминает дорогу`,
      original: 'Герой останавливается у ворот, свет падает слева, камера медленно приближается и задерживается на лице.',
      start: index * 5,
      end: index * 5 + 5,
      state,
      stageLabel: {
        completed: 'Принят',
        progress: 'Опоры на согласовании у длинной попытки',
        planned: 'Запланирован',
        stale: 'Постановка изменена',
        unknown: '',
        outdated: ''
      }[state],
      asset:
        state === 'completed' || state === 'stale' ? { dir: `${PAGE_PROJECT}/assets/shots/${id}`, video: STORY_VIDEO_PATH, original: STORY_VIDEO_PATH } : null,
      regenerateProblem: state === 'planned' ? 'Нет сохранённого запроса для повтора.' : null,
      attention: pkg?.pendingDecision?.question ?? null,
      packages: pkg ? [pkg] : []
    });
  });
}

function longPackage(shot: string): PackageView {
  const relative = `plan/batches/${shot}-попытка-с-очень-длинным-именем-папки-для-проверки-переноса-строк-01`;
  const base = packageForShot(keyframePackage(), shot);
  return {
    ...base,
    dir: `${PAGE_PROJECT}/${relative}`,
    relative,
    description:
      'Длинное описание пакета: герой стоит у старых ворот, вечерний свет падает слева, машина остаётся у забора, одежда и направление взгляда сохраняются между опорами. '.repeat(
        3
      )
  };
}
