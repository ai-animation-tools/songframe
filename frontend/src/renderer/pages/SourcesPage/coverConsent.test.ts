import type * as React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createElement, isValidElement, type ReactElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import type { CoverGenerationSession } from '@shared/cover-generation';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { commonTexts } from '@shared/texts/common';
import { generationTexts } from '@shared/texts/generation';
import { sourcesTexts } from '@shared/texts/sources';
import { ImageGenerateDialog } from '../../components/ImageGenerateDialog';
import { ConfirmationDialog } from '../../components/ConfirmationDialog';

const fixture = vi.hoisted(() => ({
  session: null as CoverGenerationSession | null,
  contextReady: true,
  attachmentError: null as string | null,
  values: [] as unknown[],
  refs: [] as { current: unknown }[],
  stateIndex: 0,
  refIndex: 0,
  generate: vi.fn(),
  start: vi.fn(),
  next: vi.fn(),
  refreshQuote: vi.fn(),
  accept: vi.fn()
}));

// Проверяем обработчики самого диалога без DOM и API; эффекты и транспорт здесь заменены заглушками.
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useEffect: vi.fn(),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.values)) fixture.values[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.values[index],
      (next: unknown) => {
        fixture.values[index] = typeof next === 'function' ? next(fixture.values[index]) : next;
      }
    ];
  },
  useRef: (initial: unknown) => {
    const index = fixture.refIndex++;
    return (fixture.refs[index] ??= { current: initial });
  }
}));
vi.mock('../../state', () => ({
  useApp: () => ({
    aiAccess: {
      agent: { provider: null, selected: false, available: false, message: '' },
      image: { provider: 'test-cover-texts', selected: true, available: true, message: '' },
      video: { provider: null, selected: false, available: false, message: '' }
    }
  })
}));
// Этот стенд проверяет согласование уже подготовленного запроса; чтение/сборка контекста покрыты тестами конструктора.
vi.mock('../../hooks/useReferenceImageComposer', () => ({
  useReferenceImageComposer: () => ({
    prompt: fixture.session?.prompt ?? '',
    ready: fixture.contextReady,
    loading: !fixture.contextReady,
    options: { plainBackground: true, wholeObject: true, evenLight: true, view: null }
  })
}));
vi.mock('../../hooks/useImageGeneration', () => ({
  useImageGeneration: () => ({
    session: fixture.session,
    archive: [],
    archiveLoading: false,
    archiveError: null,
    resume: vi.fn(),
    preparedSha: fixture.session?.requestSha,
    working: false,
    accepting: false,
    attachmentPending: !!fixture.attachmentError,
    error: fixture.attachmentError,
    start: fixture.start,
    next: fixture.next,
    refreshQuote: fixture.refreshQuote,
    generate: fixture.generate,
    accept: fixture.accept,
    invalidate: () => true,
    editPrompt: () => true,
    // Текст конструктора в стенде всегда совпадает с промптом подготовленной сессии.
    promptChanged: () => false
  })
}));

type Node = ReactElement<Record<string, unknown>>;
function nodes(value: ReactNode): Node[] {
  if (Array.isArray(value)) return value.flatMap(nodes);
  if (!isValidElement(value)) return [];
  const node = value as Node;
  return [node, ...nodes(node.props.children as ReactNode)];
}
function text(value: ReactNode): string {
  if (typeof value === 'string' || typeof value === 'number') return String(value);
  if (Array.isArray(value)) return value.map(text).join('');
  return isValidElement(value) ? text((value.props as { children?: ReactNode }).children) : '';
}
function draw(props: Partial<Parameters<typeof ImageGenerateDialog>[0]> = {}): Node[] {
  fixture.stateIndex = 0;
  fixture.refIndex = 0;
  return nodes(ImageGenerateDialog({ project: '/test/project', onAccepted: vi.fn(), onClose: vi.fn(), ...props }));
}
function button(tree: Node[], title: string): Node {
  const found = tree.find((node) => typeof node.props.onClick === 'function' && text(node.props.children as ReactNode) === title);
  if (!found) throw new Error(`Кнопка не найдена: ${title}`);
  return found;
}
function confirmation(tree: Node[]): Node {
  const found = tree.find((node) => node.type === ConfirmationDialog);
  if (!found) throw new Error('Нет диалога подтверждения');
  return found;
}
function click(node: Node): void {
  (node.props.onClick as () => void)();
}

