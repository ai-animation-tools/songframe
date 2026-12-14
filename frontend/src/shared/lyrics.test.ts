/** Формат одинаков для ручного ввода и текста, прочитанного из файла. */
import { describe, expect, it } from 'vitest';
import { lyricsTexts } from './texts/lyrics';
import { analyzeLyrics, selectLyricTimings } from './lyrics';

const song = '[Куплет 1]\nПервая строка\nВторая строка\n\n[Припев]\nПоём вместе\n[Припев]\nПоём вместе';

describe('формат текста песни', () => {
  it('различает слова, повторяющиеся секции и пустые строки, сохраняя номера файла', () => {
    const parsed = analyzeLyrics(song);
    expect(parsed.problems).toEqual([]);
    expect(parsed.sections).toEqual(['Куплет 1', 'Припев', 'Припев']);
    expect(analyzeLyrics('[Соло гитары]\n[Разговор у костра]\nСлова\n[Outro 2]').sections).toEqual(['Соло гитары', 'Разговор у костра', 'Outro 2']);
    expect(parsed.rows.filter((row) => row.text && !row.header).map((row) => row.number)).toEqual([2, 3, 6, 8]);
    expect(parsed.lines).toBe(4);
  });

  it('принимает BOM, CRLF и заголовки без пустых строк между секциями', () => {
    const parsed = analyzeLyrics('\ufeff [ Куплет 1 ]\r\nСтрока\r\n[Припев]\r\nЕщё строка');
    expect(parsed.problems).toEqual([]);
    expect(parsed.sections).toEqual(['Куплет 1', 'Припев']);
    expect(parsed.lines).toBe(2);
  });

  // Дефектная строка остаётся в файле, но её нельзя предложить для разметки как слова.
  it.each([
    ...['[Припев', 'Припев]', '[]', '[ ]', '[Припев] слова', '[[Припев]]'].map((bad) => [bad, lyricsTexts.invalidHeader({ number: 2 })]),
    ...['# Припев', '- строка', '1. строка'].map((bad) => [bad, lyricsTexts.markdown({ number: 2 })]),
    ['Припев:', lyricsTexts.unmarkedSections({ titles: ['Припев:'], numbers: [2], example: 'Припев' })]
  ])('объясняет ошибку строки и не предлагает её как слова песни: %s', (bad, problem) => {
    const parsed = analyzeLyrics(`Верная строка\n${bad}`);
    expect(parsed.problems).toEqual([problem]);
    expect(parsed.rows[1]).toEqual({ number: 2, text: bad, header: true });
    expect(parsed.sections).toEqual([]);
    expect(parsed.lines).toBe(1);
  });

  it('не требует секций у песни и не путает упоминание припева со служебным названием', () => {
    expect(analyzeLyrics('Обычная строка\nПрипев этот мы поём вчетвером').problems).toEqual([]);
    const header = analyzeLyrics('[Припев]');
    expect(header.problems).toEqual([lyricsTexts.noLines]);
    expect(header.sections).toEqual(['Припев']);
    expect(header.lines).toBe(0);
  });

  it('исключает старые тайминги заголовков и удалённых строк без изменения входного массива', () => {
    const lines = [2, 5, 99].map((source_line, i) => ({ id: i + 1, source_line, start: i, end: i + 1, verified: false, note: '' }));
    const selected = selectLyricTimings(lines, analyzeLyrics(song).rows);
    expect(selected.lines).toEqual([lines[0]]);
    expect(selected.invalidIds).toEqual([2, 3]);
    expect(lines).toHaveLength(3);
  });
});

// Помимо выбора сообщения проверяем данные в нём: словарь тоже может потерять номер или пример.
describe('диагностика текста песни', () => {
  it('показывает ошибки скобок и Markdown в порядке физических строк', () => {
    const { problems } = analyzeLyrics('Строка песни\n[Незакрытая секция\n# Заголовок');
    expect(problems).toEqual([lyricsTexts.invalidHeader({ number: 2 }), lyricsTexts.markdown({ number: 3 })]);
    expect(problems[0]).toMatch(/(?:^|\D)2(?!\d)/);
    expect(problems[1]).toMatch(/(?:^|\D)3(?!\d)/);
    for (const problem of problems) expect(problem).toMatch(/\[[^\]\n]+\]/);
  });

  it.each([
    ['Припев:', 'Куплет 2.', 'Припев'],
    ['Куплет 2.', 'Припев:', 'Куплет 2']
  ])('сохраняет названия и номера через пустую строку, снимает знак только в примере для %s', (first, second, example) => {
    const titles = [first, second];
    const { problems, lines } = analyzeLyrics(`${titles[0]}\n\n${titles[1]}\nСтрока песни`);
    expect(lines).toBe(1);
    expect(problems).toEqual([lyricsTexts.unmarkedSections({ titles, numbers: [1, 3], example })]);
    expect(problems[0]).toContain(titles.map((title) => `«${title}»`).join(', '));
    expect(problems[0]).toContain('1, 3');
    expect(problems[0]).toContain(`[${example}]`);
  });

  it('не считает цифру в заголовке номером исполняемой строки', () => {
    const { problems, lines } = analyzeLyrics('[Куплет 1]');
    expect(lines).toBe(0);
    expect(problems).toEqual([lyricsTexts.noLines]);
  });
});
