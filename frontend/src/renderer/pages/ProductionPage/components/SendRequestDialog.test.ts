/** Согласие и отправка проходят через настоящий диалог и оценку. Вместо сервиса считаем вызовы локального API. */
import type * as React from 'react';
import { Children, isValidElement, type ReactNode } from 'react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { generationTexts } from '@shared/texts/generation';
import { productionTexts } from '@shared/texts/production';
import { ActionButton } from '../../../components/ActionButton';
import type { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { DELIVERY_PROJECT, deliveryPackage, deliveryQuote } from '../../../testing/deliveryStories';
import { HookHarness, settle } from '../../../testing/hookHarness';
import { sendConfirmedRequest } from '../decisions';
import { SendRequestDialog } from './SendRequestDialog';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
vi.mock('../../../state', () => ({
  useApp: () => ({ describeError: String, aiAccess: { video: { selected: true, available: true } } })
}));

const labels = productionTexts.sendRequestDialog;
const pkg = deliveryPackage('video', 'prepared');
const request = [DELIVERY_PROJECT, pkg.dir, pkg.request!.sha256, pkg.decisionToken];
const quote = vi.fn();
const submit = vi.fn();
const onConfirm = vi.fn(async (token?: string, consent?: string) => {
  await sendConfirmedRequest(window.api, DELIVERY_PROJECT, pkg, token, consent);
});
let harness: HookHarness;
let restore: () => void;

beforeAll(() => {
  restore = registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo);
});
afterAll(() => restore());
beforeEach(() => {
  harness = new HookHarness();
  vi.clearAllMocks();
  vi.stubGlobal('window', { api: { production: { quote, submit } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

function draw() {
  const dialog = harness.render(() => SendRequestDialog({ project: DELIVERY_PROJECT, pkg, busy: false, onClose: vi.fn(), onConfirm }));
  return dialog.props as React.ComponentProps<typeof ConfirmationDialog>;
}
function elements(node: ReactNode): React.ReactElement<Record<string, unknown>>[] {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!isValidElement<Record<string, unknown>>(node)) return [];
  return [node, ...elements(node.props.children as ReactNode)];
}
function action(label: string) {
  const button = elements(draw().children).find((element) => element.type === ActionButton && element.props.children === label);
  expect(button).toBeDefined();
  return { disabled: button!.props.disabled, click: button!.props.onClick as () => void };
}
async function load() {
  draw();
  await settle();
  return draw();
}

describe('отправка по показанной оценке', () => {
  it.each([100, null])('после обновления требуется новое согласие, остаток %s', async (balance) => {
    const unknown = deliveryQuote(pkg, { credits: null, balance, verdict: 'cost_or_balance_unknown' });
    quote.mockResolvedValueOnce(unknown).mockResolvedValueOnce({ ...unknown, token: 'second' });
    const first = await load();
    expect(first.confirmDisabled).toBe(true);
    expect(first.confirmDisabledReason).toBe(labels.unknownBalance);
    const original = action(labels.agree);
    expect(original.disabled).toBe(false);
    original.click();
    expect(draw().confirmDisabled).toBe(false);
    expect(action(labels.agree).disabled).toBe(true);
    expect(action(labels.refresh).disabled).toBe(false);
    action(labels.refresh).click();
    expect(draw().confirmDisabled).toBe(true);
    await settle();
    expect(quote.mock.calls).toEqual([request, request]);
    expect(draw().confirmDisabled).toBe(true);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(submit).not.toHaveBeenCalled();

    // Обработчик прежней оценки может вернуть старый токен уже после сброса согласия.
    original.click();
    expect(draw().confirmDisabled).toBe(true);
    expect(action(labels.agree).disabled).toBe(false);
    action(labels.agree).click();
    const current = draw();
    expect(current.confirmDisabled).toBe(false);
    expect(submit).not.toHaveBeenCalled();
    // Два нажатия до очередного render не должны создать вторую попытку.
    current.onConfirm();
    current.onConfirm();
    await settle();
    expect(onConfirm.mock.calls).toEqual([['second', 'second']]);
    expect(submit.mock.calls).toEqual([[...request, 'second', 'second']]);
    expect(draw().confirmDisabledReason).toBe(labels.quoteRequired);
  });

  it.each([
    ['insufficient_balance', 0, labels.insufficient, 'error'],
    ['cost_or_balance_unknown', null, labels.balanceUnconfirmed, 'warning']
  ] as const)('при запрете %s даже прямой вызов не расходует оценку', async (verdict, balance, reason, severity) => {
    const estimate = deliveryQuote(pkg, { verdict, balance });
    quote.mockResolvedValueOnce(estimate);
    const dialog = await load();
    expect(dialog.confirmDisabled).toBe(true);
    expect(dialog.confirmDisabledReason).toBe(reason);
    const message = verdict === 'insufficient_balance' ? generationTexts.insufficientBalance : generationTexts.balanceUnconfirmed;
    const notice = elements(dialog.children).find(({ props }) =>
      Children.toArray(props.children as ReactNode).includes(message({ cost: estimate.credits, balance }))
    );
    expect(notice?.props.severity).toBe(severity);
    dialog.onConfirm();
    await settle();
    expect(draw().confirmDisabledReason).toBe(reason);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(submit).not.toHaveBeenCalled();
    expect(quote.mock.calls).toEqual([request]);
  });

  it('после сбоя известная цена не разрешает повтор без новой оценки', async () => {
    const known = deliveryQuote(pkg);
    quote.mockResolvedValueOnce(known);
    const failure = new Error('test-failure');
    submit.mockRejectedValueOnce(failure);
    const dialog = await load();
    expect(dialog.confirmDisabled).toBe(false);
    expect(elements(dialog.children).some(({ props }) => props.severity === 'info')).toBe(true);
    expect(submit).not.toHaveBeenCalled();
    dialog.onConfirm();
    await settle();
    const failed = draw();
    expect(failed.confirmDisabled).toBe(true);
    expect(failed.confirmDisabledReason).toBe(labels.quoteRequired);
    expect(elements(failed.children).map(({ props }) => props.children)).toContain(labels.sendError({ sendError: String(failure) }));
    failed.onConfirm();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(submit.mock.calls).toEqual([[...request, known.token]]);
    expect(quote.mock.calls).toEqual([request]);
  });
});
