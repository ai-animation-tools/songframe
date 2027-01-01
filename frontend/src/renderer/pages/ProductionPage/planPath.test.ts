/** Путь плана выводится из снимков: текущий шаг, итоги и фраза «Сейчас» для ключевых состояний. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { button, findButton } from '../../testing/productionButtons';
import { deliveryPackage, finalPackage } from '../../testing/deliveryStories';
import { workflowView } from '../../testing/productionWorkflowStories';
import { FrameActions } from './components/FrameActions';
import { PackageResume } from './components/PackageResume';
import { productionTexts } from '@shared/texts/production';
import type { ProductionWorkflowView } from '@shared/production-workflow';
import type { PackageView, ShotProduction } from '@shared/types';
import {
  attemptLabel,
  canRetryFirstFrame,
  canRetryWithFrames,
  defaultAttempt,
  initialAttempt,
  planPath,
  requestDuration,
  type PlanPath,
  type PlanStepKey
} from './planPath';

// Общий доступ к сервису открыт. Кнопки здесь ограничены только состоянием самой попытки.
vi.mock('../../state', () => ({
  useApp: () => ({ aiAccess: { image: { selected: true, available: true }, video: { selected: true, available: true } } })
}));
beforeAll(() => registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));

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
  workflowView({ reasons: { prepare: null, continue: null, frames: null }, ...overrides });
const proposal = (stage: string, status: string) => ({ id: 'p', stage, status, stale: false, after: {} }) as unknown as ProductionWorkflowView['proposal'];

const texts = productionTexts.planPath;

it('прогноз по листу уступает фактической длительности сохранённого запроса', () => {
  const attempt = pkg({ generationMethod: 'sheet', timing: { request_seconds: 6 } });
  expect(requestDuration(attempt)).toBe(7);
  const request = deliveryPackage().request!;
  for (const duration of [6, 7]) {
    expect(requestDuration({ ...attempt, request: { ...request, parameters: { duration } } })).toBe(duration);
  }
});

// Шапка и раскрытая карточка используют разные поля пути. Даже верная подсказка бесполезна, если сам шаг закрыт.
function expectCurrent(path: PlanPath, key: PlanStepKey, hint: string, tone: PlanPath['tone'] = 'action') {
  expect(path).toMatchObject({ current: key, finished: false, tone, now: texts.now({ text: hint }) });
  expect(path.steps.filter((step) => step.status === 'current').map((step) => step.key)).toEqual([key]);
}

// Получение существующего видео и ручное восстановление без ID не должны предлагать новую отправку.
function recoveryActions(attempt: PackageView) {
  const html = renderToStaticMarkup(
    createElement(PackageResume, {
      pkg: attempt,
      busy: false,
      providerAvailable: true,
      onResume: vi.fn(),
      onAttach: vi.fn(),
      onNotCreated: vi.fn()
    })
  );
  expect(findButton(html, productionTexts.packageRequest.send)).toBeUndefined();
  return html;
}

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

  it('финал по черновику начинается с готового запроса, приёмка остаётся отдельным решением', () => {
    const source = deliveryPackage();
    source.request!.draft = {};
    const prepared = planPath(shot(), finalPackage(source), view());
    expect(prepared.steps.map((step) => step.key)).toEqual(['request', 'generation', 'result']);
    expect(prepared.current).toBe('request');
    const downloaded = planPath(shot(), finalPackage(source, 'downloaded'), view());
    expect(downloaded.current).toBe('result');
    expect(downloaded.finished).toBe(false);
  });

  it('план из опор идёт на сборку без видеопромпта и запроса', () => {
    const still = shot({ staticShot: true });
    expect(planPath(still, null, view()).steps.map((step) => step.key)).toEqual(['description', 'frames', 'assemble', 'result']);
    const framing = pkg({ stage: 'keyframes_review', keyframes: [frame('K01', true), frame('K02', false)] });
    expect(planPath(still, framing, view()).current).toBe('frames');
    const approved = pkg({ stage: 'prompt', keyframes: [frame('K01', true), frame('K02', true)] });
    const path = planPath(still, approved, view());
    expectCurrent(path, 'assemble', texts.assemble);
    expect(path.steps.at(-1)).toMatchObject({ key: 'result', status: 'future', summary: texts.after.staticResult });
  });

  it('ручная генерация заменяет запрос и генерацию одним шагом', () => {
    const manual = view({ manual: true });
    const keys = planPath(shot({ lipsync: true }), null, manual).steps.map((step) => step.key);
    expect(keys).toEqual(['description', 'frames', 'prompt', 'speech', 'request', 'result']);
    const speech = { path: 's.wav', recipe: 'r.json', start: 62, end: 67, lines: [] };
    const approved = pkg({ stage: 'prompt_review', keyframes: [frame('K01', true)], prompt: { path: 'p', approved: true, text: 'x' }, speech });
    const before = planPath(shot({ lipsync: true }), approved, manual);
    expectCurrent(before, 'request', texts.buildManual);
    expect(before.steps[4].title).toBe(texts.titles.manual);
    // Ненулевое начало отличает длину среза от его конца в песне.
    const summary = before.steps[3].summary;
    expect(summary).toBe(texts.speechSummary({ start: '1:02.00', end: '1:07.00', seconds: productionTexts.productionSpeechPanel.seconds(5) }));
    for (const value of ['1:02.00', '1:07.00', '5,00']) expect(summary).toContain(value);
    const built = pkg({
      ...approved,
      stage: 'request_choice',
      request: { mode: 'manual', attemptStatus: 'manual_pending', inputs: [], downloads: [] } as unknown as PackageView['request']
    });
    expectCurrent(planPath(shot({ lipsync: true }), built, manual), 'request', texts.uploadManual);
    // Задание загрузки проходит этап «отправлено»: план остаётся на шаге ручной генерации.
    expectCurrent(planPath(shot({ lipsync: true }), pkg({ ...built, stage: 'submitted' }), manual, false, true), 'request', texts.manualUploading, 'wait');
  });

  it('попытка своего видео — только «Своё видео» и «Результат»', () => {
    const request = (attemptStatus: string) =>
      ({ mode: 'manual', ownVideo: true, attemptStatus, inputs: [], downloads: [] }) as unknown as PackageView['request'];
    const pending = planPath(shot({ lipsync: true }), pkg({ stage: 'request_choice', request: request('manual_pending') }), view());
    expect(pending.steps.map((step) => [step.key, step.title])).toEqual([
      ['request', texts.titles.ownVideo],
      ['result', texts.titles.result]
    ]);
    expectCurrent(pending, 'request', texts.uploadOwnVideo);
    const downloaded = planPath(shot({ lipsync: true }), pkg({ stage: 'downloaded', request: request('downloaded') }), view());
    expectCurrent(downloaded, 'result', texts.reviewResult);
    expect(downloaded.steps[0]).toMatchObject({ key: 'request', status: 'done', summary: texts.manualSummary });
  });

  it('различает принятый комплект и новую подготовку без папки с предложением', () => {
    const accepted = shot({ asset: { dir: '/kit', video: '/cut', original: '/original' } });
    const next = view({ proposal: proposal('description', 'running') });
    expect(planPath(accepted, null, next, false)).toMatchObject({ current: 'result', finished: true });
    expect(planPath(accepted, null, next, true)).toMatchObject({ current: 'description', tone: 'wait' });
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

  // В подсказках и с генерацией, и без неё упоминается свой файл. Различаем их по всему выбранному сообщению и номеру опоры.
  it.each([
    { mode: 'создание и импорт', canGenerateFrames: true, frames: null, generateFrame: null, hint: texts.chooseFrame({ frame: 'K02' }) },
    { mode: 'только импорт', canGenerateFrames: false, frames: null, generateFrame: 'missing prompt', hint: texts.importFrame({ frame: 'K02' }) },
    { mode: 'оба действия запрещены', canGenerateFrames: false, frames: 'scene changed', generateFrame: null, hint: texts.framesBlocked }
  ])('шапка учитывает доступность опоры — $mode', ({ canGenerateFrames, frames, generateFrame, hint }) => {
    const attempt = pkg({ stage: 'keyframes_review', keyframes: [frame('K01', true), frame('K02', false)] });
    const workflow = view({
      nextFrame: 'K02',
      canGenerateFrames,
      imageProvider: TEST_PROVIDER,
      reasons: { prepare: null, continue: null, frames, generateFrame }
    });
    const path = planPath(shot(), attempt, workflow);
    expectCurrent(path, 'frames', hint);
    if (!frames) expect(path.now).toContain('K02');

    const html = renderToStaticMarkup(
      createElement(FrameActions, {
        frame: attempt.keyframes[1],
        view: workflow,
        busy: false,
        onGenerate: vi.fn(),
        onImport: vi.fn()
      })
    );
    const prepare = productionTexts.productionFrameGenerationButton.prepareRequest({ frame: 'K02', title: testProviderInfo.title });
    expect(/<button[^>]*\bdisabled=/.test(button(html, prepare))).toBe(!canGenerateFrames);
    expect(/<button[^>]*\bdisabled=/.test(button(html, productionTexts.frameActions.own))).toBe(!!frames);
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
    expectCurrent(path, 'frames', texts.frameQuestion({ frame: 'K02' }));
    expect(path.now).toContain('K02');
    expect(path.steps[1].summary).toBe(texts.framesSummary({ approved: 1, frames: 2 }));
    expect(path.steps[1].summary?.match(/\d+/g)).toEqual(['1', '2']);
  });

  it('этапы платной опоры остаются внутри шага опор', () => {
    expect(planPath(shot(), pkg({ stage: 'image_submitted', keyframes: [frame('K01', false)] }), view()).current).toBe('frames');
  });

  it('при запуске проверки ещё нет принятого заказа', () => {
    const attempt = deliveryPackage('video', 'prepared');
    const path = planPath(shot(), attempt, view(), false, true);
    expectCurrent(path, 'request', texts.checkingRequest, 'wait');
    expect(path.steps.find((step) => step.key === 'request')?.summary).toBeNull();
  });

  it('по сохранённому ID ждёт активное получение, после перезапуска предлагает продолжить', () => {
    const request = { ...deliveryPackage('video', 'submitted').request!, attemptStatus: 'running' };
    const submitted = pkg({ stage: 'submitted', request });
    expectCurrent(planPath(shot(), submitted, view(), false, true), 'generation', texts.waitService, 'wait');
    expectCurrent(planPath(shot(), submitted, view()), 'generation', texts.receiveResult);
    expectCurrent(planPath(shot(), submitted, view({ manual: true })), 'generation', texts.receiveResult);
    const html = recoveryActions(submitted);
    expect(button(html, productionTexts.packageResume.resume)).not.toMatch(/<button[^>]*\bdisabled=/);
    expect(findButton(html, productionTexts.packageResume.upload)).toBeUndefined();
    expect(findButton(html, productionTexts.packageResume.notCreated)).toBeUndefined();
  });

  it.each(['video', 'image'] as const)('окончательная ошибка %s не предлагает продолжить получение или отправить ещё раз', (kind) => {
    const request = { ...deliveryPackage(kind, 'submitted').request!, attemptStatus: 'failed' };
    const attempt = pkg({ stage: kind === 'image' ? 'image_submitted' : 'submitted', request });
    expectCurrent(planPath(shot(), attempt, view()), kind === 'image' ? 'frames' : 'generation', productionTexts.attemptLabels.failed);
    const html = recoveryActions(attempt);
    expect(html).toContain(productionTexts.packageResume.orderFailed);
    expect(html).not.toContain('<button');
  });

  it.each(['video', 'image'] as const)('предлагает завершить локальное прикрепление %s', (kind) => {
    const request = { ...deliveryPackage(kind, 'submitted').request!, manualResult: true, generationId: null, attemptStatus: 'downloaded' };
    const attempt = pkg({ stage: kind === 'image' ? 'image_submitted' : 'submitted', request });
    expect(planPath(shot(), attempt, view()).now).toContain(productionTexts.packageResume.resume);
    expect(button(recoveryActions(attempt), productionTexts.packageResume.resume)).not.toMatch(/<button[^>]*\bdisabled=/);
  });

  it.each(['submission_unknown', 'submitting'])('без ID после остановки на %s предлагает выяснить исход, исключает повтор с опорами', (attemptStatus) => {
    const request = { kind: 'video', provider: TEST_PROVIDER, attemptStatus, generationId: null } as PackageView['request'];
    const attempt = pkg({ stage: 'submitted', request, keyframes: [frame('K01', true), frame('K02', true)] });
    const path = planPath(shot(), attempt, view());
    expectCurrent(path, 'generation', texts.unknownSubmission);
    expect(path.steps.find((step) => step.key === 'request')?.summary).toBe(
      attemptStatus === 'submitting' ? null : productionTexts.attemptLabels.submission_unknown
    );
    const html = recoveryActions(attempt);
    expect(findButton(html, productionTexts.packageResume.resume)).toBeUndefined();
    for (const label of [productionTexts.packageResume.upload, productionTexts.packageResume.notCreated])
      expect(button(html, label)).not.toMatch(/<button[^>]*\bdisabled=/);
    expect(canRetryWithFrames(attempt)).toBe(false);
    expect(canRetryFirstFrame(attempt)).toBe(false);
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

  it('называет попытку по номеру папки, папку без номера — её именем', () => {
    const label = attemptLabel(pkg());
    expect(label).toBe(productionTexts.planPath.attempt({ number: '2' }));
    expect(label).toContain('2');
    expect(attemptLabel(pkg({ relative: 'plan/awaiting/M07' }))).toBe(productionTexts.planPath.attempt({ number: 'M07' }));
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
      expectCurrent(path, 'references', texts.approveReferences);
      expect(path.steps[0]).toMatchObject({ key: 'description', status: 'done', summary: texts.descriptionReferencesSummary({ references: 2, seconds: 5 }) });
      expect(path.steps[0].summary?.match(/\d+/g)).toEqual(['2', '5']);
      expect(path.steps[1].summary).toBe(texts.referencesSummary({ approved: 1, references: 2 }));
      expect(path.steps[1].summary?.match(/\d+/g)).toEqual(['1', '2']);
      expect(path.steps[2]).toMatchObject({ key: 'prompt', status: 'future', summary: texts.after.promptByReferences });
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
    const { edit, prompt, request, generation, result } = texts.titles;
    expect(path.steps.map((step) => step.title)).toEqual([edit, prompt, request, generation, result]);
    expectCurrent(path, 'prompt', texts.preparePrompt);
    expect(path.steps[0].status).toBe('done');
    expect(path.steps[2]).toMatchObject({ status: 'future', summary: texts.after.request });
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
