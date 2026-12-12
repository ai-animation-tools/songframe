/** Настоящий AppProvider получает управляемые ответы API без окна, процессов и папок проектов. */
import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiAccess } from '@shared/ai-access';
import type { AppState, ProjectStatus } from '@shared/types';
import { HookHarness, deferred, settle } from './testing/hookHarness';
import { AppProvider, type AppContextValue } from './state';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('./testing/hookHarness')).hookMocks }));
vi.mock('./network', () => ({ useOnline: () => true }));

const api = {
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
  vi.stubGlobal('window', { api, addEventListener: vi.fn(), removeEventListener: vi.fn() });
  render();
  await settle();
  expect(render().aiAccess).toEqual(available);
});
afterEach(() => {
  harness.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('доступность AI после открытия и закрытия проекта', () => {
  it.each(['open', 'close'] as const)('отказ %s восстанавливает текущий проект и отдаёт исходную ошибку', async (operation) => {
    const failure = new Error('Папка недоступна');
    api.projects[operation].mockRejectedValueOnce(failure);
    const context = render();
    const result = operation === 'open' ? context.openProject('/synthetic/invalid') : context.closeProject();
    expect(render().aiAccess).toBeNull();
    await expect(result).rejects.toBe(failure);
    expect(render().state?.current).toBe('/synthetic/alpha');
    expect(render().aiAccess).toEqual(available);
    expect(api.ai.access).toHaveBeenLastCalledWith('/synthetic/alpha');
  });
  it.each(['open', 'close'] as const)('успешный %s проверяет фактически выбранный проект', async (operation) => {
    const context = render();
    await (operation === 'open' ? context.openProject('/synthetic/beta') : context.closeProject());
    const target = operation === 'open' ? '/synthetic/beta' : null;
    expect(render().state?.current).toBe(target);
    expect(api.ai.access).toHaveBeenLastCalledWith(target);
    expect(render().aiAccess).toEqual(available);
  });
  it.each(['state', 'access'] as const)('отказ восстановления %s не подменяет ошибку открытия и оставляет AI заблокированным', async (stage) => {
    const failure = new Error('Нет маркера проекта');
    api.projects.open.mockRejectedValueOnce(failure);
    if (stage === 'state') api.app.state.mockRejectedValueOnce(new Error('Нет снимка'));
    else api.ai.access.mockRejectedValueOnce(new Error('Нет диагностики'));
    await expect(render().openProject('/synthetic/invalid')).rejects.toBe(failure);
    expect(render().state?.current).toBe('/synthetic/alpha');
    expect(render().aiAccess).toBeNull();
  });
  it('после отказа читает фактический выбор Go, включая закрытый проект', async () => {
    const failure = new Error('Ответ закрытия потерян');
    api.projects.close.mockImplementationOnce(async () => {
      selected = null;
      throw failure;
    });
    await expect(render().closeProject()).rejects.toBe(failure);
    expect(render().state?.current).toBeNull();
    expect(render().status).toBeNull();
    expect(api.ai.access).toHaveBeenLastCalledWith(null);
  });
  it('поздний отказ открытия не запускает проверку поверх более нового выбора', async () => {
    const old = deferred<ProjectStatus>();
    api.projects.open.mockReturnValueOnce(old.promise);
    const failed = render()
      .openProject('/synthetic/invalid')
      .catch((error: unknown) => error);
    await render().openProject('/synthetic/beta');
    const calls = api.app.state.mock.calls.length;
    const failure = new Error('Старое открытие не удалось');
    old.reject(failure);
    expect(await failed).toBe(failure);
    expect(api.app.state).toHaveBeenCalledTimes(calls);
    expect(render().state?.current).toBe('/synthetic/beta');
    expect(render().aiAccess).toEqual(available);
  });
  it('поздняя проверка восстановления не разрешает AI после нового открытия', async () => {
    const oldAccess = deferred<AiAccess>();
    api.projects.open.mockRejectedValueOnce(new Error('Нет маркера'));
    api.ai.access.mockReturnValueOnce(oldAccess.promise);
    const failed = render()
      .openProject('/synthetic/invalid')
      .catch((error: unknown) => error);
    await settle();
    expect(render().aiAccess).toBeNull();
    const newAccess = deferred<AiAccess>();
    api.ai.access.mockReturnValueOnce(newAccess.promise);
    const opened = render().openProject('/synthetic/beta');
    await settle();
    oldAccess.resolve(available);
    await failed;
    expect(render().state?.current).toBe('/synthetic/beta');
    expect(render().aiAccess).toBeNull();
    newAccess.resolve(available);
    await opened;
    expect(render().aiAccess).toEqual(available);
  });
});

describe('порядок ответов статуса проекта', () => {
  const path = '/synthetic/alpha';

  it.each(['refresh', 'refreshStatus'] as const)('поздний фоновый ответ не откатывает новый статус из %s', async (method) => {
    const old = deferred<ProjectStatus>();
    api.projects.status.mockReturnValueOnce(old.promise);
    const pending = render().refreshStatus();
    api.projects.status.mockResolvedValueOnce({ ...projectStatus(path), name: 'Новое название' });
    await render()[method]();
    old.resolve({ ...projectStatus(path), name: 'Прежнее название' });
    await pending;
    expect(render().status?.name).toBe('Новое название');
  });

  it('полный снимок сохраняет более свежий фоновый статус того же проекта', async () => {
    const old = deferred<ProjectStatus>();
    api.projects.status.mockReturnValueOnce(old.promise);
    const pending = render().refresh();
    await settle();
    api.projects.status.mockResolvedValueOnce({ ...projectStatus(path), name: 'Новое название' });
    await render().refreshStatus();
    old.resolve({ ...projectStatus(path), name: 'Прежнее название' });
    await pending;
    expect(render().aiAccess).toEqual(available);
    expect(render().status?.name).toBe('Новое название');
  });

  it('опрос прежнего проекта не отменяет снимок нового проекта', async () => {
    const newerProject = deferred<ProjectStatus>();
    api.projects.status.mockReturnValueOnce(newerProject.promise);
    const pending = render().openProject('/synthetic/beta');
    await settle();
    await render().refreshStatus();
    newerProject.resolve(projectStatus('/synthetic/beta'));
    await pending;
    expect(render().status?.path).toBe('/synthetic/beta');
    expect(render().state?.current).toBe('/synthetic/beta');
  });

  it('возврат к прежнему пути отбрасывает ответ из старого открытия', async () => {
    const old = deferred<ProjectStatus>();
    api.projects.status.mockReturnValueOnce(old.promise);
    const pending = render().refreshStatus();
    await render().openProject('/synthetic/beta');
    api.projects.status.mockResolvedValueOnce({ ...projectStatus(path), name: 'Текущий снимок' });
    await render().openProject(path);
    old.resolve(projectStatus(path));
    await pending;
    expect(render().status?.name).toBe('Текущий снимок');
  });
});
