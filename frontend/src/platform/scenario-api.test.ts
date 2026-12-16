/**
 * Адаптер групп cast и scenario: документы сценария проходят через json.RawMessage без изменений
 * (порядок ключей и лишние поля сохраняются), ошибка Go-сервиса показывается своим текстом.
 * Bindings подменяются целиком: Wails runtime и Go не запускаются.
 */
import { describe, expect, it, vi } from 'vitest';
import type { CastFile, ScenesFile } from '@shared/types';
import { createApi, type Bindings } from './api';

function bindings(scenario: Record<string, unknown>, cast: Record<string, unknown> = {}): Bindings {
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  return {
    app: missing,
    shell: missing,
    native: missing,
    components: missing,
    jobs: missing,
    projects: missing,
    timing: missing,
    sources: missing,
    savedLooks: missing,
    cast: async () => cast as never,
    schemes: missing,
    scenario: async () => scenario as never,
    tools: missing,
    checks: missing,
    agents: missing,
    ai: missing,
    scenarioWorkflow: missing,
    productionWorkflow: missing,
    videoReview: missing,
    referenceImages: missing,
    environment: missing,
    media: missing,
    production: missing,
    dashboard: missing,
    spend: missing,
    animatic: missing,
    promptLog: missing,
    projectHistory: missing,
    montage: missing,
    montageWindow: missing,
    cameraWindow: missing,
    derivedShots: missing,
    effects: missing,
    updates: missing,
    events: async () => ({ on: () => () => undefined })
  } as Bindings;
}

