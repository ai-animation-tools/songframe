/** Настоящий хук: управляемые ответы и эффекты проверяют чтение и автопереход без Go, файлов и медиапроцессов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { productionTexts } from '@shared/texts/production';
import type { AcceptOptions, JobInfo, ProductionView, ResultMedia, ShotProduction } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { keyframePackage } from '../../testing/keyframeStories';
import type { AcceptTarget } from './decisions';
import { AcceptResultDialog } from './components/AcceptResultDialog';
import type { ConfirmationDialog } from '../../components/ConfirmationDialog';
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
const api = {
  view: vi.fn(),
  jobs: vi.fn(),
  media: vi.fn(),
  cleanup: vi.fn(),
  accept: vi.fn(),
  reopen: vi.fn(),
  decide: vi.fn(),
  submit: vi.fn()
};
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
  vi.stubGlobal('window', {
    api: {
      production: {
        view: api.view,
        resultMedia: api.media,
        acceptCleanup: api.cleanup,
        accept: api.accept,
        reopenQuestion: api.reopen,
        decide: api.decide,
        submit: api.submit
      },
      jobs: { list: api.jobs }
    }
  });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Сохранность формы приёмки', () => {
  const media: ResultMedia = { seconds: 2, width: 1080, height: 1920, frameRate: '25/1' };
  const edited: AcceptOptions = {
    mode: 'cut',
    cutStart: 0.5,
    cutEnd: 2,
    speedParts: [
      { end: 1.25, speed: '0.5' },
      { end: 2, speed: '0.5' }
    ],
    holdFirst: 0,
    replaceExisting: true
  };
  const received = () => {
    publishUpload();
    return { ...snapshot.shots[0].packages[0], timing: { frames: 90, window_seconds: 3, request_seconds: 3 } };
  };

  /** Проверяем состояние кнопки, переданное общему окну, отдельно от защиты при прямом вызове. */
  function confirmation(target: AcceptTarget, options: AcceptOptions) {
    const dialog = new HookHarness().render(() => AcceptResultDialog({ target, options, onOptions: vi.fn(), onClose: vi.fn(), onConfirm: vi.fn() }));
    return dialog.props as React.ComponentProps<typeof ConfirmationDialog>;
  }

  it.each([
    [undefined, true, 'resultUnconfirmed'],
    ['uploaded', false, 'replacementRequired'],
    ['uploaded', true, null]
  ] as const)('приёмка поверх комплекта: результат %s, согласие %s', (resultToken, replaceExisting, reason) => {
    const props = confirmation(
      { shot: 'M01', dir, fps: 30, resultToken, hasAsset: true, originalFrames: 90, windowFrames: 90 },
      { mode: 'full', replaceExisting }
    );
    expect(props.confirmDisabled).toBe(reason !== null);
    expect(props.confirmDisabledReason).toBe(reason ? productionTexts.acceptResultDialog[reason] : null);
  });

  it.each([
    [undefined, true, 'resultUnconfirmed'],
    ['uploaded', false, 'replacementRequired']
  ] as const)('при отказе %s с согласием %s оставляет участок в форме и сообщает причину', async (resultToken, replaceExisting, reason) => {
    const page = await init();
    page.openAccept({ ...received(), resultToken }, true);
    render().updateAcceptOptions({ ...edited, replaceExisting });
    const form = await draw();
    const before = structuredClone(form.acceptance);
    await form.confirmAccept();
    const after = await draw();
    const message = productionTexts.decisions[reason];
    expect(after.acceptance).toMatchObject({ target: before?.target, options: before?.options, error: message });
    expect(after.acceptBusy).toBe(false);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(message, 'error');
    expect(api.accept).not.toHaveBeenCalled();
    expect(api.submit).not.toHaveBeenCalled();
    expect(api.decide).not.toHaveBeenCalled();
    expect(fixture.refresh).not.toHaveBeenCalled();
  });

  it.each([
    ['неверная скорость', { mode: 'cut', cutStart: 0, cutEnd: 3, speed: 'abc' }, true],
    ['короткий участок', { mode: 'cut', cutStart: 0, cutEnd: 2, speed: '1' }, true],
    ['длинный участок', { mode: 'cut', cutStart: 0, cutEnd: 4, speed: '1' }, true],
    ['выход за оригинал', { mode: 'cut', cutStart: 3, cutEnd: 6, speed: '1' }, true],
    ['известное несовпадение целого оригинала', { mode: 'full' }, true],
    ['точное попадание в окно', { mode: 'cut', cutStart: 1, cutEnd: 4, speed: '1' }, false]
  ] satisfies [string, AcceptOptions, boolean][])('%s: невозможность подтверждения объяснена', (_name, options, blocked) => {
    const props = confirmation({ shot: 'M01', dir, fps: 30, resultToken: 'uploaded', originalFrames: 150, windowFrames: 90 }, options);
    expect(props.confirmDisabled).toBe(blocked);
    if (blocked) expect(props.confirmDisabledReason).toBeTruthy();
  });

  it.each(['untouched', 'options', 'invalid-field'] as const)('добавляет метаданные, сохраняя ввод %s', async (input) => {
    const page = await init();
    const metadata = deferred<ResultMedia>();
    api.media.mockReturnValueOnce(metadata.promise);
    page.openAccept(received(), true);
    if (input === 'options') render().updateAcceptOptions(edited);
    if (input === 'invalid-field') render().markAcceptEdited();
    metadata.resolve(media);
    const form = (await draw()).acceptance;
    expect(form?.target).toMatchObject({ originalFrames: 60, frameMismatch: { width: 1080 } });
    const expected = {
      untouched: { mode: 'cut', cutEnd: 2, holdLast: 30 },
      options: edited,
      'invalid-field': { mode: 'full', cutEnd: 0, holdLast: 0 }
    };
    expect(form?.options).toMatchObject(expected[input]);
  });

  it.each(['found', 'failed', 'edited'] as const)('приёмка по листу до ответа о границе и после него: %s', async (outcome) => {
    const page = await init();
    const metadata = deferred<ResultMedia>();
    api.media.mockReturnValueOnce(metadata.promise);
    const pkg = received();
    pkg.request!.sheet = { path: '/sheet.png', notes: '' };
    pkg.request!.parameters = { duration: 4 };
    page.openAccept(pkg, false);
    const pending = render().acceptance!;
    expect(pending.target.originalFrames).toBe(120);
    expect(confirmation(pending.target, pending.options).confirmDisabledReason).toBe(productionTexts.acceptResultDialog.sheetPending);
    if (outcome === 'edited') render().updateAcceptOptions(edited);
    if (outcome === 'failed') metadata.reject(new Error('ffprobe'));
    else metadata.resolve({ ...media, seconds: 4, sheetStart: 12 });
    const form = (await draw()).acceptance!;
    expect(form.target.sheetPending).toBe(false);
    expect(form.options).toMatchObject(
      outcome === 'edited' ? edited : outcome === 'found' ? { mode: 'cut', cutStart: 0.4, cutEnd: 3.4, holdLast: 0 } : { mode: 'cut', cutStart: 0, cutEnd: 3 }
    );
  });

  it('поздние метаданные закрытого окна не меняют новое окно того же результата', async () => {
    const page = await init();
    const metadata = deferred<ResultMedia>();
    api.media.mockReturnValueOnce(metadata.promise);
    const pkg = received();
    page.openAccept(pkg, false);
    render().closeAccept();
    render().openAccept(pkg, false);
    const newer = (await draw()).acceptance;
    metadata.resolve(media);
    expect((await draw()).acceptance).toEqual(newer);
  });

  it.each(['startup', 'failed', 'interrupted'] as const)('при %s сохраняет ввод и закрывается только после успешного повтора', async (failure) => {
    const page = await init();
    const pkg = received();
    page.openAccept(pkg, true);
    render().updateAcceptOptions(edited);
    await draw();
    const initial = deferred<JobInfo>();
    const running = { ...job('running', 'tool'), id: 'accept-first' };
    api.accept.mockReturnValueOnce(initial.promise);
    const form = render();
    const first = form.confirmAccept();
    await form.confirmAccept();
    form.closeAccept();
    expect(render().acceptBusy).toBe(true);
    expect(api.accept).toHaveBeenCalledExactlyOnceWith(fixture.project, 'M01', dir, { ...edited, expectedCleanup: [], expectedResultToken: 'uploaded' });
    expect(render().busyFor(dir)).toBe(true);
    expect(render().busyFor('synthetic-other-attempt')).toBe(false);
    const neighbor = { dir: '/synthetic/paid', relative: 'paid', paidVideo: true, paidImages: 0, uploadedVideo: false, totals: [], unknown: true };
    if (failure === 'startup') {
      api.cleanup.mockResolvedValueOnce([neighbor]);
      initial.reject(new Error('Отказ запуска приёмки'));
    } else initial.resolve(running);
    await first;
    if (failure !== 'startup') {
      expect(render().acceptBusy).toBe(true);
      jobs = [{ ...running, status: failure, error: 'Ошибка публикации' }];
      await render().reload();
    }
    let after = await draw();
    expect(after.acceptBusy).toBe(false);
    expect(after.acceptance?.error).toBeTruthy();
    expect(after.acceptance?.options).toEqual(edited);
    api.accept.mockResolvedValueOnce({ ...running, id: 'accept-second' });
    await after.confirmAccept();
    expect(api.accept).toHaveBeenCalledTimes(2);
    if (failure === 'startup') {
      expect(api.accept.mock.calls[1]).toEqual([fixture.project, 'M01', dir, { ...edited, expectedCleanup: [neighbor], expectedResultToken: 'uploaded' }]);
    } else expect(api.accept.mock.calls[0]).toEqual(api.accept.mock.calls[1]);
    after = await draw();
    expect(after.acceptBusy).toBe(true);
    jobs = [{ ...running, id: 'accept-second', status: 'done' }];
    await after.reload();
    expect((await draw()).acceptance).toBeNull();
  });

  it('перед повтором по результату восстанавливает вопрос и читает новый токен', async () => {
    const pkg = received();
    api.reopen.mockImplementation(async () => {
      snapshot.shots[0].packages = [{ ...pkg, decisionToken: 'fresh-question' }];
    });
    const page = await init();
    page.decide(pkg, 'retry');
    await draw();
    expect(api.reopen).toHaveBeenCalledExactlyOnceWith(fixture.project, dir);
    expect(api.decide).toHaveBeenCalledExactlyOnceWith(fixture.project, dir, 'retry', '', 'fresh-question', undefined);
    expect(api.decide.mock.invocationCallOrder[0]).toBeGreaterThan(api.reopen.mock.invocationCallOrder[0]);
    expect(render().confirmRegenerate).toEqual({ shot: pkg.shot, source: pkg });
  });

  it('отправку запускает только подтверждение показанного запроса, с его токенами', async () => {
    const pkg = { ...received(), decisionToken: 'shown-question' };
    pkg.request = { ...pkg.request!, sha256: 'shown-request' };
    const page = await init();
    page.decide(pkg, 'send');
    expect(api.submit).not.toHaveBeenCalled();
    const before = structuredClone(pkg);
    await expect(render().confirmRequest('new-quote', 'old-quote')).rejects.toMatchObject({
      reason: 'consentMismatch',
      message: productionTexts.decisions.consentMismatch
    });
    expect(render().confirmSend).toStrictEqual(before);
    expect(api.submit).not.toHaveBeenCalled();
    expect(api.decide).not.toHaveBeenCalled();
    expect(fixture.notify).not.toHaveBeenCalled();
    api.submit.mockResolvedValue(job('running', 'submit'));
    await render().confirmRequest('new-quote', 'new-quote');
    expect(api.submit).toHaveBeenCalledExactlyOnceWith(fixture.project, dir, 'shown-request', 'shown-question', 'new-quote', 'new-quote');
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(productionTexts.useProductionPage.requestStarted({ shot: pkg.shot }), 'info');
    expect(render().confirmSend).toBeNull();
  });
});

