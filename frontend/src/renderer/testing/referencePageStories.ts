/** Минимальные модели настоящих страниц: исходники и состав читаются локально, генерация использует общий цикл imageStories. */
import type { AppState, CastFile, CastView, ScenarioImpactShot, SourceManifest, SourcesView } from '@shared/types';
import type { EntityShotsView } from '@shared/scenario-workflow';
import { sheetStoryApi } from './sheetStories';
import { createSavedLooksModel, type SavedLooksStoryOptions } from './savedLooksStories';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { createStoryApi, storyFileUrl, type StoryOptions } from './storybook';
import {
  createImageModel,
  imageStoryAccess,
  IMAGE_STORY_PATH,
  IMAGE_STORY_PROJECT,
  IMAGE_STORY_IDEA,
  IMAGE_STORY_LYRICS,
  type ImageModelOptions,
  type ImageModelInspection
} from './imageStories';

export const REFERENCE_PAGE_NAME = 'Механик';
export const REFERENCE_PAGE_NOTE = 'Сохранить лицо';
export const REFERENCE_PAGE_PROFILE_NOTE = 'Сохранить силуэт в профиль';
export const REFERENCE_PAGE_DRAFT_NOTE = 'Сохранить выражение лица из черновика';
export const REFERENCE_PAGE_SAVED = 'characters/hero/story-image.png';
export const REFERENCE_PAGE_UPLOAD = '/mock/uploads/profile/story-image.png';
export const REFERENCE_PAGE_ORIGINAL_PROMPT_PATH = 'characters/hero/story-image.png.prompt.txt';
export const REFERENCE_PAGE_ORIGINAL_PROMPT =
  'Исторический запрос: прежний вариант внешности и студийный свет.\n' + 'Сохранённая подробность старой генерации.\n'.repeat(16);
export const REFERENCE_PAGE_PROFILE = 'characters/profile/story-image.png';
export const REFERENCE_PAGE_BACK = 'characters/back/story-image.png';
export const REFERENCE_PAGE_SHARED_DESCRIPTION = 'Светлая куртка, короткие волосы; сохранять лицо и пропорции.';
export const REFERENCE_PAGE_READ_ERROR = 'Не удалось прочитать кастинг для проверки удаления.';
export const REFERENCE_PAGE_SAVE_ERROR = 'Не удалось сохранить общее описание. Повторите сохранение.';
export const REFERENCE_PAGE_REQUIRED_IMAGE_ERROR =
  'Кастинг не сохранён. Оставьте или выберите другое изображение для референсов, которые используются в планах.\n«Механик» (hero). Планы M01, M02.';
export const REFERENCE_PAGE_TEMPLATE_ERROR =
  "Словарь типа character, свойство coat: неверный шаблон проверки: нет ключа 'А'. Используйте {value}; буквальные скобки — {{ и }}.";
export const REFERENCE_PAGE_PRODUCTION_CHANGED = 'Производство изменилось. Повторите сохранение и заново выберите, какие материалы оставить.';
export const REFERENCE_PAGE_FOREIGN = 'locations/garden/story-image.png';
export const REFERENCE_PAGE_DRAFT_IDEA = 'Несохранённая идея: герой ремонтирует старые ворота.';
export const REFERENCE_PAGE_DRAFT_LYRICS = '[Куплет 1]\nУ ворот проснулся ветер';
const FILE = { sha256: 'b'.repeat(64), bytes: 1024 };
const manifest: SourceManifest = {
  schema_version: 1,
  updated_at: '2026-11-01',
  track: { ...FILE, path: 'story-track.mp3', original_name: 'Песня.mp3', duration_seconds: 10 },
  lyrics: { ...FILE, path: 'text.md', lines: 1, sections: ['Куплет 1'] },
  idea: { ...FILE, path: 'description.md' },
  cover: null,
  references: [
    {
      id: 'hero',
      kind: 'character',
      name: REFERENCE_PAGE_NAME,
      short_name: 'Герой',
      description: 'Красная куртка, тёмные волосы.',
      prompt: null,
      files: [{ ...FILE, path: REFERENCE_PAGE_SAVED, view: 'front', note: REFERENCE_PAGE_NOTE }]
    },
    {
      id: 'garden',
      kind: 'location',
      name: 'Чужая локация',
      short_name: 'Сад',
      description: 'Соседний объект.',
      prompt: null,
      files: [{ ...FILE, path: REFERENCE_PAGE_FOREIGN, view: 'full', note: '' }]
    }
  ]
};
const cast: CastFile = {
  schema_version: 1,
  properties: {},
  entities: [
    {
      id: 'hero',
      kind: 'character',
      name: REFERENCE_PAGE_NAME,
      short_name: 'Герой',
      role: 'Ремонтирует ворота',
      appearance: 'Красная куртка, тёмные волосы.',
      images: [REFERENCE_PAGE_SAVED],
      initial_state: {}
    },
    {
      id: 'world',
      kind: 'world',
      name: 'Мир сцены',
      short_name: 'Мир',
      role: 'Общие условия',
      appearance: 'Осенний сад.',
      images: [REFERENCE_PAGE_FOREIGN],
      initial_state: {}
    }
  ]
};
let inspection: (() => ImageModelInspection) | null = null;
export function referencePageInspection(): ImageModelInspection {
  if (!inspection) throw new Error('Модель страницы не открыта.');
  return inspection();
}

