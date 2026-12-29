/** Целая страница «Сценарий» на локальной модели: сохранённые документы, проверка, врезка и проход агента живут только в памяти. */
import { useSyncExternalStore, type ReactElement } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { Link, Paper, Stack, Typography } from '@mui/material';
import { agentsTexts } from '@shared/texts/agents';
import type { SchemesFile } from '@shared/schemes';
import type { ViewFrame } from '@shared/viewframe';
import { cameraHeight, distance, inFrame, pathPoint, subjectPose, viewpointFov, type SceneViewpoint } from '@shared/viewpoint';
import type { Api } from '@shared/api';
import type { CameraWindowMessage, CameraWindowState } from '@shared/camera-window';
import type {
  AppState,
  BriefResult,
  CastFile,
  EntityState,
  SceneShot,
  ScenarioView,
  ScenesFile,
  ScenesSaveMode,
  ShotProductionState,
  StoryBindings,
  StateDelta,
  StateSource,
  TimingFile,
  TreatmentFile
} from '@shared/types';
import type {
  StoryEdit,
  ScenarioIssueSource,
  ScenarioCheckFixPreview,
  ScenarioCheckReport,
  ScenarioCheckView,
  ScenarioWorkflowView
} from '@shared/scenario-workflow';
import { DEFAULT_FPS } from '@shared/video';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { scenarioTexts } from '@shared/texts/scenario';
import { useScenarioWorkflow } from '../pages/ScenarioPage/useScenarioWorkflow';
import { ScenarioWorkflowPanel } from '../pages/ScenarioPage/components/ScenarioWorkflowPanel';
import { ScenarioPage } from '../pages/ScenarioPage/ScenarioPage';
import { shotPageRoute } from '../components/shotRoutes';
import { draftEnvelope } from '@shared/drafts';
import { createStoryApi, STORY_TRACK_PATH, type StoryApiSession, type StoryOptions } from './storybook';
import { storyAccess } from './commonStories';
import { scenarioCastView, scenarioDocuments, scenarioJob, scenarioProposal, SCENARIO_STORY_PROJECT } from './scenarioWorkflowStories';
import { productionShot } from './productionQueueStories';

const SCENARIO_REVISION_CANCELLED = 'Доработка остановлена. Выбранная редакция и замечание сохранены. Повторить отправку можно в окне сравнения.';
export const SCENARIO_PAGE_PROJECT = SCENARIO_STORY_PROJECT;
export const SCENARIO_PAGE_READ_ERROR = 'Не удалось прочитать plan/scenes.json: файл занят другой программой. Закройте её и повторите чтение.';
export const SCENARIO_PAGE_PRODUCTION_CHANGED = 'Производство изменилось. Повторите сохранение и заново выберите, какие материалы оставить.';
export const SCENARIO_PAGE_LOAD_DELAY = 1200;
/** Действие, которое модель считает незаполненным: проверка сценария требует описания каждого плана. */
export const scenarioPageActionProblem = (shot: string): string => `${shot}: опишите действие плана.`;

/**
 * regular — шесть планов и утверждённые части; long — сорок планов с длинными текстами; produced — у M01 и M02 есть
 * принятые материалы, у M03 устаревшая попытка, у M04 повреждённый пакет; proposal — готовое предложение прохода сценария; noShots — сценарий из одних частей;
 * noScenario — сценария ещё нет; loading и loadError — отложенное и ошибочное первое чтение.
 */
export type ScenarioPageVariant = 'early' | 'regular' | 'long' | 'produced' | 'plans' | 'proposal' | 'noShots' | 'noScenario' | 'loading' | 'loadError';

export interface ScenarioPageOptions {
  variant?: ScenarioPageVariant;
  failScenesSaveOnce?: boolean;
  failStoryOnce?: boolean;
  failCastOnce?: boolean;
  /** Запрос на четвёртую редакцию остаётся в работе до остановки автором. */
  holdBranchOnce?: boolean;
  /** Первый опрос после отмены. Готовое предложение и задание доработки имеют разные ID. */
  stoppedPlans?: boolean;
  casting?: 'agent' | 'manual' | 'review' | 'materials' | 'unverified' | 'ensemble';
  /** Первый запрос схем для точки съёмки завершается разовым отказом. */
  failSchemesOnce?: boolean;
  /** Схема выбранной локации читается, но у фигуры отсутствует размер. */
  unusableScheme?: boolean;
  /** Первый старт доработки отклонён до создания задания; введённое замечание должно сохраниться. */
  failStartOnce?: boolean | 'revision';
  /** Существующие планы ждут повторного утверждения кастинга и частей, без повторного запуска агента. */
  needsApproval?: boolean;
  /** Ответ предложения границ: пригодные окна, отсутствие изменений или несовместимый состав. */
  boundsResult?: 'changed' | 'unchanged' | 'incompatible' | 'running';
  /** Начальный маршрут демонстрационного роутера, например с ?shot=M03. */
  route?: string;
  /** Планы, для которых под страницей есть демонстрационные ссылки ?shot= (переход на уже открытой странице). */
  links?: string[];
  /**
   * Музыкальная карта с промежутками и перекрытием секций, как у автоматической разметки; сохранённые части
   * скопировали эти границы как есть и поэтому не стыкуются (проблемы видны сразу после открытия).
   */
  gappedTiming?: boolean;
  /** В сценарии устарел только путь картинки героя. Проверка черновика по-прежнему знает все ключи. */
  referencesStale?: boolean;
  /** Сообщения чтения документов независимы от карты и от проверки текущего черновика. */
  viewProblems?: string[];
  /** Планы с принятым в производстве видео: их постановка на странице закрыта для правки. */
  accepted?: string[];
  /** Планы с уже расставленной точкой съёмки в сохранённом сценарии (камера и герой на схеме «gate»). */
  placed?: string[];
  /** План с неподвижной камерой и героем, за которым поворачивается её автоматический прицел. */
  trackingShot?: string;
  /**
   * Последняя проверка сценария агентом: не было, отчёт с проблемами или без них; staleReport — тот же отчёт
   * с проблемами, устаревший после правок сценария, с завершённым заданием проверки (его время видно в отчёте).
   */
  check?: 'none' | 'report' | 'clean' | 'staleReport';
  /** Провайдер видео проекта — тестовый сервис с порогом предупреждения 10 с при объединении. */
  videoProvider?: boolean;
  /** Остался черновик прошлого запуска: у M03 расставлены камера и герой. */
  leftDraft?: boolean;
  /** Страховка после выбора папок до первой записи списка. */
  folderDraft?: boolean;
  /** Привязки при открытии и ответы системного диалога в порядке вызовов. */
  previousFolders?: ScenarioView['previousFolders'];
  folderPicks?: (string | null)[];
  /** Герой кастинга — машина (вид «Транспорт»): на карте у стоящей машины поле «куда смотрит передом». */
  vehicleHero?: boolean;
  /** Конфликт объединения с M02: источник удаляется прямо, через M04 или нарушается повтор same. */
  mergeStateConflict?: 'direct' | 'indirect' | 'same';
  /** Своё значение constructor поверх строки из начального состояния кастинга. */
  constructorField?: boolean;
}

/** Демонстрационный отчёт проверки: по одной проблеме каждой важности, самая важная записана последней. */
export const STORY_CHECK_REPORT: ScenarioCheckReport = {
  summary: 'Сценарий в целом согласован. Сначала исправьте состояние героя в M02: иначе опора покажет его сухим под дождём.',
  issues: [
    {
      group: 'joins',
      severity: 'low',
      shots: ['M05', 'M06'],
      entities: [],
      title: 'Камера меняет сторону на стыке M05 и M06',
      problem: 'В M05 «Камера» снимает ворота слева, а в M06 — справа, хотя «Стыки с соседними планами» обещает тот же ракурс.',
      why: 'На склейке ворота перескочат с одной стороны кадра на другую.',
      fix: 'У M06 в «Камера» укажите съёмку слева, как в M05, или опишите смену стороны в «Стыки с соседними планами».',
      changes: [],
      fixed: false,
      resolved: false
    },
    {
      group: 'story',
      severity: 'medium',
      shots: ['M04'],
      entities: ['neighbor'],
      title: 'Сосед появляется раньше куплета',
      problem: 'Направление части «Куплет у калитки» вводит соседа Пашу, а в M04 «Действие» уже показывает его разговор с героем в части «Возвращение».',
      why: 'Разговор начнётся до строки песни о калитке, и сюжет части сдвинется.',
      fix: 'Перенесите разговор в первый план части «Куплет у калитки» или уберите соседа из «В кадре» у M04.',
      changes: [],
      fixed: false,
      resolved: false
    },
    {
      group: 'state',
      severity: 'high',
      shots: ['M02', 'M03'],
      entities: ['hero'],
      title: 'Герой в сухой куртке под дождём',
      problem:
        'У M02 в «Состояние героев и мира» → «Первый кадр» у героя «Куртка» — «сухая» из начального состояния кастинга, а «Действие» идёт под дождём с M01.',
      why: 'Опоры M02 и M03 покажут сухую куртку, хотя герой уже несколько планов мокнет.',
      fix: 'У M02 в «Первый кадр» задайте герою «Куртка» — «мокрая, тёмная от дождя».',
      changes: [{ shot: 'M02', phase: 'before', entity: 'hero', property: 'coat', value: 'мокрая, тёмная от дождя' }],
      fixed: false,
      resolved: false
    }
  ]
};

/** Секции карты для gappedTiming: промежутки короче порога разметки и перекрытие последних двух частей. */
const GAPPED_SECTIONS: ReadonlyArray<{ start: number; end: number }> = [
  { start: 0.4, end: 7.3 },
  { start: 8.1, end: 16.4 },
  { start: 16.1, end: 22.8 }
];
/** Код части латиницей, как в проверке частей Go. */
const PART_CODE = /^[a-z0-9][a-z0-9_]*$/;

/** Части сценария отдельным документом — как scenario.TreatmentOf в Go: по ним проверяются части и утверждение пары. */
function partsOf(scenes: ScenesFile | null): TreatmentFile | null {
  return scenes && { schema_version: 1, logline: scenes.logline, sequences: scenes.sequences };
}

