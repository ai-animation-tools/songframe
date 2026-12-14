/** Путь плана выводится из снимков: текущий шаг, итоги и фраза «Сейчас» для ключевых состояний. */
import { describe, expect, it } from 'vitest';
import { productionTexts } from '@shared/texts/production';
import type { ProductionWorkflowView } from '@shared/production-workflow';
import type { PackageView, ShotProduction } from '@shared/types';
import { attemptLabel, canRetryFirstFrame, canRetryWithFrames, defaultAttempt, initialAttempt, planPath } from './planPath';

const shot = (overrides: Partial<ShotProduction> = {}): ShotProduction =>
  ({ id: 'M07', lipsync: false, asset: null, packages: [], ...overrides }) as unknown as ShotProduction;
const pkg = (overrides: Partial<PackageView> = {}): PackageView =>
  ({
    dir: '/p/plan/batches/M07-attempt-02',
    relative: 'plan/batches/M07-attempt-02',
    stage: 'description_review',
    keyframes: [],
    prompt: null,
    request: null,
    speech: null,
    pendingDecision: null,
    decision: null,
    timing: null,
    ...overrides
  }) as PackageView;
const frame = (id: string, approved: boolean) => ({ id, role: 'first', time_seconds: 0, approved }) as PackageView['keyframes'][number];
const view = (overrides: Partial<ProductionWorkflowView> = {}): ProductionWorkflowView =>
  ({ proposal: null, nextFrame: null, reasons: { prepare: null, continue: null, frames: null }, ...overrides }) as ProductionWorkflowView;
const proposal = (stage: string, status: string) => ({ id: 'p', stage, status, stale: false, after: {} }) as unknown as ProductionWorkflowView['proposal'];

