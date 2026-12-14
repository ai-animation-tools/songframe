/** Настоящий hook восстанавливает вокал без моделей, аудио и платных вызовов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import type { VocalPreparationView } from '@shared/vocals';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { useVocalPreparation } from './useVocalPreparation';
import { resultOwners } from '../../../hooks/backgroundJobs';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
const describeError = (reason: unknown) => String(reason);
vi.mock('../../../state', () => ({ useApp: () => ({ describeError }) }));
const onReady = vi.fn(),
  onJob = vi.fn(),
  onBusy = vi.fn();
const api = { timing: { vocalsView: vi.fn(), selectVocal: vi.fn(), separateVocals: vi.fn(), cancel: vi.fn() }, jobs: { list: vi.fn(), get: vi.fn() } };
let harness: HookHarness;
let project: string;
const view = (selectedId: string | null = null): VocalPreparationView => ({
  sourcePath: 'source/track.wav',
  sourceSha256: 'synthetic-track',
  models: [],
  problems: [],
  selectedId,
  results: selectedId ? [{ id: selectedId, modelId: 'voc-ft', modelLabel: 'Voc FT', path: 'vocal.wav', sha256: selectedId, createdAt: '', duration: 10 }] : []
});
const job = (status: JobInfo['status']): JobInfo => ({
  id: 'vocal-alpha',
  project: '/synthetic/alpha',
  kind: 'tool',
  title: 'Вокал',
  status,
  startedAt: '2026-12-11T00:00:00Z',
  finishedAt: null,
  log: '',
  code: null,
  steps: [{ tool: 'separate_vocals', label: 'Вокал', status: status === 'running' ? 'running' : 'done', code: null }]
});
const render = () => harness.render(() => useVocalPreparation({ project, onReady, onJob, onBusy }));
beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  harness = new HookHarness();
  project = '/synthetic/alpha';
  api.jobs.list.mockResolvedValue([]);
  api.timing.vocalsView.mockResolvedValue(view());
  vi.stubGlobal('window', { api, addEventListener: vi.fn(), removeEventListener: vi.fn() });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('первичное наблюдение вокала', () => {
  it('чтение кэша следует за terminal списка даже при долгом ожидании списка', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise);
    render();
    await vi.advanceTimersByTimeAsync(2000);
    expect(api.timing.vocalsView).not.toHaveBeenCalled();
    api.timing.vocalsView.mockResolvedValue(view('готовый'));
    listed.resolve([job('done')]);
    await settle();
    expect(render().view?.selectedId).toBe('готовый');
    expect(onReady).toHaveBeenLastCalledWith(true);
    expect(api.timing.separateVocals).not.toHaveBeenCalled();
  });

  it('после отказа списка читает выбранный вокал и даёт повторить чтение без нового выделения', async () => {
    const failure = new Error('Список недоступен');
    const cached = view('selected');
    api.jobs.list.mockRejectedValueOnce(failure);
    api.timing.vocalsView.mockResolvedValue(cached);
    render();
    await settle();
    const restored = render();
    expect(restored).toMatchObject({ view: cached, job: null, busy: false, error: describeError(failure), showRetryRead: true });
    expect(onBusy).toHaveBeenLastCalledWith(false);
    expect(onReady).toHaveBeenLastCalledWith(true);
    expect(api.timing.vocalsView).toHaveBeenCalledExactlyOnceWith(project);

    // Повтор обновляет кэш проекта, не запрашивая заново список заданий и не меняя выбор.
    expect(await restored.refresh()).toBe(true);
    expect(render()).toMatchObject({ view: cached, job: null, busy: false, error: '', showRetryRead: false });
    expect(api.timing.vocalsView.mock.calls).toEqual([[project], [project]]);
    expect(api.jobs.list).toHaveBeenCalledTimes(1);
    expect(api.jobs.get).not.toHaveBeenCalled();
    expect(api.timing.separateVocals).not.toHaveBeenCalled();
    expect(api.timing.selectVocal).not.toHaveBeenCalled();
    expect(api.timing.cancel).not.toHaveBeenCalled();
  });

  it('terminal после замеченного running не заменяется поздним прежним кэшем', async () => {
    const old = deferred<VocalPreparationView>();
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    api.timing.vocalsView.mockReturnValueOnce(old.promise).mockResolvedValue(view('новый'));
    api.jobs.get.mockResolvedValue(job('done'));
    render();
    await settle();
    expect(render().job?.status).toBe('running');
    await vi.advanceTimersByTimeAsync(1000);
    old.resolve(view());
    await settle();
    expect(render().view?.selectedId).toBe('новый');
    expect(render().job?.status).toBe('done');
  });

  it('поздний список после unmount не запускает чтение', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise);
    render();
    harness.unmount();
    listed.resolve([job('running')]);
    await settle();
    expect(api.timing.vocalsView).not.toHaveBeenCalled();
    expect(onJob).toHaveBeenLastCalledWith(null);
  });

  it('поздний кэш первой A не применяется после A → B → A', async () => {
    const old = deferred<VocalPreparationView>();
    api.timing.vocalsView.mockReturnValueOnce(old.promise);
    render();
    await settle();
    project = '/synthetic/beta';
    render();
    await settle();
    project = '/synthetic/alpha';
    api.timing.vocalsView.mockResolvedValue(view('новая A'));
    render();
    await settle();
    old.resolve(view('прежняя A'));
    await settle();
    expect(render().view?.selectedId).toBe('новая A');
  });

  it('регистрирует наблюдаемый вокал до ухода, при ошибке кэша оставляет общий итог', async () => {
    api.jobs.list.mockResolvedValueOnce([job('running')]);
    render();
    await settle();
    render();
    expect(resultOwners.has(project, '/project/timing', 'tool', 'vocal-alpha')).toBe(true);
    api.jobs.get.mockResolvedValue(job('done'));
    api.timing.vocalsView.mockRejectedValueOnce(new Error('Кэш недоступен'));
    await vi.advanceTimersByTimeAsync(1000);
    render();
    expect(resultOwners.has(project, '/project/timing', 'tool', 'vocal-alpha')).toBe(false);
    harness.unmount();
    expect(resultOwners.has(project, '/project/timing', 'tool', 'vocal-alpha')).toBe(false);
  });

  it('поздний poll не отменяет явный выбор вокала', async () => {
    render();
    await settle();
    render();
    const old = deferred<VocalPreparationView>();
    api.timing.vocalsView.mockReturnValueOnce(old.promise);
    await vi.advanceTimersByTimeAsync(1000);
    api.timing.selectVocal.mockResolvedValue(view('явный выбор'));
    await render().select('явный выбор');
    old.resolve(view());
    await settle();
    expect(render().view?.selectedId).toBe('явный выбор');
  });
});

describe('отдельный итог задания вокала', () => {
  it.each(['cancel', 'failure', 'interrupted', 'done'])('опрос и прямой ответ отмены дают один итог — %s', async (phase) => {
    const running = job('running');
    const status = phase === 'done' || phase === 'interrupted' ? phase : 'failed';
    const result = {
      ...job(status),
      code: status === 'done' ? 0 : status === 'failed' ? -1 : null,
      ...(phase === 'cancel' && { cancelledByUser: true }),
      ...(status !== 'done' && { error: 'same' })
    };
    api.jobs.list.mockResolvedValue([running]);
    api.jobs.get.mockResolvedValue(result);
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(1000);
    expect(render()).toMatchObject({ job: result, error: '', showRetryRead: status !== 'done' });
    expect(api.jobs.get).toHaveBeenCalledExactlyOnceWith(running.id);
    expect(api.timing.cancel).not.toHaveBeenCalled();
    harness.unmount();
    harness = new HookHarness();
    api.timing.cancel.mockResolvedValue(result);
    render();
    await settle();
    await render().cancel();
    expect(render()).toMatchObject({ job: result, error: '', showRetryRead: false });
    expect(api.timing.cancel).toHaveBeenCalledExactlyOnceWith(running.id);
    expect(api.jobs.get).toHaveBeenCalledTimes(1);
    expect(api.timing.vocalsView).toHaveBeenCalledTimes(4);
    expect(api.timing.separateVocals).not.toHaveBeenCalled();
    expect(api.timing.selectVocal).not.toHaveBeenCalled();
  });

  it('ошибка чтения после отмены имеет приоритет до восстановления кэша', async () => {
    const stopped = { ...job('failed'), cancelledByUser: true, error: 'same' };
    api.jobs.list.mockResolvedValue([job('running')]);
    api.jobs.get.mockResolvedValue(stopped);
    render();
    await settle();
    render();
    api.timing.vocalsView.mockRejectedValueOnce(stopped.error);
    await vi.advanceTimersByTimeAsync(1000);
    expect(render()).toMatchObject({ error: stopped.error, job: stopped, showRetryRead: true });
    await vi.advanceTimersByTimeAsync(1000);
    expect(render()).toMatchObject({ error: '', job: stopped, showRetryRead: false });
    expect(api.jobs.get).toHaveBeenCalledTimes(1);
    expect(api.timing.separateVocals).not.toHaveBeenCalled();
  });
});
