/** Блок точки съёмки и мини-схема отрисовывают настоящие элементы без окна приложения. */
import * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { scenarioTexts } from '@shared/texts/scenario';
import type { SceneViewpoint } from '@shared/viewpoint';
import { SchemePreview } from '../../../components/SchemePreview';
import { HookHarness } from '../../../testing/hookHarness';
import { ViewpointBlock } from './ViewpointBlock';

vi.mock('react', async (original) => {
  const { hookMocks } = await import('../../../testing/hookHarness');
  return { ...(await original<typeof React>()), ...hookMocks, useLayoutEffect: hookMocks.useEffect, useId: () => 'synthetic-map' };
});
vi.mock('react-router-dom', async (original) => ({ ...(await original<typeof import('react-router-dom')>()), useNavigate: () => vi.fn() }));
vi.mock('@mui/material', async (original) => ({
  ...(await original<typeof import('@mui/material')>()),
  useTheme: () => ({ palette: { primary: { main: '' }, secondary: { main: '' }, text: { primary: '' }, background: { paper: '' } } })
}));

type Props = {
  children?: React.ReactNode;
  agentFacts?: React.ReactNode;
  onClick?(): void;
  onChange?(event: unknown, value: string): void;
  x?: number;
  y?: number;
  [key: string]: unknown;
};

/** Ищет наблюдаемые элементы в дереве, созданном компонентом, без вычисления координат в тесте. */
function find(node: React.ReactNode, predicate: (element: React.ReactElement<Props>) => boolean): React.ReactElement<Props> | undefined {
  for (const child of React.Children.toArray(node)) {
    if (!React.isValidElement<Props>(child)) continue;
    if (predicate(child)) return child;
    const descendant = find(child.props.children, predicate);
    if (descendant) return descendant;
  }
}

const texts = scenarioTexts.viewpoint;
const hall = { id: 'hall', title: 'Зал', location: 'hall', objects: [] };
const courtyard = { id: 'yard', title: 'Двор', location: 'yard', objects: [] };
const viewpoint: SceneViewpoint = {
  location: 'hall',
  side: 'west',
  size: 'wide',
  camera: { start: [0, 0] },
  subjects: [{ entity: 'walker', start: [5, 0], end: [0, 5] }]
};
let block: HookHarness;
let placement: HookHarness;
let preview: HookHarness;

const renderBlock = (current = viewpoint, geometryProblems: Record<string, string> = {}) =>
  block.render(() =>
    ViewpointBlock({
      shot: 'M01',
      viewpoint: current,
      cast: null,
      references: [],
      locked: false,
      dirty: false,
      schemes: { schema_version: 1, schemes: [hall, courtyard] },
      geometryProblems,
      schemesError: null,
      requestSchemes: () => undefined,
      onChange: () => undefined
    })
  );
const openMap = () => find(renderBlock(), ({ props }) => props.children === texts.openMap)!.props.onClick!();

/** Берёт реальный компонент размещения из открытой карты, передаёт его свойства реальному SVG. */
const renderPlacement = (current: SceneViewpoint) => {
  const map = find(renderBlock(current), ({ props }) => !!props.agentFacts);
  if (!map || typeof map.type !== 'function') throw new Error('В окне нет блока расстановки.');
  const type = map.type as (props: Props) => React.ReactNode;
  return placement.render(() => type(map.props));
};
const renderPreview = (current: SceneViewpoint) => {
  const model = find(renderPlacement(current), ({ type }) => type === SchemePreview)!;
  return preview.render(() => SchemePreview(model.props as React.ComponentProps<typeof SchemePreview>));
};
const selectEnd = (current: SceneViewpoint) => find(renderPlacement(current), ({ props }) => props['aria-label'] === texts.phase)!.props.onChange!(null, 'end');
const sector = (node: React.ReactNode) => find(node, ({ props }) => 'data-camera-end' in props);
const rotor = (node: React.ReactNode, phase: string) => find(node, ({ props }) => props['data-heading-handle'] === phase)?.props;

beforeEach(() => {
  block = new HookHarness();
  placement = new HookHarness();
  preview = new HookHarness();
  vi.stubGlobal('window', { innerHeight: 860 });
});
afterEach(() => {
  preview.unmount();
  placement.unmount();
  block.unmount();
  vi.unstubAllGlobals();
});

describe('карта точки съёмки', () => {
  it('показывает сектор и ромб последнего кадра при автоповороте за героем', () => {
    openMap();
    const start = rotor(renderPreview(viewpoint), 'start')!;
    selectEnd(viewpoint);
    const rendered = renderPreview(viewpoint);
    const end = rotor(rendered, 'end')!;
    expect(sector(rendered)).toBeDefined();
    expect(end.x).toBeLessThan(start.x!);
    expect(end.y).toBeLessThan(start.y!);
  });

  it('сохраняет поворот, движение камеры и неподвижное направление как разные случаи', () => {
    openMap();
    const fixed = { ...viewpoint, heading: { start: 0 } };
    const start = rotor(renderPreview(fixed), 'start')!;
    selectEnd(fixed);
    const last = renderPreview(fixed);
    expect(sector(last)).toBeUndefined();
    expect(rotor(last, 'end')).toMatchObject({ x: start.x, y: start.y });
    expect(sector(renderPreview({ ...fixed, heading: { start: 0, end: 30 } }))).toBeDefined();
    expect(sector(renderPreview({ ...fixed, camera: { start: [0, 0], end: [0, 1] } }))).toBeDefined();
    expect(sector(renderPreview({ ...viewpoint, side: 'top' }))).toBeUndefined();
  });

  it('показывает причину повреждения только для выбранной локации', () => {
    openMap();
    const problem = 'Схема hall, объект table: нужен центр.';
    const geometryProblems = { hall: problem };
    const damaged = renderBlock(viewpoint, geometryProblems);
    expect(find(damaged, ({ props }) => props.children === problem)).toBeDefined();
    expect(find(damaged, ({ props }) => !!props.agentFacts)).toBeUndefined();
    const available = renderBlock({ ...viewpoint, location: 'yard' }, geometryProblems);
    expect(find(available, ({ props }) => !!props.agentFacts)).toBeDefined();
  });
});