/**
 * Упрощённая проверка частей для витрины (полная — ValidateTreatment в Go): пустой список, код, повтор, название,
 * стык с допуском 0.06 с, конец раньше начала и конец по длительности трека; тексты — из словаря сценария.
 */
function storyTreatmentProblems(treatment: TreatmentFile, duration: number | null): string[] {
  const texts = scenarioTexts.main;
  if (!treatment.sequences.length) return [texts.treatmentRequiresParts];
  const problems: string[] = [];
  const ids = new Set<string>();
  let cursor = 0;
  for (const part of [...treatment.sequences].sort((a, b) => a.start - b.start)) {
    if (!PART_CODE.test(part.id)) problems.push(texts.partCodeLatin({ title: part.title || part.id }));
    if (ids.has(part.id)) problems.push(texts.duplicatePartCode({ id: part.id }));
    ids.add(part.id);
    if (!part.title.trim()) problems.push(texts.partTitleMissing({ id: part.id }));
    if (Math.abs(part.start - cursor) > 0.06) problems.push(texts.partStartMismatch({ id: part.id, start: part.start, previousEnd: cursor.toFixed(2) }));
    if (part.end <= part.start) problems.push(texts.partEndsBeforeStart({ id: part.id }));
    cursor = part.end;
  }
  if (duration && Math.abs(cursor - duration) > 0.06) problems.push(texts.treatmentDurationMismatch({ end: cursor.toFixed(2), duration: duration.toFixed(2) }));
  return problems;
}

const SHOT_SECONDS = 4;
/** Начало строки 3 в разметке истории с паузой перед первой строкой второй части (leadPause). */
const LONG_SHOT_SECONDS = 3;
const LONG_COUNT = 40;

const id = (index: number): string => `M${String(index + 1).padStart(2, '0')}`;

function pageCast(long: boolean): CastFile {
  const base = scenarioDocuments().cast!;
  const hero = base.entities[0];
  return {
    schema_version: 1,
    properties: {
      character: [
        { key: 'coat', label: 'Куртка' },
        { key: 'mood', label: 'Настроение' }
      ],
      location: [{ key: 'light', label: 'Свет' }]
    },
    entities: [
      {
        ...hero,
        name: long ? 'Герой у старых ворот садового товарищества «Рассвет над рекой» в дождливый вечер' : hero.name,
        // Рост героя задан, у соседа — нет: карта точки съёмки отмечает его «рост не задан».
        height: 1.8,
        initial_state: { coat: 'сухая', mood: 'спокоен' }
      },
      {
        id: 'neighbor',
        kind: 'character',
        name: 'Сосед Паша',
        short_name: 'Паша',
        role: 'Встречает героя у калитки',
        appearance: 'Седые усы, светлая рубашка.',
        images: ['heroes/story-image.png'],
        initial_state: { coat: 'нет', mood: 'дремлет' }
      },
      {
        id: 'house',
        kind: 'prop',
        name: 'Дом за воротами',
        short_name: 'Дом',
        role: 'Дом героя за воротами',
        appearance: 'Бревенчатый дом с высоким крыльцом.',
        images: [],
        initial_state: {}
      },
      {
        id: 'gate',
        kind: 'location',
        name: 'Старые ворота',
        short_name: 'Ворота',
        role: 'Место возвращения',
        appearance: 'Деревянные ворота в тёплом вечернем свете.',
        images: [],
        initial_state: { light: 'тёплый, слева' }
      }
    ]
  };
}

/** Схема локации ворот: забор с воротами, дом с высотой, дорога-полоса. */
/** Ответ Go на отсутствующие размеры фигуры в сценарии повреждённой локации. */
export const SCENARIO_SCHEME_GEOMETRY_PROBLEM = 'Схема s1, объект o1: размеры должны быть положительными числами.';

export const SCENARIO_STORY_SCHEMES: SchemesFile = {
  schema_version: 1,
  schemes: [
    {
      id: 's1',
      location: 'gate',
      title: 'Ворота',
      objects: [
        // Дом связан с референсом плана: в точке съёмки его не ставят, место и размер берутся из схемы.
        { id: 'o1', name: 'Дом', height: 6, entity: 'house', shape: { type: 'rect', center: [0, 12], size: [10, 8], rotation: 0 } },
        { id: 'o2', name: 'Ворота', height: 2, shape: { type: 'rect', center: [0, 4], size: [4, 0.4], rotation: 0 } },
        {
          id: 'o3',
          name: 'Дорога',
          shape: {
            type: 'line',
            points: [
              [-15, -4],
              [15, -4]
            ],
            smooth: false,
            closed: false,
            width: 5
          }
        }
      ]
    }
  ]
};

const PARTS = [
  { id: 'intro', title: 'Возвращение', direction: 'Герой подходит к воротам под дождём.' },
  { id: 'verse', title: 'Куплет у калитки', direction: 'Сосед замечает героя, разговор через калитку.' },
  { id: 'chorus', title: 'Припев во дворе', direction: 'Герой поёт, свет в окне становится ярче.' },
  { id: 'final', title: 'Финал', direction: 'Ворота закрываются, камера отъезжает.' }
];

function regularShots(): SceneShot[] {
  const rows: Array<Pick<SceneShot, 'title' | 'original' | 'camera' | 'action' | 'references' | 'lipsync' | 'state_changes'>> = [
    {
      title: 'У ворот',
      original: 'Я снова у ворот',
      camera: 'Общий неподвижный план.',
      action: 'Герой подходит к воротам под дождём.',
      references: ['hero'],
      lipsync: false,
      state_changes: { after: { hero: { coat: 'мокрая' } } }
    },
    {
      title: 'Свет в окне',
      original: 'В окне горит огонь',
      camera: 'Крупный план.',
      action: 'Герой поворачивает голову к окну.',
      references: ['hero'],
      lipsync: false,
      state_changes: { after: { hero: { mood: 'встревожен' } } }
    },
    {
      title: 'Калитка',
      original: 'Скрипит знакомая калитка',
      camera: 'Средний план через забор.',
      action: 'Герой толкает калитку, из темноты выходит сосед.',
      references: ['hero', 'neighbor', 'house'],
      lipsync: false,
      state_changes: {}
    },
    {
      title: 'Сосед',
      original: 'Сосед глядит из-под руки',
      camera: 'Крупный план соседа.',
      action: 'Сосед узнаёт героя и улыбается.',
      references: ['neighbor'],
      lipsync: false,
      state_changes: { after: { neighbor: { mood: 'удивлён' } } }
    },
    {
      title: 'Припев у дома',
      original: 'Вот он, мой дом',
      camera: 'Медленный наезд.',
      action: 'Герой поёт, глядя на окно.',
      references: ['hero'],
      lipsync: true,
      state_changes: {}
    },
    {
      title: 'Финал',
      original: 'И дождь уже не страшен',
      camera: 'Отъезд камеры, общий план.',
      action: 'Ворота закрываются за героем.',
      references: ['hero'],
      lipsync: false,
      state_changes: {}
    }
  ];
  return rows.map((row, index) => ({
    ...row,
    id: id(index),
    sequence: PARTS[Math.min(Math.floor(index / 2), 2)].id,
    start_frame: index * SHOT_SECONDS * DEFAULT_FPS,
    end_frame_exclusive: (index + 1) * SHOT_SECONDS * DEFAULT_FPS,
    continuity: 'Свет слева, герой смотрит вправо.',
    card: { primary_reference: row.references[0] },
    state_from: index === 0 ? null : id(index - 1)
  }));
}

/** Длинные названия, строки песни и действия проверяют переносы, обрезку и отсутствие прокрутки документа. */
function longShots(): SceneShot[] {
  return Array.from({ length: LONG_COUNT }, (_, index) => ({
    id: id(index),
    title: `План ${index + 1}: возвращение к старым воротам садового товарищества под затяжным осенним дождём`,
    original: `Строка песни ${index + 1}: я снова у старых ворот, и дождь стучит по крыше соседского сарая без остановки`,
    sequence: PARTS[Math.floor((index * PARTS.length) / LONG_COUNT)].id,
    start_frame: index * LONG_SHOT_SECONDS * DEFAULT_FPS,
    end_frame_exclusive: (index + 1) * LONG_SHOT_SECONDS * DEFAULT_FPS,
    camera: index % 7 === 3 ? 'ЗАПОЛНИТЬ: камера' : 'Медленный наезд от общего плана к среднему, камера чуть ниже уровня глаз героя.',
    action:
      index % 7 === 3
        ? 'ЗАПОЛНИТЬ: действие'
        : 'Герой останавливается у ворот, стряхивает воду с рукава, оглядывается на окно соседа и медленно толкает тяжёлую мокрую калитку. '.repeat(2).trim(),
    continuity: 'Свет слева, герой смотрит вправо; куртка остаётся мокрой до конца части.',
    references: ['hero'],
    lipsync: index % 5 === 0,
    card: { primary_reference: 'hero' },
    state_from: index === 0 ? null : id(index - 1),
    state_changes: index === 0 ? { after: { hero: { coat: 'мокрая' } } } : {}
  }));
}

function pageScenes(long: boolean): ScenesFile {
  const shots = long ? longShots() : regularShots();
  const base = scenarioDocuments().scenes!;
  const parts = pageTreatment(long);
  return {
    ...base,
    audio: { path: 'source/track.wav', end_seconds: (shots.at(-1)!.end_frame_exclusive / DEFAULT_FPS).toFixed(3) },
    logline: parts.logline,
    sequences: parts.sequences,
    references: {
      hero: { name: 'Герой у ворот', path: 'source/heroes/story-image.png' },
      neighbor: { name: 'Сосед Паша', path: 'source/heroes/story-image.png' }
    },
    scenes: shots
  };
}

