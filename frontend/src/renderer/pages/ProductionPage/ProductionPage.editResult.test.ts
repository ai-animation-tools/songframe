/** Отложенный ответ создания правки проверяется через реальные callbacks страницы без DOM и Wails. */
import { Children, isValidElement, type ReactElement, type ReactNode } from 'react';
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProductionEditInput, ProductionWorkflowView } from '@shared/production-workflow';
import type { ShotProduction } from '@shared/types';
import { productionTexts } from '@shared/texts/production';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { ProductionPath } from './components';
import { EditVideoDialog } from './components/EditVideoDialog';
import { ProductionPage } from './ProductionPage';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const fixture = vi.hoisted(() => ({
  page: {} as Record<string, unknown>,
  revision: 0,
  notify: vi.fn(),
  load: vi.fn(),
  selectPackage: vi.fn(),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
vi.mock('../../state', () => ({ useApp: () => ({ notify: fixture.notify, describeError: fixture.describeError }) }));
vi.mock('./useProductionPage', () => ({ useProductionPage: () => fixture.page }));
vi.mock('../../hooks/useStickyTop', () => ({ useStickyTop: () => ({ barRef: { current: null }, stickyTop: 0 }) }));
vi.mock('../../components/PageLoader', () => ({ usePageLoading: () => undefined }));
vi.mock('./components/ShotFrameDialog', () => ({ shotFrameSource: () => ({ shots: [] }) }));

let harness: HookHarness;
let pending: ReturnType<typeof deferred<ProductionWorkflowView>>;
const create = vi.fn();
const input: ProductionEditInput = {
  project: '/synthetic/edit',
  shot: 'M01',
  packageDir: '',
  video: 'accepted',
  start: 0,
  end: 4,
  request: 'Убрать блик',
  images: [],
  looks: []
};
/** Обход слотов композиции находит настоящие callbacks, не исполняя дочерние hooks. */
function elements(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  return Children.toArray(node).flatMap((child) => {
    if (!isValidElement<Record<string, unknown>>(child)) return [];
    return [child, ...['children', 'list', 'detail'].flatMap((slot) => elements(child.props[slot] as ReactNode))];
  });
}
function one<T>(tree: ReactNode, component: unknown): ReactElement<T> | undefined {
  return elements(tree).find((element) => element.type === component) as unknown as ReactElement<T> | undefined;
}
const render = () => harness.render(ProductionPage);
function path(tree = render()) {
  return one<React.ComponentProps<typeof ProductionPath>>(tree, ProductionPath)!.props;
}
function dialog(tree = render()) {
  return one<React.ComponentProps<typeof EditVideoDialog>>(tree, EditVideoDialog)?.props;
}
function begin() {
  path().onEditVideo!('');
  dialog()!.onCreate(input);
  expect(dialog()!.busy).toBe(true);
}
beforeEach(() => {
  harness = new HookHarness();
  vi.clearAllMocks();
  fixture.revision = 0;
  const shot: ShotProduction = {
    id: 'M01',
    title: 'Title',
    original: 'Original',
    lipsync: false,
    derivedFrom: null,
    start: 0,
    end: 4,
    state: 'progress',
    stageLabel: '',
    staleReason: null,
    regenerateProblem: null,
    attention: null,
    packages: [],
    asset: null
  };
  fixture.page = {
    project: input.project,
    view: { shots: [shot], broken: [], problems: [], tools: { providers: {} } },
    shot,
    visible: [shot],
    selected: 'M01',
    packageSelection: '',
    selectedPackage: null,
    filter: 'all',
    load: fixture.load,
    reload: fixture.load,
    selectPackage: fixture.selectPackage,
    busyFor: () => false,
    workflowBusyFor: () => false,
    operationFor: () => undefined,
    captureNavigation: () => {
      const revision = fixture.revision;
      return () => revision === fixture.revision;
    }
  };
  pending = deferred<ProductionWorkflowView>();
  create.mockReturnValue(pending.promise);
  fixture.load.mockResolvedValue(undefined);
  vi.stubGlobal('window', { api: { productionWorkflow: { createEdit: create } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('Правка видео: поздний ответ сохраняет намерение и новое окно', () => {
  it('текущий успех закрывает своё окно и выбирает созданную попытку', async () => {
    begin();
    pending.resolve({ packageDir: '/synthetic/edit/plan/batches/M01-attempt-01' } as ProductionWorkflowView);
    await settle();
    expect(dialog()).toBeUndefined();
    expect(fixture.selectPackage).toHaveBeenCalledExactlyOnceWith('/synthetic/edit/plan/batches/M01-attempt-01');
    expect(fixture.load).toHaveBeenCalledOnce();
    expect(fixture.notify).toHaveBeenCalledWith(productionTexts.editVideo.started, 'success');
  });
  it('текущий отказ остаётся в своём окне и освобождает его ввод', async () => {
    begin();
    const failure = new Error('Не удалось создать правку');
    pending.reject(failure);
    await settle();
    expect(dialog()).toMatchObject({ shot: 'M01', packageDir: '', busy: false, error: failure.message });
    expect(fixture.selectPackage).not.toHaveBeenCalled();
    expect(fixture.load).not.toHaveBeenCalled();
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(create).toHaveBeenCalledExactlyOnceWith(input);
  });
  it.each(['resolve', 'reject'] as const)('поздний %s после нового выбора не переключает попытку и фильтр', async (completion) => {
    begin();
    fixture.revision++;
    fixture.page.selected = 'M02';
    fixture.page.filter = 'planned';
    fixture.page.packageSelection = '/chosen';
    render();
    if (completion === 'resolve') pending.resolve({ packageDir: '/created' } as ProductionWorkflowView);
    else pending.reject(new Error('Прежняя правка отказала'));
    await settle();
    render();
    expect(fixture.selectPackage).not.toHaveBeenCalled();
    expect(fixture.page.selected).toBe('M02');
    expect(fixture.page.filter).toBe('planned');
    expect(fixture.page.packageSelection).toBe('/chosen');
  });
  it.each(['resolve', 'reject'] as const)('поздний %s не закрывает и не переписывает заново открытое окно', async (completion) => {
    begin();
    dialog()!.onClose();
    path().onEditVideo!('/new-attempt');
    const next = dialog()!;
    expect(next).toMatchObject({ packageDir: '/new-attempt', busy: false, error: null });
    if (completion === 'resolve') pending.resolve({ packageDir: '/created' } as ProductionWorkflowView);
    else pending.reject(new Error('Отказ старого окна'));
    await settle();
    expect(dialog()).toMatchObject({ packageDir: '/new-attempt', busy: false, error: null });
  });
});