describe('window.api.cast и window.api.scenario', () => {
  it.each([
    { referencesStale: true, problems: [] },
    { referencesStale: false, problems: ['A'] },
    { referencesStale: true, problems: ['A', 'B', 'A'] }
  ])('передаёт состояние карты независимо от списка сообщений %j', async ({ referencesStale, problems }) => {
    const View = vi.fn(async () => ({ referencesStale, problems: [...problems] }));
    const api = createApi(bindings({ View }));
    await expect(api.scenario.view('/клип')).resolves.toMatchObject({ referencesStale, problems });
    expect(View).toHaveBeenCalledWith('/клип');
  });

  it('передаёт черновик и режим как есть и возвращает записанный документ Go', async () => {
    const saved = { schema_version: 1, fps: 30, extra: { kept: true }, scenes: [] } as unknown as ScenesFile;
    const SaveScenes = vi.fn(async () => saved);
    const api = createApi(bindings({ SaveScenes }));
    const draft = { fps: 30, schema_version: 1, scenes: [] } as unknown as ScenesFile;
    await expect(api.scenario.saveScenes('/клип', draft, 'keep', 'version-1')).resolves.toBe(saved);
    expect(SaveScenes).toHaveBeenCalledWith('/клип', draft, 'keep', 'version-1');
  });

  it('передаёт последствия для сценария без записи и потери версии производства', async () => {
    const draft = { schema_version: 1, fps: 30, scenes: [] } as unknown as ScenesFile;
    const impact = {
      productionVersion: 'version-1',
      shots: [{ id: 'M01', reason: 'сдвинуты границы плана', state: 'completed', produced: true, accepted: true, acceptanceLost: true }]
    };
    // Устаревший комплект не переносится, но попытку можно продолжить. Объяснение принадлежит Go.
    const SaveImpact = vi.fn(async () => structuredClone(impact));
    const SaveScenes = vi.fn();
    const SaveScenesKeeping = vi.fn();
    const api = createApi(bindings({ Status: async () => 'ready', SaveImpact, SaveScenes, SaveScenesKeeping }));
    const project = '/клип';
    await expect(api.scenario.status(project)).resolves.toBe('ready');
    await expect(api.scenario.saveImpact(project, structuredClone(draft))).resolves.toStrictEqual(impact);
    expect(SaveImpact.mock.calls).toEqual([[project, draft]]);
    expect(SaveScenes).not.toHaveBeenCalled();
    expect(SaveScenesKeeping).not.toHaveBeenCalled();
  });

  it('показывает отказ Go-сервиса его текстом', async () => {
    const error = Object.assign(new Error('Неизвестный режим сохранения сценария.'), { name: 'RuntimeError' });
    const api = createApi(bindings({ SaveScenes: async () => Promise.reject(error) }));
    await expect(api.scenario.saveScenes('/клип', {} as ScenesFile, 'production', 'version-1')).rejects.toMatchObject({
      code: 'SERVICE_FAILED',
      message: error.message
    });
  });

  it('передаёт кастинг и выбор планов как есть и сужает состояние в оценке кастинга', async () => {
    const saved = { schema_version: 1, entities: [], properties: {} } as CastFile;
    const SaveKeeping = vi.fn(async () => saved);
    const impact = {
      productionVersion: 'version-2',
      shots: [{ id: 'M02', reason: 'изменилось начальное состояние: Лодка', state: 'completed', produced: true, accepted: true }]
    };
    const SaveImpact = vi.fn(async () => structuredClone(impact));
    const Save = vi.fn();
    const api = createApi(bindings({}, { SaveKeeping, SaveImpact, Save }));
    const project = '/клип';
    await expect(api.cast.saveImpact(project, structuredClone(saved))).resolves.toStrictEqual(impact);
    expect(SaveImpact.mock.calls).toEqual([[project, saved]]);
    expect(SaveKeeping).not.toHaveBeenCalled();
    expect(Save).not.toHaveBeenCalled();

    await expect(api.cast.saveKeeping(project, saved, ['M02'], impact.productionVersion)).resolves.toBe(saved);
    expect(SaveKeeping.mock.calls).toEqual([[project, saved, ['M02'], impact.productionVersion]]);
    expect(Save).not.toHaveBeenCalled();
  });

  it('передаёт версию также при пустом выборе и сохраняет расширения оценки Go', async () => {
    const cast = { schema_version: 1, entities: [], properties: {} } as CastFile;
    const scenes = { schema_version: 1, scenes: [] } as unknown as ScenesFile;
    const Save = vi.fn(async () => cast);
    const SaveScenesKeeping = vi.fn(async () => scenes);
    const api = createApi(
      bindings(
        { SaveScenesKeeping },
        {
          Save,
          SaveImpact: async () => ({ productionVersion: 'empty-impact-version', shots: [], modelExtra: { preserved: true } })
        }
      )
    );
    await api.cast.save('/клип', cast, 'empty-impact-version');
    expect(Save).toHaveBeenCalledWith('/клип', cast, 'empty-impact-version');
    await api.scenario.saveScenesKeeping('/клип', scenes, [], 'shown-version');
    expect(SaveScenesKeeping).toHaveBeenCalledWith('/клип', scenes, [], 'shown-version');
    await expect(api.cast.saveImpact('/клип', cast)).resolves.toEqual({
      productionVersion: 'empty-impact-version',
      shots: [],
      modelExtra: { preserved: true }
    });
  });
});

it('передаёт привязки отдельно от документа, включая удаление списка, версию и выбор по планам', async () => {
  const folders = [{ part: { id: 'a', title: 'Маяк', snapshot: 'sample' }, path: '/часть' }];
  const scenes = { logline: 'Порт', scenes: [] } as unknown as ScenesFile;
  const View = vi.fn(async () => ({ scenes, previousFolders: folders }));
  const PreviousImpact = vi.fn(async () => ({ productionVersion: 'review', shots: [] }));
  const SaveWithPrevious = vi.fn(async () => scenes);
  const api = createApi(bindings({ View, PreviousImpact, SaveWithPrevious })).scenario;
  expect((await api.view('/клип')).previousFolders).toEqual(folders);
  await api.saveWithPrevious('/клип', null, folders, 'production', [], '');
  const impact = await api.saveImpact('/клип', scenes, []);
  expect(PreviousImpact).toHaveBeenCalledWith('/клип', scenes, []);
  await api.saveWithPrevious('/клип', scenes, [], 'production', ['M01'], impact.productionVersion);
  expect(SaveWithPrevious.mock.calls).toEqual([
    ['/клип', null, folders, 'production', [], ''],
    ['/клип', scenes, [], 'production', ['M01'], 'review']
  ]);
});
