/** Контракт представления различает платный image-запрос, выбор опоры и отдельную приёмку видео. */
import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AiAccess } from '@shared/ai-access';
import type { PackageView, ProductionQuote } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import * as actions from '../../../components/ActionButton';
import { buttonHint } from '../../../components/buttonHint';
import { BUSY_REASON } from '../constants';
import { generationTexts } from '@shared/texts/generation';
import { productionTexts } from '@shared/texts/production';
import { agentTitle } from '@shared/agent-providers';
import { MEDIA_PROVIDERS, mediaProvidersFor, registerMediaProviderForTests } from '@shared/media-providers';
import { ProductionFrameGenerationButton } from './ProductionFrameGenerationButton';
import { PackageRequest } from './PackageRequest';
import { PackageResult } from './PackageResult';
import { PackageResume } from './PackageResume';
import { PackageDecision } from './PackageDecision';
import { SendRequestDialog } from './SendRequestDialog';
import { TEST_AGENT_PROVIDER, TEST_PROVIDER, testAgentProviderInfo, testProviderInfo } from '@shared/testing/media-provider';

// Опоры провайдера-агента исполняет программа из реестра агентов; её знак показывает AgentButton.
const AGENT_EXECUTOR = testAgentProviderInfo.executor!;
let restoreProviders: (() => void)[] = [];
beforeAll(() => {
  restoreProviders = [
    registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo),
    registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo)
  ];
});
afterAll(() => restoreProviders.forEach((restore) => restore()));

// Сохранённый выбор задаётся независимо от поставляемых моделям настроек по умолчанию.
const context = vi.hoisted(() => ({ agentProvider: 'codex' as string | null, aiAccess: null as AiAccess | null, quote: null as ProductionQuote | null }));
vi.mock('../useRequestQuote', () => ({
  useRequestQuote: () => ({ quote: context.quote, error: null, loading: false, refreshQuote: () => {}, consumeQuote: () => {} })
}));
// SSR проверяет содержимое и доступность подтверждения без портала MUI-диалога.
vi.mock('../../../components/ConfirmationDialog', () => ({
  ConfirmationDialog: ({
    open,
    title,
    children,
    confirmDisabled,
    confirmLabel
  }: {
    open: boolean;
    title: ReactNode;
    children: ReactNode;
    confirmDisabled: boolean;
    confirmLabel: string;
  }) =>
    open ? createElement('section', null, title, children, createElement('button', { disabled: confirmDisabled, 'data-confirm': true }, confirmLabel)) : null
}));
vi.mock('../../../state', () => ({ useApp: () => context }));

const unchanged = (): void => {};
const fixture = (kind?: 'image' | 'video'): PackageView => ({
  dir: '/fixture/package',
  relative: 'package',
  shot: 'shot-01',
  stage: kind === 'image' ? 'image_downloaded' : 'downloaded',
  stageLabel: 'Получен результат',
  waitReason: null,
  mode: null,
  retryOf: null,
  batch: null,
  timing: null,
  keyframeNotes: [],
  sceneChanged: false,
  keyframes: [],
  description: null,
  prompt: null,
  pendingDecision: null,
  decision: null,
  preview: [],
  problems: [],
  resultToken: 'result-sha',
  request: {
    dir: '/fixture/request',
    kind,
    provider: TEST_PROVIDER,
    command: kind === 'image' ? 'text_to_image' : 'image_to_video',
    frameId: kind === 'image' ? 'first' : undefined,
    sha256: 'request-sha',
    model: 'fixture-model',
    parameters: {},
    inputs: [],
    attemptStatus: 'downloaded',
    promptText: 'Замороженный промпт',
    generationId: 'generation-id',
    manualResult: false,
    creditsConsumed: 3,
    downloads: ['/fixture/original']
  }
});

beforeEach(() => {
  context.quote = null;
  context.aiAccess = {
    agent: { provider: 'codex', selected: true, available: true, message: '' },
    image: { provider: TEST_AGENT_PROVIDER, selected: true, available: true, message: '' },
    video: { provider: TEST_PROVIDER, selected: true, available: true, message: '' }
  };
  vi.stubGlobal('window', { api: { shell: { fileUrl: (path: string) => `songframe-file://${path}` } } });
});
afterEach(() => vi.unstubAllGlobals());

