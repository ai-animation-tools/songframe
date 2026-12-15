/** Настоящий владелец проверок не присваивает terminal, которого он не наблюдал и не показал. */
import type * as React from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { JobInfo } from '@shared/types';
import { HookHarness, settle } from '../../testing/hookHarness';
import { ownerShowsResult } from '../../hooks/backgroundJobs';
import { useChecksPage } from './useChecksPage';
vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const fixture = vi.hoisted(() => ({ project: '/synthetic/checks', notify: vi.fn() }));
vi.mock('../../state', () => ({ useApp: () => ({ state: { current: fixture.project }, notify: fixture.notify, describeError: String }) }));
const list = vi.fn();
let harness: HookHarness;
const render = () => harness.render(() => useChecksPage());
const job = (status: JobInfo['status']): JobInfo => ({
  id: 'check-result',
  project: fixture.project,
  kind: 'tool',
  title: 'Карточки',
  status,
  startedAt: new Date().toISOString(),
  finishedAt: null,
  log: '',
  code: null,
  steps: [{ tool: 'update_scene_views', label: 'Карточки', status: 'done', code: null }]
});
beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  harness = new HookHarness();
  fixture.project = '/synthetic/checks';
  vi.stubGlobal('window', {
    api: { jobs: { list }, checks: { list: async () => [], listReviews: async () => [] }, production: { view: async () => ({ shots: [] }) } }
  });
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});
it('первый terminal без показанной строки остаётся за общим наблюдателем', async () => {
  const terminal = job('done');
  list.mockResolvedValue([terminal]);
  render();
  await settle();
  render();
  expect(ownerShowsResult(terminal, '/project/checks', fixture.project)).toBe(false);
  expect(fixture.notify).not.toHaveBeenCalled();
});
it('running действительно наблюдается, а cleanup освобождает его общий итог', async () => {
  const running = job('running');
  list.mockResolvedValue([running]);
  render();
  await settle();
  render();
  expect(ownerShowsResult(running, '/project/checks', fixture.project)).toBe(true);
  list.mockResolvedValue([{ ...running, status: 'done' }]);
  await vi.advanceTimersByTimeAsync(1500);
  render();
  expect(fixture.notify).toHaveBeenCalled();
  expect(ownerShowsResult(running, '/project/checks', fixture.project)).toBe(true);
  harness.unmount();
  expect(ownerShowsResult(running, '/project/checks', fixture.project)).toBe(false);
});
it('та же открытая страница другого проекта не владеет прежним ID', async () => {
  const running = job('running');
  list.mockResolvedValue([running]);
  render();
  await settle();
  render();
  fixture.project = '/synthetic/other';
  render();
  await settle();
  render();
  expect(ownerShowsResult(running, '/project/checks', fixture.project)).toBe(false);
});
