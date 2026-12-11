/**
 * Локальная модель страницы «Эффекты»: effects.view/preview/render/remove и jobs.get без Wails и
 * FFmpeg. Превью — SVG data: URL с перечнем эффектов кадра, чтобы «до» и «после» различались.
 * Рендер — задание вида tool с шагом shot_effects: первый опрос видит его выполняющимся,
 * следующий — завершённым, и план получает свежий эффект с полными значениями параметров.
 */
import type { EffectParamSpec, JobInfo } from '@shared/types';
import type { AppliedEffectStep, EffectKind, EffectShot, EffectStep, EffectsView } from '@shared/effects';
import { STORY_IMAGE_PATH, STORY_VIDEO_PATH, type StoryOptions } from './storybook';

export const EFFECTS_PAGE_PROJECT = '/mock/Клип у старых ворот';

const spec = (name: string, title: string, min: number, max: number, value: number, step: number, hint: string): EffectParamSpec => ({
  name,
  title,
  min,
  max,
  default: value,
  step,
  hint
});

/** Эффекты витрины: те же виды и подписи, что у реестра Go, с частью параметров. */
export const EFFECT_KINDS: EffectKind[] = [
  {
    id: 'reverse',
    title: 'Реверс',
    hint: 'Ролик плана идёт задом наперёд: последний кадр становится первым. Применяйте, когда план снят прямым ходом, а на экране нужен обратный — брызги взлетают из лужи, свет уходит назад: модели видео обратную физику по описанию не делают. Остальные эффекты ложатся уже на развёрнутое видео. Параметров нет. Сравнение «До» показывает кадр с тем же номером в исходном видео.',
    planTime: [],
    beam: null,
    params: []
  },
  {
    id: 'push',
    title: 'Наезд',
    hint: 'Медленное приближение к выбранной точке кадра (наезд) или отдаление от неё (отъезд) поверх принятого видео. Применяйте, когда план с регулярным фоном (разметка, плитка, окна) снят неподвижной камерой, а на экране нужно движение к героям: наезд, который рисует модель видео, искажает такой фон.',
    planTime: ['start', 'end'],
    beam: null,
    params: [
      spec(
        'amount',
        'Наезд (+) или отъезд (−), доля',
        -0.3,
        0.3,
        0.08,
        0.005,
        'Насколько приблизить кадр за движение: 0,08 — наезд на 8% к центру, −0,1 — отъезд.'
      ),
      spec('start', 'Начало движения', 0, 1, 0, 0.01, 'Когда наезд или отъезд начинается: до этого кадр стоит.'),
      spec('end', 'Конец движения', 0, 1, 1, 0.01, 'Когда движение заканчивается, дальше кадр стоит.'),
      spec('center_x', 'Центр по горизонтали', 0, 1, 0.5, 0.01, 'К какой точке идёт наезд по горизонтали: 0 — левый край, 1 — правый.'),
      spec('center_y', 'Центр по вертикали', 0, 1, 0.5, 0.01, 'К какой точке идёт наезд по вертикали: 0 — верх, 1 — низ.')
    ]
  },
  {
    id: 'light',
    hint: 'Свет от источника за кадром или у его края: фары подъезжающей машины, фонарь, луч из окна. Применяйте, когда по сюжету на место или героя падает свет, которого нет в принятом видео. Эффект подсветит освещённые предметы, обведёт их края со стороны источника и даст лёгкую дымку луча; свет может разгораться по ходу плана.',
    title: 'Свет',
    planTime: ['start', 'end', 'fade_start', 'fade_end'],
    beam: { x: 'source_x', y: 'source_y', radius: 'radius', direction: 'direction', cone: 'cone' },
    params: [
      spec(
        'source_x',
        'Источник по горизонтали, доля кадра',
        -0.5,
        1.5,
        0.1,
        0.01,
        'Где источник по горизонтали: 0 — левый край кадра, 1 — правый. Меньше 0 или больше 1 — источник за кадром и светит сбоку.'
      ),
      spec(
        'source_y',
        'Источник по вертикали, доля кадра',
        -0.5,
        1.5,
        0.9,
        0.01,
        'Где источник по вертикали: 0 — верх кадра, 1 — низ. Больше 1 — источник ниже кадра, например фары у земли.'
      ),
      spec('radius', 'Дальность, доля диагонали', 0.1, 3, 1.1, 0.01, 'Как далеко достаёт свет.'),
      spec('intensity', 'Сила', 0, 20, 4, 0.1, 'Яркость света в полную силу. Кадр пересвечен — уменьшите, свет едва заметен — увеличьте.'),
      spec('start', 'Начало нарастания', 0, 1, 0.45, 0.01, 'Когда свет начинает появляться: 0 — горит с первого кадра.'),
      spec('end', 'Полная сила', 0, 1, 1, 0.01, 'Когда свет набирает полную силу.'),
      spec('fade_start', 'Начало затухания', 0, 1, 1, 0.01, 'Когда свет начинает гаснуть. Конец плана — свет не гаснет.'),
      spec('fade_end', 'Свет погас', 0, 1, 1, 0.01, 'Когда свет гаснет совсем.'),
      spec('flicker', 'Дрожание', 0, 0.5, 0.06, 0.01, 'Лёгкое мерцание от кадра к кадру: живой огонь, свет сквозь листву. 0 — ровный свет.'),
      spec(
        'direction',
        'Направление луча, градусы: 0 — вправо, 90 — вверх',
        0,
        360,
        45,
        1,
        'Куда светит луч на экране: 0 — вправо, 90 — вверх, 180 — влево, 270 — вниз. Важен только для узкого луча.'
      ),
      spec(
        'cone',
        'Ширина луча, градусы: 360 — во все стороны',
        10,
        360,
        360,
        1,
        'Ширина луча. 360 — свет во все стороны, как от лампы; 30–60 — узкий луч фары или прожектора.'
      )
    ]
  },
  {
    id: 'grain',
    title: 'Зерно',
    planTime: [],
    beam: null,
    hint: 'Плёночное зерно: лёгкий шум, свой на каждом кадре. Применяйте, чтобы видео выглядело снятым камерой, а планы разных генераций — одним клипом. Зерно заметнее в светлых местах; на уменьшенном превью его почти не видно — смотрите кадр на весь экран.',
    params: [spec('amount', 'Сила зерна', 0, 0.2, 0.025, 0.001, 'Сила зерна: 0,01–0,03 — едва заметная плёнка, от 0,05 — грубое зерно старой плёнки.')]
  }
];

