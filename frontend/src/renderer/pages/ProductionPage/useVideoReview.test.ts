/** Управляемые ответы проверяют границы контекста и остановку опроса без Wails и настоящего агента. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Api } from '@shared/api';
import type { VideoReviewView } from '@shared/video-review';
import { videoReviewTexts } from '@shared/texts/video-review';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useVideoReview } from './useVideoReview';

// Смена пакета очищает прежний опрос через зависимости эффекта, сохраняя тот же экземпляр панели.
vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
let harness: HookHarness;
const fixture = vi.hoisted(() => ({
  notify: vi.fn(),
  state: { current: '/project' },
  describeError: (error: unknown) => (error instanceof Error ? error.message : String(error))
}));
vi.mock('../../state', () => ({ useApp: () => ({ state: fixture.state, notify: fixture.notify, describeError: fixture.describeError }) }));
const api = { view: vi.fn<Api['videoReview']['view']>(), start: vi.fn<Api['videoReview']['start']>(), cancel: vi.fn<Api['videoReview']['cancel']>() };
const idle: VideoReviewView = {
  status: 'idle',
  job: null,
  report: null,
  frames: [],
  stale: false,
  canStart: true,
  reason: null,
  error: null,
  durationSeconds: 8
};
const running: VideoReviewView = { ...idle, status: 'running', canStart: false };
const complete: VideoReviewView = { ...idle, status: 'completed', report: { schemaVersion: 1, summary: 'Сохранённый отчёт.', findings: [], limitations: [] } };
function draw(dir = '/project/pkg-a') {
  return harness.render(() => useVideoReview(dir));
}
beforeEach(() => {
  vi.useFakeTimers();
  harness = new HookHarness();
  vi.clearAllMocks();
  api.view.mockReset().mockResolvedValue(idle);
  api.start.mockReset().mockResolvedValue(running);
  api.cancel.mockReset().mockResolvedValue({ ...idle, status: 'cancelled' });
  vi.stubGlobal('window', { api: { videoReview: api } });
});
afterEach(() => {
  harness.unmount();
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('чтение и опрос проверки видео', () => {
  it('показывает сохранённый отчёт и не опрашивает готовое состояние', async () => {
    api.view.mockResolvedValue(complete);
    draw();
    await settle();
    expect(draw().view).toStrictEqual(complete);
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it('опрашивает выполняющееся задание и прекращает опрос после отчёта', async () => {
    api.view.mockResolvedValueOnce(running).mockResolvedValue(complete);
    draw();
    await settle();
    await vi.advanceTimersByTimeAsync(1500);
    expect(draw().view).toStrictEqual(complete);
    expect(api.view).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(api.start).not.toHaveBeenCalled();
    expect(api.cancel).not.toHaveBeenCalled();
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(videoReviewTexts.readyNotice, 'success');
  });
  it('перечитывает вид, пока проект занят другим заданием, и открывает запуск без уведомления', async () => {
    const busy = { ...idle, canStart: false, busy: true, reason: 'Дождитесь завершения текущего задания проекта.' };
    api.view.mockResolvedValueOnce(busy).mockResolvedValueOnce(busy).mockResolvedValue(idle);
    draw();
    await settle();
    expect(draw().view?.canStart).toBe(false);
    await vi.advanceTimersByTimeAsync(1500);
    expect(draw().view?.canStart).toBe(false);
    await vi.advanceTimersByTimeAsync(1500);
    expect(draw().view?.canStart).toBe(true);
    expect(api.view).toHaveBeenCalledTimes(3);
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.view).toHaveBeenCalledTimes(3);
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it('оставляет актуальную ошибку чтения для явного повтора', async () => {
    const failure = new Error('Ошибка чтения.');
    api.view.mockRejectedValueOnce(failure);
    draw();
    await settle();
    expect(draw().error).toBe(failure.message);
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.view).toHaveBeenCalledExactlyOnceWith('/project', '/project/pkg-a');
    expect(fixture.notify).not.toHaveBeenCalled();
    await draw().refresh();
    expect(draw().error).toBeNull();
    expect(draw().view).toStrictEqual(idle);
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(api.start).not.toHaveBeenCalled();
    expect(api.cancel).not.toHaveBeenCalled();
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(videoReviewTexts.refreshed, 'info');
  });
  it('отмена прекращает опрос и не запускает повтор автоматически', async () => {
    api.view.mockResolvedValue(running);
    draw();
    await settle();
    await draw().cancel();
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.cancel).toHaveBeenCalledWith('/project', '/project/pkg-a');
    expect(draw().view?.status).toBe('cancelled');
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(api.start).not.toHaveBeenCalled();
  });
  it('очистка удаляет таймер и не продолжает опрос после закрытия', async () => {
    api.view.mockResolvedValue(running);
    draw();
    await settle();
    harness.unmount();
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.view).toHaveBeenCalledTimes(1);
  });
});

describe('поздние ответы проверки видео', () => {
  it.each(['success', 'error'] as const)('игнорирует поздний %s чтения предыдущего пакета', async (outcome) => {
    const old = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(old.promise).mockResolvedValue(complete);
    draw();
    draw('/project/pkg-b');
    await settle();
    if (outcome === 'success') old.resolve({ ...idle, error: 'Старый пакет.' });
    else old.reject(new Error('Старый пакет.'));
    await settle();
    expect(draw('/project/pkg-b').view?.status).toBe('completed');
    expect(draw('/project/pkg-b').error).toBeNull();
  });
  it('игнорирует позднюю ошибку опроса после новой команды того же пакета', async () => {
    api.view.mockResolvedValueOnce(running);
    const old = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(old.promise);
    draw();
    await settle();
    await vi.advanceTimersByTimeAsync(1500);
    await draw().cancel();
    old.reject(new Error('Старая ошибка опроса.'));
    await settle();
    expect(draw().error).toBeNull();
    expect(draw().view?.status).toBe('cancelled');
  });
  it('ответ запуска предыдущего пакета не меняет текущий отчёт или pending', async () => {
    const old = deferred<VideoReviewView>();
    api.start.mockReturnValueOnce(old.promise);
    draw();
    await settle();
    const operation = draw().start();
    api.view.mockResolvedValue(complete);
    draw('/project/pkg-b');
    await settle();
    old.resolve(running);
    await operation;
    expect(draw('/project/pkg-b').view?.status).toBe('completed');
    expect(draw('/project/pkg-b').pending).toBe(false);
    expect(vi.getTimerCount()).toBe(0);
  });
});

describe('ручное перечитывание статуса проверки', () => {
  it('перечитывает сохранённый failed только через view и сообщает о результате без нового запуска', async () => {
    const failed: VideoReviewView = { ...idle, status: 'failed', error: 'Прежняя ошибка агента.' };
    api.view.mockResolvedValue(failed);
    draw();
    await settle();
    expect(fixture.notify).not.toHaveBeenCalled();
    const reading = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(reading.promise);
    const refresh = draw().refresh();
    expect(draw().pending).toBe(true);
    expect(draw().refreshing).toBe(true);
    await draw().refresh();
    await draw().start();
    await draw().cancel();
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(api.start).not.toHaveBeenCalled();
    expect(api.cancel).not.toHaveBeenCalled();
    reading.resolve(failed);
    await refresh;
    expect(draw().view).toEqual(failed);
    expect(draw().error).toBeNull();
    expect(draw().pending).toBe(false);
    expect(draw().refreshing).toBe(false);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(videoReviewTexts.refreshedFailed, 'info');
  });
  it('оставляет ошибку ручного чтения видимой и разрешает повтор', async () => {
    // При сбое ручного чтения остаётся доступен предыдущий отчёт.
    api.view.mockResolvedValueOnce(complete);
    draw();
    await settle();
    const failure = new Error('Файл статуса недоступен.');
    api.view.mockRejectedValueOnce(failure);
    await draw().refresh();
    expect(draw().error).toBe(failure.message);
    expect(draw().pending).toBe(false);
    expect(draw().refreshing).toBe(false);
    expect(draw().view).toStrictEqual(complete);
    expect(api.view).toHaveBeenCalledTimes(2);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(failure.message, 'error');
    await draw().refresh();
    expect(draw().error).toBeNull();
    expect(draw().view).toStrictEqual(idle);
    expect(api.view).toHaveBeenCalledTimes(3);
    expect(api.cancel).not.toHaveBeenCalled();
    expect(fixture.notify).toHaveBeenCalledTimes(2);
    expect(fixture.notify).toHaveBeenLastCalledWith(videoReviewTexts.refreshed, 'info');
    expect(api.start).not.toHaveBeenCalled();
  });
  it('не добавляет подтверждения ручного чтения к первому снимку или фоновому опросу', async () => {
    api.view.mockResolvedValue(running);
    draw();
    await settle();
    await vi.advanceTimersByTimeAsync(4500);
    expect(api.view).toHaveBeenCalledTimes(4);
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(draw().pending).toBe(false);
    expect(draw().refreshing).toBe(false);
  });
  it('не запускает чтение параллельно команде агента', async () => {
    draw();
    await settle();
    const starting = deferred<VideoReviewView>();
    api.start.mockReturnValueOnce(starting.promise);
    const start = draw().start();
    await draw().refresh();
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(draw().pending).toBe(true);
    expect(draw().refreshing).toBe(false);
    starting.resolve(running);
    await start;
    expect(draw().pending).toBe(false);
    expect(fixture.notify).not.toHaveBeenCalled();
  });
  it.each(['success', 'error'] as const)('поздний %s ручного чтения прежнего пакета не гасит новую загрузку и не уведомляет', async (outcome) => {
    draw();
    await settle();
    const old = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(old.promise);
    const oldRefresh = draw().refresh();
    draw('/project/pkg-b');
    await settle();
    const latest = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(latest.promise);
    const latestRefresh = draw('/project/pkg-b').refresh();
    if (outcome === 'success') old.resolve({ ...idle, status: 'failed' });
    else old.reject(new Error('Ошибка прежнего пакета.'));
    await oldRefresh;
    expect(draw('/project/pkg-b').pending).toBe(true);
    expect(draw('/project/pkg-b').refreshing).toBe(true);
    expect(draw('/project/pkg-b').error).toBeNull();
    expect(fixture.notify).not.toHaveBeenCalled();
    latest.resolve(idle);
    await latestRefresh;
    expect(draw('/project/pkg-b').pending).toBe(false);
    expect(fixture.notify).toHaveBeenCalledExactlyOnceWith(videoReviewTexts.refreshed, 'info');
  });
  it('не показывает подтверждение и не ставит таймер после закрытия во время ручного чтения', async () => {
    draw();
    await settle();
    const reading = deferred<VideoReviewView>();
    api.view.mockReturnValueOnce(reading.promise);
    const refresh = draw().refresh();
    harness.unmount();
    reading.resolve(running);
    await refresh;
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });
});
