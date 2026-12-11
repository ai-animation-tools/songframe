/** Настоящий хук: управляемые ответы и эффекты проверяют чтение и автопереход без Go, файлов и медиапроцессов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo, ProductionView, ShotProduction } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { keyframePackage } from '../../testing/keyframeStories';
import { useProductionPage } from './useProductionPage';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const fixture = vi.hoisted(() => ({
  project: '/synthetic/production',
  notify: vi.fn(),
  refresh: vi.fn(async () => undefined),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, ...fixture }) }));
vi.mock('../../hooks/useProjectFps', () => ({ useProjectFps: () => 30 }));
vi.mock('react-router-dom', () => ({ useSearchParams: () => [new URLSearchParams('shot=M01')], useNavigate: () => vi.fn() }));
const api = { view: vi.fn(), jobs: vi.fn(), media: vi.fn(), cleanup: vi.fn() };
let harness: HookHarness;
let snapshot: ProductionView;
let jobs: JobInfo[];
const dir = '/synthetic/production/plan/batches/M01-new';
function shot(id: string): ShotProduction {
  return {
    id,
    title: id,
    original: id,
    lipsync: false,
    derivedFrom: null,
    start: 0,
    end: 3,
    state: 'planned',
    stageLabel: '',
    staleReason: null,
    regenerateProblem: null,
    attention: null,
    packages: [],
    asset: null
  };
}
function job(status: JobInfo['status'], kind: JobInfo['kind'] = 'regenerate'): JobInfo {
  return {
    id: 'background',
    project: fixture.project,
    kind,
    title: 'Подготовка M01',
    status,
    steps: [],
    startedAt: '2026-01-01',
    finishedAt: null,
    log: JSON.stringify({ package: dir }),
    code: null
  };
}
const render = () => harness.render(() => useProductionPage());
async function draw() {
  await settle();
  render();
  await settle();
  return render();
}
async function init() {
  render();
  return draw();
}
async function poll() {
  await vi.advanceTimersByTimeAsync(1800);
  return draw();
}
function publishUpload() {
  const pkg = keyframePackage({ dir, shot: 'M01', stage: 'downloaded', resultToken: 'uploaded', pendingDecision: null });
  pkg.request = { ...pkg.request!, attemptStatus: 'downloaded' };
  snapshot.shots[0].packages = [pkg];
}
async function startUpload() {
  const page = await init();
  page.selectPackage(dir);
  page.acceptAfterUpload(job('running', 'submit'), dir, 'M01');
  await draw();
}
beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  fixture.project = '/synthetic/production';
  harness = new HookHarness();
  jobs = [];
  snapshot = { shots: [shot('M01'), shot('M02')], broken: [], problems: [], tools: { providers: {} } } as ProductionView;
  api.view.mockImplementation(async () => structuredClone(snapshot));
  api.jobs.mockImplementation(async () => jobs);
  api.media.mockResolvedValue(null);
  api.cleanup.mockResolvedValue([]);
  vi.stubGlobal('window', { api: { production: { view: api.view, resultMedia: api.media, acceptCleanup: api.cleanup }, jobs: { list: api.jobs } } });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Чтение производства и защита автопереходов', () => {
  it('показывает первый отказ без уведомлений и восстанавливает вид явным чтением', async () => {
    api.view.mockRejectedValueOnce(new Error('Не удалось прочитать планы'));
    let page = await init();
    expect(page.view).toBeNull();
    expect(page.loadError).toBe('Не удалось прочитать планы');
    expect(fixture.notify).not.toHaveBeenCalled();
    await page.reload();
    page = await draw();
    expect(page.view?.shots).toHaveLength(2);
    expect(page.loadError).toBeNull();
  });
  it('повторяющийся отказ опроса сохраняет вид, заметку и выбор без потока уведомлений', async () => {
    let page = await init();
    const pkg = keyframePackage();
    page.setNoteFor(pkg, 'Мой черновик');
    page.setSelected('M02');
    await draw();
    api.view.mockRejectedValue(new Error('Файл недоступен'));
    await poll();
    page = await poll();
    expect(page.view?.shots).toHaveLength(2);
    expect(page.selected).toBe('M02');
    expect(page.noteFor(pkg)).toBe('Мой черновик');
    expect(page.loadError).toBe('Файл недоступен');
    expect(fixture.notify).not.toHaveBeenCalled();
    api.view.mockImplementation(async () => structuredClone(snapshot));
    page = await poll();
    expect(page.loadError).toBeNull();
  });
  it('отказ списка заданий тоже виден и не стирает успешно прочитанное производство', async () => {
    api.jobs.mockRejectedValue(new Error('История недоступна'));
    let page = await init();
    expect(page.view?.shots).toHaveLength(2);
    expect(page.loadError).toBe('История недоступна');
    api.jobs.mockResolvedValue([]);
    await page.reload();
    page = await draw();
    expect(page.loadError).toBeNull();
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it.each(['resolve', 'reject'] as const)('поздний %s старого чтения не заменяет новое', async (completion) => {
    let page = await init();
    const pending = deferred<ProductionView>();
    api.view.mockReturnValueOnce(pending.promise);
    const old = page.load();
    snapshot.shots = [shot('M03')];
    await page.load();
    if (completion === 'resolve') pending.resolve({ ...snapshot, shots: [shot('OLD')] });
    else pending.reject(new Error('Старый отказ'));
    await old;
    page = await draw();
    expect(page.view?.shots[0].id).toBe('M03');
    expect(page.loadError).toBeNull();
  });
  it.each(['resolve', 'reject'] as const)('ответ %s после A→B→A не попадает в новый проект', async (completion) => {
    const page = await init();
    const pending = deferred<ProductionView>();
    api.view.mockReturnValueOnce(pending.promise);
    const old = page.load();
    fixture.project = '/synthetic/other';
    await draw();
    fixture.project = '/synthetic/production';
    await draw();
    if (completion === 'resolve') pending.resolve({ ...snapshot, shots: [shot('OLD')] });
    else pending.reject(new Error('Старый отказ'));
    await old;
    const next = await draw();
    expect(next.view?.shots[0].id).toBe('M01');
    expect(next.loadError).toBeNull();
  });
  it('поздний отказ после unmount не порождает уведомления', async () => {
    const page = await init();
    const pending = deferred<ProductionView>();
    api.view.mockReturnValueOnce(pending.promise);
    const old = page.load();
    harness.unmount();
    pending.reject(new Error('Поздний отказ'));
    await old;
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it('повтор открывает новую попытку, когда пользователь остался на месте', async () => {
    const page = await init();
    jobs = [job('running')];
    await page.act('Повтор', async () => jobs[0], '', 'M01');
    await draw();
    snapshot.shots[0].packages = [keyframePackage({ dir, shot: 'M01' })];
    jobs = [job('done')];
    const next = await poll();
    expect(next.selected).toBe('M01');
    expect(next.packageSelection).toBe(dir);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
  it.each(['other-shot', 'return', 'other-attempt', 'filter'] as const)('завершение повтора сохраняет последующий выбор %s', async (choice) => {
    const page = await init();
    jobs = [job('running')];
    await page.act('Повтор', async () => jobs[0], '', 'M01');
    await draw();
    if (choice === 'other-shot' || choice === 'return') {
      render().setSelected('M02');
      await draw();
    }
    if (choice === 'return') {
      render().setSelected('M01');
      await draw();
    }
    if (choice === 'other-attempt') {
      render().selectPackage('__new__');
      await draw();
    }
    if (choice === 'filter') {
      render().setFilter('planned');
      await draw();
    }
    const selected = render().selected;
    const selection = render().packageSelection;
    const filter = render().filter;
    jobs = [job('done')];
    const next = await poll();
    expect(next.selected).toBe(selected);
    expect(next.packageSelection).toBe(selection);
    expect(next.filter).toBe(filter);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
    await poll();
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
  it('завершение повтора после позднего ответа запуска не возвращает ушедшего пользователя', async () => {
    const page = await init();
    const pending = deferred<JobInfo>();
    const started = page.act('Повтор', () => pending.promise, '', 'M01');
    render().setSelected('M02');
    await draw();
    pending.resolve(job('done'));
    await started;
    const next = await draw();
    expect(next.selected).toBe('M02');
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
  it('загрузка ждёт публикации результата, затем открывает приёмку на прежнем месте', async () => {
    await startUpload();
    jobs = [job('done', 'submit')];
    let page = await poll();
    expect(page.acceptDialog).toBeNull();
    publishUpload();
    page = await poll();
    expect(page.acceptDialog).toMatchObject({ shot: 'M01', dir });
  });
  it.each(['other-shot', 'return', 'other-attempt', 'filter'] as const)('завершение загрузки не открывает окно после выбора %s', async (choice) => {
    await startUpload();
    if (choice === 'other-shot' || choice === 'return') {
      render().setSelected('M02');
      await draw();
    }
    if (choice === 'return') {
      render().setSelected('M01');
      await draw();
    }
    if (choice === 'other-attempt') {
      render().selectPackage('__new__');
      await draw();
    }
    if (choice === 'filter') {
      render().setFilter('planned');
      await draw();
    }
    const selected = render().selected;
    const selection = render().packageSelection;
    publishUpload();
    jobs = [job('done', 'submit')];
    const page = await poll();
    expect(page.selected).toBe(selected);
    expect(page.packageSelection).toBe(selection);
    expect(page.acceptDialog).toBeNull();
    expect(api.media).not.toHaveBeenCalled();
  });
  it.each(['failed', 'interrupted'] as const)('загрузка %s не открывает приёмку даже при оставшемся готовом результате', async (status) => {
    await startUpload();
    publishUpload();
    jobs = [job(status, 'submit')];
    const page = await poll();
    expect(page.acceptDialog).toBeNull();
  });
  it('ответ запуска загрузки после ухода не создаёт автопереход', async () => {
    const page = await init();
    page.setSelected('M02');
    await draw();
    page.acceptAfterUpload(job('done', 'submit'), dir, 'M01');
    publishUpload();
    const next = await poll();
    expect(next.selected).toBe('M02');
    expect(next.acceptDialog).toBeNull();
  });
  it.each(['return', 'filter', 'other-attempt'] as const)('повтор до снимка не оставляет скрытый переход после %s', async (choice) => {
    const page = await init();
    jobs = [job('running')];
    await page.act('Повтор', async () => jobs[0], '', 'M01');
    await draw();
    jobs = [job('done')];
    await poll();
    if (choice === 'return') {
      render().setSelected('M02');
      await draw();
      render().setSelected('M01');
      await draw();
    }
    if (choice === 'filter') {
      render().setFilter('planned');
      await draw();
    }
    if (choice === 'other-attempt') {
      render().selectPackage('__new__');
      await draw();
    }
    const selection = render().packageSelection;
    snapshot.shots[0].packages = [keyframePackage({ dir, shot: 'M01' })];
    const next = await poll();
    expect(next.packageSelection).toBe(selection);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
  it('повтор дожидается новой папки и открывает её, если намерение не изменилось', async () => {
    const page = await init();
    jobs = [job('done')];
    await page.act('Повтор', async () => jobs[0], '', 'M01');
    await draw();
    expect(render().packageSelection).toBe('__new__');
    snapshot.shots[0].packages = [keyframePackage({ dir, shot: 'M01' })];
    expect((await poll()).packageSelection).toBe(dir);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
  it.each(['other-shot', 'return', 'other-attempt'] as const)('намерение запуска загрузки не возрождается после %s до ответа API', async (choice) => {
    const page = await init();
    const current = page.captureNavigation();
    if (choice !== 'other-attempt') {
      page.setSelected('M02');
      await draw();
    }
    if (choice === 'return') {
      render().setSelected('M01');
      await draw();
    }
    if (choice === 'other-attempt') {
      page.selectPackage('');
      await draw();
    }
    expect(current()).toBe(false);
    expect(render().acceptDialog).toBeNull();
  });
  it.each(['resolve', 'reject'] as const)('поздний %s jobs.list не затирает более новый результат', async (completion) => {
    const page = await init();
    const pending = deferred<JobInfo[]>();
    api.jobs.mockReturnValueOnce(pending.promise);
    const old = page.reload();
    jobs = [job('done')];
    await page.reload();
    if (completion === 'resolve') pending.resolve([job('running')]);
    else pending.reject(new Error('Старое чтение jobs'));
    await old;
    const next = await draw();
    expect(next.jobs[0].status).toBe('done');
    expect(next.loadError).toBeNull();
  });
  it.each(['resolve', 'reject'] as const)('ответ %s jobs.list после A→B→A игнорируется', async (completion) => {
    const page = await init();
    const pending = deferred<JobInfo[]>();
    api.jobs.mockReturnValueOnce(pending.promise);
    const old = page.reload();
    fixture.project = '/synthetic/other';
    await draw();
    fixture.project = '/synthetic/production';
    await draw();
    if (completion === 'resolve') pending.resolve([job('running')]);
    else pending.reject(new Error('Старое чтение jobs'));
    await old;
    const next = await draw();
    expect(next.jobs).toEqual([]);
    expect(next.loadError).toBeNull();
  });
});

/** Диалоги получают результат записи, а отказ обновления не превращает успех Go в повтор операции. */
describe('Производство: результат записи опоры', () => {
  it.each(['reopen', 'replace'] as const)('%s отдаёт отказ, затем успех без потери фактического результата', async (kind) => {
    const write = vi.fn().mockRejectedValueOnce(new Error('Запись опоры отклонена')).mockResolvedValueOnce(undefined);
    Object.assign(window.api.production, { reopenFrame: write, replaceFrame: write });
    const page = await init();
    const pkg = keyframePackage();
    const call = () =>
      kind === 'reopen' ? page.reopenFrame(pkg, 'K01', 'Сохранить жест', 'following') : page.replaceFrameWith(pkg, 'K01', '/synthetic/frame.png');
    await expect(call()).resolves.toBe(false);
    expect(fixture.notify).toHaveBeenCalledWith('Запись опоры отклонена', 'error');
    await expect(call()).resolves.toBe(true);
    expect(write).toHaveBeenCalledTimes(2);
  });
  it('подтверждённая запись остаётся успешной при отказе последующего refresh', async () => {
    const write = vi.fn().mockResolvedValue(undefined);
    Object.assign(window.api.production, { reopenFrame: write });
    const page = await init();
    fixture.refresh.mockRejectedValueOnce(new Error('Чтение оболочки недоступно'));
    await expect(page.reopenFrame(keyframePackage(), 'K01', 'Сохранить жест', 'frame')).resolves.toBe(true);
    expect(write).toHaveBeenCalledOnce();
  });
  it('ответ старого проекта не подтверждает диалог другого проекта', async () => {
    const response = deferred<void>();
    Object.assign(window.api.production, { reopenFrame: () => response.promise });
    const page = await init();
    const pending = page.reopenFrame(keyframePackage(), 'K01', 'Сохранить жест', 'frame');
    fixture.project = '/synthetic/other';
    render();
    response.resolve();
    await expect(pending).resolves.toBe(false);
  });
});
