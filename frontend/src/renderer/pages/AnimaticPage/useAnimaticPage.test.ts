/** Страница самостоятельной пробы проверяется без окна, клипа и медиапроцессов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AnimaticView, JobInfo } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { useAnimaticPage } from './useAnimaticPage';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('react-router-dom', () => ({ useSearchParams: () => [new URLSearchParams(), vi.fn()] }));
const notify = vi.fn();
const refresh = vi.fn();
const context = {
  state: { current: '/synthetic/preview' },
  // Производство ожидает утверждения сценария; сборка пробы от этого не зависит.
  status: { state: 'scripted', problems: ['Сценарий нужно утвердить заново.'] },
  notify,
  refresh,
  describeError: (cause: unknown) => String(cause)
};
vi.mock('../../state', () => ({ useApp: () => context }));
const api = { animatic: { view: vi.fn(), build: vi.fn() }, jobs: { list: vi.fn() }, shell: { fileUrl: (path: string) => path } };
let harness: HookHarness;
const view = (): AnimaticView => ({
  built: {
    videoPath: '/synthetic/preview/animatic.mp4',
    manifestPath: 'manifest.json',
    videoSha256: 'preview',
    duration: 2,
    totalFrames: 48,
    builtAt: '2026-12-11T00:00:00Z',
    fresh: true,
    counts: { video: 1, cards: 0, keyframes: 0 }
  },
  shots: [],
  cardsFresh: true,
  problems: []
});
const render = () => harness.render(useAnimaticPage);

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  context.state.current = '/synthetic/preview';
  harness = new HookHarness();
  api.animatic.view.mockResolvedValue(view());
  api.animatic.build.mockResolvedValue({ id: 'preview-job', status: 'running' });
  api.jobs.list.mockResolvedValue([]);
  vi.stubGlobal('window', { api });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('самостоятельная проба аниматика', () => {
  it.each([true, false])('запускает проверку или сборку planOnly=%s без приёмки сценария', async (planOnly) => {
    render();
    await settle();
    await render().build(planOnly);
    expect(api.animatic.build).toHaveBeenCalledWith('/synthetic/preview', planOnly);
    expect(notify).not.toHaveBeenCalled();
    expect(render()).not.toHaveProperty('setStatus');
    expect(render()).not.toHaveProperty('accepted');
    expect(refresh).not.toHaveBeenCalled();
  });

  it('сохраняет диагностику устаревшей пробы и доступность её видео без принятия', async () => {
    const stale = view();
    stale.built!.fresh = false;
    stale.problems = ['Материал изменился после сборки.'];
    api.animatic.view.mockResolvedValue(stale);
    render();
    await settle();
    const page = render();
    expect(page.view?.built?.fresh).toBe(false);
    expect(page.view?.problems).toEqual(stale.problems);
    expect(page.videoUrl).toContain('/synthetic/preview/animatic.mp4');
    expect(page).not.toHaveProperty('confirm');
    expect(page).not.toHaveProperty('setStatus');
  });
});

/** Запись общего менеджера: принадлежность проекту важна и для блокировки, и для итога. */
const job = (project: string, status: JobInfo['status'] = 'running'): JobInfo => ({
  id: `animatic-${project}`,
  project,
  kind: 'animatic',
  title: 'Сборка пробы',
  status,
  startedAt: '2026-12-11T00:00:00Z',
  finishedAt: status === 'running' ? null : '2026-12-11T00:01:00Z',
  log: '',
  code: null,
  steps: []
});

