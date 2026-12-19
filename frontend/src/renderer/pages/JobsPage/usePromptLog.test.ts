/** Порядок настоящего опроса на управляемых ответах журнала, без проектных файлов. */
import type * as React from 'react';
import type { PromptLogSummary } from '@shared/types';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { PROMPT_LOG_POLL_MS, usePromptLog } from './usePromptLog';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
// String(error) добавляет префикс, которого нет в журнале.
vi.mock('../../state', async (original) => {
  const { describeError } = await original<typeof import('../../state')>();
  return { useApp: () => ({ describeError }) };
});

/** Идентификатор совпадает в разных проектах, а содержимое записи различается. */
function entry(title: string): PromptLogSummary {
  return {
    id: 'one',
    kind: 'agent',
    title,
    executor: 'codex',
    model: '',
    place: { page: 'project' },
    startedAt: '2026-12-12T10:00:00Z',
    finishedAt: null,
    status: 'running',
    error: '',
    paid: false
  };
}

describe('журнал отправок при смене проекта', () => {
  const list = vi.fn<(project: string, query: string) => Promise<PromptLogSummary[]>>();
  let harness: HookHarness;
  const render = (path: string) => harness.render(() => usePromptLog([path], '')).logs[0];
  beforeEach(() => {
    vi.useFakeTimers();
    list.mockReset();
    harness = new HookHarness();
    vi.stubGlobal('window', { api: { promptLog: { list } } });
  });
  afterEach(() => {
    harness.unmount();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it.each(['успех', 'отказ'] as const)('при A → B → A отбрасывает поздний %s прежнего опроса', async (outcome) => {
    const old = deferred<PromptLogSummary[]>();
    list
      .mockResolvedValueOnce([entry('A')])
      .mockReturnValueOnce(old.promise)
      .mockResolvedValueOnce([entry('B')])
      .mockResolvedValueOnce([entry('A новый')]);
    render('/a');
    await settle();
    expect(render('/a').entries).toEqual([entry('A')]);
    await vi.advanceTimersByTimeAsync(PROMPT_LOG_POLL_MS);
    expect(render('/b')).toBeUndefined();
    await settle();
    expect(render('/b').entries).toEqual([entry('B')]);
    expect(render('/a')).toBeUndefined();
    await settle();
    if (outcome === 'успех') old.resolve([entry('A старый')]);
    else old.reject(new Error('Прежний отказ'));
    await settle();
    expect(render('/a')).toEqual({ project: '/a', entries: [entry('A новый')], error: null });
    expect(vi.getTimerCount()).toBe(1);
  });

  it('сохраняет список при отказе своего опроса и восстанавливает чтение', async () => {
    const first = entry('Первый');
    const next = entry('Следующий');
    const error = new Error('Журнал занят');
    list.mockResolvedValueOnce([first]).mockRejectedValueOnce(error).mockResolvedValueOnce([next]);
    render('/a');
    await settle();
    await vi.advanceTimersByTimeAsync(PROMPT_LOG_POLL_MS);
    expect(render('/a')).toEqual({ project: '/a', entries: [first], error: error.message });
    await vi.advanceTimersByTimeAsync(PROMPT_LOG_POLL_MS);
    expect(render('/a')).toEqual({ project: '/a', entries: [next], error: null });
    expect(list.mock.calls).toEqual([
      ['/a', ''],
      ['/a', ''],
      ['/a', '']
    ]);
    harness.unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('отбрасывает запоздалое совпадение и не перечитывает журналы на каждую букву', async () => {
    const old = deferred<PromptLogSummary[]>();
    const search = (query: string) => harness.render(() => usePromptLog(['/a', '/b'], query));
    list
      .mockReturnValueOnce(old.promise)
      .mockRejectedValueOnce(new Error('Ошибка чтения'))
      .mockResolvedValueOnce([entry('A')])
      .mockResolvedValueOnce([entry('B')]);
    search('один');
    await vi.advanceTimersByTimeAsync(300);
    expect(search('один').logs).toEqual([{ project: '/b', entries: [], error: 'Ошибка чтения' }]);
    search('д');
    search('дв');
    search('два');
    await vi.advanceTimersByTimeAsync(300);
    old.resolve([entry('Лишняя запись')]);
    await settle();
    expect(search('два').logs.flatMap((log) => log.entries)).toEqual([entry('A'), entry('B')]);
    expect(list.mock.calls).toEqual([
      ['/a', 'один'],
      ['/b', 'один'],
      ['/a', 'два'],
      ['/b', 'два']
    ]);
    harness.render(() => usePromptLog([], ''));
    expect(vi.getTimerCount()).toBe(0);
  });
});
