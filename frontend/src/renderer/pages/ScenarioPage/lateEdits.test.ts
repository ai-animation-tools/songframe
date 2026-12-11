/** Настоящие hooks сценария и камеры с управляемыми ответами: запись, диалог и страховка без Wails/DOM. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import type { ScenesFile, ScenarioView, SceneShot } from '@shared/types';
import type { CameraWindowEvent, CameraWindowState } from '@shared/camera-window';
import { parseDraft } from '@shared/drafts';
import { useScenario } from './useScenario';
import { useDetachedCamera } from './useDetachedCamera';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('react-router-dom', () => ({ useSearchParams: () => [new URLSearchParams()] }));
const app = vi.hoisted(() => ({ state: { current: '/synthetic/scenario' }, notify: vi.fn(), refresh: vi.fn(async () => undefined), describeError: String }));
vi.mock('../../state', () => ({ useApp: () => app }));
const base: ScenesFile = {
  schema_version: 1,
  fps: 25,
  logline: 'Основа',
  sequences: [],
  scenes: [],
  audio: { path: 'source/synthetic.wav', end_seconds: '10' },
  references: {}
};
const shot: SceneShot = {
  id: 'S01',
  original: 'S01',
  sequence: 'part',
  start_frame: 0,
  end_frame_exclusive: 250,
  camera: '',
  action: '',
  continuity: '',
  references: [],
  lipsync: false,
  card: { primary_reference: '' },
  state_from: null,
  state_changes: {},
  viewpoint: { location: 'room', side: 'south', size: 'medium', fov: 40, camera: { start: [0, -4] } }
};
const api = { view: vi.fn(), validateScenes: vi.fn(), saveImpact: vi.fn(), saveScenes: vi.fn(), saveScenesKeeping: vi.fn() };
const projects = { readDraft: vi.fn(), writeDraft: vi.fn(), removeDraft: vi.fn() };
let harness: HookHarness;
let disk: string;
const render = () => harness.render(useScenario);
async function loaded() {
  render();
  await settle();
  render();
  await settle();
  return render();
}
beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  app.state.current = '/synthetic/scenario';
  harness = new HookHarness();
  disk = '';
  api.view.mockResolvedValue({
    scenes: structuredClone(base),
    cast: null,
    duration: 10,
    timing: null,
    lyrics: [],
    trackPath: null,
    problems: [],
    referencesStale: false
  } satisfies ScenarioView);
  api.validateScenes.mockResolvedValue([]);
  api.saveImpact.mockResolvedValue({ productionVersion: 'shown-version', shots: [] });
  projects.readDraft.mockResolvedValue('');
  projects.writeDraft.mockImplementation(async (_p, _k, content: string) => {
    disk = content;
  });
  projects.removeDraft.mockImplementation(async () => {
    disk = '';
  });
  vi.stubGlobal('window', { api: { scenario: api, projects } });
});
afterEach(async () => {
  harness.unmount();
  await settle();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('поздние правки сценария', () => {
  it.each(['direct', 'dialog', 'keeping', 'keep'] as const)('сохраняет позднюю точку/FOV и её страховку после ответа: %s', async (branch) => {
    let state = await loaded();
    const sent = { ...base, logline: 'Отправленный снимок', scenes: [shot] };
    state.setScenes(sent);
    state = render();
    const reply = deferred<ScenesFile>();
    api.saveScenes.mockReturnValue(reply.promise);
    api.saveScenesKeeping.mockReturnValue(reply.promise);
    if (branch !== 'direct')
      api.saveImpact.mockResolvedValue({ productionVersion: 'shown-version', shots: [{ id: 'S01', produced: true, nothingToKeep: false }] });
    let saving = state.saveScenes(branch === 'keep' ? 'keep' : 'production');
    await settle();
    state = render();
    if (branch !== 'direct') {
      await saving;
      expect(state.saveRequest).not.toBeNull();
      saving = state.confirmSaveScenes(branch === 'keeping' ? ['S01'] : []);
      await settle();
    }
    // Даже уже доставленный обработчик карты не должен терять своё изменение при позднем ответе.
    const late: ScenesFile = { ...sent, scenes: [{ ...shot, viewpoint: { ...shot.viewpoint!, fov: 55, camera: { start: [3, -7] } } }] };
    render().setScenes(late);
    render();
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual(late);
    reply.resolve({ ...sent });
    await saving;
    state = render();
    await settle();
    expect(state.scenes).toEqual(late);
    expect(state.view?.scenes).toEqual(sent);
    expect(state.scenesDirty).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)).toMatchObject({ document: late, base: JSON.stringify(sent) });
    expect(projects.removeDraft).not.toHaveBeenCalled();
    if (branch === 'keeping') expect(api.saveScenesKeeping).toHaveBeenCalledWith(app.state.current, sent, ['S01'], 'shown-version');
  });

  it('после отказа старой версии сохраняет черновик и требует новое решение по новой оценке', async () => {
    let state = await loaded();
    const sent = { ...base, logline: 'Показанный черновик', scenes: [shot] };
    state.setScenes(sent);
    state = render();
    api.saveImpact.mockResolvedValue({ productionVersion: 'version-before-acceptance', shots: [{ id: 'S01', produced: true, accepted: false }] });
    await state.saveScenes('production');
    state = render();
    expect(state.saveRequest?.productionVersion).toBe('version-before-acceptance');
    // Новая фоновая оценка не подменяет версию уже показанного диалога.
    api.saveImpact.mockResolvedValue({ productionVersion: 'version-after-acceptance', shots: [{ id: 'S01', produced: true, accepted: true }] });
    api.saveScenesKeeping.mockRejectedValueOnce(new Error('Производство изменилось. Повторите сохранение.'));
    await state.confirmSaveScenes(['S01']);
    state = render();
    expect(api.saveScenesKeeping).toHaveBeenLastCalledWith(app.state.current, sent, ['S01'], 'version-before-acceptance');
    expect(state.scenes).toEqual(sent);
    expect(state.scenesDirty).toBe(true);
    expect(state.saveRequest?.productionVersion).toBe('version-before-acceptance');
    state.cancelSaveScenes();
    state = render();
    await state.saveScenes('production');
    state = render();
    expect(state.saveRequest?.productionVersion).toBe('version-after-acceptance');
    api.saveScenes.mockResolvedValue(sent);
    await state.confirmSaveScenes([]);
    expect(api.saveScenes).toHaveBeenLastCalledWith(app.state.current, sent, 'production', 'version-after-acceptance');
  });

  it('без поздних правок принимает ответ и удаляет страховку сохранённого снимка', async () => {
    let state = await loaded();
    const sent = { ...base, logline: 'Сохранить' };
    state.setScenes(sent);
    state = render();
    await vi.advanceTimersByTimeAsync(500);
    expect(disk).not.toBe('');
    api.saveScenes.mockResolvedValue({ ...sent });
    await state.saveScenes('production');
    state = render();
    await settle();
    expect(state.scenesDirty).toBe(false);
    expect(disk).toBe('');
  });

  it('после отказа Save оставляет поздний черновик и страховку', async () => {
    let state = await loaded();
    state.setScenes({ ...base, logline: 'Отправить' });
    state = render();
    const reply = deferred<ScenesFile>();
    api.saveScenes.mockReturnValue(reply.promise);
    const saving = state.saveScenes('production');
    await settle();
    const late = { ...base, logline: 'После отправки' };
    render().setScenes(late);
    render();
    reply.reject(new Error('нет места'));
    await saving;
    state = render();
    await vi.advanceTimersByTimeAsync(500);
    expect(state.scenes).toEqual(late);
    expect(parseDraft(disk)?.document).toEqual(late);
    expect(state.scenesDirty).toBe(true);
  });

  it('поздняя правка во время сохранения перед агентом не разрешает запуск и остаётся черновиком', async () => {
    let state = await loaded();
    const sent = { ...base, logline: 'Перед агентом' };
    state.setScenes(sent);
    state = render();
    const reply = deferred<ScenesFile>();
    api.saveScenes.mockReturnValue(reply.promise);
    const saving = state.resolveWorkflowDrafts('save');
    await settle();
    const late = { ...sent, logline: 'Ещё правка' };
    render().setScenes(late);
    render();
    reply.resolve(sent);
    expect(await saving).toBe(false);
    state = render();
    expect(state.scenes).toEqual(late);
    expect(state.scenesDirty).toBe(true);
  });
});

describe('обычное сохранение перед проверкой и проходом', () => {
  /** Затронутый принятый план требует того же выбора, что и кнопка сохранения страницы. */
  async function waitingSave() {
    let state = await loaded();
    const sent = { ...base, logline: 'Сохранить перед продолжением', scenes: [shot] };
    state.setScenes(sent);
    state = render();
    api.saveImpact.mockResolvedValue({ productionVersion: 'shown-version', shots: [{ id: 'S01', produced: true, accepted: true }] });
    const continuation = vi.fn();
    const waiting = state.resolveWorkflowDrafts('save').then((saved) => {
      if (saved) continuation();
      return saved;
    });
    await settle();
    state = render();
    expect(state.saveRequest?.scenes).toEqual(sent);
    expect(state.busy).toBe(false);
    expect(continuation).not.toHaveBeenCalled();
    expect(api.saveScenes).not.toHaveBeenCalled();
    expect(api.saveScenesKeeping).not.toHaveBeenCalled();
    return { state, sent, waiting, continuation };
  }

  it.each([{ keep: [] }, { keep: ['S01'] }])('продолжает только после подтверждения и записи показанного снимка, $keep', async ({ keep }) => {
    const { state, sent, waiting, continuation } = await waitingSave();
    api.saveScenes.mockResolvedValue(sent);
    api.saveScenesKeeping.mockResolvedValue(sent);
    await state.confirmSaveScenes(keep);
    expect(await waiting).toBe(true);
    expect(continuation).toHaveBeenCalledTimes(1);
    if (keep.length) expect(api.saveScenesKeeping).toHaveBeenCalledWith(app.state.current, sent, keep, 'shown-version');
    else expect(api.saveScenes).toHaveBeenCalledWith(app.state.current, sent, 'production', 'shown-version');
    expect(render().saveRequest).toBeNull();
  });

  it('отмена возвращает к прежнему черновику без записи и продолжения', async () => {
    const { state, sent, waiting, continuation } = await waitingSave();
    state.cancelSaveScenes();
    expect(await waiting).toBe(false);
    expect(continuation).not.toHaveBeenCalled();
    expect(render().scenes).toEqual(sent);
    expect(render().scenesDirty).toBe(true);
    expect(render().saveRequest).toBeNull();
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual(sent);
  });

  it('нормализованный ответ после перерисовки во время refresh разрешает продолжение без ложной поздней правки', async () => {
    const { state, sent, waiting, continuation } = await waitingSave();
    api.saveScenes.mockResolvedValue({ ...sent, references: { room: { name: 'Комната', path: 'source/synthetic.png' } } });
    // Настоящий refresh может перерисовать страницу до возврата из writeScenes: ref уже содержит saved, а не draft.
    app.refresh.mockImplementationOnce(async () => {
      render();
    });
    await state.confirmSaveScenes();
    expect(await waiting).toBe(true);
    expect(continuation).toHaveBeenCalledTimes(1);
    expect(render().scenesDirty).toBe(false);
  });

  it('ошибка записи держит ожидание и выбор для успешного повтора', async () => {
    const { state, sent, waiting, continuation } = await waitingSave();
    api.saveScenesKeeping.mockRejectedValueOnce(new Error('нет места')).mockResolvedValueOnce(sent);
    await state.confirmSaveScenes(['S01']);
    expect(render().saveRequest?.productionVersion).toBe('shown-version');
    expect(continuation).not.toHaveBeenCalled();
    expect(render().scenesDirty).toBe(true);
    await render().confirmSaveScenes(['S01']);
    expect(await waiting).toBe(true);
    expect(continuation).toHaveBeenCalledTimes(1);
  });

  it('новая версия требует нового окна и нового решения перед продолжением', async () => {
    const { state, sent, waiting, continuation } = await waitingSave();
    api.saveScenesKeeping.mockRejectedValueOnce(new Error('Производство изменилось'));
    await state.confirmSaveScenes(['S01']);
    expect(continuation).not.toHaveBeenCalled();
    render().cancelSaveScenes();
    expect(await waiting).toBe(false);
    api.saveImpact.mockResolvedValue({ productionVersion: 'new-version', shots: [{ id: 'S01', produced: true, accepted: true }] });
    const next = render().resolveWorkflowDrafts('save');
    await settle();
    expect(render().saveRequest?.productionVersion).toBe('new-version');
    api.saveScenes.mockResolvedValue(sent);
    await render().confirmSaveScenes([]);
    expect(await next).toBe(true);
    expect(api.saveScenes).toHaveBeenCalledWith(app.state.current, sent, 'production', 'new-version');
  });

  it.each(['dialog', 'write'] as const)('поздняя правка при ожидании %s сохраняется и не разрешает продолжение', async (phase) => {
    const { state, sent, waiting, continuation } = await waitingSave();
    const reply = deferred<ScenesFile>();
    api.saveScenesKeeping.mockReturnValue(reply.promise);
    const writing = phase === 'write' ? state.confirmSaveScenes(['S01']) : null;
    await settle();
    const late = { ...sent, logline: 'Правка после открытия окна' };
    render().setScenes(late);
    render();
    const saving = writing ?? render().confirmSaveScenes(['S01']);
    reply.resolve(sent);
    await saving;
    expect(await waiting).toBe(false);
    expect(continuation).not.toHaveBeenCalled();
    expect(render().scenes).toEqual(late);
    expect(render().view?.scenes).toEqual(sent);
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual(late);
  });

  it.each(['project', 'unmount'] as const)('завершает ожидание без продолжения при %s', async (reason) => {
    const { waiting, continuation } = await waitingSave();
    if (reason === 'unmount') harness.unmount();
    else {
      app.state.current = '/synthetic/other';
      render();
      expect(render().saveRequest).toBeNull();
    }
    expect(await waiting).toBe(false);
    expect(continuation).not.toHaveBeenCalled();
    expect(api.saveScenes).not.toHaveBeenCalled();
    expect(api.saveScenesKeeping).not.toHaveBeenCalled();
  });
});

