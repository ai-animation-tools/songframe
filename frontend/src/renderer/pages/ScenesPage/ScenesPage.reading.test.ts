/** Настоящие обработчики страницы на синтетическом API: без DOM, Wails и медиаисполнителей. */
import { Children, isValidElement, type ReactElement, type ReactNode } from 'react';
import type * as React from 'react';
import { Alert, Button, Checkbox } from '@mui/material';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DashboardShot, DashboardView, ShotProductionState } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { scenesTexts } from '@shared/texts/scenes';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { ActionButton } from '../../components/ActionButton';
import { ListDetailLayout } from '../../components/ListDetailLayout';
import { SceneCard, ScenesSummary, ScenesTimeline, ShotDetails } from './components';
import { ScenesPage } from './ScenesPage';

vi.mock('react', async (original) => {
  const { hookMocks } = await import('../../testing/hookHarness');
  return {
    ...(await original<typeof React>()),
    ...hookMocks,
    // Настоящий setState возвращает void; стенд не должен принимать его служебный результат за cleanup.
    useEffect: (effect: () => (() => void) | void, deps: readonly unknown[]) =>
      hookMocks.useEffect(() => {
        const cleanup = effect();
        return typeof cleanup === 'function' ? cleanup : undefined;
      }, deps)
  };
});
const fixture = vi.hoisted(() => ({
  project: '/synthetic/scenes',
  params: new URLSearchParams('shot=M02'),
  navigate: vi.fn(),
  setParams: vi.fn(),
  notify: vi.fn(),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, ...fixture }) }));
