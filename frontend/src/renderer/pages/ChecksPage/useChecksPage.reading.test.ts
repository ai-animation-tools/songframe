/** Отказы и поздние ответы страницы проверок: только подставной API, без DOM, Wails и предметных запусков. */
import type * as React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { checksTexts } from '@shared/texts/checks';
import { commonTexts } from '@shared/texts/common';
import { buttonHint } from '../../components/buttonHint';
import { button } from '../../testing/productionButtons';
import { ChecksPage } from './ChecksPage';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { JobInfo, ReviewOptions, ShotProduction } from '@shared/types';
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
const buildReview = vi.fn<(project: string, options: ReviewOptions) => Promise<JobInfo>>();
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
      checks: { list: readers.checks, listReviews: readers.reviews, buildReview },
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
    const error = new Error(`Отказ ${source}`);
    readers[source].mockRejectedValueOnce(error);
    render();
    await settle();
    let page = render();
    expect(page.readErrors[source]).toBe(error.message);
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
    const error = new Error('Чтение временно недоступно');
    readers[source].mockRejectedValueOnce(error);
    await page.refresh();
    const failed = render();
    expect(failed[source]).toEqual(values()[source]);
    expect(failed.selected).toEqual(['M01']);
    expect(failed.strict).toBe(true);
    expect(failed.readErrors[source]).toBe(error.message);
    expect(failed.shotsRead).toBe(true);
    expect(fixture.notify).not.toHaveBeenCalled();
    await failed.refresh();
    expect(render().readErrors[source]).toBeUndefined();
    expect(render().selected).toEqual(['M01']);
  });

  it.each(sources)('после отказа %s блокируются только зависимые действия до обновления', async (source) => {
    // Оставляем выбранный план, чтобы отсутствие выбора не скрыло ошибку в блокировке пробы.
    readers.reviews.mockResolvedValue([]);
    render();
    await settle();
    render().toggleShot('M01');
    const error = new Error(`read-${source} <1> & "2"`);
    readers[source].mockRejectedValueOnce(error);
    await render().refresh();
    const html = renderToStaticMarkup(harness.render(ChecksPage));
    const message = renderToStaticMarkup(checksTexts.readingFailed({ source: checksTexts.readingSources[source], reason: error.message }));
    expect(html).toContain(message);
    const checks = button(html, checksTexts.runAll);
    const review = button(html, commonTexts.build);
    const checksBlocked = source !== 'reviews';
    const reviewBlocked = source === 'jobs' || source === 'shots';
    const hint = `title="${renderToStaticMarkup(buttonHint(undefined, checksTexts.readingUnavailable))}"`;
    expect(/<button[^>]*\bdisabled=/.test(checks)).toBe(checksBlocked);
    expect(/<button[^>]*\bdisabled=/.test(review)).toBe(reviewBlocked);
    if (checksBlocked) expect(checks).toContain(hint);
    if (reviewBlocked) expect(review).toContain(hint);
    await render().refresh();
    const restored = renderToStaticMarkup(harness.render(ChecksPage));
    expect(restored).not.toContain(message);
    for (const label of [checksTexts.runAll, commonTexts.build]) expect(button(restored, label)).not.toMatch(/<button[^>]*\bdisabled=/);
    expect(buildReview).not.toHaveBeenCalled();
  });

  it.each([false, true])('передаёт непрерывный диапазон в порядке сценария и режим planOnly=%s', async (planOnly) => {
    readers.shots.mockResolvedValue(['M01', 'M02', 'M02.5', 'M04', 'M05'].map((id) => ({ ...shot, id })));
    render();
    await settle();
    render().toggleShot('M04');
    render().toggleShot('M02', true);
    render().setPlanOnly(planOnly);
    expect(buildReview).not.toHaveBeenCalled();
    buildReview.mockResolvedValueOnce({ ...job(), kind: 'review' });
    await render().buildReview();
    expect(buildReview).toHaveBeenCalledTimes(1);
    expect(buildReview).toHaveBeenCalledWith(fixture.project, { shots: ['M02', 'M02.5', 'M04'], planOnly });
    expect(fixture.notify).not.toHaveBeenCalled();
  });

  it.each(sources)('поздний успех %s не стирает отказ более нового чтения', async (source) => {
    const old = deferred<unknown>();
    readers[source].mockReturnValueOnce(old.promise);
    render();
    await settle();
    const error = new Error('Ошибка нового чтения');
    readers[source].mockRejectedValueOnce(error);
    await render().refresh();
    old.resolve(values()[source]);
    await settle();
    expect(render().readErrors[source]).toBe(error.message);
    expect(render()[source]).toEqual([]);
  });

  it('успешный источник не скрывает оставшуюся ошибку другого чтения', async () => {
    const shots = new Error('Планы недоступны');
    readers.shots.mockRejectedValueOnce(shots);
    const reviews = new Error('Пробы недоступны');
    readers.reviews.mockRejectedValueOnce(reviews);
    render();
    await settle();
    expect(render().readErrors).toMatchObject({ shots: shots.message, reviews: reviews.message });
    const retry = new Error('Пробы ещё недоступны');
    readers.reviews.mockRejectedValueOnce(retry);
    await render().refresh();
    expect(render().readErrors.shots).toBeUndefined();
    expect(render().shotsRead).toBe(true);
    expect(render().readErrors.reviews).toBe(retry.message);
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
    const poll = new Error('Опрос недоступен');
    readers.jobs.mockRejectedValueOnce(poll);
    await vi.advanceTimersByTimeAsync(1500);
    expect(render().readErrors.jobs).toBe(poll.message);
    expect(readers.reviews).toHaveBeenCalledTimes(1);
    expect(fixture.notify).not.toHaveBeenCalled();
    expect(render().jobs[0].status).toBe('running');
    const reviews = new Error('Пробы недоступны');
    readers.reviews.mockRejectedValueOnce(reviews);
    await vi.advanceTimersByTimeAsync(1500);
    expect(render().readErrors.reviews).toBe(reviews.message);
    expect(render().reviews).toEqual(values().reviews);
    expect(render().readErrors.jobs).toBeUndefined();
    expect(render().running).toBe(false);
    expect(fixture.notify).toHaveBeenCalledTimes(1);
    expect(fixture.notify).toHaveBeenCalledWith(checksTexts.jobsDone([job().title]), 'success');
    await render().refresh();
    expect(render().readErrors.jobs).toBeUndefined();
    expect(render().readErrors.reviews).toBeUndefined();
  });
});
