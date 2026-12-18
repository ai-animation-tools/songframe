import { projectTexts } from '@shared/texts/project';
/** Подсказка следующего действия по текущему состоянию проекта. */

import type { ScenarioWorkflowView } from '@shared/scenario-workflow';
import { ANCHORS, ANCHOR_PARAM } from '../../components/linkTargets';
import { hasCastImage, pendingStep, type ScenarioStep } from '../../scenarioSteps';
import type { ProjectState, ProjectStatus } from '@shared/types';

interface NextStep {
  title: string;
  text: string;
  action?: { label: string; to: string };
}

const t = projectTexts.nextStep;

/** Для нового клипа важны решения автора. По одному наличию файлов их определить нельзя. */
function preparation(status: ProjectStatus, view?: ScenarioWorkflowView): NextStep {
  const scenario = (title: string, text: string, step?: ScenarioStep): NextStep => ({
    title,
    text,
    action: { label: t.toScenario, to: '/project/scenario' + (step ? '?' + ANCHOR_PARAM + '=' + ANCHORS[step] : '') }
  });
  const pending = view && pendingStep(view);
  if (pending) return scenario(view?.proposal?.status === 'running' ? t.runningTitle : t.responseTitle, view?.proposal?.message || t.responseText, pending);
  const stage = view?.castStage;
  if (stage) {
    if (!stage.storyApproved) return scenario(t.reviewStory, stage.problem || t.storyText, 'story');
    if (!stage.approved) return scenario(t.castingTitle, stage.review || t.castingText, 'cast');
    if (!hasCastImage(stage)) return { title: t.materialsTitle, text: t.materialsText, action: { label: t.toCast, to: '/project/cast' } };
  } else if (!status.checks.treatment) return scenario(t.storyTitle, t.storyText);
  if (!status.checks.timing || view?.timingProblem)
    return { title: t.timingTitle, text: view?.timingProblem || t.timingText, action: { label: t.toTiming, to: '/project/timing' } };
  if (!stage && !status.checks.cast) return { title: t.castTitle, text: t.castText, action: { label: t.toCast, to: '/project/cast' } };
  if (view?.problems.length && !view.canStartScenes) return scenario(t.checkTitle, view.problems[0], 'plans');
  return stage ? scenario(t.plansTitle, t.plansText, 'plans') : scenario(t.scenesTitle, t.scenesText, 'plans');
}

/** Готовые планы сохраняют производственный маршрут даже без отдельного сюжета. */
export function nextStep(status: ProjectStatus, view?: ScenarioWorkflowView): NextStep {
  if (status.state === 'sourced' || status.state === 'timed') return preparation(status, view);
  const steps: Record<Exclude<ProjectState, 'sourced' | 'timed'>, NextStep> = {
    invalid: { title: t.invalidTitle, text: t.invalidText },
    empty: { title: t.sourcesTitle, text: t.sourcesText, action: { label: t.toSources, to: '/project/sources' } },
    scripted: {
      title: projectTexts.nextStep.productionTitle,
      text: projectTexts.nextStep.productionText,
      action: { label: projectTexts.nextStep.toProduction, to: '/project/production' }
    },
    in_production: {
      title: projectTexts.nextStep.scenes({ done: status.checks.shotsDone, total: status.checks.shotsTotal }),
      text: status.problems.length ? status.problems.join(' ') : projectTexts.nextStep.continueProduction,
      action: { label: projectTexts.nextStep.toProduction, to: '/project/production' }
    },
    complete: {
      title: projectTexts.nextStep.completeTitle,
      text: projectTexts.nextStep.completeText,
      action: { label: projectTexts.nextStep.toProduction, to: '/project/production' }
    }
  };
  return steps[status.state];
}
