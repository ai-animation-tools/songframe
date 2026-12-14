/** Старт проверок на подставном API: управляемые ответы, без DOM, Wails и предметных инструментов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { CHECKS_PAGE_LIST } from '../../testing/checksPageStories';
import { useChecksPage } from './useChecksPage';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const fixture = vi.hoisted(() => ({
  project: '/synthetic/checks-start',
  notify: vi.fn(),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, notify: fixture.notify, describeError: fixture.describeError }) }));
const request = vi.fn<() => Promise<JobInfo>>();
// Один управляемый ответ не должен скрывать подмену проверки записью карточек или общим запуском.
const starts = { run: vi.fn(() => request()), all: vi.fn(() => request()), views: vi.fn(() => request()) };
const list = vi.fn<() => Promise<JobInfo[]>>();
let harness: HookHarness;
const render = () => harness.render(() => useChecksPage());

/** Только синтетическая проверка: её выполнение полностью контролирует ответ jobs.list. */
function job(status: 'running' | 'done' = 'running'): JobInfo {
  return {
    id: 'start-job',
    project: fixture.project,
    kind: 'check',
    title: 'Подставная проверка',
    status,
    startedAt: '',
    finishedAt: null,
    log: '',
    code: null,
    steps: [{ tool: 'lint_registry', label: '', status, code: null }]
  };
}
const actions = {
  run: (page: ReturnType<typeof render>) => page.runCheck(CHECKS_PAGE_LIST[0]),
  all: (page: ReturnType<typeof render>) => page.runAll(),
  views: (page: ReturnType<typeof render>) => page.updateViews(CHECKS_PAGE_LIST[1])
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  fixture.project = '/synthetic/checks-start';
  harness = new HookHarness();
  list.mockResolvedValue([]);
  vi.stubGlobal('window', {
    api: {
      checks: { list: async () => CHECKS_PAGE_LIST, listReviews: async () => [], run: starts.run, runAll: starts.all, updateViews: starts.views },
      production: { view: async () => ({ shots: [{ id: 'M01' }] }) },
      jobs: { list }
    }
  });
});
afterEach(async () => {
  harness.unmount();
  await settle();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('ChecksPage: защита старта', () => {
  it.each(Object.keys(actions) as (keyof typeof actions)[])('%s: синхронный повтор, ожидание API и jobs.list не создают второе задание', async (entry) => {
    render();
    await settle();
    const response = deferred<JobInfo>();
    const jobs = deferred<JobInfo[]>();
    request.mockReturnValueOnce(response.promise);
    list.mockReturnValueOnce(jobs.promise);
    const page = render();
    const first = actions[entry](page);
    await actions[entry](page);
    expect(request).toHaveBeenCalledTimes(1);
    expect(render().starting).toBe(true);
    response.resolve(job());
    await settle();
    expect(render()).toMatchObject({ starting: true, running: true });
    await actions[entry](render());
    expect(request).toHaveBeenCalledTimes(1);
    jobs.resolve([job()]);
    await first;
    expect(render()).toMatchObject({ starting: false, running: true });
    await actions[entry](render());
    expect(request).toHaveBeenCalledTimes(1);
    list.mockResolvedValue([job('done')]);
    await render().loadJobs();
    request.mockResolvedValue(job('done'));
    await actions[entry](render());
    expect(request).toHaveBeenCalledTimes(2);
  });

  it.each(Object.keys(actions) as (keyof typeof actions)[])('%s: отказ старта снимает блокировку и позволяет повторить', async (entry) => {
    render();
    await settle();
    expect(render().scenesReady).toBe(true);
    render().setStrict(true);
    render().setNext(true);
    const args = {
      run: [fixture.project, 'lint', { strict: true }],
      all: [fixture.project, { strict: true, next: true }],
      views: [fixture.project]
    }[entry];
    const error = new Error('Синтетический отказ');
    request.mockRejectedValueOnce(error);
    await actions[entry](render());
    expect(render()).toMatchObject({ starting: false, running: false });
    expect(starts[entry].mock.calls).toEqual([args]);
    expect(request).toHaveBeenCalledTimes(1);
    expect(list).toHaveBeenCalledTimes(1);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
    expect(fixture.notify).toHaveBeenCalledWith(error.message, 'error');
    request.mockResolvedValue(job('done'));
    await actions[entry](render());
    expect(request).toHaveBeenCalledTimes(2);
    expect(starts[entry].mock.calls).toEqual([args, args]);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });

  it('отказ чтения заданий после успешного старта сохраняет занятость до успешного опроса', async () => {
    render();
    await settle();
    request.mockResolvedValue(job());
    const error = new Error('Список недоступен');
    list.mockRejectedValueOnce(error);
    await render().runAll();
    expect(render()).toMatchObject({ starting: false, running: true });
    expect(render().readErrors.jobs).toBe(error.message);
    expect(render().outcome(CHECKS_PAGE_LIST[0])).toMatchObject({ job: job(), status: 'running' });
    expect(fixture.notify).not.toHaveBeenCalled();
    await render().runAll();
    expect(request).toHaveBeenCalledTimes(1);
    list.mockResolvedValue([job('done')]);
    await render().loadJobs();
    expect(render().running).toBe(false);
    expect(render().readErrors.jobs).toBeUndefined();
    expect(render().outcome(CHECKS_PAGE_LIST[0])).toMatchObject({ job: job('done'), status: 'done' });
    expect(request).toHaveBeenCalledTimes(1);
  });

  for (const outcome of ['success', 'reject'] as const) {
    it.each(['project', 'roundtrip', 'unmount'] as const)(`поздний ${outcome} после %s не привязывает задание и не уведомляет`, async (change) => {
      render();
      await settle();
      const response = deferred<JobInfo>();
      request.mockReturnValueOnce(response.promise);
      const first = render().runAll();
      if (change === 'unmount') harness.unmount();
      else {
        fixture.project = '/synthetic/other-checks-start';
        render();
        await settle();
        if (change === 'roundtrip') {
          fixture.project = '/synthetic/checks-start';
          render();
          await settle();
        }
      }
      if (outcome === 'success') response.resolve(job());
      else response.reject(new Error('Поздний отказ'));
      await first;
      expect(render().jobs).toEqual([]);
      expect(fixture.notify).not.toHaveBeenCalled();
      if (change !== 'unmount') expect(render().starting).toBe(false);
    });
  }

  it('прежний finally после возврата не снимает занятость нового запроса', async () => {
    render();
    await settle();
    const old = deferred<JobInfo>();
    const fresh = deferred<JobInfo>();
    request.mockReturnValueOnce(old.promise).mockReturnValueOnce(fresh.promise);
    const oldPage = render();
    const first = oldPage.runAll();
    fixture.project = '/synthetic/other-checks-start';
    render();
    await settle();
    fixture.project = '/synthetic/checks-start';
    render();
    await settle();
    await oldPage.runAll();
    expect(request).toHaveBeenCalledTimes(1);
    const second = render().runAll();
    old.reject(new Error('Поздний отказ'));
    await first;
    expect(render().starting).toBe(true);
    await render().runAll();
    expect(request).toHaveBeenCalledTimes(2);
    fresh.reject(new Error('Актуальный отказ'));
    await second;
    expect(render().starting).toBe(false);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
  });
});
