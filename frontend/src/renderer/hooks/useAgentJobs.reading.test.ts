/** Поток событий и чтение списка исполняются на настоящих hook и странице с подставными API. */
import { isValidElement, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AgentEvent, AgentJob } from '@shared/agents';
import { jobsTexts } from '@shared/texts/jobs';
import { JobsPage } from '../pages/JobsPage/JobsPage';
import { deferred, HookHarness, settle } from '../testing/hookHarness';
import { useAgentJobs } from './useAgentJobs';

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../testing/hookHarness')).hookMocks }));
const app = vi.hoisted(() => ({
  state: { current: '/synthetic/a' as string | null, history: [] },
  describeError: (reason: Error) => reason.message,
  notify: vi.fn()
}));
vi.mock('../state', () => ({ useApp: () => app, describeError: app.describeError }));
vi.mock('react-router-dom', async (original) => ({
  ...(await original<typeof import('react-router-dom')>()),
  useSearchParams: () => [new URLSearchParams(), vi.fn()]
}));
const showPageLoader = vi.hoisted(() => vi.fn());
vi.mock('../components/PageLoader', () => ({ usePageLoading: showPageLoader }));

const job: AgentJob = {
  schemaVersion: 1,
  id: 'synthetic-agent',
  project: '/synthetic/a',
  provider: 'codex',
  sequence: 5,
  task: 'Синтетическое предложение',
  permissions: 'read-only',
  inputHashes: { prompt: 'prompt', context: 'context' },
  status: 'running',
  phase: 'Ответ',
  startedAt: '2026-01-02T03:04:05Z',
  finishedAt: null,
  exitCode: null,
  result: 'Начало',
  log: ''
};
const terminal: AgentJob = { ...job, sequence: 8, status: 'completed', result: 'Готовый ответ' };

function snapshot(value: AgentJob): AgentEvent {
  return { jobId: value.id, project: value.project, sequence: value.sequence, phase: value.phase, type: 'completed', job: value };
}

function delta(value: AgentJob, sequence: number, text: string): AgentEvent {
  return { jobId: value.id, project: value.project, sequence, phase: value.phase, type: 'text_delta', text };
}

function mount<T>(view: () => T) {
  const harness = new HookHarness();
  const subscribers = new Set<(event: AgentEvent) => void>();
  const onEvent = vi.fn((listener: (event: AgentEvent) => void) => {
    subscribers.add(listener);
    return () => subscribers.delete(listener);
  });
  const list = vi.fn<(project?: string) => Promise<AgentJob[]>>();
  const tools = vi.fn().mockResolvedValue([]);
  const sends = vi.fn().mockResolvedValue([]);
  const cancel = vi.fn();
  vi.stubGlobal('window', {
    api: { agents: { list, onEvent, cancel }, jobs: { list: tools }, promptLog: { list: sends }, diagnostics: { previousSession: async () => null } }
  });
  return {
    list,
    tools,
    sends,
    cancel,
    onEvent,
    render: () => harness.render(view),
    unmount: () => harness.unmount(),
    emit: (event: AgentEvent) => subscribers.forEach((listener) => listener(event))
  };
}

/** Даёт прочитать доступные действия и строки страницы без исполнения MUI и браузера. */
function nodes(node: ReactNode): { children?: ReactNode; job?: AgentJob; action?: ReactNode; onClick?: () => void }[] {
  if (Array.isArray(node)) return node.flatMap(nodes);
  if (!isValidElement<ReturnType<typeof nodes>[number]>(node)) return [];
  return [node.props, ...nodes(node.props.children), ...nodes(node.props.action)];
}

afterEach(() => {
  app.state.current = job.project;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Журнал без открытого проекта', () => {
  it('показывает общие задания и не опрашивает отправки чужого клипа', async () => {
    vi.useFakeTimers();
    app.state.current = null;
    const view = mount(JobsPage);
    view.list.mockResolvedValue([terminal]);
    view.tools.mockResolvedValue([
      {
        id: 'global',
        title: 'Установка модели',
        kind: 'model_download',
        status: 'running',
        startedAt: job.startedAt,
        steps: [],
        log: '',
        finishedAt: null,
        code: null
      }
    ]);
    view.render();
    await settle();
    expect(nodes(view.render()).flatMap((node) => (node.job ? [node.job.id] : []))).toEqual(['global']);
    expect(view.sends).not.toHaveBeenCalled();
    view.unmount();
  });
});

