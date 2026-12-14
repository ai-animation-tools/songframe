/** Опоры согласуются по одной: у каждой видно состояние, утверждённую можно вернуть, пока промпт не утверждён. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { productionTexts } from '@shared/texts/production';
import type { PackageView } from '@shared/types';
import { buttonHint } from '../../../components/buttonHint';
import { PackageKeyframes } from './PackageKeyframes';

const texts = productionTexts.packageKeyframes;
beforeAll(() => {
  vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => `songframe-file://${path}` } } });
});
afterAll(() => vi.unstubAllGlobals());

const fixture = (overrides: Partial<PackageView> = {}): PackageView => ({
  dir: '/fixture/package',
  relative: 'package',
  shot: 'M44',
  stage: 'keyframes_review',
  stageLabel: 'опоры на согласовании',
  waitReason: null,
  mode: null,
  retryOf: null,
  batch: null,
  timing: null,
  keyframes: [
    { id: 'K01', role: 'first', time_seconds: 0, imagePath: '/home/user/.config/songframe/image-jobs/1/K01.png', approved: true },
    { id: 'K02', role: 'middle', time_seconds: 2, imagePath: '/home/user/.config/songframe/image-jobs/1/K02.png', approved: false },
    { id: 'K03', role: 'last', time_seconds: 4, imagePath: null, approved: false }
  ],
  sceneChanged: false,
  keyframeNotes: [
    { id: 1, frame: 'K02', note: 'Куртка как на K01.', scope: 'following', active: true },
    { id: 2, frame: 'K01', note: 'Снятое замечание.', scope: 'frame', active: false }
  ],
  description: null,
  prompt: null,
  request: null,
  pendingDecision: { stage: 'keyframes_review', question: 'Утвердить опору K02?', options: ['approve', 'revise'], frame: 'K02' },
  decision: null,
  preview: [],
  problems: [],
  ...overrides
});

const withVersion = (pkg: PackageView): PackageView => ({
  ...pkg,
  keyframes: pkg.keyframes.map((k) => (k.id === 'K01' ? { ...k, version: 'sha-k01' } : k))
});

const render = (pkg: PackageView): string => renderToStaticMarkup(createElement(PackageKeyframes, { pkg, busy: false, onReopen: vi.fn(), onSetNote: vi.fn() }));

/** Подпись миниатюры тоже содержит статус. Сверяем видимый текст рядом с номером опоры, исключая атрибуты и стили. */
function captions(html: string): string {
  return html.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<[^>]*>/g, '');
}

/** Утверждена только K01. Проверяем, что у кандидата и пустой опоры нет второго действия возврата. */
function reopenButton(html: string): string {
  const label = renderToStaticMarkup(texts.reopen);
  const buttons = [...html.matchAll(/<button\b[^>]*>[\s\S]*?<\/button>/g)].filter(([markup]) => captions(markup) === label);
  expect(buttons).toHaveLength(1);
  return buttons[0][0];
}

describe('Опоры пакета', () => {
  it('добавляет SHA файла опоры к адресу миниатюры, чтобы замена на месте не показала прежнюю картинку', () => {
    const html = render(withVersion(fixture()));
    expect(html).toContain('K01.png?v=sha-k01');
    expect(html).not.toContain('K02.png?v=');
  });

  it('показывает состояние каждой опоры и выделяет опору с вопросом', () => {
    const html = render(fixture());
    const visible = captions(html);
    expect(visible).toContain(renderToStaticMarkup(texts.heading({ approved: 1, frames: 3 })));
    expect(visible).toContain(`K01${renderToStaticMarkup(texts.approved)}`);
    expect(visible).toContain(`K02${renderToStaticMarkup(texts.pending)}`);
    expect(visible).toContain(`K03${renderToStaticMarkup(texts.missing)}`);
    const withoutQuestion = captions(render(fixture({ pendingDecision: null })));
    expect(withoutQuestion).toContain(`K02${renderToStaticMarkup(texts.candidate)}`);
    expect(html).toContain('Открыть крупно: K01');
  });

  it('не выводит абсолютный путь в подписи и перечисляет только действующие замечания', () => {
    const html = render(fixture());
    expect(html).not.toMatch(/>[^<]*image-jobs[^<]*</);
    expect(html).toContain('Куртка как на K01.');
    expect(html).toContain('K02 и следующие опоры');
    expect(html).not.toContain('Снятое замечание.');
    expect(html).toContain('Снять замечание к K02');
  });

  it('разрешает вернуть утверждённую опору, пока видеопромпт не утверждён', () => {
    const purpose = texts.reopenHint({ id: 'K01' });
    const prompt = { path: 'video-prompt.txt', approved: false, text: 'Промпт' };
    for (const pkg of [fixture(), fixture({ prompt })]) {
      const open = reopenButton(render(pkg));
      expect(open).toContain(`title="${renderToStaticMarkup(buttonHint(purpose, null))}"`);
      expect(open).not.toContain('disabled=""');
    }
    const locked = reopenButton(render(fixture({ prompt: { ...prompt, approved: true } })));
    expect(locked).toContain('disabled=""');
    expect(locked).toContain(`title="${renderToStaticMarkup(buttonHint(purpose, texts.promptApproved))}"`);
  });
});
