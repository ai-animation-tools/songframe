/** Сохранённый возврат подставляется в явную доработку, не запуская агента при показе панели. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProductionWorkflowView } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { commonTexts } from '@shared/texts/common';
import { button, findButton } from '../../../testing/productionButtons';
import { workflowProposal } from '../../../testing/productionWorkflowStories';
import { BUSY_REASON } from '../constants';
import { agentTitle } from '@shared/agent-providers';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_AGENT_PROVIDER, testAgentProviderInfo } from '@shared/testing/media-provider';
import { ProductionWorkflowPanel } from './ProductionWorkflowPanel';

let restoreProvider: () => void;
beforeAll(() => {
  restoreProvider = registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo);
});
afterAll(() => restoreProvider());

const workflow = vi.hoisted(() => ({
  view: null as ProductionWorkflowView | null,
  busy: false,
  error: null as string | null,
  start: vi.fn(),
  cancel: vi.fn(),
  generateFrames: vi.fn(),
  importFrames: vi.fn(),
  apply: vi.fn(),
  discard: vi.fn()
}));
// Повтор проверяется по кнопке задания; содержимое предложения к нему не относится.
vi.mock('./ProductionProposalDialog', () => ({ ProductionProposalDialog: () => null }));
const app = vi.hoisted(() => ({ agentProvider: 'codex' as 'codex' | 'claude' | null }));
vi.mock('../../../state', () => ({
  useApp: () => ({
    agentProvider: app.agentProvider,
    aiAccess: {
      agent: { selected: true, available: true, provider: 'codex', message: '' },
      image: { selected: true, available: true, provider: 'test', message: '' },
      video: { selected: true, available: true, provider: 'test', message: '' }
    }
  })
}));

const savedNote = 'Уточнить движение героя.\nСохранить одежду и положение камеры.';
const render = (overrides: Partial<Parameters<typeof ProductionWorkflowPanel>[0]> = {}): string =>
  renderToStaticMarkup(
    createElement(ProductionWorkflowPanel, {
      workflow: workflow as unknown as Parameters<typeof ProductionWorkflowPanel>[0]['workflow'],
      packageDir: '/fixture/package',
      decisionToken: 'returned-note-2',
      decision: { stage: 'prompt_review', verdict: 'revise', note: savedNote },
      packageBusy: false,
      reviseOpen: true,
      onReviseOpen: vi.fn(),
      onAcceptProposal: vi.fn(),
      onReviseProposal: vi.fn(),
      ...overrides
    })
  );
const texts = productionTexts.productionWorkflowPanel;
const action = (html: string) => button(html, texts.revise);

beforeEach(() => {
  vi.clearAllMocks();
  app.agentProvider = 'codex';
  workflow.busy = false;
  workflow.error = null;
  workflow.view = {
    project: '/fixture',
    shot: 'M44',
    packageDir: '/fixture/package',
    busy: false,
    stage: 'prompt_review',
    canPrepare: false,
    canContinue: false,
    canRevise: true,
    canGenerateFrames: false,
    paid: false,
    reasons: { prepare: 'сценарий не утверждён', continue: null, frames: 'опоры уже приняты' },
    derivedFrom: null,
    imageProvider: 'test',
    framePrompts: [],
    nextFrame: null,
    approvedFrameIds: [],
    problems: [],
    proposal: null,
    job: null
  };
});

describe('Явный запуск доработки плана', () => {
  it('подставляет сохранённый многострочный текст и называет отдельное действие запуска', () => {
    const html = render();
    expect(html).toContain(texts.savedNote);
    expect(html).toContain(savedNote);
    expect(html).toContain(texts.noteHint);
    expect(action(html)).not.toContain('disabled=""');
    expect(action(html)).toContain('Codex');
    expect(workflow.start).not.toHaveBeenCalled();
    expect(workflow.generateFrames).not.toHaveBeenCalled();
  });

  it.each([{ packageBusy: true }, { workflowBusy: true }])('сохраняет замечание и блокирует запуск при занятости: %j', (busy) => {
    workflow.busy = !!busy.workflowBusy;
    const html = render({ packageBusy: !!busy.packageBusy });
    expect(html).toContain(savedNote);
    expect(action(html)).toContain('disabled=""');
    expect(action(html)).toContain(BUSY_REASON);
    expect(workflow.start).not.toHaveBeenCalled();
  });

  it.each(['', ' \n\t '])('не разрешает запуск с пустым замечанием %j', (note) => {
    const html = render({ decision: { stage: 'prompt_review', verdict: 'revise', note } });
    expect(action(html)).toContain('disabled=""');
    expect(action(html)).toContain(texts.noteReason);
    expect(workflow.start).not.toHaveBeenCalled();
  });

  it('не подставляет замечание другого ответа и оставляет пустой ввод доработки', () => {
    const html = render({ decision: { stage: 'prompt_review', verdict: 'approve', note: savedNote } });
    expect(html).not.toContain(savedNote);
    expect(html).toContain(texts.note);
    expect(action(html)).toContain('disabled=""');
  });

  it('сворачивает доработку за кнопкой, пока нет сохранённого замечания', () => {
    const html = render({ reviseOpen: false, decision: null });
    expect(html).not.toContain('<textarea');
    expect(button(html, texts.reviseOpen)).not.toContain('disabled=""');
  });

  it('блокирует подготовку промпта с причиной на кнопке и рядом, а при открытом вопросе скрывает действие', () => {
    const view = workflow.view!;
    view.nextStage = 'prompt';
    const reason = 'Сначала утвердите опоры <&>.';
    view.reasons.continue = reason;
    const html = render({ reviseOpen: false, decision: null });
    const prepare = button(html, texts.continuePrompt);
    expect(prepare).toContain('disabled=""');
    expect(prepare).toContain(renderToStaticMarkup(reason));
    expect(html).toContain('>' + renderToStaticMarkup(reason) + '<');
    expect(findButton(html, texts.reviseOpen)).toBeUndefined();
    expect(findButton(render({ questionOpen: true }), texts.continuePrompt)).toBeUndefined();
    expect(workflow.start).not.toHaveBeenCalled();
  });

  it('возвращённое замечание открывается без повторного ввода даже при следующем шаге промпта', () => {
    workflow.view!.nextStage = 'prompt';
    const html = render({ reviseOpen: false });
    expect(html).toContain(savedNote);
    expect(action(html)).not.toContain('disabled=""');
    expect(workflow.start).not.toHaveBeenCalled();
  });

  it('замечание к опоре не подставляет в текстовую доработку', () => {
    const html = render({ decision: { stage: 'keyframes_review', verdict: 'revise', note: savedNote } });
    expect(html).not.toContain(savedNote);
    expect(action(html)).toContain('disabled=""');
  });

  it.each(['forbidden', 'proposal', 'question'])('скрывает недоступную доработку при условии %s', (condition) => {
    workflow.view!.canRevise = condition !== 'forbidden';
    if (condition === 'proposal') workflow.view!.proposal = workflowProposal('prompt');
    const html = render({ questionOpen: condition === 'question' });
    expect(findButton(html, texts.revise)).toBeUndefined();
    expect(html).not.toContain('<textarea');
    expect(workflow.start).not.toHaveBeenCalled();
  });

  it('показывает на повторе опор знак исполнителя провайдера изображений, а не выбранного агента', () => {
    app.agentProvider = 'claude';
    const view = workflow.view!;
    view.canRevise = false;
    view.imageProvider = TEST_AGENT_PROVIDER;
    view.proposal = { id: 'frames-1', stage: 'frames' } as NonNullable<ProductionWorkflowView['proposal']>;
    view.job = {
      schemaVersion: 1,
      id: 'job-1',
      sequence: 1,
      project: '/fixture',
      // Источник знака — реестр провайдера изображений, даже если журнал задания хранит другого агента.
      provider: 'claude',
      task: 'Опоры M44',
      permissions: 'workspace-write',
      inputHashes: { prompt: 'p', context: 'c' },
      status: 'failed',
      phase: 'done',
      startedAt: '2026-10-28T10:00:00.000Z',
      finishedAt: '2026-10-28T10:01:00.000Z',
      exitCode: 1,
      result: '',
      log: ''
    };
    const html = render();
    expect(button(html, commonTexts.retry)).toContain(`title="${agentTitle(testAgentProviderInfo.executor!)}"`);
  });
});

describe('Части панели в шагах пути', () => {
  const job: NonNullable<ProductionWorkflowView['job']> = {
    schemaVersion: 1,
    id: 'job-description',
    sequence: 1,
    project: '/fixture',
    provider: 'codex',
    task: 'ai-clip-scene:M44:description',
    permissions: 'read-only',
    inputHashes: { prompt: 'p', context: 'c' },
    status: 'completed',
    phase: 'done',
    startedAt: '2026-10-28T10:00:00.000Z',
    finishedAt: '2026-10-28T10:01:00.000Z',
    exitCode: 0,
    result: '',
    log: ''
  };

  it.each([
    ['description', texts.reviseOpenFor.description, texts.noteFor.description],
    ['prompt', texts.reviseOpenFor.prompt, texts.noteFor.prompt]
  ] as const)('называет доработку этапом %s', (stage, button, field) => {
    workflow.view!.reviseStage = stage;
    expect(render({ reviseOpen: false, decision: null })).toContain(button);
    expect(render({ decision: null })).toContain(field);
  });

  it('показывает задание и доработку только в экземпляре их шага', () => {
    const view = workflow.view!;
    view.reviseStage = 'description';
    view.job = job;
    view.proposal = { id: 'description-1', stage: 'description', status: 'applied' } as NonNullable<ProductionWorkflowView['proposal']>;
    const owner = render({ reviseOpen: false, decision: null, parts: { current: false, job: true, revise: true, error: true } });
    expect(owner).toContain('ai-clip-scene:M44:description');
    expect(owner).toContain(texts.reviseOpenFor.description);
    const current = render({ reviseOpen: false, decision: null, parts: { current: true, job: false, revise: false, error: false } });
    expect(current).not.toContain('ai-clip-scene:M44:description');
    expect(findButton(current, texts.reviseOpenFor.description)).toBeUndefined();
    expect(findButton(current, texts.reviseOpen)).toBeUndefined();
  });

  it('показывает ошибку запуска только в одном экземпляре', () => {
    workflow.error = 'Ошибка запуска <&>.';
    const parts = { current: true, job: true, revise: true, error: true };
    const owner = render({ parts });
    expect(owner).toContain('MuiAlert-standardError');
    expect(owner).toContain(renderToStaticMarkup(workflow.error));
    expect(render({ parts: { ...parts, error: false } })).not.toContain(renderToStaticMarkup(workflow.error));
    expect(owner).toContain(savedNote);
  });
});