describe('отдельная камера', () => {
  it('игнорирует FOV при busy и после закрытия карты, затем снова разрешает ввод', async () => {
    let listener!: (event: CameraWindowEvent) => void;
    const send = vi.fn();
    const onFov = vi.fn();
    const cameraWindow = {
      onMessage: (fn: typeof listener) => {
        listener = fn;
        return vi.fn();
      },
      onClosed: () => vi.fn(),
      open: vi.fn(async (_session: string) => undefined),
      close: vi.fn(async () => undefined),
      send
    };
    vi.stubGlobal('window', { api: { cameraWindow } });
    const state = { editable: true } as CameraWindowState;
    const camera = (value: CameraWindowState | null) => harness.render(() => useDetachedCamera(value, { onFov, onError: vi.fn() }));
    camera(state).open();
    const session = cameraWindow.open.mock.calls[0][0];
    listener({ session, message: { type: 'ready' } });
    listener({ session, message: { type: 'fov', fov: 40 } });
    expect(onFov).toHaveBeenCalledWith(40);
    camera({ ...state, editable: false });
    listener({ session, message: { type: 'fov', fov: 55 } });
    expect(send).toHaveBeenLastCalledWith({ type: 'state', state: { editable: false } });
    expect(onFov).toHaveBeenCalledTimes(1);
    camera(state);
    listener({ session, message: { type: 'fov', fov: 60 } });
    expect(onFov).toHaveBeenCalledWith(60);
    camera(null);
    listener({ session, message: { type: 'fov', fov: 70 } });
    expect(onFov).toHaveBeenCalledTimes(2);
  });
});
