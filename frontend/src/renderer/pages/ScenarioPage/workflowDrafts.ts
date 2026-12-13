import type { ScenarioView, ScenesFile } from '@shared/types';

/**
 * Вид после записи сценария: saveScenes в Go заменяет карту references картой кастинга, поэтому предупреждение
 * об устаревшей карте снимается сразу, без повторного чтения страницы (оно сбросило бы выбор плана).
 */
export function scenesSavedView(current: ScenarioView | null, saved: ScenesFile): ScenarioView | null {
  if (!current) return current;
  return { ...current, scenes: saved, referencesStale: false };
}
