/** Настоящие плееры и hook переноса на подставных часах: src не попадает в нативные медиадекодеры. */
import { useMemo, useState, type ReactElement } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { Api } from '@shared/api';
import type { MontageDraft } from '@shared/montage';
import type { MontageWindowApi, MontageWindowEvent, MontageWindowMessage } from '@shared/montage-window';
import { montageTexts } from '@shared/texts/montage';
import { MontagePreview } from '../MontagePage/components/MontagePreview';
import { useDetachedMontage } from '../MontagePage/useDetachedMontage';
import { MontagePlayerPage } from './MontagePlayerPage';
import { useProjectFps } from '../../hooks/useProjectFps';
import { useThemeMode } from '../../theme';
import { createStoryApi, type StoryOptions } from '../../testing/storybook';

interface Clock {
  time: number;
  paused: boolean;
  src: string;
}
interface WindowModel {
  api: MontageWindowApi;
  messages: MontageWindowMessage[];
  listeners: Set<(event: MontageWindowEvent) => void>;
  closed: Set<(session: string) => void>;
  active: string | null;
  pendingReady: boolean;
}
const models = new WeakMap<Api, WindowModel>();

/** Подставные duration/currentTime и события заменяют всю границу HTMLMediaElement.
 * Вызовы React setAttribute/src перехватываются до установки источника; cleanup возвращает прототипы. */
function installClocks(): () => void {
  let alive = true;
  const clocks = new WeakMap<HTMLMediaElement, Clock>();
  const clock = (element: HTMLMediaElement): Clock => {
    let value = clocks.get(element);
    if (!value) {
      value = { time: 0, paused: true, src: '' };
      clocks.set(element, value);
    }
    return value;
  };
  const media = HTMLMediaElement.prototype;
  const originals = new Map<string, PropertyDescriptor | undefined>();
  const replace = (key: string, value: PropertyDescriptor): void => {
    originals.set(key, Object.getOwnPropertyDescriptor(media, key));
    Object.defineProperty(media, key, { configurable: true, ...value });
  };
  const source = (element: HTMLMediaElement, value: string): void => {
    clock(element).src = value;
    queueMicrotask(() => {
      if (!alive || !element.isConnected) return;
      element.dispatchEvent(new Event('loadedmetadata'));
      element.dispatchEvent(new Event('loadeddata'));
    });
  };
  const originalAttribute = Element.prototype.setAttribute;
  Element.prototype.setAttribute = function (name, value) {
    if (this instanceof HTMLMediaElement && name.toLowerCase() === 'src') {
      source(this, String(value));
      return;
    }
    originalAttribute.call(this, name, value);
  };
  replace('src', {
    get(this: HTMLMediaElement) {
      return clock(this).src;
    },
    set(this: HTMLMediaElement, value: string) {
      source(this, value);
    }
  });
  replace('currentTime', {
    get(this: HTMLMediaElement) {
      return clock(this).time;
    },
    set(this: HTMLMediaElement, value: number) {
      clock(this).time = value;
    }
  });
  replace('duration', {
    get() {
      return 20;
    }
  });
  replace('readyState', {
    get() {
      return 2;
    }
  });
  replace('paused', {
    get(this: HTMLMediaElement) {
      return clock(this).paused;
    }
  });
  replace('ended', {
    get() {
      return false;
    }
  });
  replace('seeking', {
    get() {
      return false;
    }
  });
  replace('load', { value() {} });
  replace('play', {
    value(this: HTMLMediaElement) {
      clock(this).paused = false;
      return Promise.resolve();
    }
  });
  replace('pause', {
    value(this: HTMLMediaElement) {
      const value = clock(this);
      const running = !value.paused;
      value.paused = true;
      if (alive && running) this.dispatchEvent(new Event('pause'));
    }
  });
  return () => {
    alive = false;
    Element.prototype.setAttribute = originalAttribute;
    for (const [key, original] of originals) {
      if (original) Object.defineProperty(media, key, original);
      else Reflect.deleteProperty(media, key);
    }
  };
}