export interface ReferencePageModelOptions {
  originalPrompt?: boolean;
  /** Встроенная картинка трека без сохранённого файла обложки. */
  trackCover?: boolean;
  /** У героя ещё нет референса: проверяем перенос сохранённой внешности при первом добавлении. */
  firstReference?: boolean;
  stateFields?: boolean;
  /** Допустимое поле constructor выбирается при пустом начальном состоянии. */
  constructorField?: boolean;
  /** Два конкретных ответа сервиса для ошибочного и исправленного буквального шаблона, без собственного форматтера. */
  checklistTemplate?: boolean;
  generating?: boolean;
  archive?: ImageModelOptions['archive'];
  secondAttempt?: boolean;
  multipleImages?: boolean;
  emptySelection?: boolean;
  /** У сущности два изображения одного вида: с заметкой и без — подписи чипов различаются без путей. */
  sameViewImages?: boolean;
  failSourceSaveOnce?: boolean;
  failCastSaveOnce?: boolean;
  /** Героя используют M01 и M02. Единственное выбранное изображение можно заменить из описи. */
  requiredCastImage?: boolean;
  failCastRead?: boolean;
  /** Кастинг сохранился, а описи исходников нет. */
  missingManifest?: boolean;
  castProblems?: string[];
  adviceError?: string;
  entityShotsError?: string;
  /** Код референса → планы с готовыми материалами, как в sources.view: файлы при смене типа остаются на месте. */
  pinnedReferences?: Record<string, string[]>;
  /** Сохранённые образы провайдера видео; нет — провайдер их не хранит. */
  savedLooks?: SavedLooksStoryOptions;
  /** Ответ cast.saveImpact, когда начальное состояние какой-либо сущности изменено; иначе затронутых планов нет. */
  stateImpact?: ScenarioImpactShot[];
  /** Таблица «Сущности по планам» по сохранённым кастингу и описи (у всех сущностей одни и те же планы); иначе пустая. */
  entityShots?: boolean;
}
interface ReferencePageSnapshot {
  manifest: SourceManifest;
  cast: CastFile;
  sourceSaves: number;
  castSaves: number;
  supplements: number;
  /** Планы, оставленные принятыми при последней записи кастинга (keep); пусто — запись без выбора. */
  kept: string[];
}
let activeSnapshot: (() => ReferencePageSnapshot) | null = null;
let changeProduction: (() => void) | null = null;
/** Имитирует новую попытку или приёмку после расчёта последствий, не меняя сохранённый кастинг. */
export function referencePageChangeProduction(): void {
  if (!changeProduction) throw new Error('Модель общего описания не открыта.');
  changeProduction();
}
export function referencePageSnapshot(): ReferencePageSnapshot {
  if (!activeSnapshot) throw new Error('Модель общего описания не открыта.');
  return activeSnapshot();
}

