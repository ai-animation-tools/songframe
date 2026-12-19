/** Каталог задаёт провайдер; порядок известных моделей в интерфейсе — из реестра провайдеров. */
import { mediaProviderInfo, type MediaChoice, type MediaModel } from '@shared/media-providers';
import { resolutionSize } from '@shared/resolution';

const alphabetical = (a: string, b: string): number => a.localeCompare(b, 'en', { numeric: true });

export function modelOptions(models: readonly MediaModel[], kind: 'image' | 'video', provider: unknown): string[] {
  const order = mediaProviderInfo(provider, kind)?.modelOrder[kind] ?? [];
  const priority = (id: string): number => {
    const index = order.indexOf(id);
    return index < 0 ? Number.POSITIVE_INFINITY : index;
  };
  // Разные команды могут объявлять один ID; разные ID одной марки не подменяем друг другом.
  return [...new Set(models.map((model) => model.id))].sort((a, b) => priority(a) - priority(b) || alphabetical(a, b));
}

export function sortResolutions(values: readonly string[]): string[] {
  return [...new Set(values)].sort((a, b) => resolutionSize(b) - resolutionSize(a) || alphabetical(a, b));
}

export function sortAspects(values: readonly string[]): string[] {
  const ratio = (value: string): number => {
    const match = /^(\d+(?:\.\d+)?):(\d+(?:\.\d+)?)$/.exec(value);
    return match && Number(match[2]) > 0 ? Number(match[1]) / Number(match[2]) : 0;
  };
  // Пропорции не определяют качество: широкий кадр идёт первым, автоматический выбор — последним.
  return [...new Set(values)].sort((a, b) => Number(a === 'auto') - Number(b === 'auto') || ratio(b) - ratio(a) || alphabetical(a, b));
}

function declaredOptions(models: readonly MediaModel[], fields: string[]): string[] {
  // Разные команды одной модели могут объявлять разные варианты параметра.
  return models.flatMap((model) => fields.flatMap((field) => model.arguments[field]?.allowed ?? []));
}

export function resolutionOptions(models: readonly MediaModel[], selectedModel?: string): string[] {
  const selected = selectedModel ? models.filter((model) => model.id === selectedModel) : models;
  return sortResolutions(declaredOptions(selected, ['img_resolution', 'resolution']));
}

export function aspectOptions(models: readonly MediaModel[], selectedModel?: string): string[] {
  // Автоматический подбор использует весь каталог; явный ID ограничивает доступные пропорции.
  const selected = selectedModel ? models.filter((model) => model.id === selectedModel) : models;
  return sortAspects(declaredOptions(selected, ['aspect_ratio']));
}

const sameValue = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

/**
 * Выбираемые параметры выбранной модели для настроек проекта. Модель объявлена отдельно для каждой
 * команды (с референсами и без), а настройка действует на все: параметр показывается, только если
 * его объявляют все команды модели, со значениями, допустимыми везде. Иначе запрос другой команды
 * отверг бы предпочтительную модель. Без модели («Автоматически по задаче») параметров нет: модель
 * выберет провайдер, и параметр одной модели отверг бы остальные.
 */
export function modelParameterChoices(models: readonly MediaModel[], selectedModel?: string): MediaChoice[] {
  const entries = selectedModel ? models.filter((model) => model.id === selectedModel) : [];
  if (entries.length === 0) return [];
  return (entries[0].choices ?? []).flatMap((choice) => {
    const declared = entries.map((model) => (model.choices ?? []).find((item) => item.name === choice.name));
    if (declared.some((item) => !item)) return [];
    const values = choice.values.filter((value) => declared.every((item) => item?.values.some((other) => sameValue(other, value))));
    return values.length > 0 ? [{ ...choice, values }] : [];
  });
}

/** Значение параметра options, допустимое для выбираемого параметра; иначе undefined. */
export function choiceValue(choice: MediaChoice, value: unknown): unknown {
  return choice.values.find((item) => sameValue(item, value));
}

/**
 * options после смены модели: выбираемые параметры каталога, которых новая модель не объявляет или
 * значения которых она не принимает, помечаются undefined (сохранение удаляет их из файла).
 * Остальные ключи options, в том числе неизвестные каталогу, остаются. Без изменений — тот же объект.
 */
export function optionsForModel(
  options: Record<string, unknown> | undefined,
  models: readonly MediaModel[],
  nextModel?: string,
  imageModelOptions: readonly string[] = []
): Record<string, unknown> | undefined {
  if (!options) return options;
  const known = new Set(models.flatMap((model) => (model.choices ?? []).map((choice) => choice.name)));
  if (!nextModel) for (const key of imageModelOptions) known.add(key);
  const kept = modelParameterChoices(models, nextModel);
  const dropped = Object.keys(options).filter((key) => {
    if (!known.has(key) || options[key] === undefined) return false;
    const choice = kept.find((item) => item.name === key);
    return !choice || choiceValue(choice, options[key]) === undefined;
  });
  return dropped.length === 0 ? options : { ...options, ...Object.fromEntries(dropped.map((key) => [key, undefined])) };
}
