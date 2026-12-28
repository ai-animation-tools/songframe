/** Локальные сессии витрины проходят настоящий hook; подготовка никогда не создаёт кандидата. */
import type { AiAccess } from '@shared/ai-access';
import type {
  CoverGenerationApproval,
  ImageGenerationApi,
  CoverGenerationSession,
  GenerationReferenceImage,
  ImageGenerationArchiveAttempt
} from '@shared/cover-generation';
import type { ReferenceImageGenerationApi, ReferenceImageGenerationInput } from '@shared/reference-image-generation';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { referenceGenerationMessages } from '@shared/texts/reference-images';
import { TEST_AGENT_PROVIDER, TEST_PROVIDER, testAgentProviderInfo, testProviderInfo } from '@shared/testing/media-provider';
import { createStoryApi, type ApiOverrides, type StoryApiSession, type StoryOptions } from './storybook';

export const IMAGE_STORY_PROJECT = '/mock/Клип с длинным названием';
export const IMAGE_STORY_UPLOAD = '/mock/uploads/extra-story-image.png';
export const IMAGE_STORY_PATH = '/mock/story-image.png';
export const IMAGE_STORY_TARGET = 'Олег у старых дачных ворот — основной образ персонажа';
export const IMAGE_STORY_PROMPT =
  'Олег у деревянных ворот на закате. Сохранить лицо, одежду и пропорции персонажа. Мягкий объёмный свет, подробная трёхмерная иллюстрация.';
export const IMAGE_STORY_STYLE = 'Подробная трёхмерная иллюстрация, округлые формы и мягкий вечерний свет.';
export const IMAGE_STORY_IDEA = 'Герой возвращается к старым воротам после долгой дороги.';
export const IMAGE_STORY_LYRICS = '[Куплет 1]\nУ ворот встречает вечер';
export const IMAGE_STORY_INPUT: ReferenceImageGenerationInput = {
  images: [{ path: IMAGE_STORY_PATH, label: 'Спереди' }]
};
export const IMAGE_PREPARATION_ERROR = 'Не удалось подготовить запрос. Повторите подготовку.';
export const IMAGE_GENERATION_ERROR = 'Генерация завершилась с ошибкой. Можно подготовить новую попытку.';
export const IMAGE_CONTEXT_ERROR = 'Не удалось прочитать контекст клипа.';
export const IMAGE_UNKNOWN_SUBMISSION = 'Не сохранён ID отправки. Новая отправка автоматически не выполняется.';
export const IMAGE_SPEND_ERROR = 'Не удалось записать расход. При принятии изображения запись будет повторена.';
export const IMAGE_ATTACHMENT_ERROR = 'Не удалось привязать изображение к персонажу. Повторите принятие: готовый оригинал сохранён.';

export function imageStoryAccess(provider: string | null = TEST_PROVIDER): AiAccess {
  return {
    agent: { provider: 'codex', selected: true, available: true, message: '' },
    image: { provider, selected: !!provider, available: !!provider, message: provider ? '' : 'Выберите провайдера изображений в настройках проекта.' },
    video: { provider: null, selected: false, available: false, message: 'Выберите провайдера видео.' }
  };
}

/** Параметры подготовленного платного запроса витрины в порядке request.json. */
export const IMAGE_STORY_REQUEST_PARAMETERS: Readonly<Record<string, unknown>> = { aspect_ratio: '16:9', resolution: '2k', detail: 'high' };

export interface ImageModelOptions {
  provider?: typeof TEST_PROVIDER | typeof TEST_AGENT_PROVIDER;
  quote?: 'known' | 'observed' | 'unknown' | 'bothUnknown' | 'insufficient';
  failContextOnce?: boolean;
  failInspectOnce?: boolean;
  longContext?: boolean;
  preparePending?: boolean;
  delayCreate?: boolean;
  failPreparationOnce?: boolean;
  generating?: boolean;
  failGenerationOnce?: boolean;
  /** Изображение уже готово: отказ записи расхода не превращает его в неудачную генерацию. */
  spendWriteFailure?: boolean;
  failAttachmentOnce?: boolean;
  delayAttachment?: boolean;
  /** Сохранённая попытка позволяет проверить восстановление без новой генерации. */
  archive?: 'submitted' | 'downloaded' | 'unknown' | 'prepared';
  archiveWithoutView?: boolean;
  secondAttempt?: boolean;
}

