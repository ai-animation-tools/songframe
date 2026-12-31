/** Обработчики реальных компонентов проверяются без DOM, медиа и исполнителей; ответы Go управляются явно. */
import type * as React from 'react';
import { isValidElement, type ReactElement, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProductionWorkflowView } from '@shared/production-workflow';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_AGENT_PROVIDER, testAgentProviderInfo } from '@shared/testing/media-provider';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { workflowView, workflowAgentJob, workflowProposal } from '../../../testing/productionWorkflowStories';
import { AgentJobCard } from '../../../components/AgentJobCard';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { ProductionWorkflowPanel } from './ProductionWorkflowPanel';
import { ProductionProposalDialog } from './ProductionProposalDialog';
import { ProposalActions } from './ProductionProposalPreview';
import { PackageDecision } from './PackageDecision';
import { AgentButton } from '../../../components/AgentButton';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { Button, Dialog, type DialogProps, TextField, type TextFieldProps } from '@mui/material';
import { productionTexts } from '@shared/texts/production';
import { deliveryPackage } from '../../../testing/deliveryStories';
import { PackageResume } from './PackageResume';
import { keyframePackage } from '../../../testing/keyframeStories';
import { ActionButton } from '../../../components/ActionButton';
import { FrameActions } from './FrameActions';
import { PackageKeyframes } from './PackageKeyframes';
import { KeyframeReopenDialog } from './KeyframeReopenDialog';
import { KeyframeNoteScopeField } from './KeyframeNoteScopeField';
import { ShotFrameButton } from './ShotFrameDialog';
import { ProductionFrameGenerationButton } from './ProductionFrameGenerationButton';
import { ProductionFrameGenerationConfirm } from './ProductionFrameGenerationButton';

vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  ...(await import('../../../testing/hookHarness')).hookMocks,
  useId: () => 'proposal-title'
}));
vi.mock('../../../state', () => ({ useApp: () => ({ notify: vi.fn(), describeError: String }) }));

/** Ищет предметный компонент в дереве JSX, не исполняя MUI и браузерные эффекты. */
function propsOf<P>(node: ReactNode, component: (props: P) => ReactNode, match: (props: P) => boolean = () => true): P {
  const visit = (value: ReactNode): ReactElement<P> | undefined => {
    if (Array.isArray(value)) {
      for (const child of value) {
        const result = visit(child);
        if (result) return result;
      }
    } else if (isValidElement<{ children?: ReactNode }>(value)) {
      if (value.type === component && match(value.props as P)) return value as ReactElement<P>;
      return visit(value.props.children);
    }
  };
  const found = visit(node);
  expect(found, component.name).toBeDefined();
  return found!.props;
}
let harness: HookHarness;
let restore: () => void;
let view: ProductionWorkflowView;
const start = vi.fn();
const generateFrames = vi.fn();
const beforePrepare = vi.fn();
const draw = () =>
  harness.render(() =>
    ProductionWorkflowPanel({
      workflow: { view, busy: view.busy, error: null, start, generateFrames, cancel: vi.fn() } as unknown as Parameters<
        typeof ProductionWorkflowPanel
      >[0]['workflow'],
      packageDir: view.packageDir ?? undefined,
      packageBusy: false,
      reviseOpen: false,
      onReviseOpen: vi.fn(),
      onAcceptProposal: vi.fn(),
      onReviseProposal: vi.fn(),
      onBeforePrepare: beforePrepare
    })
  );
beforeEach(() => {
  vi.clearAllMocks();
  harness = new HookHarness();
  restore = registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo);
  view = workflowView({ job: workflowAgentJob({ status: 'failed' }), proposal: workflowProposal('description', { status: 'failed', after: null }) });
});
afterEach(() => {
  harness.unmount();
  restore();
});

