/** Подсказки следующего шага ведут к кнопкам приложения, а не к ручному запуску агента. */
import { describe, expect, it } from 'vitest';
import { projectTexts } from '@shared/texts/project';
import { timingEditorTexts } from '@shared/texts/timing-editor';
import type { ProjectState, ProjectStatus } from '@shared/types';
import { scenarioWorkflowView, scenarioDocuments, scenarioProposal } from '../../testing/scenarioWorkflowStories';
import { nextStep } from './nextStep';

const status = (state: ProjectState, checks: Partial<ProjectStatus['checks']> = {}): ProjectStatus => ({
  path: '/project',
  state,
  name: 'Клип',
  animaticVideo: null,
  fps: 30,
  checks: {
    marker: true,
    sources: true,
    timing: state !== 'sourced',
    cast: false,
    treatment: false,
    scenes: false,
    shotsTotal: 0,
    shotsDone: 0,
    ...checks
  },
  problems: []
});

const texts = projectTexts.nextStep;
const planned = { cast: true, treatment: true, scenes: true, shotsTotal: 3 };

describe('Следующий шаг проекта', () => {
  it.each(['sourced', 'timed'] as const)('без частей начинает с сюжета даже при наличии карточек (%s)', (state) => {
    expect(nextStep(status(state, { cast: true }))).toEqual({
      title: texts.storyTitle,
      text: texts.storyText,
      action: { label: texts.toScenario, to: '/project/scenario' }
    });
  });

  it('без отдельного сюжета сохраняет переход по готовым частям', () => {
    expect(nextStep(status('timed', { cast: true, treatment: true })).action?.to).toBe('/project/scenario?anchor=scenario-plans');
    expect(nextStep(status('timed', { treatment: true })).action?.to).toBe('/project/cast');
  });

  it('переходит от сюжета к составу, разметке и планам по фактической готовности', () => {
    const project = status('timed', { cast: true });
    const view = scenarioWorkflowView(project.path);
    const current = scenarioDocuments().cast!;
    const stage = {
      problem: 'Изменилась идея клипа.',
      storyApproved: false,
      review: '',
      approved: false,
      current,
      references: [],
      locations: [],
      versions: [],
      message: '',
      draft: ''
    };
    view.castStage = stage;
    expect(nextStep(project, view)).toMatchObject({ title: texts.reviewStory, text: stage.problem });
    stage.problem = '';
    stage.storyApproved = true;
    expect(nextStep(project, view).action?.to).toBe('/project/scenario?anchor=scenario-cast');
    stage.approved = true;
    const images = current.entities[0].images;
    current.entities[0].images = [];
    expect(nextStep(project, view).action?.to).toBe('/project/scenario?anchor=scenario-plans');
    view.timingProblem = 'Не все строки проверены на слух.';
    expect(nextStep(project, view)).toMatchObject({ title: texts.timingTitle, text: view.timingProblem, action: { to: '/project/timing' } });
    delete view.timingProblem;
    view.canStartScenes = true;
    expect(nextStep(project, view)).toMatchObject({ title: texts.plansTitle, action: { to: '/project/scenario?anchor=scenario-plans' } });
    current.entities[0].images = images;
    expect(nextStep(project, view).title).toBe(texts.plansTitle);
    view.proposal = scenarioProposal('cast');
    expect(nextStep(project, view).action?.to).toBe('/project/scenario?anchor=scenario-cast');
  });

  const production = { label: texts.toProduction, to: '/project/production' };

  it('после подготовки планов открывает производство', () => {
    expect(nextStep(status('scripted', planned))).toEqual({ title: texts.productionTitle, text: texts.productionText, action: production });
  });

  it('до приёмки всех планов показывает прогресс и оставляет переход к производству', () => {
    expect(nextStep(status('in_production', { ...planned, shotsDone: 2 }))).toEqual({
      title: texts.scenes({ done: 2, total: 3 }),
      text: texts.continueProduction,
      action: production
    });
  });

  it('при повторной проверке сценария даже с полным комплектом показывает все причины в исходном порядке', () => {
    // При изменении сценария ComputeWith возвращает проект в производство, сохраняя счётчик принятых планов.
    const problems = ['Check source <&>', 'Review scene 3'];
    const progress = status('in_production', { ...planned, shotsDone: 3 });
    expect(nextStep({ ...progress, problems })).toEqual({
      title: texts.scenes({ done: 3, total: 3 }),
      text: problems.join(' '),
      action: production
    });
  });

  it('все планы приняты без аниматика — можно монтировать', () => {
    expect(nextStep(status('complete', { ...planned, shotsDone: 3 }))).toEqual({
      title: texts.completeTitle,
      text: texts.completeText,
      action: production
    });
  });
});

// Здесь проверяется сама инструкция. Она должна называть кнопку редактора и не требовать ручного запуска агента или приёмки аниматика.
describe('Инструкции следующего шага', () => {
  it('называет кнопку автоматической разметки', () => {
    expect(texts.timingText).toContain(`«${timingEditorTexts.recognize}»`);
    expect(texts.timingText).not.toMatch(/скилл|ai-clip|внешн/i);
  });

  it('не предлагает вызывать скиллы агента вручную', () => {
    for (const text of [texts.castText, texts.storyText, texts.castingText, texts.plansText, texts.scenesText, texts.productionText])
      expect(text).not.toMatch(/\$ai-clip|\/ai-clip|скилл|вручную/i);
  });

  it('не требует приёмки аниматика для монтажа', () => {
    for (const text of [texts.continueProduction, texts.completeText]) expect(text).not.toMatch(/примите аниматик|аниматик.*принят/i);
  });
});
