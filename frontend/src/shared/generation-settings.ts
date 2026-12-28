/** Смена провайдера в настройках генерации: поля проекта остаются, всё зависящее от провайдера заменяется значениями нового. */
import { mediaProviderInfo, type MediaKind } from './media-providers';
import type { ImageGenerationSettings, VideoGenerationSettings } from './types';

/**
 * Поля, которые задаёт сам проект и которые не зависят от провайдера: требования к клипу и к оригиналам.
 * Остальные параметры относятся к сервису, при переходе к другому сервису они сбрасываются.
 */
export const PROJECT_GENERATION_FIELDS: Readonly<Record<MediaKind, readonly string[]>> = {
  // Разрешение, пропорции и правило длительности — требования к видео клипа; провайдер их только проверяет.
  video: ['resolution', 'aspect_ratio', 'duration_rule', 'watermark'],
  image: ['watermark']
};

/** Настройки после явного выбора другого провайдера: поля проекта сохраняются, остальные берутся из значений по умолчанию нового провайдера. */
export function switchGenerationProvider<T extends VideoGenerationSettings | ImageGenerationSettings>(kind: MediaKind, value: T, provider: string): T {
  const kept = Object.fromEntries(Object.entries(value).filter(([key]) => PROJECT_GENERATION_FIELDS[kind].includes(key)));
  const info = mediaProviderInfo(provider, kind);
  // Значения по умолчанию не перекрывают поля проекта: провайдер получает требования проекта как есть.
  const defaults = info?.requestParameters ? (info.defaults[kind] ?? {}) : {};
  const next: Record<string, unknown> = { ...defaults, ...kept, provider, provider_selected: true };
  // При смене подключения того же сервиса сохраняем и конкретную модель, и явный автоматический выбор.
  // Недоступный ID останется виден в форме до выбора пользователем другой модели.
  if (info?.modelFamily && info.modelFamily === mediaProviderInfo(value.provider, kind)?.modelFamily) next.model = value.model;
  // Сохранение сливает форму с файлом и удаляет только поля, явно переданные как undefined
  // (projects.saveSettings): сброшенное поле прежнего провайдера без такой пометки вернулось бы из файла.
  const dropped = Object.fromEntries(
    Object.keys(value)
      .filter((key) => !(key in next))
      .map((key) => [key, undefined])
  );
  return { ...dropped, ...next } as T;
}
