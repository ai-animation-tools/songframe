/** Модели витрины отклоняют старое согласие до записи, включая сохранения без затронутых планов. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CastFile, ScenesFile, ScenesSaveMode } from '@shared/types';
import type { StoryApiSession } from './storybook';
import { IMAGE_STORY_PROJECT } from './imageStories';
import { REFERENCE_PAGE_PRODUCTION_CHANGED, referencePageChangeProduction, referencePageOptions, referencePageSnapshot } from './referencePageStories';
import {
  SCENARIO_PAGE_PROJECT,
  SCENARIO_PAGE_PRODUCTION_CHANGED,
  scenarioHoldNextSave,
  scenarioPageChangeProduction,
  scenarioPageOptions,
  scenarioStateInspection
} from './scenarioPageStories';

// Для проверки API не нужны компоненты страницы, WebGL и браузерное окно.
vi.mock('../pages/ScenarioPage/ScenarioPage', () => ({ ScenarioPage: () => null }));

let session: StoryApiSession | null = null;
afterEach(() => {
  session?.dispose();
  session = null;
  vi.unstubAllGlobals();
});

describe('версия производства в локальных моделях сохранения', () => {
  it.each(['save', 'saveKeeping'] as const)('кастинг %s: пустой impact тоже привязан к производству', async (method) => {
    session = referencePageOptions('cast').createApi!() as StoryApiSession;
    const api = session.api.cast;
    const before = referencePageSnapshot();
    const input = structuredClone(before.cast);
    input.entities[0].role = 'Новое описание роли';
    const impact = await api.saveImpact(IMAGE_STORY_PROJECT, input);
    expect(impact.shots).toEqual([]);
    expect(impact.productionVersion).not.toBe('');
    referencePageChangeProduction();
    const save = (version: string): Promise<CastFile> =>
      method === 'save' ? api.save(IMAGE_STORY_PROJECT, input, version) : api.saveKeeping(IMAGE_STORY_PROJECT, input, ['M02'], version);
    await expect(save(impact.productionVersion)).rejects.toThrow(REFERENCE_PAGE_PRODUCTION_CHANGED);
    await expect(save('')).rejects.toThrow(REFERENCE_PAGE_PRODUCTION_CHANGED);
    expect(referencePageSnapshot()).toEqual(before);
    const fresh = await api.saveImpact(IMAGE_STORY_PROJECT, input);
    expect(fresh.productionVersion).not.toBe(impact.productionVersion);
    const result = await save(fresh.productionVersion);
    expect(result.entities[0].role).toBe(input.entities[0].role);
    expect(referencePageSnapshot().castSaves).toBe(1);
    expect(result).not.toHaveProperty('productionVersion');
  });

  it.each(['production', 'keep', 'selected'] as const)('сценарий %s: отказ не меняет документы и fresh impact разрешает запись', async (mode) => {
    session = scenarioPageOptions().createApi!() as StoryApiSession;
    vi.stubGlobal('window', { api: session.api });
    const api = session.api.scenario;
    const before = scenarioStateInspection();
    const scenes = structuredClone(before.saved.scenes!);
    const impact = await api.saveImpact(SCENARIO_PAGE_PROJECT, scenes);
    expect(impact.shots).toEqual([]);
    expect(impact.productionVersion).not.toBe('');
    scenarioPageChangeProduction();
    const save = (version: string): Promise<ScenesFile> =>
      mode === 'selected'
        ? api.saveScenesKeeping(SCENARIO_PAGE_PROJECT, scenes, ['M01'], version)
        : api.saveScenes(SCENARIO_PAGE_PROJECT, scenes, mode as ScenesSaveMode, version);
    await expect(save(impact.productionVersion)).rejects.toThrow(SCENARIO_PAGE_PRODUCTION_CHANGED);
    await expect(save('')).rejects.toThrow(SCENARIO_PAGE_PRODUCTION_CHANGED);
    expect(scenarioStateInspection()).toEqual(before);
    const fresh = await api.saveImpact(SCENARIO_PAGE_PROJECT, scenes);
    expect(fresh.productionVersion).not.toBe(impact.productionVersion);
    await expect(save(fresh.productionVersion)).resolves.toEqual(scenes);
    expect(scenarioStateInspection().saves).toEqual([mode === 'selected' ? 'production' : mode]);
    expect(scenarioStateInspection().saved.scenes).not.toHaveProperty('productionVersion');
  });

  it('проверяет версию после ожидания записи, если производство изменилось в это время', async () => {
    session = scenarioPageOptions().createApi!() as StoryApiSession;
    vi.stubGlobal('window', { api: session.api });
    const api = session.api.scenario;
    const before = scenarioStateInspection();
    const scenes = before.saved.scenes!;
    const impact = await api.saveImpact(SCENARIO_PAGE_PROJECT, scenes);
    const release = scenarioHoldNextSave();
    const pending = api.saveScenes(SCENARIO_PAGE_PROJECT, scenes, 'production', impact.productionVersion);
    scenarioPageChangeProduction();
    const rejection = expect(pending).rejects.toThrow(SCENARIO_PAGE_PRODUCTION_CHANGED);
    release();
    await rejection;
    expect(scenarioStateInspection()).toEqual(before);
  });
});