/** Изменение подписей не должно объединять согласие с ценой и окончательное подтверждение промпта. */
describe('согласование изображения референса с текстами словаря', () => {
  beforeEach(() => {
    fixture.contextReady = true;
    fixture.attachmentError = null;
    fixture.values = [];
    fixture.refs = [];
    fixture.stateIndex = 0;
    fixture.refIndex = 0;
    vi.clearAllMocks();
    vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => `file://${path}` } } });
    fixture.session = {
      id: 'cover-session',
      prompt: 'Промпт <script> & «обложка»',
      status: 'idle',
      image: null,
      error: null,
      provider: 'test-cover-texts',
      model: 'test-model',
      preparing: false,
      requestSha: 'sha-one',
      approvalToken: 'approval-one',
      quote: { credits: 5, balance: 20, verdict: 'ok', priceInfo: 'По таблице от 29.11.2026.' }
    };
  });

  afterEach(() => vi.unstubAllGlobals());

  const generate = sourcesTexts.generateReferenceImage;
  const paidLabel = sourcesTexts.generationCostLabel({ action: generate, credits: generationTexts.credits(5) });
  const title = 'Провайдер <test> & «имя»';

  function provider(paid = true): () => void {
    return registerMediaProviderForTests('test-cover-texts', {
      title,
      kinds: ['image'],
      executor: null,
      paid,
      manual: false,
      lipSync: null,
      maxKeyframes: null,
      maxVideoSeconds: null,
      manualLipSync: null,
      learnsPriceFromCharges: false,
      generationHistory: null,
      requestParameters: true,
      defaultModelLabel: 'Модель проекта',
      capabilitiesNote: '',
      settingsNotes: {},
      defaults: {},
      modelOrder: {},
      commandLabels: {},
      parameterLabels: {}
    });
  }

  it('показывает цену, провайдера и промпт перед единственной платной отправкой', () => {
    const restore = provider();
    try {
      let tree = draw();
      expect(confirmation(tree).props.open).toBe(false);
      click(button(tree, paidLabel));
      expect(fixture.generate).not.toHaveBeenCalled();
      tree = draw();
      const dialog = confirmation(tree);
      expect(dialog.props.open).toBe(true);
      expect(dialog.props.title).toBe(sourcesTexts.confirmPromptTitle);
      expect(dialog.props.description).toBe(sourcesTexts.confirmPromptQuestion);
      expect(dialog.props.confirmLabel).toBe(generate);
      expect(dialog.props.cancelLabel).toBe(commonTexts.cancel);
      const content = nodes(dialog.props.children as ReactNode);
      expect(content.find((node) => node.props.label === sourcesTexts.confirmedPrompt)?.props.value).toBe('Промпт <script> & «обложка»');
      expect(content.find((node) => node.props.severity === 'warning')?.props.children).toBe(
        sourcesTexts.confirmPaidRequest({ estimate: 'Оценка: 5 кредитов. Остаток: 20 кредитов. По таблице от 29.11.2026.' })
      );
      const executor = sourcesTexts.executorModel({ provider: title, model: fixture.session!.model });
      const phrase = content.map((node) => text(node.props.children as ReactNode)).find((value) => value === executor);
      expect(phrase).toBe(executor);
      const html = renderToStaticMarkup(createElement('p', null, phrase));
      expect(html).toContain('Провайдер &lt;test&gt; &amp; «имя»');
      expect(html).toContain(fixture.session!.model);
      expect(html).not.toContain('<a ');
      (dialog.props.onConfirm as () => void)();
      (dialog.props.onConfirm as () => void)();
      expect(fixture.generate).toHaveBeenCalledExactlyOnceWith({ approvalToken: 'approval-one', promptConfirmed: true });
      expect(fixture.start).not.toHaveBeenCalled();
      expect(fixture.next).not.toHaveBeenCalled();
    } finally {
      restore();
    }
  });

  it.each([20, null])('требует отдельного согласия и теряет его при новой оценке, остаток %s', (balance) => {
    const restore = provider();
    try {
      fixture.session!.quote = { credits: null, balance, verdict: 'cost_or_balance_unknown' };
      let tree = draw();
      expect(button(tree, generate).props.disabled).toBe(true);
      expect(button(tree, generate).props.disabledReason).toBe(sourcesTexts.agreeToShownCost);
      expect(button(tree, sourcesTexts.agree).props.disabled).toBe(false);
      click(button(tree, generate));
      expect(confirmation(draw()).props.open).toBe(false);
      click(button(tree, sourcesTexts.agree));
      expect(confirmation(draw()).props.open).toBe(false);
      expect(fixture.generate).not.toHaveBeenCalled();
      tree = draw();
      expect(button(tree, sourcesTexts.costAgreed).props.disabled).toBe(true);
      expect(button(tree, generate).props.disabled).toBe(false);
      click(button(tree, generate));
      tree = draw();
      const previous = confirmation(tree);
      expect(previous.props.open).toBe(true);
      expect(text(previous.props.children as ReactNode)).toContain(
        sourcesTexts.confirmPaidRequest({ estimate: generationTexts.estimate({ cost: null, balance }) })
      );
      expect(fixture.generate).not.toHaveBeenCalled();
      fixture.session = { ...fixture.session!, approvalToken: 'approval-two' };
      tree = draw();
      expect(button(tree, generate).props.disabled).toBe(true);
      expect(confirmation(tree).props.confirmDisabled).toBe(true);
      (confirmation(tree).props.onConfirm as () => void)();
      expect(fixture.generate).not.toHaveBeenCalled();
      click(button(tree, sourcesTexts.agree));
      tree = draw();
      click(button(tree, generate));
      tree = draw();
      (confirmation(tree).props.onConfirm as () => void)();
      expect(fixture.generate).toHaveBeenCalledExactlyOnceWith({ approvalToken: 'approval-two', promptConfirmed: true, allowUnknownCost: true });
    } finally {
      restore();
    }
  });

  it.each([
    [
      { credits: 5, balance: 1, verdict: 'insufficient_balance' },
      sourcesTexts.insufficientCredits,
      generationTexts.insufficientBalance({ cost: 5, balance: 1 })
    ],
    [
      { credits: 5, balance: null, verdict: 'cost_or_balance_unknown' },
      sourcesTexts.costUnconfirmed,
      generationTexts.balanceUnconfirmed({ cost: 5, balance: null })
    ],
    [null, sourcesTexts.costUnconfirmed, sourcesTexts.costUnavailable]
  ] as const)('при запрете %j доступно только обновление оценки', (quote, reason, notice) => {
    const restore = provider();
    try {
      fixture.session!.quote = quote;
      const before = structuredClone(fixture.session);
      const tree = draw();
      expect(button(tree, generate).props).toMatchObject({ disabled: true, disabledReason: reason });
      expect(tree.some((node) => node.props.children === sourcesTexts.agree)).toBe(false);
      expect(tree.some((node) => text(node.props.children as ReactNode).includes(notice))).toBe(true);
      click(button(tree, generate));
      expect(confirmation(draw()).props.open).toBe(false);
      expect(button(tree, sourcesTexts.refreshCost).props.disabled).toBe(false);
      click(button(tree, sourcesTexts.refreshCost));
      expect(fixture.refreshQuote).toHaveBeenCalledTimes(1);
      expect(fixture.generate).not.toHaveBeenCalled();
      expect(fixture.start).not.toHaveBeenCalled();
      expect(fixture.next).not.toHaveBeenCalled();
      expect(fixture.session).toStrictEqual(before);
    } finally {
      restore();
    }
  });

  it('исполнитель без оплаты не наследует запрет по цене, отмена не запускает генерацию', () => {
    const restore = provider(false);
    try {
      fixture.session!.quote = { credits: 5, balance: 1, verdict: 'insufficient_balance' };
      const action = button(draw(), generate);
      expect(action.props.disabled).toBe(false);
      click(action);
      const dialog = confirmation(draw());
      expect(dialog.props.open).toBe(true);
      expect(nodes(dialog.props.children as ReactNode).find((node) => node.props.severity === 'info')?.props.children).toBe(
        sourcesTexts.confirmAccountGeneration({ provider: title })
      );
      (dialog.props.onClose as () => void)();
      expect(confirmation(draw()).props.open).toBe(false);
      expect(fixture.generate).not.toHaveBeenCalled();
    } finally {
      restore();
    }
  });

  it('референс явно показывает назначение, полный прямоугольный оригинал и принимает без обрезки', async () => {
    const restore = provider(false);
    try {
      fixture.session = { ...fixture.session!, status: 'ready', image: { path: '/tmp/wide.png', width: 1536, height: 1024 } };
      const onAccepted = vi.fn().mockResolvedValue(undefined);
      const onClose = vi.fn();
      const tree = draw({ target: 'Герой <&>', onAccepted, onClose });
      expect(tree.some((node) => node.props['aria-label'] === 'Квадратная область обложки')).toBe(false);
      expect(tree.some((node) => node.props.component === 'img' && node.props.alt === 'Герой <&>')).toBe(true);
      expect(tree.map((node) => text(node.props.children as ReactNode))).toContain('Изображение для: Герой <&>');
      expect(button(tree, 'Принять').props.disabled).toBe(false);
      click(button(tree, 'Принять'));
      const [apply] = fixture.accept.mock.calls[0] as [(result: { id: string; path: string; prompt: string; view?: 'side' }) => Promise<void>];
      expect(onClose).not.toHaveBeenCalled();
      await apply({ id: 'reference-session', path: '/tmp/wide.png', prompt: 'Герой', view: 'side' });
      expect(onAccepted).toHaveBeenCalledExactlyOnceWith({ id: 'reference-session', path: '/tmp/wide.png', prompt: 'Герой', view: 'side' });
      expect(onClose).toHaveBeenCalledTimes(1);
    } finally {
      restore();
    }
  });

  it('после отказа привязки показывает ошибку и разрешает повторить приёмку без новой генерации', async () => {
    const restore = provider(false);
    try {
      const failure = new Error('Не удалось привязать оригинал');
      const onAccepted = vi.fn().mockRejectedValueOnce(failure).mockResolvedValueOnce(undefined);
      const onClose = vi.fn();
      const result = { id: 'cover-session', path: '/tmp/full.png' };
      fixture.session = { ...fixture.session!, status: 'ready', image: { path: result.path, width: 1024, height: 1024 } };
      // Стенд подменяет только результат хука. Обе попытки проходят через кнопку окна.
      const accept = async () => {
        const tree = draw({ onAccepted, onClose });
        if (fixture.attachmentError) {
          expect(tree.some((node) => node.props.severity === 'error' && node.props.children === failure.message)).toBe(true);
          expect(button(tree, sourcesTexts.more).props).toMatchObject({ disabled: true, disabledReason: sourcesTexts.referenceAttachPending });
        }
        const action = button(tree, sourcesTexts.accept);
        expect(action.props.disabled).toBe(false);
        click(action);
        const [apply] = fixture.accept.mock.calls.at(-1)!;
        await apply(result);
      };
      await expect(accept()).rejects.toBe(failure);
      expect(onClose).not.toHaveBeenCalled();
      fixture.attachmentError = failure.message;
      await accept();
      expect(fixture.accept).toHaveBeenCalledTimes(2);
      expect(onAccepted.mock.calls).toEqual([[result], [result]]);
      expect(onClose).toHaveBeenCalledTimes(1);
      expect(fixture.next).not.toHaveBeenCalled();
      expect(fixture.generate).not.toHaveBeenCalled();
    } finally {
      restore();
    }
  });

  it('не открывает подтверждение референса до готовности конструктора контекста', () => {
    const restore = provider();
    try {
      fixture.contextReady = false;
      const tree = draw({ target: 'Новый герой' });
      expect(button(tree, paidLabel).props.disabled).toBe(true);
      click(button(tree, paidLabel));
      expect(confirmation(draw({ target: 'Новый герой' })).props.open).toBe(false);
      expect(fixture.generate).not.toHaveBeenCalled();
    } finally {
      restore();
    }
  });

  it('референс сохраняет отдельное подтверждение конкретного платного запроса', () => {
    const restore = provider();
    try {
      let tree = draw({ target: 'Новый герой' });
      expect(button(tree, paidLabel).props.disabled).toBe(false);
      expect(tree.map((node) => text(node.props.children as ReactNode))).toContain(sourcesTexts.requestSha({ sha: fixture.session!.requestSha! }));
      click(button(tree, paidLabel));
      expect(fixture.generate).not.toHaveBeenCalled();
      tree = draw({ target: 'Новый герой' });
      expect(confirmation(tree).props.open).toBe(true);
      expect(confirmation(tree).props.confirmDisabled).toBe(false);
      expect(confirmation(tree).props.confirmLabel).toBe(generate);
      expect(nodes(confirmation(tree).props.children as ReactNode).find((node) => node.props.label === sourcesTexts.confirmedPrompt)?.props.value).toBe(
        fixture.session!.prompt
      );
      (confirmation(tree).props.onConfirm as () => void)();
      (confirmation(tree).props.onConfirm as () => void)();
      expect(fixture.generate).toHaveBeenCalledExactlyOnceWith({ approvalToken: 'approval-one', promptConfirmed: true });
    } finally {
      restore();
    }
  });
});
