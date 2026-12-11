/** Страница самостоятельной пробы проверяется без окна, клипа и медиапроцессов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AnimaticView } from '@shared/types';
import { HookHarness, settle } from '../../testing/hookHarness';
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
  harness = new HookHarness();
  api.animatic.view.mockResolvedValue(view());
  api.animatic.build.mockResolvedValue({ id: 'preview-job', status: 'running' });
  api.jobs.list.mockResolvedValue([]);
  vi.stubGlobal('window', { api });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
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
