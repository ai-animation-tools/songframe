/** Подсказки следующего шага ведут к кнопкам приложения, а не к ручному запуску агента. */
import { describe, expect, it } from 'vitest';
import { projectTexts } from '@shared/texts/project';
import { timingEditorTexts } from '@shared/texts/timing-editor';
import type { ProjectState, ProjectStatus } from '@shared/types';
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
  it('после загрузки исходников ведёт к таймингам', () => {
    expect(nextStep(status('sourced'))).toEqual({
      title: texts.timingTitle,
      text: texts.timingText,
      action: { label: texts.toTiming, to: '/project/timing' }
    });
  });

  // Два шага открывают одну страницу сценария. Заголовок и пояснение должны соответствовать уже готовым материалам.
  it.each([
    { checks: {}, title: texts.castTitle, text: texts.castText, label: texts.toCast, to: '/project/cast' },
    { checks: { cast: true }, title: texts.treatmentTitle, text: texts.treatmentText, label: texts.toScenario, to: '/project/scenario' },
    { checks: { cast: true, treatment: true }, title: texts.scenesTitle, text: texts.scenesText, label: texts.toScenario, to: '/project/scenario' }
  ])('после разметки при $checks выбирает нужный раздел и задание', ({ checks, title, text, label, to }) => {
    expect(nextStep(status('timed', checks))).toEqual({ title, text, action: { label, to } });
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
    for (const text of [texts.castText, texts.treatmentText, texts.scenesText, texts.productionText])
      expect(text).not.toMatch(/\$ai-clip|\/ai-clip|скилл|вручную/i);
  });

  it('не требует приёмки аниматика для монтажа', () => {
    for (const text of [texts.continueProduction, texts.completeText]) expect(text).not.toMatch(/примите аниматик|аниматик.*принят/i);
  });
});
