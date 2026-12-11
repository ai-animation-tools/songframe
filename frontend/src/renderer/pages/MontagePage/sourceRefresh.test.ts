/** Ручные ответы каталога проверяют отсутствие неявной замены монтажного черновика. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MontageDraft, MontageView } from '@shared/montage';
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
const api = { montage: { view: vi.fn(), load: vi.fn(), save: vi.fn() } };
const shots = ['M01'];
const preferred = {};
let project: string;
let harness: HookHarness;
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
  vi.resetAllMocks();
  harness = new HookHarness();
  project = '/synthetic/alpha';
  api.montage.view.mockResolvedValue(catalogue());
  vi.stubGlobal('window', { api, addEventListener: vi.fn(), removeEventListener: vi.fn() });
  render();
  await settle();
  render();
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('адресное обновление каталога монтажа', () => {
  it('не меняет несохранённый монтаж, окна, версии и историю после ошибки выбранного файла', async () => {
    const changed: MontageDraft = {
      ...render().draft,
      name: 'Несохранённое название',
      clips: render().draft.clips.map((clip) => ({ ...clip, source_start_frame: 7, source_end_frame_exclusive: 55, note: 'не терять' }))
    };
    render().commit(changed);
    const before = render();
    expect(before.dirty).toBe(true);
    const pending = deferred<MontageView>();
    api.montage.view.mockReturnValue(pending.promise);
    const reading = before.refreshSources();
    pending.resolve(catalogue('current-2'));
    await reading;
    const after = render();
    expect(after.sources[0].sha256).toBe('current-2');
    expect(after.draft).toEqual(changed);
    expect(after.draft.clips[0].source_sha256).toBe('current-1');
    expect(after.dirty).toBe(true);
    expect(after.history).toEqual(before.history);
    expect(api.montage.save).not.toHaveBeenCalled();
  });

  it('читает свежий каталог вместе с открытием сохранённого черновика, не присваивая версии', async () => {
    const saved = structuredClone(render().draft);
    saved.clips[0].source_start_frame = 8;
    saved.clips[0].source_end_frame_exclusive = 56;
    delete saved.clips[0].source_sha256;
    delete saved.audio.source_sha256;
    api.montage.load.mockResolvedValue(saved);
    api.montage.view.mockResolvedValue(catalogue('current-2'));
    await render().open('saved-draft');
    expect(render().draft).toEqual(saved);
    expect(render().sources[0].sha256).toBe('current-2');
    expect(render().dirty).toBe(false);
    expect(api.montage.view).toHaveBeenLastCalledWith(project);
  });

  it.each(['resolve', 'reject'] as const)('поздний %s каталога чужого проекта игнорируется после возврата', async (outcome) => {
    const pending = deferred<MontageView>();
    api.montage.view.mockReturnValueOnce(pending.promise);
    const reading = render().refreshSources();
    project = '/synthetic/beta';
    render();
    await settle();
    project = '/synthetic/alpha';
    api.montage.view.mockResolvedValue(catalogue('current-3'));
    render();
    await settle();
    if (outcome === 'resolve') pending.resolve(catalogue('old-response'));
    else pending.reject(new Error('Ошибка прошлого проекта'));
    await reading;
    expect(render().sources[0].sha256).toBe('current-3');
    expect(notify).not.toHaveBeenCalled();
  });

  it('повторные ошибки медиа объединяются в одно чтение каталога', async () => {
    const pending = deferred<MontageView>();
    api.montage.view.mockClear();
    api.montage.view.mockReturnValue(pending.promise);
    const reading = render().refreshSources();
    await render().refreshSources();
    expect(api.montage.view).toHaveBeenCalledTimes(1);
    pending.resolve(catalogue('current-2'));
    await reading;
    expect(render().draft.clips[0].source_sha256).toBe('current-1');
  });
});
