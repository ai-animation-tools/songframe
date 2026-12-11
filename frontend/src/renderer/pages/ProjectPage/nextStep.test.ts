/** Подсказки следующего шага ведут к кнопкам приложения, а не к ручному запуску агента. */
import { describe, expect, it } from 'vitest';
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
    timing: false,
    cast: false,
    treatment: false,
    scenes: false,
    shotsTotal: 0,
    shotsDone: 0,
    ...checks
  },
  problems: []
});

describe('Подсказка следующего шага', () => {
  it('для разметки называет только кнопку автоматической разметки', () => {
    const step = nextStep(status('sourced'));
    expect(step.text).toContain('«Разметить»');
    expect(step.text).not.toMatch(/скилл|ai-clip|внешн/i);
    expect(step.action?.to).toBe('/project/timing');
  });

  it('не предлагает вызывать скиллы агента вручную', () => {
    const states = [
      status('timed'),
      status('timed', { cast: true }),
      status('timed', { cast: true, treatment: true }),
      status('scripted', { cast: true, treatment: true, scenes: true })
    ];
    for (const value of states) expect(nextStep(value).text).not.toMatch(/\$ai-clip|\/ai-clip|скилл|вручную/i);
  });

  it.each(['in_production', 'complete'] as const)('не делает аниматик обязательным шагом при %s', (state) => {
    const step = nextStep(status(state, { shotsDone: 2, shotsTotal: 2, scenes: true }));
    expect(step.action?.to).toBe('/project/production');
    expect(step.text).not.toMatch(/примите аниматик|аниматик.*принят/i);
    if (state === 'complete') {
      expect(step.title).toBe('Планы готовы к монтажу');
      expect(step.text).toContain('Все планы приняты.');
    }
  });
});