vi.mock('react-router-dom', () => ({ useSearchParams: () => [fixture.params, fixture.setParams], useNavigate: () => fixture.navigate }));
vi.mock('../../hooks/useStickyTop', () => ({ useStickyTop: () => ({ barRef: { current: null }, stickyTop: 0 }) }));
vi.mock('../../components/PageLoader', () => ({ usePageLoading: () => undefined }));
let harness: HookHarness;
let snapshot: DashboardView;
const read = vi.fn<() => Promise<DashboardView>>();
const render = () => harness.render(ScenesPage);
async function draw() {
  await settle();
  return render();
}
function shot(state: ShotProductionState, index: number): DashboardShot {
  return {
    derivedFrom: null,
    id: `M0${index + 1}`,
    title: `Title ${index + 1}`,
    sequenceTitle: 'Part',
    original: 'Original',
    start: index * 2,
    end: index * 2 + 2,
    frames: 60,
    camera: 'Camera',
    action: 'Action',
    continuity: '',
    notes: '',
    lipsync: false,
    references: [],
    state,
    stageLabel: state,
    asset: null,
    package: null,
    packagesCount: 0,
    thumbnail: null,
    keyframes: [],
    cardPath: null,
    animaticMedia: null,
    before: null,
    after: null
  };
}
/** Обход публичных слотов сохраняет настоящие callbacks страницы, не исполняя дочерние hooks. */
function elements(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  return Children.toArray(node).flatMap((child) => {
    if (!isValidElement<Record<string, unknown>>(child)) return [];
    return [child, ...['children', 'list', 'detail', 'actions', 'action', 'control'].flatMap((slot) => elements(child.props[slot] as ReactNode))];
  });
}
function one<T>(tree: ReactNode, component: unknown): ReactElement<T> {
  return elements(tree).find((element) => element.type === component) as unknown as ReactElement<T>;
}
function timeline(tree: ReactNode) {
  return one<React.ComponentProps<typeof ScenesTimeline>>(tree, ScenesTimeline).props;
}
function refresh(tree: ReactNode) {
  return elements(tree).find((element) => element.type === Button && element.props.children === commonTexts.refresh)!.props.onClick as () => Promise<void>;
}
function montage(tree: ReactNode) {
  return elements(tree).find((element) => element.type === ActionButton && String(element.props.children).startsWith('Монтаж выбранных'))!;
}
function visibleIDs(tree: ReactNode) {
  return elements(tree)
    .filter((element) => element.type === SceneCard)
    .map((element) => (element.props.shot as DashboardShot).id);
}
beforeEach(() => {
  harness = new HookHarness();
  vi.clearAllMocks();
  fixture.project = '/synthetic/scenes';
  fixture.params = new URLSearchParams('shot=M02');
  snapshot = {
    shots: (['progress', 'outdated', 'unknown', 'planned', 'completed', 'stale'] as const).map(shot),
    summary: { total: 6, completed: 1, stale: 1, progress: 3, planned: 1, duration: 12, completedSeconds: 2 },
    problems: []
  };
  read.mockImplementation(async () => structuredClone(snapshot));
  vi.stubGlobal('window', { api: { dashboard: { view: read } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('Сцены: фильтр сводки и сохранность после отказа чтения', () => {
  it('включает все три состояния группы «В работе» и сохраняет поиск по ней', async () => {
    render();
    let tree = await draw();
    expect(one<React.ComponentProps<typeof ScenesSummary>>(tree, ScenesSummary).props.summary.progress).toBe(3);
    timeline(tree).onFilter('progress');
    tree = render();
    expect(visibleIDs(tree)).toEqual(['M01', 'M02', 'M03']);
    expect(timeline(tree).visibleCount).toBe(3);
    timeline(tree).onQuery(' M02 ');
    tree = render();
    expect(visibleIDs(tree)).toEqual(['M02']);
    expect(timeline(tree).filter).toBe('progress');
  });
  it.each(['completed', 'stale', 'planned', 'all'] as const)('сохраняет точный смысл фильтра %s', async (filter) => {
    render();
    let tree = await draw();
    timeline(tree).onFilter(filter);
    tree = render();
    expect(visibleIDs(tree)).toEqual(
      filter === 'all' ? snapshot.shots.map((item) => item.id) : snapshot.shots.filter((item) => item.state === filter).map((item) => item.id)
    );
  });
  it('первый отказ показывает причину и повтор без выдуманного вида', async () => {
    read.mockRejectedValueOnce(new Error('Первый отказ'));
    render();
    let tree = await draw();
    expect(tree.type).toBe(Alert);
    expect(one(tree, ListDetailLayout)).toBeUndefined();
    const retry = elements(tree).find((element) => element.type === Button && element.props.children === commonTexts.retry)!;
    await (retry.props.onClick as () => Promise<void>)();
    tree = await draw();
    expect(visibleIDs(tree)).toHaveLength(6);
    expect(one(tree, Alert)).toBeUndefined();
  });
  it('отказ обновления сохраняет карточку, фильтр, поиск и монтажную отметку; повтор очищает ошибку', async () => {
    render();
    let tree = await draw();
    timeline(tree).onFilter('progress');
    timeline(tree).onQuery('M02');
    tree = render();
    one<React.ComponentProps<typeof Checkbox>>(tree, Checkbox).props.onChange!({ target: { checked: true } } as React.ChangeEvent<HTMLInputElement>, true);
    tree = render();
    read.mockRejectedValueOnce(new Error('Нет доступа к сценам'));
    await refresh(tree)();
    tree = await draw();
    expect(one(tree, Alert)).toBeDefined();
    expect(visibleIDs(tree)).toEqual(['M02']);
    expect(timeline(tree).filter).toBe('progress');
    expect(timeline(tree).query).toBe('M02');
    expect(one<React.ComponentProps<typeof ShotDetails>>(tree, ShotDetails).props.shot.id).toBe('M02');
    expect(one<React.ComponentProps<typeof Checkbox>>(tree, Checkbox).props.checked).toBe(true);
    expect(montage(tree).props.disabled).toBe(false);
    expect(montage(tree).props.children).toBe(scenesTexts.montageSelected({ count: 1 }));
    (montage(tree).props.onClick as () => void)();
    expect(fixture.navigate).toHaveBeenLastCalledWith('/project/montage?shots=M02');
    await refresh(tree)();
    tree = await draw();
    expect(one(tree, Alert)).toBeUndefined();
    expect(one<React.ComponentProps<typeof Checkbox>>(tree, Checkbox).props.checked).toBe(true);
    expect(timeline(tree).query).toBe('M02');
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it('ожидание обновления оставляет прежние карточки и доступ к монтажу', async () => {
    render();
    let tree = await draw();
    const pending = deferred<DashboardView>();
    read.mockReturnValueOnce(pending.promise);
    const refreshing = refresh(tree)();
    tree = render();
    expect(visibleIDs(tree)).toHaveLength(6);
    expect(one<React.ComponentProps<typeof ShotDetails>>(tree, ShotDetails).props.shot.id).toBe('M02');
    pending.reject(new Error('Срок чтения истёк'));
    await refreshing;
    tree = await draw();
    expect(visibleIDs(tree)).toHaveLength(6);
    expect(one(tree, Alert)).toBeDefined();
  });
  it.each(['resolve', 'reject'] as const)('поздний %s прежнего refresh не заменяет более новое чтение', async (completion) => {
    render();
    let tree = await draw();
    const old = deferred<DashboardView>();
    read.mockReturnValueOnce(old.promise);
    const pending = refresh(tree)();
    snapshot = { ...snapshot, shots: [shot('planned', 7)], summary: { ...snapshot.summary, total: 1 } };
    await refresh(tree)();
    if (completion === 'resolve') old.resolve({ ...snapshot, shots: [shot('planned', 8)] });
    else old.reject(new Error('Старый отказ'));
    await pending;
    tree = await draw();
    expect(visibleIDs(tree)).toEqual(['M08']);
    expect(one(tree, Alert)).toBeUndefined();
  });
  it('после смены проекта отказ нового чтения не показывает прежний снимок и монтажные отметки', async () => {
    render();
    let tree = await draw();
    one<React.ComponentProps<typeof Checkbox>>(tree, Checkbox).props.onChange!({ target: { checked: true } } as React.ChangeEvent<HTMLInputElement>, true);
    fixture.project = '/synthetic/other';
    read.mockRejectedValueOnce(new Error('Другой проект недоступен'));
    tree = render();
    expect(visibleIDs(tree)).toEqual([]);
    expect(one(tree, ShotDetails)).toBeUndefined();
    tree = await draw();
    expect(tree.type).toBe(Alert);
    expect(visibleIDs(tree)).toEqual([]);
    await (elements(tree).find((element) => element.type === Button)!.props.onClick as () => Promise<void>)();
    tree = await draw();
    expect(montage(tree).props.disabled).toBe(true);
  });
  it.each(['resolve', 'reject'] as const)('уход и возврат не возвращают старому %s владение снимком', async (completion) => {
    const old = deferred<DashboardView>();
    read.mockReturnValueOnce(old.promise);
    render();
    fixture.project = '/synthetic/other';
    render();
    await draw();
    fixture.project = '/synthetic/scenes';
    snapshot = { ...snapshot, shots: [shot('planned', 6)] };
    render();
    await draw();
    if (completion === 'resolve') old.resolve({ ...snapshot, shots: [shot('planned', 8)] });
    else old.reject(new Error('Старый проект недоступен'));
    const tree = await draw();
    expect(visibleIDs(tree)).toEqual(['M07']);
    expect(one(tree, Alert)).toBeUndefined();
  });
});
