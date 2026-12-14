/** Форма настроек исполняется без DOM и Wails: проверяем снимки ответов и props полей/Portal-меню. */
import type * as React from 'react';
import { isValidElement, type ReactElement, type ReactNode } from 'react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { Alert, Autocomplete, Button, LinearProgress, MenuItem, TextField } from '@mui/material';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { DEFAULT_IMAGE_GENERATION, DEFAULT_VIDEO_GENERATION, type ProjectSettings } from '@shared/types';
import { registerMediaProviderForTests, type MediaCapabilities } from '@shared/media-providers';
import { TEST_AGENT_PROVIDER, TEST_PROVIDER, testAgentProviderInfo, testProviderInfo } from '@shared/testing/media-provider';
import { projectTexts } from '@shared/texts/project';
import { LinkedText } from '../../../components/LinkedText';
import { MediaCapabilitiesPanel } from './MediaCapabilitiesPanel';
import { ProjectSettingsCard } from './ProjectSettingsCard';
import { VideoGenerationSettings } from './VideoGenerationSettings';
import { ImageGenerationSettings } from './ImageGenerationSettings';
import { ProjectAgentInstructions } from './ProjectAgentInstructions';

vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../../testing/hookHarness')).hookMocks }));
const app = vi.hoisted(() => ({
  notify: vi.fn(),
  describeError: (error: unknown) => String(error),
  refresh: vi.fn(async () => undefined),
  invalidateAiAccess: vi.fn(),
  online: true,
  agentProvider: null
}));
vi.mock('../../../state', () => ({ useApp: () => app }));
const base: ProjectSettings = { name: 'Синтетический проект', animaticVideo: 'base.mp4', generation: { video: null, image: null } };
const capabilities = vi.fn();
const api = { settings: vi.fn(), saveSettings: vi.fn() };
let harness: HookHarness;
const render = () => harness.render(() => ProjectSettingsCard({ project: '/synthetic/settings', name: base.name }));
/** Обход возвращённой композиции сохраняет настоящие обработчики карточки, дочерние эффекты не запускает. */
function elements(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!isValidElement<Record<string, unknown>>(node)) return [];
  return [node, ...elements(node.props.children as ReactNode)];
}
function block(tree: ReactNode, type: unknown) {
  return elements(tree).find((element) => element.type === type)!;
}
function field(tree: ReactNode) {
  return elements(tree).find((element) => element.type === TextField && element.props.label === navigationTexts.blocks.projectAnimaticName)!;
}
function changeName(tree: ReactNode, value: string) {
  (field(tree).props.onChange as (event: unknown) => void)({ target: { value } });
}
function saveButton(tree: ReactNode) {
  return elements(tree).find((element) => element.props.children === commonTexts.save)!;
}
function save(tree: ReactNode): Promise<void> {
  return (saveButton(tree).props.onClick as () => Promise<void>)();
}
async function loaded() {
  render();
  await settle();
  return render();
}
beforeEach(() => {
  harness = new HookHarness();
  vi.clearAllMocks();
  app.online = true;
  capabilities.mockReset();
  app.describeError = String;
  api.settings.mockResolvedValue(structuredClone(base));
  vi.stubGlobal('window', { api: { projects: api, media: { capabilities } } });
});
afterEach(() => {
  harness.unmount();
  vi.unstubAllGlobals();
});