describe('Производство: точный повтор задания', () => {
  it.each(['prepare', 'continue', 'revise'] as const)('повтор %s после перемонтирования берёт сохранённые значения', (action) => {
    view.retry = { action, note: 'Сохранённое указание', stage: 'description', keyframes: 3, looks: ['pilot'], method: 'keyframes' };
    draw();
    harness.unmount();
    harness = new HookHarness();
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    expect(start).toHaveBeenCalledExactlyOnceWith({
      action,
      note: 'Сохранённое указание',
      keyframes: 3,
      looks: ['pilot'],
      method: 'keyframes',
      stage: 'description'
    });
    expect(beforePrepare).not.toHaveBeenCalled();
  });
  it('повтор подготовки по листу использует сохранённый PNG без повторного выбора образов', () => {
    const sheet = { path: '/mock/лист.png', notes: 'Фон справа.' };
    view.retry = { action: 'prepare', method: 'sheet', sheet };
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    expect(start).toHaveBeenCalledExactlyOnceWith({ action: 'prepare', method: 'sheet', sheet });
    expect(beforePrepare).not.toHaveBeenCalled();
  });
  it('прежнее предложение снова спрашивает образы до запуска описания', () => {
    view.packageDir = null;
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    expect(start).not.toHaveBeenCalled();
    expect(beforePrepare).toHaveBeenCalledOnce();
    beforePrepare.mock.calls[0][0](['pilot']);
    expect(start).toHaveBeenCalledWith({ action: 'prepare', note: undefined, keyframes: 0, looks: ['pilot'], method: undefined, sheet: undefined });
  });
  it('повтор опоры ждёт обычного подтверждения и допускает отмену', () => {
    view.imageProvider = TEST_AGENT_PROVIDER;
    view.proposal = workflowProposal('frames', { status: 'failed', after: null });
    view.canGenerateFrames = true;
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    expect(generateFrames).not.toHaveBeenCalled();
    let confirmation = propsOf(draw(), ProductionFrameGenerationConfirm);
    expect(confirmation.open).toBe(true);
    confirmation.onClose();
    expect(propsOf(draw(), ProductionFrameGenerationConfirm).open).toBe(false);
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    confirmation = propsOf(draw(), ProductionFrameGenerationConfirm);
    propsOf(ProductionFrameGenerationConfirm(confirmation), ConfirmationDialog).onConfirm();
    expect(generateFrames).toHaveBeenCalledOnce();
  });
  it('занятость при уже открытом подтверждении запрещает повтор', () => {
    view.imageProvider = TEST_AGENT_PROVIDER;
    view.proposal = workflowProposal('frames', { status: 'failed', after: null });
    view.canGenerateFrames = true;
    propsOf(draw(), AgentJobCard).onRetry!(view.job!);
    view.busy = true;
    const confirmation = propsOf(draw(), ProductionFrameGenerationConfirm);
    propsOf(ProductionFrameGenerationConfirm(confirmation), ConfirmationDialog).onConfirm();
    expect(generateFrames).not.toHaveBeenCalled();
  });
});

