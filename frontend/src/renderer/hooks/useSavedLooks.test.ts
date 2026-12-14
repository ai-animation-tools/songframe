/** Проверяет порядок ответов образов и жизненный цикл hook без DOM, Wails и запросов к провайдеру. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SavedLooksView } from '@shared/saved-looks';
import { HookHarness, deferred, settle } from '../testing/hookHarness';
import { createSavedLooksModel } from '../testing/savedLooksStories';
import { useSavedLooks } from './useSavedLooks';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../testing/hookHarness')).hookMocks }));
const app = vi.hoisted(() => ({ describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason)) }));
vi.mock('../state', () => ({ useApp: () => app }));

const api = { view: vi.fn<(project: string, refresh: boolean) => Promise<SavedLooksView>>() };
let harness: HookHarness;

/** Снимки отличаются привязкой одного референса, чтобы поздний ответ был виден по состоянию образа. */
function view(look: string): SavedLooksView {
  return {
    supported: true,
    provider: 'test',
    rules: null,
    report: {
      account: 'synthetic-account',
      count: 1,
      states: [{ reference: 'hero', status: 'ready', look, name: look, matches: [look] }],
      looks: [{ id: look, name: look, owners: [] }]
    },
    error: '',
    checkedAt: '',
    previous: false
  };
}

/** Повторный render читает обновлённое состояние; project и revision меняются только по сценарию теста. */
function render(project: string | null = '/synthetic/alpha', revision = 'first') {
  return harness.render(() => useSavedLooks(project, revision));
}

beforeEach(() => {
  harness = new HookHarness();
  api.view.mockReset().mockResolvedValue(view('initial'));
  vi.stubGlobal('window', { api: { savedLooks: api } });
});

afterEach(async () => {
  harness.unmount();
  await settle();
  vi.unstubAllGlobals();
});

describe('сохранённые образы: порядок чтения и действий', () => {
  it('читает автоматически, повторяет по revision без очистки вида и явно обновляет библиотеку', async () => {
    render();
    expect(api.view).toHaveBeenCalledExactlyOnceWith('/synthetic/alpha', false);
    expect(render()).toMatchObject({ view: null, loading: true, loadError: null });
    await settle();
    expect(render()).toMatchObject({ view: view('initial'), loading: false, loadError: null });
    render();
    expect(api.view).toHaveBeenCalledTimes(1);

    const changed = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(changed.promise);
    render('/synthetic/alpha', 'second');
    expect(render('/synthetic/alpha', 'second')).toMatchObject({ view: view('initial'), loading: true });
    changed.resolve(view('revised'));
    await settle();
    render('/synthetic/alpha', 'second').refresh();
    expect(api.view).toHaveBeenLastCalledWith('/synthetic/alpha', true);
  });

  it.each(['initial', 'revision', 'refresh'] as const)('поздний успех чтения %s не отменяет привязку действия', async (source) => {
    const old = deferred<SavedLooksView>();
    let revision = 'first';
    if (source === 'initial') api.view.mockReturnValueOnce(old.promise);
    render();
    if (source !== 'initial') {
      await settle();
      api.view.mockReturnValueOnce(old.promise);
      if (source === 'refresh') render().refresh();
      else {
        revision = 'second';
        render('/synthetic/alpha', revision);
      }
    }
    const operation = deferred<SavedLooksView>();
    const action = vi.fn(() => operation.promise);
    const result = render('/synthetic/alpha', revision).run(action);
    expect(action).toHaveBeenCalledExactlyOnceWith('/synthetic/alpha');
    expect(render('/synthetic/alpha', revision)).toMatchObject({ loading: false, loadError: null });
    operation.resolve(view('bound'));
    expect(await result).toBeNull();
    old.resolve(view('obsolete'));
    await settle();
    expect(render('/synthetic/alpha', revision)).toMatchObject({ view: view('bound'), loading: false, loadError: null });
  });

  it('ошибка старого refresh после успешного действия не возвращает ошибку чтения', async () => {
    render();
    await settle();
    const old = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(old.promise);
    render().refresh();
    await render().run(async () => view('bound'));
    old.reject(new Error('Устаревший запрос недоступен'));
    await settle();
    expect(render()).toMatchObject({ view: view('bound'), loading: false, loadError: null });
  });

  it('ответ старого refresh во время действия не меняет вид и не зависает в loading', async () => {
    render();
    await settle();
    const old = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(old.promise);
    render().refresh();
    const operation = deferred<SavedLooksView>();
    const result = render().run(() => operation.promise);
    old.resolve(view('obsolete'));
    await settle();
    expect(render()).toMatchObject({ view: view('initial'), loading: false, loadError: null });
    operation.resolve(view('bound'));
    await result;
    expect(render().view).toEqual(view('bound'));
  });

  it('сохраняет прежний вид при ошибке действия и возвращает ошибку окну', async () => {
    render();
    await settle();
    const old = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(old.promise);
    render().refresh();
    // Ошибка привязки принадлежит окну. Не повторяем действие и не подменяем его результат старым чтением.
    const failure = new Error('Привязка отклонена');
    const bind = vi.fn(async () => {
      throw failure;
    });
    expect(await render().run(bind)).toBe(failure.message);
    expect(bind).toHaveBeenCalledExactlyOnceWith('/synthetic/alpha');
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(render()).toMatchObject({ view: view('initial'), loading: false, loadError: null });
    old.resolve(view('obsolete'));
    await settle();
    expect(render().view).toEqual(view('initial'));
  });

  it('действие очищает ошибку прежнего чтения', async () => {
    const failure = new Error('Библиотека недоступна');
    api.view.mockRejectedValueOnce(failure);
    render();
    await settle();
    expect(render()).toMatchObject({ view: null, loading: false, loadError: failure.message });
    const operation = deferred<SavedLooksView>();
    const result = render().run(() => operation.promise);
    expect(render()).toMatchObject({ view: null, loading: false, loadError: null });
    operation.resolve(view('bound'));
    expect(await result).toBeNull();
    expect(api.view).toHaveBeenCalledExactlyOnceWith('/synthetic/alpha', false);
    expect(render()).toMatchObject({ view: view('bound'), loading: false, loadError: null });
  });

  it('из двух действий принимает только ответ последнего запущенного', async () => {
    render();
    await settle();
    const first = deferred<SavedLooksView>();
    const second = deferred<SavedLooksView>();
    const earlier = render().run(() => first.promise);
    const later = render().run(() => second.promise);
    second.resolve(view('latest'));
    await later;
    first.resolve(view('obsolete'));
    await earlier;
    expect(render().view).toEqual(view('latest'));
  });

  it('действие до нового refresh не заменяет его результат и не снимает его loading', async () => {
    render();
    await settle();
    const operation = deferred<SavedLooksView>();
    const result = render().run(() => operation.promise);
    const current = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(current.promise);
    render().refresh();
    operation.resolve(view('obsolete'));
    await result;
    expect(render()).toMatchObject({ view: view('initial'), loading: true, loadError: null });
    current.resolve(view('latest'));
    await settle();
    expect(render()).toMatchObject({ view: view('latest'), loading: false, loadError: null });
  });
});

