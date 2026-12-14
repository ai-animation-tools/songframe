import { createElement, type ComponentProps } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DerivedShotView } from '@shared/derived-shot';
import { commonTexts } from '@shared/texts/common';
import { derivedShotTexts as texts } from '@shared/texts/derived-shot';
import type { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { buttonHint } from '../../../components/buttonHint';
import type { useDerivedShot } from '../useDerivedShot';
import { derivedActionReasons, recipeDraft } from '../derivedRecipeForm';
import { DerivedShotPanel } from './DerivedShotPanel';

type Confirmation = ComponentProps<typeof ConfirmationDialog>;
const fixture = vi.hoisted(() => ({ form: null as ReturnType<typeof useDerivedShot> | null, confirmation: null as Confirmation | null }));
vi.mock('../useDerivedShot', () => ({ useDerivedShot: () => fixture.form }));
// Портал не попадает в SSR; проверяем переданные видимому подтверждению последствия и обычную локальную кнопку.
vi.mock('../../../components/ConfirmationDialog', () => ({
  ConfirmationDialog: (props: Confirmation) => {
    fixture.confirmation = props;
    return props.open ? createElement('section', null, props.title, props.description) : null;
  }
}));
function view(): DerivedShotView {
  const recipe = { mode: 'fit', start_frame: 0, end_frame_exclusive: 45 } as const;
  return {
    project: '/project',
    shot: 'M02',
    title: 'Цель',
    action: 'Олег <не телепортируется>',
    sourceShot: 'M01',
    sourceTitle: 'Источник',
    sourcePath: '/source.mp4',
    sourceVersion: 'source-v2',
    sourceFrames: 300,
    targetFrames: 90,
    recipe,
    job: null,
    problem: null,
    toolsProblem: null,
    targetVersion: 'target-absent',
    hasAsset: false,
    targetExists: false,
    preview: {
      id: 'preview',
      videoPath: '/preview.mp4',
      candidatePath: '/candidate',
      resultToken: 'token',
      recipe,
      frames: 90,
      fresh: true,
      accepted: false,
      problem: null
    }
  };
}
function form(next = view(), busy = false) {
  const draft = recipeDraft(next.recipe);
  fixture.form = {
    view: next,
    draft,
    busy,
    pending: false,
    error: null,
    reasons: derivedActionReasons(next, draft, busy),
    retry: vi.fn(),
    change: vi.fn(),
    reset: vi.fn(),
    save: vi.fn(),
    build: vi.fn(),
    requestAccept: vi.fn(),
    replacement: false,
    closeReplacement: vi.fn(),
    confirmReplacement: vi.fn()
  };
  return fixture.form;
}
function render(): string {
  return renderToStaticMarkup(createElement(MemoryRouter, null, createElement(DerivedShotPanel, { project: '/project', shot: 'M02', onApplied: vi.fn() })));
}
function button(html: string, label: string) {
  const caption = renderToStaticMarkup(label);
  const button = [...html.matchAll(/<button\b[^>]*>[\s\S]*?<\/button>/g)].find(([markup]) => markup.includes(caption));
  if (!button) throw new Error(`Нет кнопки ${label}`);
  return button[0];
}
beforeEach(() => {
  vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => `songframe-file://${path}` } } });
  form();
});

afterEach(() => vi.unstubAllGlobals());

describe('панель производного плана', () => {
  it('показывает источник, точную длину, явное замедление и два самостоятельных действия', () => {
    const html = render();
    expect(html).toContain('Источник: M01 · Источник');
    expect(html).toContain('Цель: 90 кадров · 3.000 с · 30 FPS');
    expect(html).toContain('скорость 0.500×. Движение будет замедлено.');
    expect(html).toContain('Олег &lt;не телепортируется&gt;');
    expect(html).toContain('aria-label="Принятый клип источника"');
    expect(html).toContain('aria-label="Предпросмотр производного плана"');
    expect(html).toContain('src="songframe-file:///source.mp4?v=source-v2"');
    expect(html).toContain('src="songframe-file:///preview.mp4"');
    expect(button(html, texts.rebuild)).not.toContain('disabled=""');
    expect(button(html, texts.accept)).not.toContain('disabled=""');
    expect(html).not.toContain('Codex');
    expect(html).not.toContain('Claude');
    expect(fixture.form!.build).not.toHaveBeenCalled();
    expect(fixture.form!.requestAccept).not.toHaveBeenCalled();
  });

  it('показывает устаревший кандидат, причину блокировки и оставляет повтор сборки доступным', () => {
    const problem = 'Клип источника изменился.';
    form({ ...view(), preview: { ...view().preview!, fresh: false, problem } });
    const html = render();
    // Подсказка кнопки остаётся в HTML даже при потере видимого предупреждения.
    expect(html).toContain(`>${renderToStaticMarkup(problem)}<`);
    expect(html).toContain('src="songframe-file:///preview.mp4"');
    expect(button(html, texts.accept)).toContain('disabled=""');
    expect(button(html, texts.accept)).toContain(`title="${renderToStaticMarkup(buttonHint(undefined, problem))}"`);
    expect(button(html, texts.rebuild)).not.toContain('disabled=""');
  });

  it('при выполнении задания оставляет просмотр, блокируя повторные операции с объяснением', () => {
    form(view(), true);
    const html = render();
    expect(html).toContain('src="songframe-file:///preview.mp4"');
    for (const label of [texts.rebuild, texts.accept, commonTexts.save]) {
      const action = button(html, label);
      expect(action).toContain('disabled=""');
      expect(action).toContain(`title="${renderToStaticMarkup(buttonHint(undefined, texts.busy))}"`);
    }
  });

  it('для замены передаёт общему подтверждению последствия и обычную локальную кнопку', () => {
    const current = form({ ...view(), hasAsset: true, targetExists: true });
    current.replacement = true;
    const html = render();
    expect(button(html, texts.replace)).not.toContain('disabled=""');
    expect(fixture.confirmation?.open).toBe(true);
    expect(fixture.confirmation?.description).toBe(texts.replaceDescription({ shot: 'M02' }));
    expect(fixture.confirmation?.confirmColor).toBe('error');
    expect(fixture.confirmation?.confirmLabel).toBe(texts.replace);
    expect(fixture.confirmation?.confirmDisabled).toBe(false);
    expect(fixture.confirmation?.confirmAgent).toBeUndefined();
    expect(current.confirmReplacement).not.toHaveBeenCalled();
    fixture.confirmation!.onConfirm();
    expect(current.confirmReplacement).toHaveBeenCalledOnce();
    expect(current.requestAccept).not.toHaveBeenCalled();
  });
});