export interface ImageModelInspection {
  contexts: { project: string; drafts?: { idea?: string; lyrics?: string } }[];
  closes: string[];
  creates: { mode: 'reference'; project: string; prompt: string; input?: ReferenceImageGenerationInput }[];
  generations: number;
  preparations: number;
  resumes: { project: string; sessionId: string; attemptId: string }[];
  attachments: string[];
  /** Ракурс каждой привязки по порядку; null — не задан. */
  attachedViews: (string | null)[];
  sessions: CoverGenerationSession[];
}
let activeCreateRelease: (() => void) | null = null;
/** Управляемая задержка нужна для проверки гонки между просмотром исходных опор и ответом create. */
export function completeImageStoryCreate(): void {
  activeCreateRelease?.();
}
let activeAttachmentRelease: (() => void) | null = null;
/** Завершение привязки отделено от генерации, чтобы проверить защиту окна во время принятия. */
export function completeImageStoryAttachment(): void {
  activeAttachmentRelease?.();
}
let activeInspection: (() => ImageModelInspection) | null = null;
export function imageStoryInspection(): ImageModelInspection {
  if (!activeInspection) throw new Error('Модель изображений не открыта.');
  return activeInspection();
}

/** Сохраняем один оплаченный оригинал: после сбоя attach повтор accept не создаёт ни сессию, ни запрос. */
export function createImageModel(options: ImageModelOptions = {}): {
  api: ApiOverrides;
  inspect(): ImageModelInspection;
  completeCreate(): void;
  completeAttachment(): void;
  dispose(): void;
} {
  const inspection: ImageModelInspection = {
    contexts: [],
    closes: [],
    creates: [],
    generations: 0,
    preparations: 0,
    resumes: [],
    attachments: [],
    attachedViews: [],
    sessions: []
  };
  const sessions = new Map<string, CoverGenerationSession>();
  const archived = new Map<string, { attempt: ImageGenerationArchiveAttempt; session: CoverGenerationSession }>();
  if (options.archive) {
    const status = options.archive;
    archived.set('archived-image:attempt-1', {
      attempt: {
        sessionId: 'archived-image',
        attemptId: 'attempt-1',
        number: 1,
        prompt: '  Архивный портрет механика сбоку.\n',
        provider: options.provider ?? TEST_PROVIDER,
        status,
        ...(['unknown', 'prepared'].includes(status) ? { problem: IMAGE_UNKNOWN_SUBMISSION } : {})
      },
      session: {
        id: 'archived-image',
        prompt: '  Архивный портрет механика сбоку.\n',
        view: options.archiveWithoutView ? 'other' : 'side',
        status: status === 'downloaded' ? 'ready' : 'generating',
        image: status === 'downloaded' ? { path: IMAGE_STORY_PATH, width: 64, height: 36 } : null,
        error: null,
        provider: options.provider ?? TEST_PROVIDER,
        model: 'test-image',
        preparing: false,
        requestSha: null,
        approvalToken: null,
        quote: null
      }
    });
  }
  if (options.secondAttempt) {
    const second = structuredClone(archived.get('archived-image:attempt-1')!);
    second.attempt.attemptId = 'attempt-2';
    second.attempt.number = 2;
    second.session.image!.path = '/mock/second/story-image.png';
    archived.set('archived-image:attempt-2', second);
  }
  const accepted = new Set<string>();
  const polls = new Map<string, number>();
  const pending = new Set<() => void>();
  let releaseCreate: (() => void) | null = null;
  const completeCreate = (): void => releaseCreate?.();
  let releaseAttachment: (() => void) | null = null;
  const completeAttachment = (): void => releaseAttachment?.();
  let disposed = false;
  let sequence = 0;
  let preparation = 0;
  let contextReads = 0;
  let imageInspections = 0;
  let generation = 0;
  let attachment = 0;
  const snapshot = (session: CoverGenerationSession): CoverGenerationSession => structuredClone(session);
  const sessionOf = (id: string): CoverGenerationSession => {
    const session = sessions.get(id);
    if (!session || disposed) throw new Error('Сессия изображения уже закрыта.');
    return session;
  };
  const ready = (id: string): CoverGenerationSession => {
    const session = sessionOf(id);
    if (session.status !== 'ready' || !session.image) throw new Error('Сначала дождитесь готового изображения.');
    return session;
  };
  const quote = (): CoverGenerationSession['quote'] => {
    if (options.provider === TEST_AGENT_PROVIDER) return null;
    if (options.quote === 'unknown') return { credits: null, balance: 120, verdict: 'cost_or_balance_unknown' };
    if (options.quote === 'bothUnknown') return { credits: null, balance: null, verdict: 'cost_or_balance_unknown' };
    if (options.quote === 'observed')
      return { credits: 18, balance: 120, verdict: 'ok', fromObservedCharge: true, priceInfo: 'По списанию от 22.12.2026. По таблице — 16 кредитов.' };
    if (options.quote === 'insufficient' && preparation === 1) return { credits: 18, balance: 3, verdict: 'insufficient_balance' };
    return { credits: 18, balance: 120, verdict: 'ok', priceInfo: 'По таблице от 29.11.2026.' };
  };
  const create: ImageGenerationApi['create'] = async (project, prompt, input) => {
    const inspected = await inspectInputs(input ?? { images: [] });
    inspection.creates.push({ mode: 'reference', project, prompt, input: input ? structuredClone(input) : undefined });
    if (disposed) throw new Error('История уже закрыта.');
    const id = `story-image-${++sequence}`;
    const session: CoverGenerationSession = {
      id,
      prompt,
      ...(input?.view ? { view: input.view } : {}),
      status: 'idle',
      image: null,
      error: null,
      provider: options.provider ?? TEST_PROVIDER,
      model: 'test-image',
      preparing: false,
      requestSha: null,
      approvalToken: null,
      quote: null
    };
    const unique = new Map<string, GenerationReferenceImage>();
    for (const image of inspected) {
      const previous = unique.get(image.sha256);
      if (previous) {
        if (!previous.label.split(' · ').includes(image.label)) previous.label += ` · ${image.label}`;
      } else unique.set(image.sha256, { ...image });
    }
    session.referenceImages = [...unique.values()].map((image, index) => ({ ...image, path: `/mock/private-session/${id}/${index}/story-image.png` }));
    sessions.set(id, session);
    return snapshot(session);
  };
  const prepare: ImageGenerationApi['prepare'] = async (id) => {
    const session = sessionOf(id);
    preparation++;
    inspection.preparations++;
    if (options.preparePending) {
      // Незавершённую подготовку можно закрыть; cleanup завершит Promise после ухода истории.
      await new Promise<void>((resolve) => pending.add(resolve));
      return snapshot(session);
    }
    if (options.failPreparationOnce && preparation === 1) throw new Error(IMAGE_PREPARATION_ERROR);
    session.requestSha = (preparation % 10).toString().repeat(64);
    session.approvalToken = `${id}-approval-${preparation}`;
    session.quote = quote();
    session.error = null;
    // Платный исполнитель показывает параметры замороженного запроса; у агента их нет.
    if (options.provider !== TEST_AGENT_PROVIDER) session.parameters = { ...IMAGE_STORY_REQUEST_PARAMETERS };
    return snapshot(session);
  };
  const generate: ImageGenerationApi['generate'] = async (id, sha, approval: CoverGenerationApproval) => {
    const session = sessionOf(id);
    if (sha !== session.requestSha || approval.approvalToken !== session.approvalToken || !approval.promptConfirmed) {
      throw new Error('Подтвердите промпт текущей подготовки.');
    }
    if (session.quote?.verdict === 'insufficient_balance' || (session.quote?.verdict === 'cost_or_balance_unknown' && !approval.allowUnknownCost)) {
      throw new Error('Согласуйте цену текущего запроса.');
    }
    generation++;
    inspection.generations++;
    session.status = 'generating';
    session.image = null;
    session.error = null;
    session.requestSha = null;
    session.approvalToken = null;
    session.quote = null;
    delete session.parameters;
    polls.set(id, 0);
    archived.set(`${id}:attempt-${preparation}`, {
      attempt: {
        sessionId: id,
        attemptId: `attempt-${preparation}`,
        number: preparation,
        prompt: session.prompt,
        provider: session.provider,
        status: 'submitted'
      },
      session: snapshot(session)
    });
    return snapshot(session);
  };
  const view: ImageGenerationApi['view'] = async (id) => {
    const session = sessionOf(id);
    if (session.status === 'generating' && !options.generating) {
      const count = (polls.get(id) ?? 0) + 1;
      polls.set(id, count);
      session.status = options.failGenerationOnce && generation === 1 ? 'failed' : 'ready';
      session.error = session.status === 'failed' ? IMAGE_GENERATION_ERROR : options.spendWriteFailure ? IMAGE_SPEND_ERROR : null;
      session.image = session.status === 'ready' ? { path: IMAGE_STORY_PATH, width: 64, height: 36 } : null;
      for (const archivedAttempt of archived.values())
        if (archivedAttempt.session.id === id && archivedAttempt.attempt.status === 'submitted') {
          archivedAttempt.session = snapshot(session);
          archivedAttempt.attempt.status = session.status === 'ready' ? 'downloaded' : 'failed';
        }
    }
    return snapshot(session);
  };
  const close: ImageGenerationApi['close'] = async (id) => {
    inspection.closes.push(id);
    sessions.delete(id);
    polls.delete(id);
  };
  // Путь задаёт байты фикстуры: одинаковые пути совпадают, разные опоры получают разные SHA.
  const inspectInputs = async (input: ReferenceImageGenerationInput): Promise<GenerationReferenceImage[]> =>
    Promise.all(
      input.images.map(async (image) => {
        const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(image.path));
        const sha256 = [...new Uint8Array(digest)].map((byte) => byte.toString(16).padStart(2, '0')).join('');
        if (image.sha256 !== undefined && image.sha256 !== sha256) throw new Error(referenceGenerationMessages.referenceInputsChanged);
        return { path: image.path, label: image.label.trim(), sha256, bytes: 1024 };
      })
    );
  const referenceImages: ReferenceImageGenerationApi = {
    list: async () => [...archived.values()].map(({ attempt }) => structuredClone(attempt)),
    resume: async (project, sessionId, attemptId) => {
      if (sessions.has(sessionId)) throw new Error('Сессия ещё открыта.');
      const stored = archived.get(`${sessionId}:${attemptId}`);
      if (!stored || stored.attempt.problem) throw new Error(stored?.attempt.problem ?? 'Попытка не найдена.');
      inspection.resumes.push({ project, sessionId, attemptId });
      const session = snapshot(stored.session);
      sessions.set(sessionId, session);
      return snapshot(session);
    },
    inspect: async (input) => {
      if (options.failInspectOnce && ++imageInspections === 1) throw new Error(referenceGenerationMessages.referenceInputsInvalid);
      return inspectInputs(input);
    },
    context: async (project, drafts) => {
      inspection.contexts.push({ project, drafts: drafts ? structuredClone(drafts) : undefined });
      if (options.failContextOnce && ++contextReads === 1) throw new Error(IMAGE_CONTEXT_ERROR);
      return {
        clipName: 'У старых ворот',
        idea: drafts?.idea ?? IMAGE_STORY_IDEA,
        lyrics: drafts?.lyrics ?? IMAGE_STORY_LYRICS,
        visualStyle: options.longContext ? Array.from({ length: 80 }, (_, i) => `${i + 1}. ${IMAGE_STORY_STYLE}`).join('\n') : IMAGE_STORY_STYLE
      };
    },
    create: async (project, prompt, input) => {
      const session = await create(project, prompt, input);
      inspection.creates.pop();
      inspection.creates.push({ mode: 'reference', project, prompt, input: input ? structuredClone(input) : undefined });
      const stored = sessionOf(session.id);
      if (options.delayCreate)
        await new Promise<void>((resolve) => {
          releaseCreate = () => {
            pending.delete(resolve);
            releaseCreate = null;
            resolve();
          };
          pending.add(resolve);
        });
      return snapshot(stored);
    },
    prepare,
    generate,
    view,
    close,
    accept: async (id) => {
      const session = ready(id);
      // Повтор записи расхода при приёмке не создаёт второго платного запроса.
      session.error = null;
      accepted.add(id);
      return { id, path: session.image!.path, prompt: session.prompt, ...(session.view ? { view: session.view } : {}) };
    },
    attach: async (id, entityId, view) => {
      ready(id);
      if (!accepted.has(id)) throw new Error('Сначала примите полный оригинал.');
      if (options.failAttachmentOnce && ++attachment === 1) throw new Error(IMAGE_ATTACHMENT_ERROR);
      if (options.delayAttachment) {
        await new Promise<void>((resolve) => {
          pending.add(resolve);
          releaseAttachment = () => {
            pending.delete(resolve);
            releaseAttachment = null;
            resolve();
          };
        });
        if (disposed) return;
      }
      inspection.attachments.push(entityId);
      inspection.attachedViews.push(view ?? null);
    }
  };
  return {
    api: { referenceImages, dialog: { pickFiles: async () => [IMAGE_STORY_UPLOAD] } },
    completeCreate,
    completeAttachment,
    inspect: () => structuredClone({ ...inspection, sessions: [...sessions.values()] }),
    dispose() {
      disposed = true;
      for (const resolve of pending) resolve();
      pending.clear();
      sessions.clear();
      archived.clear();
      accepted.clear();
      polls.clear();
    }
  };
}

