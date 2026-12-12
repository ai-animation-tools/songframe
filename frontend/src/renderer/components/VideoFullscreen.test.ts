/** Настоящий хук и обработчики диалога на подставных видео, без декодера и окна. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness } from '../testing/hookHarness';
import { useVideoFullscreen } from './VideoFullscreen';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../testing/hookHarness')).hookMocks }));

/** paused меняется синхронно, как при установке паузы и запуске воспроизведения. */
function media(src = '/synthetic/sample.mp4') {
  const element = {
    src,
    currentSrc: src,
    currentTime: 0,
    volume: 1,
    muted: false,
    paused: true,
    ended: false,
    pause: vi.fn(() => {
      element.paused = true;
    }),
    play: vi.fn(async () => {
      element.paused = false;
    })
  };
  return element;
}

type Video = ReturnType<typeof media>;
type Dialog = React.ReactElement<{
  onClose(): void;
  children: [
    React.ReactElement<{ ref: { current: Video | null }; onLoadedMetadata(event: { currentTarget: Video }): void }>,
    React.ReactElement<{ onClick(): void }>
  ];
}>;

describe('перенос состояния полноэкранного видео', () => {
  const setFullscreen = vi.fn(async () => undefined);
  let harness: HookHarness;
  let source: Video;
  const render = () => harness.render(() => useVideoFullscreen(() => source as unknown as HTMLVideoElement));

  /** Открывает тот же диалог, который создаёт VideoPlayer, и подставляет его новый media-элемент. */
  function open() {
    render().open();
    const dialog = render().dialog as Dialog;
    const [video, exit] = dialog.props.children;
    const full = media();
    video.props.ref.current = full;
    return { full, metadata: () => video.props.onLoadedMetadata({ currentTarget: full }), close: dialog.props.onClose, exit: exit.props.onClick };
  }

  beforeEach(() => {
    harness = new HookHarness();
    source = Object.assign(media(), { currentTime: 42, volume: 0.7, muted: true, paused: false });
    setFullscreen.mockClear();
    vi.stubGlobal('window', { api: { shell: { setFullscreen } } });
    vi.stubGlobal('document', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
  });
  afterEach(() => {
    harness.unmount();
    vi.unstubAllGlobals();
  });

  it.each(['close', 'exit'] as const)('ранний выход через %s возвращает исходный снимок', (method) => {
    const dialog = open();
    expect(source.paused).toBe(true);
    dialog[method]();
    expect(render().dialog).toBeNull();
    expect(source).toMatchObject({ currentTime: 42, volume: 0.7, muted: true, paused: false });
    expect(setFullscreen.mock.calls).toEqual([[true], [false]]);
  });

  it('после метаданных переносит реальный ноль, звук и паузу', () => {
    const dialog = open();
    dialog.metadata();
    expect(dialog.full).toMatchObject({ currentTime: 42, volume: 0.7, muted: true, paused: false });
    Object.assign(dialog.full, { currentTime: 0, volume: 0.3, muted: false, paused: true });
    dialog.exit();
    expect(source).toMatchObject({ currentTime: 0, volume: 0.3, muted: false, paused: true });
    expect(source.play).not.toHaveBeenCalled();
  });

  it('снимок прежнего ролика не применяется к другому адресу в том же элементе', () => {
    const dialog = open();
    Object.assign(source, { src: '/synthetic/other.mp4', currentTime: 1, muted: false });
    dialog.exit();
    expect(source).toMatchObject({ currentTime: 1, muted: false, paused: true });
    expect(source.play).not.toHaveBeenCalled();
  });
});