describe('путь плана', () => {
  it('новый план начинается с описания, будущие шаги ждут', () => {
    const path = planPath(shot(), null, view());
    expect(path.current).toBe('description');
    expect(path.tone).toBe('action');
    expect(path.steps.map((step) => step.status)).toEqual(['current', 'future', 'future', 'future', 'future', 'future']);
  });

  it('срез речи есть только у речевого плана и стоит перед запросом', () => {
    expect(planPath(shot({ lipsync: true }), null, view()).steps.map((step) => step.key)).toEqual([
      'description',
      'frames',
      'prompt',
      'speech',
      'request',
      'generation',
      'result'
    ]);
    const approved = pkg({ stage: 'prompt_review', keyframes: [frame('K01', true)], prompt: { path: 'p', approved: true, text: 'x' } });
    expect(planPath(shot({ lipsync: true }), approved, view()).current).toBe('speech');
    expect(planPath(shot(), approved, view()).current).toBe('request');
  });

  it('план из опор идёт на сборку без видеопромпта и запроса', () => {
    const still = shot({ staticShot: true });
    expect(planPath(still, null, view()).steps.map((step) => step.key)).toEqual(['description', 'frames', 'assemble', 'result']);
    const framing = pkg({ stage: 'keyframes_review', keyframes: [frame('K01', true), frame('K02', false)] });
    expect(planPath(still, framing, view()).current).toBe('frames');
    const approved = pkg({ stage: 'prompt', keyframes: [frame('K01', true), frame('K02', true)] });
    const path = planPath(still, approved, view());
    expect(path.current).toBe('assemble');
    expect(path.now).toBe('Сейчас: соберите предпросмотр из опор и примите его');
    expect(path.steps.at(-1)?.summary).toBe('После сборки');
  });

  it('ручная генерация заменяет запрос и генерацию одним шагом', () => {
    const manual = view({ manual: true });
    const keys = planPath(shot({ lipsync: true }), null, manual).steps.map((step) => step.key);
    expect(keys).toEqual(['description', 'frames', 'prompt', 'speech', 'request', 'result']);
    const speech = { path: 's.wav', recipe: 'r.json', start: 0, end: 5, lines: [] };
    const approved = pkg({ stage: 'prompt_review', keyframes: [frame('K01', true)], prompt: { path: 'p', approved: true, text: 'x' }, speech });
    const before = planPath(shot({ lipsync: true }), approved, manual);
    expect(before.current).toBe('request');
    expect(before.steps[4].title).toBe('Ручная генерация');
    // Свёрнутый шаг среза называет его границы в песне и длину.
    expect(before.steps[3].summary).toBe('Срез готов: 0:00.00–0:05.00 (5,00 с)');
    expect(before.now).toContain('соберите пакет');
    const built = pkg({
      ...approved,
      stage: 'request_choice',
      request: { mode: 'manual', attemptStatus: 'manual_pending', inputs: [], downloads: [] } as unknown as PackageView['request']
    });
    expect(planPath(shot({ lipsync: true }), built, manual).now).toContain('загрузите');
    // Задание загрузки проходит этап «отправлено»: план остаётся на шаге ручной генерации.
    expect(planPath(shot({ lipsync: true }), pkg({ ...built, stage: 'submitted' }), manual, false, true)).toMatchObject({ current: 'request', tone: 'wait' });
  });

  it('попытка своего видео — только «Своё видео» и «Результат»', () => {
    const request = (attemptStatus: string) =>
      ({ mode: 'manual', ownVideo: true, attemptStatus, inputs: [], downloads: [] }) as unknown as PackageView['request'];
    const pending = planPath(shot({ lipsync: true }), pkg({ stage: 'request_choice', request: request('manual_pending') }), view());
    expect(pending.steps.map((step) => [step.key, step.title])).toEqual([
      ['request', 'Своё видео'],
      ['result', 'Результат']
    ]);
    expect(pending).toMatchObject({ current: 'request', tone: 'action' });
    expect(pending.now).toContain('загрузите своё видео');
    const downloaded = planPath(shot({ lipsync: true }), pkg({ stage: 'downloaded', request: request('downloaded') }), view());
    expect(downloaded.current).toBe('result');
    expect(downloaded.steps[0]).toMatchObject({ status: 'done', summary: 'Видео загружено' });
  });

  it('идущий агент — ожидание, готовое предложение — ход пользователя', () => {
    expect(planPath(shot(), null, view({ proposal: proposal('description', 'running') }))).toMatchObject({ current: 'description', tone: 'wait' });
    expect(planPath(shot(), pkg(), view({ proposal: proposal('prompt', 'ready') }))).toMatchObject({ current: 'prompt', tone: 'action' });
  });

  it('принятое описание ведёт к опорам, хотя этап попытки ещё прежний', () => {
    const frames = [
      { id: 'K01', approved: false },
      { id: 'K02', approved: false }
    ] as PackageView['keyframes'];
    const accepted = pkg({ keyframes: frames, decision: { stage: 'description_review', verdict: 'approve' } as PackageView['decision'] });
    expect(planPath(shot(), accepted, null).current).toBe('frames');
    expect(planPath(shot(), pkg({ keyframes: frames }), null).current).toBe('description');
  });

  it('шапка не предлагает заблокированные действия с опорой', () => {
    const attempt = pkg({ stage: 'keyframes_review', keyframes: [frame('K01', false)] });
    const workflow = view({ nextFrame: 'K01' });
    workflow.reasons.generateFrame = 'Нет промпта.';
    expect(planPath(shot(), attempt, workflow).now).toContain('загрузите свой файл');
    workflow.reasons = { prepare: null, continue: null, frames: 'Запись запрещена.' };
    expect(planPath(shot(), attempt, workflow).now).toContain('посмотрите причину на шаге «Опоры»');
  });

  it('вопрос об опоре называет опору, опоры считаются в итоге', () => {
    const path = planPath(
      shot(),
      pkg({
        stage: 'keyframes_review',
        keyframes: [frame('K01', true), frame('K02', false)],
        pendingDecision: { stage: 'keyframes_review', question: '?', options: ['approve'], frame: 'K02' }
      }),
      view()
    );
    expect(path.current).toBe('frames');
    expect(path.now).toContain('K02');
    expect(path.steps[1].summary).toBe('Утверждено 1 из 2');
  });

  it('этапы платной опоры остаются внутри шага опор', () => {
    expect(planPath(shot(), pkg({ stage: 'image_submitted', keyframes: [frame('K01', false)] }), view()).current).toBe('frames');
  });

  it('отправленный запрос — ожидание сервиса, неизвестный исход — ход пользователя', () => {
    const request = (attemptStatus: string) => ({ kind: 'video', attemptStatus }) as PackageView['request'];
    const submitted = pkg({ stage: 'submitted', request: request('running') });
    expect(planPath(shot(), submitted, view(), false, true)).toMatchObject({ current: 'generation', tone: 'wait' });
    // После перезапуска приложения статус прежний, но ждать нечего: получение запускает пользователь.
    expect(planPath(shot(), submitted, view())).toMatchObject({ current: 'generation', tone: 'action', now: expect.stringContaining('получите результат') });
    expect(planPath(shot(), pkg({ stage: 'submitted', request: request('submission_unknown') }), view())).toMatchObject({
      current: 'generation',
      tone: 'action'
    });
  });

  it('возврат с замечанием остаётся на шаге возврата', () => {
    const returned = pkg({ stage: 'needs_revision', decision: { stage: 'prompt_review', verdict: 'revise' }, keyframes: [frame('K01', true)] });
    expect(planPath(shot(), returned, view()).current).toBe('prompt');
  });

  it('принятый план пройден целиком, в том числе без попытки', () => {
    const asset = {} as ShotProduction['asset'];
    expect(planPath(shot({ asset }), null, view())).toMatchObject({ current: 'result', finished: true, tone: 'done' });
    expect(planPath(shot(), pkg({ stage: 'accepted' }), view()).steps.every((step) => step.status === 'done')).toBe(true);
  });
});

