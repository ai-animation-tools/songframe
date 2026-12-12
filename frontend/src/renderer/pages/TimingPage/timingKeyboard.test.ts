/** Настоящий контроллер волны проверяется с подставным audio и без декодирования. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, settle } from '../../testing/hookHarness';
import { useTimingPlayer, type TimingPlayerOptions } from './useTimingPlayer';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('@mui/material', () => ({ useTheme: () => ({ palette: { mode: 'light' } }) }));
vi.mock('./waveform', () => ({ decodePeaks: vi.fn(), drawWaveform: vi.fn() }));

const options: TimingPlayerOptions = {
  view: { trackPath: null, trackSha256: null, lyricsSha256: null, duration: 30, lyrics: [], problems: [], timing: null },
  lines: [{ id: 1, source_line: 1, start: 1, end: 2, verified: false, note: '' }],
  sections: [],
  selected: 1,
  setSelected: vi.fn(),
  updateLine: vi.fn(),
  busy: false,
  generating: false,
  generateOpen: false,
  describeError: String
};
let harness: HookHarness;
let handler: (event: KeyboardEvent) => void;
const audio = {
  paused: true,
  currentTime: 0,
  play: vi.fn(async () => {
    audio.paused = false;
  }),
  pause: vi.fn(() => {
    audio.paused = true;
  })
};
const render = (generateOpen = false) => harness.render(() => useTimingPlayer({ ...options, generateOpen }));
const click = (time: number, y = 100) =>
  render().onMouseDown({ button: 0, clientX: time * 48, clientY: y, shiftKey: false, ctrlKey: false, metaKey: false } as React.MouseEvent);

/** Подставной target воспроизводит поиск родительских кнопок, полей и диалогов. */
function space(closest: (selector: string) => unknown = () => null): ReturnType<typeof vi.fn> {
  const preventDefault = vi.fn();
  handler({ target: { closest }, code: 'Space', key: ' ', preventDefault } as unknown as KeyboardEvent);
  return preventDefault;
}

beforeEach(() => {
  vi.clearAllMocks();
  harness = new HookHarness();
  audio.paused = true;
  audio.currentTime = 0;
  vi.stubGlobal('window', {
    addEventListener: (_event: string, fn: typeof handler) => {
      handler = fn;
    },
    removeEventListener: vi.fn()
  });
  vi.stubGlobal('document', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
  vi.stubGlobal('requestAnimationFrame', () => 1);
  vi.stubGlobal('cancelAnimationFrame', vi.fn());
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    }
  );
  const player = render();
  player.audioRef.current = audio as unknown as HTMLAudioElement;
  player.canvasRef.current = { getBoundingClientRect: () => ({ left: 0, top: 0 }) } as HTMLCanvasElement;
  player.scrollRef.current = { scrollLeft: 0, clientWidth: 800, style: {} } as HTMLDivElement;
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('пробел на временной шкале', () => {
  it('использует плейхед после щелчка по пустому месту с прежним выделением', async () => {
    const subscribed = handler;
    click(10);
    expect(render()).toMatchObject({ fromPlayhead: true, selectionIds: [1] });
    expect(handler).toBe(subscribed);
    expect(space()).toHaveBeenCalledOnce();
    await settle();
    expect(audio.currentTime).toBe(10);
    expect(audio.paused).toBe(false);
    space();
    expect(audio.paused).toBe(true);
    render().selectLine(1);
    render();
    space();
    expect(audio.currentTime).toBe(1);
  });

  it('оставляет пробел полю, кнопке и открытому диалогу', () => {
    click(10);
    render();
    expect(space((selector) => selector.includes('input') || null)).not.toHaveBeenCalled();
    expect(space((selector) => selector === '[data-timing-shortcuts] button' || null)).not.toHaveBeenCalled();
    render(true);
    expect(space()).not.toHaveBeenCalled();
    expect(audio.play).not.toHaveBeenCalled();
    expect(audio.currentTime).toBe(10);
  });
});