const frameTexts = productionTexts.productionFrameGenerationButton;
const requestTexts = productionTexts.packageRequest;
const resultTexts = productionTexts.packageResult;
const resumeTexts = productionTexts.packageResume;

// Подпись бывает и в подсказке или тексте диалога. Сверяем саму кнопку, а у доступной вызываем её настоящий обработчик.
function renderActions(element: ReactNode) {
  const spy = vi.spyOn(actions, 'ActionButton');
  try {
    const html = renderToStaticMarkup(element);
    const props = spy.mock.calls.map(([button]) => button);
    const buttons = html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
    const named = (label: string) => buttons.filter((button) => button.includes(`>${renderToStaticMarkup(label)}<`));
    return {
      html,
      named,
      action(label: string, reason?: string, index = 0) {
        const button = named(label)[index];
        expect(button, label).toBeDefined();
        expect(/^<button[^>]*\bdisabled=""/.test(button)).toBe(!!reason);
        const target = props.filter((item) => item.children === label)[index];
        expect(target, label).toBeDefined();
        if (reason) {
          expect(target.disabledReason).toBe(reason);
          expect(button).toContain(`title="${renderToStaticMarkup(buttonHint(target.title, reason))}"`);
        }
        return target;
      }
    };
  } finally {
    spy.mockRestore();
  }
}

function preparedImage() {
  const pkg = fixture('image');
  pkg.stage = 'image_request_choice';
  Object.assign(pkg.request!, { attemptStatus: 'prepared', generationId: null, creditsConsumed: null, downloads: [] });
  return pkg;
}

const requestView = (pkg: PackageView, { onSubmit = vi.fn(), providerAvailable = true, busy = false } = {}) =>
  renderActions(createElement(PackageRequest, { pkg, busy, providerAvailable, onSubmit }));

function resumeView(pkg: PackageView, { providerAvailable = true, busy = false } = {}) {
  const handlers = { onResume: vi.fn(), onAttach: vi.fn(), onNotCreated: vi.fn() };
  return { ...renderActions(createElement(PackageResume, { pkg, busy, providerAvailable, ...handlers })), ...handlers };
}