describe('выбор попытки', () => {
  it('открывает попытку с вопросом, иначе последнюю', () => {
    const first = pkg({ dir: 'a', pendingDecision: { stage: 'prompt_review', question: '?', options: [] } });
    const last = pkg({ dir: 'b' });
    expect(defaultAttempt([first, last])?.dir).toBe('a');
    expect(defaultAttempt([pkg({ dir: 'a' }), last])?.dir).toBe('b');
    expect(defaultAttempt([])).toBeNull();
  });

  it('закрепляет попытку непринятого предложения, а не попытку с вопросом', () => {
    const asking = pkg({ dir: 'a', pendingDecision: { stage: 'prompt_review', question: '?', options: [] } });
    const packages = [asking, pkg({ dir: 'b' })];
    const proposal = (packageDir: string | null) => ({ stage: 'prompt' as const, status: 'ready' as const, stale: false, packageDir });
    expect(initialAttempt(shot({ packages, proposal: proposal('b') }))).toBe('b');
    expect(initialAttempt(shot({ packages, proposal: proposal(null) }))).toBe('__new__');
    expect(initialAttempt(shot({ packages, proposal: null }))).toBe('a');
    expect(initialAttempt(shot({ packages: [], proposal: null }))).toBeNull();
  });

  it('называет попытку по номеру папки, папку очереди — её путём', () => {
    const label = attemptLabel(pkg());
    expect(label).toBe(productionTexts.planPath.attempt({ number: '2' }));
    expect(label).toContain('2');
    expect(attemptLabel(pkg({ relative: 'plan/awaiting/M07' }))).toBe('plan/awaiting/M07');
  });
});

