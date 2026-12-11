/** Настоящий AppProvider получает управляемые ответы API без окна, процессов и папок проектов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentJob } from '@shared/agents';
import type { AiAccess } from '@shared/ai-access';
import type { AppState, ProjectStatus, JobInfo } from '@shared/types';
import { HookHarness, deferred, settle } from './testing/hookHarness';
import { resultOwners, useJobResultOwner } from './hooks/backgroundJobs';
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
    children: React.ReactElement<{ severity: string; children: React.ReactElement<{ text: string }> }>;
  }>[];
  const snackbar = children[1];
  return { open: snackbar.props.open, severity: snackbar.props.children.props.severity, text: snackbar.props.children.props.children.props.text };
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
    api.jobs.list.mockResolvedValue([toolJob(status)]);
    await tick();
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
    expect(notice()).toMatchObject({ open: true, severity: status === 'done' ? 'success' : 'error' });
    expect(notice().text).toContain('Карточки');
    api.jobs.list.mockResolvedValue([]);
    await tick();
    api.jobs.list.mockResolvedValue([toolJob(status)]);
    await tick();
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
    await tick();
    await tick();
    await tick();
    expect(notice().open).toBe(true);
  });
  it.each(['completed', 'failed', 'cancelled'] as const)('короткое задание агента %s тоже даёт итог и обновление', async (status) => {
    await tick();
    api.agents.list.mockResolvedValue([
      { id: 'short-agent', project: selected, task: 'ai-clip-scenario:scenes', status, startedAt: new Date().toISOString() } as AgentJob
    ]);
    const before = api.projects.status.mock.calls.length;
    await tick();
    expect(notice().open).toBe(true);
    expect(notice().text).toContain('«Сценарий»');
    expect(api.projects.status).toHaveBeenCalledTimes(before + 1);
  });
  it('отказ канала не создаёт перекрывающихся запросов другого канала', async () => {
    const pending = deferred<JobInfo[]>();
    api.jobs.list.mockReturnValue(pending.promise);
    api.agents.list.mockRejectedValue(new Error('Канал агента недоступен'));
    await tick(); await tick();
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
    api.jobs.list.mockResolvedValue([job]);
    await tick();
    expect(notice().open).toBe(owner !== 'same');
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
  it('агент чужого проекта получает общий итог даже на маршруте своего владельца', async () => {
    window.location.hash = '#/project/scenario';
    const stop = resultOwners.register(selected!, '/project/scenario', 'agent', ['foreign-agent']);
    api.agents.list.mockResolvedValue([
      { id: 'foreign-agent', project: '/synthetic/beta', task: 'ai-clip-scenario:scenes', status: 'completed', startedAt: new Date().toISOString() } as AgentJob
    ]);
    await tick();
    expect(notice().open).toBe(true);
    stop();
  });
});
