import { providerTexts } from './texts/providers';
/** Возможности media-провайдеров независимы от текстового агента и не разрешают запуск генерации. */
import type { AgentProvider } from './agent-providers';

export type MediaKind = 'image' | 'video';

/** Реестр провайдеров медиа: общий код и интерфейс узнают о провайдере только отсюда, а не сравнением имён. */
export interface MediaProviderInfo {
  title: string;
  kinds: readonly MediaKind[];
  /** Программа-агент, которую приложение запускает для генерации; null — провайдер вызывается напрямую. */
  executor: AgentProvider | null;
  /** Платный замороженный запрос: цена, баланс и отдельное подтверждение отправки. */
  paid: boolean;
  /**
   * Сервиса нет: видео всех планов проекта создаёт пользователь вне приложения по пакету ручной генерации. Запроса, цены, входа,
   * модели и проверки возможностей нет; способ генерации попытки не выбирается.
   */
  manual: boolean;
  /**
   * Липсинк видео по точному звуку: допустимая длина звукового входа в секундах; null — провайдер не синхронизирует губы с заданным звуком.
   * Речевой план с таким провайдером не готовится: приложение блокирует действия и объясняет причину.
   */
  lipSync: { min: number; max: number } | null;
  /**
   * Сколько опорных кадров принимает один запрос видео у самой ёмкой модели провайдера: предел выбора «Опор» при подготовке описания.
   * null — провайдер предела не объявляет, действует DEFAULT_KEYFRAME_LIMIT.
   */
  maxKeyframes: number | null;
  /**
   * Порог предупреждения при объединении планов, в секундах. Доступную длину запроса определяют
   * модель, входы и настройки конкретной попытки. null отключает предупреждение.
   */
  maxVideoSeconds: number | null;
  /**
   * Как сделать видео речевого плана вне приложения, если у провайдера нет липсинка (lipSync null): адрес кабинета, шаги
   * и пример источника для поля загрузки. В шагах {url} становится ссылкой, {image} и {audio} — именами файлов пакета.
   * null — пошаговой инструкции нет: пакет и загрузка видео работают и без неё.
   */
  manualLipSync: { url: string; steps: readonly string[]; sourceExample: string } | null;
  /** Сервис не сообщает цену заранее: приложение запоминает фактическое списание и показывает цену для такой же конфигурации запроса. */
  learnsPriceFromCharges: boolean;
  /**
   * Где пользователь видит свои генерации у сервиса. По ней выясняется неизвестный исход отправки: ID задания там не показан,
   * но найденный результат можно скачать и загрузить в попытку. Текст продолжает фразу «откройте …», поэтому в винительном падеже.
   * null — у провайдера нет платной отправки с неизвестным исходом.
   */
  generationHistory: string | null;
  /** Сайт исходного подключения для поиска заказа без номера. */
  generationHistoryUrl?: string;
  /** У подключений одного сервиса совпадает смысл ID моделей, но доступный набор объявляет каждое подключение. */
  modelFamily?: string;
  /** Разрешение, пропорции и число вариантов задаются в настройках проекта. */
  requestParameters: boolean;
  /** Выбираемые параметры модели опоры, известные даже без загруженного каталога. */
  imageModelOptions?: readonly string[];
  /** Подпись пустой модели в настройках проекта. */
  defaultModelLabel: string;
  /** Что подтверждает и чего не подтверждает проверка возможностей. */
  capabilitiesNote: string;
  /** Наблюдения о провайдере для настроек проекта по виду медиа; показываются только при выбранном провайдере. */
  settingsNotes: Partial<Record<MediaKind, string>>;
  /** Значения параметров запроса, которые провайдер применяет при пустой настройке проекта. */
  defaults: Partial<Record<MediaKind, MediaRequestDefaults>>;
  /** Порядок известных моделей в настройках проекта; сам каталог объявляет провайдер. */
  modelOrder: Partial<Record<MediaKind, readonly string[]>>;
  /** Подписи команд провайдера в интерфейсе; команда без подписи показывается своим именем. */
  commandLabels: Readonly<Record<string, string>>;
  /** Подписи параметров запроса в интерфейсе; параметр без подписи показывается своим именем API. */
  parameterLabels: Readonly<Record<string, string>>;
  /** Параметр запроса, в котором провайдер получает сохранённые образы (значение — служебная запись, не для показа); нет — у провайдера такого параметра нет. */
  lookParameter?: string;
}
/** Параметры запроса по умолчанию для вида медиа. */
export interface MediaRequestDefaults {
  /** Модель, которую получает проект при выборе провайдера; без неё модель выбирает сам провайдер по задаче. */
  model?: string;
  resolution?: string;
  aspect_ratio?: string;
  outputs?: number;
}

