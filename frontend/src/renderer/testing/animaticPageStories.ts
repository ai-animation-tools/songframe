/**
 * Локальная модель страницы «Аниматик»: animatic.view/build и jobs.list без
 * Wails и инструментов. Сборка — задание вида animatic из двух шагов (update_scene_views, затем
 * build_animatic); как у общего менеджера, первый опрос после запуска видит его выполняющимся,
 * следующий — завершённым. Завершённая полная сборка заменяет latest свежей пробой,
 * проверка входов (planOnly) вид не меняет. Состояние проекта от пробы не зависит.
 */
import type { AnimaticShot, AnimaticView, JobInfo } from '@shared/types';
import { animaticTexts } from '@shared/texts/animatic';
import { applicationTexts } from '@shared/texts/application';
import { notificationsTexts } from '@shared/texts/notifications';
import { STORY_IMAGE_PATH, STORY_VIDEO_PATH, type StoryOptions } from './storybook';

export const ANIMATIC_PAGE_PROJECT = '/mock/Клип у старых ворот';
const LATEST = `${ANIMATIC_PAGE_PROJECT}/plan/animatic/latest`;
const BUILT_AT = '2026-11-04T12:00:00.000Z';
const VIDEO_SHA = 'a'.repeat(64);
const REBUILT_SHA = 'b'.repeat(64);

/** Проблемы свежести устаревшей сборки — фразы Go-сервиса из словаря страницы. */
export const ANIMATIC_STALE_PROBLEMS = [animaticTexts.main.registryChanged, animaticTexts.main.acceptedEditChanged({ shot: 'M02' })];
/** Длинный список причин, как после пересоздания карточек: каждая карточка, трек и референс — отдельный вход. */
export const ANIMATIC_MANY_PROBLEMS = [
  ...Array.from({ length: 59 }, (_, index) => animaticTexts.main.inputChanged({ name: `plan/animatic/cards/M${String(index + 1).padStart(2, '0')}.png` })),
  animaticTexts.main.inputChanged({ name: 'source/track.mp3' }),
  animaticTexts.main.inputChanged({ name: 'source/vehicles/taksi.png' }),
  animaticTexts.main.registryChanged
];
/** Сбой задания, как его сообщает шаг build_animatic. */
export const ANIMATIC_JOB_ERROR = 'M03: длительность карточки не совпадает с окном плана.';

/** Три плана на восьми секундах видео витрины: анимация с речью, опоры и карточка. */
export const ANIMATIC_SHOTS: AnimaticShot[] = [
  {
    id: 'M01',
    title: 'Олег у калитки',
    original: 'У старых ворот',
    sequence: 'S01',
    sequenceTitle: 'Двор',
    start: 0,
    end: 3,
    frames: 72,
    action: 'Олег открывает калитку и оглядывается.',
    camera: 'Средний план, медленный наезд.',
    lipsync: true,
    media: 'video',
    cardPath: null,
    lastCardPath: null
  },
  {
    id: 'M02',
    title: 'Грядки на рассвете',
    original: 'Солнце встаёт над огородом',
    sequence: 'S01',
    sequenceTitle: 'Двор',
    start: 3,
    end: 5.5,
    frames: 60,
    action: 'Туман сходит с грядок.',
    camera: 'Общий план, панорама слева направо.',
    lipsync: false,
    media: 'keyframes',
    cardPath: STORY_IMAGE_PATH,
    lastCardPath: `${LATEST}/cards/M02-last/story-image.png`
  },
  {
    id: 'M03',
    title: 'Пугало машет рукавом',
    original: '',
    sequence: 'S02',
    sequenceTitle: 'Поле',
    start: 5.5,
    end: 8,
    frames: 60,
    action: '',
    camera: '',
    lipsync: false,
    media: 'card',
    cardPath: `${LATEST}/cards/M03/story-image.png`,
    lastCardPath: null
  }
];

export type AnimaticPageState = 'none' | 'built' | 'stale' | 'outdated' | 'scenario-review';

interface AnimaticPageInspection {
  /** Аргумент planOnly каждого вызова animatic.build. */
  builds: boolean[];
  openedPaths: string[];
}
let activeInspection: (() => AnimaticPageInspection) | null = null;

/** Вызовы модели открытой истории для проверок play. */
export function animaticPageInspection(): AnimaticPageInspection {
  if (!activeInspection) throw new Error('Модель страницы аниматика не открыта.');
  return activeInspection();
}

function built(fresh: boolean, sha = VIDEO_SHA): NonNullable<AnimaticView['built']> {
  return {
    videoPath: `${LATEST}/${STORY_VIDEO_PATH.split('/').pop()}`,
    manifestPath: `${LATEST}/manifest.json`,
    videoSha256: sha,
    duration: 8,
    totalFrames: 192,
    builtAt: BUILT_AT,
    fresh,
    counts: { video: 1, cards: 1, keyframes: 1 }
  };
}

