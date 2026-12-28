/** Замечание сопровождает только возврат: остальные ответы доступны без заполнения поля. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { productionTexts } from '@shared/texts/production';
import { button } from '../../../testing/productionButtons';
import { PackageDecision } from './PackageDecision';

vi.mock('../../../state', () => ({
  useApp: () => ({
    aiAccess: {
      agent: { selected: true, available: true, provider: 'codex', message: '' },
      image: { selected: true, available: true, provider: 'test', message: '' },
      video: { selected: true, available: true, provider: 'test', message: '' }
    }
  })
}));

function render(overrides: Partial<Parameters<typeof PackageDecision>[0]> = {}): string {
  return renderToStaticMarkup(
    createElement(PackageDecision, {
      pending: { stage: 'request_choice', question: 'Что сделать с запросом?', options: ['send', 'park', 'revise'] },
      aiKind: 'video',
      note: '',
      setNote: vi.fn(),
      busy: false,
      onDecide: vi.fn(),
      ...overrides
    })
  );
}

const labels = productionTexts.verdictLabels;
const texts = productionTexts.packageDecision;

describe('Замечание при согласовании пакета', () => {
  it('без замечания прячет поле: его открывает «Доработать»', () => {
    const html = render();
    expect(html).not.toContain('<textarea');
    expect(button(html, labels.revise)).not.toContain('disabled=""');
    expect(button(html, labels.send)).not.toContain('disabled=""');
  });

  it('показывает многострочное поле с доступными подписью и пояснением', () => {
    const html = render({ note: 'Заменить свет' });
    const fieldId = html.match(/<label[^>]*for="([^"]+)"[^>]*>Что нужно исправить<\/label>/)?.[1];
    expect(fieldId).toBeTruthy();
    const textarea = html.match(new RegExp(`<textarea[^>]*id="${fieldId}"[^>]*>`))?.[0];
    expect(textarea).toBeTruthy();
    expect(textarea).toContain(`aria-describedby="${fieldId}-helper-text"`);
    expect(html).toContain(`id="${fieldId}-helper-text"`);
    expect(html).toContain('агент начнёт доработку сразу после нажатия кнопки');
    expect(textarea).toContain('заменить последнюю опору');
  });

  it('разрешает возврат с замечанием и сохраняет многострочный текст', () => {
    const note = 'Уточнить действие героя.\nСохранить направление движения камеры.';
    const html = render({ note });
    expect(button(html, labels.revise)).not.toContain('disabled=""');
    expect(html).toContain(note);
  });

  it('во время операции блокирует все ответы, сохраняя замечание', () => {
    const html = render({ busy: true, note: 'Сохранить одежду героя.' });
    for (const label of [labels.send, labels.park, labels.revise]) {
      expect(button(html, label)).toContain('disabled=""');
    }
    expect(html).toContain('Сохранить одежду героя.');
  });

  it('пока введено замечание к промпту, принятие недоступно, доработка и проба не блокируются', () => {
    const note = 'Заменить свет';
    const pending = { stage: 'prompt_review', question: '?', options: ['approve', 'revise'] };
    const html = render({ note, pending });
    expect(html).not.toContain('внешн');
    expect(html).toContain(productionTexts.revisionExamples.prompt_review);
    expect(html).not.toContain(productionTexts.revisionExamples.description_review);
    expect(html).toContain(note);
    const approve = button(html, labels.approve);
    expect(approve).toContain('disabled=""');
    expect(approve).toContain(texts.noteFilled);
    expect(button(html, labels.revise)).not.toContain('disabled=""');
    expect(button(render({ pending, note: '  ' }), labels.approve)).not.toContain('disabled=""');
    const result = render({ note, pending: { stage: 'downloaded', question: '?', options: ['accept', 'review', 'revise'] } });
    expect(button(result, labels.accept)).toContain('disabled=""');
    expect(button(result, labels.review)).not.toContain('disabled=""');
  });

  it('не просит замечание, если возврата нет среди ответов', () => {
    const html = render({ pending: { stage: 'downloaded', question: 'Принять результат?', options: ['accept', 'retry'] } });
    expect(html).not.toContain('<textarea');
    expect(html).not.toContain('Что нужно исправить');
    expect(button(html, 'Принять')).not.toContain('disabled=""');
    expect(button(html, 'Сгенерировать заново')).not.toContain('disabled=""');
  });

  it('объясняет последствия каждого ответа подсказкой кнопки', () => {
    const html = render({ pending: { stage: 'downloaded', question: 'Принять результат?', options: ['accept', 'retry', 'review', 'revise'] } });
    expect(button(html, 'Собрать пробу стыков')).toContain('Открывает «Монтаж пробы» с соседними планами');
    expect(button(html, 'Принять')).toContain('Переносит результат в assets');
    expect(button(html, 'Сгенерировать заново')).toContain('title="Готовит новую попытку');
  });

  it('решение о результате: «Принять» отдельно, «Что не так?» — три варианта с последствием, проба стыков не среди ответов', () => {
    const html = render({
      // Попытка спрошена прежней формулировкой: показывается текущий вопрос результата.
      pending: { stage: 'downloaded', question: 'Принять результат, исправить или собрать пробу?', options: ['accept', 'retry', 'revise'] },
      result: { inputs: 'references', onEdit: vi.fn(), editReason: null }
    });
    expect(html).toContain('Что делаем с результатом?');
    expect(html).not.toContain('Принять результат, исправить или собрать пробу?');
    expect(html).toContain('Что не так?');
    expect(button(html, 'Принять')).toContain('MuiButton-contained');
    expect(button(html, 'Исправить деталь')).not.toContain('disabled=""');
    expect(button(html, 'Сгенерировать заново')).not.toContain('disabled=""');
    expect(button(html, 'Переписать постановку')).not.toContain('disabled=""');
    expect(html).toContain('Сервис изменит в этом видео только то, что вы назовёте');
    // У попытки по референсам повтор берёт те же картинки, а не опоры.
    expect(html).toContain('Тот же запрос ещё раз: те же картинки и видеопромпт');
    expect(html).not.toContain('те же опоры');
    expect(html).toContain('видео создаётся с нуля');
    expect(html).not.toContain('Собрать пробу стыков');
  });

  it('показывает последний отказ сервиса и неизвестный срок, разрешает открыть заказ, пока не введено замечание', () => {
    const pending = { stage: 'downloaded', question: '?', options: ['retry', 'revise'] };
    const draft = { problem: 'Истёк срок заказа.', onPrepare: vi.fn() };
    const result = { inputs: 'frames' as const, draft };
    const html = render({ pending, result });
    expect(html).toContain(draft.problem);
    expect(html).toContain('Сервис не указал срок заказа финала.');
    expect(button(html, 'Заказать финал 1080p')).not.toContain('disabled=""');
    const note = render({ pending, result, note: 'Изменить план' });
    expect(button(note, 'Заказать финал 1080p')).toContain('disabled=""');
    expect(note).not.toContain('Исправить деталь');
    const unavailable = render({ pending, result: { ...result, draft: { ...draft, disabledReason: 'Нет номера заказа.' } } });
    expect(button(unavailable, 'Заказать финал 1080p')).toContain('disabled=""');
    expect(unavailable).toContain('Нет номера заказа.');
    expect(button(unavailable, 'Сгенерировать заново')).not.toContain('disabled=""');
  });

  it('недоступная правка в решении о результате выключена с причиной, а не скрыта', () => {
    const reason = 'Правка видео недоступна: провайдер видео проекта не правит готовые ролики.';
    const html = render({
      pending: { stage: 'downloaded', question: 'Что делаем с результатом?', options: ['accept', 'retry', 'revise'] },
      result: { inputs: 'frames', onEdit: vi.fn(), editReason: reason }
    });
    expect(button(html, 'Исправить деталь')).toContain('disabled=""');
    expect(html).toContain(reason);
    expect(html).toContain('те же опоры и видеопромпт');
  });

  it('для вопроса об опоре показывает её код, обязательное замечание и охват «для следующих» по умолчанию', () => {
    const empty = render({ pending: { stage: 'keyframes_review', question: 'Утвердить опору K02?', options: ['approve', 'revise'], frame: 'K02' } });
    expect(button(empty, 'Доработать K02')).not.toContain('disabled=""');
    const html = render({
      note: 'Сохранить одежду',
      pending: { stage: 'keyframes_review', question: 'Утвердить опору K02?', options: ['approve', 'revise'], frame: 'K02' }
    });
    expect(html).toContain('Опора K02');
    expect(html).toContain('Что исправить в опоре K02');
    expect(html).toContain('Учесть и для следующих опор');
    expect(html).toMatch(/<input[^>]*type="checkbox"[^>]*checked=""/);
    expect(button(html, 'Утвердить K02')).toContain('disabled=""');
    expect(button(empty, 'Утвердить K02')).not.toContain('disabled=""');
    expect(html).not.toContain('Запустить доработку с агентом');
  });
});
