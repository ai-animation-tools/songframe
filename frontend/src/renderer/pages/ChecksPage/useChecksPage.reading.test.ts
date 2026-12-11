/** Отказы и поздние ответы страницы проверок: только подставной API, без DOM, Wails и предметных запусков. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo, ShotProduction } from '@shared/types';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { CHECKS_PAGE_LIST, checksPageReview } from '../../testing/checksPageStories';
import { useChecksPage } from './useChecksPage';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const fixture = vi.hoisted(() => ({
  project: '/synthetic/checks-reading',
  notify: vi.fn(),
  describeError: (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
}));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, notify: fixture.notify, describeError: fixture.describeError }) }));

const sources = ['checks', 'shots', 'jobs', 'reviews'] as const;
const readers = {
  checks: vi.fn<() => Promise<unknown>>(),
  shots: vi.fn<() => Promise<unknown>>(),
  jobs: vi.fn<() => Promise<unknown>>(),
  reviews: vi.fn<() => Promise<unknown>>()
};
const shot: ShotProduction = {
  id: 'M01',
  title: 'Пробный план',
  original: '',
  start: 0,
  end: 4,
  lipsync: false,
  state: 'planned',
  stageLabel: 'Запланирован',
  regenerateProblem: null,
  derivedFrom: null,
  attention: null,
  asset: null,
  packages: []
};
/** Завершённое задание не заводит таймер, пока тест явно не попросит наблюдать выполняющееся. */
function job(status: JobInfo['status'] = 'done'): JobInfo {
  return {
    id: 'reading-job',
    project: fixture.project,
    kind: 'check',
    title: 'Синтетическая проверка',
    status,
    startedAt: '',
    finishedAt: null,
    log: '',
    code: null,
    steps: []
  };
}
const values = () => ({ checks: CHECKS_PAGE_LIST, shots: [shot], jobs: [job()], reviews: [checksPageReview(['M01'])] });
let harness: HookHarness;
const render = () => harness.render(() => useChecksPage());

beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  fixture.project = '/synthetic/checks-reading';
  harness = new HookHarness();
  const data = values();
  for (const source of sources) readers[source].mockResolvedValue(data[source]);
  vi.stubGlobal('window', {
    api: {
      checks: { list: readers.checks, listReviews: readers.reviews },
      production: { view: async () => ({ shots: await readers.shots() }) },
      jobs: { list: readers.jobs }
    }
  });
});
afterEach(async () => {
  harness.unmount();
  await settle();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('ChecksPage: чтение и восстановление', () => {
  it('пустой успешно прочитанный сценарий отличается от неизвестного списка планов', async () => {
    readers.shots.mockResolvedValue([]);
    expect(render()).toMatchObject({ shotsRead: false, scenesReady: false });
    await settle();
    expect(render()).toMatchObject({ shotsRead: true, scenesReady: false });
    expect(render().readErrors.shots).toBeUndefined();
  });

  it.each(sources)('первичный отказ %s имеет причину и восстанавливается обновлением всех источников', async (source) => {
    readers[source].mockRejectedValueOnce(new Error(`Отказ ${source}`));
    render();
    await settle();
    let page = render();
    expect(page.readErrors[source]).toBe(`Отказ ${source}`);
    if (source === 'shots') expect(page.shotsRead).toBe(false);
    for (const other of sources.filter((item) => item !== source)) expect(page[other]).toEqual(values()[other]);
    await expect(page.refresh()).resolves.toBeUndefined();
    page = render();
    for (const item of sources) {
      expect(page[item]).toEqual(values()[item]);
      expect(page.readErrors[item]).toBeUndefined();
      expect(readers[item]).toHaveBeenCalledTimes(2);
    }
    expect(page.shotsRead).toBe(true);
    expect(fixture.notify).not.toHaveBeenCalled();
  });

  it.each(sources)('повторный отказ %s сохраняет прочитанное, выбор и параметры до успешного retry', async (source) => {
    render();
    await settle();
    const page = render();
    page.toggleShot('M01');
    page.setStrict(true);
    readers[source].mockRejectedValueOnce(new Error('Чтение временно недоступно'));
    await page.refresh();
    const failed = render();
    expect(failed[source]).toEqual(values()[source]);
    expect(failed.selected).toEqual(['M01']);
    expect(failed.strict).toBe(true);
    expect(failed.readErrors[source]).toBe('Чтение временно недоступно');
    await failed.refresh();
    expect(render().readErrors[source]).toBeUndefined();
    expect(render().selected).toEqual(['M01']);
  });

  it.each(sources)('поздний успех %s не стирает отказ более нового чтения', async (source) => {
    const old = deferred<unknown>();
    readers[source].mockReturnValueOnce(old.promise);
    render();
    await settle();
    readers[source].mockRejectedValueOnce(new Error('Ошибка нового чтения'));
    await render().refresh();
    old.resolve([]);
    await settle();
    expect(render().readErrors[source]).toBe('Ошибка нового чтения');
    expect(render()[source]).toEqual([]);
  });

  it('успешный источник не скрывает оставшуюся ошибку другого чтения', async () => {
    readers.shots.mockRejectedValueOnce(new Error('Планы недоступны'));
    readers.reviews.mockRejectedValueOnce(new Error('Пробы недоступны'));
    render();
    await settle();
    expect(render().readErrors).toMatchObject({ shots: 'Планы недоступны', reviews: 'Пробы недоступны' });
    readers.reviews.mockRejectedValueOnce(new Error('Пробы ещё недоступны'));
    await render().refresh();
    expect(render().readErrors.shots).toBeUndefined();
    expect(render().shotsRead).toBe(true);
    expect(render().readErrors.reviews).toBe('Пробы ещё недоступны');
  });

  for (const source of sources) {
    for (const outcome of ['success', 'reject'] as const) {
      it.each(['refresh', 'project-roundtrip'] as const)(`поздний ${outcome} ${source} отсечён после %s`, async (change) => {
        const old = deferred<unknown>();
        readers[source].mockReturnValueOnce(old.promise);
        render();
        await settle();
        if (change === 'refresh') await render().refresh();
        else {
          fixture.project = '/synthetic/other-checks-reading';
          expect(render().shots).toEqual([]);
          await settle();
          fixture.project = '/synthetic/checks-reading';
          render();
          await settle();
        }
        if (outcome === 'success') old.resolve([]);
        else old.reject(new Error('Поздний отказ'));
        await settle();
        const page = render();
        expect(page[source]).toEqual(values()[source]);
        expect(page.readErrors[source]).toBeUndefined();
        expect(fixture.notify).not.toHaveBeenCalled();
      });
    }
  }

  it('поздние success и reject после размонтирования не меняют состояние и не уведомляют', async () => {
    const oldChecks = deferred<unknown>();
    const oldShots = deferred<unknown>();
    readers.checks.mockReturnValueOnce(oldChecks.promise);
    readers.shots.mockReturnValueOnce(oldShots.promise);
    render();
    await settle();
    harness.unmount();
    oldChecks.resolve(CHECKS_PAGE_LIST);
    oldShots.reject(new Error('После закрытия'));
    await settle();
    // Повторный render стенда не исполняет эффекты заново и позволяет проверить отсутствие записи после cleanup.
    expect(render().checks).toEqual([]);
    expect(render().readErrors).not.toHaveProperty('shots');
    expect(fixture.notify).not.toHaveBeenCalled();
  });

  it('опрос заданий обрабатывает отказ jobs и reviews без потери последнего успешного состояния', async () => {
    readers.jobs.mockResolvedValueOnce([job('running')]);
    render();
    await settle();
    render();
    readers.jobs.mockRejectedValueOnce(new Error('Опрос недоступен'));
    await vi.advanceTimersByTimeAsync(1500);
    expect(render().readErrors.jobs).toBe('Опрос недоступен');
    expect(render().jobs[0].status).toBe('running');
    readers.reviews.mockRejectedValueOnce(new Error('Пробы недоступны'));
    await vi.advanceTimersByTimeAsync(1500);
    expect(render().readErrors.reviews).toBe('Пробы недоступны');
    expect(render().reviews).toEqual(values().reviews);
    await render().refresh();
    expect(render().readErrors.jobs).toBeUndefined();
    expect(render().readErrors.reviews).toBeUndefined();
  });
});
