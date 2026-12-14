import { describe, expect, it, vi } from 'vitest';
import { createElement, type ComponentProps, type ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { lyricsTexts } from '@shared/texts/lyrics';
import { analyzeLyrics } from '@shared/lyrics';
import { sourcesTexts } from '@shared/texts/sources';
import { IdeaSection } from './components/IdeaSection';
import { LyricsSection } from './components/LyricsSection';
import { TrackSection } from './components/TrackSection';
import { ReferencePromptError } from './components/ReferencePromptError';
import { ReferenceFileCard } from './components/ReferenceFileCard';

vi.mock('../../state', () => ({ useApp: () => ({ notify: vi.fn(), describeError: String }) }));

/** Фразы и числовые формы проверяем отдельно от состояния полей и доступных действий. */
describe('тексты исходников', () => {
  it.each([
    [0, 'строк', 'пикселей'],
    [1, 'строка', 'пиксель'],
    [2, 'строки', 'пикселя'],
    [5, 'строк', 'пикселей'],
    [11, 'строк', 'пикселей'],
    [21, 'строка', 'пиксель'],
    [-2, 'строки', 'пикселя'],
    [1.5, 'строки', 'пикселя']
  ] as const)('согласует числовые подписи для %s', (value, linesWord, pixelsWord) => {
    expect(sourcesTexts.lyricsStatistics({ lines: value, sections: value })).toBe(
      `Сейчас: ${value} ${linesWord} песни, секций: ${value}. Пустые строки между секциями необязательны. Файл — TXT или MD в UTF-8, без Markdown-заголовков и списков. Текст должен совпадать с исполнением.`
    );
    expect(sourcesTexts.formProblems({ count: value })).toBe(`Исправьте проблемы формы (${value}): список — в начале страницы, ошибки отмечены у полей.`);
    expect(sourcesTexts.problemCount({ count: value })).toBe(`Проблем: ${value}`);
    expect(sourcesTexts.cropSize({ size: value })).toBe(`Размер области: ${value} × ${value} ${pixelsWord}`);
    expect(sourcesTexts.referenceImages({ kind: 'Герой', count: value })).toBe(`Герой · изображений: ${value}`);
  });

  it('сохраняет кавычки, пути и сообщения об ошибках без повторной интерпретации параметров', () => {
    const name = '«Герой» <tag> & {name}';
    expect(sourcesTexts.pickReferenceImages({ name })).toBe('Выбрать изображения референса «Герой» <tag> & {name}');
    expect(sourcesTexts.removeReference({ name })).toBe('Удалить референс ««Герой» <tag> & {name}»');
    expect(sourcesTexts.pickReferenceImages({ name: '' })).toBe('Выбрать изображения референса без названия');
    expect(sourcesTexts.removeReference({ name: '' })).toBe('Удалить референс «без названия»');
    expect(sourcesTexts.referenceImageAlt({ name: '', view: 'Вид' })).toBe('Референс — Вид');
    expect(sourcesTexts.referenceImageAlt({ name, view: 'Вид' })).toBe('«Герой» <tag> & {name} — Вид');
    expect(sourcesTexts.removeReferenceImage({ view: 'Вид' })).toBe('Удалить изображение: Вид');
    expect(sourcesTexts.removeKind({ label: name })).toBe('Удалить тип ««Герой» <tag> & {name}»');
    expect(sourcesTexts.kindInUse({ label: name })).toBe('Тип ««Герой» <tag> & {name}» используется референсами: сначала смените их тип.');
    expect(sourcesTexts.newTrack({ path: 'C:\\Музыка\\песня & <mix>.mp3' })).toBe('Новый: C:\\Музыка\\песня & <mix>.mp3');
    expect(sourcesTexts.promptReadError({ path: 'characters/«герой» & <x>.md' })).toBe(
      'Не удалось прочитать source/characters/«герой» & <x>.md. Верните файл и повторите чтение либо введите промпт заново.'
    );
    expect(sourcesTexts.coverRefreshError({ reason: 'ошибка <x> & {reason}' })).toBe(
      'Не удалось обновить состояние: ошибка <x> & {reason}. Проверка продолжится автоматически.'
    );
  });

  it('получает название провайдера параметром и сохраняет стоимость одного запроса', () => {
    expect(sourcesTexts.executorModel({ provider: 'Тестовый <provider>', model: 'model & 2' })).toBe('Исполнитель: Тестовый <provider> · Модель: model & 2');
    expect(sourcesTexts.executorModel({ provider: undefined, model: null })).toBe('Исполнитель:  · Модель: ');
    expect(sourcesTexts.generationCostLabel({ action: 'Ещё', credits: '5 кредитов' })).toBe('Ещё · 5 кредитов');
    expect(sourcesTexts.requestSha({ sha: 'abc<&>' })).toBe('SHA запроса: abc<&>');
    expect(sourcesTexts.confirmPaidRequest({ credits: '5 кредитов' })).toBe('Стоимость: 5 кредитов. Будет отправлен один запрос.');
    expect(sourcesTexts.confirmPaidRequest({ credits: 'неизвестно' })).toBe('Стоимость: неизвестно. Будет отправлен один запрос.');
    expect(sourcesTexts.confirmAccountGeneration({ provider: 'Тестовый' })).toBe('Генерация через Тестовый по условиям вашего аккаунта.');
    expect(sourcesTexts.confirmAccountGeneration({ provider: undefined })).toBe('Генерация через undefined по условиям вашего аккаунта.');
  });

  it('показывает статистику песни целой фразой без исправления формы единственного числа', () => {
    const html = renderToStaticMarkup(
      createElement(LyricsSection, {
        lyrics: '[Куплет]\nСтрока',
        lyricsCheck: analyzeLyrics('[Куплет]\nСтрока'),
        onChange: vi.fn(),
        onPick: vi.fn(),
        onDrop: vi.fn()
      })
    );
    expect(html).toContain(
      'Сейчас: 1 строка песни, секций: 1. Пустые строки между секциями необязательны. Файл — TXT или MD в UTF-8, без Markdown-заголовков и списков. Текст должен совпадать с исполнением.'
    );
    expect(html).toContain('aria-label="Загрузить текст песни из файла. Перетащите файл с текстом песни или нажмите для выбора Один файл TXT или MD в UTF-8."');
    expect(html).toContain('[Куплет 1]\nпервая строка\nвторая строка\n\n[Припев]\n…');
  });

  it('отмечает пустую идею и снимает ошибку после заполнения', () => {
    const idea = (value: string) => renderToStaticMarkup(createElement(IdeaSection, { idea: value, onChange: vi.fn(), onPick: vi.fn(), onDrop: vi.fn() }));
    const required = renderToStaticMarkup(sourcesTexts.ideaRequired);
    for (const value of ['', ' \n\t']) {
      const html = idea(value);
      expect(html).toContain(required);
      expect(html).toContain('aria-invalid="true"');
      expect(html).toContain('required=""');
    }
    const filled = idea('Герой возвращается домой.');
    expect(filled).not.toContain(required);
    expect(filled).toContain('aria-invalid="false"');
    expect(filled).toContain('required=""');
  });

  it.each([
    ['', lyricsTexts.noLines],
    ['[Припев]', lyricsTexts.noLines],
    ['Слова\n[Припев', lyricsTexts.invalidHeader({ number: 2 })],
    ['Слова', null]
  ] as const)('показывает результат разбора у обязательного поля песни %j', (lyrics, problem) => {
    const html = renderToStaticMarkup(
      createElement(LyricsSection, {
        lyrics,
        lyricsCheck: analyzeLyrics(lyrics),
        onChange: vi.fn(),
        onPick: vi.fn(),
        onDrop: vi.fn()
      })
    );
    expect(html).toContain('required=""');
    expect(html).toContain(`aria-invalid="${problem !== null}"`);
    expect(html).toContain(renderToStaticMarkup(problem ?? lyricsTexts.formatHint));
  });

  it('показывает ошибку только без трека и не воспроизводит прежний файл при замене', () => {
    const fileUrl = vi.fn(String);
    const saved = { path: 'source/track.mp3', original_name: 'песня.mp3', bytes: 1, duration_seconds: 1, sha256: '' };
    const path = '/музыка/замена.mp3';
    const track = (track: ComponentProps<typeof TrackSection>['track'], trackNew: string | null) =>
      renderToStaticMarkup(createElement(TrackSection, { track, trackNew, fileUrl, onPick: vi.fn(), onClear: vi.fn(), onDrop: vi.fn() }));
    const required = renderToStaticMarkup(sourcesTexts.trackRequired);
    expect(track(null, null)).toContain(required);
    for (const previous of [null, saved]) {
      const html = track(previous, path);
      expect(html).not.toContain(required);
      expect(html).toContain(renderToStaticMarkup(sourcesTexts.newTrack({ path })));
      expect(html).not.toContain('<audio');
    }
    expect(fileUrl).not.toHaveBeenCalled();
    const html = track(saved, null);
    expect(html).not.toContain(required);
    expect(html).toContain(saved.original_name);
    expect(html).toContain('<audio');
    expect(fileUrl).toHaveBeenCalledExactlyOnceWith(saved.path);
  });

  it('экранирует ошибку промпта и повторяет чтение только по нажатию', async () => {
    const error = { path: '<script>&.md', message: '<b>ошибка</b>' };
    const onRetry = vi.fn();
    const alert = ReferencePromptError({ error, onRetry });
    const html = renderToStaticMarkup(alert);
    expect(html).toContain(renderToStaticMarkup(sourcesTexts.promptReadError({ path: error.path })));
    expect(html).toContain(renderToStaticMarkup('source/' + error.path));
    const details = html.match(/<details\b[^>]*>([\s\S]*?)<\/details>/)?.[1];
    expect(details).toContain(`>${renderToStaticMarkup(sourcesTexts.errorDetails)}</summary>`);
    expect(details).toContain(renderToStaticMarkup(error.message));
    expect(html).not.toContain('<script>');
    expect(html).not.toContain('<a ');

    // Видимая подпись сохраняется даже у кнопки без обработчика.
    const { action } = alert.props as { action: ReactElement<{ onClick(): Promise<void> }> };
    const button = renderToStaticMarkup(action);
    expect(button).toContain('<button');
    expect(button).not.toMatch(/<button\b[^>]*\sdisabled/);
    expect(button).toContain(renderToStaticMarkup(sourcesTexts.retryRead));
    expect(onRetry).not.toHaveBeenCalled();
    await action.props.onClick();
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('сохраняет доступное имя изображения референса', () => {
    vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => path } } });
    try {
      const refHtml = renderToStaticMarkup(
        createElement(ReferenceFileCard, {
          file: { key: 1, sourcePath: 'image.png', view: 'full', note: '', prompt: '' },
          referenceName: '<Герой> & «имя»',
          onPreview: vi.fn(),
          fileUrl: String,
          onUpdate: vi.fn(),
          onRemove: vi.fn(),
          onRetryPrompt: vi.fn()
        })
      );
      expect(refHtml).toContain('alt="&lt;Герой&gt; &amp; «имя» — В полный рост"');
      expect(refHtml).toContain('aria-label="Удалить изображение: В полный рост"');
      expect(refHtml).toContain('новый файл');
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
