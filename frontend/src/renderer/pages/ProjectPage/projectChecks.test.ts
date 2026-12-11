/** Карточка готовности не включает самостоятельную пробу в обязательные признаки проекта. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import type { ProjectStatus } from '@shared/types';
import { ProjectChecksCard } from './components/ProjectChecksCard';

it('показывает принятые планы без требований к аниматику', () => {
  const status: ProjectStatus = {
    path: '/synthetic/project',
    state: 'complete',
    name: 'Готовые планы',
    animaticVideo: 'animatic.mp4',
    fps: 24,
    problems: [],
    checks: { marker: true, sources: true, timing: true, cast: true, treatment: true, scenes: true, shotsTotal: 2, shotsDone: 2 }
  };
  const markup = renderToStaticMarkup(createElement(ProjectChecksCard, { status }));
  expect(markup).toContain('Принятые планы');
  expect(markup).toContain('2 из 2');
  expect(markup).not.toMatch(/аниматик/i);
});
