/** Настоящий AppProvider получает управляемые ответы API без окна, процессов и папок проектов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiAccess } from '@shared/ai-access';
import type { AppState, ProjectStatus, JobInfo } from '@shared/types';
import { HookHarness, deferred, settle } from './testing/hookHarness';
import { agentFinishedNotice, finishedNotice, resultOwners, useJobResultOwner } from './hooks/backgroundJobs';
import { AppProvider, type AppContextValue } from './state';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('./testing/hookHarness')).hookMocks }));
vi.mock('./network', () => ({ useOnline: () => true }));

const api = {
  jobs: { list: vi.fn() },
  app: { state: vi.fn() },
  agents: { getSettings: vi.fn(), list: vi.fn() },
  projects: { status: vi.fn(), open: vi.fn(), close: vi.fn() },
  ai: { access: vi.fn() },
  diagnostics: { crashNotice: vi.fn() }
};
const available: AiAccess = {
  agent: { provider: 'codex', selected: true, available: true, message: '' },
  image: { provider: 'test', selected: true, available: true, message: '' },
  video: { provider: 'test', selected: true, available: true, message: '' }
};
let harness: HookHarness;
let selected: string | null;

/** Контекст читается из результата настоящего provider; дочерние MUI-компоненты не исполняются. */
function render(): AppContextValue {
  return (harness.render(() => AppProvider({ children: null })) as React.ReactElement<{ value: AppContextValue }>).props.value;
}
function snapshot(): AppState {
  return { current: selected, packaged: false, problems: [], localDir: '/synthetic/profile', history: [], platform: 'linux' };
}
function projectStatus(path: string): ProjectStatus {
  return {
    path,
    name: path,
    state: 'empty',
    fps: 24,
    animaticVideo: null,
    problems: [],
    checks: {
      marker: true,
      sources: false,
      timing: false,
      cast: false,
      treatment: false,
      scenes: false,
      shotsTotal: 0,
      shotsDone: 0
    }
  };
}
beforeEach(async () => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  harness = new HookHarness();
  selected = '/synthetic/alpha';
  api.app.state.mockImplementation(async () => snapshot());
  api.jobs.list.mockResolvedValue([]);
  api.agents.list.mockResolvedValue([]);
  api.agents.getSettings.mockResolvedValue({ provider: 'codex' });
  api.projects.status.mockImplementation(async (path: string) => projectStatus(path));
  api.ai.access.mockResolvedValue(available);
  api.diagnostics.crashNotice.mockResolvedValue(null);
  api.projects.open.mockImplementation(async (path: string) => {
    selected = path;
    return projectStatus(path);
  });
  api.projects.close.mockImplementation(async () => {
    selected = null;
  });
  vi.stubGlobal('window', { api, location: { hash: '#/project/sources' }, addEventListener: vi.fn(), removeEventListener: vi.fn() });
  render();
  await settle();
  expect(render().aiAccess).toEqual(available);
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** Читаем наблюдаемый Snackbar настоящего provider, не вызывая MUI/DOM. */
function notice() {
  const root = harness.render(() => AppProvider({ children: null }));
  const children = (root as React.ReactElement<{ children: React.ReactNode }>).props.children as React.ReactElement<{
    open: boolean;
    children: React.ReactElement<{ severity: string; onClose: () => void; children: React.ReactElement<{ text: string }> }>;
  }>[];
  const snackbar = children[1].props;
  const alert = snackbar.children.props;
  return { open: snackbar.open, severity: alert.severity, text: alert.children.props.text, close: alert.onClose };
}
const toolJob = (status: JobInfo['status'], startedAt = new Date(Date.now() + 1).toISOString()): JobInfo => ({
  id: 'short-tool',
  project: selected,
  kind: 'tool',
  title: 'Карточки',
  status,
  startedAt,
  finishedAt: new Date().toISOString(),
  log: '',
  code: null,
  steps: [{ tool: 'update_scene_views', label: 'Карточки', status: 'done', code: null }]
});
async function tick() {
  await vi.advanceTimersByTimeAsync(3000);
  await settle();
}

describe('короткие фоновые задания общего наблюдателя', () => {
  it.each(['done', 'failed', 'interrupted'] as const)('первый terminal %s между опросами обновляет статус и сообщает итог один раз', async (status) => {
    await tick();
    const before = api.projects.status.mock.calls.length;
    const job = { ...toolJob(status), error: status === 'done' ? undefined : 'M08: сбой обновления' };
    api.jobs.list.mockResolvedValue([job]);
    await tick();
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
    expect(notice()).toMatchObject({ open: true, severity: status === 'done' ? 'success' : 'error', text: finishedNotice(job).message });
    // Закрываем показанное сообщение. Повтор того же ID после пропуска в списке не должен открыть его снова.
    notice().close();
    expect(notice().open).toBe(false);
    api.jobs.list.mockResolvedValue([]);
    await tick();
    api.jobs.list.mockResolvedValue([job]);
    await tick();
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
  });
  it('замечает короткое задание ещё до первого успешного poll', async () => {
    api.jobs.list.mockResolvedValue([toolJob('done')]);
    const before = api.projects.status.mock.calls.length;
    await tick();
    expect(notice().open).toBe(true);
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
  });
  it('не сообщает старый terminal и историю прошлого сеанса при первом чтении', async () => {
    api.jobs.list.mockResolvedValue([toolJob('done', '2020-01-01T00:00:00Z'), { ...toolJob('failed'), id: 'history', previousSession: true }]);
    const before = api.projects.status.mock.calls.length;
    await tick();
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(before);
  });
  it('дочитывает старое running после краткого отказа списка', async () => {
    const job = toolJob('running', '2020-01-01T00:00:00Z');
    api.jobs.list
      .mockResolvedValueOnce([job])
      .mockRejectedValueOnce(new Error('Временный отказ'))
      .mockResolvedValue([{ ...job, status: 'done' }]);
    const before = api.projects.status.mock.calls.length;
    await tick();
    await tick();
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(before);
    await tick();
    expect(notice()).toMatchObject({ open: true, severity: 'success', text: finishedNotice({ ...job, status: 'done' }).message });
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
  });
  it.each(['completed', 'failed', 'cancelled'] as const)('короткое задание агента %s тоже даёт итог и обновление', async (status) => {
    await tick();
    const job = { id: 'short-agent', project: selected, task: 'ai-clip-scenario:scenes', status, startedAt: new Date().toISOString() };
    api.agents.list.mockResolvedValue([job]);
    const before = api.projects.status.mock.calls.length;
    await tick();
    const expected = agentFinishedNotice(job);
    expect(notice()).toMatchObject({ open: true, text: expected.message, severity: expected.severity });
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
    notice().close();
    await tick();
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
  });
  it('отказ канала не создаёт перекрывающихся запросов другого канала', async () => {
    const pending = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValue(pending.promise);
    api.agents.list.mockRejectedValue(new Error('Канал агента недоступен'));
    await tick();
    await tick();
    expect(api.jobs.list).toHaveBeenCalledTimes(1);
    pending.resolve([toolJob('done')]);
    await settle();
    expect(notice().open).toBe(true);
    await tick();
    expect(api.jobs.list).toHaveBeenCalledTimes(2);
  });
  it('поздний list после unmount не сообщает итог и не обновляет статус', async () => {
    const pending = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValue(pending.promise);
    await tick();
    const before = api.projects.status.mock.calls.length;
    harness.unmount();
    pending.resolve([toolJob('done')]);
    await settle();
    expect(api.projects.status).toHaveBeenCalledTimes(before);
    expect(notice().open).toBe(false);
  });
});

describe('общий итог при наличии предметного наблюдателя', () => {
  it.each(['none', 'foreign', 'same', 'removed'] as const)('состояние владельца %s сверяется с проектом и конкретным заданием', async (owner) => {
    window.location.hash = '#/project';
    await tick();
    const job = toolJob('done');
    const page = new HookHarness();
    if (owner !== 'none') page.render(() => useJobResultOwner(owner === 'foreign' ? '/synthetic/beta' : selected!, '/project', [job.id]));
    if (owner === 'removed') page.unmount();
    const before = api.projects.status.mock.calls.length;
    api.jobs.list.mockResolvedValue([job]);
    await tick();
    expect(notice().open).toBe(owner !== 'same');
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
    page.unmount();
  });
  it.each(['done', 'failed'] as const)('эффект %s до первого предметного view получает общий итог', async (status) => {
    window.location.hash = '#/project/effects';
    const finished = { ...toolJob(status), steps: [{ tool: 'shot_effects', label: 'Эффект', status: status === 'done' ? 'done' : 'failed', code: null }] };
    api.jobs.list.mockResolvedValue([finished]);
    await tick();
    expect(notice()).toMatchObject({ open: true, severity: status === 'done' ? 'success' : 'error' });
  });
  it('смена проекта живой страницы отзывает регистрацию предыдущего проекта', () => {
    const page = new HookHarness();
    page.render(() => useJobResultOwner('A', '/project', ['job']));
    page.render(() => useJobResultOwner('B', '/project', ['job']));
    expect(resultOwners.has('A', '/project', 'tool', 'job')).toBe(false);
    expect(resultOwners.has('B', '/project', 'tool', 'job')).toBe(true);
    page.unmount();
    expect(resultOwners.has('B', '/project', 'tool', 'job')).toBe(false);
  });
  it.each(['same', 'foreign', 'removed'] as const)('уведомление агента учитывает регистрацию страницы сценария (%s)', async (owner) => {
    window.location.hash = '#/project/scenario';
    const project = owner === 'foreign' ? '/synthetic/beta' : selected;
    const job = { id: 'scenario-agent', project, task: 'ai-clip-scenario:scenes', status: 'completed', startedAt: new Date().toISOString() };
    const stop = resultOwners.register(selected!, '/project/scenario', 'agent', [job.id]);
    try {
      if (owner === 'removed') stop();
      const before = api.projects.status.mock.calls.length;
      api.agents.list.mockResolvedValue([job]);
      await tick();
      expect(notice().open).toBe(owner !== 'same');
      expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
    } finally {
      stop();
    }
  });
});

describe('уведомления о завершении на странице производства и после ухода', () => {
  const project = '/synthetic/alpha';
  const productionRoute = '/project/production';
  const derived: JobInfo = {
    id: 'accept-1',
    project: '/synthetic/canonical-alpha',
    kind: 'tool',
    title: 'Приёмка M02',
    status: 'running',
    startedAt: '2020-01-01T00:00:00Z',
    finishedAt: null,
    log: '',
    code: null,
    steps: [{ tool: 'derive_shot', label: 'Приёмка', status: 'running', code: null }]
  };
  const old = { ...derived, id: 'old-completed', status: 'done' as const };

  async function poll(...jobs: JobInfo[]) {
    const before = api.jobs.list.mock.calls.length;
    api.jobs.list.mockResolvedValue(jobs);
    await tick();
    expect(api.jobs.list).toHaveBeenCalledTimes(before + 1);
  }

  it.each(['done', 'failed', 'interrupted'] as const)('после возврата в производство сообщает итог %s один раз и обновляет шапку', async (status) => {
    window.location.hash = `#${productionRoute}`;
    api.projects.status.mockClear();
    await poll(derived, old);
    expect(notice().open).toBe(false);
    window.location.hash = '#/project/scenario';
    await poll(derived, old);
    expect(notice().open).toBe(false);

    window.location.hash = `#${productionRoute}`;
    const updated = projectStatus(project);
    updated.checks.shotsDone = status === 'done' ? 1 : 0;
    updated.checks.shotsTotal = 2;
    api.projects.status.mockResolvedValue(updated);
    const finished = { ...derived, status, error: status === 'done' ? undefined : 'Комплект не записан.' };
    await poll(finished, old);
    expect(notice()).toMatchObject({
      open: true,
      severity: status === 'done' ? 'success' : 'error',
      text: status === 'done' ? 'Приёмка M02: выполнено.' : 'Приёмка M02: не выполнено. Комплект не записан. Подробности — в журнале заданий.'
    });
    // Задание хранит канонический путь, а шапка перечитывает текущий открытый путь.
    expect(api.projects.status).toHaveBeenCalledExactlyOnceWith(project);
    expect(render().status).toEqual(updated);
    notice().close();

    window.location.hash = '#/project/scenario';
    await poll(finished, old);
    expect(notice().open).toBe(false);
    window.location.hash = `#${productionRoute}`;
    await poll(finished, old);
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(1);
  });

  it('показывает короткую приёмку между опросами и пропускает старую историю', async () => {
    window.location.hash = `#${productionRoute}`;
    api.projects.status.mockClear();
    const fast = { ...derived, status: 'done' as const, startedAt: new Date().toISOString() };
    // Если перепутать новую приёмку с историей, последним показанным станет другое сообщение.
    await poll(fast, { ...old, title: 'Старая приёмка M01' });
    expect(notice()).toMatchObject({ open: true, severity: 'success', text: 'Приёмка M02: выполнено.' });
    expect(api.projects.status).toHaveBeenCalledExactlyOnceWith(project);
    notice().close();
    await poll(fast, old);
    expect(notice().open).toBe(false);
    expect(api.projects.status).toHaveBeenCalledTimes(1);
  });

  it('уступает итог зарегистрированному владельцу и сообщает результат после ухода со страницы', async () => {
    window.location.hash = `#${productionRoute}`;
    api.projects.status.mockClear();
    const own = { ...derived, project, kind: 'submit' as const, steps: [], title: 'Отправка M01' };
    const other = { ...own, id: 'submit-2', title: 'Отправка M02' };
    const page = new HookHarness();
    try {
      page.render(() => useJobResultOwner(project, productionRoute, [own.id, other.id]));
      await poll(own, other);
      const done = { ...own, status: 'done' as const };
      await poll(done, other);
      expect(notice().open).toBe(false);
      expect(api.projects.status).toHaveBeenCalledExactlyOnceWith(project);

      window.location.hash = '#/project/scenario';
      page.unmount();
      const failed = { ...other, status: 'failed' as const, error: 'Нет связи.' };
      await poll(done, failed);
      expect(notice()).toMatchObject({
        open: true,
        severity: 'error',
        text: 'Отправка M02: не выполнено. Нет связи. Подробности — в журнале заданий.'
      });
      notice().close();
      window.location.hash = `#${productionRoute}`;
      await poll(done, failed);
      expect(notice().open).toBe(false);
      expect(api.projects.status.mock.calls).toEqual([[project], [project]]);
    } finally {
      page.unmount();
    }
  });
});
