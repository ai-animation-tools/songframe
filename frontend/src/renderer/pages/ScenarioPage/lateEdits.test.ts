/** Настоящие hooks сценария и камеры с управляемыми ответами: запись, диалог и страховка без Wails/DOM. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import type { ScenesFile, ScenarioView, SceneShot } from '@shared/types';
import type { CameraWindowEvent, CameraWindowState } from '@shared/camera-window';
import { parseDraft } from '@shared/drafts';
import { scenarioTexts } from '@shared/texts/scenario';
import { useSceneDraft } from './useSceneDraft';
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
const api = {
  view: vi.fn(),
  validateScenes: vi.fn(),
  saveImpact: vi.fn(),
  saveWithPrevious: vi.fn(),
  saveScenes: vi.fn(),
  saveScenesKeeping: vi.fn(),
  brief: vi.fn(async () => null)
};
const pickFolder = vi.fn();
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
const initialView: ScenarioView = {
  previousFolders: [],
  scenes: base,
  cast: null,
  duration: 10,
  timing: null,
  lyrics: [],
  trackPath: null,
  problems: [],
  referencesStale: false
};
beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  app.state.current = '/synthetic/scenario';
  harness = new HookHarness();
  disk = '';
  api.view.mockResolvedValue(structuredClone(initialView));
  api.validateScenes.mockResolvedValue([]);
  api.saveImpact.mockResolvedValue({ productionVersion: 'shown-version', shots: [] });
  projects.readDraft.mockResolvedValue('');
  projects.writeDraft.mockImplementation(async (_p, _k, content: string) => {
    disk = content;
  });
  projects.removeDraft.mockImplementation(async () => {
    disk = '';
  });
  vi.stubGlobal('window', { api: { scenario: api, projects, dialog: { pickFolder } } });
});
afterEach(async () => {
  harness.unmount();
  await settle();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('объединение планов в черновике', () => {
  // Выбран средний план. Смена выбора на первый и запись того же документа тоже будут видны по вызовам.
  function merge(state_from: SceneShot['state_from']) {
    const document = {
      ...base,
      scenes: [
        { ...shot, end_frame_exclusive: 50 },
        { ...shot, id: 'S02', start_frame: 50, end_frame_exclusive: 150, state_from },
        { ...shot, id: 'S03', start_frame: 150, state_changes: { after: { hero: { pose: 'standing' } } } }
      ]
    };
    const snapshot = structuredClone(document);
    const setScenes = vi.fn();
    const setSelected = vi.fn();
    const editor = harness.render(function Editor() {
      return useSceneDraft(document, 'S02', setScenes, setSelected, app.notify);
    });
    editor.merge(1);
    expect(document).toStrictEqual(snapshot);
    expect(api.saveScenes).not.toHaveBeenCalled();
    expect(api.saveScenesKeeping).not.toHaveBeenCalled();
    return { setScenes, setSelected, snapshot };
  }

  it.each([
    ['S03', scenarioTexts.shot.mergeStateRemoved({ shot: 'S02', source: 'S03' })],
    ['S02', scenarioTexts.shot.mergeStateInvalid({ shot: 'S02' })],
    ['missing', scenarioTexts.shot.mergeStateInvalid({ shot: 'S02' })],
    [{ scene: 'S01', phase: 'same' }, scenarioTexts.shot.mergeStateSame({ shot: 'S02' })]
  ] as const)('при ссылке %j только предупреждает о конфликте', (source, message) => {
    const { setScenes, setSelected } = merge(source);
    expect(setScenes).not.toHaveBeenCalled();
    expect(setSelected).not.toHaveBeenCalled();
    expect(app.notify.mock.calls).toEqual([[message, 'warning']]);
    expect(message).toContain('S02');
    if (source === 'S03') expect(message).toContain('S03');
  });

  it('при допустимой ссылке меняет только черновик и оставляет выбранный код', () => {
    const { setScenes, setSelected, snapshot } = merge('S01');
    const [first, selected, last] = snapshot.scenes;
    const merged = { ...selected, end_frame_exclusive: last.end_frame_exclusive, state_changes: last.state_changes, references: ['—'] };
    expect(setScenes.mock.calls).toEqual([[{ ...snapshot, scenes: [first, merged] }]]);
    expect(setSelected.mock.calls).toEqual([['S02']]);
    expect(app.notify).not.toHaveBeenCalled();
  });
});

describe('обновление карты при записи сценария', () => {
  // В ответе записи новый путь. Позднюю правку нужно страховать относительно именно этого документа.
  const initial = {
    ...base,
    scenes: ['M01', 'M02'].map((id) => ({ ...shot, id, original: id })),
    references: { room: { name: 'Комната', path: 'old.png' } }
  };
  const saved = { ...initial, references: { room: { name: 'Комната', path: 'new.png' } } };
  const problems = ['A', 'B', 'A'];

  async function selectedPlan() {
    api.view.mockResolvedValueOnce({ ...initialView, scenes: initial, problems: [...problems], referencesStale: true } satisfies ScenarioView);
    const state = await loaded();
    state.setSelected('M02');
    return render();
  }

  // Оба способа записи обновляют основу из ответа, не запрашивая вид повторно.
  function afterSave() {
    const done = render();
    expect(done.view).toMatchObject({ scenes: saved, referencesStale: false, problems });
    expect(done.selected).toBe('M02');
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(api.saveScenes.mock.calls.length + api.saveScenesKeeping.mock.calls.length).toBe(1);
    return done;
  }

  it('обычная запись без правок сохраняет выбор и сообщения', async () => {
    const state = await selectedPlan();
    expect(state.scenesDirty).toBe(false);
    api.saveScenes.mockResolvedValueOnce(saved);
    await state.saveScenes('production');
    const done = afterSave();
    expect(api.saveScenes).toHaveBeenCalledWith(app.state.current, initial, 'production', 'shown-version');
    expect(done.scenes).toEqual(saved);
    expect(done.scenesDirty).toBe(false);
  });

  it('выборочная запись сохраняет позднюю правку относительно обновлённой карты', async () => {
    const state = await selectedPlan();
    api.saveImpact.mockResolvedValueOnce({ productionVersion: 'shown-version', shots: [{ id: 'M02', produced: true, nothingToKeep: false }] });
    const reply = deferred<ScenesFile>();
    api.saveScenesKeeping.mockReturnValueOnce(reply.promise);
    await state.saveScenes('production');
    const writing = render().confirmSaveScenes(['M02']);
    await settle();
    expect(api.saveScenesKeeping).toHaveBeenCalledWith(app.state.current, initial, ['M02'], 'shown-version');
    const late = { ...initial, logline: 'Поздняя правка' };
    render().setScenes(late);
    render();
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual(late);
    reply.resolve(saved);
    await writing;
    const done = afterSave();
    expect(done.scenes).toEqual(late);
    expect(done.scenesDirty).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)).toMatchObject({ document: late, base: JSON.stringify(saved) });
    expect(projects.removeDraft).not.toHaveBeenCalled();
  });

  it('при отказе оставляет предупреждение, выбор и страховку черновика', async () => {
    const state = await selectedPlan();
    const draft = { ...initial, logline: 'Оставить' };
    state.setScenes(draft);
    api.saveScenes.mockRejectedValueOnce(new Error('нет места'));
    await render().saveScenes('production');
    const done = render();
    expect(done.view).toMatchObject({ scenes: initial, referencesStale: true, problems });
    expect(done.selected).toBe('M02');
    expect(done.scenes).toEqual(draft);
    expect(done.scenesDirty).toBe(true);
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(api.saveScenes).toHaveBeenCalledTimes(1);
    expect(api.saveScenesKeeping).not.toHaveBeenCalled();
    expect(app.notify).toHaveBeenCalledWith(expect.anything(), 'error');
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)).toMatchObject({ document: draft, base: JSON.stringify(initial) });
  });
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

describe('общий черновик предыдущих клипов и сценария', () => {
  const first = { part: { id: 'a', title: 'Маяк' }, path: '/clips/Вечер' };
  const second = { part: { id: 'b', title: 'Порт' }, path: '/clips/Утро' };
  const folders = [first, second];
  const saved = { ...base, story: { previousParts: folders.map((row) => row.part) } };
  const existing = { ...initialView, scenes: saved, previousFolders: folders, referencesStale: true };

  it('отмена и ошибка выбора не меняют список, повтор добавляет новую строку до записи', async () => {
    api.view.mockResolvedValueOnce(existing);
    pickFolder.mockResolvedValueOnce(null).mockRejectedValueOnce(new Error('Диалог недоступен')).mockResolvedValueOnce('/clips/Ночь');
    await (await loaded()).pickPreviousFolder(first.part.id);
    expect(render().scenesDirty).toBe(false);
    await render().pickPreviousFolder();
    expect(app.notify).toHaveBeenCalledWith(expect.stringContaining('Диалог недоступен'), 'error');
    expect(render().folders).toEqual(folders);
    expect(render().busy).toBe(false);
    await render().pickPreviousFolder();
    expect(render().folders).toEqual([...folders, { part: { id: expect.any(String), title: '' }, path: '/clips/Ночь' }]);
    expect(render().foldersOnly).toBe(true);
    expect(api.saveWithPrevious).not.toHaveBeenCalled();
  });

  it('сохраняет только путь без нормализации, оценки и сброса предупреждения о карте', async () => {
    api.view.mockResolvedValueOnce(existing);
    const state = await loaded();
    const moved = [{ ...first, path: '/clips/Перенос' }, second];
    pickFolder.mockResolvedValueOnce(moved[0].path);
    await state.pickPreviousFolder(first.part.id);
    expect(render().foldersOnly).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual({ document: null, folders: moved });
    api.saveWithPrevious.mockResolvedValueOnce(saved);
    expect(await render().resolveWorkflowDrafts('save')).toBe(true);
    expect(api.saveImpact).not.toHaveBeenCalled();
    expect(api.saveWithPrevious).toHaveBeenCalledWith(app.state.current, null, moved, 'production', [], '');
    expect(render().view).toEqual({ ...existing, previousFolders: moved });
    expect(render().scenesDirty).toBe(false);
  });

  it('восстанавливает список без сценария, не запускает проход после отказа и повторяет тот же ввод', async () => {
    api.view.mockResolvedValue({ ...initialView, scenes: null });
    (await loaded()).setFolders(folders);
    render();
    harness.unmount();
    await settle();
    harness = new HookHarness();
    projects.readDraft.mockResolvedValueOnce(disk);
    (await loaded()).draftBackup.restore();
    expect(render().folders).toEqual(folders);
    api.saveWithPrevious.mockRejectedValueOnce(new Error('Нет доступа')).mockResolvedValueOnce(saved);
    expect(await render().resolveWorkflowDrafts('save')).toBe(false);
    expect(render().view?.scenes).toBeNull();
    expect(render().scenesDirty).toBe(true);
    expect(await render().resolveWorkflowDrafts('save')).toBe(true);
    expect(api.saveWithPrevious.mock.calls).toEqual(Array(2).fill([app.state.current, null, folders, 'production', [], '']));
    expect(render().scenes).toEqual(saved);
    await settle();
    expect(disk).toBe('');
  });

  it('после перестановки и правки текста явная отмена возвращает обе основы и снимает страховку', async () => {
    api.view.mockResolvedValueOnce(existing);
    const state = await loaded();
    const reversed = [second, first];
    const draft = { ...saved, logline: 'Поворот' };
    state.setFolders(reversed);
    state.setScenes(draft);
    render();
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toEqual({ document: draft, folders: reversed });
    expect(await render().resolveWorkflowDrafts('discard')).toBe(true);
    expect(render()).toMatchObject({ scenes: saved, folders, scenesDirty: false });
    await settle();
    expect(disk).toBe('');
    expect(api.saveWithPrevious).not.toHaveBeenCalled();
  });

  it('запоминает удаление всех строк на время выбора, после отказа повторяет запись вместе с keep', async () => {
    api.view.mockResolvedValueOnce(existing);
    const state = await loaded();
    const draft = { ...saved, scenes: [shot] };
    state.setFolders([]);
    state.setScenes(draft);
    api.saveImpact.mockResolvedValue({ productionVersion: 'shown', shots: [{ id: 'S01', produced: true, accepted: true }] });
    const waiting = render().resolveWorkflowDrafts('save');
    await settle();
    expect(api.saveImpact).toHaveBeenCalledWith(app.state.current, draft, []);
    const written = { ...draft, story: { previousParts: [] } };
    api.saveWithPrevious.mockRejectedValueOnce(new Error('Отказ записи')).mockResolvedValueOnce(written);
    await render().confirmSaveScenes(['S01']);
    expect(render().saveRequest).toMatchObject({ scenes: draft, folders: [], productionVersion: 'shown' });
    await render().confirmSaveScenes(['S01']);
    expect(await waiting).toBe(true);
    expect(api.saveWithPrevious.mock.calls).toEqual(Array(2).fill([app.state.current, draft, [], 'production', ['S01'], 'shown']));
    expect(render()).toMatchObject({ scenes: written, folders: [], scenesDirty: false });
  });

  it('при восстановлении одной перестановки использует актуальную постановку проекта', async () => {
    api.view.mockResolvedValueOnce(existing);
    (await loaded()).setFolders([second, first]);
    render();
    harness.unmount();
    await settle();
    harness = new HookHarness();
    const updated = { ...saved, logline: 'Постановка после возврата к точке истории' };
    api.view.mockResolvedValueOnce({ ...existing, scenes: updated });
    projects.readDraft.mockResolvedValueOnce(disk);
    const reopened = await loaded();
    expect(reopened.draftBackup.offer?.baseChanged).toBe(true);
    reopened.draftBackup.restore();
    expect(render()).toMatchObject({ scenes: updated, folders: [second, first], foldersOnly: true });
  });

  it('ответ записи не теряет позднюю правку камеры и не позволяет ей вернуть старый список', async () => {
    const initial = { ...base, scenes: [shot] };
    api.view.mockResolvedValueOnce({ ...initialView, scenes: initial });
    const state = await loaded();
    state.setFolders(folders);
    const reply = deferred<ScenesFile>();
    api.saveWithPrevious.mockReturnValueOnce(reply.promise);
    const waiting = render().resolveWorkflowDrafts('save');
    const late = { ...initial, scenes: [{ ...shot, viewpoint: { ...shot.viewpoint!, fov: 55 } }] };
    render().setScenes(late);
    render();
    reply.resolve({ ...initial, story: saved.story });
    expect(await waiting).toBe(false);
    const merged = { ...late, story: saved.story };
    expect(render().scenes).toEqual(merged);
    api.saveScenes.mockResolvedValueOnce(merged);
    await render().saveScenes('production');
    expect(api.saveScenes).toHaveBeenCalledWith(app.state.current, merged, 'production', 'shown-version');
    expect(api.saveWithPrevious).toHaveBeenCalledTimes(1);
  });
});
