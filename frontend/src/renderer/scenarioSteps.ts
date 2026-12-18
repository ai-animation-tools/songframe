/** Один и тот же адрес ожидающего ответа нужен на странице проекта и в сценарии. */
import type { CastStage, ScenarioWorkflowView } from '@shared/scenario-workflow';

export type ScenarioStep = 'story' | 'cast' | 'plans';

/** Прежнее предложение частей, доработка и границы открываются в блоке планов. */
export function pendingStep(view: ScenarioWorkflowView): ScenarioStep | null {
  const p = view.proposal;
  if (!p || (p.status !== 'ready' && p.status !== 'running')) return null;
  return p.pass === 'story' || p.pass === 'cast' ? p.pass : 'plans';
}

/** Для подробных планов достаточно одного выбранного вида на весь состав. */
export function hasCastImage(stage: CastStage): boolean {
  return !!stage.current?.entities.some((entity) => entity.images.length);
}
