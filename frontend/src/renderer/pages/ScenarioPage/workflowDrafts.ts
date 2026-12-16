import type { PreviousFolder, ScenarioView, ScenesFile, ScenesSaveMode } from '@shared/types';
import type { ScenarioDraft } from './types';

/** Когда автор изменил только список, восстановление не должно заменять постановку
 * из проекта старой копией. Без папок страховка по-прежнему содержит сам документ. */
export type ScenarioBackup = ScenesFile | null | { document: ScenesFile | null; folders: PreviousFolder[] };

/** Пустой список тоже сохраняется, если автор удалил последнюю строку. */
export function scenarioBackup(document: ScenesFile | null, folders: PreviousFolder[], includeFolders: boolean): ScenarioBackup {
  return includeFolders ? { document, folders } : document;
}

/** Папки передаются отдельно, чтобы локальные пути не попали в документ даже при совместной записи. */
export async function publishDraft(project: string, draft: ScenarioDraft, mode: ScenesSaveMode, keep: string[], version: string): Promise<ScenesFile> {
  const { scenes, folders, foldersChanged, foldersOnly } = draft;
  if (foldersChanged) return window.api.scenario.saveWithPrevious(project, foldersOnly ? null : scenes, folders, mode, keep, version);
  return mode === 'production' && keep.length
    ? window.api.scenario.saveScenesKeeping(project, scenes, keep, version)
    : window.api.scenario.saveScenes(project, scenes, mode, version);
}

/** Только полная запись заменяет карту references картой кастинга. */
export function scenesSavedView(
  current: ScenarioView | null,
  saved: ScenesFile,
  previousFolders = current?.previousFolders,
  foldersOnly = false
): ScenarioView | null {
  if (!current || !previousFolders) return null;
  return { ...current, scenes: saved, previousFolders, referencesStale: foldersOnly && current.referencesStale };
}
