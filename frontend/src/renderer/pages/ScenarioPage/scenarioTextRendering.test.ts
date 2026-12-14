import { createElement, type ComponentProps, type ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { scenarioTexts } from '@shared/texts/scenario';
import { commonTexts } from '@shared/texts/common';
import * as confirmation from '../../components/ConfirmationDialog';
import { scenarioSaveShots } from '../../testing/scenarioSaveStories';
import { buttonHint } from '../../components/buttonHint';
import { linkSegments } from '../../components/linkTargets';
import { LinkedText } from '../../components/LinkedText';
import { BriefChecklist } from './components/BriefChecklist';
import { BriefComparisonTable } from './components/BriefComparisonTable';
import { BriefSourceLink } from './components/BriefSourceLink';
import { ScenarioComparison } from './components/ScenarioComparison';
import { SceneShotEditor } from './components/SceneShotEditor';
import { ScenesSaveDialog } from '../../components/ScenesSaveDialog';
import { ScenarioDraftConflictDialog } from './components/ScenarioDraftConflictDialog';
import { ScenarioScenesComparison } from './components/ScenarioScenesComparison';
import { ScenarioCastComparison } from './components/ScenarioCastComparison';
import { ScenarioTreatmentComparison } from './components/ScenarioTreatmentComparison';
import type { SceneShot, ScenesFile } from '@shared/types';

// CSS не относится к видимой фразе; декодирование оставляет пробелы между соседними JSX-узлами для проверки дословности.
function text(html: string): string {
  return html
    .replace(/<style\b[^>]*>[\s\S]*?<\/style>/g, '')
    .replace(/<[^>]*>/g, '')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&');
}
function render(element: ReactElement): string {
  return renderToStaticMarkup(createElement(MemoryRouter, { initialEntries: ['/project/scenario'] }, element));
}
const noop = (): void => undefined;

const shot: SceneShot = {
  id: 'M01',
  sequence: 'intro',
  start_frame: 0,
  end_frame_exclusive: 30,
  original: '',
  camera: '',
  action: '',
  continuity: '',
  references: [],
  lipsync: false,
  card: { primary_reference: '' },
  state_from: null,
  state_changes: {}
};
const scenes: ScenesFile = {
  schema_version: 1,
  fps: 30,
  audio: { path: '', end_seconds: '' },
  visual_direction: '',
  logline: '',
  sequences: [],
  references: {},
  scenes: [shot]
};

describe('Видимые тексты и границы JSX сценария', () => {
  it.each([
    { busy: false, saveBlockedReason: undefined },
    { busy: false, saveBlockedReason: scenarioTexts.drafts.applyNeedsSaved },
    { busy: true, saveBlockedReason: undefined }
  ])('различает сохранение, явный сброс и возврат при конфликте %j', ({ busy, saveBlockedReason }) => {
    const onResolve = vi.fn();
    const onClose = vi.fn();
    const dialog = ScenarioDraftConflictDialog({ open: true, busy, saveBlockedReason, onResolve, onClose });
    const props = dialog.props as ComponentProps<typeof confirmation.ConfirmationDialog>;
    const discard = props.extraActions as ReactElement<{ children: string; disabled: boolean; onClick(): void }>;
    const { drafts } = scenarioTexts;
    expect(dialog.type).toBe(confirmation.ConfirmationDialog);
    expect(text(render(props.children as ReactElement))).toBe(drafts.changed + (saveBlockedReason ?? drafts.resolveBeforeAgent));
    expect(props).toMatchObject({
      open: true,
      title: commonTexts.unsavedChanges,
      confirmLabel: drafts.saveAndContinue,
      cancelLabel: drafts.returnToEditor,
      confirmDisabled: busy || !!saveBlockedReason,
      cancelDisabled: busy,
      closeDisabled: busy
    });
    expect(discard.props).toMatchObject({ children: drafts.discardAndContinue, disabled: busy });
    if (busy || saveBlockedReason) expect(props.confirmDisabledReason).toBe(saveBlockedReason ?? drafts.waitSaving);
    expect(onClose).not.toHaveBeenCalled();
    expect(onResolve).not.toHaveBeenCalled();
    if (busy) return;

    props.onClose();
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onResolve).not.toHaveBeenCalled();
    if (!saveBlockedReason) {
      props.onConfirm();
      expect(onResolve.mock.calls).toEqual([['save']]);
      onResolve.mockClear();
    }
    discard.props.onClick();
    expect(onResolve.mock.calls).toEqual([['discard']]);
  });

  it('сравнивает отсутствующие файлы без чтения null before/after', () => {
    expect(text(render(createElement(ScenarioCastComparison, { before: null, after: null })))).toBe(
      'КастингСущностей нет.Словарь свойствбез измененийПолеСейчас в проектеПредложениеСвойства по типам——'
    );
    expect(text(render(createElement(ScenarioTreatmentComparison, { before: null, after: null })))).toBe(
      'Части сценарияЛоглайнбез измененийПолеСейчас в проектеПредложениеО чём клип——'
    );
    expect(text(render(createElement(ScenarioScenesComparison, { before: null, after: null, selectedIds: [], changedIds: [] })))).toBe(
      'ПланыОбщие правила и шкалабез измененийПолеСейчас в проектеПредложениеВизуальные правила——Части——Референсы——Аудио——Частота кадров——'
    );
  });

  it('сохраняет общий пункт, пробелы маркеров фаз и безопасный вывод', () => {
    const html = render(createElement(BriefChecklist, { before: ['Одинаково', '<script>& первый'], after: ['Одинаково', 'Итог "последний"'] }));
    expect(text(html)).toBe('Что сверить в опорах и результатеОдинаково<script>& первый · первый кадрИтог "последний" · последний кадр');
    expect(html).toContain('&lt;script&gt;&amp; первый');
    expect(html).not.toContain('<script>');
    expect(render(createElement(BriefChecklist, { before: [], after: [] }))).toBe('');
  });

  it('показывает неизменённый JSON зависимого плана вне выбранных целей по оценке Go', () => {
    const dependent = { ...shot, id: 'M02', state_from: 'M01' };
    const omitted = { ...shot, id: 'M03' };
    const before = { ...scenes, scenes: [shot, dependent, omitted] };
    const after = { ...before, scenes: [{ ...shot, state_changes: { after: { hero: { coat: 'мокрая' } } } }, dependent, omitted] };
    const rendered = text(render(createElement(ScenarioScenesComparison, { before, after, selectedIds: ['M01'], changedIds: ['M01', 'M02'] })));
    // Источником списка служат отпечатки API: собственные поля зависимого плана могут совпадать целиком.
    expect(rendered).toContain(scenarioTexts.comparison.shotTitle({ id: 'M02', changed: true }) + scenarioTexts.comparison.unchanged);
    expect(rendered).not.toContain(scenarioTexts.comparison.shotTitle({ id: 'M03', changed: false }));
    expect(after.scenes[1]).toEqual(before.scenes[1]);
  });

  it('сохраняет в сравнении общие правила и удалённый план из объединения before/after', () => {
    const before = { ...scenes, visual_direction: 'Тёплый свет', scenes: [shot, { ...shot, id: 'M02', action: 'План исчезнет' }] };
    const after = { ...scenes, visual_direction: 'Холодный свет' };
    const html = render(createElement(ScenarioScenesComparison, { before, after, selectedIds: ['M01'], changedIds: ['M01', 'M02'] }));
    const rendered = text(html);
    expect(rendered).toContain(scenarioTexts.comparison.globalRules);
    expect(rendered).toContain(before.visual_direction + after.visual_direction);
    expect(rendered).toContain(scenarioTexts.comparison.shotTitle({ id: 'M02', changed: true }));
    // Удалённое действие должно остаться в колонке текущего проекта, в предложении его уже нет.
    const rows = html.match(/<tr\b[^>]*>[\s\S]*?<\/tr>/g) ?? [];
    const removed = rows.find((row) => text(row).includes(before.scenes[1].action));
    expect(removed?.match(/<td\b[^>]*>[\s\S]*?<\/td>/g)?.map(text)).toEqual([
      scenarioTexts.fields.action + scenarioTexts.comparison.changed,
      before.scenes[1].action,
      '—'
    ]);
  });

  it('сохраняет заголовки кадров и полный счётчик скрытых свойств', () => {
    const html = render(
      createElement(BriefComparisonTable, {
        entities: [
          {
            id: 'hero',
            name: '<Олег & друг>',
            changes: 0,
            rows: [{ key: 'mood', label: 'Настроение', change: 'same', before: { value: 'Спокоен', source: null }, after: { value: 'Спокоен', source: null } }]
          }
        ],
        shot: 'M<&>',
        onlyChanges: true,
        leaveReason: null,
        onOpenShotState: noop
      })
    );
    expect(text(html)).toBe('СвойствоПервый кадр M<&>Последний кадр M<&><Олег & друг>без изменений за план · скрыто без изменений: 1 свойство');
    expect(html).toContain('&lt;Олег &amp; друг&gt;');
  });

  it.each([
    [[], 'без изменений'],
    [[{ label: 'Камера', before: 'А', after: 'Б' }], 'изменено: Камера'],
    [
      [
        { label: 'Камера', before: 'А', after: 'Б' },
        { label: 'Действие', before: 'А', after: 'Б' }
      ],
      'изменено полей: 2'
    ]
  ])('не читает несуществующее изменённое поле и сохраняет подпись %j', (fields, expected) => {
    const html = render(createElement(ScenarioComparison, { title: 'Сравнение', fields }));
    expect(text(html)).toContain('Сравнение' + expected);
    expect(text(html)).toContain('ПолеСейчас в проектеПредложение');
  });

  it.each([
    [{ kind: 'cast' }, 'Кастинг', 'Открыть начальное состояние «Герой <&>» на странице «Кастинг»'],
    [
      { kind: 'plan', shot: 'M01', phase: 'before' },
      'M01 · первый кадр',
      'Прокрутить к блоку «Состояние героев и мира» этого плана: значение задано в «Первый кадр»'
    ],
    [{ kind: 'plan', shot: 'M02', phase: 'after' }, 'M02 · итог', 'Открыть план M02 и его блок «Состояние героев и мира»: значение задано в «Последний кадр»']
  ] as const)('сохраняет источник врезки %j', (source, expected, title) => {
    const html = render(
      createElement(BriefSourceLink, { source, entity: 'hero', entityName: 'Герой <&>', currentShot: 'M01', leaveReason: null, onOpenShotState: noop })
    );
    expect(text(html)).toBe(expected);
    expect(html).toContain('title="' + title.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;') + '"');
    expect(html).not.toContain('<&>');
  });

  it.each([0, 1])('разрешает объединение только при наличии следующего плана, индекс %i', (shotIndex) => {
    const list = shotIndex === 1 ? [{ ...shot, id: 'M00' }, shot] : [shot, { ...shot, id: 'M02', start_frame: 30, end_frame_exclusive: 60 }];
    const html = render(
      createElement(SceneShotEditor, {
        shot,
        shotIndex,
        scenes: { ...scenes, scenes: list },
        referenceOptions: [],
        leaveReason: null,
        updateShot: noop,
        setBoundary: noop,
        split: noop,
        merge: noop
      })
    );
    // У границы и объединения разные подсказки. Ищем состояние именно у кнопки с нужной подписью.
    const buttons = html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
    const split = buttons.find((button) => text(button) === scenarioTexts.shot.split);
    const merge = buttons.find((button) => text(button) === scenarioTexts.shot.mergeNext);
    expect(split).toBeDefined();
    expect(split).not.toMatch(/<button[^>]* disabled=/);
    expect(merge).toBeDefined();
    if (shotIndex === 1) {
      expect(text(html)).toContain('M010:00.00–0:01.00 · 1.00 с · 30 кадров');
      expect(merge).toMatch(/<button[^>]* disabled=/);
      const hint = buttonHint(undefined, scenarioTexts.shot.mergeLastReason);
      expect(merge).toContain(`title="${renderToStaticMarkup(hint)}"`);
    } else {
      expect(merge).not.toMatch(/<button[^>]* disabled=/);
    }
  });

  it('закрытый диалог не читает null request', () => {
    // Окно с выбором по плану держит состояние в хуках, поэтому отрисовывается как компонент; закрытое — пусто.
    expect(text(renderToStaticMarkup(createElement(ScenesSaveDialog, { request: null, busy: false, onConfirm: noop, onClose: noop })))).toBe('');
  });

  it.each(['production', 'keep'] as const)('показывает последствия и доступный выбор сохранения в режиме %s', (mode) => {
    // M01 сохраняет только попытку, M02 — приёмку, M03 уже устарел. Исходные объяснения приходят с оценкой.
    const shots = scenarioSaveShots(false, false, false, false, true, true);
    const request = { mode, productionVersion: 'shown-version' };
    const onConfirm = vi.fn();
    const { save, toolbar, check } = scenarioTexts;
    const choosing = mode === 'production';
    // Портал MUI не попадает в серверную разметку. Сохраняем обработчик и выводим содержимое открытого окна.
    const dialog = vi
      .spyOn(confirmation, 'ConfirmationDialog')
      .mockImplementation(({ open, children }) => createElement('section', null, open ? children : null));
    try {
      const show = (busy: boolean, list = shots) =>
        render(createElement(ScenesSaveDialog, { request: { ...request, shots: list }, busy, onConfirm, onClose: noop }));
      const html = show(false);
      const props = dialog.mock.lastCall![0];
      expect(props).toMatchObject({
        open: true,
        title: choosing ? save.productionTitle : save.keepTitle,
        description: choosing ? save.productionDescription() : save.keepDescription(),
        confirmLabel: choosing ? commonTexts.save : toolbar.saveWithoutProduction,
        confirmDisabled: false
      });
      expect(text(html)).toContain(save.affectedShots({ count: shots.length }));
      const rows: string[] = html.match(/<li\b[^>]*>[\s\S]*?<\/li>/g) ?? [];
      expect(rows).toHaveLength(shots.length);
      shots.forEach(({ id, reason }, index) => {
        expect(text(rows[index])).toContain(id + reason);
        expect(rows[index].includes('role="radiogroup"')).toBe(choosing && index < 2);
      });
      if (choosing) {
        expect(text(rows[0])).toContain(save.attemptRestart + save.attemptContinue);
        expect(text(rows[1])).toContain(check.dialog.reshoot + check.dialog.keep);
        // Когда остался один доступный план, устаревший сосед не должен включать групповой выбор.
        expect(text(html)).toContain(save.keepAll);
        const single = text(show(false, shots.slice(1)));
        expect(single).toContain(save.affectedShots({ count: 2 }));
        expect(single).not.toContain(save.keepAll);
        expect(single).not.toContain(save.reshootAll);
      }
      expect(text(rows[2])).toContain(save.nothingToKeep);
      expect(onConfirm).not.toHaveBeenCalled();
      props.onConfirm();
      expect(onConfirm).toHaveBeenCalledExactlyOnceWith([]);
      show(true);
      expect(dialog.mock.lastCall![0]).toMatchObject({ confirmDisabled: true, confirmDisabledReason: save.wait, cancelDisabled: true, closeDisabled: true });
    } finally {
      dialog.mockRestore();
    }
  });
});

describe('Текст сценария сохраняет маршруты ссылок', () => {
  it.each([
    [scenarioTexts.prerequisites.timing, 'На странице «Тайминги» разметьте строки песни и сохраните результат.', '/project/timing'],
    [scenarioTexts.prerequisites.duration, 'На странице «Тайминги» заново разметьте трек, чтобы определить его длительность.', '/project/timing'],
    [scenarioTexts.prerequisites.cast, 'На странице «Кастинг» создайте героев и другие объекты клипа.', '/project/cast'],
    [scenarioTexts.prerequisites.reference, 'На странице «Кастинг» добавьте изображение хотя бы одному герою или объекту.', '/project/cast']
  ])('сохраняет всю фразу и цель %s', (actual, expected, route) => {
    const segments = linkSegments(actual, '/project/scenario');
    expect(segments.map((segment) => segment.text).join('')).toBe(expected);
    expect(segments.filter((segment) => segment.target).map((segment) => segment.target?.path)).toEqual([route]);
    const html = render(createElement(LinkedText, { text: actual }));
    expect(text(html)).toBe(expected);
    expect(html).toContain('href="' + route + '"');
  });
});