/** Настоящие формы разделяют одно описание; ошибка записи не меняет сохранённые документы. */
export function referencePageOptions(page: 'sources' | 'cast', options: ReferencePageModelOptions = {}): StoryOptions {
  const state: AppState = {
    packaged: false,
    problems: [],
    localDir: '/mock/state',
    current: IMAGE_STORY_PROJECT,
    history: [],
    platform: 'linux'
  };
  return {
    shell: 'page',
    route: page === 'cast' ? '/project/cast?entity=hero' : '/project/sources',
    app: { state, online: true, aiAccess: imageStoryAccess(), agentProvider: 'codex' },
    createApi: () => {
      const images = createImageModel({ generating: options.generating, archive: options.archive, secondAttempt: options.secondAttempt });
      inspection = images.inspect;
      let savedManifest = structuredClone(manifest);
      let savedCast = structuredClone(cast);
      if (options.firstReference) {
        savedManifest.references = savedManifest.references.filter((ref) => ref.id !== 'hero');
        savedCast.entities[0].images = [];
      }
      if (options.stateFields) {
        savedCast.properties.character = [
          { key: 'coat', label: 'Куртка' },
          { key: 'pose', label: 'Поза' }
        ];
        savedCast.entities[0].initial_state = { coat: 'синяя', scar: 'на щеке' };
        savedCast.entities.push({
          id: 'neighbor',
          kind: 'character',
          name: 'Сосед',
          short_name: 'Сосед',
          role: '',
          appearance: '',
          images: [],
          initial_state: { coat: 'белая' }
        });
      }

      if (options.constructorField) {
        savedCast.properties.character = [{ key: 'constructor', label: 'Конструктор' }];
        savedCast.entities[0].initial_state = {};
      }

      if (options.checklistTemplate) savedCast.properties.character[0].checklist = 'Куртка: {value}';

      let lyricsText = IMAGE_STORY_LYRICS;
      let ideaText = IMAGE_STORY_IDEA;
      let sourceSaves = 0;
      let castSaves = 0;
      let supplements = 0;
      let kept: string[] = [];
      let productionRevision = 1;
      const productionVersion = () => `reference-production-${productionRevision}`;
      const bumpProduction = () => {
        productionRevision++;
      };
      changeProduction = bumpProduction;
      if (options.originalPrompt) savedManifest.references[0].files[0].prompt = REFERENCE_PAGE_ORIGINAL_PROMPT_PATH;
      if (options.multipleImages) {
        savedManifest.references[0].files.push(
          { ...FILE, sha256: 'c'.repeat(64), path: REFERENCE_PAGE_PROFILE, view: 'side', note: REFERENCE_PAGE_PROFILE_NOTE },
          { ...FILE, sha256: 'd'.repeat(64), path: REFERENCE_PAGE_BACK, view: 'back', note: 'Не выбирать автоматически' }
        );
        savedCast.entities[0].images = [REFERENCE_PAGE_PROFILE, REFERENCE_PAGE_SAVED];
      }
      if (options.requiredCastImage) {
        savedManifest.references[0].files.push({ ...FILE, path: REFERENCE_PAGE_PROFILE, view: 'side', note: REFERENCE_PAGE_PROFILE_NOTE });
      }
      if (options.sameViewImages) {
        savedManifest.references[0].files.push(
          { ...FILE, sha256: 'e'.repeat(64), path: REFERENCE_PAGE_PROFILE, view: 'front', note: 'Закрытая дверь. Снято изнутри лестницы' },
          { ...FILE, sha256: 'f'.repeat(64), path: REFERENCE_PAGE_BACK, view: 'front', note: '' }
        );
        savedCast.entities[0].images = [REFERENCE_PAGE_SAVED, REFERENCE_PAGE_PROFILE, REFERENCE_PAGE_BACK];
      }
      if (options.emptySelection) savedCast.entities[0].images = [];
      const snapshot = (): ReferencePageSnapshot => structuredClone({ manifest: savedManifest, cast: savedCast, sourceSaves, castSaves, supplements, kept });
      activeSnapshot = snapshot;
      const paths = (): Record<string, string> =>
        Object.fromEntries(savedManifest.references.flatMap((ref) => ref.files.map((file) => [file.path, `${IMAGE_STORY_PROJECT}/source/${file.path}`])));
      const checkRequiredImage = (input: CastFile): void => {
        if (options.requiredCastImage && !input.entities.find((entity) => entity.id === 'hero')?.images.length) {
          throw new Error(REFERENCE_PAGE_REQUIRED_IMAGE_ERROR);
        }
      };
      const writeCast = async (input: CastFile, keep: string[], expectedProduction: string): Promise<CastFile> => {
        // Как decisionToken производства: отказ предшествует любой записи и не считается попыткой сохранения.
        if (!expectedProduction || expectedProduction !== productionVersion()) throw new Error(REFERENCE_PAGE_PRODUCTION_CHANGED);
        checkRequiredImage(input);
        // Узкий отказ воспроизводит ответ cast.CheckChecklist; синтаксис шаблона вычисляет только Go.
        if (options.checklistTemplate && input.properties.character.some((property) => property.checklist === 'Литерал {А}'))
          throw new Error(REFERENCE_PAGE_TEMPLATE_ERROR);
        castSaves++;
        if (options.failCastSaveOnce && castSaves === 1) throw new Error(REFERENCE_PAGE_SAVE_ERROR);
        // Как ответ Go: JSON без незаданных полей (рост undefined уходит из сущности).
        const nextCast = JSON.parse(JSON.stringify(input)) as typeof input;
        const nextManifest = structuredClone(savedManifest);
        for (const entity of nextCast.entities) {
          entity.appearance = entity.appearance.trim();
          const ref = nextManifest.references.find((ref) => ref.id === entity.id);
          if (ref) ref.description = entity.appearance;
        }
        savedManifest = nextManifest;
        savedCast = nextCast;
        kept = [...keep];
        bumpProduction();
        return structuredClone(savedCast);
      };
      const projectDescriptions = (): CastFile => ({
        ...structuredClone(savedCast),
        entities: savedCast.entities.map((entity) => ({
          ...structuredClone(entity),
          appearance: savedManifest.references.find((ref) => ref.id === entity.id)?.description ?? entity.appearance
        }))
      });
      const session = createStoryApi({
        ...images.api,
        sheets: sheetStoryApi(),
        ...(options.savedLooks ? { savedLooks: createSavedLooksModel(options.savedLooks, () => savedManifest.references.map((ref) => ref.id)) } : {}),
        sources: {
          view: async (): Promise<SourcesView> => ({
            manifest: options.missingManifest ? null : structuredClone(savedManifest),
            lyricsText,
            ideaText,
            coverPath: null,
            trackCoverDataUrl: options.trackCover ? storyFileUrl(IMAGE_STORY_PATH) : null,
            referenceFilePaths: paths(),
            problems: [],
            pinnedReferences: options.pinnedReferences ?? {},
            entityKinds: Object.fromEntries(savedCast.entities.map((entity) => [entity.id, entity.kind])),
            entityDescriptions: Object.fromEntries(savedCast.entities.map((entity) => [entity.id, entity.appearance]))
          }),
          validate: async () => [],
          save: async (_project, input) => {
            sourceSaves++;
            if (options.failSourceSaveOnce && sourceSaves === 1) throw new Error(REFERENCE_PAGE_SAVE_ERROR);
            const next = structuredClone(savedManifest);
            next.kinds = input.kinds ?? next.kinds;
            next.references = input.references.map((ref) => ({
              id: ref.id,
              kind: ref.kind,
              name: ref.name.trim(),
              short_name: ref.short_name.trim(),
              description: (
                ref.description ??
                savedManifest.references.find((old) => old.id === ref.id)?.description ??
                savedCast.entities.find((entity) => entity.id === ref.id)?.appearance ??
                ''
              ).trim(),
              prompt: null,
              files: ref.files.map((file, index) => ({
                ...FILE,
                path: file.existingPath ?? `${ref.id}/upload-${index}/story-image.png`,
                view: file.view,
                note: file.note,
                prompt: null
              }))
            }));
            // Как в withNewImages, добавляем в кастинг только новые файлы совпавшей по коду карточки.
            const nextCast = structuredClone(savedCast);
            for (const entity of nextCast.entities) {
              const ref = next.references.find((ref) => ref.id === entity.id);
              if (!ref) continue;
              entity.appearance = ref.description;
              const incoming = input.references.find((item) => item.id === entity.id);
              ref.files.forEach((file, index) => {
                if (incoming?.files[index]?.sourcePath && !entity.images.includes(file.path)) entity.images.push(file.path);
              });
            }
            savedManifest = next;
            savedCast = nextCast;
            if (input.lyrics && 'text' in input.lyrics) lyricsText = input.lyrics.text;
            if (input.idea && 'text' in input.idea) ideaText = input.idea.text;
            return structuredClone(savedManifest);
          }
        },
        cast: {
          view: async (): Promise<CastView> => {
            if (options.failCastRead) throw new Error(REFERENCE_PAGE_READ_ERROR);
            return {
              cast: projectDescriptions(),
              manifest: options.missingManifest ? null : structuredClone(savedManifest),
              imagePaths: paths(),
              problems: options.castProblems ?? []
            };
          },
          save: async (_project, input, version) => writeCast(input, [], version),
          saveKeeping: async (_project, input, keep, version) => writeCast(input, keep, version),
          // Как Go: выбор нужен, только если изменилось начальное состояние; какие планы затронуты, задаёт история.
          saveImpact: async (_project, input) => {
            checkRequiredImage(input);
            const states = (value: CastFile) => JSON.stringify(Object.fromEntries(value.entities.map((entity) => [entity.id, entity.initial_state])));
            return {
              productionVersion: productionVersion(),
              shots: options.stateImpact && states(input) !== states(savedCast) ? structuredClone(options.stateImpact) : []
            };
          },
          init: async () => {
            supplements++;
            const next = projectDescriptions();
            for (const ref of savedManifest.references)
              if (!next.entities.some((entity) => entity.id === ref.id))
                next.entities.push({
                  id: ref.id,
                  kind: ref.kind,
                  name: ref.name,
                  short_name: ref.short_name,
                  role: '',
                  appearance: ref.description,
                  images: ref.files.map((file) => file.path),
                  initial_state: {}
                });
            savedCast = next;
            return structuredClone(savedCast);
          }
        },
        scenarioWorkflow: {
          ...(options.adviceError
            ? {
                adviceView: async () => {
                  throw new Error(options.adviceError);
                }
              }
            : {}),
          ...(options.entityShots || options.entityShotsError
            ? {
                // Как Go: строка на сущность без мира сцены, изображения в порядке карточки с видом и примечанием из описи.
                entityShots: async (): Promise<EntityShotsView> => {
                  if (options.entityShotsError) throw new Error(options.entityShotsError);
                  return {
                    hasScenes: true,
                    rows: savedCast.entities
                      .filter((entity) => entity.kind !== 'world')
                      .map((entity) => ({
                        entity: entity.id,
                        name: entity.name,
                        kind: entity.kind,
                        shots: ['M01', 'M02'],
                        closeShots: ['M02'],
                        cameraSides: [{ side: 'south', count: 2 }],
                        images: entity.images.map((path) => {
                          const file = savedManifest.references.flatMap((ref) => ref.files).find((item) => item.path === path);
                          return { path, view: file?.view ?? '', label: entity.name, note: file?.note ?? '' };
                        }),
                        savedLook: null
                      }))
                  };
                }
              }
            : {})
        },
        shell: {
          readText: async (path) => {
            if (options.originalPrompt && path.endsWith(REFERENCE_PAGE_ORIGINAL_PROMPT_PATH)) return REFERENCE_PAGE_ORIGINAL_PROMPT;
            throw new Error('Текстовый файл не предусмотрен этой историей.');
          }
        },
        dialog: { pickFiles: async () => [REFERENCE_PAGE_UPLOAD] }
      });
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      session.onCleanup(images.dispose);
      session.onCleanup(() => {
        if (inspection === images.inspect) inspection = null;
        if (activeSnapshot === snapshot) activeSnapshot = null;
        if (changeProduction === bumpProduction) changeProduction = null;
      });
      return session;
    }
  };
}