/** Общие правила запросов. Каталог, учётная запись и история принадлежат конкретному подключению. */
const klingSettings = {
  modelFamily: 'kling',
  // Звуковой слот audio_1 режима omni_ref_video — референс звука: губы с ним не синхронизируются.
  lipSync: null,
  // После 30 с выбор моделей сужается. Более длинные варианты могут быть доступны для части входов.
  maxVideoSeconds: 30,
  learnsPriceFromCharges: true,
  requestParameters: true,
  imageModelOptions: ['quality'],
  // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
  defaultModelLabel: 'Автоматически по задаче',
  // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
  capabilitiesNote: 'Проверка не запускает генерацию и не тратит кредиты. Подойдёт ли модель для конкретного плана, приложение проверит перед запросом.',
  settingsNotes: {},
  modelOrder: {
    image: [
      'gpt-image-2.5',
      'gpt-image-2',
      'gpt-image2',
      'gemini-3-pro-image',
      'gemini-3.1-flash-image',
      'kling-image-v4_0',
      'kling-image-v3_0_omni',
      'kling-image-o1',
      'kling-image-v3_0',
      'kling-image-v2_1'
    ],
    video: [
      'kling-video-v4_5_preview',
      'kling-video-v4_0',
      'kling-video-v3_0_omni',
      'kling-video-v3_0',
      'kling-video-v3_0_turbo',
      'kling-video-o1',
      'kling-video-v2_6',
      'kling-video-v2_5'
    ]
  },
  commandLabels: {
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    text_to_video: 'видео по тексту',
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    image_to_video: 'видео по опорным кадрам',
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    omni_ref_video: 'видео по референсам',
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    motion_control: 'видео по движению',
    // eslint-disable-next-line no-restricted-syntax -- Название команды провайдера.
    draft_to_final_video: 'финал по черновику'
  },
  /* eslint-disable no-restricted-syntax -- Особенность конкретного провайдера: имена параметров его API. */
  parameterLabels: {
    duration: 'Длительность, с',
    resolution: 'Разрешение',
    img_resolution: 'Разрешение',
    imgResolution: 'Разрешение',
    aspect_ratio: 'Пропорции',
    aspectRatio: 'Пропорции',
    imageCount: 'Сколько вариантов получить',
    image_count: 'Сколько вариантов получить',
    enable_audio: 'Звук от сервиса',
    keepOriginalSound: 'Звук исходного видео',
    prefer_multi_shots: 'Несколько планов в одном видео',
    quality: 'Качество'
  },
  /* eslint-enable no-restricted-syntax */
  lookParameter: 'elements'
} satisfies Partial<MediaProviderInfo>;

const klingImageDefaults = { resolution: '2k', aspect_ratio: '16:9', outputs: 1 };

