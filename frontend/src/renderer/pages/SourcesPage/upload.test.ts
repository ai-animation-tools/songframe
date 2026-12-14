import { describe, expect, it, vi } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { sourcesTexts } from '@shared/texts/sources';
import { DEFAULT_SOURCE_KINDS, type SourceKind } from '@shared/types';
import { analyzeLyrics } from '@shared/lyrics';
import type { FileForm } from './types';
import { TrackSection } from './components/TrackSection';
import { CoverSection } from './components/CoverSection';
import { LyricsSection } from './components/LyricsSection';
import { IdeaSection } from './components/IdeaSection';
import { ReferenceEditor } from './components/ReferenceEditor';
import type { AiAccess } from '@shared/ai-access';

const aiState = vi.hoisted(() => ({ agentProvider: null as 'claude' | 'codex' | null, aiAccess: null as AiAccess | null }));
vi.mock('../../state', () => ({ useApp: () => ({ notify: vi.fn(), describeError: String, online: true, ...aiState }) }));

/** Области выбора доступны клавиатуре, а поля текста остаются отдельными редакторами. */
describe('загрузка исходников', () => {
  // Причина недоступности ИИ показывается общим AiProblemAlert с переходом в настройки, ему нужен маршрутизатор.
  const routed = (element: ReturnType<typeof createElement>): string => renderToStaticMarkup(createElement(MemoryRouter, null, element));
  const cover = (): string => routed(createElement(CoverSection, { coverSrc: null, onPick: vi.fn(), onRemove: vi.fn(), onDrop: vi.fn() }));
  it('выбор обложки доступен без провайдера и не предлагает генерацию', () => {
    aiState.aiAccess = null;
    const html = cover();
    expect(html).toContain('Загрузка обложки.');
    expect(html).not.toContain('Сгенерировать обложку');
    expect(html).not.toContain('Настройки проекта');
  });

  it('предлагает четыре области выбора без отдельных кнопок импорта', () => {
    const pick = vi.fn();
    const drop = vi.fn();
    const html = [
      createElement(TrackSection, { track: null, trackNew: null, fileUrl: String, onPick: pick, onClear: vi.fn(), onDrop: drop }),
      createElement(CoverSection, { coverSrc: null, onPick: pick, onRemove: vi.fn(), onDrop: drop }),
      createElement(LyricsSection, { lyrics: '', lyricsCheck: analyzeLyrics(''), onChange: vi.fn(), onPick: pick, onDrop: drop }),
      createElement(IdeaSection, { idea: '', onChange: vi.fn(), onPick: pick, onDrop: drop })
    ]
      .map((element) => routed(element))
      .join('');
    // Доступное имя повторяет весь видимый текст области, чтобы её находили по видимой подписи.
    for (const label of [
      'Загрузка трека. Перетащите MP3 или нажмите для выбора Один файл MP3.',
      'Загрузка обложки. Перетащите изображение или нажмите для выбора Одно изображение PNG, JPG или WebP.',
      'Загрузить текст песни из файла. Перетащите файл с текстом песни или нажмите для выбора Один файл TXT или MD в UTF-8.',
      'Загрузить идею клипа из файла. Перетащите файл с идеей или нажмите для выбора Один файл TXT или MD в UTF-8.'
    ]) {
      expect(html).toContain(`role="button" aria-label="${label}" tabindex="0"`);
    }
    expect(html).not.toContain('aria-label="Текст песни: перетащить файл в поле"');
    expect(html).not.toContain('aria-label="Идея клипа: перетащить файл в поле"');
    // Обязательное поле: после подписи MUI добавляет звёздочку.
    expect(html).toMatch(/Идея клипа<style[^>]*>[^<]*<\/style><span aria-hidden="true" class="MuiFormLabel-asterisk/);
    expect(html).not.toContain('Из файла</button>');
    expect(html).not.toContain('Выбрать MP3</button>');
  });

  const name = 'Герой & друг';
  function editor(kinds: SourceKind[], files: FileForm[] = []) {
    return renderToStaticMarkup(
      createElement(ReferenceEditor, {
        reference: { key: 1, id: 'hero', kind: 'character', name, short_name: '', description: '', prompt: '', files },
        kinds,
        duplicateId: false,
        filePath: (path: string) => path,
        fileUrl: String,
        onUpdate: vi.fn(),
        onRetryFilePrompt: vi.fn(),
        onRemove: vi.fn(),
        onGenerate: vi.fn(),
        onAddFiles: vi.fn(),
        onDropFiles: vi.fn(),
        onUpdateFile: vi.fn(),
        onRemoveFile: vi.fn()
      })
    );
  }

  it('оставляет описание референса обычным полем и сохраняет загрузку изображений', () => {
    const html = editor(DEFAULT_SOURCE_KINDS);
    // Вторая область загрузки для описания была бы ошибкой при любом доступном имени.
    const labels = [...html.matchAll(/<label[^>]*for="([^"]+)"[^>]*>([^<]*)<\/label>/g)];
    const description = labels.find(([, , text]) => text === renderToStaticMarkup(sourcesTexts.entityDescription));
    expect(description).toBeDefined();
    expect(html.match(/<textarea[^>]*>/g) ?? []).toContainEqual(expect.stringContaining(`id="${description![1]}"`));
    const zones = html.match(/<[^>]*data-file-drop-target[^>]*>/g) ?? [];
    expect(zones).toHaveLength(1);
    const label = sourcesTexts.pickReferenceImages({ name });
    expect(label).toContain(name);
    expect(zones[0]).toContain('role="button"');
    expect(zones[0]).toContain(`aria-label="${renderToStaticMarkup(label)}`);
    expect(zones[0]).toContain('tabindex="0"');
  });

  it('показывает ошибки типа и изображений независимо в самой карточке', () => {
    const missing = editor([]);
    const type = missing.match(/<div[^>]*role="combobox"[^>]*>/)?.[0];
    expect(type).toContain('aria-invalid="true"');
    const hint = type?.match(/aria-describedby="([^"]+)"/)?.[1];
    expect(hint).toBeTruthy();
    expect(missing).toContain(`id="${hint}">${renderToStaticMarkup(sourcesTexts.kindRequired)}</p>`);
    const known = editor(DEFAULT_SOURCE_KINDS);
    expect(known).not.toContain(renderToStaticMarkup(sourcesTexts.kindRequired));
    const validType = known.match(/<div[^>]*role="combobox"[^>]*>/)?.[0];
    expect(validType).toBeDefined();
    expect(validType).not.toContain('aria-invalid="true"');
    for (const html of [missing, known]) {
      expect(html).toContain(`>${renderToStaticMarkup(sourcesTexts.imageRequired)}</p>`);
      expect(html).toContain(renderToStaticMarkup(sourcesTexts.needsCorrection));
    }
    // С файлом карточка свёрнута. В её заголовке после исправления обоих полей нет предупреждения.
    const complete = editor(DEFAULT_SOURCE_KINDS, [{ key: 2, sourcePath: '/front.png', view: 'front', note: '', prompt: '' }]);
    expect(complete).toContain(renderToStaticMarkup(name));
    expect(complete).not.toContain(renderToStaticMarkup(sourcesTexts.needsCorrection));
  });

  it('показывает удаление обложки на изображении отдельным действием от загрузки', () => {
    const html = routed(createElement(CoverSection, { coverSrc: 'cover.png', onPick: vi.fn(), onRemove: vi.fn(), onDrop: vi.fn() }));
    expect(html).toContain('aria-label="Убрать обложку"');
    expect(html).toContain('data-testid="CloseIcon"');
    expect(html).toContain('aria-label="Загрузка обложки. Перетащите изображение или нажмите для выбора Одно изображение PNG, JPG или WebP."');
  });
});
