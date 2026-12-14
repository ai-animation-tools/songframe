/** Выключенная по условию кнопка объясняет причину в подсказке, кнопка-иконка всегда называет назначение. */
import { createElement, type ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { commonTexts } from '@shared/texts/common';
import { ActionButton } from './ActionButton';
import { ActionIconButton } from './ActionIconButton';
import { buttonHint } from './buttonHint';

// Emotion выводит стили перед разметкой; для проверки структуры они не нужны.
const render = (element: ReactElement): string => renderToStaticMarkup(element).replace(/<style[^>]*>.*?<\/style>/g, '');
const disabled = (html: string): boolean => /<button[^>]*disabled=""/.test(html);

describe('ActionButton', () => {
  it('показывает назначение и причину в подсказке выключенной кнопки и делает обёртку фокусируемой', () => {
    const purpose = 'Сохранить сценарий';
    const reason = 'Нет изменений для сохранения.';
    const hint = commonTexts.unavailable({ purpose, reason });
    const html = render(createElement(ActionButton, { title: purpose + '.', disabled: true, disabledReason: reason }, 'Сохранить'));
    expect(disabled(html)).toBe(true);
    expect(html).toContain(`title="${hint}"`);
    expect(html).toMatch(/^<span[^>]*tabindex="0"/);
    expect(html.split('>')[0]).toContain(`aria-label="${hint}"`);
  });

  it('без назначения показывает только причину', () => {
    const reason = 'Сначала выберите план.';
    const html = render(createElement(ActionButton, { disabled: true, disabledReason: reason }, 'Открыть'));
    expect(disabled(html)).toBe(true);
    expect(html).toContain(`title="${reason}"`);
    expect(html).toMatch(/^<span/);
  });

  it('у доступной кнопки не показывает причину и не добавляет обёртку', () => {
    const title = 'Сохранить';
    const reason = 'Нет изменений для сохранения.';
    const html = render(createElement(ActionButton, { title, disabledReason: reason }, title));
    expect(disabled(html)).toBe(false);
    expect(html).toMatch(/^<button/);
    expect(html).toContain(`title="${title}"`);
    expect(html).not.toContain(reason);
  });

  it('выключенная кнопка без причины остаётся без обёртки', () => {
    const html = render(createElement(ActionButton, { disabled: true }, 'Сохранить'));
    expect(disabled(html)).toBe(true);
    expect(html).toMatch(/^<button/);
  });
});

describe('ActionIconButton', () => {
  it('сохраняет доступное имя доступной кнопки', () => {
    const html = render(createElement(ActionIconButton, { 'aria-label': 'Удалить кадр' }, 'x'));
    expect(html).toMatch(/^<button[^>]*aria-label="Удалить кадр"/);
    expect(disabled(html)).toBe(false);
  });

  it('у выключенной кнопки показывает назначение и причину, не меняя доступного имени кнопки', () => {
    const purpose = 'Удалить кадр';
    const reason = 'Дождитесь завершения текущей операции.';
    const html = render(createElement(ActionIconButton, { 'aria-label': purpose, disabled: true, disabledReason: reason }, 'x'));
    expect(disabled(html)).toBe(true);
    expect(html).toMatch(/^<span[^>]*tabindex="0"/);
    expect(html.split('>')[0]).toContain(`aria-label="${commonTexts.unavailable({ purpose, reason })}"`);
    expect(html).toMatch(/<button[^>]*aria-label="Удалить кадр"/);
  });

  it('выключенная без причины кнопка всё равно называет назначение, но не берёт фокус', () => {
    const html = render(createElement(ActionIconButton, { 'aria-label': 'Вперёд', title: 'Следующий план', disabled: true }, 'x'));
    expect(html).toMatch(/^<span[^>]*aria-label="Следующий план"/);
    expect(html).not.toContain('tabindex="0"');
  });
});

it('buttonHint сохраняет назначение и оформляет причину отдельным предложением', () => {
  const purpose = 'Сохранить';
  const reason = 'Нет изменений.';
  const hint = buttonHint(purpose + '.', '  нет изменений  ');
  expect(hint).toBe(commonTexts.unavailable({ purpose, reason }));
  expect(hint).toContain(purpose);
  expect(hint).toContain(reason);
  expect(buttonHint(undefined, reason)).toBe(reason);
  expect(buttonHint(purpose, null)).toBe(purpose);
});