/** Полные значения шага, как их пишет Go: заданное или по умолчанию. */
function applied(step: EffectStep): AppliedEffectStep {
  const kind = EFFECT_KINDS.find((item) => item.id === step.effect);
  if (!kind) throw new Error(`Неизвестный эффект «${step.effect}».`);
  const params = Object.fromEntries(kind.params.map((item) => [item.name, step.given[item.name] ?? item.default]));
  return { ...structuredClone(step), version: 1, params };
}

const PUSH_IN: EffectStep = { effect: 'push', given: { amount: 0.12, end: 0.8, center_x: 0.4 } };

function shot(id: string, title: string, start: number, extra: Partial<EffectShot>): EffectShot {
  return {
    shot: id,
    title,
    start,
    end: start + 3,
    fps: 24,
    frames: 72,
    source: STORY_VIDEO_PATH,
    applied: false,
    steps: [],
    output: '',
    version: '',
    stale: '',
    problem: '',
    lipsync: false,
    jobId: '',
    frame: STORY_IMAGE_PATH,
    lines: [
      { text: 'Огни зажглись над крышами', start: -0.4, end: 1.2 },
      { text: 'Город ждёт рассвета', start: 1.5, end: 2.9 }
    ],
    lyricProblem: null,
    ...extra
  };
}

/** Устаревший эффект — фраза Go-сервиса о смене принятого видео. */
export const EFFECTS_STALE_REASON = 'Принятое видео плана изменилось после применения эффекта: примените эффект заново.';
export const EFFECTS_KIT_PROBLEM = 'Комплект плана M04 повреждён: нет принятого монтажа accepted_edit с видео, частотой и числом кадров.';

function initialShots(): EffectShot[] {
  return [
    shot('M01', 'Вступление: город на рассвете', 0, {
      applied: true,
      steps: [applied(PUSH_IN), applied({ effect: 'grain', given: {} })],
      output: STORY_VIDEO_PATH,
      version: 'a'.repeat(64)
    }),
    shot('M02', 'Мост над рекой на рассвете', 3, { lipsync: true }),
    shot('M03', 'Фонарь у старого причала', 6, {
      applied: true,
      steps: [applied({ effect: 'light', given: { intensity: 7 } })],
      output: STORY_VIDEO_PATH,
      version: 'b'.repeat(64),
      stale: EFFECTS_STALE_REASON
    }),
    shot('M04', 'Пустая площадь', 9, { problem: EFFECTS_KIT_PROBLEM, frame: '' })
  ];
}

