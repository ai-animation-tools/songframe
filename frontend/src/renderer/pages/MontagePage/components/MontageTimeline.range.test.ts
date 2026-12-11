/** Синтетические события проходят через настоящие обработчики шкалы без canvas, музыки и декодирования. */
import { isValidElement, type PointerEvent, type ReactNode, type RefObject } from 'react';
import { describe, expect, it, vi } from 'vitest';
import type { MontageDraft } from '@shared/montage';
import { HookHarness } from '../../../testing/hookHarness';
import { MontageTimeline } from './MontageTimeline';

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
vi.mock('@mui/material', async (original) => ({ ...(await original<typeof import('@mui/material')>()), useTheme: () => ({}) }));
vi.mock('../../../hooks/useProjectFps', () => ({ useProjectFps: () => 30 }));

interface PointerLayer {
  ref?: RefObject<unknown>;
  children?: ReactNode;
  onPointerDown?(event: PointerEvent): void;
  onPointerMove?(event: PointerEvent): void;
  onPointerUp?(event: PointerEvent): void;
  onScroll?: unknown;
}

/** Canvas начинает протяжку, родитель принимает перемещение и отпускание захваченного указателя. */
function layer(tree: ReactNode, key: keyof PointerLayer): PointerLayer {
  const found: PointerLayer[] = [];
  function visit(node: ReactNode): void {
    if (Array.isArray(node)) node.forEach(visit);
    else if (isValidElement<PointerLayer>(node)) {
      if (node.props[key]) found.push(node.props);
      visit(node.props.children);
    }
  }
  visit(tree);
  return found[0];
}

describe('Музыкальная протяжка на границах', () => {
  it.each([
    { start: 0, end: 0, from: 0, to: 10, want: [0, 10] },
    { start: 12, end: 12, from: 12, to: -4, want: [0, 13] },
    { start: 1, end: 10, from: 1, to: -3, want: [0, 10] },
    { start: 1, end: 10, from: 10, to: -3, want: [1, 2] }
  ])('диапазон [$start,$end), протяжка с $from до $to', ({ start, end, from, to, want }) => {
    const harness = new HookHarness();
    const draft: MontageDraft = {
      schema_version: 1,
      name: 'Проба',
      audio: { path: 'source/music', start_frame: start, end_frame_exclusive: end },
      clips: [],
      base_scenes_sha256: 'synthetic',
      base_manifest_sha256: {}
    };
    const onChange = vi.fn();
    const onSeek = vi.fn();
    const draw = () =>
      harness.render(() =>
        MontageTimeline({
          draft,
          duration: 5,
          trackUrl: null,
          lyricLines: [],
          lyricProblem: null,
          frame: 0,
          selected: null,
          onChange,
          onSeek,
          onSelect: vi.fn(),
          onDropSource: vi.fn(),
          onMove: vi.fn()
        })
      );
    const event = (frame: number) =>
      ({ button: 0, clientX: frame * 2, pointerId: 1, preventDefault: vi.fn(), stopPropagation: vi.fn() }) as unknown as PointerEvent;
    const tree = draw();
    layer(tree, 'onScroll').ref!.current = { getBoundingClientRect: () => ({ left: 0 }), scrollLeft: 0 };
    layer(tree, 'onPointerMove').ref!.current = { setPointerCapture: vi.fn(), hasPointerCapture: () => false };
    layer(tree, 'onPointerDown').onPointerDown!(event(from));
    layer(draw(), 'onPointerMove').onPointerMove!(event(to));
    layer(draw(), 'onPointerUp').onPointerUp!(event(to));
    expect(onChange).toHaveBeenCalledExactlyOnceWith({
      ...draft,
      audio: { ...draft.audio, start_frame: want[0], end_frame_exclusive: want[1] }
    });
    expect(onSeek).not.toHaveBeenCalled();
    harness.unmount();
  });
});