/** Реестр изменяем только тестами через registerMediaProviderForTests. */
export const MEDIA_PROVIDERS: Record<MediaProviderId, MediaProviderInfo> = {
  kling: {
    title: 'Kling Global',
    kinds: ['image', 'video'],
    executor: null,
    paid: true,
    manual: false,
    // Kling 4.0 Keyframes: первый, промежуточные и последний кадр — не больше 10 изображений.
    maxKeyframes: 10,
    ...klingSettings,
    // Режим Avatar есть только на сайте сервиса, не в его MCP: речевой план делается по пакету вручную.
    /* eslint-disable no-restricted-syntax -- Особенность конкретного провайдера: его сайт и режим генерации. */
    manualLipSync: {
      url: 'https://kling.ai/app/creations/grid',
      steps: [
        'Откройте сайт Kling {url} и выберите режим Avatar.',
        'Загрузите изображение {image} из папки пакета.',
        'Загрузите звук {audio}.',
        'Вставьте видеопромпт.',
        'Выберите разрешение 1080p и количество 1.',
        'Скачайте подходящий результат и загрузите его ниже.'
      ],
      sourceExample: 'Kling Avatar на сайте'
    },
    /* eslint-enable no-restricted-syntax */
    // eslint-disable-next-line no-restricted-syntax -- Название раздела на сайте провайдера.
    generationHistory: 'галерею созданных работ на сайте kling.ai (Creations)',
    generationHistoryUrl: 'https://kling.ai/app/creations',
    defaults: { image: { ...klingImageDefaults, model: 'gpt-image-2.5' } }
  },
  'kling-cn': {
    title: 'Kling China Mainland',
    kinds: ['image', 'video'],
    executor: null,
    paid: true,
    manual: false,
    maxKeyframes: 10,
    ...klingSettings,
    manualLipSync: null,
    // eslint-disable-next-line no-restricted-syntax -- Адрес кабинета этого подключения.
    generationHistory: 'историю своих работ на сайте klingai.com',
    generationHistoryUrl: 'https://klingai.com/',
    defaults: { image: { ...klingImageDefaults } }
  },
  codex: {
    title: 'Codex',
    kinds: ['image'],
    executor: 'codex',
    paid: false,
    manual: false,
    lipSync: null,
    maxKeyframes: null,
    maxVideoSeconds: null,
    manualLipSync: null,
    learnsPriceFromCharges: false,
    generationHistory: null,
    requestParameters: false,
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    defaultModelLabel: 'Как указано в настройках Codex',
    // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
    capabilitiesNote: 'Проверка не создаёт изображений. Сможет ли Codex их нарисовать, станет ясно при первой генерации.',
    settingsNotes: {
      image:
        // eslint-disable-next-line no-restricted-syntax -- Особенность конкретного провайдера принадлежит его реестру, а не общему словарю интерфейса.
        'В наших проверках горизонтальные изображения получались размером 1672×941, в том числе при запросе 4K. Точный размер через промпт не гарантируется.'
    },
    defaults: {},
    modelOrder: {},
    commandLabels: {},
    parameterLabels: {}
  },
  // Способ видео проекта без сервиса: все планы идут ручной генерацией.
  /* eslint-disable no-restricted-syntax -- Название и особенности способа принадлежат его записи реестра, как у сервисов. */
  manual: {
    title: 'Вручную вне приложения',
    kinds: ['video'],
    executor: null,
    paid: false,
    manual: true,
    lipSync: null,
    maxKeyframes: null,
    maxVideoSeconds: null,
    manualLipSync: null,
    learnsPriceFromCharges: false,
    generationHistory: null,
    requestParameters: false,
    defaultModelLabel: '',
    capabilitiesNote: '',
    settingsNotes: {
      video:
        'Видео всех планов создаётся вне приложения: приложение собирает пакет из утверждённых опор и видеопромпта, видео загружается в попытку. Запросов, цен и списаний нет.'
    },
    defaults: {},
    modelOrder: {},
    commandLabels: {},
    parameterLabels: {}
  }
  /* eslint-enable no-restricted-syntax */
};

/** Подпись параметра запроса из реестра; неизвестный параметр или провайдер — имя API. */
export function mediaParameterLabel(provider: string | null | undefined, name: string): string {
  return (provider ? MEDIA_PROVIDERS[provider]?.parameterLabels?.[name] : undefined) ?? name;
}