/** Шина сохраняет направление сообщений общей пары окон; первый подписчик принадлежит владельцу. */
function windowOptions(): StoryOptions {
  return {
    createApi: () => {
      const model: WindowModel = {
        api: null as unknown as MontageWindowApi,
        messages: [],
        listeners: new Set(),
        closed: new Set(),
        active: null,
        pendingReady: false
      };
      model.api = {
        open: async (id) => {
          model.active = id;
          // Витрина монтирует дочерний renderer в flushSync раньше имитации открытия окна.
          if (model.pendingReady) {
            model.pendingReady = false;
            [...model.listeners][0]?.({ session: id, message: { type: 'ready' } });
          }
        },
        close: async (id) => {
          if (model.active !== id) return;
          model.active = null;
          model.closed.forEach((listener) => listener(id));
        },
        onMessage: (listener) => {
          model.listeners.add(listener);
          return () => model.listeners.delete(listener);
        },
        onClosed: (listener) => {
          model.closed.add(listener);
          return () => model.closed.delete(listener);
        },
        send: (message) => {
          model.messages.push(structuredClone(message));
          if (message.type === 'ready' && !model.active) {
            model.pendingReady = true;
            return;
          }
          const toPlayer = message.type === 'state' || message.type === 'command';
          const subscribers = [...model.listeners];
          for (const listener of toPlayer ? subscribers.slice(1) : subscribers.slice(0, 1))
            listener({ session: model.active ?? '', message: structuredClone(message) });
        }
      };
      const session = createStoryApi({ montageWindow: model.api, shell: { fileUrl: (path) => `fake-media:${encodeURIComponent(path)}` } });
      models.set(session.api, model);
      session.onCleanup(installClocks());
      session.onCleanup(() => {
        model.listeners.clear();
        model.closed.clear();
      });
      return session;
    }
  };
}

/** Частота контекста намеренно остаётся 30; отдельное окно обязано читать частоту переданного снимка. */
function MontageWindowHarness({ fps }: { fps: number }): ReactElement {
  const contextFps = useProjectFps();
  const { mode } = useThemeMode();
  const [frame, setFrame] = useState(240);
  const [seekVersion, setSeekVersion] = useState(0);
  const [loop, setLoop] = useState(false);
  const [volume, setVolume] = useState(30);
  const [metadata, setMetadata] = useState<Record<string, number>>({});
  const [trackFrames, setTrackFrames] = useState<number | null>(null);
  const draft = useMemo<MontageDraft>(
    () => ({
      schema_version: 1,
      name: 'Проба переноса',
      audio: { path: 'track.stub', source_sha256: 'synthetic-track', start_frame: 2 * fps, end_frame_exclusive: 14 * fps },
      clips: [
        {
          id: 'a',
          scene: 'M01',
          kind: 'video',
          path: 'first.stub',
          source_sha256: 'synthetic-first',
          source_start_frame: fps,
          source_end_frame_exclusive: 7 * fps,
          source_frames: null
        },
        {
          id: 'b',
          scene: 'M02',
          kind: 'video',
          path: 'second.stub',
          source_sha256: 'synthetic-second',
          source_start_frame: 3 * fps,
          source_end_frame_exclusive: 9 * fps,
          source_frames: null
        }
      ],
      base_scenes_sha256: 'synthetic',
      base_manifest_sha256: {}
    }),
    [fps]
  );
  const onMetadata = (path: string, frames: number): void => setMetadata((current) => (current[path] === frames ? current : { ...current, [path]: frames }));
  const onPreferences = (nextLoop: boolean, nextVolume: number): void => {
    setLoop(nextLoop);
    setVolume(nextVolume);
  };
  const detached = useDetachedMontage(
    { project: '/synthetic', fps, draft, trackUrl: 'fake-track:', frame, seekVersion, selectedClipId: 'a', suspended: false, theme: mode, loop, volume },
    {
      onFrame: setFrame,
      onMetadata,
      onTrackFrames: setTrackFrames,
      onPreferences,
      onError: (error) => {
        throw error;
      }
    }
  );
  const preview = {
    project: '/synthetic',
    fps,
    draft,
    trackUrl: 'fake-track:',
    frame,
    seekVersion,
    selectedClipId: 'a',
    suspended: false,
    loop,
    volume,
    onPreferences,
    onFrame: setFrame,
    onMetadata,
    onTrackFrames: setTrackFrames
  };
  return (
    <Stack spacing={1}>
      <Typography data-testid="window-state">
        Контекст: {contextFps}; сетка: {fps}; кадр: {frame}; звук: {trackFrames}; метаданные: {JSON.stringify(metadata)}; цикл: {String(loop)}; громкость:{' '}
        {volume}.
      </Typography>
      <Stack direction="row" spacing={1}>
        <Button onClick={detached.detached ? detached.close : detached.open}>{detached.detached ? 'Вернуть плеер' : 'Вынести плеер'}</Button>
        <Button
          onClick={() => {
            setFrame(0);
            setSeekVersion((version) => version + 1);
          }}
        >
          Первый кадр
        </Button>
        <Button
          onClick={() => {
            setFrame(12 * fps - 1);
            setSeekVersion((version) => version + 1);
          }}
        >
          Последний кадр
        </Button>
      </Stack>
      {detached.detached ? (
        <div data-testid="detached-preview">
          <MontagePlayerPage />
        </div>
      ) : (
        <div data-testid="inline-preview">
          <MontagePreview {...preview} />
        </div>
      )}
    </Stack>
  );
}

