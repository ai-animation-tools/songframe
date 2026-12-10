/** Форма настроек исполняется без DOM и Wails: проверяем снимки ответов и props полей/Portal-меню. */
import type * as React from 'react';
import { isValidElement, type ReactElement, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Autocomplete, MenuItem, TextField } from '@mui/material';
import { HookHarness, deferred, settle } from '../../../testing/hookHarness';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { DEFAULT_IMAGE_GENERATION, DEFAULT_VIDEO_GENERATION, type ProjectSettings } from '@shared/types';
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
  agentProvider: null
}));
vi.mock('../../../state', () => ({ useApp: () => app }));
const base: ProjectSettings = { name: 'Синтетический проект', animaticVideo: 'base.mp4', generation: { video: null, image: null } };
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
function save(tree: ReactNode): Promise<void> {
  return (elements(tree).find((element) => element.props.children === commonTexts.save)!.props.onClick as () => Promise<void>)();
}
async function loaded() {
  render();
  await settle();
  return render();
}
beforeEach(() => {
  harness = new HookHarness();
  vi.clearAllMocks();
  app.describeError = String;
  api.settings.mockResolvedValue(structuredClone(base));
  vi.stubGlobal('window', { api: { projects: api } });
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
    expect(elements(tree).find((element) => element.props.children === commonTexts.save)!.props.disabled).toBe(true);
  });
  it('без поздних правок принимает нормализованный ответ и снимает dirty', async () => {
    let tree = await loaded();
    changeName(tree, 'sent.mp4');
    tree = render();
    api.saveSettings.mockResolvedValue({ ...base, animaticVideo: 'normalized.mp4' });
    await save(tree);
    tree = render();
    expect(field(tree).props.value).toBe('normalized.mp4');
    expect(elements(tree).find((element) => element.props.children === commonTexts.save)!.props.disabled).toBe(true);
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