describe('сохранённые образы: жизненный цикл экземпляра hook', () => {
  it('при смене project очищает вид до ответа нового проекта и отсекает старое действие', async () => {
    render();
    await settle();
    const operation = deferred<SavedLooksView>();
    const result = render().run(() => operation.promise);
    const current = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(current.promise);
    render('/synthetic/beta');
    expect(render('/synthetic/beta')).toMatchObject({ view: null, loading: true, loadError: null });
    operation.resolve(view('foreign'));
    await result;
    expect(render('/synthetic/beta')).toMatchObject({ view: null, loading: true });
    current.resolve(view('current'));
    await settle();
    expect(render('/synthetic/beta')).toMatchObject({ view: view('current'), loading: false });
  });

  it.each(['resolve', 'reject'] as const)('project=null прекращает loading и игнорирует поздний %s', async (outcome) => {
    const old = deferred<SavedLooksView>();
    api.view.mockReturnValueOnce(old.promise);
    render();
    expect(render().loading).toBe(true);
    render(null);
    expect(render(null)).toMatchObject({ view: null, loading: false, loadError: null });
    if (outcome === 'resolve') old.resolve(view('foreign'));
    else old.reject(new Error('Старое чтение не удалось'));
    await settle();
    expect(render(null)).toMatchObject({ view: null, loading: false, loadError: null });
    const action = vi.fn(async () => view('unused'));
    expect(await render(null).run(action)).toBeNull();
    render(null).refresh();
    expect(action).not.toHaveBeenCalled();
    expect(api.view).toHaveBeenCalledTimes(1);
  });

  it('project=null очищает прежнюю ошибку чтения', async () => {
    const failure = new Error('Библиотека недоступна');
    api.view.mockRejectedValueOnce(failure);
    render();
    await settle();
    expect(render().loadError).toBe(failure.message);
    render(null);
    expect(render(null)).toMatchObject({ view: null, loading: false, loadError: null });
    expect(api.view).toHaveBeenCalledExactlyOnceWith('/synthetic/alpha', false);
  });
});

describe('модель истории сохранённых образов', () => {
  it('барьер refresh возвращает прежний снимок после новой привязки и не задерживает обычное чтение', async () => {
    const barrier = deferred<void>();
    const waitForRefresh = vi.fn(() => barrier.promise);
    const model = createSavedLooksModel({ looks: [{ id: '8', name: 'Готовый механик' }], waitForRefresh }, () => ['hero']);
    expect((await model.view('/synthetic/alpha', false)).report?.states[0].status).toBe('none');
    expect(waitForRefresh).not.toHaveBeenCalled();
    let completed = false;
    const refreshing = model.view('/synthetic/alpha', true).then((snapshot) => {
      completed = true;
      return snapshot;
    });
    const bound = await model.bind('/synthetic/alpha', 'hero', '8', false);
    expect(bound.report?.states[0]).toMatchObject({ status: 'ready', look: '8' });
    expect(completed).toBe(false);
    expect(waitForRefresh).toHaveBeenCalledTimes(1);
    barrier.resolve();
    expect((await refreshing).report?.states[0].status).toBe('none');
    expect((await model.view('/synthetic/alpha', false)).report?.states[0]).toMatchObject({ status: 'ready', look: '8' });
  });
});