function pageTreatment(long: boolean): TreatmentFile {
  const parts = long ? PARTS : PARTS.slice(0, 3);
  const seconds = (long ? LONG_COUNT * LONG_SHOT_SECONDS : 6 * SHOT_SECONDS) / parts.length;
  return {
    schema_version: 1,
    logline: 'Герой возвращается к старым воротам.',
    sequences: parts.map((part, index) => ({
      id: part.id,
      title: part.title,
      direction: part.direction,
      start: index * seconds,
      end: (index + 1) * seconds,
      entities: index === 1 ? ['hero', 'neighbor'] : ['hero'],
      lipsync: part.id === 'chorus',
      max_shot_seconds: 5
    }))
  };
}

function pageTiming(duration: number, scenes: ScenesFile | null, treatment: TreatmentFile): TimingFile {
  const lines = (scenes?.scenes ?? []).map((shot, index) => ({
    id: index + 1,
    source_line: index + 1,
    start: shot.start_frame / DEFAULT_FPS,
    end: shot.end_frame_exclusive / DEFAULT_FPS - 0.2,
    verified: true
  }));
  return {
    version: 2,
    status: 'Утверждена',
    source: 'source/track.mp3',
    sha256: null,
    duration_decoded: duration,
    duration_container: duration,
    clock: 'decoded',
    lines: lines.length ? lines : [{ id: 1, source_line: 1, start: 0, end: duration - 0.2, verified: true }],
    sections: treatment.sequences.map((part) => ({ name: part.title, start: part.start, end: part.end }))
  };
}

function pageView(variant: ScenarioPageVariant, gapped: boolean): ScenarioView {
  const long = variant === 'long';
  const full = pageScenes(long);
  const plain = pageTreatment(long);
  const sequences = gapped ? plain.sequences.map((part, index) => ({ ...part, ...(GAPPED_SECTIONS[index] ?? {}) })) : plain.sequences;
  const scenes: ScenesFile = { ...full, sequences };
  const cast = pageCast(long);
  if (variant === 'early') {
    cast.entities.forEach((entity) => {
      entity.images = [];
    });
    cast.entities.push({ id: 'world', kind: 'world', name: 'Мир сцены', short_name: 'Мир', appearance: '', role: 'Обстановка', images: [], initial_state: {} });
    scenes.references = {};
    const [, second, third] = scenes.scenes;
    Object.assign(second, {
      action: 'Дом за калиткой. В окне загорается свет.',
      references: ['house'],
      card: { primary_reference: 'house' },
      state_changes: {}
    });
    Object.assign(third, {
      action: 'Пустая улица. Из-за ворот слышен голос.',
      references: [],
      card: { primary_reference: '' },
      state_changes: { after: { hero: { mood: 'спокоен' } } }
    });
  }
  // Сценарий из одних частей — как после первого прохода или ручного заполнения: без audio, references и планов.
  const partsOnly: ScenesFile = { schema_version: 1, fps: DEFAULT_FPS, logline: plain.logline, sequences, scenes: [] };
  const duration = full.scenes.at(-1)!.end_frame_exclusive / DEFAULT_FPS;
  return {
    previousFolders: [],
    scenes: variant === 'noScenario' ? null : variant === 'noShots' ? partsOnly : scenes,
    cast,
    timing: pageTiming(duration, variant === 'noShots' || variant === 'noScenario' ? null : full, { schema_version: 1, logline: plain.logline, sequences }),
    lyrics: scenes.scenes.map((shot, index) => ({ number: index + 1, text: shot.original, header: false })),
    duration,
    trackPath: STORY_TRACK_PATH,
    problems: [],
    referencesStale: false
  };
}

interface ResolvedBrief {
  state: EntityState;
  sources: Record<string, Record<string, StateSource>>;
}

function applyDelta(base: ResolvedBrief, delta: StateDelta | undefined, source: StateSource): ResolvedBrief {
  const next: ResolvedBrief = structuredClone(base);
  for (const [entity, values] of Object.entries(delta ?? {}))
    for (const [key, value] of Object.entries(values)) {
      next.state[entity] ??= {};
      next.sources[entity] ??= {};
      if (value === null) {
        delete next.state[entity][key];
        delete next.sources[entity][key];
      } else {
        next.state[entity][key] = value;
        next.sources[entity][key] = source;
      }
    }
  return next;
}

/** Упрощённое наследование для витрины: начальное состояние кастинга и изменения по цепочке state_from; полный расчёт остаётся в Go. */
function resolveState(
  scenes: ScenesFile,
  cast: CastFile | null,
  shotId: string,
  phase: 'before' | 'after',
  depth = 0
): { result: ResolvedBrief; inherited: EntityState } {
  const initial: ResolvedBrief = { state: {}, sources: {} };
  for (const entity of cast?.entities ?? []) {
    initial.state[entity.id] = { ...entity.initial_state };
    initial.sources[entity.id] = Object.fromEntries(Object.keys(entity.initial_state).map((key) => [key, { kind: 'cast' } as StateSource]));
  }
  const shot = scenes.scenes.find((item) => item.id === shotId);
  if (!shot || depth > scenes.scenes.length) return { result: initial, inherited: initial.state };
  if (phase === 'after') {
    const before = resolveState(scenes, cast, shotId, 'before', depth + 1).result;
    return { result: applyDelta(before, shot.state_changes.after, { kind: 'plan', shot: shotId, phase: 'after' }), inherited: before.state };
  }
  const from = shot.state_from;
  const base =
    from === null
      ? initial
      : typeof from === 'string'
        ? resolveState(scenes, cast, from, 'after', depth + 1).result
        : resolveState(scenes, cast, from.scene, from.phase === 'after' ? 'after' : 'before', depth + 1).result;
  return { result: applyDelta(base, shot.state_changes.before, { kind: 'plan', shot: shotId, phase: 'before' }), inherited: base.state };
}

function pageBrief(scenes: ScenesFile, cast: CastFile | null, shot: string, phase: 'before' | 'after'): BriefResult {
  const { result, inherited } = resolveState(scenes, cast, shot, phase);
  // Сущности кадра плана, как у scenario.BuildBrief: мир, references плана и сущности state_changes той же фазы.
  const record = scenes.scenes.find((item) => item.id === shot);
  const inPlan = new Set([
    ...(cast?.entities.filter((entity) => entity.kind === 'world').map((entity) => entity.id) ?? ['world']),
    ...(record?.references ?? []),
    ...Object.keys(record?.state_changes[phase] ?? {})
  ]);
  const labels: BriefResult['labels'] = {};
  const lines: string[] = [];
  const scope: string[] = [];
  for (const [entity, values] of Object.entries(result.state)) {
    const info = cast?.entities.find((item) => item.id === entity);
    const properties = info ? (cast?.properties[info.kind] ?? []) : [];
    labels[entity] = Object.fromEntries(Object.keys(values).map((key) => [key, properties.find((item) => item.key === key)?.label ?? key]));
    if (!inPlan.has(entity)) continue;
    scope.push(entity);
    const described = Object.entries(values).map(([key, value]) => `${labels[entity][key].toLowerCase()} — ${value}`);
    if (described.length) lines.push(`${info?.short_name ?? entity}: ${described.join(', ')}.`);
  }
  const paragraph = lines.join(' ');
  return { shot, phase, state: result.state, sources: result.sources, labels, inherited, scope, paragraph, checklist: lines, text: paragraph };
}

interface PageModel {
  /** Версия материалов производства: независима от перерисовок модели. */
  productionRevision: number;
  saved: ScenarioView;
  workflow: ScenarioWorkflowView;
  check: ScenarioCheckView;
  checkStarts: number;
  /** Утверждения пары после разрешения несохранённого черновика. */
  approvals: number;
  /** Внесённые правки проверки: номера проблем и планы, оставленные принятыми. */
  checkFixes: { issues: number[]; keep: string[] }[];
  /** Проблема отчёта, из которой запущена текущая доработка: применение отмечает её исправленной. */
  checkIssue: ScenarioIssueSource | null;
  links: string[];
  reads: number;
  scenesSaves: ScenesSaveMode[];
  /** Управляемый ответ Save для проверки busy и сообщений камеры. */
  saveBarrier: Promise<void> | null;
  /** Черновик сценария во временном файле каталога состояния; null — файла нет. */
  draft: string | null;
  /** Принятые планы, оставленные принятыми при обычных сохранениях с выбором по плану. */
  kept: string[];
  /** Аргументы scene_scaffold при «Пересчитать границы». */
  scaffolds: string[][];
  starts: number;
  attachments: string[];
  applies: number;
  cancels: number;
  /** Отдельное окно вида из камеры: открытая сессия и состояния, присланные картой. */
  cameraWindow: { session: string | null; states: CameraWindowState[]; fromWindow(message: CameraWindowMessage): void };
  /** Точки съёмки, по которым панель «Что получит агент» запрашивала факты кадра. */
  frameRequests: SceneViewpoint[];
  subscribe(listener: () => void): () => void;
  revision(): number;
  publish(): void;
}
const models = new WeakMap<Api, PageModel>();