/** Имя параметра запроса с сохранёнными образами у провайдера; null — такого параметра нет. */
export function mediaLookParameter(provider: string | null | undefined): string | null {
  return (provider ? MEDIA_PROVIDERS[provider]?.lookParameter : undefined) ?? null;
}

/** ID провайдера — данные реестра: общий код не перечисляет конкретные сервисы в типах. */
export type MediaProviderId = string;

export const MEDIA_PROVIDER_IDS: MediaProviderId[] = Object.keys(MEDIA_PROVIDERS);

/**
 * Тестовая регистрация провайдера (например, `test`): единственный способ тестам дополнить реестр.
 * Возвращает откат, восстанавливающий прежнее состояние.
 */
export function registerMediaProviderForTests(id: MediaProviderId, info: MediaProviderInfo): () => void {
  const previous = Object.hasOwn(MEDIA_PROVIDERS, id) ? MEDIA_PROVIDERS[id] : undefined;
  MEDIA_PROVIDERS[id] = info;
  if (!MEDIA_PROVIDER_IDS.includes(id)) MEDIA_PROVIDER_IDS.push(id);
  return () => {
    if (previous) {
      MEDIA_PROVIDERS[id] = previous;
      return;
    }
    delete MEDIA_PROVIDERS[id];
    MEDIA_PROVIDER_IDS.splice(MEDIA_PROVIDER_IDS.indexOf(id), 1);
  };
}

export function isMediaProvider(value: unknown, kind: MediaKind): value is MediaProviderId {
  return typeof value === 'string' && Object.hasOwn(MEDIA_PROVIDERS, value) && MEDIA_PROVIDERS[value].kinds.includes(kind);
}

/** Порядок совпадает с порядком вариантов в настройках проекта. */
export function mediaProvidersFor(kind: MediaKind): MediaProviderId[] {
  return MEDIA_PROVIDER_IDS.filter((id) => isMediaProvider(id, kind));
}

/** Имя из сохранённого запроса или настроек: регистр и крайние пробелы несущественны. */
export function normalizeMediaProvider(value: unknown): MediaProviderId | null {
  if (typeof value !== 'string') return null;
  const id = value.trim().toLowerCase();
  return Object.hasOwn(MEDIA_PROVIDERS, id) ? id : null;
}

/** Замороженный запрос отправляется и получается только у провайдера с платным исполнителем. */
export function isPaidMediaProvider(value: unknown): boolean {
  const id = normalizeMediaProvider(value);
  return !!id && MEDIA_PROVIDERS[id].paid;
}

/** Названия провайдеров вида медиа для сообщений: «Первый или Второй». */
export function mediaProviderTitles(kind: MediaKind): string {
  return mediaProvidersFor(kind)
    .map((id) => MEDIA_PROVIDERS[id].title)
    .join(providerTexts.alternativeSeparator);
}

/** Сведения о провайдере из сохранённой строки; неизвестное значение даёт null. */
export function mediaProviderInfo(value: unknown, kind: MediaKind): MediaProviderInfo | null {
  return isMediaProvider(value, kind) ? MEDIA_PROVIDERS[value] : null;
}

/** Наибольшее число опор плана, если провайдер своего предела не объявляет (mediaproviders.DefaultKeyframeLimit в Go). */
export const DEFAULT_KEYFRAME_LIMIT = 20;

/** Предел выбора числа опор плана для провайдера видео проекта; его же проверяет Go при подготовке и применении описания. */
export function keyframeLimit(provider: unknown): number {
  return mediaProviderInfo(provider, 'video')?.maxKeyframes ?? DEFAULT_KEYFRAME_LIMIT;
}

/** Порог предупреждения для длинного плана в секундах. Без него редактор не оценивает длину. */
export function maxVideoSeconds(provider: unknown): number | null {
  return mediaProviderInfo(provider, 'video')?.maxVideoSeconds ?? null;
}

