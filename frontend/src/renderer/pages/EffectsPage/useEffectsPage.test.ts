import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import type { EffectsView } from '@shared/effects';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useEffectsPage } from './useEffectsPage';

const fixture = vi.hoisted(() => ({ project: '/a', params: new URLSearchParams(), notify: vi.fn(), describeError: (error: unknown) => String(error) }));
vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, notify: fixture.notify, describeError: fixture.describeError }) }));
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
    get.mockImplementation(async (id: string) => info(id, id === 'j0' ? 'done' : 'failed'));
    await vi.advanceTimersByTimeAsync(1000);
    view.mockResolvedValue(snapshot(false));
    await vi.advanceTimersByTimeAsync(1000);
    let form = draw();
    expect(form.busy).toBe(false);
    expect(form.job?.status).toBe('done');
    expect(fixture.notify).toHaveBeenCalledWith('Ошибка j1', 'error');
    form.select('M02');
    form = draw();
    expect(form.job?.status).toBe('failed');
    expect(form.job?.error).toBe('Ошибка j1');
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
    get.mockImplementation(async (id: string) => {
      if (id === 'j0') throw new Error('Временный отказ чтения');
      return info(id, 'failed');
    });
    draw();
    await settle();
    expect(fixture.notify).toHaveBeenCalledWith('Ошибка j1', 'error');
    expect(get).toHaveBeenCalledWith('j0');
    get.mockImplementation(async (id: string) => info(id, 'done'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(draw().job?.status).toBe('done');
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