export function imageStoryOptions(options: ImageModelOptions = {}, selected = true): StoryOptions {
  return {
    app: { aiAccess: imageStoryAccess(selected ? (options.provider ?? TEST_PROVIDER) : null), agentProvider: 'codex' },
    createApi: (): StoryApiSession => {
      const model = createImageModel(options);
      activeInspection = model.inspect;
      activeCreateRelease = model.completeCreate;
      activeAttachmentRelease = model.completeAttachment;
      const session = createStoryApi(model.api);
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      session.onCleanup(registerMediaProviderForTests(TEST_AGENT_PROVIDER, testAgentProviderInfo));
      session.onCleanup(model.dispose);
      session.onCleanup(() => {
        if (activeInspection === model.inspect) activeInspection = null;
        if (activeCreateRelease === model.completeCreate) activeCreateRelease = null;
        if (activeAttachmentRelease === model.completeAttachment) activeAttachmentRelease = null;
      });
      return session;
    }
  };
}

export const INSTRUCTION_STORY_TEXT =
  'Сохраняй узнаваемость персонажей и последовательность событий.\r\nНе меняй утверждённые исходники без отдельного согласования.\n\nУчитывай музыкальный ритм и настроение сцены.';
export const INSTRUCTION_STORY_LONG_TEXT = Array.from(
  { length: 12 },
  (_, index) =>
    `${index + 1}. Сохраняй внешность Олега, направление движения и характер освещения между соседними планами. Подробное описание сцены остаётся читаемым при узкой рабочей области.\r\n\nНе добавляй новые события без согласования.`
).join('\n\n');