describe('новая попытка с теми же опорами', () => {
  const frames = [frame('K01', true), frame('K02', true)];
  const request = (overrides: Partial<NonNullable<PackageView['request']>>) => ({ attemptStatus: 'downloaded', ...overrides }) as PackageView['request'];

  it('доступна после запроса, когда все опоры утверждены и отправка завершена', () => {
    expect(canRetryWithFrames(pkg({ stage: 'downloaded', keyframes: frames, request: request({}) }))).toBe(true);
    expect(canRetryWithFrames(pkg({ stage: 'request_choice', keyframes: frames }))).toBe(true);
  });

  it('не нужна, пока опору и промпт можно вернуть на месте', () => {
    for (const stage of ['description_review', 'keyframes_review', 'prompt_review', 'image_request_choice', 'needs_revision'])
      expect(canRetryWithFrames(pkg({ stage, keyframes: frames }))).toBe(false);
  });

  it('недоступна без всех утверждённых опор, во время отправки и у своего видео', () => {
    expect(canRetryWithFrames(pkg({ stage: 'downloaded', keyframes: [] }))).toBe(false);
    expect(canRetryWithFrames(pkg({ stage: 'downloaded', keyframes: [frame('K01', true), frame('K02', false)] }))).toBe(false);
    expect(canRetryWithFrames(pkg({ stage: 'submitted', keyframes: frames, request: request({ attemptStatus: 'submission_unknown' }) }))).toBe(false);
    expect(canRetryWithFrames(pkg({ stage: 'downloaded', keyframes: frames, request: request({ ownVideo: true }) }))).toBe(false);
  });
});

describe('новая попытка только с первой опорой', () => {
  it('доступна до отправки, когда первая опора утверждена, а остальные ещё нет', () => {
    expect(canRetryFirstFrame(pkg({ stage: 'keyframes_review', keyframes: [frame('K01', true), frame('K02', false)] }))).toBe(true);
    expect(canRetryFirstFrame(pkg({ stage: 'prompt_review', keyframes: [frame('K01', true), frame('K02', true)] }))).toBe(true);
  });

  it('недоступна без утверждённой первой опоры, с одной опорой, до принятия описания и во время отправки', () => {
    expect(canRetryFirstFrame(pkg({ stage: 'keyframes_review', keyframes: [frame('K01', false), frame('K02', true)] }))).toBe(false);
    expect(canRetryFirstFrame(pkg({ stage: 'keyframes_review', keyframes: [frame('K01', true)] }))).toBe(false);
    expect(canRetryFirstFrame(pkg({ stage: 'description_review', keyframes: [frame('K01', true), frame('K02', false)] }))).toBe(false);
    const inFlight = { attemptStatus: 'submission_unknown' } as PackageView['request'];
    expect(canRetryFirstFrame(pkg({ stage: 'submitted', keyframes: [frame('K01', true), frame('K02', true)], request: inFlight }))).toBe(false);
  });

  describe('попытка по референсам', () => {
    const ref = (id: string, approved: boolean) =>
      ({ id, role: id === 'R01' ? 'start' : 'entity', entity: null, source: null, imagePath: `/p/${id}.png`, approved }) as NonNullable<
        PackageView['references']
      >[number];
    const byReferences = (overrides: Partial<PackageView> = {}): PackageView =>
      pkg({ generationMethod: 'references', stage: 'description_review', ...overrides });
    const accepted = { stage: 'description_review', verdict: 'approve' };

    it('вместо опор идёт шаг «Референсы», без описания он остаётся описанием', () => {
      const attempt = byReferences();
      expect(planPath(shot(), attempt, view()).steps.map((step) => step.key)).toEqual([
        'description',
        'references',
        'prompt',
        'request',
        'generation',
        'result'
      ]);
      expect(planPath(shot(), attempt, view()).current).toBe('description');
    });

    it('после принятого описания ждёт утверждения референсов и называет их число', () => {
      const attempt = byReferences({
        references: [ref('R01', true), ref('R02', false)],
        decision: accepted as PackageView['decision'],
        timing: { request_seconds: 5 }
      });
      const path = planPath(shot(), attempt, view());
      expect(path.current).toBe('references');
      expect(path.now).toBe('Сейчас: утвердите референсы');
      expect(path.steps[0].summary).toBe('Принято: референсов 2, запрос на 5 с');
      expect(path.steps[1].summary).toBe('Утверждено 1 из 2');
      expect(path.steps[2].summary).toBe('После референсов');
    });

    it('с утверждёнными референсами идёт к видеопромпту, а затем к запросу', () => {
      const refs = [ref('R01', true), ref('R02', true)];
      const attempt = byReferences({ references: refs, decision: accepted as PackageView['decision'] });
      expect(planPath(shot(), attempt, view()).current).toBe('prompt');
      const prompted = { ...attempt, prompt: { path: 'p', approved: true, text: 'x' } } as PackageView;
      expect(planPath(shot(), prompted, view()).current).toBe('request');
    });

    it('не предлагает повтор с опорами', () => {
      const attempt = byReferences({ stage: 'prompt_review', keyframes: [frame('K01', true), frame('K02', true)] });
      expect(canRetryWithFrames(attempt)).toBe(false);
      expect(canRetryFirstFrame(attempt)).toBe(false);
    });
  });
});