const meta = {
  title: 'Монтаж/Отдельный плеер без кодеков',
  component: MontageWindowHarness,
  tags: ['!autodocs', 'ci'],
  parameters: { songframe: windowOptions(), controls: { disable: true } }
} satisfies Meta<typeof MontageWindowHarness>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Одинаковая проверка трёх сеток: позиции, метаданные, границы стыка, возврат, настройки и повторное открытие. */
const roundtrip: NonNullable<Story['play']> = async ({ canvasElement, args }) => {
  const screen = within(canvasElement);
  const model = models.get(window.api)!;
  const fps = args.fps;
  const state = screen.getByTestId('window-state');
  const active = () => canvasElement.querySelector('[data-testid="detached-preview"], [data-testid="inline-preview"]')!;
  const audio = () => active().querySelector('audio')!;
  const video = () => [...active().querySelectorAll('video')].find((item) => item.style.visibility === 'visible')!;
  await waitFor(() => expect(audio().currentTime).toBeCloseTo(2 + 240 / fps, 6));
  await expect(state).toHaveTextContent(`Контекст: 30; сетка: ${fps}; кадр: 240;`);
  await userEvent.click(screen.getByRole('button', { name: 'Вынести плеер' }));
  await screen.findByTestId('detached-preview');
  await waitFor(() => expect(model.messages.some((message) => message.type === 'state' && message.state.fps === fps)).toBe(true));
  await waitFor(() => expect(audio().currentTime).toBeCloseTo(2 + 240 / fps, 6));
  await expect(video().currentTime).toBeCloseTo(240 / fps - 3, 6);
  await expect(state).toHaveTextContent(`звук: ${20 * fps};`);
  await expect(state).toHaveTextContent(new RegExp(`"second[.]stub":${20 * fps}[,}]`));
  await expect(model.messages.some((message) => message.type === 'metadata' && message.frames === 20 * fps)).toBe(true);
  await expect(model.messages.some((message) => message.type === 'trackFrames' && message.frames === 20 * fps)).toBe(true);
  await userEvent.click(screen.getByRole('button', { name: 'Первый кадр' }));
  await waitFor(() => expect(audio().currentTime).toBe(2));
  await userEvent.click(within(active() as HTMLElement).getByRole('button', { name: montageTexts.previousFrame }));
  await expect(state).toHaveTextContent('кадр: 0;');
  await userEvent.click(within(active() as HTMLElement).getByRole('button', { name: montageTexts.nextFrame }));
  await waitFor(() => expect(audio().currentTime).toBeCloseTo(2 + 1 / fps, 6));
  await userEvent.click(screen.getByRole('button', { name: 'Последний кадр' }));
  await waitFor(() => expect(audio().currentTime).toBeCloseTo(14 - 1 / fps, 6));
  await userEvent.click(within(active() as HTMLElement).getByRole('button', { name: montageTexts.nextFrame }));
  await expect(state).toHaveTextContent(`кадр: ${12 * fps - 1};`);
  await userEvent.click(within(active() as HTMLElement).getByRole('button', { name: montageTexts.previewCut }));
  await waitFor(() => expect(audio().currentTime).toBe(6));
  audio().currentTime = 10;
  await waitFor(() => expect(state).toHaveTextContent(`кадр: ${8 * fps - 1};`));
  await userEvent.click(within(active() as HTMLElement).getByRole('checkbox', { name: montageTexts.loop }));
  await expect(state).toHaveTextContent('цикл: true;');
  await userEvent.click(screen.getByRole('button', { name: 'Вернуть плеер' }));
  await screen.findByTestId('inline-preview');
  await waitFor(() => expect(model.listeners.size).toBe(1));
  await expect(state).toHaveTextContent(`кадр: ${8 * fps - 1};`);
  await expect(within(active() as HTMLElement).getByRole('checkbox', { name: montageTexts.loop })).toBeChecked();
  await userEvent.click(screen.getByRole('button', { name: 'Вынести плеер' }));
  await screen.findByTestId('detached-preview');
  await waitFor(() => expect(model.listeners.size).toBe(2));
  await userEvent.click(screen.getByRole('button', { name: 'Вернуть плеер' }));
  await screen.findByTestId('inline-preview');
  await waitFor(() => expect(model.listeners.size).toBe(1));
  for (const element of canvasElement.querySelectorAll('audio, video')) await expect(element.hasAttribute('src')).toBe(false);
};

export const Frames24: Story = { name: '24 FPS · перенос и возврат, границы и метаданные', args: { fps: 24 }, play: roundtrip };
export const Frames25: Story = { name: '25 FPS · перенос и возврат, границы и метаданные', args: { fps: 25 }, play: roundtrip };
export const Frames30: Story = { name: '30 FPS · перенос и возврат, границы и метаданные', args: { fps: 30 }, play: roundtrip };
