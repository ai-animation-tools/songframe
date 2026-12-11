/** Управляемые ответы и таймеры проверяют привязку фрагмента без DOM и медиапроцессов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AnimaticFragment, JobInfo, ShotProduction } from '@shared/types';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { useFragmentPreview } from './FragmentPreviewDialog';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
const describeError = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason));
vi.mock('../../../state', () => ({ useApp: () => ({ describeError }) }));
const api = { animatic: { fragment: vi.fn() }, jobs: { get: vi.fn() } };
let harness: HookHarness;
let open: boolean;
let project: string;
let initialShot: string;
let shots: ShotProduction[];
const job = (status: JobInfo['status'] = 'done', id = 'fragment-1'): JobInfo => ({
  id,
  kind: 'tool',
  title: 'Фрагмент',
  status,
  project: '/synthetic/alpha',
  startedAt: '',
  finishedAt: null,
  log: '',
  code: null,
  steps: []
});
const fragment = (status: JobInfo['status'] = 'done', id = 'fragment-1'): AnimaticFragment => ({
  job: job(status, id),
  video: `plan/animatic/.cache/fragment/${id}/fragment.mp4`,
  from: 'M01',
  to: 'M01'
});
const render = () => harness.render(() => useFragmentPreview(open, project, shots, initialShot));

beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  harness = new HookHarness();
  open = true;
  project = '/synthetic/alpha';
  initialShot = 'M01';
  shots = [
    { id: 'M01', start: 0, end: 2, asset: { video: 'accepted.mp4', version: 'v1' } },
    { id: 'M02', start: 2, end: 4 },
    { id: 'M03', start: 4, end: 6 }
  ] as ShotProduction[];
  api.animatic.fragment.mockResolvedValue(fragment());
  vi.stubGlobal('window', { api });
  render();
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('результат фрагмента под музыку', () => {
  it('сохраняет диапазон и отдельный путь вместе с заданием', async () => {
    await render().build();
    expect(render().result).toEqual(fragment());
    expect(render().done).toBe(true);
    expect(api.animatic.fragment).toHaveBeenCalledWith(project, 'M01', 'M01');
  });

  it.each(['from', 'to'] as const)('смена границы %s скрывает прежний ролик', async (edge) => {
    await render().build();
    if (edge === 'from') render().chooseFrom('M02');
    else render().chooseTo('M03');
    expect(render().result).toBeNull();
    expect(render().done).toBe(false);
    expect(render()[edge]).toBe(edge === 'from' ? 'M02' : 'M03');
  });

  it.each(['start', 'end', 'version'] as const)('обновление %s при тех же ID скрывает старый результат', async (field) => {
    await render().build();
    shots = shots.map((shot) =>
      shot.id === 'M01' ? (field === 'version' ? { ...shot, asset: { ...shot.asset!, version: 'v2' } } : { ...shot, [field]: shot[field] + 0.1 }) : shot
    );
    expect(render().done).toBe(false);
    expect(render().result).toBeNull();
    expect(render().from).toBe('M01');
    expect(render().to).toBe('M01');
  });

  it('смена границ во время задания не показывает его поздний готовый ролик под новым временем', async () => {
    api.animatic.fragment.mockResolvedValue(fragment('running'));
    api.jobs.get.mockResolvedValue(job('done'));
    await render().build();
    render();
    shots = shots.map((shot) => ({ ...shot, start: shot.start + 1, end: shot.end + 1 }));
    render();
    await vi.advanceTimersByTimeAsync(1000);
    expect(render().done).toBe(false);
    expect(render().result).toBeNull();
  });

  it('повторное открытие на другом плане снимает прежний результат', async () => {
    await render().build();
    open = false;
    render();
    initialShot = 'M03';
    open = true;
    render();
    expect(render().from).toBe('M03');
    expect(render().to).toBe('M03');
    expect(render().result).toBeNull();
  });

  it('повторное открытие того же плана сохраняет соответствующий результат', async () => {
    await render().build();
    open = false;
    render();
    open = true;
    render();
    expect(render().result?.video).toBe(fragment().video);
    expect(render().done).toBe(true);
  });

  it('закрытие продолжает опрос, повторное открытие сохраняет диапазон выполняющегося задания', async () => {
    api.animatic.fragment.mockResolvedValue(fragment('running'));
    api.jobs.get.mockResolvedValueOnce(job('running')).mockResolvedValueOnce(job('done'));
    await render().build();
    render();
    open = false;
    render();
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.jobs.get).toHaveBeenCalledTimes(1);
    initialShot = 'M03';
    open = true;
    render();
    expect(render().from).toBe('M01');
    expect(render().to).toBe('M01');
    expect(render().running).toBe(true);
    await vi.advanceTimersByTimeAsync(1000);
    render();
    expect(render().done).toBe(true);
    expect(render().result?.video).toBe(fragment().video);
  });

  it('запуск и выполняющееся задание не позволяют изменить диапазон или повторить отправку', async () => {
    const pending = deferred<AnimaticFragment>();
    api.animatic.fragment.mockReturnValue(pending.promise);
    const first = render().build();
    await render().build();
    render().chooseTo('M03');
    expect(render().to).toBe('M01');
    expect(api.animatic.fragment).toHaveBeenCalledTimes(1);
    pending.resolve(fragment('running'));
    await first;
    render().chooseFrom('M02');
    expect(render().from).toBe('M01');
  });

  it.each(['resolve', 'reject'] as const)('ответ запуска %s после смены проекта не попадает в новый проект', async (outcome) => {
    const pending = deferred<AnimaticFragment>();
    api.animatic.fragment.mockReturnValue(pending.promise);
    const started = render().build();
    project = '/synthetic/beta';
    initialShot = 'M03';
    render();
    if (outcome === 'resolve') pending.resolve(fragment());
    else pending.reject(new Error('Ошибка прошлого проекта'));
    await started;
    expect(render().result).toBeNull();
    expect(render().error).toBeNull();
    expect(render().from).toBe('M03');
  });

  it.each(['resolve', 'reject'] as const)('старый опрос %s не подменяет результат нового проекта после возврата к прежнему', async (outcome) => {
    const pending = deferred<JobInfo | null>();
    api.animatic.fragment.mockResolvedValue(fragment('running'));
    api.jobs.get.mockReturnValue(pending.promise);
    await render().build();
    render();
    await vi.advanceTimersByTimeAsync(1000);
    project = '/synthetic/beta';
    render();
    project = '/synthetic/alpha';
    render();
    api.animatic.fragment.mockResolvedValue(fragment('done', 'fragment-2'));
    await render().build();
    if (outcome === 'resolve') pending.resolve(job('done'));
    else pending.reject(new Error('Ошибка прошлого опроса'));
    await settle();
    expect(render().result?.job.id).toBe('fragment-2');
    expect(render().result?.video).toContain('/fragment-2/');
    expect(render().error).toBeNull();
  });

  it.each(['resolve', 'reject'] as const)('размонтирование отзывает незавершённый запуск %s', async (outcome) => {
    const pending = deferred<AnimaticFragment>();
    api.animatic.fragment.mockReturnValue(pending.promise);
    const started = render().build();
    harness.unmount();
    if (outcome === 'resolve') pending.resolve(fragment());
    else pending.reject(new Error('Ответ после размонтирования'));
    await started;
    expect(render().result).toBeNull();
    expect(api.jobs.get).not.toHaveBeenCalled();
  });
});