describe('попытка правки готового видео', () => {
  const edit = (overrides: Partial<NonNullable<PackageView['edit']>> = {}): NonNullable<PackageView['edit']> => ({
    from: 'kit',
    package: null,
    video: 'original',
    source: 'assets/shots/M07/original.mp4',
    startSeconds: 2,
    endSeconds: 8,
    seconds: 6,
    path: '/p/edit/source.mp4',
    request: 'Убрать куртку',
    looks: [],
    ...overrides
  });
  const byEdit = (overrides: Partial<PackageView> = {}): PackageView =>
    pkg({ generationMethod: 'edit', stage: 'keyframes_review', edit: edit(), ...overrides });

  it('идёт Правка, Видеопромпт, Запрос, Генерация, Результат и начинается с видеопромпта', () => {
    const path = planPath(shot(), byEdit(), view());
    expect(path.steps.map((step) => step.key)).toEqual(['edit', 'prompt', 'request', 'generation', 'result']);
    expect(path.steps.map((step) => step.title)).toEqual(['Правка', 'Видеопромпт', 'Запрос', 'Генерация', 'Результат']);
    expect(path.current).toBe('prompt');
    expect(path.steps[0].status).toBe('done');
    expect(path.steps[2].summary).toBe('После видеопромпта');
    expect(path.now).toBe('Сейчас: подготовьте видеопромпт с агентом');
  });

  it('с утверждённым видеопромптом идёт к запросу', () => {
    const approved = byEdit({ prompt: { path: 'p', approved: true, text: 'x' } });
    expect(planPath(shot(), approved, view()).current).toBe('request');
  });

  it('итог правки называет участок, источник и число картинок и образов', () => {
    const image = { id: 'R01', role: 'entity', entity: null, source: null, imagePath: '/p/R01.png', approved: true } as NonNullable<
      PackageView['references']
    >[number];
    expect(planPath(shot(), byEdit({ references: [image, image] }), view()).steps[0].summary).toBe('Участок 6 с из оригинала комплекта, картинок: 2');
    expect(planPath(shot(), byEdit({ edit: edit({ video: 'accepted', seconds: 4.5 }) }), view()).steps[0].summary).toBe('Участок 4,5 с из принятого ролика');
    const fromAttempt = byEdit({ edit: edit({ from: 'attempt', package: 'plan/batches/M07-attempt-03' }) });
    expect(planPath(shot(), fromAttempt, view()).steps[0].summary).toBe('Участок 6 с из попытки 3');
  });

  it('вопросы описания и опор относит к видеопромпту, повтор с опорами не предлагает', () => {
    const asked = byEdit({ pendingDecision: { stage: 'keyframes_review', question: 'Q', options: ['approve'] } });
    expect(planPath(shot(), asked, view()).current).toBe('prompt');
    const attempt = byEdit({ stage: 'prompt_review', keyframes: [frame('K01', true), frame('K02', true)] });
    expect(canRetryWithFrames(attempt)).toBe(false);
    expect(canRetryFirstFrame(attempt)).toBe(false);
  });
});
