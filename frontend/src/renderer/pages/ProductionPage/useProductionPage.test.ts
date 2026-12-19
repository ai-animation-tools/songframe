import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo, ProductionView, ShotProduction } from '@shared/types';
import { deferred } from '../../testing/hookHarness';
import { useProductionPage } from './useProductionPage';

const fixture = vi.hoisted(() => ({
  states: [] as unknown[],
  refs: [] as { current: unknown }[],
  stateIndex: 0,
  refIndex: 0,
  notify: vi.fn(),
  refresh: vi.fn(async () => undefined),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
// Хук выполняет реальные операции и хранит их по ключу плана; таймеры и DOM этому контракту не нужны.
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.states)) fixture.states[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.states[index],
      (value: unknown) => {
        fixture.states[index] = typeof value === 'function' ? value(fixture.states[index]) : value;
      }
    ];
  },
  useRef: (initial: unknown) => fixture.refs[fixture.refIndex++] ?? (fixture.refs[fixture.refIndex - 1] = { current: initial }),
  useEffect: () => undefined,
  useCallback: (value: unknown) => value,
  useMemo: (calculate: () => unknown) => calculate()
}));
vi.mock('react-router-dom', () => ({ useSearchParams: () => [new URLSearchParams('shot=M01')], useNavigate: () => vi.fn() }));
vi.mock('../../state', () => ({
  useApp: () => ({ state: { current: '/project' }, notify: fixture.notify, refresh: fixture.refresh, describeError: fixture.describeError })
}));
vi.mock('../../hooks/useProjectFps', () => ({ useProjectFps: () => 30 }));

const shot = (): ShotProduction => ({
  id: 'M01',
  original: 'План',
  lipsync: false,
  derivedFrom: null,
  title: 'План',
  start: 0,
  end: 3,
  state: 'completed',
  stageLabel: '',
  staleReason: null,
  regenerateProblem: null,
  attention: null,
  packages: [],
  asset: {
    dir: '/project/assets/shots/M01',
    video: '/video.mp4',
    original: '/original.mp4',
    version: 'before',
    edit: { fps: 30, frames: 90, duration: 3, sourceInterval: [0, 3], stillAt: null, speed: '1', speedParts: [], holdFirst: 0, holdLast: 0, note: '' }
  }
});
const api = { view: vi.fn(), recut: vi.fn(), kitMedia: vi.fn(), jobs: vi.fn() };
const job: JobInfo = {
  id: 'recut-1',
  kind: 'tool',
  title: 'Участок M01',
  status: 'running',
  steps: [],
  startedAt: '2026-01-01T00:00:00Z',
  finishedAt: null,
  log: '',
  code: null
};
function Draw() {
  fixture.stateIndex = fixture.refIndex = 0;
  return useProductionPage();
}
beforeEach(() => {
  fixture.states = [];
  fixture.refs = [];
  vi.clearAllMocks();
  api.view.mockResolvedValue({ shots: [shot()], broken: [], problems: [], tools: { providers: {} } } as ProductionView);
  api.kitMedia.mockResolvedValue(null);
  api.jobs.mockResolvedValue([job]);
  vi.stubGlobal('window', { api: { production: { view: api.view, recut: api.recut, kitMedia: api.kitMedia }, jobs: { list: api.jobs } } });
});
afterEach(() => vi.unstubAllGlobals());

describe('переобрезка принятого плана', () => {
  it('показывает занятость запуска и задания под ключом плана, затем перечитывает версию видео', async () => {
    const pending = deferred<JobInfo>();
    api.recut.mockReturnValue(pending.promise);
    Draw().openRecut(shot());
    const page = Draw();
    const running = page.confirmAccept();
    await page.confirmAccept();
    Draw().closeAccept();
    expect(Draw().acceptBusy).toBe(true);
    expect(api.recut).toHaveBeenCalledTimes(1);
    expect(Draw().busyFor('')).toBe(true);
    expect(Draw().operationFor().running).toBe(true);
    expect(Draw().operationFor('/project/assets/shots/M01').running).toBeUndefined();
    pending.resolve(job);
    await running;
    expect(Draw().operationFor().job).toEqual(job);
    expect(Draw().busyFor('')).toBe(true);
    const next = shot();
    next.asset!.version = 'after';
    api.view.mockResolvedValue({ shots: [next] });
    await Draw().load();
    expect(Draw().shot?.asset?.version).toBe('after');
  });

  it('сохраняет отказ запуска у плана и введённый участок в открытом диалоге', async () => {
    const failure = new Error('Не удалось собрать новый участок.');
    api.recut.mockRejectedValue(failure);
    Draw().openRecut(shot());
    Draw().updateAcceptOptions({ mode: 'cut', cutStart: 1, cutEnd: 4 });
    const options = structuredClone(Draw().acceptance!.options);
    await Draw().confirmAccept();
    expect(Draw().acceptance).toMatchObject({ options, recut: true, error: failure.message });
    expect(Draw().operationFor().error).toBe(failure.message);
    expect(Draw().operationFor().job).toBeUndefined();
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failure.message, 'error');
    expect(api.recut).toHaveBeenCalledExactlyOnceWith('/project', 'M01', options);
    expect(api.view).not.toHaveBeenCalled();
    expect(api.jobs).not.toHaveBeenCalled();
    expect(Draw().busyFor('')).toBe(false);
  });

  it('оставляет отказ фонового задания доступным карточке плана', async () => {
    api.recut.mockResolvedValue(job);
    // Ошибка другого задания не должна попасть на карточку переобрезки.
    const failed = { ...job, status: 'failed', error: 'Ошибка публикации участка.' };
    api.jobs.mockResolvedValue([{ ...failed, id: 'other', error: 'Другой план' }, failed]);
    Draw().openRecut(shot());
    const options = structuredClone(Draw().acceptance!.options);
    await Draw().confirmAccept();
    expect(Draw().operationFor().job).toStrictEqual(failed);
    expect(Draw().operationFor().error).toBeUndefined();
    expect(api.recut).toHaveBeenCalledExactlyOnceWith('/project', 'M01', options);
    expect(api.jobs).toHaveBeenCalledOnce();
    expect(Draw().shot?.asset).toStrictEqual(shot().asset);
    expect(Draw().busyFor('')).toBe(false);
  });
});