describe('Генерация опор и результаты изображений', () => {
  it('использует AgentButton для агента, у платного провайдера открывает только подготовку', () => {
    const agent = renderToStaticMarkup(
      createElement(ProductionFrameGenerationButton, { provider: TEST_AGENT_PROVIDER, disabled: false, onGenerate: unchanged })
    );
    expect(agent).toContain(`title="${agentTitle(AGENT_EXECUTOR)}"`);
    expect(agent).not.toMatch(/<button[^>]*disabled/);

    const onGenerate = vi.fn();
    const paid = renderActions(createElement(ProductionFrameGenerationButton, { provider: TEST_PROVIDER, disabled: false, onGenerate }));
    expect(paid.html).not.toContain(agentTitle(AGENT_EXECUTOR));
    expect(paid.named(requestTexts.send)).toHaveLength(0);
    expect(onGenerate).not.toHaveBeenCalled();
    paid.action(frameTexts.prepareRequest({ title: testProviderInfo.title })).onClick!({} as never);
    expect(onGenerate).toHaveBeenCalledOnce();
  });

  it.each(['claude', null])('показывает знак исполнителя на кнопке опор провайдера-агента при агенте %s', (agent) => {
    context.agentProvider = agent;
    try {
      const html = renderToStaticMarkup(
        createElement(ProductionFrameGenerationButton, { provider: TEST_AGENT_PROVIDER, disabled: false, onGenerate: unchanged })
      );
      expect(html).toContain(frameTexts.create({ frame: undefined, title: testAgentProviderInfo.title }));
      expect(html).toContain(`title="${agentTitle(AGENT_EXECUTOR)}"`);
      expect(html).not.toMatch(/<button[^>]*disabled/);
    } finally {
      context.agentProvider = 'codex';
    }
  });

  it('подписывает кнопку опорой, которую создаст следующее задание', () => {
    const agent = renderToStaticMarkup(
      createElement(ProductionFrameGenerationButton, { provider: TEST_AGENT_PROVIDER, frame: 'K02', disabled: false, onGenerate: unchanged })
    );
    const paid = renderToStaticMarkup(
      createElement(ProductionFrameGenerationButton, { provider: TEST_PROVIDER, frame: 'K02', disabled: false, onGenerate: unchanged })
    );
    expect(agent).toContain(frameTexts.create({ frame: 'K02', title: testAgentProviderInfo.title }));
    expect(paid).toContain(frameTexts.prepareRequest({ frame: 'K02', title: testProviderInfo.title }));
  });

  it.each([undefined, 'future-image'])('объясняет недоступность исполнителя %s и предлагает исполнителей изображений', (provider) => {
    const onGenerate = vi.fn();
    const view = renderActions(createElement(ProductionFrameGenerationButton, { provider, disabled: false, onGenerate }));
    const titles = mediaProvidersFor('image').map((id) => MEDIA_PROVIDERS[id].title);
    expect(titles).toContain(testProviderInfo.title);
    expect(titles).toContain(testAgentProviderInfo.title);
    const choices = frameTexts.alternatives({ preceding: titles.slice(0, -1).join(', '), last: titles.at(-1) });
    const problem = provider ? frameTexts.unsupported({ provider }) : frameTexts.missing;
    expect(view.action(frameTexts.createFrames, frameTexts.unavailable({ problem, choices })).onClick).toBeUndefined();
    expect(view.html).not.toContain('data-agent-icon');
    expect(onGenerate).not.toHaveBeenCalled();
  });

  it('выбирает именно второй оригинал кандидатом без приёмки и видеосводки', () => {
    const pkg = fixture('image');
    pkg.request!.downloads.push('/fixture/second.png');
    const onContactSheet = vi.fn();
    const onSelectImage = vi.fn();
    const view = renderActions(createElement(PackageResult, { pkg, busy: false, onContactSheet, onSelectImage }));
    expect(view.html).toContain('<img');
    expect(view.html).toContain(resultTexts.selectionHint);
    expect(view.html).not.toContain('<video');
    expect(view.named(commonTexts.accept)).toHaveLength(0);
    expect(view.named(resultTexts.createSummary)).toHaveLength(0);
    expect(view.named(resultTexts.select)).toHaveLength(2);
    expect(onSelectImage).not.toHaveBeenCalled();
    view.action(resultTexts.select, undefined, 1).onClick!({} as never);
    expect(onSelectImage).toHaveBeenCalledExactlyOnceWith(1);
    expect(onContactSheet).not.toHaveBeenCalled();
  });

  it('в инструкции о выборе прямо сказано об отдельном утверждении опоры', () => {
    expect(resultTexts.selectionHint).toContain('Утвердить её нужно отдельно');
  });

  it('показывает запрос без kind как видео', () => {
    const view = renderActions(createElement(PackageResult, { pkg: fixture(), busy: false, onContactSheet: unchanged, onSelectImage: unchanged }));
    expect(view.html).toContain('<video');
    expect(view.html).toContain(componentsTexts.videoPlayer.fullscreen);
    expect(view.named(resultTexts.select)).toHaveLength(0);
    view.action(resultTexts.createSummary);
  });

  it.each([
    ['token', resultTexts.resultUnconfirmed],
    ['pending', resultTexts.decisionRequired],
    ['stage', resultTexts.selectionUnavailable],
    ['busy', BUSY_REASON]
  ])('объясняет запрет выбора оригинала при условии %s', (condition, reason) => {
    const pkg = fixture('image');
    if (condition === 'token') delete pkg.resultToken;
    if (condition === 'stage') pkg.stage = 'image_submitted';
    if (condition === 'pending') pkg.pendingDecision = { stage: pkg.stage, question: '?', options: ['select'] };
    const onSelectImage = vi.fn();
    const view = renderActions(createElement(PackageResult, { pkg, busy: condition === 'busy', onContactSheet: unchanged, onSelectImage }));
    view.action(resultTexts.select, reason);
    expect(onSelectImage).not.toHaveBeenCalled();
  });

  it('показывает замороженный запрос опоры и открывает подтверждение только по нажатию', () => {
    const pkg = preparedImage();
    const onSubmit = vi.fn();
    const view = requestView(pkg, { onSubmit });
    expect(view.html).toContain(requestTexts.image);
    expect(view.html).toContain(pkg.request!.command);
    expect(view.html).toContain(pkg.request!.frameId);
    expect(view.html).toContain(pkg.request!.promptText);
    expect(view.html).toContain(`${requestTexts.hash}: ${pkg.request!.sha256}`);
    expect(onSubmit).not.toHaveBeenCalled();
    view.action(requestTexts.send).onClick!({} as never);
    expect(onSubmit).toHaveBeenCalledOnce();
  });

  it.each(['pending', 'recovery', 'stage', 'sent'])('не предлагает отправку вне свободного подготовленного запроса — %s', (condition) => {
    const pkg = preparedImage();
    if (condition === 'pending') pkg.pendingDecision = { stage: pkg.stage, question: '?', options: ['send', 'park'] };
    if (condition === 'recovery') pkg.request!.notCreatedRecovery = true;
    if (condition === 'stage') pkg.stage = 'image_submitted';
    if (condition === 'sent') pkg.request!.attemptStatus = 'submitted';
    const onSubmit = vi.fn();
    expect(requestView(pkg, { onSubmit }).named(requestTexts.send)).toHaveLength(0);
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('показывает списание с первоначальной оценкой и её основанием у номера заказа', () => {
    const pkg = fixture('video');
    Object.assign(pkg.request!, { generationId: 'generation-1', quotedCredits: 40, creditsConsumed: 60, priceInfo: 'По таблице от 29.11.2026.' });
    const { html } = requestView(pkg);
    expect(html).toContain('ID generation-1');
    expect(html).toContain('Оценка 40 кредитов · Списано 60 кредитов · На 20 кредитов больше');
    expect(html).toContain('По таблице от 29.11.2026.');
  });

  it('объясняет неизвестный исход отправки и подписывает хеш и входной кадр', () => {
    const pkg = fixture('video');
    const request = pkg.request!;
    request.attemptStatus = 'submission_unknown';
    request.generationId = null;
    request.creditsConsumed = null;
    request.quotedCredits = 17;
    request.inputs = [{ slot: 'image_1', role: 'first', path: 'inputs/01.png', imagePath: '/fixture/inputs/01.png' }];
    const view = requestView(pkg);
    expect(view.html).toContain(productionTexts.attemptLabels.submission_unknown);
    expect(view.html).toContain('Оценка 17 кредитов · Списание неизвестно');
    expect(view.html).not.toContain('Списано 17');
    expect(view.html).toContain(`${requestTexts.hash}: ${request.sha256}`);
    expect(view.html).toContain(`${productionTexts.inputRoles.first} (${productionTexts.inputSlots.image} 1): ${request.inputs[0].path}`);
    expect(view.html).not.toContain('submission_unknown');
    expect(view.html).not.toContain('request_sha256');
    expect(view.html).not.toContain('image_1');
    expect(view.named(requestTexts.send)).toHaveLength(0);
  });

  it.each(['test-video', 'test-video-pro'])('предупреждает только при замене предпочтительной модели %s', (preferredModel) => {
    const pkg = fixture('video');
    const selectedModel = 'test-video-pro';
    const selection = { preferredModel, selectedModel, reason: 'duration=25 <&>' };
    pkg.request!.model = selectedModel;
    pkg.request!.modelSelection = selection;
    const { html } = requestView(pkg);
    const replaced = preferredModel !== selectedModel;
    const message = replaced ? productionTexts.requestModelSelection.replaced(selection) : productionTexts.requestModelSelection.selected(selection);
    expect(html).toContain(renderToStaticMarkup(message));
    expect(html).toContain(replaced ? 'MuiAlert-standardWarning' : 'MuiAlert-standardInfo');
  });

  it.each(['submission_unknown', 'submitting'])('без ID при %s предлагает поиск в истории, ручную загрузку и уточнение исхода', async (status) => {
    const pkg = fixture('video');
    pkg.request!.attemptStatus = status;
    pkg.request!.generationId = null;
    const pickFiles = vi.fn().mockResolvedValueOnce([]).mockResolvedValueOnce(['/fixture/found.mp4']);
    vi.stubGlobal('window', { api: { dialog: { pickFiles } } });
    const view = resumeView(pkg, { providerAvailable: false });
    expect(view.html).toContain(resumeTexts.unknownDescription({ title: testProviderInfo.title, history: testProviderInfo.generationHistory! }));
    expect(view.html).toContain(resumeTexts.recoveryDescription);
    expect(view.html).toContain('MuiAlert-standardWarning');
    expect(view.named(resumeTexts.resume)).toHaveLength(0);
    expect(view.named(requestTexts.send)).toHaveLength(0);
    expect(view.html).not.toContain('<input');
    const upload = view.action(resumeTexts.upload);
    expect(pickFiles).not.toHaveBeenCalled();
    await upload.onClick!({} as never);
    expect(view.onAttach).not.toHaveBeenCalled();
    await upload.onClick!({} as never);
    expect(pickFiles).toHaveBeenCalledTimes(2);
    expect(view.onAttach).toHaveBeenCalledExactlyOnceWith(['/fixture/found.mp4'], false);
    view.action(resumeTexts.notCreated);
    expect(view.onNotCreated).not.toHaveBeenCalled();
    expect(view.onResume).not.toHaveBeenCalled();
  });

  it.each(['submitted', 'submission_unknown'])('с ID при %s продолжает получение опоры без новой отправки', (status) => {
    const pkg = fixture('image');
    pkg.stage = 'image_submitted';
    pkg.request!.attemptStatus = status;
    const view = resumeView(pkg);
    expect(view.html).toContain(resumeTexts.receivingImage({ frameId: pkg.request!.frameId }));
    for (const label of [requestTexts.send, resumeTexts.upload, resumeTexts.notCreated]) expect(view.named(label)).toHaveLength(0);
    expect(requestView(pkg).named(requestTexts.send)).toHaveLength(0);
    expect(view.onResume).not.toHaveBeenCalled();
    view.action(resumeTexts.resume).onClick!({} as never);
    expect(view.onResume).toHaveBeenCalledOnce();
    expect(view.onNotCreated).not.toHaveBeenCalled();
    expect(view.onAttach).not.toHaveBeenCalled();
  });
});

describe('Прямые действия платного провайдера соблюдают общий выбор', () => {
  it('запрет изображений блокирует новые заказы и получение только у выбранного исполнителя', () => {
    const reason = 'Выберите изображения <&>.';
    context.aiAccess!.image.selected = false;
    context.aiAccess!.image.message = reason;
    const prepare = renderActions(createElement(ProductionFrameGenerationButton, { provider: TEST_PROVIDER, disabled: false, onGenerate: unchanged }));
    prepare.action(frameTexts.prepareRequest({ title: testProviderInfo.title }), reason);
    const local = renderActions(createElement(PackageResult, { pkg: fixture('image'), busy: false, onContactSheet: unchanged, onSelectImage: unchanged }));
    local.action(resultTexts.select);
    const pkg = preparedImage();
    requestView(pkg).action(requestTexts.send, reason);
    pkg.request!.attemptStatus = 'submitted';
    pkg.request!.generationId = 'image-id';
    // Сменившийся исполнитель не участвует в получении уже оплаченного заказа.
    resumeView(pkg).action(resumeTexts.resume);
    context.aiAccess!.image.provider = TEST_PROVIDER;
    resumeView(pkg).action(resumeTexts.resume, reason);
    const video = fixture('video');
    video.request!.attemptStatus = 'submitted';
    resumeView(video).action(resumeTexts.resume);
  });

  it.each([
    { busy: true, providerAvailable: true },
    { busy: false, providerAvailable: false }
  ])('объясняет недоступность отправки и получения при %j', (state) => {
    const pkg = preparedImage();
    requestView(pkg, state).action(requestTexts.send, state.busy ? BUSY_REASON : requestTexts.providerMissing({ providerTitle: testProviderInfo.title }));
    pkg.request!.attemptStatus = 'submitted';
    pkg.request!.generationId = 'image-id';
    resumeView(pkg, state).action(resumeTexts.resume, state.busy ? BUSY_REASON : resumeTexts.providerMissing({ title: testProviderInfo.title }));
  });
});

it('сохраняет локальное согласование при блокировке нового AI-запроса', () => {
  context.aiAccess = null;
  const html = renderToStaticMarkup(
    createElement(PackageDecision, {
      pending: { stage: 'request_choice', question: 'Продолжить?', options: ['approve', 'revise', 'send', 'retry'] },
      aiKind: 'image',
      busy: false,
      // Без введённого замечания: оно само блокирует остальные ответы, а здесь проверяется только доступ к AI.
      note: '',
      setNote: unchanged,
      onDecide: unchanged
    })
  );
  const buttons = [...html.matchAll(/<button[^>]*>[\s\S]*?<\/button>/g)].map((match) => match[0]);
  expect(buttons).toHaveLength(4);
  expect(buttons[0]).not.toContain('disabled');
  expect(buttons[1]).not.toContain('disabled');
  expect(buttons[2]).toContain('disabled');
  expect(buttons[3]).toContain('disabled');
});

describe('Подтверждение промпта и неизвестной цены', () => {
  const labels = productionTexts.sendRequestDialog;
  const pkg = fixture('video');
  const dialog = (): string =>
    renderToStaticMarkup(createElement(SendRequestDialog, { project: '/fixture', pkg, busy: false, onClose: unchanged, onConfirm: async () => {} }));

  // Название согласия встречается и в пояснении. Проверяем именно кнопки, включая наличие подтверждения.
  function checkActions(html: string, consent: boolean, blocked: boolean) {
    const buttons = html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
    const confirm = buttons.find((button) => button.includes('data-confirm'));
    expect(confirm).toContain(labels.confirm);
    expect(/^<button[^>]*\bdisabled\b/.test(confirm!)).toBe(blocked);
    expect(buttons.some((button) => button.includes(`>${labels.agree}<`))).toBe(consent);
  }

  it.each(['png', 'jpg', 'jpeg', 'webp'])('показывает копию %s из запроса, у среза речи оставляет подпись', (extension) => {
    const attempt = fixture('video');
    const path = `inputs/01.${extension}`;
    attempt.request!.inputs = [
      { slot: 'first_image', role: 'first', path, imagePath: `/fixture/request/${path}` },
      { slot: 'audio_1', role: 'Срез речи', path: 'inputs/02.wav', imagePath: '/fixture/request/inputs/02.wav' }
    ];
    const html = renderToStaticMarkup(
      createElement(SendRequestDialog, { project: '/fixture', pkg: attempt, busy: false, onClose: unchanged, onConfirm: async () => {} })
    );
    expect(html.match(/<img [^>]+>/g)).toEqual([expect.stringContaining(`src="songframe-file:///fixture/request/${path}?v=request-sha"`)]);
    expect(html).toContain(`Первый кадр: ${path}`);
    expect(html).toContain('Срез речи (Аудио 1): inputs/02.wav');
  });

  it('показывает полный промпт и требует отдельного согласия для неизвестной стоимости', () => {
    context.quote = {
      token: 'quote-1',
      requestSha: 'request-sha',
      credits: null,
      balance: 100,
      verdict: 'cost_or_balance_unknown',
      reasons: ['technical-detail'],
      looks: []
    };
    const html = dialog();
    expect(html).toContain(labels.title);
    expect(html).toContain(labels.description);
    expect(html).toContain(pkg.request!.promptText);
    expect(html).toContain(labels.paymentDescription({ providerTitle: testProviderInfo.title }));
    expect(html).toContain(generationTexts.priceAfterCharges({ balance: 100, provider: testProviderInfo.title }));
    expect(html).not.toContain('technical-detail');
    checkActions(html, true, true);
  });

  it.each([
    { credits: 10, balance: null, verdict: 'cost_or_balance_unknown' as const },
    { credits: 10, balance: 0, verdict: 'insufficient_balance' as const }
  ])('не предлагает согласие, обходя блокирующую цену %j', (price) => {
    context.quote = { token: 'quote-1', requestSha: 'request-sha', reasons: ['provider-error <&>'], looks: [], ...price };
    const html = dialog();
    const message = price.verdict === 'insufficient_balance' ? generationTexts.insufficientBalance : generationTexts.balanceUnconfirmed;
    expect(html).toContain(message({ cost: 10, balance: price.balance }));
    expect(html).toContain('provider-error &lt;&amp;&gt;');
    checkActions(html, false, true);
  });

  it('при известной оценке оставляет обычное подтверждение отправки доступным', () => {
    context.quote = { token: 'quote-1', requestSha: 'request-sha', credits: 10, balance: 100, verdict: 'ok', reasons: [], looks: [] };
    const html = dialog();
    expect(html).toContain(generationTexts.estimate({ cost: 10, balance: 100 }));
    checkActions(html, false, false);
  });
});
