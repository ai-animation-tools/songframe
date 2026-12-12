/** Настоящий владелец чтения схем получает подставной API без Wails и файлов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SchemesView } from '@shared/schemes';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useSchemesOnDemand } from './useSchemesOnDemand';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const context = { state: { current: '/synthetic/alpha' }, describeError: (error: Error) => error.message };
vi.mock('../../state', () => ({ useApp: () => context }));
const view = vi.fn<(project: string) => Promise<SchemesView>>();
const ready: SchemesView = {
  document: { schema_version: 1, schemes: [{ id: 'map', location: 'place', title: 'Площадь', objects: [] }] },
  locations: [],
  entities: [],
  problems: [],
  geometryProblems: {},
  withoutScheme: [],
  missing: false,
  damaged: false
};
let harness: HookHarness;
const render = () => harness.render(useSchemesOnDemand);

beforeEach(() => {
  harness = new HookHarness();
  view.mockReset();
  context.state.current = '/synthetic/alpha';
  vi.stubGlobal('window', { api: { schemes: { view } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('чтение схем по запросу точки съёмки', () => {
  it('передаёт причину непригодности отдельной локации вместе с документом', async () => {
    const geometryProblems = { place: 'Схема map, объект o1: нужен центр.' };
    view.mockResolvedValue({ ...ready, problems: Object.values(geometryProblems), geometryProblems });
    render().request();
    await settle();
    expect(render()).toMatchObject({ error: null, loaded: true, schemes: ready.document, geometryProblems });
  });

  it.each(['отказ вызова', 'повреждённый ответ'])('позволяет повтор после ошибки: %s', async (failure) => {
    const first = deferred<SchemesView>();
    view.mockReturnValueOnce(first.promise).mockResolvedValueOnce(ready);
    expect(render().loaded).toBe(false);
    expect(view).not.toHaveBeenCalled();
    render().request();
    render().request();
    expect(view).toHaveBeenCalledTimes(1);
    if (failure === 'отказ вызова') first.reject(new Error(failure));
    else first.resolve({ ...ready, damaged: true, problems: [failure] });
    await settle();
    const rejected = render();
    expect(rejected).toMatchObject({ error: failure, loaded: false, schemes: null });
    expect(rejected.request).toBe(render().request);
    expect(view).toHaveBeenCalledTimes(1);
    rejected.request();
    await settle();
    expect(render()).toMatchObject({ error: null, loaded: true, schemes: ready.document });
    render().request();
    expect(view).toHaveBeenCalledTimes(2);
  });

  it('кэширует успешное чтение проекта без схем', async () => {
    view.mockResolvedValue({ ...ready, missing: true, document: { schema_version: 1, schemes: [] } });
    render().request();
    await settle();
    expect(render().loaded).toBe(true);
    render().request();
    expect(view).toHaveBeenCalledTimes(1);
  });

  it('поздние ответы не подменяют схемы при переходе A → B → A', async () => {
    const old = deferred<SchemesView>();
    const beta = deferred<SchemesView>();
    view.mockReturnValueOnce(old.promise).mockReturnValueOnce(beta.promise).mockResolvedValueOnce(ready);
    render().request();
    context.state.current = '/synthetic/beta';
    render().request();
    context.state.current = '/synthetic/alpha';
    expect(render().schemes).toBeNull();
    render().request();
    await settle();
    old.resolve({ ...ready, missing: true, document: { schema_version: 1, schemes: [] } });
    beta.reject(new Error('Поздний отказ другого проекта'));
    await settle();
    expect(render()).toMatchObject({ error: null, loaded: true, schemes: ready.document });
    expect(view.mock.calls.flat()).toEqual(['/synthetic/alpha', '/synthetic/beta', '/synthetic/alpha']);
  });
});
