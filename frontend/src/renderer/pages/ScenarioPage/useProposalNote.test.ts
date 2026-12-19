import { afterEach, expect, it, vi } from 'vitest';
import { deferred, HookHarness, settle } from '../../testing/hookHarness';
import { useProposalNote } from './useProposalNote';

const notify = vi.hoisted(() => vi.fn());
vi.mock('../../state', () => ({ useApp: () => ({ notify }) }));
vi.mock('react', async () => (await import('../../testing/hookHarness')).hookMocks);

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

/** Событие окна приходит независимо от React, в том числе до следующего рендера. */
function editor() {
  vi.useFakeTimers();
  const hooks = new HookHarness();
  const write = vi.fn().mockResolvedValue({});
  const select = vi.fn().mockResolvedValue(true);
  const stop = vi.fn();
  let close!: () => Promise<boolean>;
  vi.stubGlobal('window', {
    api: {
      shell: {
        onBeforeClose: (handler: typeof close) => {
          close = handler;
          return stop;
        }
      },
      scenarioWorkflow: { saveRevisionDraft: write }
    }
  });
  const render = () => hooks.render(() => useProposalNote('/clip', 'second', 'А', false, select));
  return { ...render(), render, write, select, stop, close, unmount: () => hooks.unmount() };
}

it('сразу пишет текст выбранной редакции, при отказе разрешает исправление и повтор выхода', async () => {
  const page = editor();
  page.setNote('АБ');
  page.write.mockRejectedValueOnce(new Error('Нет доступа'));
  expect(await page.close()).toBe(false);
  expect(notify).toHaveBeenCalledWith('Error: Нет доступа', 'warning');
  expect(page.render().note).toBe('АБ');
  expect(page.render().saving).toBe(false);
  page.setNote('АБВ');
  expect(await page.close()).toBe(true);
  expect(page.write).toHaveBeenLastCalledWith('/clip', 'second', 'second', 'АБВ');
  page.unmount();
  await vi.advanceTimersByTimeAsync(600);
  expect(page.write).toHaveBeenCalledTimes(2);
});

it('при уходе со страницы дожидается последней записи, включая возврат к исходному тексту', async () => {
  const page = editor();
  const slow = deferred<void>();
  page.write.mockReturnValueOnce(slow.promise);
  page.setNote('АБ');
  await vi.advanceTimersByTimeAsync(500);
  page.setNote('А');
  page.unmount();
  expect(page.write).toHaveBeenCalledTimes(1);
  expect(page.stop).not.toHaveBeenCalled();
  slow.resolve();
  await settle();
  expect(page.write).toHaveBeenLastCalledWith('/clip', 'second', 'second', 'А');
  expect(page.stop).toHaveBeenCalledOnce();
});

it('медленная запись не возвращает прежний выбор после смены редакции', async () => {
  const page = editor();
  const slow = deferred<void>();
  page.write.mockReturnValueOnce(slow.promise);
  page.setNote('АБ');
  await vi.advanceTimersByTimeAsync(500);
  page.setNote('АБВ');
  const leaving = page.render().saveNote('first');
  expect(page.render().saving).toBe(true);
  expect(page.select).not.toHaveBeenCalled();
  const close = page.close();
  slow.resolve();
  expect(await leaving).toBe(true);
  expect(await close).toBe(true);
  expect(page.select).toHaveBeenCalledWith('second', 'first', 'АБВ');
  page.unmount();
  await vi.advanceTimersByTimeAsync(600);
  expect(page.write).toHaveBeenCalledOnce();
});
