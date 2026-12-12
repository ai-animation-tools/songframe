/** Порядок настоящего опроса на управляемых ответах журнала, без проектных файлов. */
import type * as React from 'react';
import type { PromptLogSummary } from '@shared/types';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { PROMPT_LOG_POLL_MS, usePromptLog } from './usePromptLog';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('../../state', () => ({ useApp: () => ({ describeError: String }) }));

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
  const list = vi.fn<(project: string) => Promise<PromptLogSummary[]>>();
  let harness: HookHarness;
  const render = (path: string) => harness.render(() => usePromptLog(path));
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
    expect(render('/b')).toEqual({ entries: null, error: null });
    await settle();
    expect(render('/b').entries).toEqual([entry('B')]);
    expect(render('/a')).toEqual({ entries: null, error: null });
    await settle();
    if (outcome === 'успех') old.resolve([entry('A старый')]);
    else old.reject(new Error('Прежний отказ'));
    await settle();
    expect(render('/a')).toEqual({ entries: [entry('A новый')], error: null });
    expect(vi.getTimerCount()).toBe(1);
  });

  it('сохраняет список при отказе своего опроса и восстанавливает чтение', async () => {
    list
      .mockResolvedValueOnce([entry('Первый')])
      .mockRejectedValueOnce(new Error('Журнал занят'))
      .mockResolvedValueOnce([entry('Следующий')]);
    render('/a');
    await settle();
    await vi.advanceTimersByTimeAsync(PROMPT_LOG_POLL_MS);
    expect(render('/a')).toEqual({ entries: [entry('Первый')], error: 'Error: Журнал занят' });
    await vi.advanceTimersByTimeAsync(PROMPT_LOG_POLL_MS);
    expect(render('/a')).toEqual({ entries: [entry('Следующий')], error: null });
    harness.unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
