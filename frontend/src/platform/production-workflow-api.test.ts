/**
 * Адаптер группы productionWorkflow: все методы (view, start, apply, discard, fixScenario, generateFrames,
 * importFrames) вызывают Go. Документы
 * пакета и предложения проходят через json.RawMessage без изменений. Bindings подменяются
 * целиком: Wails runtime и Go не запускаются.
 */
import { describe, expect, it, vi } from 'vitest';
import type { ProductionWorkflowStart } from '@shared/production-workflow';
import { createApi, type Bindings } from './api';

function bindings(productionWorkflow: Record<string, unknown>, production: Record<string, unknown> = {}): Bindings {
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  return {
    app: missing,
    shell: missing,
    native: missing,
    components: missing,
    jobs: missing,
    projects: missing,
    timing: missing,
    sheets: missing,
    sources: missing,
    savedLooks: missing,
    cast: missing,
    schemes: missing,
    scenario: missing,
    tools: missing,
    checks: missing,
    agents: missing,
    ai: missing,
    videoReview: missing,
    referenceImages: missing,
    environment: missing,
    media: missing,
    production: async () => production as never,
    spend: missing,
    animatic: missing,
    promptLog: missing,
    projectHistory: missing,
    montage: missing,
    montageWindow: missing,
    cameraWindow: missing,
    derivedShots: missing,
    effects: missing,
    updates: missing,
    scenarioWorkflow: missing,
    productionWorkflow: async () => productionWorkflow as never,
    events: async () => ({ on: () => () => undefined })
  } as Bindings;
}

const framePrompts = [{ id: 'K01', role: 'first', timeSeconds: 0, prompt: 'Лодка', referencePaths: [], extra: { kept: true } }];
const view = (overrides: Record<string, unknown> = {}) => ({
  project: '/клип',
  shot: 'M01',
  packageDir: null,
  busy: false,
  stage: null,
  reasons: { prepare: null, continue: 'нужен выбранный пакет с принятым описанием и опорами', frames: 'нужен выбранный пакет с принятым описанием' },
  derivedFrom: null,
  canPrepare: true,
  canContinue: false,
  canRevise: false,
  canGenerateFrames: false,
  paid: false,
  framePrompts,
  nextFrame: null,
  approvedFrameIds: [],
  problems: [],
  proposal: null,
  job: null,
  ...overrides
});

