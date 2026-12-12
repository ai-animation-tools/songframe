/** Настоящий холст и геометрия получают управляемый размер SVG и подставное колесо. */
import * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness } from '../../../testing/hookHarness';
import { SchemeCanvas } from './SchemeCanvas';

vi.mock('react', async (original) => {
  const { hookMocks } = await import('../../../testing/hookHarness');
  return { ...(await original<typeof React>()), ...hookMocks, useLayoutEffect: hookMocks.useEffect };
});
vi.mock('@mui/material', () => ({ Box: 'div', useTheme: () => ({ palette: { divider: '', text: { primary: '' }, background: { paper: '' } } }) }));
vi.mock('react/jsx-runtime', async (original) => {
  const runtime = await original<typeof import('react/jsx-runtime')>();
  const attach = (...args: Parameters<typeof runtime.jsx>) => {
    attachRef(args[0], args[1] as CanvasProps);
    return runtime.jsx(...args);
  };
  return { ...runtime, jsx: attach, jsxs: attach };
});
vi.mock('react/jsx-dev-runtime', async (original) => {
  const runtime = await original<typeof import('react/jsx-dev-runtime')>();
  return {
    ...runtime,
    jsxDEV: (...args: Parameters<typeof runtime.jsxDEV>) => {
      attachRef(args[0], args[1] as CanvasProps);
      return runtime.jsxDEV(...args);
    }
  };
});

type CanvasProps = { ref?: { current: unknown } };

/** Наблюдатель получает refs до layout effect, как при монтировании в браузере. */
function attachRef(type: unknown, props: CanvasProps): void {
  if (props.ref) props.ref.current = type === 'svg' ? svg : box;
}

let harness: HookHarness;
let width: number;
let resize: () => void;
let wheel: ((event: Pick<WheelEvent, 'clientX' | 'clientY' | 'deltaY' | 'preventDefault'>) => void) | null;
const origin = { left: 40, top: 30 };
const box = { getBoundingClientRect: () => ({ width }) };
const svg = {
  getBoundingClientRect: () => origin,
  addEventListener: (_name: string, next: typeof wheel) => {
    wheel = next;
  },
  removeEventListener: (_name: string, previous: typeof wheel) => {
    if (wheel === previous) wheel = null;
  }
};
const setItem = vi.fn();
const fitted = { center: [20, -8], scale: 10 };
const props: React.ComponentProps<typeof SchemeCanvas> = {
  scheme: { id: 'square', location: 'place', title: 'Площадь', objects: [{ id: 'point', name: 'Фонарь', shape: { type: 'point', at: [0, 0] } }] },
  tool: 'select',
  selected: null,
  fitSignal: 0,
  height: 420,
  viewKey: 'synthetic-square',
  onChange: vi.fn(),
  onSelect: vi.fn(),
  onToolCancel: vi.fn()
};
const render = (height = 420, fitSignal = 0) => harness.render(() => SchemeCanvas({ ...props, height, fitSignal }));

/** Координаты берём из реального SVG, как при проверке указателя на экране. */
function circle(node: React.ReactNode): { cx: number; cy: number } | undefined {
  for (const child of React.Children.toArray(node)) {
    if (!React.isValidElement<{ children?: React.ReactNode; cx?: number; cy?: number }>(child)) continue;
    if (child.type === 'circle') return { cx: child.props.cx!, cy: child.props.cy! };
    const found = circle(child.props.children);
    if (found) return found;
  }
}

beforeEach(() => {
  harness = new HookHarness();
  width = 700;
  wheel = null;
  setItem.mockClear();
  vi.stubGlobal('localStorage', { getItem: () => JSON.stringify(fitted), setItem });
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(update: () => void) {
        resize = update;
      }
      observe() {}
      disconnect() {}
    }
  );
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('якорь колеса на холсте схемы', () => {
  it('удерживает фигуру после восстановления вида и после изменения обеих сторон холста', () => {
    render();
    const before = circle(render())!;
    expect(before).toEqual({ cx: 150, cy: 130 });
    const zoom = (point: typeof before, deltaY: number) => {
      const preventDefault = vi.fn();
      wheel!({ clientX: origin.left + point.cx, clientY: origin.top + point.cy, deltaY, preventDefault });
      expect(preventDefault).toHaveBeenCalledOnce();
    };
    zoom(before, -1);
    const first = circle(render())!;
    expect(first.cx).toBeCloseTo(before.cx);
    expect(first.cy).toBeCloseTo(before.cy);
    expect(JSON.parse(setItem.mock.lastCall![1]).scale).toBeCloseTo(11.5);

    width = 860;
    resize();
    const resized = circle(render(500))!;
    expect(resized.cx).toBeCloseTo(first.cx + 80);
    expect(resized.cy).toBeCloseTo(first.cy + 40);
    zoom(resized, 1);
    const after = circle(render(500))!;
    expect(after.cx).toBeCloseTo(resized.cx);
    expect(after.cy).toBeCloseTo(resized.cy);
    expect(JSON.parse(setItem.mock.lastCall![1]).scale).toBeCloseTo(10);

    render(500, 1);
    expect(circle(render(500, 1))).toEqual({ cx: 430, cy: 250 });
  });
});
