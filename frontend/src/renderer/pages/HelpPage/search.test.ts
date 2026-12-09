import { describe, expect, it } from 'vitest';
import { MEDIA_PROVIDER_IDS, MEDIA_PROVIDERS } from '@shared/media-providers';
import { GLOSSARY, type GlossaryEntry } from './glossary';
import { searchGlossary } from './search';

const examples: GlossaryEntry[] = [
  { id: 'one', term: 'Приёмка', category: 'Работа', aliases: ['готовый клип'], description: 'Решение после просмотра', example: 'Выбранный результат' },
  { id: 'two', term: 'Проект', category: 'Работа', aliases: ['клип'], description: 'Папка с файлами' }
];

describe('поиск по справке', () => {
  it('сопоставляет регистр, ё и несколько слов в разных полях', () => {
    expect(searchGlossary(examples, ' ПРИЕМКА  результат ').entries.map((entry) => entry.id)).toEqual(['one']);
  });

  it('находит синонимы и возвращает всё при пустом запросе', () => {
    expect(searchGlossary(examples, 'готовый клип').entries.map((entry) => entry.id)).toEqual(['one']);
    expect(searchGlossary(examples, '  ').entries).toEqual(examples);
    expect(searchGlossary(examples, 'несуществующее слово').entries).toEqual([]);
  });

  it('объясняет режимы производного плана', () => {
    for (const query of ['производный план', 'обрезка', 'подогнать скоростью', 'повтор участка', 'стоп-кадр', 'конечный кадр']) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain('derived-shot-modes');
    }
  });

  it('находит статью о параметрах генерации по подписи любого параметра модели из реестра', () => {
    const labels = MEDIA_PROVIDER_IDS.flatMap((id) => Object.values(MEDIA_PROVIDERS[id].parameterLabels));
    expect(labels.length).toBeGreaterThan(0);
    for (const label of labels) {
      expect(
        searchGlossary(GLOSSARY, label).entries.map((entry) => entry.id),
        label
      ).toContain('project-generation-settings');
    }
  });

  it('находит статьи о повторе попытки, настройках генерации, проверке сценария и переводе видеопромпта', () => {
    const cases: [string, string][] = [
      ['новая попытка с теми же опорами', 'retry-attempt'],
      ['застывшее видео', 'retry-attempt'],
      ['по умолчанию сервиса', 'project-generation-settings'],
      ['недоступно для модели', 'project-generation-settings'],
      ['отчёт устарел', 'scenario-check'],
      ['решено вручную', 'scenario-check'],
      ['оригинал и перевод', 'video-prompt'],
      ['посмотреть и решить', 'proposal'],
      ['видео подходит', 'staging-changed'],
      ['подготовить с новым текстом', 'reference-image-generation'],
      ['поза героя', 'viewpoint'],
      ['камера неподвижна', 'keyframes-one-by-one']
    ];
    for (const [query, id] of cases) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain(id);
    }
  });

  it('находит практические ответы по вопросам новичка', () => {
    for (const query of ['с чего начать', 'как перенести проект', 'почему кнопка недоступна', 'стоимость']) {
      expect(searchGlossary(GLOSSARY, query).entries.length, query).toBeGreaterThan(0);
    }
  });

  it('объясняет статус изменённой постановки и сохранение без производства', () => {
    for (const query of ['постановка изменена', 'сохранить без производства', 'опечатка в сценарии']) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain('staging-changed');
    }
  });

  it('объясняет словарь свойств и откуда берутся варианты значений', () => {
    for (const query of ['словарь свойств', 'откуда варианты', 'выпадающий список', 'своё свойство код', 'шаблон проверки']) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain('property-dictionary');
    }
  });

  it('находит статьи о возможностях, появившихся после первого выпуска', () => {
    const queries: Record<string, string> = {
      'сколько потрачено': 'spend',
      'списание неизвестно': 'spend',
      'что ушло агенту': 'prompt-log',
      'частота кадров': 'frame-rate',
      'написать самому': 'own-materials',
      'загрузить своё видео': 'own-materials',
      'вручную вне приложения': 'own-materials',
      'проверить видео': 'video-review',
      'фрагмент под музыку': 'fragment-preview',
      'сценарий требует пересмотра': 'scenario-agent',
      'пересчитать границы': 'recalculate-bounds',
      'снять выделение': 'timing-editing',
      'свести стык здесь': 'timing-editing',
      'срез речи': 'lipsync'
    };
    for (const [query, id] of Object.entries(queries)) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain(id);
    }
  });

  it('находит статьи об эффектах, сборке из опор, приёмке участком и точке съёмки', () => {
    const queries: Record<string, string> = {
      эффекты: 'effects-page',
      наезд: 'effects-page',
      реверс: 'effects-page',
      'свет погас': 'effects-timing-beam',
      'ручки света': 'effects-timing-beam',
      'эффект устарел': 'effects-fresh-stale',
      'сборка из опор': 'static-shot',
      'собрать предпросмотр': 'static-shot',
      'скорость по частям': 'accept-cut',
      'подогнать конец под окно': 'accept-cut',
      'изменить участок': 'accepted-kit-actions',
      'взять текущий кадр': 'accepted-kit-actions',
      'точка съёмки': 'viewpoint',
      'сгенерировать изображение': 'reference-image-generation',
      'загрузить другой файл': 'own-materials',
      'схема композиции': 'composition-snapshot',
      'снимок вида из камеры': 'composition-snapshot',
      'машина на схеме': 'viewpoint',
      'транспорт на схеме': 'viewpoint'
    };
    for (const [query, id] of Object.entries(queries)) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain(id);
    }
  });

  it('находит нужные инструкции по естественным вопросам о монтаже', () => {
    const queries: Record<string, string> = {
      'переход между сценами': 'montage-cut-preview',
      'проверить склейку': 'montage-cut-preview',
      'попасть в слова': 'montage-lyrics-snap',
      'привязка стыка': 'montage-lyrics-snap',
      'увеличить дорожку': 'montage-layout',
      'плеер на втором мониторе': 'montage-layout',
      'заменить текущий': 'montage-materials',
      'полный оригинал': 'montage-materials',
      'почему не применить монтаж': 'montage-save-apply',
      'экспортировать mp4': 'montage-save-apply'
    };
    for (const [query, id] of Object.entries(queries)) {
      expect(
        searchGlossary(GLOSSARY, query).entries.map((entry) => entry.id),
        query
      ).toContain(id);
    }
  });
});