describe('восстановление наблюдения аниматика', () => {
  it('чужая сборка не блокирует текущий проект и не получает его уведомление', async () => {
    api.jobs.list.mockResolvedValue([job('/synthetic/other')]);
    render();
    await settle();
    expect(render().running).toBe(false);
    expect(render().jobs).toEqual([]);
    await vi.advanceTimersByTimeAsync(4000);
    expect(api.jobs.list).toHaveBeenCalledTimes(1);
    expect(notify).not.toHaveBeenCalled();
  });

  it.each(['done', 'failed', 'interrupted'] as const)('возвращается к running и показывает итог %s без повторной сборки', async (status) => {
    api.jobs.list.mockResolvedValueOnce([job('/synthetic/preview')]).mockResolvedValue([job('/synthetic/preview', status)]);
    render();
    await settle();
    expect(render().running).toBe(true);
    await vi.advanceTimersByTimeAsync(2000);
    expect(render().running).toBe(false);
    expect(api.animatic.view).toHaveBeenCalledTimes(2);
    expect(api.animatic.build).not.toHaveBeenCalled();
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(notify).toHaveBeenCalledWith(expect.any(String), status === 'done' ? 'success' : 'error');
    await vi.advanceTimersByTimeAsync(4000);
    expect(api.jobs.list).toHaveBeenCalledTimes(2);
  });

  it('не перекрывает опрос и отбрасывает его ответ после ухода', async () => {
    const pending = deferred<JobInfo[]>();
    api.jobs.list.mockResolvedValueOnce([job('/synthetic/preview')]).mockReturnValueOnce(pending.promise);
    render();
    await settle();
    render();
    await vi.advanceTimersByTimeAsync(6000);
    expect(api.jobs.list).toHaveBeenCalledTimes(2);
    harness.unmount();
    pending.resolve([job('/synthetic/preview', 'done')]);
    await settle();
    expect(api.animatic.view).toHaveBeenCalledTimes(1);
    expect(refresh).not.toHaveBeenCalled();
    expect(notify).not.toHaveBeenCalled();
  });

  it('читает результат после первого списка, уже вернувшего завершённое задание', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise);
    render();
    await settle();
    // До списка view мог бы снять прежний манифест и больше никогда его не перечитать.
    expect(api.animatic.view).not.toHaveBeenCalled();
    const latest = { ...view(), problems: ['Результат завершённой сборки.'] };
    api.animatic.view.mockResolvedValue(latest);
    listed.resolve([job('/synthetic/preview', 'done')]);
    await settle();
    expect(render().view).toEqual(latest);
    expect(render().running).toBe(false);
    expect(api.animatic.view).toHaveBeenCalledTimes(1);
  });

  it('поздний старый view не заменяет результат terminal-опроса', async () => {
    const previous = deferred<AnimaticView>();
    api.animatic.view.mockReturnValueOnce(previous.promise);
    api.jobs.list.mockResolvedValueOnce([job('/synthetic/preview')]).mockResolvedValue([job('/synthetic/preview', 'done')]);
    render();
    await settle();
    expect(render().running).toBe(true);
    const latest = { ...view(), problems: ['Новый результат сборки.'] };
    api.animatic.view.mockResolvedValue(latest);
    await vi.advanceTimersByTimeAsync(2000);
    previous.resolve(view());
    await settle();
    expect(render().view).toEqual(latest);
    expect(render().running).toBe(false);
    expect(notify).toHaveBeenCalledTimes(1);
  });

  it('возврат A → B → A не возобновляет отозванную начальную загрузку A', async () => {
    const listed = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValueOnce(listed.promise).mockResolvedValue([]);
    render();
    context.state.current = '/synthetic/next';
    render();
    await settle();
    context.state.current = '/synthetic/preview';
    render();
    await settle();
    expect(api.animatic.view).toHaveBeenCalledTimes(2);
    listed.resolve([job('/synthetic/preview')]);
    await settle();
    expect(api.animatic.view).toHaveBeenCalledTimes(2);
    expect(render().running).toBe(false);
    expect(render().jobs).toEqual([]);
  });

  it('поздние данные прежнего проекта не заменяют новую страницу', async () => {
    const previousView = deferred<AnimaticView>();
    api.animatic.view.mockReturnValueOnce(previousView.promise);
    render();
    await settle();
    context.state.current = '/synthetic/next';
    const next = { ...view(), problems: ['Результат нового проекта.'] };
    api.animatic.view.mockResolvedValue(next);
    render();
    await settle();
    previousView.resolve(view());
    await settle();
    expect(render().view).toEqual(next);
    expect(render().running).toBe(false);
    expect(render().jobs).toEqual([]);
  });
});

describe('быстрая сборка из открытого аниматика', () => {
  it.each(['done', 'failed', 'interrupted'] as const)('первый список уже содержит %s, итог показывается один раз', async (status) => {
    render();
    await settle();
    const project = context.state.current;
    api.animatic.build.mockResolvedValue(job(project));
    api.jobs.list.mockResolvedValue([{ ...job(project, 'failed'), id: 'old' }, job(project, status)]);
    const latest = { ...view(), problems: ['Новая сборка'] };
    api.animatic.view.mockResolvedValue(latest);
    await render().build(false);
    await render().loadJobs();
    expect(render().view).toEqual(latest);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(notify).toHaveBeenCalledTimes(1);
    expect(notify).toHaveBeenCalledWith(expect.any(String), status === 'done' ? 'success' : 'error');
  });
  it('поздний запуск не меняет другой проект', async () => {
    render();
    await settle();
    const pending = deferred<JobInfo>();
    api.animatic.build.mockReturnValueOnce(pending.promise);
    const started = render().build(false);
    context.state.current = '/synthetic/next';
    render();
    await settle();
    pending.resolve(job('/synthetic/preview'));
    await started;
    expect(render().jobs).toEqual([]);
    expect(api.jobs.list).toHaveBeenCalledTimes(2);
    expect(notify).not.toHaveBeenCalled();
  });
});