describe('Производство: ввод переживает отказ опоры', () => {
  it('указание и область сохраняются при отказе, а ожидание защищено от двойного старта', async () => {
    const response = deferred<boolean>();
    const generate = vi.fn().mockReturnValueOnce(response.promise).mockResolvedValueOnce(true);
    view.canGenerateFrames = true;
    view.nextFrame = 'K01';
    const frame = keyframePackage().keyframes[0];
    frame.approved = false;
    const drawFrame = () => harness.render(() => FrameActions({ frame, view, busy: false, onGenerate: generate, onImport: vi.fn() }));
    propsOf(drawFrame(), Button).onClick!({} as never);
    propsOf<TextFieldProps>(drawFrame(), TextField).onChange!({ target: { value: 'Сохранить жест руки' } } as never);
    propsOf(drawFrame(), KeyframeNoteScopeField).onChange('following');
    const pending = propsOf(drawFrame(), ProductionFrameGenerationButton).onGenerate();
    propsOf(drawFrame(), ProductionFrameGenerationButton).onGenerate();
    expect(generate).toHaveBeenCalledOnce();
    expect(propsOf<TextFieldProps>(drawFrame(), TextField).disabled).toBe(true);
    response.resolve(false);
    await pending;
    await settle();
    expect(propsOf<TextFieldProps>(drawFrame(), TextField).value).toBe('Сохранить жест руки');
    expect(propsOf(drawFrame(), KeyframeNoteScopeField).scope).toBe('following');
    await propsOf(drawFrame(), ProductionFrameGenerationButton).onGenerate();
    await settle();
    expect(generate).toHaveBeenLastCalledWith({ note: 'Сохранить жест руки', scope: 'following' });
    // После подтверждённого запуска поле свёрнуто и следующий ввод начинается пустым.
    propsOf(drawFrame(), Button).onClick!({} as never);
    expect(propsOf<TextFieldProps>(drawFrame(), TextField).value).toBe('');
  });
  it('замечание возврата остаётся в том же окне до успешного ответа', async () => {
    const response = deferred<boolean>();
    const reopen = vi.fn().mockReturnValueOnce(response.promise).mockResolvedValueOnce(true);
    const pkg = keyframePackage();
    const drawFrames = () => harness.render(() => PackageKeyframes({ pkg, busy: false, onReopen: reopen, onSetNote: vi.fn() }));
    propsOf(drawFrames(), ActionButton, (props) => props.children === productionTexts.packageKeyframes.reopen).onClick!({} as never);
    const first = propsOf(drawFrames(), KeyframeReopenDialog);
    const pending = first.onConfirm('Сохранить свет и одежду', 'following');
    first.onConfirm('Второй щелчок', 'frame');
    expect(reopen).toHaveBeenCalledOnce();
    expect(propsOf(drawFrames(), KeyframeReopenDialog).busy).toBe(true);
    response.resolve(false);
    await pending;
    await settle();
    const retry = propsOf(drawFrames(), KeyframeReopenDialog);
    expect(retry.frame).toBe(first.frame);
    expect(retry.busy).toBe(false);
    await retry.onConfirm('Сохранить свет и одежду', 'following');
    await settle();
    expect(reopen).toHaveBeenLastCalledWith(first.frame, 'Сохранить свет и одежду', 'following');
    expect(() => propsOf(drawFrames(), KeyframeReopenDialog)).toThrow();
  });
  it('окно возврата сохраняет текст и блокирует отмену и поля при записи', () => {
    const drawDialog = (busy = false) => harness.render(() => KeyframeReopenDialog({ frame: 'K01', busy, onClose: vi.fn(), onConfirm: vi.fn() }));
    propsOf<TextFieldProps>(drawDialog(), TextField).onChange!({ target: { value: 'Длинное замечание' } } as never);
    const locked = drawDialog(true);
    expect(propsOf<TextFieldProps>(locked, TextField).value).toBe('Длинное замечание');
    expect(propsOf<TextFieldProps>(locked, TextField).disabled).toBe(true);
    const confirm = propsOf(locked, ConfirmationDialog);
    expect(confirm.closeDisabled).toBe(true);
    expect(confirm.cancelDisabled).toBe(true);
    expect(confirm.confirmDisabled).toBe(true);
    expect(propsOf<TextFieldProps>(drawDialog(), TextField).value).toBe('Длинное замечание');
  });
  it('выбор кадра получает фактический отказ и успех замены утверждённой опоры', async () => {
    const replace = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const pkg = keyframePackage();
    const tree = harness.render(() =>
      PackageKeyframes({
        pkg,
        busy: false,
        onReopen: vi.fn(),
        onSetNote: vi.fn(),
        onReplaceWith: replace,
        shotFrames: { project: '/synthetic', shots: [], defaultShot: null }
      })
    );
    const pick = propsOf(tree, ShotFrameButton).onPicked;
    await expect(pick('/synthetic/chosen.png')).resolves.toBe(false);
    await expect(pick('/synthetic/chosen.png')).resolves.toBe(true);
    expect(replace).toHaveBeenLastCalledWith(pkg.keyframes[0].id, '/synthetic/chosen.png');
  });
});

// Без ID преждевременный возврат к отправке создаёт риск повторной оплаты уже созданного задания.
it('возвращает опору к запросу только после отдельного подтверждения отсутствия задания', () => {
  const pkg = deliveryPackage('image', 'submitted');
  pkg.request!.attemptStatus = 'submission_unknown';
  pkg.request!.generationId = null;
  const onResume = vi.fn();
  const onAttach = vi.fn();
  const onNotCreated = vi.fn();
  const render = () => harness.render(() => PackageResume({ pkg, busy: false, providerAvailable: false, onResume, onAttach, onNotCreated }));
  const dialog = () => propsOf(render(), ConfirmationDialog, (p) => p.confirmLabel === productionTexts.packageResume.notCreatedConfirm);
  const open = () => propsOf(render(), ActionButton, (props) => props.children === productionTexts.packageResume.notCreated).onClick!({} as never);
  expect(dialog().open).toBe(false);
  open();
  expect(dialog().open).toBe(true);
  dialog().onClose();
  expect(dialog().open).toBe(false);
  open();
  const confirmation = dialog();
  expect(confirmation.open).toBe(true);
  expect(confirmation.confirmLabel).toBe(productionTexts.packageResume.notCreatedConfirm);
  expect(onNotCreated).not.toHaveBeenCalled();
  confirmation.onConfirm();
  expect(dialog().open).toBe(false);
  expect(onNotCreated).toHaveBeenCalledOnce();
  expect(onResume).not.toHaveBeenCalled();
  expect(onAttach).not.toHaveBeenCalled();
});

