/** Решение о применении зависит от статуса и материалов. Отказ агента и ошибка проверки требуют разных объяснений. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ProductionProposal } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { workflowProposal } from '../../../testing/productionWorkflowStories';
import * as actions from '../../../components/ActionButton';
import * as destructive from '../../../components/DestructiveButton';
import { BUSY_REASON, PRODUCTION_PROPOSAL_LABELS } from '../constants';
import { button, findButton } from '../../../testing/productionButtons';
import { ProductionProposalPreview } from './ProductionProposalPreview';

const texts = productionTexts.productionProposalPreview;
const proposal = workflowProposal('prompt', {
  before: 'Старый промпт',
  after: { schemaVersion: 1, stage: 'prompt', prompt: 'Новый промпт' }
});
const onApply = vi.fn();
const onDiscard = vi.fn();
function render(value: ProductionProposal, busy = false): string {
  const html = renderToStaticMarkup(createElement(ProductionProposalPreview, { proposal: value, busy, onApply, onDiscard }));
  expect(onApply).not.toHaveBeenCalled();
  expect(onDiscard).not.toHaveBeenCalled();
  return html;
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe('Просмотр предложения производства', () => {
  it('показывает обе версии и применяет предложение только по нажатию', () => {
    const action = vi.spyOn(actions, 'ActionButton');
    const html = render(proposal);
    expect(html).toContain(proposal.before);
    expect(html).toContain('Новый промпт');
    expect(html).toContain(texts.notice({ stale: false, status: PRODUCTION_PROPOSAL_LABELS.ready, stage: 'prompt' }));
    expect(html).toContain('«Принять» сразу утверждает видеопромпт.');
    expect(button(html, texts.apply)).not.toContain('disabled=""');
    action.mock.calls.find(([props]) => props.children === texts.apply)![0].onClick!({} as never);
    expect(onApply).toHaveBeenCalledOnce();
    expect(onDiscard).not.toHaveBeenCalled();
  });

  it.each([
    [{ stale: true, message: 'Прежний ответ' }, texts.staleReason],
    [{ status: 'invalid' }, texts.invalidReason],
    [{ status: 'failed' }, texts.invalidReason],
    [{ status: 'interrupted' }, texts.invalidReason],
    [{ status: 'cancelled' }, texts.invalidReason],
    [{ after: null }, texts.emptyReason]
  ] as const)('объясняет запрет применения и разрешает отклонение при %j', (change, reason) => {
    const discard = vi.spyOn(destructive, 'DestructiveButton');
    const value = { ...proposal, ...change };
    const html = render(value);
    const apply = button(html, texts.apply);
    expect(apply).toContain('disabled=""');
    expect(apply).toContain(reason);
    expect(button(html, texts.discard)).not.toContain('disabled=""');
    if (value.stale) {
      expect(html).toContain(texts.notice({ stale: true, status: PRODUCTION_PROPOSAL_LABELS.ready }));
      expect(html).not.toContain(value.message);
      expect(html).toContain('MuiAlert-standardWarning');
    }
    discard.mock.lastCall![0].onConfirm();
    expect(onDiscard).toHaveBeenCalledOnce();
    expect(onApply).not.toHaveBeenCalled();
  });

  it('при занятости блокирует оба действия', () => {
    const html = render(proposal, true);
    for (const label of [texts.apply, texts.discard]) {
      expect(button(html, label)).toContain('disabled=""');
      expect(button(html, label)).toContain(BUSY_REASON);
    }
  });

  it.each(['running', 'applied'] as const)('скрывает решения при %s', (status) => {
    const html = render({ ...proposal, status, after: null });
    expect(findButton(html, texts.apply)).toBeUndefined();
    expect(findButton(html, texts.discard)).toBeUndefined();
    if (status === 'running') expect(html).toContain(texts.pending);
  });

  it('показывает описание структурно: опоры с ролями и временем, а не JSON', () => {
    const html = render({
      ...proposal,
      stage: 'description',
      before: '',
      after: {
        schemaVersion: 1,
        stage: 'description',
        description: 'Средний план в салоне джипа.',
        requestSeconds: 4,
        keyframes: [
          { id: 'K01', role: 'first', timeSeconds: 0, prompt: 'Олег за рулём, мотор дрожит.', referencePaths: ['source/heroes/oleg.png'] },
          { id: 'K02', role: 'last', timeSeconds: 4, prompt: 'Стрелки упали, лампы горят.', referencePaths: [] }
        ]
      }
    });
    expect(html).toContain(texts.firstDescription);
    expect(html).toContain(productionTexts.inputRoles.first);
    expect(html).toContain(productionTexts.inputRoles.last);
    expect(html).toContain(texts.time({ timeSeconds: 4 }));
    expect(html).toContain(texts.references({ filenames: 'oleg.png' }));
    expect(html).not.toContain('&quot;requestSeconds&quot;');
    expect(html).toContain(texts.current);
    expect(html).toContain(texts.proposed);
  });

  it.each([false, true])('отделяет отказ агента от ошибки проверки, список противоречий — %s', (withProblems) => {
    const message = 'Причина от сервиса <&>';
    const agentText = 'Уточните эмоцию в M59 <&>';
    const conflict = 'В начале кадра темно';
    const html = render(
      workflowProposal('description', {
        status: 'invalid',
        before: '',
        after: null,
        refused: true,
        message,
        agentText,
        problems: withProblems ? [{ field: 'action', conflict }] : undefined
      })
    );
    expect(html).toContain('MuiAlert-standardWarning');
    expect(html).toContain(renderToStaticMarkup(message));
    expect(html).toContain(texts.refused);
    expect(html).toContain(texts.refusalReason);
    expect(html).toContain(renderToStaticMarkup(agentText));
    expect(html).toContain(texts.refusedHint);
    if (withProblems) expect(html).toContain(conflict);
    for (const label of [texts.validationReason, texts.agentAnswer, texts.pending]) expect(html).not.toContain(label);
    expect(button(html, texts.apply)).toContain('disabled=""');
    expect(button(html, texts.discard)).not.toContain('disabled=""');
  });

  it('показывает исходный ответ и причину в разделе проверки, когда агент не отказался', () => {
    const message = 'Не хватает опор <&>';
    const agentText = 'Для M01 повторить кадр M13 <&>';
    const html = render(workflowProposal('description', { status: 'invalid', before: '', after: null, message, agentText }));
    expect(html).toContain('MuiAlert-standardWarning');
    expect(html).toContain(texts.noProposal);
    expect(html).toContain(texts.agentAnswer);
    expect(html).toContain(renderToStaticMarkup(agentText));
    // Причина есть и в верхнем предупреждении. Здесь важен текст под заголовком проверки.
    expect(html).toContain(texts.validationReason);
    expect(html.split(texts.validationReason)[1]).toContain(renderToStaticMarkup(message));
    for (const label of [texts.pending, texts.refusalReason, texts.refusedHint]) expect(html).not.toContain(label);
    expect(button(html, texts.apply)).toContain('disabled=""');
  });

  it('инструкции сохраняют отдельное решение по опорам и путь к замечанию после отказа', () => {
    expect(texts.notice({ stale: false, status: PRODUCTION_PROPOSAL_LABELS.ready, stage: 'frames' })).toContain('После применения выберите опору отдельно.');
    expect(texts.notice({ stale: false, status: PRODUCTION_PROPOSAL_LABELS.ready, stage: 'description' })).toContain('«Принять» сразу утверждает описание.');
    expect(texts.refusedHint).toContain('отклоните предложение: сохранённое замечание откроется на шаге');
  });
});
