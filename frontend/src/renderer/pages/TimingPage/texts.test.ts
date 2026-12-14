/** Проверяем фразы, числа и служебные поля отдельно от переходов на другие страницы. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { songTimingTexts } from '@shared/texts/song-timing';
import { timingTexts } from '@shared/texts/timing';
import { LinkedText } from '../../components/LinkedText';
import { TimingLinesTable } from './components/TimingLinesTable';
import { UnassignedLyrics } from './components/UnassignedLyrics';
import { emptyTiming } from './timing';

const numbers = [
  [0, '0', '0.00'],
  [1, '1', '1.00'],
  [2, '2', '2.00'],
  [5, '5', '5.00'],
  [11, '11', '11.00'],
  [21, '21', '21.00'],
  [-2, '-2', '-2.00'],
  [1.5, '1.5', '1.50']
] as const;

describe('целые фразы разметки', () => {
  it.each(numbers)('сохраняет грамматику числа %s', (value, written, fixed) => {
    expect(timingTexts.missingSourceLine({ line: value })).toBe(`(строка ${written} отсутствует)`);
    expect(timingTexts.exitCode({ code: value })).toBe(`код ${written}`);
    expect(timingTexts.lineStart({ id: value })).toBe(`Начало строки ${written}`);
    expect(timingTexts.lineEnd({ id: value })).toBe(`Конец строки ${written}`);
    expect(timingTexts.verifyLine({ id: value })).toBe(`Подтвердить на слух строку ${written}`);
    expect(timingTexts.lineNote({ id: value })).toBe(`Примечание к строке ${written}`);
    expect(timingTexts.removeLine({ id: value })).toBe(`Убрать строку ${written} из разметки`);
    expect(timingTexts.verifiedCount({ verified: value, total: 21 })).toBe(`подтверждено ${written} из 21`);
    expect(timingTexts.addLine({ line: value })).toBe(`Добавить строку ${written}`);
    expect(timingTexts.unassignedTitle({ count: value })).toBe(`Строки текста без оценки (${written})`);
    expect(timingTexts.volumePercent({ value })).toBe(`${written}%`);
    // В подсказке видны только применимые пределы с точностью до сотых. Сам отказ проверяет timingObservation.
    const bounds = (min: number, max: number) => timingTexts.invalidBoundary({ min, max }).match(/-?\d+(?:\.\d+)?|Infinity/g);
    expect(bounds(value, Infinity)).toEqual([fixed]);
    expect(bounds(0, value)).toEqual(['0.00', fixed]);
    expect(timingTexts.sectionsHelp({ count: value })).toBe(
      `Секций: ${written}: заголовки частей текста песни и паузы без вокала от 2 с, все они видны заголовками в списке строк. Из них кнопка «Части из разметки» на «Сценарии» строит части сценария. «Пересчитать секции» заменяет карту в черновике.`
    );
  });

  it('сохраняет видимую диагностику, пути и пробелы условий', () => {
    expect(timingTexts.exitCode({ code: null })).toBe('код null');
    expect(timingTexts.removeLineDescription({ text: '«А» <script>&' })).toBe(
      'Будут удалены временные границы и заметка строки ««А» <script>&». Исходный текст песни сохранится.'
    );
    expect(timingTexts.fileStatus({ status: '0 строк; «черновик»' })).toBe('В файле: 0 строк; «черновик»');
    expect(timingTexts.totalDuration({ duration: '1:03' })).toBe('из 1:03');
  });

  it('не переносит сохраняемые статус и описание времени в UI-словарь', () => {
    expect(emptyTiming(null)).toEqual({
      version: 2,
      status: 'Разметка вручную; подтверждено на слух 0 из 0 строк.',
      source: 'source/track.mp3',
      sha256: null,
      duration_decoded: null,
      duration_container: null,
      clock: 'Секунды от начала декодированного звука, не SMPTE',
      lines: [],
      sections: []
    });
  });
});

describe('окно автоматической разметки описывает фактический пересчёт', () => {
  it('не обещает распознавания слов и потери заметок', () => {
    expect(songTimingTexts.recognitionNotice).toBe(
      'SongFrame находит в выделенном вокале, где звучит каждая строка вашего текста песни. Это делает модель на вашем компьютере. Она может ошибаться, поэтому проверьте границы на слух и при необходимости поправьте.'
    );
    expect(songTimingTexts.running).toBe('Уточняем границы строк по вокалу…');
    // Обычный пересчёт: подтверждённые строки и все заметки переносятся.
    expect(songTimingTexts.recalculateHint).toBe(
      'Границы неподтверждённых строк будут пересчитаны, даже если вы их правили. Подтверждённые строки и заметки сохранятся.'
    );
    // Пересчёт всех строк: подтверждения сбрасываются, заметки, порядок и ручные части переносятся.
    expect(songTimingTexts.resetWarning).toBe(
      'После успешного завершения будут пересчитаны границы всех строк, включая подтверждённые: их придётся снова проверить на слух. Заметки, порядок строк и ручные части песни сохранятся.'
    );
    for (const text of [songTimingTexts.recognitionNotice, songTimingTexts.running, songTimingTexts.recalculateHint, songTimingTexts.resetWarning]) {
      expect(text).not.toMatch(/распозна[её]т слова|Распознаём/);
    }
  });
});

describe('разметка текста в таблице и ссылках', () => {
  it('сохраняет подсказку строки и рендерит непустую таблицу без конфликта title', () => {
    const line = { id: 1, source_line: 1, start: 0, end: 2 };
    const callbacks = { onSelect: vi.fn(), onUpdate: vi.fn(), onPlay: vi.fn(), onRemove: vi.fn() };
    // MUI сообщает именно о title дочерней кнопки; допустимый title Tooltip не запрещаем.
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      const html = renderToStaticMarkup(
        createElement(TimingLinesTable, { lines: [line], selected: 1, duration: 3, textOf: () => 'Строка песни', ...callbacks })
      );
      expect(html).toContain('Строка песни');
      expect(html).toContain('aria-label="Воспроизвести строку"');
      expect(error.mock.calls.filter((args) => args.some((value) => String(value).includes('`title` prop to the child of <Tooltip />')))).toEqual([]);
    } finally {
      error.mockRestore();
    }
  });

  it('показывает заголовки и пустое состояние', () => {
    const html = renderToStaticMarkup(
      createElement(TimingLinesTable, {
        lines: [],
        selected: null,
        duration: 0,
        textOf: () => '',
        onSelect: vi.fn(),
        onUpdate: vi.fn(),
        onPlay: vi.fn(),
        onRemove: vi.fn()
      })
    );
    for (const text of [
      '№',
      'Строка',
      'Начало',
      'Конец',
      'Длит.',
      'Слух',
      'Примечание',
      'Разметки ещё нет. Нажмите «Разметить» или добавляйте строки из списка ниже на позиции плейхеда.'
    ]) {
      expect(html).toContain(text);
    }
  });

  it('сохраняет единый заголовок неразмеченных строк и экранирует песню', () => {
    const html = renderToStaticMarkup(createElement(UnassignedLyrics, { lyrics: [{ number: 0, text: '<script>& «А»', header: false }], onAdd: vi.fn() }));
    expect(html).toContain('Строки текста без оценки (1)');
    expect(html).toContain('aria-label="Добавить строку 0"');
    expect(html).toContain('&lt;script&gt;&amp; «А»');
    expect(html).not.toContain('<script>');
  });

  it('добавляет ссылку на исходники только без трека и сохраняет порядок и текст ошибок', () => {
    const problems = ['«Текст» <ошибка>', 'C:\\Клип\\track.mp3'];
    const diagnostics = problems.join(' ');
    const report = timingTexts.sourceProblems({ trackMissing: true, problems });
    // Подсказка к запуску и сводка направляют за тем же треком. Внешние ошибки не становятся разметкой.
    expect(report).toBe(`${timingTexts.addTrack} ${diagnostics}`);
    expect(timingTexts.sourceProblems({ trackMissing: false, problems })).toBe(diagnostics);
    expect(timingTexts.sourceProblems({ trackMissing: false, problems: [] })).toBe('');
    for (const text of [timingTexts.addTrack, report, diagnostics]) {
      const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(LinkedText, { text })));
      const links = [...html.matchAll(/<a [^>]*href="([^"]*)"[^>]*>/g)].map((match) => match[1]);
      expect(links).toEqual(text === diagnostics ? [] : ['/project/sources']);
      expect(html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<[^>]*>/g, '')).toBe(renderToStaticMarkup(text));
    }
  });
});
