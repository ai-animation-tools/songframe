import { scenarioTexts } from '@shared/texts/scenario';
import type { BriefResult, PreviousFolder, ScenesFile } from '@shared/types';
import type { ShotsSaveRequest } from '../../components/ScenesSaveDialog';

export interface EntityOption {
  id: string;
  label: string;
}

export type ScenarioBrief = { before: BriefResult; after: BriefResult } | null;

/** План, к которому нужно прокрутить реестр: к редактору постановки (переход с другой страницы) или к блоку состояния (источник значения врезки). */
export interface ShotReveal {
  shot: string;
  target: 'shot' | 'state';
  /** Сущность и блок состояния, которые раскрываются при переходе из врезки. */
  entity?: string;
  phase?: 'before' | 'after';
}

/** Переход из врезки к месту правки значения: план, сущность и блок состояния. */
export type OpenShotState = (shot: string, entity?: string, phase?: 'before' | 'after') => void;

/** Якорь списка проблем сценария (над частями, пока планов нет, иначе над планами): чип панели прокручивает к нему. */
export const SCENE_PROBLEMS_ID = 'scenario-scene-problems';

/** Сохранение сценария, ждущее подтверждения: черновик и затронутые планы на момент расчёта. */
export type ScenesSaveRequest = ShotsSaveRequest & ScenarioDraft;

/** Список и постановка фиксируются вместе до расчёта последствий.
 * Без документа доступна только адресная запись списка. */
export type ScenarioDraft =
  | { scenes: ScenesFile; folders: PreviousFolder[]; foldersChanged: boolean; foldersOnly: false }
  | { scenes: ScenesFile | null; folders: PreviousFolder[]; foldersChanged: true; foldersOnly: true };

/** Причина недоступности «Сохранить без производства»: черновик не затрагивает планы с материалами. */
export const KEEP_NOTHING_REASON = scenarioTexts.save.keepNothingReason;