// Панель получает замечание из решения пакета. Неудачный запуск не должен стирать правку, а следующее решение не должно её наследовать.
describe('Возврат замечания к предложению', () => {
  it('после отказа сохраняет правку до смены решения и передаёт агенту только текущий текст', async () => {
    view = workflowView({ canRevise: true, packageDir: '/fixture/package', proposal: null, job: null });
    const note = '  Уточнить свет.\nСохранить движение.  ';
    const launch = vi.fn().mockResolvedValue(false);
    const panel = (token = 'first') =>
      harness.render(() =>
        ProductionWorkflowPanel({
          workflow: { view, busy: false, error: launch.mock.calls.length ? 'Запуск отклонён' : null, start: launch } as unknown as Parameters<
            typeof ProductionWorkflowPanel
          >[0]['workflow'],
          packageDir: view.packageDir!,
          decisionToken: token,
          decision: { stage: 'prompt_review', verdict: 'revise', note: token === 'first' ? 'Исходный текст' : 'Новое замечание' },
          packageBusy: false,
          reviseOpen: false,
          onReviseOpen: vi.fn(),
          onAcceptProposal: vi.fn(),
          onReviseProposal: vi.fn()
        })
      );
    const field = (token?: string) => propsOf<TextFieldProps>(panel(token), TextField);
    expect(field().value).toBe('Исходный текст');
    field().onChange!({ target: { value: note } } as never);
    expect(launch).not.toHaveBeenCalled();
    propsOf(panel(), AgentButton, (props) => props.children === productionTexts.productionWorkflowPanel.revise).onClick!({} as never);
    await settle();
    expect(launch).toHaveBeenCalledExactlyOnceWith({
      action: 'revise',
      note: note.trim(),
      keyframes: undefined,
      looks: undefined,
      method: undefined,
      sheet: undefined
    });
    expect(field().value).toBe(note);
    expect(field('second').value).toBe('Новое замечание');
  });

  it('передаёт в окно разные действия принятия, отклонения и доработки', async () => {
    const proposal = workflowProposal('prompt');
    const onAcceptProposal = vi.fn().mockResolvedValue(true);
    const onReviseProposal = vi.fn().mockResolvedValue(true);
    const discard = vi.fn().mockResolvedValue(true);
    const panel = harness.render(() =>
      ProductionWorkflowPanel({
        packageDir: undefined,
        workflow: { view: workflowView({ proposal }), busy: false, error: null, discard } as unknown as Parameters<
          typeof ProductionWorkflowPanel
        >[0]['workflow'],
        packageBusy: false,
        reviseOpen: false,
        onReviseOpen: vi.fn(),
        onAcceptProposal,
        onReviseProposal
      })
    );
    const dialog = propsOf(panel, ProductionProposalDialog);
    expect(dialog.proposal).toBe(proposal);
    await dialog.onDiscard();
    expect(discard).toHaveBeenCalledOnce();
    expect(onAcceptProposal).not.toHaveBeenCalled();
    expect(onReviseProposal).not.toHaveBeenCalled();
    await dialog.onApply();
    expect(onAcceptProposal).toHaveBeenCalledOnce();
    await dialog.onRevise('Правка');
    expect(onReviseProposal).toHaveBeenCalledExactlyOnceWith('Правка');
    expect(discard).toHaveBeenCalledOnce();
  });

  it('запрещает принять или доработать негодное предложение, но оставляет отклонение', () => {
    const proposal = workflowProposal('description', { status: 'invalid', refused: true, after: null });
    const tree = harness.render(() =>
      ProposalActions({ proposal, busy: false, onApply: vi.fn(), onDiscard: vi.fn(), onRevise: vi.fn(), onReviseOpen: vi.fn() })
    );
    for (const label of [productionTexts.productionProposalPreview.apply, productionTexts.verdictLabels.revise]) {
      const action = propsOf(tree, ActionButton, (p) => p.children === label);
      expect(action.disabled).toBe(true);
      expect(action.disabledReason).toBe(productionTexts.productionProposalPreview.invalidReason);
    }
    expect(propsOf(tree, DestructiveButton).disabled).toBe(false);
  });

  it('защищает замечание и передаёт его только после подтверждения, при сбое оставляет окно открытым', async () => {
    const proposal = workflowProposal('prompt');
    const onApply = vi.fn();
    const onDiscard = vi.fn();
    const onRevise = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const dialog = () => harness.render(() => ProductionProposalDialog({ proposal, provider: 'codex', busy: false, onApply, onDiscard, onRevise }));
    const actions = new HookHarness();
    const row = () => {
      const props = propsOf(dialog(), ProposalActions);
      return actions.render(() => ProposalActions(props));
    };
    const apply = () => propsOf(row(), ActionButton, (p) => p.children === productionTexts.productionProposalPreview.apply);
    const revise = () => propsOf(row(), AgentButton);
    const confirm = () => propsOf(row(), ConfirmationDialog);
    const field = () => propsOf<TextFieldProps>(dialog(), TextField);
    propsOf(dialog(), Button, (p) => p.children === productionTexts.productionProposalDialog.open).onClick!({} as never);
    expect(apply().disabled).toBe(false);
    propsOf(row(), ActionButton, (p) => p.children === productionTexts.verdictLabels.revise).onClick!({} as never);
    expect(revise().disabled).toBe(true);
    expect(apply().disabled).toBe(false);
    const note = '  Исправить свет.\nСохранить жест.  ';
    field().onChange!({ target: { value: note } } as never);
    expect(apply().disabled).toBe(true);
    expect(apply().disabledReason).toBe(productionTexts.packageDecision.noteFilled);
    expect(revise().disabled).toBe(false);
    revise().onClick!({} as never);
    expect(confirm().open).toBe(true);
    confirm().onClose();
    expect(confirm().open).toBe(false);
    expect(onRevise).not.toHaveBeenCalled();
    for (const success of [false, true]) {
      revise().onClick!({} as never);
      confirm().onConfirm();
      await settle();
      expect(propsOf<DialogProps>(dialog(), Dialog).open).toBe(!success);
      if (!success) expect(field().value).toBe(note);
    }
    expect(onRevise.mock.calls).toEqual([[note.trim()], [note.trim()]]);
    expect(onApply).not.toHaveBeenCalled();
    expect(onDiscard).not.toHaveBeenCalled();
    actions.unmount();
  });

  it('слишком длинный промпт можно доработать, принять нельзя', () => {
    const proposal = workflowProposal('prompt');
    const tree = harness.render(() =>
      ProductionProposalDialog({ proposal, provider: 'codex', busy: false, promptMaxChars: 5, onApply: vi.fn(), onDiscard: vi.fn(), onRevise: vi.fn() })
    );
    const props = propsOf(tree, ProposalActions);
    const row = new HookHarness().render(() => ProposalActions(props));
    const apply = propsOf(row, ActionButton, (p) => p.children === productionTexts.productionProposalPreview.apply);
    expect(apply.disabled).toBe(true);
    expect(apply.disabledReason).toBeTruthy();
    expect(propsOf(row, ActionButton, (p) => p.children === productionTexts.verdictLabels.revise).disabled).toBe(false);
  });

  it('при возврате промпта из вопроса попытки подтверждает только доработку', () => {
    const onDecide = vi.fn();
    const setNote = vi.fn();
    const question = (busy = false) =>
      harness.render(() =>
        PackageDecision({
          pending: { stage: 'prompt_review', question: '?', options: ['approve', 'revise'] },
          aiKind: 'video',
          note: 'Уточнить свет',
          setNote,
          busy,
          revisionByAgent: true,
          onDecide
        })
      );
    const confirm = (busy = false) => propsOf(question(busy), ConfirmationDialog);
    const revise = () => propsOf(question(), AgentButton);
    expect(confirm().open).toBe(false);
    revise().onClick!({} as never);
    expect(confirm().open).toBe(true);
    expect(confirm(true).confirmDisabled).toBe(true);
    confirm().onClose();
    expect(onDecide).not.toHaveBeenCalled();
    revise().onClick!({} as never);
    expect(confirm().confirmDisabled).toBe(false);
    confirm().onConfirm();
    expect(onDecide).toHaveBeenCalledExactlyOnceWith('revise');
    expect(setNote).not.toHaveBeenCalled();
  });
});