describe('window.api.productionWorkflow', () => {
  it('передаёт видео-эталон, ограничения обоих режимов и выбранную ориентацию', async () => {
    const path = '/материалы/движение.mov';
    const options = {
      source: { video: 'external', path, seconds: 7, frameRate: '24/1' },
      heroes: [],
      windowSeconds: 8,
      replace: { minSeconds: 3, maxSeconds: 10 },
      motion: { minSeconds: 3, maxSeconds: 30, imageDirectionMaxSeconds: 10 }
    };
    const ExternalEditOptions = vi.fn(async () => options);
    const CreateEdit = vi.fn(async () => view({ packageDir: '/клип/попытка', externalEditAvailable: true }));
    const api = createApi(bindings({ ExternalEditOptions, CreateEdit }));
    expect(await api.productionWorkflow.externalEditOptions('/клип', 'M01', path)).toStrictEqual(options);
    expect(ExternalEditOptions).toHaveBeenCalledWith('/клип', 'M01', path);
    const input = {
      project: '/клип',
      shot: 'M01',
      externalPath: path,
      motionDirection: 'image_direction' as const,
      shootingModel: 'test-motion',
      start: 2,
      end: 6,
      request: 'Герой повторяет танец.',
      images: [{ path: '/клип/герой.png', entity: 'hero' }],
      looks: []
    };
    expect(await api.productionWorkflow.createEdit(input)).toMatchObject({ packageDir: '/клип/попытка', externalEditAvailable: true });
    expect(CreateEdit).toHaveBeenCalledWith(input);
  });

  it('передаёт прогноз и результат консультации, а выбранную модель — при создании попытки', async () => {
    const option = { id: 'keyframes:pro', method: 'keyframes', model: 'pro', keyframeCounts: [1, 2, 3], condition: 'До трёх опор.', unavailable: '' };
    const choices = { options: [option], reason: '' };
    const running = { jobId: 'advice', status: 'running', message: '', report: null };
    const ready = {
      ...running,
      status: 'ready',
      report: { optionId: option.id, keyframes: 3, reason: 'Нужен точный стык.', warning: 'Проверьте первый кадр.', alternative: null }
    };
    const ShootingChoices = vi.fn(async () => choices);
    const StartShootingAdvice = vi.fn(async () => running);
    const ShootingAdvice = vi.fn(async () => ready);
    const Start = vi.fn(async () => view());
    const SaveOwn = vi.fn(async () => view());
    const api = createApi(bindings({ ShootingChoices, StartShootingAdvice, ShootingAdvice, Start, SaveOwn }));
    const project = '/клип';
    const shot = 'M01';
    expect(await api.productionWorkflow.shootingChoices(project, shot)).toEqual(choices);
    expect(await api.productionWorkflow.startShootingAdvice(project, shot)).toEqual(running);
    expect(await api.productionWorkflow.shootingAdvice(project, shot, running.jobId)).toEqual(ready);
    expect(ShootingChoices).toHaveBeenCalledWith(project, shot);
    expect(StartShootingAdvice).toHaveBeenCalledWith(project, shot);
    expect(ShootingAdvice).toHaveBeenCalledWith(project, shot, running.jobId);
    const selection = { project, shot, method: 'keyframes' as const, shootingModel: 'pro' };
    await api.productionWorkflow.start({ ...selection, action: 'prepare', keyframes: 3 });
    await api.productionWorkflow.saveOwn({ ...selection, stage: 'description', description: 'Герой уходит.', requestSeconds: 5, keyframes: [] });
    expect(Start).toHaveBeenCalledWith({ ...selection, action: 'prepare', keyframes: 3 });
    expect(SaveOwn).toHaveBeenCalledWith(expect.objectContaining(selection));
  });

  it('передаёт сохранённые параметры текстового повтора без подмены текущим выбором', async () => {
    const retry = { action: 'revise', note: '  Оставить паузу.  ', stage: 'description', keyframes: 0, looks: [], method: 'references' };
    const api = createApi(bindings({ View: async () => view({ retry }) }));
    const result = await api.productionWorkflow.view('/клип', 'M01');
    expect(result.retry).toBe(retry);
    expect(result.retry).toStrictEqual(retry);
    const legacy = createApi(bindings({ View: async () => view() }));
    expect(await legacy.productionWorkflow.view('/клип', 'M01')).not.toHaveProperty('retry');
  });

  it('передаёт способ, доступность модели и лист вместе с описанием и в ответе Go', async () => {
    const sheet = { path: '/клип/лист.png', notes: 'Справа — герой.' };
    const fields = { sheet, generationMethod: 'sheet', sheetAvailable: true, sheetModel: 'test-video', sheetReason: 'Проверьте длительность.' };
    const Start = vi.fn(async () => view(fields));
    const SaveOwn = vi.fn(async () => view(fields));
    const api = createApi(bindings({ Start, SaveOwn }));
    const input = { project: '/клип', shot: 'M01', method: 'sheet' as const, sheet };
    const start = { ...input, action: 'prepare' as const };
    expect(await api.productionWorkflow.start(start)).toMatchObject(fields);
    expect(Start).toHaveBeenCalledWith(start);
    const own = { ...input, stage: 'description' as const, description: 'Герой уходит.', requestSeconds: 5, approve: true };
    expect(await api.productionWorkflow.saveOwn(own)).toMatchObject(fields);
    expect(SaveOwn).toHaveBeenCalledWith(own);
  });

  it('передаёт документы как есть, а провайдеров — только при наличии', async () => {
    const proposal = { id: 'p', jobId: 'job-1', stage: 'description', status: 'ready', stale: false, before: '', after: { schemaVersion: 1 } };
    const View = vi.fn(async () => view({ proposal, imageProvider: 'test-agent' }));
    const api = createApi(bindings({ View }));
    const result = await api.productionWorkflow.view('/клип', 'M01');
    expect(View).toHaveBeenCalledWith('/клип', 'M01', '');
    expect(result.framePrompts).toBe(framePrompts);
    expect(result.proposal).toBe(proposal);
    expect(result.imageProvider).toBe('test-agent');
    expect(result).not.toHaveProperty('videoProvider');
  });

  it('сохраняет причину запрета создания опоры при доступном импорте', async () => {
    const reasons = { prepare: null, continue: null, frames: null, generateFrame: 'У опоры K01 нет промпта.' };
    const api = createApi(bindings({ View: async () => view({ reasons, nextFrame: 'K01' }) }));
    expect((await api.productionWorkflow.view('/клип', 'M01')).reasons).toStrictEqual(reasons);
  });

  it('кадры, не вошедшие в задание, передаются с новыми полями Go', async () => {
    const droppedShotFrames = { limit: 6, frames: [{ shot: 'M02', position: 'last', reason: 'continuity', newField: 1 }], newField: 'новое поле Go' };
    const api = createApi(bindings({ View: async () => view({ droppedShotFrames }) }));
    const result = await api.productionWorkflow.view('/клип', 'M01');
    expect(result.droppedShotFrames).toStrictEqual(droppedShotFrames);
  });

  it('вызывает методы Go с теми же аргументами; пакет undefined — пустая строка', async () => {
    const methods = {
      Start: vi.fn(async () => view()),
      Apply: vi.fn(async () => view()),
      ApplyAnswered: vi.fn(async () => view()),
      Discard: vi.fn(async () => view()),
      FixScenario: vi.fn(async () => view())
    };
    const api = createApi(bindings(methods));
    const input: ProductionWorkflowStart = { project: '/клип', shot: 'M01', packageDir: '/клип/plan/batches/M01-attempt-01', action: 'revise', note: 'Ветер' };
    await api.productionWorkflow.start(input);
    await api.productionWorkflow.apply('/клип', 'M01', undefined, 'p');
    await api.productionWorkflow.apply('/клип', 'M01', '/клип/plan/batches/M01-attempt-01', 'q');
    await api.productionWorkflow.applyAnswered('/клип', 'M01', undefined, 'p', 'revise', 'Короче');
    await api.productionWorkflow.discard('/клип', 'M01', undefined, 'p');
    await api.productionWorkflow.fixScenario('/клип', 'M01', undefined, 'p');
    expect(methods.Start).toHaveBeenCalledWith(input);
    expect(methods.Apply).toHaveBeenNthCalledWith(1, '/клип', 'M01', '', 'p');
    expect(methods.Apply).toHaveBeenNthCalledWith(2, '/клип', 'M01', '/клип/plan/batches/M01-attempt-01', 'q');
    expect(methods.ApplyAnswered).toHaveBeenCalledWith('/клип', 'M01', '', 'p', 'revise', 'Короче');
    expect(methods.Discard).toHaveBeenCalledWith('/клип', 'M01', '', 'p');
    expect(methods.FixScenario).toHaveBeenCalledWith('/клип', 'M01', '', 'p');
  });

  it('создание и импорт опор передают пакет и кандидатов как есть', async () => {
    const methods = { GenerateFrames: vi.fn(async () => view()), ImportFrames: vi.fn(async () => view()) };
    const api = createApi(bindings(methods));
    const images = [{ id: 'K01', path: '/кадры/K01.png' }];
    await api.productionWorkflow.generateFrames('/клип', 'M01', '/клип/plan/batches/M01-attempt-01');
    await api.productionWorkflow.importFrames('/клип', 'M01', '/клип/plan/batches/M01-attempt-01', images);
    expect(methods.GenerateFrames).toHaveBeenCalledWith('/клип', 'M01', '/клип/plan/batches/M01-attempt-01');
    expect(methods.ImportFrames).toHaveBeenCalledWith('/клип', 'M01', '/клип/plan/batches/M01-attempt-01', images);
  });

  it('создание опоры ждёт Go без срока оболочки: платная опора ждёт каталог и подготовку запроса', async () => {
    vi.useFakeTimers();
    try {
      let finish: (value: ReturnType<typeof view>) => void = () => undefined;
      const api = createApi(bindings({ GenerateFrames: () => new Promise((resolve) => (finish = resolve)) }));
      const generating = api.productionWorkflow.generateFrames('/клип', 'M01', '/клип/plan/batches/M01-attempt-01');
      await vi.advanceTimersByTimeAsync(40_000);
      finish(view());
      await expect(generating).resolves.toMatchObject({ shot: 'M01' });
    } finally {
      vi.useRealTimers();
    }
  });

  it('показывает отказ Go-сервиса его текстом', async () => {
    const error = Object.assign(new Error('Сначала выберите агента в настройках приложения.'), { name: 'RuntimeError' });
    const api = createApi(bindings({ Start: async () => Promise.reject(error) }));
    await expect(api.productionWorkflow.start({ project: '/клип', shot: 'M01', action: 'prepare' })).rejects.toMatchObject({
      code: 'SERVICE_FAILED',
      message: error.message
    });
  });

  it('запуск и применение ждут Go без срока оболочки: врезки, каталог моделей и подготовка запроса', async () => {
    vi.useFakeTimers();
    try {
      let finish: (value: ReturnType<typeof view>) => void = () => undefined;
      let applied: (value: ReturnType<typeof view>) => void = () => undefined;
      const api = createApi(
        bindings({ Start: () => new Promise((resolve) => (finish = resolve)), Apply: () => new Promise((resolve) => (applied = resolve)) })
      );
      const starting = api.productionWorkflow.start({ project: '/клип', shot: 'M01', action: 'prepare' });
      const applying = api.productionWorkflow.apply('/клип', 'M01', undefined, 'p');
      await vi.advanceTimersByTimeAsync(40_000);
      finish(view());
      applied(view({ shot: 'M02' }));
      await expect(starting).resolves.toMatchObject({ shot: 'M01' });
      await expect(applying).resolves.toMatchObject({ shot: 'M02' });
    } finally {
      vi.useRealTimers();
    }
  });
});