describe('Восстановление списка заданий агентов', () => {
  it('показывает пришедший итог и даёт повторить чтение списка при независимом отказе опроса инструментов', async () => {
    vi.useFakeTimers();
    const first = deferred<AgentJob[]>();
    const second = deferred<AgentJob[]>();
    const view = mount(JobsPage);
    view.list.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    view.tools.mockRejectedValueOnce(new Error('Инструменты недоступны'));
    view.render();
    view.emit(snapshot(terminal));
    first.reject(new Error('Список завис'));
    await settle();
    const rows = nodes(view.render());
    const failure = rows.find((n) => n.children === jobsTexts.agentListReadFailed({ reason: 'Список завис' }));
    expect(failure).toBeDefined();
    expect(rows.some((n) => n.children === jobsTexts.refreshFailed({ reason: 'Инструменты недоступны' }))).toBe(true);
    expect(rows.find((n) => n.job?.id === terminal.id)?.job).toEqual(terminal);
    nodes(failure!.action)[0].onClick!();
    second.resolve([{ ...job, id: 'старое-задание' }]);
    await settle();
    const restored = nodes(view.render());
    expect(restored.some((n) => n.children === failure!.children)).toBe(false);
    expect(restored.flatMap((n) => (n.job ? [n.job.id] : []))).toEqual(expect.arrayContaining([terminal.id, 'старое-задание']));
    expect(view.tools).toHaveBeenCalledTimes(1);
    expect(view.onEvent).toHaveBeenCalledTimes(1);
    view.unmount();
  });

  it('показывает отказ вместо пустого журнала и сохраняет доступ к странице при повторном чтении', async () => {
    vi.useFakeTimers();
    const view = mount(JobsPage);
    const retry = deferred<AgentJob[]>();
    view.list.mockRejectedValueOnce(new Error('Нет ответа')).mockReturnValueOnce(retry.promise);
    view.render();
    expect(showPageLoader).toHaveBeenLastCalledWith(true);
    await settle();
    const rows = nodes(view.render());
    expect(rows.some((n) => n.children === jobsTexts.empty)).toBe(false);
    const failure = rows.find((n) => n.children === jobsTexts.agentListReadFailed({ reason: 'Нет ответа' }));
    expect(failure).toBeDefined();
    nodes(failure!.action)[0].onClick!();
    const pending = nodes(view.render());
    expect(showPageLoader).toHaveBeenLastCalledWith(false);
    expect(pending.some((n) => n.children === failure!.children)).toBe(true);
    expect(pending.some((n) => n.children === jobsTexts.saveReport)).toBe(true);
    retry.resolve([]);
    await settle();
    expect(nodes(view.render()).some((n) => n.children === jobsTexts.empty)).toBe(true);
    view.unmount();
  });

  it('сохраняет свежую основу, применяет неизвестные приращения и исключает повтор по sequence', async () => {
    const first = deferred<AgentJob[]>();
    const second = deferred<AgentJob[]>();
    const view = mount(() => useAgentJobs(job.project));
    view.list.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    view.render();
    view.emit(snapshot(terminal));
    first.reject(new Error('Сбой'));
    await settle();
    const rejected = view.render();
    expect(rejected.jobs).toEqual([terminal]);
    const active = { ...job, id: 'existing', sequence: 7, result: 'Свежая основа' };
    view.emit({ ...snapshot(active), type: 'started' });
    rejected.retry();
    rejected.retry();
    view.emit(delta(terminal, 7, ' старый текст'));
    view.emit(delta(active, 8, ' и продолжение'));
    const another = { ...job, id: 'another' };
    view.emit(delta(another, 6, ' середина'));
    view.emit(delta(another, 7, ' конец'));
    view.emit(delta(another, 7, ' дубль'));
    const live = { ...job, id: 'live' };
    view.emit({ ...snapshot(live), type: 'started' });
    view.emit(delta(live, 6, ' продолжение'));
    expect(view.render().jobs.find((value) => value.id === live.id)?.result).toBe('Начало продолжение');
    second.resolve([
      job,
      { ...active, sequence: 6, result: 'Устаревшая основа' },
      { ...another, sequence: 6, result: 'Начало середина' },
      { ...live, sequence: 4, result: 'Устаревший текст' }
    ]);
    await settle();
    const state = view.render();
    expect(state.error).toBeNull();
    expect(state.loading).toBe(false);
    expect(state.jobs).toEqual(
      expect.arrayContaining([
        terminal,
        { ...active, sequence: 8, result: 'Свежая основа и продолжение' },
        { ...another, sequence: 7, result: 'Начало середина конец' },
        { ...live, sequence: 6, result: 'Начало продолжение' }
      ])
    );
    expect(view.list.mock.calls).toEqual([[job.project], [job.project]]);
    expect(view.onEvent).toHaveBeenCalledTimes(1);
    view.unmount();
  });

  it('повторный отказ сохраняет карточку и оставляет подписку живой', async () => {
    const view = mount(useAgentJobs);
    const first = new Error('Первый отказ');
    const second = new Error('Второй отказ');
    view.list.mockRejectedValueOnce(first).mockRejectedValueOnce(second);
    view.render();
    await settle();
    view.emit({ ...snapshot(job), type: 'started' });
    const failed = view.render();
    expect(failed).toMatchObject({ jobs: [job], error: first.message, loading: false });
    failed.retry();
    // Пока список перечитывается, итог приходит по той же подписке.
    view.emit(snapshot(terminal));
    expect(view.render()).toMatchObject({ jobs: [terminal], loading: true });
    await settle();
    expect(view.render()).toMatchObject({ jobs: [terminal], error: second.message, loading: false });
    expect(view.list).toHaveBeenCalledTimes(2);
    expect(view.list).toHaveBeenLastCalledWith(undefined);
    expect(view.onEvent).toHaveBeenCalledTimes(1);
    expect(view.cancel).not.toHaveBeenCalled();
    view.unmount();
  });

  it('игнорирует прежний список, события и отмену после смены проекта, а после ухода не повторяет чтение', async () => {
    let project = job.project;
    const first = deferred<AgentJob[]>();
    const second = deferred<AgentJob[]>();
    const cancel = deferred<AgentJob>();
    const view = mount(() => useAgentJobs(project));
    view.list.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    view.cancel.mockReturnValueOnce(cancel.promise);
    view.render();
    const abandoned = view.render();
    void abandoned.cancel(job.id);
    project = '/synthetic/b';
    view.render();
    view.onEvent.mock.calls[0][0](snapshot(terminal));
    view.emit(snapshot(terminal));
    first.reject(new Error('Истёк прежний запрос'));
    cancel.resolve(terminal);
    second.resolve([]);
    await settle();
    expect(view.render()).toMatchObject({ jobs: [], error: null, loading: false });
    view.unmount();
    abandoned.retry();
    expect(view.list).toHaveBeenCalledTimes(2);
  });
});
