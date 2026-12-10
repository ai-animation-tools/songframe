/** Проверяет реальный hook между экземплярами страницы, подставляя только React и файловый API. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../testing/hookHarness';
import { draftEnvelope, parseDraft, type DraftKind } from '@shared/drafts';
import { useDraftBackup } from './useDraftBackup';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../testing/hookHarness')).hookMocks }));
const api = { readDraft: vi.fn(), writeDraft: vi.fn(), removeDraft: vi.fn() };
const mounted: HookHarness[] = [];
let disk: string;
const error = vi.fn();
function page(project = '/synthetic/alpha', kind: DraftKind = 'schemes') {
  const harness = new HookHarness();
  mounted.push(harness);
  return {
    render: (draft = 'base', saved = 'base') =>
      harness.render(() => useDraftBackup({ project, kind, ready: true, draft, saved, dirty: draft !== saved, onRestore: vi.fn(), onError: error })),
    unmount: () => harness.unmount()
  };
}
beforeEach(() => {
  vi.useFakeTimers();
  disk = '';
  vi.clearAllMocks();
  api.readDraft.mockImplementation(async () => disk);
  api.writeDraft.mockImplementation(async (_project, _kind, content: string) => {
    disk = content;
  });
  api.removeDraft.mockImplementation(async () => {
    disk = '';
  });
  vi.stubGlobal('window', { api: { projects: api } });
});
afterEach(async () => {
  for (const harness of mounted.splice(0)) harness.unmount();
  await settle();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});
describe('порядок страховки между remount', () => {
  it.each(['schemes', 'scenes'] as const)('чтение после remount ждёт прежнюю запись, новая правка остаётся последней: %s', async (kind) => {
    const first = page('/synthetic/alpha', kind);
    first.render();
    await settle();
    first.render('old');
    const old = deferred<void>();
    api.writeDraft.mockImplementationOnce(async (_p, _k, content: string) => {
      await old.promise;
      disk = content;
    });
    first.unmount();
    await settle();
    const second = page('/synthetic/alpha', kind);
    second.render();
    await settle();
    expect(api.readDraft).toHaveBeenCalledTimes(1);
    old.resolve();
    await settle();
    const restored = second.render();
    expect(restored.offer?.envelope.document).toBe('old');
    restored.restore();
    second.render('new');
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toBe('new');
    second.unmount();
    await settle();
    expect(parseDraft(disk)?.document).toBe('new');
  });
  it.each([true, false])('ввод до ответа Read сохраняется при уходе=%s и не заменяется предложением', async (leave) => {
    const first = page();
    first.render();
    await settle();
    first.render('old');
    const held = deferred<void>();
    api.writeDraft.mockImplementationOnce(async (_p, _k, content: string) => {
      await held.promise;
      disk = content;
    });
    first.unmount();
    await settle();
    const second = page();
    second.render();
    await settle();
    second.render('new-before-read');
    if (leave) second.unmount();
    held.resolve();
    await settle();
    if (!leave) {
      expect(second.render('new-before-read').offer).toBeNull();
      await vi.advanceTimersByTimeAsync(500);
    }
    expect(parseDraft(disk)?.document).toBe('new-before-read');
  });

  it('удаление при отказе от восстановления предшествует следующему чтению и записи', async () => {
    disk = draftEnvelope('offered', 'base');
    const first = page();
    first.render();
    await settle();
    const removal = deferred<void>();
    api.removeDraft.mockImplementationOnce(async () => {
      await removal.promise;
      disk = '';
    });
    first.render().discard();
    first.unmount();
    await settle();
    const second = page();
    second.render();
    await settle();
    expect(api.readDraft).toHaveBeenCalledTimes(1);
    removal.resolve();
    await settle();
    expect(second.render().offer).toBeNull();
    second.render('new');
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toBe('new');
  });
  it('ошибка старой записи не блокирует чтение и следующую страховку', async () => {
    const first = page();
    first.render();
    await settle();
    first.render('old');
    api.writeDraft.mockRejectedValueOnce(new Error('нет места'));
    first.unmount();
    await settle();
    const second = page();
    second.render();
    await settle();
    second.render('new');
    await vi.advanceTimersByTimeAsync(500);
    expect(parseDraft(disk)?.document).toBe('new');
    expect(error).toHaveBeenCalledTimes(1);
  });
  it('другой проект и другой вид не ждут зависшую операцию', async () => {
    const held = deferred<string>();
    api.readDraft.mockImplementationOnce(() => held.promise);
    page().render();
    await settle();
    page('/synthetic/beta').render();
    page('/synthetic/alpha', 'scenes').render();
    await settle();
    expect(api.readDraft).toHaveBeenCalledTimes(3);
    held.resolve('');
    await settle();
  });
});