/** Параметры истории целой страницы: оболочка page, стабильные состояние приложения и демонстрационный исполнитель. */
export function scenarioPageOptions({
  variant = 'regular',
  route = '/project/scenario',
  links = ['M02', 'M05'],
  failScenesSaveOnce = false,
  failStoryOnce = false,
  failCastOnce = false,
  holdBranchOnce = false,
  stoppedPlans = false,
  casting,
  failSchemesOnce = false,
  unusableScheme = false,
  failStartOnce = false,
  needsApproval = false,
  boundsResult = 'changed',
  gappedTiming = false,
  referencesStale = false,
  viewProblems = [],
  accepted = [],
  placed = [],
  trackingShot,
  check = 'none',
  videoProvider = false,
  leftDraft = false,
  folderDraft = false,
  previousFolders = [],
  folderPicks = ['/mock/Часть 1', '/mock/Часть 2'],
  vehicleHero = false,
  mergeStateConflict,
  constructorField = false
}: ScenarioPageOptions = {}): StoryOptions {
  const state: AppState = {
    packaged: false,
    problems: [],
    localDir: '/mock/songframe-state',
    current: SCENARIO_PAGE_PROJECT,
    history: [],
    platform: 'linux'
  };
  return {
    shell: 'page',
    route,
    app: { state, online: true, agentProvider: 'codex', aiAccess: storyAccess },
    createApi: () => {
      const listeners = new Set<() => void>();
      let version = 0;
      let failedReads = variant === 'loadError' ? 1 : 0;
      let checkReads = 0;
      let failedSchemes = false;
      const produced = new Set(variant === 'produced' ? ['M01', 'M02'] : []);
      // Состояния планов без принятого видео для «produced»: у M03 попытка готовилась по прежней постановке (в расчёте
      // сохранения ей переносить нечего), у M04 пакет повреждён. Сохранение их не трогает: модель меняет только бейджи.
      const attempts: Record<string, ShotProductionState> = variant === 'produced' ? { M03: 'outdated', M04: 'unknown' } : {};
      const saved = pageView(variant, gappedTiming);
      if (previousFolders.length && saved.scenes) {
        saved.previousFolders = structuredClone(previousFolders);
        saved.scenes.story = { previousParts: saved.previousFolders.map(({ part }) => part) };
      }
      saved.problems = [...viewProblems];
      if (referencesStale && saved.scenes?.references) {
        saved.scenes.references.hero.path = 'source/heroes/old.png';
        saved.referencesStale = true;
      }
      if (videoProvider) saved.videoProvider = TEST_PROVIDER;
      if (vehicleHero && saved.cast) saved.cast.entities[0].kind = 'vehicle';
      if (mergeStateConflict && saved.scenes) {
        const [first, second, , outside] = saved.scenes.scenes;
        // Внешний источник независим от первого: исходные три графа корректны до попытки объединения.
        second.state_from = null;
        outside.state_from = mergeStateConflict === 'indirect' ? second.id : null;
        first.state_from = mergeStateConflict === 'direct' ? second.id : mergeStateConflict === 'indirect' ? outside.id : { scene: outside.id, phase: 'same' };
        first.state_changes = {};
        second.state_changes = { after: { hero: { coat: 'мокрая после второго плана' } } };
      }
      if (constructorField && saved.cast && saved.scenes) {
        saved.cast.properties.character.push({ key: 'constructor', label: 'Конструктор' });
        Object.assign(saved.cast.entities[0].initial_state, { constructor: 'унаследованная строка' });
        saved.scenes.scenes[0].state_changes.before = { hero: { constructor: 'собственная строка' } };
      }
      for (const shot of saved.scenes?.scenes ?? []) {
        if (shot.id === trackingShot) {
          shot.viewpoint = {
            location: 'gate',
            side: 'west',
            size: 'medium',
            camera: { start: [0, 0] },
            subjects: [{ entity: 'hero', start: [5, 0], end: [0, 5] }]
          };
        } else if (placed.includes(shot.id)) {
          shot.viewpoint = { location: 'gate', side: 'south', size: 'medium', camera: { start: [0, -8] }, subjects: [{ entity: 'hero', start: [0, 3] }] };
        }
      }
      const approved = variant !== 'noShots' && variant !== 'noScenario' && !needsApproval;
      const castStage = (approved: boolean) => ({
        storyApproved: true,
        review: '',
        problem: '',
        approved,
        current: saved.cast,
        versions: [],
        references: ['hero'],
        locations: [],
        draft: '',
        message: ''
      });
      const workflow: ScenarioWorkflowView = {
        project: SCENARIO_PAGE_PROJECT,
        busy: false,
        canStartTreatment: true,
        canStartScenes: approved,
        canStartBounds: approved,
        canRevise: approved && !!saved.scenes?.scenes.length,
        canApproveCurrent: !approved && !!saved.scenes?.sequences.length,
        canApproveScenes: false,
        treatmentApproved: approved,
        scenesNeedReview: needsApproval,
        changedInputs: [],
        acceptedShots: [...accepted],
        problems: [],
        proposal: null,
        job: null
      };
      if (casting && saved.scenes && saved.cast) {
        saved.cast.entities[0].role = '';
        saved.scenes.story = {
          ...saved.scenes.story,
          outline: {
            summary: 'У причала',
            questions: [],
            episodes: [
              { id: 'pier', music: 'Куплет', action: 'Зажигается маяк.', needs: casting === 'manual' ? ['Смотритель', 'Ворота'] : ['Смотритель', 'Причал'] }
            ]
          }
        };
        workflow.castStage = castStage(false);
        workflow.canStartScenes = false;
        if (casting === 'ensemble') {
          for (const entity of saved.cast.entities.slice(0, 2)) {
            entity.name = 'Смотритель';
            entity.images = [];
          }
          saved.scenes.story.outline!.episodes = [
            { id: 'pier', music: 'Куплет', action: 'Смена собирается у воды.', needs: ['Дежурные', 'Ворота', 'Дежурные'] },
            { id: 'return', music: 'Припев', action: 'Смена возвращается.', needs: ['Дежурные'] }
          ];
          saved.scenes.story.bindings = { pier: { Дежурные: ['hero', 'neighbor'], Ворота: ['gate'] }, return: { Дежурные: ['hero', 'neighbor'] } };
          workflow.castStage.approved = true;
          workflow.canStartScenes = true;
        } else if (casting === 'review') {
          workflow.castStage.storyApproved = false;
          workflow.castStage.problem = 'Изменилась идея клипа.';
          workflow.castStage.current = null;
        } else if (casting === 'materials' || casting === 'unverified') {
          workflow.canStartScenes = casting === 'materials';
          if (casting === 'unverified') {
            saved.timing!.lines[0].verified = false;
            workflow.timingProblem = 'Подтвердите разметку всех строк песни.';
            workflow.problems = [workflow.timingProblem];
          }
          saved.cast.entities.forEach((entity) => {
            entity.images = [];
          });
          saved.scenes.story.bindings = { pier: { Смотритель: ['hero'], Причал: ['gate'] } };
          workflow.castStage.approved = true;
        }
      }
      if (variant === 'plans' && saved.scenes) {
        saved.scenes.story = {
          ...saved.scenes.story,
          outline: { summary: 'Возвращение', episodes: [{ id: 'home', music: 'Припев', action: 'Зажигается свет в окне.', needs: ['Герой'] }], questions: [] },
          bindings: { home: { Герой: ['hero'] } }
        };
        workflow.castStage = castStage(true);
        workflow.treatmentApproved = false;
        workflow.canStartBounds = false;
        workflow.canRevise = false;
      }
      if (variant === 'proposal') {
        workflow.proposal = scenarioProposal('scenes', { before: { cast: saved.cast, treatment: partsOf(saved.scenes), scenes: saved.scenes } });
        workflow.job = scenarioJob('completed');
      }
      const model: PageModel = {
        productionRevision: 1,
        saved,
        workflow,
        check: {
          reportId: check === 'none' ? undefined : 'initial',
          status: check === 'none' ? 'none' : 'ready',
          canStart: true,
          reason: null,
          stale: check === 'staleReport',
          report: check === 'none' ? null : check === 'clean' ? { summary: 'Противоречий не найдено.', issues: [] } : structuredClone(STORY_CHECK_REPORT),
          message: null,
          job: check === 'staleReport' ? { ...scenarioJob('completed'), id: 'scenario-check-job', task: 'ai-clip-scenario:check' } : null
        },
        checkStarts: 0,
        approvals: 0,
        checkFixes: [],
        checkIssue: null,
        links,
        reads: 0,
        scenesSaves: [],
        saveBarrier: null,
        draft: null,
        kept: [],
        scaffolds: [],
        starts: 0,
        attachments: [],
        applies: 0,
        cancels: 0,
        cameraWindow: { session: null, states: [], fromWindow: () => undefined },
        frameRequests: [],
        subscribe(listener) {
          listeners.add(listener);
          return () => {
            listeners.delete(listener);
          };
        },
        revision: () => version,
        publish() {
          version++;
          listeners.forEach((listener) => listener());
        }
      };
      let failedSceneSave = false;
      let failedStart = false;
      // Запись сценария: части в нём — тоже входы утверждения пары, их изменение снимает утверждение.
      const productionVersion = (folders?: ScenarioView['previousFolders']) =>
        `scenario-production-${model.productionRevision}${folders ? JSON.stringify(folders) : ''}`;
      const write = (
        scenes: ScenesFile,
        mode: ScenesSaveMode,
        keep: string[],
        expectedProduction: string,
        folders?: ScenarioView['previousFolders'],
        foldersOnly = false
      ): ScenesFile => {
        // Проверка после задержки записи ловит смену материалов даже во время незавершённого сохранения.
        if (!foldersOnly && expectedProduction !== productionVersion(folders)) throw new Error(SCENARIO_PAGE_PRODUCTION_CHANGED);
        if (failScenesSaveOnce && !failedSceneSave) {
          failedSceneSave = true;
          throw new Error('Не удалось сохранить сценарий. Изменения состояния остались в форме.');
        }
        const stage = model.workflow.castStage;
        if (stage && JSON.stringify(model.saved.scenes?.story?.previousParts ?? []) !== JSON.stringify(scenes.story?.previousParts ?? [])) {
          Object.assign(stage, {
            storyApproved: false,
            approved: false,
            problem: 'Изменились список, порядок или материалы предыдущих клипов.',
            current: null
          });
          capabilities();
        }
        const partsChanged = JSON.stringify(partsOf(model.saved.scenes)) !== JSON.stringify(partsOf(scenes));
        model.scenesSaves.push(mode);
        model.kept.push(...keep);
        model.saved.scenes = structuredClone(scenes);
        if (folders) model.saved.previousFolders = folders.map(({ path }, index) => ({ path, part: structuredClone(scenes.story!.previousParts![index]) }));
        model.productionRevision++;
        // Возвращаем путь из кастинга в записанном документе. Сообщения чтения остаются на месте.
        if (!foldersOnly && model.saved.referencesStale && model.saved.scenes.references && model.saved.cast) {
          model.saved.scenes.references.hero.path = `source/${model.saved.cast.entities[0].images[0]}`;
          model.saved.referencesStale = false;
        }
        documentsWritten(partsChanged);
        model.publish();
        return structuredClone(model.saved.scenes);
      };
      const fixPreview = (issues: number[]): ScenarioCheckFixPreview => {
        const report = model.check.report;
        if (!report) throw new Error('Нет готового отчёта проверки: запустите проверку сценария.');
        const changes: ScenarioCheckFixPreview['changes'] = [];
        for (const index of issues) {
          const issue = report.issues[index];
          if (!issue) throw new Error(`Проблемы ${index + 1} нет в отчёте проверки. Обновите страницу.`);
          if (issue.fixed) throw new Error(`«${issue.title}»: правки уже внесены.`);
          if (!issue.changes.length) throw new Error(`«${issue.title}»: приложение не может исправить это само.`);
          for (const change of issue.changes) changes.push({ ...change, issue: index, entityName: 'Герой у ворот', propertyLabel: 'Куртка', current: 'сухая' });
        }
        const touched = ['M02', 'M03'];
        return {
          changes,
          accepted: model.workflow.acceptedShots
            .filter((id) => touched.includes(id))
            .map((id) => ({ id, direct: changes.some((change) => change.shot === id) })),
          stale: []
        };
      };
      const validate = (project: string): void => {
        if (project !== SCENARIO_PAGE_PROJECT) throw new Error('Неизвестный демонстрационный проект.');
      };
      const snapshot = (): ScenarioWorkflowView => structuredClone(model.workflow);
      // Модель применяет выбранную версию и ручной текст одинаково, не меняя основу редакций агента.
      const saveStory = ({ logline, outline, renames = [] }: Omit<StoryEdit, 'project' | 'id'>) => {
        const base = model.saved.scenes ?? { schema_version: 1, fps: DEFAULT_FPS, logline: '', sequences: [], scenes: [] };
        const story = { ...base.story, outline };
        if (base.story?.bindings) {
          const bindings: StoryBindings = {};
          for (const ep of outline.episodes) {
            if (!Object.hasOwn(base.story.bindings, ep.id)) continue;
            const old = base.story.bindings[ep.id];
            bindings[ep.id] = Object.fromEntries(
              ep.needs.flatMap((need) => {
                const from = renames.find((item) => item.episodeId === ep.id && item.to === need)?.from ?? need;
                return Object.hasOwn(old, from) ? [[need, [...old[from]]]] : [];
              })
            );
          }
          story.bindings = bindings;
        }
        model.saved.scenes = { ...base, logline, story };
        model.workflow.castStage = castStage(false);
      };
      const capabilities = (): void => {
        const view = model.workflow;
        Object.assign(model.check, { canStart: !view.busy, reason: view.busy ? 'Дождитесь окончания задания агента в этом проекте.' : null });
        Object.assign(view, {
          canStartTreatment: !view.busy,
          canStartScenes: !view.busy && (view.castStage ? view.castStage.approved && !view.timingProblem : view.treatmentApproved),
          canStartBounds: !view.busy && view.treatmentApproved,
          canRevise: !view.busy && view.treatmentApproved && !!model.saved.scenes?.scenes.length
        });
      };
      // Как в Go: предложение хранит хеши сохранённых документов, любая запись делает неприменённое предложение устаревшим,
      // а утверждение пары включает части сценария и снимается записью, которая их меняет.
      const documentsWritten = (treatment: boolean): void => {
        const view = model.workflow;
        if (view.proposal && view.proposal.status !== 'applied') {
          view.proposal.stale = true;
          if (revisionHistory()) view.proposal.message = 'Изменился сценарий текущего клипа.';
        }
        // Отчёт проверки хранит отпечатки сценария: любая запись делает его устаревшим.
        if (model.check.report) model.check.stale = true;
        if (treatment && view.treatmentApproved) {
          Object.assign(view, {
            treatmentApproved: false,
            canApproveCurrent: true,
            canApproveScenes: false,
            scenesNeedReview: !!model.saved.scenes?.scenes.length,
            changedInputs: ['treatment']
          });
          capabilities();
        }
      };
      // Отложенное первое чтение не переживает закрытие истории: таймер снимается вместе с сессией.
      const delay = (ms: number): Promise<void> =>
        new Promise((resolve) => {
          const timer = setTimeout(resolve, ms);
          session.onCleanup(() => clearTimeout(timer));
        });
      if (leftDraft && model.saved.scenes) {
        const document = structuredClone(model.saved.scenes);
        const shot = document.scenes.find((item) => item.id === 'M03');
        if (shot)
          shot.viewpoint = { location: 'gate', side: 'south', size: 'medium', camera: { start: [0, -8] }, subjects: [{ entity: 'hero', start: [0, 3] }] };
        model.draft = draftEnvelope(document, model.saved.scenes, new Date('2026-11-20T09:15:00Z'));
      }
      if (folderDraft) {
        model.draft = draftEnvelope({ document: null, folders: [{ part: { id: 'part-a', title: '' }, path: '/mock/Часть 1' }] }, model.saved.scenes);
      }
      const picks = [...folderPicks];
      const earlyDraft = { story: '', cast: '' };
      // Одинаковая основа и ветвление для отдельной панели и целой страницы.
      const proposePlans = (revisionId?: string) => {
        const view = model.workflow;
        const parent = revisionId ? view.proposal : null;
        const index = parent?.plans?.versions.length ?? 0;
        const scenes = structuredClone(model.saved.scenes!);
        if (!scenes.scenes.length) {
          const early = pageView('early', false).scenes!;
          scenes.scenes = early.scenes;
          scenes.audio = early.audio;
          scenes.references = {};
        }
        scenes.sequences.forEach((s, i) => Object.assign(s, { occurrence: i + 1, title: 'Припев', episodeIds: [scenes.story!.outline!.episodes[0].id] }));
        scenes.scenes[0].action = ['Первый снег.', 'Лёгкий снег.', 'Метель у ворот.', 'Снег на ветках.'][index] ?? 'Снег тает.';
        const v = { id: 'plans-' + ++model.starts, parentId: revisionId ?? '', scenes, note: parent?.plans?.draft ?? '' };
        view.proposal = scenarioProposal('scenes', {
          id: v.id,
          before: { cast: model.saved.cast, scenes: model.saved.scenes, treatment: partsOf(model.saved.scenes) },
          after: { cast: model.saved.cast, scenes, treatment: partsOf(scenes) },
          plans: { draft: '', castRequired: '', message: '', versions: [...(parent?.plans?.versions ?? []), v] },
          explanation: 'Второй припев продолжает первый.',
          warnings: ['Оставить снег в финале?']
        });
      };
      if (stoppedPlans) {
        proposePlans();
        model.workflow.job = { ...scenarioJob('cancelled'), id: 'revision-job' };
        Object.assign(model.workflow.proposal!.plans!, { draft: 'Сохрани ворота.\nДобавь свет.', message: SCENARIO_REVISION_CANCELLED });
      }
      const revisionHistory = () => {
        const { proposal, castStage } = model.workflow;
        return proposal?.pass === 'cast' ? castStage : (proposal?.history ?? proposal?.plans);
      };
      const session: StoryApiSession = createStoryApi({
        dialog: { pickFolder: async () => picks.shift() ?? null },
        // Отдельное окно вида из камеры: как Go, открытое окно сообщает о готовности, закрытие доходит до владельца.
        cameraWindow: {
          open: async (id) => {
            if (model.cameraWindow.session) throw new Error('Отдельное окно вида из камеры уже открыто.');
            model.cameraWindow.session = id;
            model.publish();
            queueMicrotask(() => session.emit.cameraMessage({ session: id, message: { type: 'ready' } }));
          },
          close: async (id) => {
            if (model.cameraWindow.session !== id) return;
            model.cameraWindow.session = null;
            model.publish();
            session.emit.cameraClosed(id);
          },
          send: (message) => {
            if (message.type !== 'state') return;
            model.cameraWindow.states.push(structuredClone(message.state));
            model.publish();
          }
        },
        projects: {
          readDraft: async (_project, kind) => (kind === 'story' || kind === 'cast' ? earlyDraft[kind] : (model.draft ?? '')),
          writeDraft: async (_project, _kind, content) => {
            if (_kind === 'story' || _kind === 'cast') {
              earlyDraft[_kind] = content;
              return;
            }
            model.draft = content;
            model.publish();
          },
          removeDraft: async (_project, kind) => {
            if (kind === 'story' || kind === 'cast') {
              earlyDraft[kind] = '';
              return;
            }
            model.draft = null;
            model.publish();
          }
        },
        // Схемы локаций для блока «Точка съёмки»: схема у локации ворот.
        schemes: {
          view: async (project) => {
            validate(project);
            if (failSchemesOnce && !failedSchemes) {
              failedSchemes = true;
              throw new Error('Временный отказ чтения схем.');
            }
            const document = structuredClone(SCENARIO_STORY_SCHEMES);
            const geometryProblems: Record<string, string> = {};
            if (unusableScheme) {
              const scheme = document.schemes[0];
              Reflect.deleteProperty(scheme.objects[0].shape, 'size');
              geometryProblems[scheme.location] = SCENARIO_SCHEME_GEOMETRY_PROBLEM;
            }
            return {
              document,
              missing: false,
              damaged: false,
              locations: [{ id: 'gate', name: 'Старые ворота' }],
              entities: [
                { id: 'house', name: 'Дом за воротами', kind: 'prop' },
                { id: 'gate', name: 'Старые ворота', kind: 'location' }
              ],
              problems: Object.values(geometryProblems),
              geometryProblems,
              withoutScheme: []
            };
          },
          // Факты кадра считает Go; модель истории отвечает упрощённо — по карте и расстоянию — и запоминает
          // присланные точки: play проверяет, что панель пересчитывает факты после правки.
          frame: async (project, viewpoint) => {
            validate(project);
            model.frameRequests.push(structuredClone(viewpoint));
            return storyFrame(viewpoint);
          }
        },
        scenario: {
          view: async (project) => {
            validate(project);
            model.reads++;
            model.publish();
            if (variant === 'loading' && model.reads === 1) await delay(SCENARIO_PAGE_LOAD_DELAY);
            if (failedReads > 0) {
              failedReads--;
              throw new Error(SCENARIO_PAGE_READ_ERROR);
            }
            return structuredClone(model.saved);
          },
          // Как в Go: сначала части, затем планы; сценарий из одних частей проверяется только по частям.
          validateScenes: async (project, scenes) => {
            validate(project);
            return [
              ...(scenes.story && !scenes.sequences.length && !scenes.scenes.length ? [] : storyTreatmentProblems(partsOf(scenes)!, model.saved.duration)),
              ...scenes.scenes.filter((shot) => !shot.action.trim()).map((shot) => scenarioPageActionProblem(shot.id))
            ];
          },
          // Модель оценки показывает вместе постановку, кадры и общие правила из показанного черновика.
          saveImpact: async (project, scenes, folders) => {
            validate(project);
            const before = new Map((model.saved.scenes?.scenes ?? []).map((shot) => [shot.id, shot]));
            const directions = new Map((model.saved.scenes?.sequences ?? []).map((part) => [part.id, part.direction]));
            const visualChanged = (model.saved.scenes?.visual_direction ?? '') !== (scenes.visual_direction ?? '');
            const texts = scenarioTexts.main;
            const partsOfShot = ({ start_frame, end_frame_exclusive, viewpoint, ...staging }: SceneShot) => ({
              bounds: [start_frame, end_frame_exclusive],
              viewpoint,
              staging
            });
            const reasonFor = (shot: SceneShot): string => {
              const previous = before.get(shot.id);
              if (!previous) return texts.impactNewShot;
              const was = partsOfShot(previous);
              const now = partsOfShot(shot);
              const partChanged = (directions.get(previous.sequence) ?? '') !== (scenes.sequences.find((part) => part.id === shot.sequence)?.direction ?? '');
              const reasons: string[] = [];
              if (JSON.stringify(was.staging) !== JSON.stringify(now.staging)) reasons.push(texts.impactStagingChanged);
              else if (JSON.stringify(was.viewpoint) !== JSON.stringify(now.viewpoint)) reasons.push(texts.impactViewpoint);
              if (was.bounds.toString() !== now.bounds.toString()) reasons.push(texts.impactBoundsChanged);
              if (!reasons.length && visualChanged !== partChanged) return texts.impactGlobalRules;
              if (visualChanged) reasons.push(texts.impactVisualRules);
              if (partChanged) reasons.push(texts.impactPartDirection);
              return reasons.length === 1 && reasons[0] === texts.impactViewpoint ? texts.impactViewpointOnly : reasons.join(', ');
            };
            return {
              productionVersion: productionVersion(folders),
              shots: scenes.scenes.flatMap((shot) => {
                const reason = reasonFor(shot);
                return reason
                  ? [
                      {
                        id: shot.id,
                        reason,
                        state: produced.has(shot.id) ? 'completed' : (attempts[shot.id] ?? 'planned'),
                        produced: produced.has(shot.id) || attempts[shot.id] === 'outdated',
                        accepted: produced.has(shot.id),
                        // Попытка готовилась по постановке старше сохранённой: как в Go, переносить ей нечего.
                        ...(attempts[shot.id] === 'outdated' ? { nothingToKeep: true } : {})
                      }
                    ]
                  : [];
              })
            };
          },
          saveWithPrevious: async (project, scenes, folders, mode, keep, version) => {
            validate(project);
            const base = scenes ?? model.saved.scenes ?? { schema_version: 1, fps: DEFAULT_FPS, logline: '', sequences: [], scenes: [] };
            const previousParts = folders.map(({ part, path }, index) => {
              const label = `Предыдущий клип №${index + 1} «${part.title || path}»`;
              if (!path) throw new Error(`${label}: Выберите папку этого клипа заново.`);
              if (path === project) throw new Error(`${label}: Выбрана папка текущего проекта.`);
              const first = folders.findIndex((row) => row.path === path);
              if (first < index) throw new Error(`${label}: Эта папка уже выбрана для клипа №${first + 1}.`);
              return { ...part, title: part.title || (path === '/mock/Часть 1' ? 'Первый клип' : 'Второй клип'), snapshot: 'sample' };
            });
            const next = { ...base, story: { ...base.story, previousParts } };
            return write(next, mode, keep, version, folders, scenes === null);
          },
          saveScenes: async (project, scenes, mode, version) => {
            validate(project);
            await model.saveBarrier;
            model.saveBarrier = null;
            return write(scenes, mode, [], version);
          },
          saveScenesKeeping: async (project, scenes, keep, version) => {
            validate(project);
            await model.saveBarrier;
            model.saveBarrier = null;
            return write(scenes, 'production', keep, version);
          },
          brief: async (project, scenes, shot, phase) => {
            validate(project);
            return pageBrief(scenes, model.saved.cast, shot, phase);
          }
        },
        tools: {
          run: async (_project, tool) => {
            throw new Error(`Инструмент ${tool} не должен запускаться при предложении границ.`);
          }
        },
        production: {
          // Раскраска шкалы по статусу читает производство; модель отдаёт только статусы планов.
          view: async (project) => {
            validate(project);
            return {
              shots: (model.saved.scenes?.scenes ?? []).map((shot) =>
                productionShot({
                  id: shot.id,
                  title: shot.title ?? '',
                  original: shot.original,
                  state: produced.has(shot.id) ? 'completed' : (attempts[shot.id] ?? 'planned')
                })
              ),
              broken: [],
              problems: [],
              tools: { providers: {} }
            };
          }
        },
        cast: {
          view: async (project) => {
            validate(project);
            return scenarioCastView(model.saved.cast, casting === 'materials');
          },
          saveImpact: async () => ({ shots: [], productionVersion: 'current' })
        },
        scenarioWorkflow: {
          approveCast: async ({ id, cast, bindings, project }) => {
            validate(project);
            const stage = model.workflow.castStage!;
            const p = model.workflow.proposal;
            if (id && (p?.id !== id || p.stale || model.workflow.busy)) throw new Error(scenarioTexts.main.proposalNotApplicable);
            if (failCastOnce) {
              failCastOnce = false;
              throw new Error('Не удалось записать состав.');
            }
            model.saved.cast = structuredClone(cast);
            model.saved.scenes!.story!.bindings = structuredClone(bindings);
            stage.current = model.saved.cast;
            stage.approved = true;
            stage.review = '';
            capabilities();
            stage.versions = [];
            stage.draft = '';
            if (p) p.status = 'applied';
            model.applies++;
            model.publish();
            return snapshot();
          },
          view: async (project) => {
            validate(project);
            // Первый опрос завершает попытку, следующий снова видит задание выбранной версии.
            const current = snapshot();
            if (revisionHistory() && model.workflow.job?.status === 'cancelled') model.workflow.job = scenarioJob();
            return current;
          },
          saveRevisionDraft: async (project, id, selected, note) => {
            validate(project);
            const p = model.workflow.proposal;
            const history = revisionHistory();
            if (!history || model.workflow.busy || p?.status !== 'ready' || p.id !== id) throw new Error(scenarioTexts.main.proposalNotApplicable);
            if (p.plans) {
              const v = p.plans.versions.find((v) => v.id === selected);
              if (!v) throw new Error(scenarioTexts.main.proposalNotApplicable);
              p.plans.message = '';
              p.plans.draft = note;
              p.id = v.id;
              p.after.scenes = v.scenes;
              return snapshot();
            }
            if (p.pass === 'cast') {
              const stage = model.workflow.castStage!;
              const edition = stage.versions.find((v) => v.id === selected);
              if (!edition) throw new Error(scenarioTexts.main.proposalNotApplicable);
              stage.message = '';
              stage.draft = note;
              p.id = edition.id;
              p.after.cast = edition.cast;
              p.after.scenes!.story!.bindings = edition.bindings;
              p.warnings = edition.parentId ? [] : ['Проверьте участие смотрителя в плане M01.'];
              return snapshot();
            }
            const v = p.history?.versions.find((v) => v.id === selected);
            if (!p.history || !v) throw new Error(scenarioTexts.main.proposalNotApplicable);
            p.history.message = '';
            p.history.draft = note;
            p.id = v.id;
            const scenes = p.after.scenes!;
            scenes.logline = v.logline;
            scenes.story = { ...scenes.story, outline: v.outline };
            return snapshot();
          },
          approveStory: async ({ project, id, logline, outline, renames = [] }) => {
            validate(project);
            const p = model.workflow.proposal;
            if (failStoryOnce) {
              failStoryOnce = false;
              throw new Error('Не удалось записать сюжет.');
            }
            if (id && (p?.id !== id || p.stale || model.workflow.busy)) throw new Error(scenarioTexts.main.proposalNotApplicable);
            saveStory({ logline, outline, renames });
            capabilities();
            if (p) p.status = 'applied';
            model.applies++;
            model.publish();
            return snapshot();
          },
          start: async ({ project, pass, note, selectedIds, checkIssue, checkReportId, revisionId, imagePaths = [] }) => {
            validate(project);
            if (pass === 'scenes' && !model.workflow.canStartScenes) throw new Error(model.workflow.timingProblem || 'Планы недоступны.');
            if (imagePaths.length && !['cast', 'scenes'].includes(pass)) throw new Error('Вложения недоступны.');
            model.attachments = [...imagePaths];
            if (!failedStart && (failStartOnce === true || (failStartOnce === 'revision' && revisionId))) {
              failedStart = true;
              throw new Error(pass === 'scenes' && revisionId ? agentsTexts.scenarioInputTooLarge : 'Не удалось запустить доработку. Повторите запуск.');
            }
            const view = model.workflow;
            const history = revisionHistory();
            let index = 0;
            if (revisionId) {
              if (view.busy || view.proposal?.id !== revisionId || view.proposal.pass !== pass || view.proposal.stale || !history?.draft.trim())
                throw new Error(scenarioTexts.main.proposalNotApplicable);
              index = history.versions.length;
              // Ответ на Start приходит из Wails отдельным событием после сохранения замечания.
              await delay(0);
              if (holdBranchOnce && index === 3) {
                holdBranchOnce = false;
                view.job = { ...scenarioJob('running'), id: 'revision-' + ++model.starts, task: 'ai-clip-scenario:' + pass };
                view.busy = true;
                capabilities();
                model.publish();
                return snapshot();
              }
              history.message = '';
            } else if (history && view.proposal?.status === 'ready') throw new Error(scenarioTexts.main.proposalNotApplicable);
            if (pass === 'scenes' && (variant === 'plans' || casting === 'materials')) {
              proposePlans(revisionId);
              model.publish();
              return snapshot();
            }
            if (pass === 'cast') {
              const stage = view.castStage!;
              const cast = structuredClone(model.saved.cast!);
              cast.entities[0].role = ['Хранитель ключей', 'Смотритель маяка', 'Капитан', 'Механик'][index] ?? 'Матрос';
              cast.entities.push({
                id: 'pier',
                name: 'Причал',
                kind: 'location',
                short_name: 'Причал',
                role: 'Встреча',
                initial_state: {},
                appearance: '',
                images: []
              });
              let bindings: StoryBindings = { pier: { Смотритель: [revisionId ? 'neighbor' : 'hero'], Причал: ['pier'] } };
              if (casting === 'ensemble') {
                cast.entities.push(
                  {
                    id: 'relief',
                    name: 'Смотритель',
                    kind: 'character',
                    short_name: 'Смена',
                    role: 'Подменяет коллегу',
                    initial_state: {},
                    appearance: '',
                    images: []
                  },
                  { id: 'lamp', name: 'Лампа', kind: 'prop', short_name: 'Лампа', role: 'Освещает тропу', initial_state: {}, appearance: '', images: [] }
                );
                bindings = { pier: { Дежурные: ['hero', 'relief'], Ворота: [] }, return: { Дежурные: ['neighbor', 'hero'] } };
              }
              const version = { id: 'cast-' + ++model.starts, parentId: revisionId ?? '', note: stage.draft, cast, bindings };
              stage.versions.push(version);
              stage.draft = '';
              const scenes = structuredClone(model.saved.scenes!);
              scenes.story!.bindings = bindings;
              view.proposal = scenarioProposal(pass, {
                id: version.id,
                status: 'ready',
                before: { cast: model.saved.cast, scenes: model.saved.scenes, treatment: null },
                after: { cast, scenes, treatment: null },
                warnings: revisionId ? [] : ['Проверьте участие смотрителя в плане M01.'],
                explanation: 'Смотритель из первой части.'
              });
              model.publish();
              return snapshot();
            }
            if (pass === 'story') {
              const parent = revisionId ? view.proposal : null;
              const logline = ['Пустой перрон', 'Поезд приходит на рассвете', 'Ночной поезд', 'Поезд у моря'][index] ?? 'Путь домой';
              const outline = {
                summary: 'Путник возвращается домой.',
                episodes: [{ id: 'home', music: 'Куплет', action: 'Зажигается фонарь.', needs: ['Фонарь'] }],
                questions: ['Кто встречает поезд?']
              };
              if (casting === 'ensemble') {
                outline.episodes = structuredClone(model.saved.scenes!.story!.outline!.episodes);
                outline.episodes[0].needs = ['Ворота', 'Смена'];
              }
              const version = { id: 'story-' + ++model.starts, parentId: parent?.id ?? '', note: parent?.history?.draft ?? '', logline, outline };
              const base = model.saved.scenes ?? { schema_version: 1, fps: DEFAULT_FPS, logline: '', sequences: [], scenes: [] };
              view.proposal = scenarioProposal(pass, {
                id: version.id,
                status: 'ready',
                before: { cast: null, treatment: null, scenes: model.saved.scenes },
                after: { cast: null, treatment: null, scenes: { ...base, logline, story: { ...base.story, outline } } },
                history: { versions: [...(parent?.history?.versions ?? []), version], draft: '', message: '' }
              });
              model.publish();
              return snapshot();
            }
            if (
              view.busy ||
              !(pass === 'treatment'
                ? view.canStartTreatment
                : pass === 'scenes'
                  ? view.canStartScenes
                  : pass === 'bounds'
                    ? view.canStartBounds
                    : view.canRevise)
            )
              throw new Error('Сначала согласуйте входы сценария.');
            model.starts++;
            model.checkIssue =
              pass === 'revise' && checkIssue !== undefined && checkReportId && checkReportId === model.check.reportId ? { checkReportId, checkIssue } : null;
            view.proposal = scenarioProposal(pass, {
              id: `scenario-proposal-${model.starts + 1}`,
              status: 'running',
              selectedIds: selectedIds ?? [],
              before: { cast: model.saved.cast, treatment: partsOf(model.saved.scenes), scenes: model.saved.scenes },
              after: { cast: null, treatment: null, scenes: null },
              warnings: [],
              message: note ? `Агент дорабатывает план: ${note}` : 'Агент готовит предложение по сохранённым документам.'
            });
            if (pass === 'bounds' && boundsResult === 'running') {
              view.job = scenarioJob('running');
              view.busy = true;
            } else if (pass === 'bounds' && model.saved.scenes) {
              const scenes = structuredClone(model.saved.scenes);
              const compatible = boundsResult !== 'incompatible';
              const unchanged = boundsResult === 'unchanged';
              if (compatible && !unchanged) scenes.scenes[0].end_frame_exclusive = scenes.scenes[1].start_frame = SHOT_SECONDS * DEFAULT_FPS + DEFAULT_FPS / 2;
              Object.assign(view.proposal, {
                status: compatible ? 'ready' : 'invalid',
                after: compatible ? { cast: model.saved.cast, treatment: partsOf(scenes), scenes } : { cast: null, treatment: null, scenes: null },
                changedIds: compatible && !unchanged ? [scenes.scenes[0].id, scenes.scenes[1].id] : [],
                explanation: unchanged
                  ? 'Границы уже подходят к разметке; изменений нет.'
                  : 'Общий стык сдвинут на полсекунды к началу следующего действия. Число планов и постановка сохранены.',
                message: compatible
                  ? 'Предложение границ готово; сценарий ещё не изменён.'
                  : 'Сохранить состав планов не удаётся. Для другой нарезки используйте «Создать сценарий».'
              });
              view.job = scenarioJob('completed');
            } else if (pass === 'revise' && model.saved.scenes) {
              // Доработка в модели отвечает сразу: действие выбранных планов дополняется заметкой, предложение готово к сравнению.
              const scenes = structuredClone(model.saved.scenes);
              for (const shot of scenes.scenes) if (selectedIds?.includes(shot.id)) shot.action = `${shot.action} Доработано агентом.`;
              Object.assign(view.proposal, { status: 'ready', after: { cast: null, treatment: null, scenes }, changedIds: [...(selectedIds ?? [])] });
              view.job = scenarioJob('completed');
            } else {
              view.job = scenarioJob('running');
              view.busy = true;
            }
            capabilities();
            model.publish();
            return snapshot();
          },
          apply: async (project, proposalId) => {
            validate(project);
            const proposal = model.workflow.proposal;
            if (model.workflow.busy || proposal?.id !== proposalId || proposal.status !== 'ready' || proposal.stale)
              throw new Error(scenarioTexts.main.proposalNotApplicable);
            if (proposal.plans) model.workflow.treatmentApproved = true;
            if (proposal.pass !== 'story' && proposal.pass !== 'treatment' && !model.workflow.treatmentApproved)
              throw new Error(scenarioTexts.main.pairApprovalStale);
            model.applies++;
            // Как в Go: первый проход владеет кастингом и частями сценария (планы остаются), сценарий и доработка — планами.
            if (proposal.pass === 'treatment') {
              const parts = proposal.after.treatment!;
              const base = model.saved.scenes ?? { schema_version: 1, fps: DEFAULT_FPS, logline: '', sequences: [], scenes: [] };
              model.saved.cast = structuredClone(proposal.after.cast);
              model.saved.scenes = { ...structuredClone(base), logline: parts.logline, sequences: structuredClone(parts.sequences) };
            } else if (proposal.pass === 'story') {
              const scenes = proposal.after.scenes!;
              saveStory({ logline: scenes.logline, outline: scenes.story!.outline! });
            } else model.saved.scenes = structuredClone(proposal.after.scenes);
            // Как в Go: доработка из проблемы отчёта отмечает её исправленной, если отчёт тот же.
            const linked =
              model.checkIssue && model.checkIssue.checkReportId === model.check.reportId ? model.check.report?.issues[model.checkIssue.checkIssue] : undefined;
            if (proposal.pass === 'revise' && linked) linked.fixed = true;
            model.checkIssue = null;
            proposal.status = 'applied';
            proposal.message = 'Предложение применено.';
            capabilities();
            model.publish();
            return snapshot();
          },
          discard: async (project, proposalId) => {
            validate(project);
            if (model.workflow.busy || model.workflow.proposal?.id !== proposalId) throw new Error('Предложение уже изменилось.');
            model.workflow.proposal = null;
            model.publish();
            return snapshot();
          },
          approveCurrent: async (project) => {
            validate(project);
            model.approvals++;
            Object.assign(model.workflow, { treatmentApproved: true, canApproveCurrent: false });
            capabilities();
            model.publish();
            return snapshot();
          },
          approveScenes: async (project) => {
            validate(project);
            Object.assign(model.workflow, { canApproveScenes: false, scenesNeedReview: false, changedInputs: [] });
            model.publish();
            return snapshot();
          },
          // Как в Go: проверка занимает проект на время задания; следующее чтение после запуска показывает готовый отчёт.
          checkView: async (project) => {
            validate(project);
            if (model.check.status === 'running' && model.check.job?.status === 'running' && checkReads++ > 0) {
              Object.assign(model.check, {
                status: 'ready',
                stale: false,
                reportId: model.check.job.id,
                report: structuredClone(STORY_CHECK_REPORT),
                job: { ...scenarioJob('completed'), id: model.check.job.id, task: 'ai-clip-scenario:check' }
              });
              model.workflow.busy = false;
              capabilities();
              model.publish();
            }
            return structuredClone(model.check);
          },
          // Как в Go: правки выбранных проблем, задетые принятые планы из acceptedShots (M02 правится сам, M03 наследует) и запись.
          checkFixPreview: async (project, issues) => {
            validate(project);
            return fixPreview(issues);
          },
          applyCheckFixes: async ({ project, issues, keep }) => {
            validate(project);
            const preview = fixPreview(issues);
            const wasStale = model.check.stale;
            const scenes = model.saved.scenes;
            for (const change of preview.changes) {
              const shot = scenes?.scenes.find((item) => item.id === change.shot);
              if (!shot) continue;
              const phase = (shot.state_changes ??= {})[change.phase] ?? {};
              shot.state_changes[change.phase] = { ...phase, [change.entity]: { ...phase[change.entity], [change.property]: change.value } };
            }
            // Планы из keep остаются принятыми, остальные задетые получают «Постановка изменена».
            const reshoot = preview.accepted.filter((shot) => !keep.includes(shot.id)).map((shot) => shot.id);
            model.workflow.acceptedShots = model.workflow.acceptedShots.filter((id) => !reshoot.includes(id));
            model.checkFixes.push({ issues: [...issues], keep: [...keep] });
            for (const index of issues) model.check.report!.issues[index].fixed = true;
            documentsWritten(false);
            model.check.stale = wasStale;
            model.publish();
            return structuredClone(model.check);
          },
          // Как в Go: отметка «Решено вручную» ставится и снимается без записи сценария; исправленную не трогает.
          resolveCheckIssue: async ({ project, issue, resolved }) => {
            validate(project);
            const target = model.check.report?.issues[issue];
            if (!target) throw new Error('Проблема отчёта не найдена.');
            if (target.fixed) throw new Error('Правки этой проблемы уже внесены.');
            target.resolved = resolved;
            model.publish();
            return structuredClone(model.check);
          },
          startCheck: async (project) => {
            validate(project);
            if (model.workflow.busy) throw new Error('Дождитесь окончания задания агента в этом проекте.');
            model.checkStarts++;
            checkReads = 0;
            Object.assign(model.check, {
              status: 'running',
              message: null,
              job: { ...scenarioJob('running'), id: `scenario-check-job-${model.checkStarts}`, task: 'ai-clip-scenario:check' }
            });
            model.workflow.busy = true;
            capabilities();
            model.publish();
            return structuredClone(model.check);
          }
        },
        agents: {
          cancel: async (jobId) => {
            if (model.check.job?.id === jobId && model.check.status === 'running') {
              model.cancels++;
              Object.assign(model.check, { status: 'cancelled', message: 'Проверка остановлена.', job: { ...model.check.job, status: 'cancelled' } });
              model.workflow.busy = false;
              capabilities();
              model.publish();
              return structuredClone(model.check.job!);
            }
            const view = model.workflow;
            if (view.job?.id !== jobId || !view.busy) throw new Error('Задание уже завершено.');
            model.cancels++;
            view.job = { ...scenarioJob('cancelled'), id: jobId, task: view.job.task };
            const history = revisionHistory();
            if (history) history.message = SCENARIO_REVISION_CANCELLED;
            else if (view.proposal) Object.assign(view.proposal, { status: 'cancelled', message: scenarioTexts.main.proposalCancelled });
            view.busy = false;
            capabilities();
            model.publish();
            return structuredClone(view.job);
          }
        }
      });
      // Сообщение от имени открытого окна вида из камеры (зум объектива) — как его доставил бы Go.
      model.cameraWindow.fromWindow = (message) => {
        const id = model.cameraWindow.session;
        if (!id) throw new Error('Отдельное окно вида из камеры не открыто.');
        session.emit.cameraMessage({ session: id, message });
      };
      models.set(session.api, model);
      if (videoProvider) session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      session.onCleanup(() => {
        listeners.clear();
        models.delete(session.api);
      });
      return session;
    }
  };
}