it('передаёт источник оценки из Go вместе с ценой запроса', async () => {
  const view = {
    token: 'quote',
    requestSha: 'request',
    verdict: 'ok',
    credits: 5,
    balance: 12,
    fromObservedCharge: true,
    priceInfo: 'По списанию от 22.12.2026.',
    reasons: [],
    looks: []
  };
  const quote = vi.fn(async () => view);
  const api = createApi(bindings({}, { Quote: quote }));
  await expect(api.production.quote('/клип', 'plan/batches/M01-attempt-01', 'request', 'decision')).resolves.toEqual(view);
  expect(quote).toHaveBeenCalledExactlyOnceWith('/клип', 'plan/batches/M01-attempt-01', 'request', 'decision');
});

it('передаёт первоначальную оценку, основание и фактическую оплату в заказе и расходе', async () => {
  const estimate = { quotedCredits: 40, priceInfo: 'По таблице от 29.11.2026.' };
  const request = { ...estimate, creditsConsumed: 60, refundedCredits: 4 };
  const entry = { ...estimate, amount: 56, refundedCredits: 4, estimated: false };
  const row = { ...estimate, amount: 50, estimated: false, userAmount: true };
  const api = createApi({
    ...bindings(
      {},
      {
        View: async () => ({ shots: [{ packages: [{ request }] }] }),
        Spend: async () => ({ entries: [entry] })
      }
    ),
    spend: async () => ({ Page: async () => ({ rows: [entry, row] }) }) as never
  });
  expect((await api.production.view('/клип')).shots[0].packages[0].request).toEqual(request);
  expect((await api.production.spend('/клип', 'M01')).entries).toEqual([entry]);
  expect((await api.spend.page('/клип')).rows).toEqual([entry, row]);
});