/** Имя сервиса в сохранённом запросе и в настройках может отличаться регистром и крайними пробелами. */
export function sameMediaProvider(left: unknown, right: unknown): boolean {
  return typeof left === 'string' && typeof right === 'string' && !!left.trim() && !!right.trim() && left.trim().toLowerCase() === right.trim().toLowerCase();
}
/** Состояние входа в платного провайдера по ответу его программы; unknown не означает выход. */
export interface ProviderAuth {
  status: 'authenticated' | 'unauthenticated' | 'unknown';
  message?: string;
}
/** Обоснование выбора замораживается вместе с запросом и показывается при платном согласовании. */
export interface MediaModelSelection {
  preferredModel: string | null;
  selectedModel: string;
  reason: string;
}
export interface MediaArgument {
  required?: boolean;
  default?: unknown;
  allowed?: string[];
  max_items?: number;
  [key: string]: unknown;
}
/**
 * Как модель принимает облик сущности кастинга помимо опор: сохранённым образом в аккаунте
 * провайдера или картинками сущности в запросе. Объявляет адаптер провайдера; нет поля у модели —
 * облик передают только опоры и текст.
 */
export interface MediaAppearance {
  method: 'saved' | 'images';
  /** Сколько образов (картинок сущностей) принимает один запрос. */
  maxItems: number;
  /** Общие виды образов (character, vehicle, location, prop, costume), которые принимает модель. */
  kinds?: string[];
  /** Для картинок в запросе: первая опора остаётся первым кадром видео. */
  keepsFirstFrame?: boolean;
}
/**
 * Параметр модели, который выбирает пользователь: перечень допустимых значений сверх того, что задают
 * проект и приложение (разрешение, пропорции, длительность, число результатов, серия, обязательные
 * значения провайдера). Отбор делает Go по правилам провайдера; значения — в том виде, в каком
 * пишутся в запрос (true, 5, "high"), default — значение сервиса по объявлению.
 */
export interface MediaChoice {
  name: string;
  values: unknown[];
  default?: unknown;
}
export interface MediaModel {
  id: string;
  command: string;
  arguments: Record<string, MediaArgument>;
  slots: Record<string, MediaArgument>;
  limits: Record<string, unknown>;
  appearance?: MediaAppearance;
  /** Выбираемые параметры; нет поля — выбирать нечего. */
  choices?: MediaChoice[];
}
export interface MediaCapabilities {
  provider: string;
  kind: MediaKind;
  available: boolean;
  checkedAt: string;
  models: MediaModel[];
  problems: string[];
  /** Наличие CLI само по себе не доказывает доступность генератора конкретного аккаунта. */
  generationVerified: boolean;
}
/** Задание агента-исполнителя различается по agentJobId, замороженная попытка платного провайдера — по requestDir. */
export type MediaExecutionRef = AgentMediaExecutionRef | PaidMediaExecutionRef;
export interface AgentMediaExecutionRef {
  provider: MediaProviderId;
  kind: 'image';
  requestSha: string;
  agentJobId: string;
}
export interface PaidMediaExecutionRef {
  provider: MediaProviderId;
  kind: MediaKind;
  requestSha: string;
  requestDir: string;
}

/** Подпись команды провайдера для интерфейса; без подписи в реестре остаётся имя команды. */
export function mediaCommandLabel(provider: unknown, command: string): string {
  const id = normalizeMediaProvider(provider);
  const labels = id ? MEDIA_PROVIDERS[id].commandLabels : {};
  return Object.hasOwn(labels, command) ? labels[command] : command;
}

/** Название провайдера для сообщений; неизвестное значение остаётся общим словом. */
export function mediaProviderTitle(value: unknown, fallback: string = providerTexts.generationProvider): string {
  const id = normalizeMediaProvider(value);
  return id ? MEDIA_PROVIDERS[id].title : fallback;
}
