import { Children, isValidElement, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { scenarioTexts } from '@shared/texts/scenario';
import { ActionButton } from '../../components/ActionButton';
import { AgentButton } from '../../components/AgentButton';
import { DestructiveButton } from '../../components/DestructiveButton';
import { deferred, HookHarness, settle } from '../../testing/hookHarness';
import { scenarioProposal } from '../../testing/scenarioWorkflowStories';
import { ScenarioWorkflowPanel } from './components/ScenarioWorkflowPanel';
import { ScenarioCheckPanel } from './components/ScenarioCheckPanel';
import { useScenarioWorkflow } from './useScenarioWorkflow';
import { useScenarioCheck } from './useScenarioCheck';
import { proposalNotice } from './workflowNotice';

const { notice } = scenarioTexts;
const running = { id: 'a', status: 'running' } as const;

describe('proposalNotice', () => {
  // Одинаковое объяснение не должно определять важность сообщения или превращать остановку в сбой.
  it.each([
    ['ready', 'success', notice.proposalReady],
    ['failed', 'error', notice.agentFailed],
    ['invalid', 'error', notice.agentFailed],
    ['interrupted', 'warning', notice.agentInterrupted],
    ['cancelled', 'info', notice.agentCancelled]
  ] as const)('выбирает сообщение по итогу %s того же задания', (status, severity, fallback) => {
    const next = { id: running.id, status };
    const message = 'Сбой';
    expect(proposalNotice(running, next)).toEqual({ severity, message: fallback });
    expect(proposalNotice(running, { ...next, message })).toEqual({ severity, message: status === 'cancelled' ? notice.agentCancelled : message });
  });

  it('молчит при открытии страницы, смене предложения, продолжении работы и применении', () => {
    expect(proposalNotice(null, { id: 'a', status: 'ready' })).toBeNull();
    expect(proposalNotice(running, { id: 'b', status: 'ready' })).toBeNull();
    expect(proposalNotice(running, running)).toBeNull();
    expect(proposalNotice(running, { id: 'a', status: 'applied' })).toBeNull();
    expect(proposalNotice({ id: 'a', status: 'ready' }, { id: 'a', status: 'applied' })).toBeNull();
  });
});

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('../../testing/hookHarness')).hookMocks }));
const app = vi.hoisted(() => ({ notify: vi.fn(), describeError: String }));
vi.mock('../../state', () => ({ useApp: () => app }));
vi.mock('../../hooks/backgroundJobs', () => ({ useJobResultOwner: vi.fn() }));

/** Панели передают условия и обработчики кнопкам до отрисовки MUI. Проверяем каждое действие отдельно. */
function controls<P>(node: ReactNode, component: (props: P) => ReactNode): P[] {
  return Children.toArray(node).flatMap((child): P[] => {
    if (!isValidElement<{ children?: ReactNode }>(child)) return [];
    return child.type === component ? [child.props as P] : controls(child.props.children, component);
  });
}