it('передаёт окно плана, участников и попытку, от которой ждут решения', async () => {
  const shot = { frameCount: 117, primarySubject: 'Пилот', otherParticipants: ['Самолёт'], attentionDir: '/клип/попытка', packages: [] };
  const api = createApi(bindings({}, { View: async () => ({ shots: [shot] }) }));
  expect((await api.production.view('/клип')).shots[0]).toMatchObject(shot);
});

it('передаёт выбор разрешения, проверенный результат, оба оригинала и связь оплаты с черновиком', async () => {
  const options = { model: 'preview', resolution: '1080p', models: [{ id: 'preview', resolutions: ['1080p', '480p'], parameters: [] }] };
  const draft = { draft: { expireTip: 'до 15 мая', problem: 'Истёк срок' } };
  const final = { finalSource: 'draft-id', draftPath: '/клип/черновик.mp4' };
  const prepare = vi.fn(async () => view({ packageDir: '/клип/проба' }));
  const convert = vi.fn(async () => view({ packageDir: '/клип/финал' }));
  const api = createApi(
    bindings(
      { RequestOptions: async () => options, PrepareRequest: prepare, PrepareFinal: convert },
      {
        View: async () => ({ shots: [{ packages: [{ request: draft }, { request: final }] }] }),
        AcceptedKit: async () => final,
        Spend: async () => ({ entries: [{ draftSource: true }] })
      }
    )
  );
  const change = { model: 'preview', parameters: {}, resolution: '480p' };
  expect(await api.productionWorkflow.requestOptions('/клип', 'M01', 'проба')).toEqual(options);
  await api.productionWorkflow.prepareRequest('/клип', 'M01', 'проба', change);
  expect(prepare).toHaveBeenCalledExactlyOnceWith('/клип', 'M01', 'проба', change);
  expect((await api.productionWorkflow.prepareFinal('/клип', 'M01', 'проба', 'выбор')).packageDir).toBe('/клип/финал');
  expect(convert).toHaveBeenCalledExactlyOnceWith('/клип', 'M01', 'проба', 'выбор');
  expect((await api.production.view('/клип')).shots[0].packages.map((pkg) => pkg.request)).toEqual([draft, final]);
  expect(await api.production.acceptedKit('/клип', 'M01')).toEqual(final);
  expect((await api.production.spend('/клип', 'M01')).entries[0].draftSource).toBe(true);
});