/** Отдельное окно вида из камеры: открыто ли оно и какие состояния прислала карта. */
/** Упрощённые факты кадра для витрины: попадание героя в кадр по карте, расстояние от камеры и сидит ли он. */
function storyFrame(viewpoint: SceneViewpoint): ViewFrame {
  const camera = pathPoint(viewpoint.camera, 'start');
  return {
    camera: { side: viewpoint.side, size: viewpoint.size, fov: viewpointFov(viewpoint) },
    note: camera ? undefined : 'Камера не поставлена на схему: факты кадра не посчитаны, направление взгляда — по стороне.',
    start: camera
      ? {
          looks: 'на север',
          camera_height: cameraHeight(viewpoint, 'start'),
          subjects: (viewpoint.subjects ?? []).map((subject, index) => {
            const seen = inFrame(viewpoint, 'start', subject.start) ?? false;
            return {
              entity: subject.entity,
              ...(index === 0 ? { lead: true } : {}),
              ...(subjectPose(subject, 'start') === 'sitting' ? { pose: 'сидит' } : {}),
              in_frame: seen,
              place: seen ? 'центр' : 'за левым краем',
              distance: Math.round(distance(camera, subject.start) * 10) / 10,
              hidden_by: []
            };
          }),
          objects: []
        }
      : null,
    end: null
  };
}

