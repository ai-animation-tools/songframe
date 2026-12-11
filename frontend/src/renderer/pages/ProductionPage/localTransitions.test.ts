/** Незавершённый возврат показывает единственное локальное действие, без новой отправки или загрузки. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { PackageView, ShotProduction } from '@shared/types';
import { productionTexts } from '@shared/texts/production';
import { PackageResume } from './components/PackageResume';
import { PackageRequest } from './components/PackageRequest';
import { planPath } from './planPath';

const unchanged = (): void => {};
const recoveryPackage = (kind: 'image' | 'video', stage: string): PackageView =>
  ({
    dir: '/synthetic/plan/batches/M08-attempt-01',
    relative: 'plan/batches/M08-attempt-01',
    shot: 'M08',
    stage,
    keyframes: [],
    request: {
      kind,
      provider: 'test',
      attemptStatus: 'prepared',
      generationId: null,
      manualResult: false,
      notCreatedRecovery: true,
      inputs: [],
      parameters: {},
      downloads: []
    },
    pendingDecision: { stage: kind === 'image' ? 'image_request_choice' : 'request_choice', question: 'Отправить?', options: ['send', 'park'] }
  }) as unknown as PackageView;

describe('локальный возврат к запросу', () => {
  it.each([
    ['video', 'submitted'],
    ['video', 'request_choice'],
    ['image', 'image_submitted'],
    ['image', 'image_request_choice']
  ] as const)('показывает завершение %s на этапе %s', (kind, stage) => {
    const pkg = recoveryPackage(kind, stage);
    const path = planPath({ id: 'M08', packages: [pkg] } as ShotProduction, pkg, null);
    expect(path.current).toBe(kind === 'image' ? 'frames' : 'request');
    expect(path.now).toContain(productionTexts.packageResume.finishReset);
    const markup = renderToStaticMarkup(
      createElement(PackageResume, { pkg, busy: false, providerAvailable: false, onResume: unchanged, onAttach: unchanged, onNotCreated: unchanged })
    );
    expect(markup).toContain(productionTexts.packageResume.finishReset);
    expect(markup).toContain(productionTexts.packageResume.resetPending);
    expect(markup).not.toContain(productionTexts.packageResume.upload);
    expect(markup).not.toContain(productionTexts.packageResume.resume);
    expect(markup).not.toContain(productionTexts.packageResume.notCreatedTitle);
  });
  it.each([false, true])('сохраняет доступность и причину при busy=%s', (busy) => {
    const markup = renderToStaticMarkup(
      createElement(PackageResume, {
        pkg: recoveryPackage('video', 'submitted'),
        busy,
        busyReason: 'Сохраняется вопрос',
        providerAvailable: false,
        onResume: unchanged,
        onAttach: unchanged,
        onNotCreated: unchanged
      })
    );
    expect(markup.includes('disabled=""')).toBe(busy);
    if (busy) expect(markup).toContain('Сохраняется вопрос');
  });
  it('прячет отдельную отправку до завершения возврата даже без pending', () => {
    const pkg = recoveryPackage('video', 'request_choice');
    pkg.pendingDecision = null;
    const markup = renderToStaticMarkup(createElement(PackageRequest, { pkg, busy: false, providerAvailable: true, onSubmit: unchanged }));
    expect(markup).not.toContain(productionTexts.packageRequest.send);
  });
});
