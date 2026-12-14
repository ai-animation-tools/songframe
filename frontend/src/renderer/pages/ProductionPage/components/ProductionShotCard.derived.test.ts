import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ShotProduction } from '@shared/types';
import { componentsTexts } from '@shared/texts/components';
import { productionTexts } from '@shared/texts/production';
import { buttonHint } from '../../../components/buttonHint';
import { ProductionShotCard } from './ProductionShotCard';

// Закрытое меню не попадает в SSR. Как в productionRetry.test.ts, оставляем его пункты в разметке.
vi.mock('@mui/material', async (original) => ({
  ...(await original<typeof import('@mui/material')>()),
  Menu: ({ children }: { children: ReactNode }) => createElement('ul', null, children)
}));

const shot: ShotProduction = {
  id: 'M02',
  title: 'Производный',
  original: 'Постановка',
  start: 3,
  end: 6,
  lipsync: false,
  state: 'completed',
  stageLabel: '',
  regenerateProblem: null,
  derivedFrom: 'M01',
  attention: null,
  asset: { dir: '/M02', video: '/M02/clip.mp4', original: '/M02/original.mp4' },
  packages: []
};
function render(current = shot) {
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(ProductionShotCard, {
        shot: current,
        busy: false,
        onRegenerate: vi.fn()
      })
    )
  );
}
beforeEach(() => vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => `songframe-file://${path}` } } }));
afterEach(() => vi.unstubAllGlobals());

describe('принятый комплект производного плана', () => {
  it('оставляет просмотр принятого результата и переход к постановке, убирая повтор генерации', () => {
    const html = render();
    expect(html).toContain('src="songframe-file:///M02/clip.mp4"');
    expect(html).toContain('src="songframe-file:///M02/original.mp4"');
    const scenario = componentsTexts.shot.pages.scenario;
    const label = renderToStaticMarkup(scenario.label);
    const action = html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g)?.find((markup) => markup.includes(label));
    const hint = buttonHint(componentsTexts.shot.openPlan({ shot: shot.id, title: scenario.title }), null);
    expect(action).toContain(`title="${renderToStaticMarkup(hint)}"`);
    expect(action).not.toContain('disabled=""');
    const retry = renderToStaticMarkup(productionTexts.planPath.retryFromRequest);
    expect(html).not.toContain(retry);
    expect(render({ ...shot, derivedFrom: null })).toContain(retry);
    expect(html).toContain('href="/project/production?shot=M01"');
    const text = html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<[^>]*>/g, '');
    expect(text).toContain(renderToStaticMarkup(productionTexts.derivedShotNotice.description.replace('{source}', 'M01')));
  });

  it('для устаревшего источника показывает конкретную причину вместо сообщения о правке постановки', () => {
    const staleReason = 'Принятый клип источника M01 заменён.';
    const html = render({ ...shot, state: 'stale', staleReason });
    const fallback = renderToStaticMarkup(productionTexts.productionShotCard.stale);
    expect(html).toContain(`>${renderToStaticMarkup(staleReason)}<`);
    expect(html).not.toContain(fallback);
    expect(render({ ...shot, state: 'stale' })).toContain(fallback);
  });
});