/** Точки съёмки, по которым панель «Что получит агент» запрашивала факты. */
export function scenarioFrameRequests(): SceneViewpoint[] {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  return structuredClone(model.frameRequests);
}

export function scenarioCameraWindowInspection(): { open: boolean; states: CameraWindowState[] } {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  return { open: model.cameraWindow.session !== null, states: structuredClone(model.cameraWindow.states) };
}

/** Сообщение от имени открытого окна вида из камеры, например зум объектива. */
export function scenarioCameraWindowMessage(message: CameraWindowMessage): void {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  model.cameraWindow.fromWindow(message);
}

/** Снимок сохранённых документов позволяет проверить, что выбор пустого поля ничего не записал. */
export function scenarioStateInspection(): { attachments: string[]; saved: ScenarioView; saves: ScenesSaveMode[]; draft: string | null } {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  return structuredClone({ attachments: model.attachments, saved: model.saved, saves: model.scenesSaves, draft: model.draft });
}

/** Имитирует новую попытку или приёмку после показа подтверждения, сохраняя документы и черновик. */
export function scenarioPageChangeProduction(): void {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  model.productionRevision++;
  model.publish();
}

function useModel(): PageModel {
  const model = models.get(window.api);
  if (!model) throw new Error('Для страницы сценария нужна локальная API-сессия.');
  useSyncExternalStore(model.subscribe, model.revision);
  return model;
}