describe('Чтение производства и защита автопереходов', () => {
  it('показывает первый отказ без уведомлений и восстанавливает вид явным чтением', async () => {
    const failure = new Error('Не удалось прочитать планы');
    api.view.mockRejectedValueOnce(failure);
    let page = await init();
    expect(page.view).toBeNull();
    expect(page.loadError).toBe(failure.message);
    expect(fixture.notify).not.toHaveBeenCalled();
    await page.reload();
    page = await draw();
    expect(page.view).toStrictEqual(snapshot);
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(api.view).toHaveBeenLastCalledWith(fixture.project);
    expect(page.loadError).toBeNull();
  });
  it('повторяющийся отказ опроса сохраняет вид, заметку и выбор без потока уведомлений', async () => {
    let page = await init();
    const pkg = keyframePackage();
    const note = 'Мой черновик';
    page.setNoteFor(pkg, note);
    page.setSelected('M02');
    await draw();
    const failure = new Error('Файл недоступен');
    api.view.mockRejectedValue(failure);
    expect((await poll()).loadError).toBe(failure.message);
    page = await poll();
    expect(api.view).toHaveBeenCalledTimes(3);
    expect(page.view).toStrictEqual(snapshot);
    expect(page.selected).toBe('M02');
    expect(page.noteFor(pkg)).toBe(note);
    expect(page.loadError).toBe(failure.message);
    expect(fixture.notify).not.toHaveBeenCalled();
    snapshot.shots[1].title = 'Новая версия';
    api.view.mockImplementation(async () => structuredClone(snapshot));
    page = await poll();
    expect(page.view).toStrictEqual(snapshot);
    expect(page.selected).toBe('M02');
    expect(page.noteFor(pkg)).toBe(note);
    expect(page.loadError).toBeNull();
  });
  it('отказ списка заданий тоже виден и не стирает успешно прочитанное производство', async () => {
    const failure = new Error('История недоступна');
    api.jobs.mockRejectedValue(failure);
    let page = await init();
    expect(page.view).toStrictEqual(snapshot);
    expect(page.loadError).toBe(failure.message);
    expect(api.jobs).toHaveBeenCalledOnce();
    api.jobs.mockResolvedValue([]);
    await page.reload();
    expect(api.jobs).toHaveBeenCalledTimes(2);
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
  it('фильтры открывают комплект и ожидающую попытку без вопроса, опрос сохраняет ручной выбор', async () => {
    const waiting = keyframePackage({ dir, shot: 'M01', stage: 'image_downloaded', pendingDecision: null });
    const other = keyframePackage({ dir: '/other', shot: 'M01', pendingDecision: null });
    Object.assign(snapshot.shots[0], {
      state: 'completed',
      asset: { dir: '/kit', video: '/cut', original: '/original' },
      packages: [waiting, other],
      attention: 'Выберите изображение',
      attentionDir: dir
    });
    const page = await init();
    page.setFilter('completed');
    expect((await draw()).selectedPackage).toBeNull();
    render().selectPackage(other.dir);
    expect((await poll()).selectedPackage?.dir).toBe(other.dir);
    render().setFilter('attention');
    expect((await draw()).selectedPackage?.dir).toBe(dir);
    render().setFilter('completed');
    expect((await draw()).newAttempt).toBe(false);
    expect(render().selectedPackage).toBeNull();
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
    expect(page.acceptance).toBeNull();
    publishUpload();
    page = await poll();
    expect(page.acceptance?.target).toMatchObject({ shot: 'M01', dir });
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
    expect(page.acceptance).toBeNull();
    expect(api.media).not.toHaveBeenCalled();
  });
  it.each(['failed', 'interrupted'] as const)('загрузка %s не открывает приёмку даже при оставшемся готовом результате', async (status) => {
    await startUpload();
    publishUpload();
    jobs = [job(status, 'submit')];
    const page = await poll();
    expect(page.acceptance).toBeNull();
  });
  it('ответ запуска загрузки после ухода не создаёт автопереход', async () => {
    const page = await init();
    page.setSelected('M02');
    await draw();
    page.acceptAfterUpload(job('done', 'submit'), dir, 'M01');
    publishUpload();
    const next = await poll();
    expect(next.selected).toBe('M02');
    expect(next.acceptance).toBeNull();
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
    expect(render().acceptance).toBeNull();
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
    const failure = new Error('Запись опоры отклонена');
    const write = vi.fn().mockRejectedValueOnce(failure).mockResolvedValueOnce(undefined);
    // Разные исполнители отличают возврат с замечанием от замены файлом.
    const other = vi.fn();
    Object.assign(window.api.production, kind === 'reopen' ? { reopenFrame: write, replaceFrame: other } : { reopenFrame: other, replaceFrame: write });
    const page = await init();
    const pkg = keyframePackage();
    const note = 'Сохранить жест';
    const file = '/synthetic/frame.png';
    const args = [fixture.project, pkg.dir, 'K01', ...(kind === 'reopen' ? [note, 'following'] : [file])];
    const call = () => (kind === 'reopen' ? page.reopenFrame(pkg, 'K01', note, 'following') : page.replaceFrameWith(pkg, 'K01', file));
    await expect(call()).resolves.toBe(false);
    expect(write).toHaveBeenCalledExactlyOnceWith(...args);
    expect(render().operationFor(pkg.dir).error).toBe(failure.message);
    expect(render().busyFor(pkg.dir)).toBe(false);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failure.message, 'error');
    expect(fixture.refresh).not.toHaveBeenCalled();
    await expect(call()).resolves.toBe(true);
    expect(write).toHaveBeenCalledTimes(2);
    expect(write).toHaveBeenLastCalledWith(...args);
    expect(other).not.toHaveBeenCalled();
    expect(render().operationFor(pkg.dir).error).toBeUndefined();
    expect(fixture.refresh).toHaveBeenCalledOnce();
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