describe('поздние правки настроек', () => {
  it.each(['mp4', 'video', 'image', 'instructions'] as const)('Save сохраняет поздний черновик %s, повтор записывает его', async (kind) => {
    let tree = await loaded();
    changeName(tree, 'sent.mp4');
    tree = render();
    const reply = deferred<ProjectSettings>();
    api.saveSettings.mockReturnValueOnce(reply.promise);
    const saving = save(tree);
    await settle();
    const busy = render();
    expect(field(busy).props.disabled).toBe(true);
    expect(block(busy, VideoGenerationSettings).props.busy).toBe(true);
    expect(block(busy, ImageGenerationSettings).props.busy).toBe(true);
    if (kind === 'mp4') changeName(tree, 'late.mp4');
    if (kind === 'video')
      (block(tree, VideoGenerationSettings).props.onChange as (value: unknown) => void)({
        ...DEFAULT_VIDEO_GENERATION,
        provider: 'manual',
        resolution: '720p'
      });
    if (kind === 'image')
      (block(tree, ImageGenerationSettings).props.onChange as (value: unknown) => void)({ ...DEFAULT_IMAGE_GENERATION, provider: 'synthetic', outputs: 3 });
    if (kind === 'instructions') (block(tree, ProjectAgentInstructions).props.onChange as (value: string) => void)('Поздняя инструкция');
    render();
    reply.resolve({ ...base, animaticVideo: 'sent.mp4' });
    await saving;
    tree = render();
    const sentAgain = vi.fn(async (_project: string, value: ProjectSettings) => value);
    api.saveSettings.mockImplementation(sentAgain);
    await save(tree);
    const next = sentAgain.mock.calls[0][1];
    if (kind === 'mp4') expect(next.animaticVideo).toBe('late.mp4');
    if (kind === 'video') expect(next.generation?.video?.resolution).toBe('720p');
    if (kind === 'image') expect(next.generation?.image?.outputs).toBe(3);
    if (kind === 'instructions') expect(next.agentInstructions).toBe('Поздняя инструкция');
  });
  it('поздний ответ повторного чтения обновляет основу, сохраняя ввод', async () => {
    let tree = await loaded();
    const reply = deferred<ProjectSettings>();
    api.settings.mockReturnValueOnce(reply.promise);
    app.describeError = (error) => String(error);
    render();
    await settle();
    changeName(tree, 'late.mp4');
    render();
    reply.resolve({ ...base, animaticVideo: 'read.mp4' });
    await settle();
    tree = render();
    expect(field(tree).props.value).toBe('late.mp4');
  });
  it('чтение, отправленное до Save, не возвращает старую основу после записи', async () => {
    let tree = await loaded();
    const old = deferred<ProjectSettings>();
    api.settings.mockReturnValueOnce(old.promise);
    app.describeError = (error) => String(error);
    render();
    await settle();
    changeName(tree, 'sent.mp4');
    tree = render();
    api.saveSettings.mockResolvedValue({ ...base, animaticVideo: 'sent.mp4' });
    await save(tree);
    render();
    old.resolve(base);
    await settle();
    tree = render();
    expect(field(tree).props.value).toBe('sent.mp4');
    expect(saveButton(tree).props.disabled).toBe(true);
  });
  it('без поздних правок принимает нормализованный ответ и снимает dirty', async () => {
    let tree = await loaded();
    changeName(tree, 'sent.mp4');
    tree = render();
    api.saveSettings.mockResolvedValue({ ...base, animaticVideo: 'normalized.mp4' });
    await save(tree);
    tree = render();
    expect(field(tree).props.value).toBe('normalized.mp4');
    expect(saveButton(tree).props.disabled).toBe(true);
  });
  it('отказ Save не сбрасывает новую форму', async () => {
    let tree = await loaded();
    changeName(tree, 'sent.mp4');
    tree = render();
    const reply = deferred<ProjectSettings>();
    api.saveSettings.mockReturnValue(reply.promise);
    const saving = save(tree);
    changeName(tree, 'late.mp4');
    render();
    reply.reject(new Error('нет места'));
    await saving;
    expect(field(render()).props.value).toBe('late.mp4');
  });
});

describe('блокировка карточек генерации', () => {
  it.each(['video', 'image'] as const)('busy отключает поля, пункты Portal и добавление: %s', (kind) => {
    const onChange = vi.fn();
    const props = { project: '/synthetic/settings', busy: true, onChange, onAdd: vi.fn() };
    const component = () =>
      kind === 'video'
        ? VideoGenerationSettings({ ...props, value: { ...DEFAULT_VIDEO_GENERATION, provider: 'manual', provider_selected: true } })
        : ImageGenerationSettings({ ...props, value: { ...DEFAULT_IMAGE_GENERATION, provider: 'codex', provider_selected: true } });
    const tree = harness.render(component);
    for (const element of elements(tree).filter((element) => [TextField, MenuItem, Autocomplete].includes(element.type as never)))
      expect(element.props.disabled).toBe(true);
    expect(elements(tree).some((element) => element.type === MenuItem)).toBe(true);
    const provider = elements(tree).find((element) => element.type === TextField && element.props.select)!;
    (provider.props.onChange as (event: unknown) => void)({ target: { value: 'manual' } });
    expect(onChange).not.toHaveBeenCalled();
  });
});