/** SVG-кадр превью: план, номер кадра и эффекты, чтобы «до» и «после» различались на глаз. */
function previewImage(shotId: string, steps: EffectStep[], frame: number): string {
  const label = steps.length ? steps.map((step) => EFFECT_KINDS.find((kind) => kind.id === step.effect)?.title ?? step.effect).join(' + ') : 'без эффекта';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="960" height="540"><rect width="960" height="540" fill="#3a5a40"/><text x="40" y="80" font-size="40" fill="#fff">${shotId} · кадр ${frame}</text><text x="40" y="140" font-size="32" fill="#fff">${label}</text></svg>`;
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

export interface EffectsPageInspection {
  previews: { shot: string; steps: EffectStep[]; frame: number; width: number }[];
  renders: { shot: string; steps: EffectStep[] }[];
  removed: string[];
}

let activeInspection: () => EffectsPageInspection = () => ({ previews: [], renders: [], removed: [] });
/** Вызовы модели последней открытой истории. */
export function effectsPageInspection(): EffectsPageInspection {
  return activeInspection();
}

export type EffectsPageState = 'shots' | 'empty' | 'running';

export function effectsPageOptions({ state = 'shots', shot }: { state?: EffectsPageState; shot?: string } = {}): StoryOptions {
  return {
    shell: 'page',
    route: shot ? `/project/effects?shot=${shot}` : '/project/effects',
    app: {
      state: { packaged: false, problems: [], localDir: '/mock/state', current: EFFECTS_PAGE_PROJECT, history: [], platform: 'linux' }
    },
    createApi: () => {
      const inspection: EffectsPageInspection = { previews: [], renders: [], removed: [] };
      activeInspection = () => inspection;
      let shots = state === 'empty' ? [] : initialShots();
      const jobs = new Map<string, { info: JobInfo; shot: string; steps: EffectStep[]; polls: number }>();
      // При повторном входе оба задания уже живут у сервиса, выбранная карточка не владеет ими.
      if (state === 'running') {
        for (const id of ['M01', 'M02']) {
          const info: JobInfo = {
            id: `restored-${id}`,
            project: EFFECTS_PAGE_PROJECT,
            kind: 'tool',
            title: `Эффект ${id}`,
            status: 'running',
            startedAt: '2026-12-10T12:00:00.000Z',
            finishedAt: null,
            log: '',
            code: null,
            steps: [{ tool: 'shot_effects', label: `Эффект ${id}`, status: 'running', code: null }]
          };
          jobs.set(info.id, { info, shot: id, steps: [PUSH_IN], polls: 0 });
          shots = shots.map((item) => (item.shot === id ? { ...item, jobId: info.id } : item));
        }
      }
      const view = (): EffectsView => structuredClone({ kinds: EFFECT_KINDS, shots });
      const find = (id: string): EffectShot => {
        const found = shots.find((item) => item.shot === id);
        if (!found) throw new Error(`План ${id} не найден в сценарии.`);
        return found;
      };
      return {
        effects: {
          view: async (project) => {
            if (project !== EFFECTS_PAGE_PROJECT) throw new Error('Модель знает только проект истории.');
            return view();
          },
          preview: async (_project, id, steps, frame, width) => {
            find(id);
            inspection.previews.push({ shot: id, steps: structuredClone(steps), frame, width });
            steps.forEach(applied);
            return previewImage(id, steps, frame);
          },
          render: async (_project, id, steps) => {
            find(id);
            if (!steps.length) throw new Error('Не выбран ни один эффект.');
            steps.forEach(applied);
            inspection.renders.push({ shot: id, steps: structuredClone(steps) });
            const info: JobInfo = {
              id: `effects-${jobs.size + 1}`,
              project: EFFECTS_PAGE_PROJECT,
              kind: 'tool',
              title: `Эффект ${id}`,
              status: 'running',
              startedAt: new Date().toISOString(),
              finishedAt: null,
              log: '',
              code: null,
              steps: [{ label: `Эффект ${id}`, tool: 'shot_effects', status: 'running', code: null }]
            };
            jobs.set(info.id, { info, shot: id, steps: structuredClone(steps), polls: 0 });
            shots = shots.map((item) => (item.shot === id ? { ...item, jobId: info.id } : item));
            return structuredClone(info);
          },
          remove: async (_project, id) => {
            find(id);
            inspection.removed.push(id);
            shots = shots.map((item) => (item.shot === id ? { ...item, applied: false, steps: [], output: '', version: '', stale: '' } : item));
            return view();
          }
        },
        jobs: {
          get: async (id) => {
            const job = jobs.get(id);
            if (!job) return null;
            job.polls += 1;
            if (job.info.status === 'running' && job.polls > (state === 'running' ? 3 : 1)) {
              const status = state === 'running' && job.shot === 'M02' ? 'failed' : 'done';
              job.info = {
                ...job.info,
                status,
                error: status === 'failed' ? 'Не удалось сохранить эффект второго плана.' : undefined,
                code: 0,
                finishedAt: '2026-11-22T12:00:10.000Z',
                steps: job.info.steps.map((step) => ({ ...step, status, code: status === 'done' ? 0 : 1 }))
              };
              shots = shots.map((item) =>
                item.shot === job.shot
                  ? status === 'failed'
                    ? { ...item, jobId: '' }
                    : {
                        ...item,
                        jobId: '',
                        applied: true,
                        stale: '',
                        steps: job.steps.map(applied),
                        output: STORY_VIDEO_PATH,
                        version: `${job.info.id}`.padEnd(64, '0')
                      }
                  : item
              );
            }
            return structuredClone(job.info);
          }
        }
      };
    }
  };
}
