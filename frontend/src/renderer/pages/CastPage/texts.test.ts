/** У фраз проверяем содержание, в разметке кастинга — выбор сообщения и доступность каждого действия. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { castTexts } from '@shared/texts/cast';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { LinkedText } from '../../components/LinkedText';
import { CastPropertyAddForm } from './components/CastPropertyAddForm';
import { CastToolbar } from './components/CastToolbar';
import { CastEmptyState } from './components/CastEmptyState';
import { buttonHint } from '../../components/buttonHint';

const removal =
  'Свойство исчезнет из словаря типа «Персонаж»: в редакторах состояния пропадут его подпись, подсказка, варианты и пункт проверки. Уже записанные значения в начальном состоянии сущностей и изменениях состояния планов не удаляются и останутся под кодом pose как свои свойства без подписи.';

describe('целые фразы кастинга', () => {
  it.each([
    [0, '0', ''],
    [1, '1', ' Сейчас значение записано в начальном состоянии у 1 сущности этого типа.'],
    [2, '2', ' Сейчас значение записано в начальном состоянии у 2 сущностей этого типа.'],
    [5, '5', ' Сейчас значение записано в начальном состоянии у 5 сущностей этого типа.'],
    [11, '11', ' Сейчас значение записано в начальном состоянии у 11 сущностей этого типа.'],
    [21, '21', ' Сейчас значение записано в начальном состоянии у 21 сущности этого типа.'],
    [-2, '-2', ' Сейчас значение записано в начальном состоянии у -2 сущностей этого типа.'],
    [1.5, '1.5', ' Сейчас значение записано в начальном состоянии у 1.5 сущностей этого типа.']
  ] as const)('сохраняет грамматику количества %s', (count, written, suffix) => {
    expect(castTexts.removePropertyDescription({ kind: 'Персонаж', key: 'pose', usage: count })).toBe(removal + suffix);
    expect(castTexts.stateCount({ count })).toBe(`состояние: ${written}`);
    expect(castTexts.valuesCount({ count })).toBe(`вариантов: ${written}`);
    expect(castTexts.dictionaryCount({ kind: 'Персонаж', count })).toBe(`Персонаж · ${written}`);
  });

  // Для повреждённого файла важно само указание восстановить копию и открыть страницу заново.
  it('сохраняет инструкцию по восстановлению кастинга', () => {
    expect(castTexts.unreadable).toBe('Повреждённый файл сохранён. Восстановите plan/cast.json из копии и заново откройте страницу.');
  });

  it('сохраняет имена, кавычки и маркеры', () => {
    expect(castTexts.removeImage({ name: 'C:\\Клип\\«А» <img>&.png' })).toBe('Убрать изображение «C:\\Клип\\«А» <img>&.png»');
    expect(castTexts.removeEntity({ name: '«Герой» <script>&' })).toBe('Удалить сущность ««Герой» <script>&»');
    expect(castTexts.movePropertyUp({ name: 'Опора «А»' })).toBe('Поднять свойство «Опора «А»»');
    expect(castTexts.movePropertyDown({ name: 'Опора «А»' })).toBe('Опустить свойство «Опора «А»»');
    expect(castTexts.collapseProperty({ name: 'Опора «А»' })).toBe('Свернуть свойство «Опора «А»»');
    expect(castTexts.editProperty({ name: 'Опора «А»' })).toBe('Изменить свойство «Опора «А»»');
    expect(castTexts.removeProperty({ name: 'Опора «А»' })).toBe('Удалить свойство «Опора «А»»');
    expect(castTexts.checklistHelp).toBe(
      'Пункт «что сверить» во врезке непрерывности: {value} заменяется значением состояния; поддерживаются преобразования и строковое форматирование value. Буквальные скобки пишите как {{ и }}; другие имена подстановок недопустимы. Без подстановки пункт выйдет без значения. Пусто — пункта нет. Шаблон проверяется при сохранении.'
    );
    expect(castTexts.noDictionary({ kind: 'Новый тип' })).toBe('Новый тип · нет словаря');
  });
});

// Подсказка соседнего действия и скрытые стили не должны маскировать неверное состояние кнопки.
const visible = (html: string) => html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<[^>]*>/g, '');

function expectAction(html: string, label: string, reason: string | null) {
  const buttons = (html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? []).filter((button) => visible(button) === renderToStaticMarkup(label));
  expect(buttons, label).toHaveLength(1);
  const tag = buttons[0].split('>')[0];
  expect(tag.includes('disabled=""')).toBe(reason !== null);
  if (reason !== null) expect(tag).toContain(`title="${renderToStaticMarkup(buttonHint(undefined, reason))}"`);
  else expect(tag).not.toContain('title="');
}

describe('текст форм кастинга', () => {
  it.each([true, false])('выбирает сообщение по результату чтения (ошибка — %s)', (hasReadProblem) => {
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(CastEmptyState, { hasReadProblem })));
    expect(visible(html)).toBe(renderToStaticMarkup(hasReadProblem ? castTexts.unreadable : castTexts.empty));
    if (hasReadProblem) {
      expect(visible(html)).toContain('plan/cast.json');
      expect(html).not.toContain('href="/project/scenario"');
    } else {
      expect(html).toContain('href="/project/scenario"');
    }
  });

  it('показывает подписи и примеры полей и объясняет запрет добавления без кода', () => {
    const html = renderToStaticMarkup(createElement(CastPropertyAddForm, { existingKeys: [], onAdd: vi.fn() }));
    for (const [label, example] of [
      [castTexts.newPropertyCode, castTexts.propertyCodePlaceholder],
      [commonTexts.label, castTexts.propertyLabelPlaceholder]
    ]) {
      const field = (html.match(/<label\b[^>]*>[\s\S]*?<\/label>/g) ?? []).find((item) => visible(item).startsWith(renderToStaticMarkup(label)));
      const id = field?.match(/for="([^"]+)"/)?.[1];
      expect(id).toBeTruthy();
      const input = html.match(/<input\b[^>]*>/g)?.find((item) => item.includes(`id="${id}"`));
      expect(input).toContain('required=""');
      expect(input).toContain(`placeholder="${renderToStaticMarkup(example)}"`);
    }
    expect(visible(html)).toContain(renderToStaticMarkup(castTexts.newPropertyCodeHint));
    expectAction(html, castTexts.addProperty, castTexts.propertyCodeRequired);
  });

  const problem = 'Check <pose> & label';
  const pending = commonTexts.operationPending;
  const unchanged = commonTexts.noChangesToSave;
  it.each([
    { title: 'нет исходников', hasManifest: false, hasCast: false, dirty: false, busy: false, error: null, init: castTexts.sourcesRequired, save: unchanged },
    { title: 'первый запуск', hasManifest: true, hasCast: false, dirty: false, busy: false, error: null, init: null, save: unchanged },
    { title: 'можно дополнить', hasManifest: true, hasCast: true, dirty: false, busy: false, error: null, init: null, save: unchanged },
    { title: 'есть правки', hasManifest: true, hasCast: true, dirty: true, busy: false, error: null, init: castTexts.saveFirst, save: null },
    { title: 'ошибка словаря', hasManifest: true, hasCast: true, dirty: true, busy: false, error: problem, init: castTexts.saveFirst, save: problem },
    { title: 'идёт операция', hasManifest: true, hasCast: true, dirty: true, busy: true, error: null, init: pending, save: pending }
  ])('панель кастинга — $title', ({ hasManifest, hasCast, dirty, busy, error, init, save }) => {
    const html = renderToStaticMarkup(
      createElement(CastToolbar, { busy, dirty, saveBlockedReason: error, hasManifest, hasCast, onInit: vi.fn(), onSave: vi.fn() })
    );
    expect(visible(html)).toContain(renderToStaticMarkup(navigationTexts.pages.cast));
    expectAction(html, hasCast ? castTexts.supplement : castTexts.create, init);
    expectAction(html, commonTexts.save, save);
  });

  it('оставляет исходники и сценарий ссылками на их страницы', () => {
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(LinkedText, { text: castTexts.empty })));
    expect(html).toContain('href="/project/scenario"');
    const sources = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(LinkedText, { text: castTexts.sourcesMissing })));
    expect(sources).toContain('href="/project/sources"');
    expect(visible(sources)).toBe('Исходников ещё нет: загрузите референсы на странице «Исходники», затем создайте кастинг.');
  });
});
