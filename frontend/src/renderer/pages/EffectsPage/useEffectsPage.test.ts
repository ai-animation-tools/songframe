import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { effectsTexts } from '@shared/texts/effects';
import type { EffectsView } from '@shared/effects';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useEffectsPage } from './useEffectsPage';

const fixture = vi.hoisted(() => ({ project: '/a', params: new URLSearchParams(), notify: vi.fn() }));
vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('../../state', async (original) => {
  const { describeError } = await original<typeof import('../../state')>();
  return { useApp: () => ({ state: { current: fixture.project }, notify: fixture.notify, describeError }) };
});
vi.mock('react-router-dom', () => ({
  useSearchParams: () => [
    fixture.params,
    (change: (params: URLSearchParams) => URLSearchParams) => {
      fixture.params = change(fixture.params);
    }
  ]
}));

const view = vi.fn();
const get = vi.fn();
const render = vi.fn();
let harness: HookHarness;
const draw = () => harness.render(useEffectsPage);
const info = (id: string, status: JobInfo['status']): JobInfo => ({
  id,
  status,
  project: '/a',
  kind: 'tool',
  title: id,
  error: status === 'failed' ? `Ошибка ${id}` : undefined,
  startedAt: '',
  finishedAt: null,
  log: '',
  code: null,
  steps: [{ tool: 'shot_effects', label: id, status: status === 'interrupted' ? 'failed' : status, code: null }]
});
const snapshot = (running = true): EffectsView => ({
  kinds: [],
  shots: ['M01', 'M02'].map((shot, index) => ({
    shot,
    title: shot,
    start: index,
    end: index + 1,
    fps: 24,
    frames: 24,
    source: '',
    steps: [],
    applied: false,
    output: '',
    version: '',
    stale: '',
    problem: '',
    lipsync: false,
    jobId: running ? `j${index}` : '',
    frame: '',
    lines: [],
    lyricProblem: null
  }))
});

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  fixture.project = '/a';
  fixture.params = new URLSearchParams();
  harness = new HookHarness();
  view.mockResolvedValue(snapshot());
  get.mockImplementation(async (id: string) => info(id, 'running'));
  vi.stubGlobal('window', { api: { effects: { view, render, preview: vi.fn().mockResolvedValue('frame') }, jobs: { get } } });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('наблюдение эффектов проекта', () => {
  it('восстанавливает все задания после remount и сохраняет ошибку невыбранного плана', async () => {
    draw();
    await settle();
    expect(get.mock.calls.map(([id]) => id)).toEqual(['j0', 'j1']);
    harness.unmount();
    harness = new HookHarness();
    draw();
    await settle();
    const done = info('j0', 'done');
    const failed = { ...info('j1', 'failed'), error: 'M02: свет\nнет кадра' };
    get.mockImplementation(async (id: string) => (id === done.id ? done : failed));
    await vi.advanceTimersByTimeAsync(1000);
    view.mockResolvedValue(snapshot(false));
    await vi.advanceTimersByTimeAsync(1000);
    const form = draw();
    expect(form.busy).toBe(false);
    expect(form.job).toEqual(done);
    expect(fixture.notify).toHaveBeenCalledWith(effectsTexts.applied, 'success');
    expect(fixture.notify).toHaveBeenCalledWith(failed.error, 'error');
    expect(fixture.notify).toHaveBeenCalledTimes(2);
    form.select('M02');
    expect(draw().job).toEqual(failed);
    expect(render).not.toHaveBeenCalled();
  });

  it('доводит running до terminal даже если следующий view уже убрал jobId', async () => {
    draw();
    await settle();
    view.mockResolvedValue(snapshot(false));
    get.mockImplementation(async (id: string) => info(id, 'done'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(draw().busy).toBe(false);
    expect(draw().job?.status).toBe('done');
  });

  it('сбой чтения одного задания не скрывает итог другого и повторяется следующим опросом', async () => {
    const failed = info('j1', 'failed');
    const done = info('j0', 'done');
    view.mockResolvedValueOnce(snapshot()).mockResolvedValue(snapshot(false));
    get.mockRejectedValueOnce(new Error('Временный отказ чтения')).mockResolvedValueOnce(failed);
    draw();
    await settle();
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failed.error, 'error');
    expect(draw().job).toBeNull();
    // В новом снимке уже нет обоих ID. Повторить нужно только незавершённое чтение.
    get.mockResolvedValue(done);
    await vi.advanceTimersByTimeAsync(1000);
    expect(get.mock.calls).toEqual([[done.id], [failed.id], [done.id]]);
    expect(draw().job).toEqual(done);
    expect(fixture.notify).toHaveBeenCalledTimes(2);
    expect(render).not.toHaveBeenCalled();
  });

  it('снимает ошибку чтения после восстановления связи без повторного запуска', async () => {
    const error = new Error('Временный отказ чтения');
    get.mockRejectedValueOnce(error);
    draw();
    await settle();
    expect(draw().loadError).toBe(error.message);
    expect(fixture.notify).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    expect(draw().loadError).toBeNull();
    expect(draw().job).toEqual(info('j0', 'running'));
    expect(render).not.toHaveBeenCalled();
  });

  it('после отказа рендера оставляет параметры для явного повтора', async () => {
    view.mockResolvedValue(snapshot(false));
    draw();
    await settle();
    const steps = [{ effect: 'light', given: { intensity: 15 } }];
    draw().change(steps);
    const running = info('mine', 'running');
    render.mockResolvedValueOnce(running);
    await draw().apply();
    expect(draw().reasons.apply).toBe(effectsTexts.busy);
    const failed = info(running.id, 'failed');
    get.mockResolvedValueOnce(failed);
    await vi.advanceTimersByTimeAsync(1000);
    const page = draw();
    expect(page.job).toEqual(failed);
    expect(page.draft).toEqual(steps);
    expect(page.dirty).toBe(true);
    expect(page.reasons.apply).toBeNull();
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failed.error, 'error');
    expect(render).toHaveBeenCalledExactlyOnceWith(fixture.project, 'M01', steps);
    render.mockResolvedValueOnce(info('retry', 'running'));
    await page.apply();
    expect(render).toHaveBeenCalledTimes(2);
    expect(render).toHaveBeenLastCalledWith(fixture.project, 'M01', steps);
  });

  it('отбрасывает поздний ответ после A→B→A и unmount, отменяет таймер', async () => {
    const late = deferred<EffectsView>();
    view.mockReturnValueOnce(late.promise);
    draw();
    fixture.project = '/b';
    draw();
    await settle();
    fixture.project = '/a';
    draw();
    await settle();
    late.resolve({ kinds: [], shots: [] });
    await settle();
    expect(draw().shots).toHaveLength(2);
    const pending = deferred<JobInfo>();
    get.mockReturnValue(pending.promise);
    await vi.advanceTimersByTimeAsync(1000);
    harness.unmount();
    fixture.notify.mockClear();
    pending.resolve(info('late', 'failed'));
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });
});
