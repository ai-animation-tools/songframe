/** Ручные ответы каталога проверяют отсутствие неявной замены монтажного черновика. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { montageTexts } from '@shared/texts/montage';
import type { MontageView } from '@shared/montage';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useMontage } from './useMontage';

vi.mock('react', async (original) => {
  const mocks = (await import('../../testing/hookHarness')).hookMocks;
  return {
    ...(await original<typeof React>()),
    ...mocks,
    useReducer: (reducer: (state: unknown, action: unknown) => unknown, initial: unknown) => {
      const [value, setValue] = mocks.useState(initial);
      const dispatch = mocks.useCallback((action: unknown) => setValue((previous: unknown) => reducer(previous, action)), [reducer]);
      return [value, dispatch];
    }
  };
});
const notify = vi.fn();
const describeError = (reason: unknown) => String(reason);
vi.mock('../../state', () => ({ useApp: () => ({ notify, describeError }) }));
const api = { jobs: { get: vi.fn() }, montage: { view: vi.fn(), load: vi.fn(), save: vi.fn(), apply: vi.fn(), export: vi.fn() } };
const shots = ['M01'];
const preferred = {};
let project: string;
let harness: HookHarness;
const listeners = new Set<(event: KeyboardEvent) => void>();
const catalogue = (sha256 = 'current-1'): MontageView => ({
  scenarioStatus: 'ready',
  fps: 24,
  trackPath: 'source/song.mp3',
  trackSha256: 'song-1',
  duration: 10,
  lyricLines: [],
  lyricProblem: null,
  scenes: [{ id: 'M01', title: 'План', startFrame: 0, endFrame: 48 }],
  sources: [
    { id: 'source', scene: 'M01', title: 'План', label: 'Принятое', path: 'assets/shots/M01/video.mp4', kind: 'video', frames: 100, sha256, original: false }
  ],
  scenesSha256: 'registry',
  manifestSha256: { M01: 'manifest' },
  saved: [],
  problems: []
});
const render = () => harness.render(() => useMontage(project, shots, preferred));
beforeEach(async () => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  harness = new HookHarness();
  project = '/synthetic/alpha';
  api.montage.view.mockResolvedValue(catalogue());
  listeners.clear();
  vi.stubGlobal('window', {
    api,
    addEventListener: (_name: string, handler: (event: KeyboardEvent) => void) => listeners.add(handler),
    removeEventListener: (_name: string, handler: (event: KeyboardEvent) => void) => listeners.delete(handler)
  });
  vi.stubGlobal('document', { querySelector: () => null });
  render();
  await settle();
  render();
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** Экспорт принадлежит сеансу Go, а новый экземпляр страницы только наблюдает его итог. */
const exportedJob = (status: JobInfo['status']): JobInfo => ({
  id: 'export-alpha',
  project: '/synthetic/alpha',
  kind: 'review',
  title: 'Проба',
  status,
  startedAt: '2026-12-11T09:00:00Z',
  finishedAt: status === 'running' ? null : '2026-12-11T09:00:01Z',
  log: '',
  code: null,
  steps: [{ tool: 'build_review', label: 'Сборка', status: status === 'running' ? 'running' : 'done', code: null }]
});
const video = 'plan/batches/review-manual-synthetic/review.mp4';
async function remount(status: JobInfo['status']) {
  harness.unmount();
  harness = new HookHarness();
  api.montage.view.mockResolvedValue({ ...catalogue(), lastExport: { job: exportedJob(status), video } });
  render();
  await settle();
  return render();
}

describe('восстановление ручного MP4 в сеансе', () => {
  it('после возврата показывает готовый экспорт без нового запуска и правки черновика', async () => {
    const restored = await remount('done');
    expect(restored.video).toBe(video);
    expect(restored.job?.id).toBe('export-alpha');
    expect(restored.exportReady).toBe(true);
    expect(restored.dirty).toBe(false);
    expect(api.montage.export).not.toHaveBeenCalled();
    expect(notify).not.toHaveBeenCalled();
  });
  it('возобновляет наблюдение идущей сборки и открывает результат после terminal', async () => {
    const page = await remount('running');
    const done = exportedJob('done');
    api.jobs.get.mockResolvedValue(done);
    expect(page.exportReady).toBe(false);
    await vi.advanceTimersByTimeAsync(500);
    await settle();
    expect(render().exportReady).toBe(true);
    expect(render().video).toBe(video);
    await vi.advanceTimersByTimeAsync(2000);
    expect(notify).toHaveBeenCalledExactlyOnceWith(montageTexts.exportReady, 'success');
    expect(api.jobs.get).toHaveBeenCalledExactlyOnceWith(done.id);
    expect(api.montage.export).not.toHaveBeenCalled();
  });

  // При возврате связь с MP4 уже есть. Открывать его можно только после успешного итога.
  it.each(['failed', 'interrupted'] as const)('после возврата показывает неуспех %s и не предлагает готовый MP4', async (status) => {
    const page = await remount('running');
    const draft = structuredClone(page.draft);
    const result = { ...exportedJob(status), error: `M01: ${status}\nсборка остановлена` };
    api.jobs.get.mockResolvedValue(result);
    await vi.advanceTimersByTimeAsync(500);
    const failed = render();
    expect(failed.job).toEqual(result);
    expect(failed.exportReady).toBe(false);
    expect(failed.draft).toEqual(draft);
    expect(failed.dirty).toBe(false);
    await vi.advanceTimersByTimeAsync(2000);
    expect(api.jobs.get).toHaveBeenCalledExactlyOnceWith(result.id);
    expect(notify).toHaveBeenCalledExactlyOnceWith(montageTexts.exportFailed(result.error), 'error');
    expect(notify.mock.calls[0][0]).toContain(result.error);
    expect(api.montage.export).not.toHaveBeenCalled();
    expect(api.montage.apply).not.toHaveBeenCalled();
    expect(api.montage.save).not.toHaveBeenCalled();
  });
  it.each(['unmount', 'project', 'return'] as const)('поздний terminal после %s не сообщает чужой итог', async (change) => {
    await remount('running');
    const pending = deferred<JobInfo>();
    api.jobs.get.mockReturnValue(pending.promise);
    await vi.advanceTimersByTimeAsync(500);
    if (change === 'unmount') harness.unmount();
    else {
      project = '/synthetic/beta';
      api.montage.view.mockResolvedValue(catalogue());
      render();
      await settle();
      render();
    }
    if (change === 'return') {
      project = '/synthetic/alpha';
      render();
      await settle();
      render();
    }
    pending.resolve(exportedJob('done'));
    await settle();
    expect(notify).not.toHaveBeenCalled();
    if (change !== 'unmount') expect(render().video).toBeNull();
  });
  it('отсутствие связи в новом сеансе не подставляет прежнее видео', async () => {
    await remount('done');
    harness.unmount();
    harness = new HookHarness();
    api.montage.view.mockResolvedValue(catalogue());
    render();
    await settle();
    expect(render().exportReady).toBe(false);
    expect(render().video).toBeNull();
  });
});
