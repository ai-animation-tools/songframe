/** Настоящая запись журнала с управляемым Get и без Wails, браузера и файлов. */
import type { ReactElement } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { jobsTexts } from '@shared/texts/jobs';
import { deferred, HookHarness, settle } from '../../../testing/hookHarness';
import { ToolJobEntry } from './ToolJobEntry';

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../../testing/hookHarness')).hookMocks }));

const previous: JobInfo = {
  id: 'tool-from-disk',
  kind: 'tool',
  title: 'Пробный отчёт',
  status: 'done',
  startedAt: '2026-01-01T10:00:00Z',
  finishedAt: '2026-01-01T10:01:00Z',
  previousSession: true,
  log: '',
  code: 0,
  steps: []
};

/** Из результата настоящей записи берём переданные карточке данные и действие из Alert. */
function mount(get = vi.fn<(id: string) => Promise<JobInfo | null>>()) {
  const harness = new HookHarness();
  vi.stubGlobal('window', { api: { jobs: { get } } });
  const render = (job = previous) => {
    type CardProps = {
      job: JobInfo;
      logPlaceholder?: ReactElement<{
        children: string;
        severity?: string;
        action?: ReactElement<{ children: string; disabled?: boolean; onClick: () => void }>;
      }>;
    };
    const root = harness.render(() => ToolJobEntry({ job, onCopy: vi.fn() })) as ReactElement<{ children: [ReactElement<CardProps>, ReactElement] }>;
    return root.props.children[0].props;
  };
  return { get, render, unmount: () => harness.unmount() };
}

afterEach(() => vi.unstubAllGlobals());

describe('Чтение журнала прошлого задания', () => {
  it('показывает ожидание и отказ, повтор Get возвращает текст без нового задания', async () => {
    const first = deferred<JobInfo | null>();
    const second = deferred<JobInfo | null>();
    const { get, render, unmount } = mount(vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise));
    expect(render().logPlaceholder?.props.children).toBe(jobsTexts.readingToolLog);
    const error = new Error('Связь временно недоступна\nM12');
    first.reject(error);
    await settle();
    const rejected = render({ ...previous });
    const alert = rejected.logPlaceholder!.props;
    expect(alert.severity).toBe('error');
    expect(alert.children).toBe(jobsTexts.toolLogReadFailed({ reason: error.message }));
    expect(alert.children).toContain(error.message);
    expect(rejected.job).toEqual(previous);
    expect(get).toHaveBeenCalledExactlyOnceWith(previous.id);
    const retry = alert.action!.props;
    expect(retry.children).toBe(commonTexts.retry);
    expect(retry.disabled).not.toBe(true);
    retry.onClick();
    render();
    expect(render().logPlaceholder?.props.children).toBe(jobsTexts.readingToolLog);
    const loaded = { ...previous, log: 'Текст отчёта' };
    second.resolve(loaded);
    await settle();
    expect(render()).toMatchObject({ job: loaded, logPlaceholder: undefined });
    expect(get.mock.calls).toEqual([[previous.id], [previous.id]]);
    unmount();
  });

  it.each([null, previous])('отличает отсутствие записи от успешно прочитанного пустого журнала (%j)', async (result) => {
    const { get, render, unmount } = mount();
    get.mockResolvedValue(result);
    render();
    await settle();
    const card = render();
    expect(card.job).toEqual(previous);
    if (result) expect(card.logPlaceholder).toBeUndefined();
    else {
      expect(card.logPlaceholder?.props.children).toBe(jobsTexts.toolLogReadFailed({ reason: jobsTexts.toolLogUnavailable }));
      expect(card.logPlaceholder?.props.action?.props.children).toBe(commonTexts.retry);
    }
    expect(get).toHaveBeenCalledExactlyOnceWith(previous.id);
    unmount();
  });

  it('поздний ответ по прежней карточке не заменяет новое чтение', async () => {
    const first = deferred<JobInfo | null>();
    const second = deferred<JobInfo | null>();
    const { get, render, unmount } = mount(vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise));
    render();
    const next = { ...previous, id: 'different-id' };
    render(next);
    second.resolve({ ...next, log: 'Новый журнал' });
    await settle();
    first.resolve({ ...previous, log: 'Прежний журнал' });
    await settle();
    expect(render(next).job).toMatchObject({ id: next.id, log: 'Новый журнал' });
    expect(get.mock.calls).toEqual([[previous.id], [next.id]]);
    unmount();
  });
});
