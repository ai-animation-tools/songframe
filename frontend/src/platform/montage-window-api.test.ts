/**
 * Адаптер группы montageWindow: open/close/send идут в MontageWindowService, события
 * montage-window:message/closed — в подписки контракта. Проверяются порядок отправки
 * (вызовы Wails параллельны, а окно ждёт сообщения по порядку), синхронный send без
 * исключений и доставка сообщений окну плеера только после базового адреса файлов.
 * Bindings подменяются целиком: Wails runtime и Go не запускаются.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MontageWindowEvent, MontageWindowMessage, MontageWindowState } from '@shared/montage-window';
import { createApi, type Bindings } from './api';

type Listener = (event: { data: unknown }) => void;

/** Bindings с одним сервисом окна плеера, базовым адресом файлов и шиной событий по именам. */
function harness(
  montage: Record<string, unknown>,
  fileBase: () => Promise<{ url: string; windows: boolean }> = async () => ({ url: 'http://127.0.0.1:4100', windows: false })
) {
  const listeners = new Map<string, Set<Listener>>();
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  const b = {
    shell: async () => ({ FileBase: fileBase }) as never,
    montageWindow: async () => montage as never,
    app: missing,
    events: async () => ({
      on: (name: string, listener: Listener) => {
        const set = listeners.get(name) ?? new Set<Listener>();
        set.add(listener);
        listeners.set(name, set);
        return () => set.delete(listener);
      }
    })
  } as unknown as Bindings;
  const emit = (name: string, data: unknown) => listeners.get(name)?.forEach((listener) => listener({ data }));
  return { api: createApi(b), emit };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

describe('montageWindow поверх MontageWindowService', () => {
  afterEach(() => vi.restoreAllMocks());

  it('open/close возвращают ответ Go и его ошибку', async () => {
    const Open = vi.fn(async () => undefined);
    const Close = vi.fn(async () => Promise.reject(Object.assign(new Error('Не удалось открыть отдельное окно плеера.'), { name: 'RuntimeError' })));
    const { api } = harness({ Open, Close });
    await expect(api.montageWindow.open('сессия')).resolves.toBeUndefined();
    expect(Open).toHaveBeenCalledWith('сессия');
    await expect(api.montageWindow.close('сессия')).rejects.toMatchObject({
      code: 'SERVICE_FAILED',
      method: 'montageWindow.close',
      message: 'Не удалось открыть отдельное окно плеера.'
    });
  });

  it('send синхронен, отправляет сообщения строго по очереди и не бросает при сбое', async () => {
    const sent: MontageWindowMessage[] = [];
    const pending: Array<() => void> = [];
    const error = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const Send = vi.fn(
      (message: MontageWindowMessage) =>
        new Promise<void>((resolve, reject) => {
          sent.push(message);
          pending.push(() => (message.type === 'ready' ? reject(new Error('окно закрыто')) : resolve()));
        })
    );
    const { api } = harness({ Send });
    expect(api.montageWindow.send({ type: 'ready' })).toBeUndefined();
    api.montageWindow.send({ type: 'frame', frame: 1 });
    api.montageWindow.send({ type: 'frame', frame: 2 });
    await tick();
    // Следующий вызов ждёт ответа предыдущего, даже если тот завершился ошибкой.
    expect(sent).toEqual([{ type: 'ready' }]);
    pending.shift()?.();
    await tick();
    expect(sent).toEqual([{ type: 'ready' }, { type: 'frame', frame: 1 }]);
    expect(error).toHaveBeenCalledOnce();
    pending.shift()?.();
    await tick();
    pending.shift()?.();
    await tick();
    expect(sent).toEqual([{ type: 'ready' }, { type: 'frame', frame: 1 }, { type: 'frame', frame: 2 }]);
    expect(error).toHaveBeenCalledOnce();
  });

  it.each([
    { windows: false, path: '/proj\\take/plan 1.mp4', part: 'proj%5Ctake/plan%201.mp4' },
    { windows: true, path: 'C:\\proj\\take\\plan 1.mp4', part: 'C:/proj/take/plan%201.mp4' }
  ])('окно плеера ждёт адрес и ОС, сохраняет порядок и отписку ($windows)', async ({ windows, path, part }) => {
    let resolveBase: (value: { url: string; windows: boolean }) => void = () => undefined;
    const { api, emit } = harness({}, () => new Promise((resolve) => (resolveBase = resolve)));
    const received: Array<{ event: MontageWindowEvent; url: string }> = [];
    const unsubscribe = api.montageWindow.onMessage((event) => received.push({ event, url: api.shell.fileUrl(path) }));
    await tick();
    emit('montage-window:message', { session: 's', message: { type: 'ready' } });
    emit('montage-window:message', { session: 's', message: { type: 'frame', frame: 5 } });
    await tick();
    expect(received).toEqual([]);
    const url = 'http://127.0.0.1:4100';
    resolveBase({ url, windows });
    await tick();
    expect(received).toEqual([
      { event: { session: 's', message: { type: 'ready' } }, url: `${url}/file/${part}` },
      {
        event: { session: 's', message: { type: 'frame', frame: 5 } },
        url: `${url}/file/${part}`
      }
    ]);
    emit('montage-window:message', { session: 's', message: { type: 'trackFrames', frames: 90 } });
    unsubscribe();
    await tick();
    expect(received).toHaveLength(2);
  });

  it.each([24, 25, 30])('передаёт FPS %s со снимком и возвращает сообщения дочернего окна', async (fps) => {
    const Send = vi.fn(async () => undefined);
    const { api, emit } = harness({ Send });
    const state: MontageWindowState = {
      project: '/синтетика',
      fps,
      frame: 240,
      seekVersion: 1,
      trackUrl: null,
      selectedClipId: null,
      suspended: false,
      theme: 'dark',
      loop: false,
      volume: 30,
      draft: {
        schema_version: 1,
        name: 'Проба',
        audio: { path: '', start_frame: 0, end_frame_exclusive: 12 * fps },
        clips: [],
        base_scenes_sha256: '',
        base_manifest_sha256: {}
      }
    };
    api.montageWindow.send({ type: 'state', state });
    await tick();
    expect(Send).toHaveBeenCalledWith({ type: 'state', state });
    const received = vi.fn();
    const unsubscribe = api.montageWindow.onMessage(received);
    await tick();
    emit('montage-window:message', { session: 's', message: { type: 'metadata', path: 'stub', frames: 20 * fps } });
    await tick();
    expect(received).toHaveBeenCalledWith({ session: 's', message: { type: 'metadata', path: 'stub', frames: 20 * fps } });
    unsubscribe();
  });

  it('closed передаёт сессию и отписывается', async () => {
    const { api, emit } = harness({});
    const listener = vi.fn();
    const unsubscribe = api.montageWindow.onClosed(listener);
    await tick();
    emit('montage-window:closed', 'сессия');
    expect(listener).toHaveBeenCalledWith('сессия');
    unsubscribe();
    emit('montage-window:closed', 'сессия');
    expect(listener).toHaveBeenCalledOnce();
  });
});