describe('Действия страницы после ответа агента', () => {
  const project = '/project';
  const editor = { scenesDirty: false, editorBusy: false, onResolveDrafts: async () => true };
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it.each([false, true])('ответ запуска после сохранения замечания, смена проекта: %s', async (switchProject) => {
    vi.useFakeTimers();
    const hooks = new HookHarness();
    const pending = deferred<{ project: string; busy: boolean }>();
    const view = vi.fn(async (project: string) => ({ project, busy: false }));
    const start = vi.fn(() => pending.promise);
    vi.stubGlobal('window', { api: { scenarioWorkflow: { view, start, saveRevisionDraft: view } } });
    const applied = vi.fn();
    const render = (root: string) => hooks.render(() => useScenarioWorkflow(root, applied));
    const workflow = render(project);
    await settle();
    // Отправка из окна сначала записывает текст, затем запускает задание.
    // Эффект опроса после записи срабатывает до ответа на второй вызов Wails.
    await workflow.saveRevision('v2', 'v2', 'Добавь свет.');
    const started = workflow.startPlans([], 'v2');
    const current = switchProject ? '/other' : project;
    render(current);
    pending.resolve({ project, busy: true });
    expect(await started).toBe(!switchProject);
    const response = render(current).view;
    if (switchProject) expect(response?.project).not.toBe(project);
    else expect(response?.busy).toBe(true);
    await settle();
    expect(render(current).view?.project).toBe(current);
    hooks.unmount();
  });

  it('при ошибке предлагает повтор и отклонение без применения или запуска', async () => {
    vi.useFakeTimers();
    const proposal = scenarioProposal('treatment', { status: 'running' });
    const message = 'Ответ <&> отклонён';
    const invalid = { ...proposal, status: 'invalid', message };
    const base = { project, problems: [], busy: false, acceptedShots: [], changedInputs: [] };
    const view = vi
      .fn()
      .mockResolvedValueOnce({ ...base, proposal })
      .mockResolvedValue({ ...base, proposal: invalid });
    const discard = vi.fn().mockResolvedValue({ ...base, proposal: null });
    const start = vi.fn();
    const apply = vi.fn();
    vi.stubGlobal('window', { api: { scenarioWorkflow: { view, discard, start, apply } } });
    const hooks = new HookHarness();
    const applied = vi.fn();
    const read = () => hooks.render(() => useScenarioWorkflow(project, applied));
    read();
    await settle();
    read();
    expect(app.notify).not.toHaveBeenCalled();
    await vi.advanceTimersToNextTimerAsync();
    const workflow = read();
    read();
    expect(app.notify.mock.calls).toEqual([[message, 'error']]);
    const panel = new HookHarness();
    const tree = panel.render(() => ScenarioWorkflowPanel({ ...editor, project, saved: proposal.before.scenes, workflow, selected: null, hasShots: true }));
    expect(controls(tree, ActionButton).some((button) => button.children === scenarioTexts.workflow.reviewProposal)).toBe(false);
    expect(controls(tree, AgentButton)).toContainEqual(expect.objectContaining({ children: scenarioTexts.workflow.newProposal, disabled: false }));
    const buttons = controls(tree, DestructiveButton);
    expect(buttons).toMatchObject([{ label: scenarioTexts.proposal.discard, disabled: false }]);
    expect(discard).not.toHaveBeenCalled();
    buttons[0].onConfirm();
    await settle();
    expect(discard.mock.calls).toEqual([[project, proposal.id]]);
    expect(read().view?.proposal).toBeNull();
    expect(app.notify.mock.calls).toEqual([
      [message, 'error'],
      [notice.proposalDiscarded, 'success']
    ]);
    expect(start).not.toHaveBeenCalled();
    expect(apply).not.toHaveBeenCalled();
    expect(applied).not.toHaveBeenCalled();
    hooks.unmount();
    panel.unmount();
  });

  it('после запуска проверки запрещает повтор и передаёт объяснение кнопке', async () => {
    vi.useFakeTimers();
    const reason = 'Проверка уже идёт';
    const checkView = vi.fn().mockResolvedValue({ status: 'none', canStart: true, reason: null });
    const startCheck = vi.fn().mockResolvedValue({ status: 'running', canStart: false, reason });
    vi.stubGlobal('window', { api: { scenarioWorkflow: { checkView, startCheck } } });
    const hooks = new HookHarness();
    const panel = new HookHarness();
    const fixed = vi.fn();
    const read = () => hooks.render(() => useScenarioCheck(project, fixed));
    const buttons = () => {
      const check = read();
      const tree = panel.render(() =>
        ScenarioCheckPanel({
          ...editor,
          check,
          blockedReason: null,
          reviseReason: null,
          focus: null,
          entityName: String,
          onOpenShot: vi.fn(),
          onRevise: vi.fn()
        })
      );
      return controls(tree, AgentButton);
    };
    read();
    await settle();
    const initial = buttons();
    expect(initial).toMatchObject([{ children: scenarioTexts.check.start, disabled: false }]);
    expect(startCheck).not.toHaveBeenCalled();
    initial[0].onClick!({} as React.MouseEvent<HTMLButtonElement>);
    await settle();
    expect(buttons()).toMatchObject([{ children: scenarioTexts.check.restart, disabled: true, disabledReason: reason }]);
    expect(startCheck.mock.calls).toEqual([[project]]);
    expect(fixed).not.toHaveBeenCalled();
    hooks.unmount();
  });
});
