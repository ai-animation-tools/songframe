/** Ручные ответы каталога проверяют отсутствие неявной замены монтажного черновика. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import type { MontageDraft, MontageView } from '@shared/montage';
import { montageTexts } from '@shared/texts/montage';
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
vi.mock('../../state', async (original) => {
  const { describeError } = await original<typeof import('../../state')>();
  return { useApp: () => ({ notify, describeError }) };
});
const api = { montage: { view: vi.fn(), load: vi.fn(), save: vi.fn(), apply: vi.fn(), export: vi.fn() } };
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

  it('после применения предлагает новый участок и сохраняет окна до явного выбора', async () => {
    const draft = structuredClone(render().draft);
    draft.clips[0].source_start_frame = 7;
    draft.clips[0].source_end_frame_exclusive = 55;
    render().commit(draft);
    const before = render();
    const pending = deferred<MontageView>();
    const next = catalogue('current-2');
    next.sources[0].path = 'assets/shots/M01/revisions/new/video.mp4';
    api.montage.view.mockReturnValueOnce(pending.promise).mockResolvedValue(next);
    const old = before.refreshSources();
    api.montage.apply.mockResolvedValue({ ...runningJob, status: 'done' });
    await before.apply();
    pending.resolve(catalogue());
    await old;
    const after = render();
    expect(after.sources).toEqual(next.sources);
    expect(after.draft).toEqual(draft);
    expect(after.history).toEqual(before.history);
    expect(after.exportProblem).toBe(montageTexts.sourceVersionRequired);
    after.addSource(next.sources[0].id);
    expect(render().draft.clips[0]).toMatchObject({
      path: next.sources[0].path,
      source_sha256: 'current-2',
      source_start_frame: 7,
      source_end_frame_exclusive: 55
    });
    expect(render().exportProblem).toBeNull();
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

// Поздний commit — тот же вход, которым таймлайн завершает жест над старым снимком.
describe('метаданные во время монтажного жеста', () => {
  it('сохраняет длину и расширения после жеста, отмены и повтора', () => {
    const gesture = structuredClone(render().draft);
    gesture.clips[0].source_frames = null;
    render().commit(gesture);
    const base = structuredClone(render().draft);
    render().onMetadata(base.clips[0].path, 144, base.clips[0].source_sha256);
    const before = render();
    const next = { ...base, audio: { ...base.audio, start_frame: 5, end_frame_exclusive: 53 }, note: 'сохранить' };
    before.commit(next);
    const after = render();
    expect(after.draft.clips[0].source_frames).toBe(144);
    expect(after.draft.audio).toEqual(next.audio);
    expect(after.draft).toMatchObject({ note: 'сохранить' });
    expect(after.history.past).toHaveLength(before.history.past.length + 1);
    after.dispatch({ type: 'undo' });
    expect(render().draft.audio).toEqual(base.audio);
    expect(render().draft.clips[0].source_frames).toBe(144);
    render().dispatch({ type: 'redo' });
    expect(render().draft.audio).toEqual(next.audio);
    expect(render().draft.clips[0].source_frames).toBe(144);
  });

  it('отмена жеста не создаёт правку, повтор метаданных не нужен', () => {
    const before = render();
    const clip = before.draft.clips[0];
    before.onMetadata(clip.path, 144, clip.source_sha256);
    // pointercancel не вызывает commit; вернулась только информация о выбранном источнике.
    const after = render();
    expect(after.draft.clips[0].source_frames).toBe(144);
    expect(after.history.past).toHaveLength(before.history.past.length);
    expect(after.dirty).toBe(false);
    after.commit({ ...before.draft, name: 'Следующий жест' });
    expect(render().draft.clips[0].source_frames).toBe(144);
  });

  it('кэш другого материала по прежнему пути не дописывает длину старой версии', () => {
    const before = render();
    const clip = before.draft.clips[0];
    before.onMetadata(clip.path, 12, 'другая версия');
    before.commit({ ...before.draft, name: 'Старая версия' });
    expect(render().draft.clips[0].source_frames).toBe(clip.source_frames);
    expect(render().draft.clips[0].source_end_frame_exclusive).toBe(clip.source_end_frame_exclusive);
  });
});

describe('входы применения монтажа', () => {
  // Длины совпадают и обе дорожки помещаются в исходниках. Только применение требует сохранить внешние края.
  it.each(['start', 'end', 'both'] as const)('блокирует применение при сдвиге края %s и сохраняет правку', async (edge) => {
    const draft = structuredClone(render().draft);
    if (edge === 'both') {
      draft.audio.start_frame++;
      draft.audio.end_frame_exclusive++;
    } else if (edge === 'start') {
      draft.audio.start_frame++;
      draft.clips[0].source_start_frame++;
    } else {
      draft.audio.end_frame_exclusive--;
      draft.clips[0].source_end_frame_exclusive--;
    }
    render().commit(draft);
    const page = render();
    expect(page.exportProblem).toBeNull();
    expect(page.applyProblem).toBe(montageTexts.applyOuterBounds);
    page.requestApply();
    expect(render().applyOpen).toBe(false);
    await page.apply();
    expect(notify).toHaveBeenCalledExactlyOnceWith(montageTexts.applyOuterBounds, 'error');
    expect(api.montage.apply).not.toHaveBeenCalled();
    expect(api.montage.save).not.toHaveBeenCalled();
    expect(api.montage.export).not.toHaveBeenCalled();
    expect(render().draft).toEqual(draft);
    expect(render().dirty).toBe(true);
    render().dispatch({ type: 'undo' });
    render().requestApply();
    expect(render().applyOpen).toBe(true);
  });

  it('открывает подтверждение пригодного монтажа', () => {
    render().requestApply();
    expect(render().applyOpen).toBe(true);
  });
});

const runningJob: JobInfo = {
  id: 'synthetic-job',
  kind: 'tool',
  project: '/synthetic/alpha',
  title: 'Монтаж',
  status: 'running',
  startedAt: '',
  finishedAt: null,
  log: '',
  code: null,
  steps: []
};

describe('границы источников перед экспортом', () => {
  // Оба окна по 48 кадров. Отказ должен произойти до отправки, даже при прямом вызове обработчика.
  it.each(['video', 'metadata', 'track', 'clipVersion', 'trackVersion'] as const)('сохраняет черновик и блокирует запуск при %s', async (kind) => {
    const view = catalogue();
    const draft = structuredClone(render().draft);
    if (kind === 'video') view.sources[0].frames = 47;
    if (kind === 'metadata') view.sources[0].frames = draft.clips[0].source_frames = null;
    if (kind === 'track') view.duration = 47 / 24;
    if (kind === 'clipVersion') delete draft.clips[0].source_sha256;
    if (kind === 'trackVersion') delete draft.audio.source_sha256;
    api.montage.view.mockResolvedValue(view);
    api.montage.load.mockResolvedValue(structuredClone(draft));
    await render().open('saved');
    if (kind === 'metadata') {
      const clip = draft.clips[0];
      render().onMetadata(clip.path, 47, clip.source_sha256);
      clip.source_frames = 47;
    }
    const page = render();
    expect(page.exportProblem).not.toBeNull();
    expect(page.trackNeedsSelection).toBe(kind === 'trackVersion');
    page.requestApply();
    expect(render().applyOpen).toBe(false);
    await page.exportVideo();
    await page.apply();
    expect(api.montage.export).not.toHaveBeenCalled();
    expect(api.montage.apply).not.toHaveBeenCalled();
    expect(api.montage.save).not.toHaveBeenCalled();
    expect(api.montage.view).toHaveBeenCalledTimes(2);
    expect(api.montage.load).toHaveBeenCalledTimes(1);
    expect(render().draft).toEqual(draft);
    expect(render().dirty).toBe(false);
  });

  it('разрешает ровно один экспорт на точных границах видео и трека', async () => {
    const view = catalogue();
    view.sources[0].frames = 48;
    view.duration = 2;
    api.montage.view.mockResolvedValue(view);
    await render().reopen();
    api.montage.export.mockResolvedValue({ job: runningJob, video: 'plan/batches/probe.mp4' });
    const page = render();
    const before = structuredClone(page.draft);
    expect(page.exportProblem).toBeNull();
    expect(page.exportProblemLabel).toBeNull();
    expect(page.applyProblem).toBeNull();
    await page.exportVideo();
    expect(api.montage.export).toHaveBeenCalledExactlyOnceWith(project, before);
    expect(api.montage.save).not.toHaveBeenCalled();
    expect(api.montage.apply).not.toHaveBeenCalled();
    expect(render().draft).toEqual(before);
  });

  it.each([
    ['video', montageTexts.sourceBoundsRequired, montageTexts.sourceBoundsLabel],
    ['track', montageTexts.audioPastEnd, montageTexts.pastEndLabel],
    ['clipVersion', montageTexts.sourceVersionRequired, montageTexts.sourcesNeedSelection],
    ['trackVersion', montageTexts.trackVersionRequired, montageTexts.sourcesNeedSelection]
  ])('показывает полную и краткую подписи для %s', (kind, full, label) => {
    const draft = structuredClone(render().draft);
    if (kind === 'video') draft.clips[0].source_end_frame_exclusive = 101;
    if (kind === 'track') draft.audio.end_frame_exclusive = 241;
    if (kind === 'clipVersion') delete draft.clips[0].source_sha256;
    if (kind === 'trackVersion') delete draft.audio.source_sha256;
    render().commit(draft);
    const page = render();
    expect(page.exportProblem).toBe(full);
    expect(page.exportProblemLabel).toBe(label);
    expect(page.applyProblem).toBe(full);
  });
});

/** Долгое задание и незавершённый API блокируют самих владельцев правок, включая старые обработчики. */
describe('общая занятость монтажного редактора', () => {
  it.each(['export', 'apply'] as const)('защищает историю, жест и повторный запуск во время %s', async (action) => {
    render().commit({ ...render().draft, name: 'Зафиксированная проба' });
    const before = render();
    const captured = structuredClone(before.draft);
    if (action === 'export') api.montage.export.mockResolvedValue({ job: runningJob, video: 'plan/batches/probe.mp4' });
    else api.montage.apply.mockResolvedValue(runningJob);
    await (action === 'export' ? before.exportVideo() : before.apply());
    const active = render();
    expect(active.job?.status).toBe('running');
    active.dispatch({ type: 'undo' });
    before.dispatch({ type: 'redo' });
    before.commit({ ...captured, name: 'Поздний жест', audio: { ...captured.audio, start_frame: 2 } });
    const preventDefault = vi.fn();
    for (const code of ['KeyZ', 'KeyY'])
      for (const shiftKey of [false, true]) {
        for (const handler of listeners)
          handler({ code, ctrlKey: true, shiftKey, target: { closest: () => null }, preventDefault } as unknown as KeyboardEvent);
      }
    await active.exportVideo();
    await active.apply();
    active.requestApply();
    const after = render();
    expect(after.draft).toEqual(captured);
    expect(after.history).toEqual(active.history);
    expect(after.applyOpen).toBe(false);
    expect(preventDefault).not.toHaveBeenCalled();
    expect(api.montage.export).toHaveBeenCalledTimes(action === 'export' ? 1 : 0);
    expect(api.montage.apply).toHaveBeenCalledTimes(action === 'apply' ? 1 : 0);
  });

  it('блокирует синхронные старые обработчики до первого ответа API, после завершения снова разрешает правки', async () => {
    render().commit({ ...render().draft, name: 'До сохранения' });
    const before = render();
    const pending = deferred<{ id: string; name: string; updatedAt: string }>();
    api.montage.save.mockReturnValue(pending.promise);
    const saving = before.save();
    before.dispatch({ type: 'undo' });
    before.commit({ ...before.draft, name: 'Слишком поздно' });
    await before.save();
    expect(api.montage.save).toHaveBeenCalledTimes(1);
    expect(render().draft).toEqual(before.draft);
    pending.resolve({ id: 'saved', name: before.draft.name, updatedAt: '' });
    await saving;
    render().commit({ ...render().draft, name: 'После сохранения' });
    expect(render().draft.name).toBe('После сохранения');
  });
});