/** Начальный вид latest для состояния истории. */
function initialView(state: AnimaticPageState): AnimaticView {
  switch (state) {
    case 'none':
      return { built: null, shots: [], cardsFresh: false, problems: [] };
    case 'built':
      return {
        built: built(true),
        shots: structuredClone(ANIMATIC_SHOTS),
        cardsFresh: true,
        problems: []
      };
    // Устаревшая проба остаётся доступной для просмотра; проблемы называют причину.
    case 'stale':
      return {
        built: built(false),
        shots: structuredClone(ANIMATIC_SHOTS),
        cardsFresh: false,
        problems: [...ANIMATIC_STALE_PROBLEMS]
      };
    // Сборка устарела по многим входам сразу: страница показывает сводку и свёрнутые подробности.
    case 'outdated':
      return {
        built: built(false),
        shots: structuredClone(ANIMATIC_SHOTS),
        cardsFresh: true,
        problems: [...ANIMATIC_MANY_PROBLEMS]
      };
    // Сценарий требует согласования для производства, но самостоятельная проба доступна.
    case 'scenario-review':
      return { built: built(true), shots: structuredClone(ANIMATIC_SHOTS), cardsFresh: true, problems: [] };
  }
}

/**
 * state — начальное состояние latest; failing — задание сборки завершается ошибкой шага
 * build_animatic; loadFailures — сколько первых чтений animatic.view отклоняются.
 */
export function animaticPageOptions({
  state = 'built',
  failing = false,
  immediate = false,
  loadFailures = 0,
  restoredRunning = false,
  foreignRunning = false
}: {
  state?: AnimaticPageState;
  immediate?: boolean;
  failing?: boolean;
  loadFailures?: number;
  restoredRunning?: boolean;
  foreignRunning?: boolean;
} = {}): StoryOptions {
  return {
    shell: 'page',
    route: '/project/animatic',
    app: {
      state: { packaged: false, problems: [], localDir: '/mock/state', current: ANIMATIC_PAGE_PROJECT, history: [], platform: 'linux' },
      status: {
        path: ANIMATIC_PAGE_PROJECT,
        state: 'scripted',
        name: 'Проба всех планов',
        animaticVideo: 'animatic.mp4',
        fps: 24,
        checks: { marker: true, sources: true, timing: true, cast: true, treatment: true, scenes: true, shotsTotal: 3, shotsDone: 1 },
        problems: state === 'scenario-review' ? [applicationTexts.scenarioReviewRequired] : []
      }
    },
    createApi: () => {
      const inspection: AnimaticPageInspection = { builds: [], openedPaths: [] };
      activeInspection = () => inspection;
      let view = initialView(state);
      let failuresLeft = loadFailures;
      const jobs: JobInfo[] = [];
      const pending = new Map<string, number>();
      const planOnlyJobs = new Set<string>();
      let counter = 0;
      // Первый опрос после запуска видит задание выполняющимся, следующий — завершённым.
      const advance = (): void => {
        for (const job of jobs) {
          if (job.status !== 'running' || job.project !== ANIMATIC_PAGE_PROJECT) continue;
          const remaining = pending.get(job.id) ?? 0;
          if (remaining > 0) {
            pending.set(job.id, remaining - 1);
            continue;
          }
          const [views, buildStep] = job.steps;
          views.status = 'done';
          views.code = 0;
          buildStep.status = failing ? 'failed' : 'done';
          buildStep.code = failing ? 1 : 0;
          job.status = failing ? 'failed' : 'done';
          job.code = failing ? 1 : 0;
          job.finishedAt = '2026-11-04T12:00:05.000Z';
          if (failing) job.error = ANIMATIC_JOB_ERROR;
          // Новая полная сборка заменяет latest: проба готова к самостоятельному просмотру.
          else if (!planOnlyJobs.has(job.id))
            view = {
              built: { ...built(true, REBUILT_SHA), builtAt: job.finishedAt },
              shots: structuredClone(ANIMATIC_SHOTS),
              cardsFresh: true,
              problems: []
            };
        }
      };
      /** Восстановление и remount читают то же задание, не вызывая animatic.build повторно. */
      const startJob = (planOnly: boolean, project = ANIMATIC_PAGE_PROJECT, reads = 1): JobInfo => {
        counter += 1;
        const job: JobInfo = {
          id: `animatic-${counter}`,
          project,
          kind: 'animatic',
          title: planOnly ? notificationsTexts.animaticCheckTitle : animaticTexts.main.buildTitle,
          status: 'running',
          startedAt: '2026-11-04T12:00:00.000Z',
          finishedAt: null,
          log: '',
          code: null,
          steps: [
            { label: animaticTexts.main.updateViewsStep, tool: 'update_scene_views', status: 'running', code: null },
            { label: planOnly ? animaticTexts.main.checkInputsStep : animaticTexts.main.buildStep, tool: 'build_animatic', status: 'pending', code: null }
          ]
        };
        jobs.unshift(job);
        pending.set(job.id, reads);
        if (planOnly) planOnlyJobs.add(job.id);
        return structuredClone(job);
      };
      if (restoredRunning) startJob(false, ANIMATIC_PAGE_PROJECT, 2);
      if (foreignRunning) startJob(false, '/mock/Другой проект');
      return {
        animatic: {
          view: async (project) => {
            if (project !== ANIMATIC_PAGE_PROJECT) throw new Error('Модель знает только проект истории.');
            if (failuresLeft > 0) {
              failuresLeft -= 1;
              throw new Error(animaticTexts.main.manifestCorrupt);
            }
            return structuredClone(view);
          },
          build: async (_project, planOnly) => {
            inspection.builds.push(planOnly);
            return startJob(planOnly, ANIMATIC_PAGE_PROJECT, immediate ? 0 : 1);
          }
        },
        jobs: {
          list: async () => {
            advance();
            return structuredClone(jobs);
          }
        },
        shell: {
          openPath: async (path) => {
            inspection.openedPaths.push(path);
          }
        }
      };
    }
  };
}