describe('проверка настроек перед сохранением', () => {
  let restore: () => void;
  beforeAll(() => {
    const paid = registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo);
    const agent = registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo);
    restore = () => {
      agent();
      paid();
    };
  });
  afterAll(() => restore());

  // У дочернего блока свои hooks. В него передаём реальные значения и обработчики родительской карточки.
  function drawForm(child: HookHarness, kind: 'video' | 'image', card: ReactNode) {
    return child.render(() =>
      kind === 'video'
        ? VideoGenerationSettings(block(card, VideoGenerationSettings).props as React.ComponentProps<typeof VideoGenerationSettings>)
        : ImageGenerationSettings(block(card, ImageGenerationSettings).props as React.ComponentProps<typeof ImageGenerationSettings>)
    );
  }

  it.each(['video', 'image'] as const)('добавление %s не выбирает провайдера и не меняет соседний блок', async (kind) => {
    const card = await loaded();
    const child = new HookHarness();
    const form = kind === 'video' ? VideoGenerationSettings : ImageGenerationSettings;
    const empty = drawForm(child, kind, card);
    const button = block(empty, Button);
    expect(button.props).toMatchObject({ disabled: false, children: commonTexts.add });
    (button.props.onClick as () => void)();
    const added = render();
    expect(block(added, form).props.value).toStrictEqual(kind === 'video' ? DEFAULT_VIDEO_GENERATION : DEFAULT_IMAGE_GENERATION);
    expect(block(added, kind === 'video' ? ImageGenerationSettings : VideoGenerationSettings).props.value).toBeNull();
    expect(api.saveSettings).not.toHaveBeenCalled();
    api.saveSettings.mockResolvedValueOnce(base);
    await save(added);
    expect(api.saveSettings.mock.calls).toEqual([['/synthetic/settings', base]]);
  });

  // При нескольких ошибках одна оставшаяся может скрыть пропуск другой. Проверяем каждую отдельно.
  it.each([{ provider: '' }, { resolution: '' }, { aspect_ratio: '' }, { duration_rule: 'unknown' }])('отклоняет видео с полем %o', (invalid) => {
    const onValidityChange = vi.fn();
    const value = { ...DEFAULT_VIDEO_GENERATION, provider: TEST_PROVIDER, provider_selected: true };
    const props = { project: '/synthetic/settings', onChange: vi.fn(), onAdd: vi.fn(), onValidityChange };
    harness.render(() => VideoGenerationSettings({ ...props, value: { ...value, ...invalid } as typeof value }));
    harness.render(() => VideoGenerationSettings({ ...props, value }));
    expect(onValidityChange.mock.calls).toEqual([[false], [true]]);
    expect(props.onChange).not.toHaveBeenCalled();
  });

  it.each([0, 1.5, Number.NaN])('количество %s блокирует только исполнителя с параметрами запроса', (outputs) => {
    const onValidityChange = vi.fn();
    const props = { project: '/synthetic/settings', onChange: vi.fn(), onAdd: vi.fn(), onValidityChange };
    for (const provider of [TEST_PROVIDER, TEST_AGENT_PROVIDER]) {
      harness.render(() => ImageGenerationSettings({ ...props, value: { provider, provider_selected: true, outputs } }));
    }
    expect(onValidityChange.mock.calls).toEqual([[false], [true]]);
    expect(props.onChange).not.toHaveBeenCalled();
  });

  it.each(['video', 'image'] as const)('только подтверждённый каталог %s блокирует сохранение несовместимых предпочтений', async (kind) => {
    const defaults = kind === 'video' ? DEFAULT_VIDEO_GENERATION : { resolution: '2k', aspect_ratio: '16:9', outputs: 2 };
    const value = { ...defaults, provider: TEST_PROVIDER, provider_selected: true, model: 'saved', options: { keep: true } };
    const settings = { ...base, generation: { ...base.generation, [kind]: value } };
    api.settings.mockResolvedValueOnce(structuredClone(settings));
    changeName(await loaded(), 'edited.mp4');
    const child = new HookHarness();
    const draw = () => {
      const card = render();
      expect(block(card, kind === 'video' ? VideoGenerationSettings : ImageGenerationSettings).props.value).toStrictEqual(value);
      return drawForm(child, kind, card);
    };
    const panel = block(draw(), MediaCapabilitiesPanel);
    expect(panel.props).toMatchObject({ project: '/synthetic/settings', kind, provider: TEST_PROVIDER });
    const result = panel.props.onResult as (catalog: MediaCapabilities) => void;
    const catalog: MediaCapabilities = { provider: TEST_PROVIDER, kind, available: true, models: [], problems: [], checkedAt: '', generationVerified: false };
    const model = (id: string, resolution = value.resolution, aspect = '16:9') => ({
      id,
      command: 'synthetic',
      arguments: { resolution: { allowed: [resolution] }, aspect_ratio: { allowed: [aspect] } },
      slots: {},
      limits: {}
    });
    const modelField = (tree: ReactNode) => elements(tree).find(({ props }) => props.id === kind + '-generation-model')!;
    // При сбое или ответе прежнего провайдера сохранённый ID виден, но выбрать его заново из каталога нельзя.
    for (const partial of [{ available: false }, { problems: ['timeout'] }, { provider: 'previous' }]) {
      result({ ...catalog, ...partial });
      const field = modelField(draw());
      expect(field.props).toMatchObject({ value: value.model, error: false });
      expect(elements(field).find(({ type, props }) => type === MenuItem && props.value === value.model)?.props.disabled).toBe(true);
      expect(saveButton(render()).props.disabled).toBe(false);
    }
    for (const [entry, modelError, aspectError] of [
      [model('other'), true, true],
      [model('saved', '720p'), false, false],
      [model('saved', value.resolution, '1:1'), false, true]
    ] as const) {
      result({ ...catalog, models: [entry] });
      const tree = draw();
      expect(modelField(tree).props.error).toBe(modelError);
      expect(elements(tree).find(({ props }) => props.id === kind + '-generation-aspect-ratio')?.props.error).toBe(aspectError);
      const card = render();
      expect(saveButton(card).props.disabled).toBe(true);
      await save(card);
      expect(api.saveSettings).not.toHaveBeenCalled();
    }
    result({ ...catalog, models: [model('saved')] });
    const field = modelField(draw());
    expect(elements(field).find(({ type, props }) => type === MenuItem && props.value === value.model)?.props.disabled).toBe(false);
    const card = render();
    expect(saveButton(card).props.disabled).toBe(false);
    const expected = { ...settings, animaticVideo: 'edited.mp4' };
    api.saveSettings.mockResolvedValueOnce(expected);
    await save(card);
    expect(api.saveSettings.mock.calls).toStrictEqual([['/synthetic/settings', expected]]);
  });

  const texts = projectTexts.capabilities;
  const props = { project: '/synthetic/settings', kind: 'video' as const, provider: TEST_PROVIDER, onResult: vi.fn() };
  const panel = (provider = TEST_PROVIDER) => harness.render(() => MediaCapabilitiesPanel({ ...props, provider }));
  const retry = (tree: ReactNode) => elements(tree).find(({ type }) => type === Button);
  const success: MediaCapabilities = {
    provider: TEST_PROVIDER,
    kind: 'video',
    available: true,
    models: [],
    problems: [],
    checkedAt: '',
    generationVerified: false
  };

  it.each(['error', 'unavailable', 'incomplete'])('повтор после %s читает каталог один раз и снимает предупреждение', async (failure) => {
    const failed = { ...success, available: failure !== 'unavailable', problems: ['timeout'] };
    const next = deferred<MediaCapabilities>();
    if (failure === 'error') capabilities.mockRejectedValueOnce(new Error('timeout'));
    else capabilities.mockResolvedValueOnce(failed);
    capabilities.mockReturnValueOnce(next.promise);
    panel();
    await settle();
    const tree = panel();
    const alert = block(tree, Alert);
    expect(alert.props.severity).toBe(failure === 'error' ? 'error' : 'warning');
    expect(block(alert, LinkedText).props.text).toBe(failure === 'error' ? texts.failed({ error: 'timeout' }) : 'timeout');
    if (failure !== 'error') {
      const summary = failure === 'unavailable' ? texts.unavailable : texts.incomplete;
      expect(elements(alert).map(({ props }) => props.children)).toContain(summary({ provider: testProviderInfo.title }));
    }
    expect(props.onResult.mock.calls).toEqual(failure === 'error' ? [] : [[failed]]);
    expect(retry(tree)?.props.children).toBe(texts.retry);
    (retry(tree)!.props.onClick as () => void)();
    const pending = panel();
    expect(block(pending, LinearProgress)).toBeDefined();
    expect(retry(pending)).toBeUndefined();
    next.resolve(success);
    await settle();
    const ready = panel();
    expect(retry(ready)).toBeUndefined();
    expect(block(ready, LinearProgress)).toBeUndefined();
    expect(block(ready, Alert).props.severity).toBe('info');
    const shown = elements(ready).map(({ props }) => props.children);
    expect(shown).toContain(texts.available({ provider: testProviderInfo.title }));
    expect(shown).toContain(testProviderInfo.capabilitiesNote);
    expect(props.onResult.mock.calls).toEqual(failure === 'error' ? [[success]] : [[failed], [success]]);
    const request = [props.project, props.kind, props.provider];
    expect(capabilities.mock.calls).toEqual([request, request]);
    expect(api.saveSettings).not.toHaveBeenCalled();
  });

  it('ждёт выбора и сети, игнорирует запоздалый каталог после смены провайдера', async () => {
    panel('');
    app.online = false;
    expect(block(panel(), Alert).props.children).toBe(texts.checkWhenOnline);
    expect(capabilities).not.toHaveBeenCalled();
    app.online = true;
    const old = deferred<MediaCapabilities>();
    const current = { ...success, provider: 'other' };
    capabilities.mockReturnValueOnce(old.promise).mockResolvedValueOnce(current);
    panel();
    panel('other');
    await settle();
    old.resolve(success);
    await settle();
    expect(capabilities.mock.calls).toEqual([
      [props.project, props.kind, TEST_PROVIDER],
      [props.project, props.kind, 'other']
    ]);
    expect(props.onResult.mock.calls).toEqual([[current]]);
    expect(retry(panel('other'))).toBeUndefined();
  });
});