/** Видимый итог модели: play сверяет сохранённые документы, а не только счётчики вызовов. */
function ScenarioPageModelPanel(): ReactElement {
  const model = useModel();
  const scenes = model.saved.scenes?.scenes ?? [];
  return (
    <Paper variant="outlined" sx={{ p: 2, mt: 2, minWidth: 0 }}>
      <Stack spacing={0.5} sx={{ minWidth: 0 }}>
        <Typography variant="subtitle2">Демонстрационная модель проекта</Typography>
        <Typography variant="body2" data-testid="page-model-reads">
          Чтений сценария: {model.reads}.
        </Typography>
        <Typography variant="body2" data-testid="page-model-saves">
          Сохранений сценария: {model.scenesSaves.length}
          {model.scenesSaves.length ? ` (${model.scenesSaves.join(', ')})` : ''}. Оставлены принятыми: {model.kept.join(', ') || 'нет'}.
        </Typography>
        <Typography variant="body2" data-testid="page-model-agent">
          Запусков агента: {model.starts}. Применений: {model.applies}. Остановок: {model.cancels}. Проверок сценария: {model.checkStarts}. Правок проверки:{' '}
          {model.checkFixes.length ? model.checkFixes.map((fix) => `${fix.issues.join(',')} (оставлены: ${fix.keep.join(',') || 'нет'})`).join('; ') : 'нет'}.
        </Typography>
        <Typography variant="body2" data-testid="page-model-approvals">
          Утверждений кастинга и частей: {model.approvals}.
        </Typography>
        <Typography variant="body2" data-testid="page-model-scaffold">
          Пересчётов границ: {model.scaffolds.length}
          {model.scaffolds.length ? ` (${model.scaffolds.map((args) => args.join(' ')).join('; ')})` : ''}.
        </Typography>
        <Typography variant="body2" data-testid="page-model-logline" sx={{ overflowWrap: 'anywhere' }}>
          Сохранённый логлайн: {model.saved.scenes?.logline}
        </Typography>
        <Typography variant="body2" data-testid="page-model-shots">
          Сохранённых планов: {scenes.length}.
        </Typography>
        {scenes.slice(0, 6).map((shot) => (
          <Typography key={shot.id} variant="body2" data-testid={`page-model-shot-${shot.id}`} sx={{ overflowWrap: 'anywhere' }}>
            {shot.id}: {shot.camera} {shot.action}
          </Typography>
        ))}
        <Stack direction="row" spacing={2} useFlexGap flexWrap="wrap">
          {model.links.map((shot) => (
            <Link key={shot} component={RouterLink} to={shotPageRoute('scenario', shot)}>
              Ссылка на план {shot}
            </Link>
          ))}
        </Stack>
      </Stack>
    </Paper>
  );
}

