/** Контракты браузерного API проверяются в Node без загрузки Storybook и Wails. */
import { describe, expect, it, vi } from 'vitest';
import { deferred } from './hookHarness';
import { historyStoryJob } from './jobHistoryStories';
import { createStoryApi, storyFileUrl, StorySessionClosedError, STORY_IMAGE_PATH, STORY_VIDEO_PATH } from './storybook';

describe('окружение историй', () => {
  it('сохраняет sync/async сигнатуры и называет ненастроенный метод', async () => {
    const session = createStoryApi();
    expect(typeof session.api.shell.fileUrl(STORY_VIDEO_PATH)).toBe('string');
    await expect(session.api.components.state()).rejects.toThrow('components.state');
    expect(() => session.api.diagnostics.reportRendererError({ kind: 'error', message: 'ошибка' })).toThrow('diagnostics.reportRendererError');
    expect(() => session.api.montageWindow.send({ type: 'ready' })).toThrow('montageWindow.send');
    await expect(session.api.projects.close()).rejects.toThrow('projects.close');
    await expect(session.api.jobs.saveHistory('synthetic')).rejects.toThrow('jobs.saveHistory');
  });

  it('отписывает слушателей всех каналов и очищает только закрытую сессию', () => {
    const first = createStoryApi();
    const second = createStoryApi();
    const afterDispose: (() => void)[] = [];
    // Проверяем отписку вручную и очистку повторной подписки при общем dispose.
    const checkSubscription = <T>(subscribe: (listener: (value: T) => void) => () => void, emit: (value: T) => void, payload: T): void => {
      const listener = vi.fn();
      const unsubscribe = subscribe(listener);
      emit(payload);
      expect(listener).toHaveBeenCalledExactlyOnceWith(payload);
      unsubscribe();
      emit(payload);
      expect(listener).toHaveBeenCalledTimes(1);
      subscribe(listener);
      emit(payload);
      expect(listener).toHaveBeenCalledTimes(2);
      listener.mockClear();
      afterDispose.push(() => {
        emit(payload);
        expect(listener).not.toHaveBeenCalled();
        expect(() => subscribe(listener)).toThrow(StorySessionClosedError);
      });
    };
    checkSubscription(first.api.agents.onEvent, first.emit.agentEvent, { jobId: 'job', project: '/mock', sequence: 1, phase: 'test', type: 'started' });
    checkSubscription(first.api.notifications.onOpen, first.emit.notificationOpen, { project: '/mock', route: '/project/scenario' });
    checkSubscription(first.api.environment.onLoginUrl, first.emit.loginUrl, { provider: 'test', url: 'https://example.test/login' });
    checkSubscription(first.api.montageWindow.onMessage, first.emit.montageMessage, { session: 'test', message: { type: 'ready' } });
    checkSubscription(first.api.montageWindow.onClosed, first.emit.montageClosed, 'test');
    checkSubscription(first.api.cameraWindow.onMessage, first.emit.cameraMessage, { session: 'camera', message: { type: 'ready' } });
    checkSubscription(first.api.cameraWindow.onClosed, first.emit.cameraClosed, 'camera');
    checkSubscription(first.api.shell.onFilesDropped, first.emit.filesDropped, { targetId: 'drop', paths: ['/mock/трек.mp3'] });
    const isolated = vi.fn();
    second.api.montageWindow.onClosed(isolated);
    const cleanup = vi.fn();
    first.onCleanup(cleanup);
    first.dispose();
    first.dispose();
    for (const check of afterDispose) check();
    expect(cleanup).toHaveBeenCalledTimes(1);
    expect(isolated).not.toHaveBeenCalled();
    const id = 'вторая';
    second.emit.montageClosed(id);
    expect(isolated).toHaveBeenCalledExactlyOnceWith(id);
  });

  it('отклоняет подписку до обращения к модели и оставляет пояснение разработчику', () => {
    const onClosed = vi.fn(() => vi.fn());
    const session = createStoryApi({ montageWindow: { onClosed } });
    session.dispose();
    const subscribe = vi.fn(() => session.api.montageWindow.onClosed(vi.fn()));
    expect(subscribe).toThrow(StorySessionClosedError);
    expect(subscribe.mock.results[0].value).toMatchObject({ message: expect.stringMatching(/Storybook.*\p{L}/u) });
    expect(onClosed).not.toHaveBeenCalled();
  });

  it('отклоняет отложенный ответ закрытой истории и не трогает следующую', async () => {
    const pending = deferred<void>();
    const close = vi.fn(() => pending.promise);
    const first = createStoryApi({ projects: { close } });
    const operation = first.api.projects.close();
    expect(close).toHaveBeenCalledOnce();
    first.dispose();
    const nextClose = vi.fn(async () => undefined);
    const second = createStoryApi({ projects: { close: nextClose } });
    pending.resolve();
    await expect(operation).rejects.toBeInstanceOf(StorySessionClosedError);
    expect(close).toHaveBeenCalledOnce();
    expect(nextClose).not.toHaveBeenCalled();
    await second.api.projects.close();
    expect(nextClose).toHaveBeenCalledTimes(1);
  });

  it('разрешает медиа под подпапкой, Windows-пути, кириллицу и query версии', () => {
    const base = 'https://example.test/каталог/iframe.html?id=история';
    expect(storyFileUrl('C:\\макеты с пробелом\\story-video.mp4?v=7', base)).toBe(
      'https://example.test/%D0%BA%D0%B0%D1%82%D0%B0%D0%BB%D0%BE%D0%B3/media/story-video.mp4?v=7'
    );
    expect(storyFileUrl(STORY_IMAGE_PATH, 'https://example.test/demo/iframe.html')).toBe('https://example.test/demo/media/story-image.png');
    expect(storyFileUrl('/чужой/проект/private.png', base)).toContain('/media/missing-story-file');
  });

  it('сохраняет историю только в открытой сессии', async () => {
    const saved = structuredClone(historyStoryJob);
    delete saved.storageError;
    const saveHistory = vi.fn(async () => structuredClone(saved));
    const session = createStoryApi({ jobs: { saveHistory } });
    await expect(session.api.jobs.saveHistory(historyStoryJob.id)).resolves.toEqual(saved);
    expect(saveHistory).toHaveBeenCalledExactlyOnceWith(historyStoryJob.id);
    saveHistory.mockClear();
    session.dispose();
    await expect(session.api.jobs.saveHistory(historyStoryJob.id)).rejects.toBeInstanceOf(StorySessionClosedError);
    expect(saveHistory).not.toHaveBeenCalled();
  });
});