/** Отдельная панель с теми же действиями над редакциями, что и у страницы. */
export function ScenarioRevisionPanelStory(): ReactElement {
  const model = useModel();
  const workflow = useScenarioWorkflow(SCENARIO_PAGE_PROJECT, async () => model.publish());
  const scenes = model.saved.scenes;
  return (
    <ScenarioWorkflowPanel
      project={SCENARIO_PAGE_PROJECT}
      workflow={workflow}
      saved={scenes}
      selected={scenes?.scenes[0]?.id ?? null}
      hasShots={!!scenes?.scenes.length}
      shots={scenes?.scenes}
      scenesDirty={false}
      editorBusy={false}
      onResolveDrafts={async () => true}
    />
  );
}

/** Рабочая страница целиком и под ней наблюдаемый итог модели с демонстрационными ссылками ?shot=. */
export function ScenarioPageStory(): ReactElement {
  return (
    <>
      <ScenarioPage />
      <ScenarioPageModelPanel />
    </>
  );
}

/** Задерживает следующую запись до явного отпускания из play, не используя настоящий диск. */
export function scenarioHoldNextSave(): () => void {
  const model = models.get(window.api);
  if (!model) throw new Error('Модель сценария не открыта.');
  let release!: () => void;
  model.saveBarrier = new Promise<void>((resolve) => {
    release = resolve;
  });
  return release;
}
