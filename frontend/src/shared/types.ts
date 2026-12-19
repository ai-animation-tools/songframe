import type { VocalModelId } from './vocals';
/** Общие типы API и renderer: состояние приложения, проект, исходники, среда. */
import type { MediaModelSelection } from './media-providers';
import type { SavedLookCheck, SavedLookUse } from './saved-looks';
import type { ProductionProposalSummary } from './production-workflow';
import type { FrameRate } from './video';
import type { SceneViewpoint } from './viewpoint';
import { generationTexts } from './texts/generation';
import { projectDataTexts } from './texts/project-data';

/** Вычисляемое состояние проекта; хранится нигде, выводится из файлов папки. */
export type ProjectState = 'invalid' | 'empty' | 'sourced' | 'timed' | 'scripted' | 'in_production' | 'complete';

export interface ProjectStatus {
  path: string;
  state: ProjectState;
  /** Название из plan/project.json либо имя папки для не-проекта. */
  name: string;
  animaticVideo: string | null;
  /** Частота кадров проекта (fps в plan/project.json); null, если она не задана допустимым числом. */
  fps: number | null;
  /** Признаки, из которых выведено состояние; показываются на странице проекта. */
  checks: {
    marker: boolean;
    sources: boolean;
    timing: boolean;
    cast: boolean;
    treatment: boolean;
    scenes: boolean;
    shotsTotal: number;
    shotsDone: number;
  };
  /** Что мешает перейти дальше или что сломано; пусто у здорового проекта. */
  problems: string[];
}

export interface ProjectHistoryEntry {
  path: string;
  name: string;
  lastOpened: string;
  exists: boolean;
}

export interface AppState {
  packaged: boolean;
  problems: string[];
  /** Постоянная папка состояния: изолированный профиль Go либо явно выбранная SONGFRAME_LOCAL_DIR. */
  localDir: string;
  current: string | null;
  history: ProjectHistoryEntry[];
  platform: 'linux' | 'win32' | 'darwin';
}

export interface CreateProjectInput {
  name: string;
  path: string;
  animaticVideo?: string;
  /** Частота кадров проекта; без неё — DEFAULT_FPS. */
  fps?: number;
}

/** Код типа референса; набор типов открыт и хранится в source/manifest.json (kinds). */
export type ReferenceKind = string;

/** Тип референсов проекта: код, подпись и папка внутри source. */
export interface SourceKind {
  id: string;
  label: string;
  dir: string;
}

export const DEFAULT_SOURCE_KINDS: SourceKind[] = [
  // eslint-disable-next-line no-restricted-syntax -- Исходные подписи типов сохраняются в kinds файла source/manifest.json и принадлежат формату данных.
  { id: 'character', label: 'Персонаж', dir: 'heroes' },
  // eslint-disable-next-line no-restricted-syntax -- Исходные подписи типов сохраняются в kinds файла source/manifest.json и принадлежат формату данных.
  { id: 'vehicle', label: 'Транспорт', dir: 'vehicles' },
  // eslint-disable-next-line no-restricted-syntax -- Исходные подписи типов сохраняются в kinds файла source/manifest.json и принадлежат формату данных.
  { id: 'location', label: 'Локация', dir: 'locations' },
  // eslint-disable-next-line no-restricted-syntax -- Исходные подписи типов сохраняются в kinds файла source/manifest.json и принадлежат формату данных.
  { id: 'prop', label: 'Предмет', dir: 'props' },
  // eslint-disable-next-line no-restricted-syntax -- Исходные подписи типов сохраняются в kinds файла source/manifest.json и принадлежат формату данных.
  { id: 'style', label: 'Стиль', dir: 'style' }
];
export type ReferenceView = 'full' | 'face' | 'front' | 'side' | 'back' | 'top' | 'sheet' | 'other';

export interface ManifestFile {
  path: string;
  sha256: string;
  bytes: number;
}

export interface ReferenceFile extends ManifestFile {
  view: ReferenceView;
  note: string;
  /** Промпт именно этого изображения: путь относительно source; отсутствие не наследует общий промпт. */
  prompt?: string | null;
}

export interface SourceReference {
  id: string;
  kind: ReferenceKind;
  name: string;
  short_name: string;
  /** Общее описание внешности; связанный по ID кастинг использует этот текст как источник appearance. */
  description: string;
  files: ReferenceFile[];
  /** Общий промпт референса; не относится автоматически к отдельным изображениям. */
  prompt: string | null;
}

/** source/manifest.json: что из исходников чем является. */
export interface SourceManifest {
  schema_version: 1;
  /** Типы референсов; у манифестов без поля действует набор по умолчанию. */
  kinds?: SourceKind[];
  track: (ManifestFile & { original_name: string; duration_seconds: number | null }) | null;
  lyrics: (ManifestFile & { lines: number; sections: string[] }) | null;
  idea: ManifestFile | null;
  /** Только оформление проекта; не является референсом кастинга, сцен или генерации. */
  cover: ManifestFile | null;
  references: SourceReference[];
  updated_at: string;
}

/** Ввод формы исходников: новое берётся из абсолютных путей или текста, старое остаётся по умолчанию. */
export interface SourcesInput {
  /** Полный список типов из формы; отсутствие означает набор по умолчанию или прежний из манифеста. */
  kinds?: SourceKind[];
  track: { path: string } | null;
  lyrics: { path: string } | { text: string } | null;
  idea: { path: string } | { text: string } | null;
  cover: { path: string } | { remove: true } | null;
  references: ReferenceInput[];
}

export interface ReferenceInput {
  id: string;
  kind: ReferenceKind;
  name: string;
  short_name: string;
  /** Отсутствие сохраняет описание; первый референс наследует внешность сущности. Пустая строка явно очищает текст. */
  description?: string;
  /** Общий промпт референса, отдельно от промптов изображений. */
  prompt: string;
  files: ReferenceFileInput[];
}

export interface ReferenceFileInput {
  /** Новый файл для копирования (абсолютный путь) либо уже сохранённый (путь внутри source). */
  sourcePath?: string;
  existingPath?: string;
  view: ReferenceView;
  note: string;
  /** Текст промпта: undefined сохраняет прежнюю привязку existingPath, пустая строка удаляет её. */
  prompt?: string;
}

export interface SourcesView {
  manifest: SourceManifest | null;
  lyricsText: string;
  ideaText: string;
  /** Абсолютные пути к файлам для предпросмотра через file://. */
  coverPath: string | null;
  /** Обложка из тегов трека для предпросмотра без записи файлов проекта. */
  trackCoverDataUrl?: string | null;
  referenceFilePaths: Record<string, string>;
  problems: string[];
  /** Код референса → планы с готовыми материалами: файлы такого референса при смене типа остаются на месте. */
  pinnedReferences: Record<string, string[]>;
  /** Код сущности кастинга → её тип: новый референс с тем же кодом берёт этот тип. */
  entityKinds: Record<string, string>;
  /** Внешность сущностей для переноса в форму первого референса. */
  entityDescriptions?: Record<string, string>;
}

export interface EnvironmentCheck {
  id: string;
  label: string;
  ok: boolean;
  /** Что найдено: версия, путь. */
  detail: string;
  /** Что сделать, если не ok. */
  hint: string;
  /** Нужна только для производства, просмотр без неё работает. */
  productionOnly: boolean;
  /** Время фактической проверки, чтобы медленная зависимость была видна в диагностике. */
  elapsedMs?: number;
  /** Незавершённая проверка ещё не означает отсутствие зависимости. */
  status?: 'pending' | 'running' | 'done';
  /** Компонент входит в поставку и не требует отдельной установки. */
  bundled?: boolean;
  /** Внешняя программа, устанавливаемая отдельно по необходимости. */
  external?: boolean;
  /** Строка программы платного провайдера (id из реестра): у неё показывается состояние входа и кнопка входа. */
  loginProvider?: string;
}

export interface ToolResult {
  code: number | null;
  stdout: string;
  stderr: string;
  command: string;
}

export interface PickOptions {
  title?: string;
  filters?: { name: string; extensions: string[] }[];
  multiple?: boolean;
}

export const REFERENCE_VIEW_LABELS: Record<ReferenceView, string> = projectDataTexts.referenceViews;

export const PROJECT_STATE_LABELS: Record<ProjectState, string> = projectDataTexts.projectStates;

/** Строка разметки песни: физический номер строки text.md и оценка границ в секундах трека. */
export interface TimingLine {
  id: number;
  source_line: number;
  start: number;
  end: number;
  verified?: boolean;
  note?: string;
}

/** Слабое акустическое предложение хранится отдельно от принятых интервалов и может пересекаться с ними. */
export interface TimingCandidate {
  source_line: number;
  start: number;
  end: number;
  reason: string;
  acoustic_score?: number;
  /** Заметка пользователя не означает принятие предложенных границ. */
  note?: string;
}

export interface TimingSection {
  /** Автоматическая карта пересчитывается; явно ручные части сохраняют границы пользователя. */
  origin?: 'auto' | 'manual';
  name: string;
  start: number;
  end: number;
  note?: string;
}

/** plan/audio/timing.json версии 2 (версия формата с verified у строк). */
export interface TimingFile {
  version: 2;
  status: string;
  source: string;
  sha256: string | null;
  /** Версия текста, с которым связаны физические номера строк разметки. */
  lyrics_sha256?: string;
  duration_decoded: number | null;
  duration_container: number | null;
  clock: string;
  lines: TimingLine[];
  sections: TimingSection[];
  /** Непринятые предложения не участвуют в проверке пересечений сохранённых lines. */
  candidates?: TimingCandidate[];
  /** Порядок редактора по физическим номерам текста; времена и исходная песня не переставляются. */
  line_order?: number[];
}

export interface LyricsLine {
  /** Физический номер строки в source/text.md, с единицы. */
  number: number;
  text: string;
  /** Заголовок части вида [Припев]: таких строк в разметке нет. */
  header: boolean;
}

export interface TimingView {
  /** Существующий файл непригоден для ручного редактирования. */
  unreadable?: boolean;
  timing: TimingFile | null;
  lyrics: LyricsLine[];
  /** Абсолютный путь трека для плеера и волны или null, если трека нет. */
  trackPath: string | null;
  /** Версия содержимого: путь track.mp3 остаётся прежним при замене трека. */
  trackSha256: string | null;
  /** Версия прочитанного текста для создания новой ручной разметки. */
  lyricsSha256: string | null;
  duration: number | null;
  problems: string[];
}

export interface TimingGenerateOptions {
  vocals?: boolean;
  reset?: boolean;
}

/** Свойство состояния из словаря кастинга: подпись, подсказка, типовые значения, шаблон вопроса чек-листа. */
export interface CastProperty {
  key: string;
  label: string;
  hint?: string;
  values?: string[];
  checklist?: string;
}

export interface CastEntity {
  id: string;
  kind: string;
  name: string;
  short_name: string;
  role: string;
  /** Для связанного референса — управляемая проекция его description; без референса описание принадлежит сущности. */
  appearance: string;
  /** Рост или высота в метрах; нет ключа — не задан. У мира и локаций не бывает: размеры локации задаёт её схема. */
  height?: number;
  /** Длина и ширина транспорта в плане, м; нет ключа — типовые легкового автомобиля. Только у вида «Транспорт». */
  length?: number;
  width?: number;
  /** Пути изображений внутри source; первый основной для карточек. */
  images: string[];
  initial_state: Record<string, string>;
}

/** plan/cast.json: сущности клипа и словарь свойств состояния по типам. */
export interface CastFile {
  schema_version: 1;
  entities: CastEntity[];
  properties: Record<string, CastProperty[]>;
}

export interface CastView {
  cast: CastFile | null;
  manifest: SourceManifest | null;
  /** Абсолютные пути изображений по относительному пути внутри source. */
  imagePaths: Record<string, string>;
  problems: string[];
}

/** Часть песни сценария: время, направление, кто в кадре, липсинк и наибольшая длина плана. */
export interface TreatmentSequence {
  /** Вхождение музыкальной части и распределение эпизодов при постановке по сюжету. */
  occurrence?: number;
  episodeIds?: string[];
  id: string;
  title: string;
  direction: string;
  start: number;
  end: number;
  entities: string[];
  lipsync?: boolean;
  max_shot_seconds?: number;
}

/** Части сценария: логлайн и части песни (sequences) plan/scenes.json без планов — документ первого прохода
 * агента и его сравнения. */
export interface TreatmentFile {
  schema_version: 1;
  logline: string;
  sequences: TreatmentSequence[];
}

export type StateFrom = null | string | { scene: string; phase: 'before' | 'after' | 'same' };
/** Изменения состояния: сущность → свойство → значение; null удаляет свойство. */
export type StateDelta = Record<string, Record<string, string | null>>;

export interface SceneShot {
  id: string;
  original: string;
  sequence: string;
  title?: string;
  start_frame: number;
  end_frame_exclusive: number;
  camera: string;
  action: string;
  continuity: string;
  notes?: string;
  references: string[];
  lipsync: boolean;
  card: { primary_reference: string };
  state_from: StateFrom;
  state_changes: { before?: StateDelta; after?: StateDelta };
  /** План собирается из материала другого плана (стоп-кадр, повтор, замедление) без собственной генерации. */
  derived_from?: { shot: string };
  /** Сборка из опор: план собирается из опор-состояний без генерации видео; у обычного плана поля нет. */
  static_shot?: boolean;
  /** Точка съёмки по схемам локации: сторона, крупность, место камеры и угол обзора. */
  viewpoint?: SceneViewpoint;
}

export interface SceneReference {
  name: string;
  path: string;
  short_name?: string;
}

/** Источники идут в порядке истории. Путь к папке хранится локально. */
export interface PreviousPart {
  id: string;
  title: string;
  snapshot?: string;
}

/** Словесные эпизоды до разметки песни. Логлайн остаётся у ScenesFile. */
export interface StoryOutline {
  summary: string;
  episodes: { id: string; music: string; action: string; needs: string[] }[];
  questions: string[];
}

/** Предыдущие части можно выбрать до написания сюжета и подбора состава. */
export interface ScenarioStory {
  previousParts?: PreviousPart[];
  outline?: StoryOutline;
  /** Требование эпизода → код сущности текущего кастинга. */
  bindings?: Record<string, string>;
}

/** plan/scenes.json: сценарий одним документом — логлайн, части песни и планы с кадровой сеткой и постановкой.
 * До построения планов список scenes пуст, а audio и references появляются вместе с каркасом планов. */
export interface ScenesFile {
  schema_version: 1;
  fps: FrameRate;
  audio?: { path: string; end_seconds: string };
  references?: Record<string, SceneReference>;
  visual_direction?: string;
  story?: ScenarioStory;
  logline: string;
  sequences: TreatmentSequence[];
  scenes: SceneShot[];
}

export type EntityState = Record<string, Record<string, string>>;
export interface ResolvedState {
  before: EntityState;
  after: EntityState;
}

/** Локальная строка редактора. В сценарий входит только part. */
export interface PreviousFolder {
  part: PreviousPart;
  path: string;
}

export interface ScenarioView {
  previousFolders: PreviousFolder[];
  scenes: ScenesFile | null;
  cast: CastFile | null;
  timing: TimingFile | null;
  lyrics: LyricsLine[];
  duration: number | null;
  trackPath: string | null;
  /** Сообщения чтения и проверки без предупреждения о расхождении карты. */
  problems: string[];
  /** Страница показывает предупреждение и разрешает сохранить планы без правок, если проверка пройдена. */
  referencesStale: boolean;
  /** generation.video.provider проекта как есть; нет — провайдер не выбран. По нему берётся предел длины запроса видео. */
  videoProvider?: unknown;
}

/** Где задано значение состояния: начальное состояние кастинга или изменение плана в его фазе. */
export type StateSource = { kind: 'cast' } | { kind: 'plan'; shot: string; phase: 'before' | 'after' };

/** Префикс формата вычисленной врезки: Go создаёт строку, renderer распознаёт отсутствие состояния. */
// eslint-disable-next-line no-restricted-syntax -- Служебный маркер данных BriefResult нужен для фильтрации, это не редактируемая UI-подпись.
export const BRIEF_STATE_UNSET_PREFIX = 'Состояние не задано';

export interface BriefResult {
  shot: string;
  phase: 'before' | 'after';
  state: EntityState;
  /** Источник каждого значения state: по нему интерфейс ведёт к месту правки. */
  sources: Record<string, Record<string, StateSource>>;
  /** Подписи свойств из словаря кастинга или набора по умолчанию — те же, что в тексте врезки. */
  labels: Record<string, Record<string, string>>;
  /** Состояние до правок этого блока плана: для первого кадра — унаследованное, для итога — первый кадр. */
  inherited: EntityState;
  /**
   * Сущности плана в порядке врезки: мир, «В кадре (референсы)» и те, чьё состояние план меняет. state содержит
   * все сущности с состоянием; paragraph, checklist и text построены только по scope.
   */
  scope: string[];
  paragraph: string;
  checklist: string[];
  text: string;
}

/**
 * Производство: completed означает приёмку по текущей постановке, stale — комплект принят по прежней постановке
 * и требует нового производства; доступность монтажного файла отражена в asset.video.
 */
export type ShotProductionState = 'planned' | 'progress' | 'completed' | 'stale' | 'unknown' | 'outdated';

/** Как сохранять реестр: изменение постановки требует нового производства либо принятые материалы остаются в силе. */
export type ScenesSaveMode = 'production' | 'keep';

/** План, чей отпечаток постановки меняет черновик реестра. */
export interface ScenarioImpactShot {
  id: string;
  /** Причина по формальным связям: своя постановка, границы, унаследованное состояние, правила части, источник. */
  reason: string;
  state: ShotProductionState;
  /** Есть принятый комплект или пакет плана: только для них изменение означает новое производство. */
  produced: boolean;
  /** Есть принятый комплект: при produced без accepted у плана только попытка в работе. */
  accepted: boolean;
  /**
   * Производство есть, но приёмка не переносится из-за устаревания или несовместимости комплекта с будущим окном/источником,
   * а подходящей рабочей попытки нет: выбор «оставить» или
   * «продолжить» ничего не перенёс бы, поэтому окно его не предлагает. Без поля — переносить есть что.
   */
  nothingToKeep?: boolean;
  /**
   * Принятый комплект устарел или несовместим с будущим окном/источником, а продолжить можно только попытку: выбор подписан как
   * выбор о попытке, а не о принятом видео. Без поля — принятие переносится, если план принят.
   */
  acceptanceLost?: boolean;
}

export interface ScenarioSaveImpact {
  /** Версия производства и черновика на момент оценки; подтверждение возвращает её без обновления. */
  productionVersion: string;
  /** Затронутые планы в порядке реестра; пусто, если постановка ни одного плана не меняется. */
  shots: ScenarioImpactShot[];
}

/**
 * Раздел приложения, к которому относятся файлы проекта в истории Git: страница-владелец
 * источника, производные представления (`views`) и прочие файлы (`other`).
 */
export type ProjectSection = 'project' | 'sources' | 'timing' | 'cast' | 'scenario' | 'production' | 'scenes' | 'montage' | 'animatic' | 'views' | 'other';

/** Разделы, которые можно вернуть к точке: восстанавливаются только их файлы-источники. */
export type RestorableSection = 'timing' | 'cast' | 'scenario';

/** Точка сохранения проекта — коммит Git. */
export interface ProjectPoint {
  id: string;
  /** Время автора, RFC 3339. */
  date: string;
  message: string;
  /** Разделы, изменённые точкой относительно предыдущей. */
  sections: ProjectSection[];
}

/** Git проекта на странице «Проект»; available=false — Git нет или папка не корень репозитория. */
export interface ProjectHistoryStatus {
  available: boolean;
  /** Разделы несохранённых изменений в порядке навигации. */
  sections: ProjectSection[];
  changedFiles: number;
  /** Последняя точка; null в репозитории без коммитов. */
  head: ProjectPoint | null;
  /** Почему не создалась последняя автоматическая точка; пусто, если с тех пор точка сохранилась. */
  autoError: string;
}

/** Операции frontend, перед которыми приложение само сохраняет точку. */
export type ProjectCheckpointOperation = 'recalculateBounds';

export interface ProjectRestoreResult {
  status: ProjectHistoryStatus;
  /** Почему не пересобрались представления после возврата; сам возврат выполнен. */
  viewsError: string;
}

/** Чем сценарий точки отличается от текущего: планы, которые при возврате изменятся или появятся, и исчезнут. */
export interface ProjectScenarioComparison {
  /** В точке нет plan/scenes.json. */
  missing: boolean;
  shots: ScenarioImpactShot[];
  removed: string[];
}

/** frame — только эта опора; following — эта и все следующие генерации опор пакета. */
export type KeyframeNoteScope = 'frame' | 'following';

export interface KeyframeNote {
  id: number;
  frame: string | null;
  note: string;
  scope: KeyframeNoteScope;
  active: boolean;
  at?: string;
}

export interface PackageKeyframe {
  id: string;
  role: 'first' | 'middle' | 'last';
  time_seconds: number;
  note?: string | null;
  /** Абсолютный путь к изображению кандидата или принятой опоры. */
  imagePath: string | null;
  /** SHA-256 файла опоры: замена пишет тот же путь, метка в адресе картинки не даёт показать прежнюю из кэша. Пусто без метки. */
  version?: string;
  approved: boolean;
  /** Прежние варианты опоры в истории попытки, от новых к старым; без них поля нет. */
  variants?: PackageFrameVariant[];
}

/** Прежний вариант опоры: заменён новым кандидатом и хранится в истории попытки. */
export interface PackageFrameVariant {
  /** Имя записи варианта: его передают в production.restoreFrame. */
  name: string;
  /** Абсолютный путь изображения. */
  imagePath: string;
  /** Когда вариант перестал быть текущим (ISO, UTC). */
  savedAt: string;
}

/** Строка песни в окне речевого плана: по ней предлагаются границы среза. */
export interface SpeechLine {
  text: string | null;
  start: number;
  end: number;
}

/** Единица стоимости видео, созданного вне приложения: кредиты сервиса, рубли или доллары. */
export type ManualCostUnit = 'credits' | 'RUB' | 'USD';

/** Видео для пакета ручной генерации: файл, источник и необязательные стоимость и примечание. */
export interface ManualVideo {
  file: string;
  source: string;
  costAmount: number | null;
  costUnit: ManualCostUnit | '';
  note: string;
}

/**
 * Роль изображения во входах генерации: первый кадр, промежуточный, последний или референс. Референс стоит
 * в любом месте списка и не считается кадром при проверке «первый — только первым, последний — только последним».
 */
export type OwnVideoInputRole = 'first' | 'middle' | 'last' | 'reference';

/** Изображение, по которому своё видео сделано вне приложения: абсолютный путь файла и роль во входах. */
export interface OwnVideoInput {
  file: string;
  role: OwnVideoInputRole;
}

/**
 * Как своё видео плана получено вне приложения: входы генерации по порядку и промпт. Комплект хранит их как у
 * обычной генерации; видео без них (снятое на телефон) передаёт пустой список и пустой промпт. editSource — абсолютный
 * путь MP4, которое правили в сервисе; без правки поля нет.
 */
export interface OwnVideoGeneration {
  inputs: OwnVideoInput[];
  prompt: string;
  editSource?: string;
}

/** attempt.json manual_generation: откуда видео ручной генерации и что о нём записал пользователь. */
export interface ManualGeneration {
  source: string;
  original_name: string;
  attached_at: string;
  cost: { amount: number; unit: ManualCostUnit } | null;
  description: string | null;
}

/** Вариант видеопромпта: оригинал на языке провайдера видео или русский перевод. */
export type PromptVariant = 'original' | 'translation';

/** Оригинал и перевод видеопромпта и вариант, выбранный к отправке (или отправленный). */
export interface PromptVariants {
  original: string;
  translation: string;
  selected: PromptVariant;
}

/**
 * Как получено видео принятого плана — по снимку комплекта assets/shots/Mxx (рабочий пакет попытки приёмка удаляет).
 * Пути — к существующим файлам комплекта; отсутствующее сведение — null.
 */
export interface AcceptedKit {
  /** id провайдера видео из снимка запроса. */
  provider: string | null;
  /** Номер генерации у сервиса; null у ручной генерации и ручной загрузки. */
  generationId: string | null;
  /** Видео создано вне приложения: источник, стоимость, примечание. */
  manualGeneration?: ManualGeneration;
  /** Своё видео плана: описания нет; опоры и видеопромпт — только если пользователь указал их при загрузке. */
  ownVideo?: boolean;
  /** Сборка из опор: видео собрано приложением из опор-состояний, промпта и запроса нет; images — сами состояния. */
  static?: boolean;
  /** Видеопромпт, переданный в генерацию. */
  prompt: string | null;
  /** Оригинал и перевод видеопромпта, если попытка их предлагала; selected — отправленный вариант. */
  promptVariants?: PromptVariants;
  /** Изображения, переданные в генерацию (опоры), по порядку входов; role — роль входа из комплекта, null — не записана. */
  images: { path: string; role: string | null }[];
  /** Исходное видео правки своего видео (роль «Исходное видео правки»); поля нет, если видео не правилось. */
  editSource?: { path: string; role: string | null } | null;
  /** Срез речи речевого плана и его границы в песне. */
  speech: { path: string; start: number | null; end: number | null } | null;
  /** Метка версии комплекта (sha256 принятого видео) для адресов его картинок; нет — манифест её не хранит. */
  version?: string;
}

/**
 * Известный расход одного источника в одной единице. Кредиты разных сервисов не складываются:
 * provider — id провайдера отправок, null — ручные генерации (единицы credits, RUB, USD); unit null — единица неизвестна.
 */
export interface SpendTotal {
  provider: string | null;
  unit: string | null;
  amount: number;
}

/** Параметры показанного оригинала попытки по ffprobe; 0 и пустая строка — величина неизвестна. */
/** Строка песни на шкале предпросмотра участка: секунды от начала окна плана. */
export interface CutPreviewLine {
  text: string;
  start: number;
  end: number;
}

/** Кадр принятого видео, сохранённый «Взять кадр»: файл PNG, папка с ним и номер кадра в принятом видео. */
export interface AcceptedFrame {
  path: string;
  folder: string;
  frame: number;
}

/** Предпросмотр участка в окне приёмки (production.cutPreview): ролик как будущая приёмка, под звук окна песни. */
export interface CutPreview {
  /** Абсолютный путь ролика в preview/ попытки: открывается через shell.fileUrl. */
  path: string;
  /** Длина ролика — ровно окно плана, кадров. */
  frames: number;
  /** В ролик наложен участок песни окна; false — файла песни нет. */
  audio: boolean;
  /** Строки песни, пересекающие окно. */
  lines: CutPreviewLine[];
  /** Почему строк нет: разметки нет, трек сменился и т. п. */
  lyricProblem: string | null;
}

/**
 * Попытка, которую удалит приёмка другой попытки плана (production.acceptCleanup), с тем, что за неё заплачено:
 * видео отправлено сервису, видео сделано вне приложения или отправлены опоры. totals — известные суммы по источнику и
 * единице; unknown — есть отправка или видео без известной суммы, totals — нижняя граница.
 */
export interface CleanupAttempt {
  dir: string;
  relative: string;
  paidVideo: boolean;
  uploadedVideo: boolean;
  paidImages: number;
  totals: SpendTotal[];
  unknown: boolean;
}

export interface ResultMedia {
  seconds: number;
  width: number;
  height: number;
  /** r_frame_rate видеопотока как есть: «30/1», «30000/1001». */
  frameRate: string;
}

/**
 * Расход плана по журналу plan/spend.json и живым попыткам, в исходных единицах.
 * Неизвестный расход в суммы не входит: при unknown > 0 суммы и стоимость секунды — нижняя граница.
 */
export interface ShotSpend {
  /** Попытки с хотя бы одной отправкой. */
  attempts: number;
  /** Из них попытки, папки которых удалены; 0 у принятого плана. */
  removed: number;
  images: number;
  videos: number;
  /** Отправки видео, не ставшие принятым результатом; 0, пока план не принят. */
  rejected: number;
  /** Свои опоры, загруженные файлом; в images не входят. */
  ownImages: number;
  /** Отправки сервису с неизвестным списанием, сумму которых пользователь не указал. */
  unknown: number;
  /** Видео вне приложения без цены и принятое видео без записи (missing); своя опора без цены не входит. */
  unpriced: number;
  /** План принят, а записи принятого видео в журнале нет: цену указывают через priceAccepted. */
  missing: boolean;
  /** Принятое видео собрано приложением из опор без оплаты: цену у него не спрашивают, расход — только опоры. */
  local: boolean;
  /** Видео, созданные вне приложения (ручная генерация, своё видео). */
  manual: number;
  totals: SpendTotal[];
  /** Длина принятого материала, с; null — план не принят. */
  acceptedSeconds: number | null;
  /** Суммы на секунду принятого материала. */
  perSecond: SpendTotal[];
  /** Записи плана для окна «Расход Mxx». */
  entries: SpendEntry[];
}

/** Запись расхода, которую правит пользователь: её поля возвращаются в production.setSpendAmount как есть. */
export interface SpendRef {
  shot: string;
  attempt: string;
  kind: string;
  provider: string;
  requestSha256: string;
  generationId: string | null;
  frame: string;
  fileSha256: string;
}

/** Запись расхода плана: видео или изображение, источник, сумма и можно ли её указать. */
export interface SpendEntry {
  ref: SpendRef;
  kind: 'video' | 'image';
  /** Сервис отправки; null — материал создан вне приложения. */
  provider: string | null;
  status: 'sent' | 'unknown' | 'manual';
  amount: number | null;
  unit: string | null;
  /** Опора своей опоры; пусто у видео и отправок изображений. */
  frame: string;
  /** Видео стало принятым результатом плана. */
  accepted: boolean;
  /** Цена принятого плана без отправки (указана по комплекту). */
  kit: boolean;
  /** Папки попытки уже нет. */
  removed: boolean;
  /** Сумму отправки или исправленную цену указал пользователь. */
  userAmount: boolean;
  /** Сервис не сообщил списание: сумма — цена, одобренная перед отправкой. */
  estimated: boolean;
  /** Стоимость можно указать или исправить: всё, что не сообщил сервис, включая оценку. */
  editable: boolean;
  /** Дата расхода (RFC 3339); пусто — неизвестна. */
  at: string;
}

/**
 * Покупка у сервиса: «$ usd за units единиц» в день покупки — кредиты сервиса или рубли. Покупки пополняют баланс,
 * траты оцениваются в долларах по средней цене баланса на их дату.
 */
export interface SpendPurchase {
  /** Пусто у новой покупки: ID назначит Go при сохранении. */
  id: string;
  /** День покупки ГГГГ-ММ-ДД. */
  date: string;
  /** Разовая покупка кредитов, месячная или годовая подписка; у рублей — только once. Годовая приходит долями по месяцам. */
  kind: 'once' | 'monthly' | 'yearly';
  /** Сервис, чьи кредиты куплены; пусто у рублей. */
  provider: string;
  unit: 'credits' | 'RUB';
  /** Долларов (у годовой подписки — за год). */
  usd: number;
  /** Единиц (у годовой подписки — кредитов за год). */
  units: number;
}

/** Строка расхода вне приложения, как её вводит пользователь. */
export interface SpendOutside {
  /** День ГГГГ-ММ-ДД. */
  date: string;
  kind: 'video' | 'image';
  amount: number;
  /** credits, RUB или USD. */
  unit: string;
  /** Сервис кредитов; обязателен для credits. */
  provider: string;
  note: string;
}

/** Во что превратились деньги записи на странице «Расход». */
export type SpendRowStatus = 'accepted' | 'lost' | 'working' | 'casting' | 'outside';

/** Запись журнала расходов на странице «Расход». */
export interface SpendRow {
  /** Устойчивый ключ строки: по нему выбираются строки экспорта. */
  id: string;
  ref: SpendRef;
  /** План; пусто у «Кастинга» и расхода вне приложения. */
  shot: string;
  /** ID части сценария плана; пусто вне плана. */
  part: string;
  kind: 'video' | 'image';
  /** Своя опора, загруженная файлом. */
  own: boolean;
  source: 'plan' | 'casting' | 'outside';
  status: SpendRowStatus;
  provider: string | null;
  /** null — расход неизвестен. */
  amount: number | null;
  unit: string | null;
  /** Сумма — одобренная перед отправкой цена: сервис списание не сообщил. */
  estimated: boolean;
  /** Сумма в долларах по средней цене баланса покупок на дату записи; null — нет даты, суммы или покупок до неё. */
  usd: number | null;
  /** Трата превысила купленный баланс: превышение оценено по текущей средней цене. */
  usdEstimated: boolean;
  /** Дата RFC 3339; пусто — неизвестна, её можно указать. */
  at: string;
  /** Подпись строки вне плана: начало описания кастинга или примечание пользователя. */
  note: string;
  /** Ключ строки вне приложения для правки и удаления; пусто у остальных. */
  outsideId: string;
  /** Поля строки вне приложения для окна правки; null у остальных. */
  outside: SpendOutside | null;
}

/** Данные страницы «Расход». */
export interface SpendPage {
  rows: SpendRow[];
  /** Части сценария для фильтра. */
  parts: { id: string; title: string }[];
  /** В «Настройках» есть покупки: без них сумм в $ нет. */
  hasPurchases: boolean;
}

/** Расход плана для бейджа в списке; entries — число записей, 0 — план ещё ничего не стоил. */
export interface ShotSpendBadge {
  shot: string;
  totals: SpendTotal[];
  unknown: number;
  unpriced: number;
  missing: boolean;
  entries: number;
}

/** Сумма расхода клипа в одной единице одного источника и планы, из которых она сложилась. */
export interface ProjectSpendTotal extends SpendTotal {
  shots: string[];
}

/** Расход клипа по всем планам реестра без производных; суммы разных единиц не складываются. */
export interface ProjectSpend {
  shots: ShotSpendBadge[];
  totals: ProjectSpendTotal[];
  /** Планы с видео без цены или принятые без записи. */
  unpriced: string[];
  /** Планы с отправками, списание которых неизвестно. */
  unknown: string[];
  videos: number;
  images: number;
  manual: number;
  ownImages: number;
  rejected: number;
}

/** Вид отправки журнала plan/prompt-log: задание агента, изображения агентом, платный запрос изображения или видео. */
export type PromptLogKind = 'agent' | 'agent_images' | 'image' | 'video';
/** Итог отправки; running без выполняющегося задания приложение показывает как interrupted. */
export type PromptLogStatus = 'running' | 'completed' | 'failed' | 'cancelled' | 'interrupted';
/** Страница проекта и план, к которым относится отправка. */
export interface PromptLogPlace {
  page: string;
  shot?: string;
}

/** Строка списка страницы «Отправки»: без полных текстов. */
export interface PromptLogSummary {
  id: string;
  kind: PromptLogKind;
  title: string;
  /** id агента (agent, agent_images) или провайдера медиа (image, video). */
  executor: string;
  model: string;
  place: PromptLogPlace | null;
  startedAt: string;
  finishedAt: string | null;
  status: PromptLogStatus;
  error: string;
  paid: boolean;
}

/** Полная запись отправки: тексты очищены от секретов и ограничены по длине (truncated). */
export interface PromptLogRecord {
  id: string;
  kind: PromptLogKind;
  title: string;
  executor: string;
  model?: string;
  place: PromptLogPlace | null;
  started_at: string;
  finished_at: string | null;
  status: PromptLogStatus;
  prompt: string;
  /** Контекст агента или параметры платного запроса (JSON). */
  context: string;
  /** Пути от проекта (вне проекта — имя файла) и SHA-256 вложений. */
  attachments: { path: string; sha256: string }[];
  response: string;
  error: string;
  paid: { request_sha256: string; parameters?: unknown; generation_id: string | null; amount: number | null; unit: string | null } | null;
  truncated: boolean;
}

/** Точный срез песни речевого плана в пакете: audio/speech.wav и audio/audio-recipe.json. */
export interface PackageSpeech {
  path: string;
  recipe: string;
  start: number;
  end: number;
  lines: SpeechLine[];
}

/** Предложение среза по разметке: строки в окне плана и границы с запасом. */
export interface SpeechPlan {
  shot: string;
  window: { start: number; end: number };
  lines: SpeechLine[];
  proposed: { start: number; end: number } | null;
  /** Допустимая длина звукового входа у провайдера видео проекта (поле lipSync реестра); null — липсинк не поддерживается. */
  lipSync: { min: number; max: number } | null;
  /** Абсолютный путь песни из реестра сцен для прослушивания границ; null — файл не найден. */
  track: string | null;
}

export interface PackageView {
  /** Причина недоступности повтора именно этого результата в обзоре плана. */
  retryProblem?: string;
  /** Хеш показанных оригиналов не меняется от записи ответа пользователя. */
  resultToken?: string;
  /** Связь ответа с показанным вопросом и его материалами. */
  decisionToken?: string;
  /** Папка пакета (абсолютный путь). */
  dir: string;
  relative: string;
  shot: string;
  stage: string;
  stageLabel: string;
  waitReason: string | null;
  mode: string | null;
  retryOf: string | null;
  batch: string | null;
  timing: { frames?: number; window_seconds?: number; request_seconds?: number | null } | null;
  keyframes: PackageKeyframe[];
  /**
   * Попытка по референсам (опор нет, видео строится по картинкам места и героев) или правка готового видео (описания и опор
   * нет, видео строится по исходному ролику и картинкам); у попытки по опорам поля нет.
   */
  generationMethod?: 'references' | 'edit';
  /** Картинки попытки: референсы или, у правки, картинки того, что добавляется (role entity, всегда утверждены). */
  references?: PackageReference[];
  /** Исходник попытки правки; у остальных попыток нет. */
  edit?: PackageEdit | null;
  /** Описание этапа 1 из description.md пакета, если агент его записал. */
  description: string | null;
  /** Видеопромпт попытки: path и text — вариант, выбранный к отправке; variants — оригинал и перевод, если агент предложил перевод. */
  prompt: { path: string; approved: boolean; text: string; variants?: PromptVariants } | null;
  request: {
    dir: string;
    kind?: 'image' | 'video';
    provider?: string;
    command?: string;
    frameId?: string;
    sha256: string | null;
    model: string;
    modelSelection?: MediaModelSelection;
    parameters: Record<string, unknown>;
    inputs: { slot?: string; role?: string; path: string; imagePath: string }[];
    attemptStatus: string | null;
    /** Решение об отсутствии генерации записано; нужно завершить возврат к новому подтверждению. */
    notCreatedRecovery?: boolean;
    /** Число заказанных опор и признак незавершённого копирования из истории. */
    outputs?: number;
    attachPending?: boolean;
    /** Замороженный текст из папки попытки; может отличаться от черновика пакета. */
    promptText?: string | null;
    /** Образы сущностей замороженного запроса: какой образ аккаунта уходит у какого героя; нет — запрос без образов. */
    savedLooks?: SavedLookUse[];
    /** Герои с меткой в видеопромпте попытки без образа в запросе: модель запроса образы не принимает. */
    lostLooks?: string[];
    generationId: string | null;
    /** Оригинал загрузил пользователь из истории генераций сервиса после неизвестного исхода отправки; ID задания нет. */
    manualResult: boolean;
    creditsConsumed: number | null;
    /** manual — пакет ручной генерации: видео создаётся вне приложения, отправки сервису нет. */
    mode?: 'manual';
    /** Сведения о видео, загруженном в пакет ручной генерации. */
    manualGeneration?: ManualGeneration;
    /** Своё видео плана: попытка без описания, опор и промпта, видео пользователь сделал сам. */
    ownVideo?: boolean;
    /** Абсолютные пути скачанных оригиналов. */
    downloads: string[];
  } | null;
  /** Речевой план: подготовленный точный WAV пакета или null. */
  speech?: PackageSpeech | null;
  /** frame — вопрос о конкретной опоре: опоры создаются и согласуются по одной. */
  pendingDecision: { stage: string; question: string; options: string[]; asked_at?: string; frame?: string } | null;
  decision: { stage: string; verdict: string | null; note?: string; at?: string } | null;
  /** Замечания к опорам пакета: учитываются при генерации этой опоры или и следующих. */
  keyframeNotes: KeyframeNote[];
  /** Постановка плана изменилась после подготовки пакета: отправка и согласования заблокированы до решения пользователя. */
  sceneChanged: boolean;
  /** Файлы технической сводки (контактный лист, превью), если она уже сделана. */
  preview: string[];
  problems: string[];
}

/**
 * Картинка запроса попытки по референсам: role start — кадр принятого предшественника, place — картинка места (изображение
 * сущности кастинга с entity или кадр принятого плана без entity), entity — изображение героя или предмета (entity — её ID);
 * source — исходный путь от проекта, imagePath — абсолютный путь копии в попытке; approved — утверждена.
 */
export interface PackageReference {
  id: string;
  role: 'start' | 'place' | 'entity';
  entity: string | null;
  source: string | null;
  imagePath: string | null;
  /** SHA-256 копии: ключ кэша картинки — замена пишет тот же файл. */
  version: string;
  approved: boolean;
}

/**
 * Исходник попытки правки: from — результат попытки (attempt) или принятый комплект (kit); video — оригинал или принятый ролик;
 * source — файл исходника от проекта; startSeconds и endSeconds — участок исходника, seconds — его длина; path — абсолютный
 * путь вырезанного участка в попытке (нет, если файла нет); request — что исправить, словами пользователя.
 */
export interface PackageEdit {
  from: 'attempt' | 'kit';
  package: string | null;
  video: 'original' | 'accepted';
  source: string;
  startSeconds: number;
  endSeconds: number;
  seconds: number;
  path: string | null;
  request: string;
  /** Герои, чей облик в правке держит сохранённый образ (выбор окна «Исправить деталь»). */
  looks: { code: string; name: string }[];
}

/** Рецепт принятого участка комплекта (manifest.json accepted_edit): подпись под видео принятого участка. */
export interface AssetEdit {
  /** Частота кадров принятого участка (accepted_edit.fps). */
  fps: number;
  frames: number;
  duration: number;
  sourceInterval: [number, number] | null;
  stillAt: number | null;
  speed: string;
  /** Части скорости участка: секунды оригинала и скорость точной дробью; пусто — одна скорость speed. */
  speedParts: { start: number; end: number; speed: string }[];
  holdFirst: number;
  holdLast: number;
  note: string;
}

export interface ShotProduction {
  id: string;
  title: string;
  original: string;
  start: number;
  end: number;
  lipsync: boolean;
  state: ShotProductionState;
  stageLabel: string;
  /** Известная причина недоступности повтора по сохранённому запросу; проверка не запускает инструменты. */
  regenerateProblem: string | null;
  /** Причина устаревания, включая замену или отсутствие использованного источника. */
  staleReason?: string | null;
  /** Код причины устаревания (scene_changed — изменилась постановка самого плана); у неустаревшего плана нет. */
  staleCode?: string;
  /** Источник материала по актуальному derived_from сценария; иначе null. */
  derivedFrom: string | null;
  /** Сборка из опор по сценарию: видео собирает приложение из опор-состояний, запроса видео нет. */
  staticShot?: boolean;
  /** Пакет плана ждёт действия пользователя: вопрос, подтверждение запроса, просмотр результата, запуск доработки. */
  attention: string | null;
  /**
   * Принятые материалы в assets: пути только к существующим файлам видео и оригинала. originalMedia и
   * edit Go отдаёт всегда — подписи под плеерами; frame — изображение карточки плана: первая опора из папки
   * комплекта, без опор — первый кадр принятого видео; frameVersion — метка версии этой картинки для адреса.
   * Все четыре необязательны для коротких фикстур тестов.
   */
  asset: {
    dir: string;
    video: string | null;
    /** Отпечаток принятого видео: обновляет плеер и сведения комплекта после замены файла. */
    version?: string;
    original: string | null;
    originalMedia?: string | null;
    edit?: AssetEdit;
    frame?: string | null;
    frameVersion?: string | null;
    /** Комплект принят своим видео: оригинал — загруженный файл, не скачанная генерация. */
    ownVideo?: boolean;
  } | null;
  packages: PackageView[];
  /** Предложение агента, которое ещё не применено и не отклонено; null — такого нет. */
  proposal?: ProductionProposalSummary | null;
  /** Расход плана для бейджа; null у производного плана и при повреждённом журнале. */
  spend?: ShotSpendBadge | null;
}

/** Папка в plan/awaiting или plan/batches без читаемого workflow.json: приложение её не ведёт, но она мешает очереди. */
export interface BrokenPackage {
  dir: string;
  relative: string;
  shot: string | null;
  reason: string;
}

export interface ProductionView {
  shots: ShotProduction[];
  /** Повреждённые или недописанные папки пакетов; удаляются кнопкой, инструменты их не трогают. */
  broken: BrokenPackage[];
  problems: string[];
  /** Есть ли программа каждого платного провайдера (по id): без неё действия недоступны, просмотр работает. */
  tools: { providers: Record<string, boolean> };
}

/** Актуальная стоимость показанного запроса; token одноразовый и не переживает перезапуск. */
export interface ProductionQuote {
  token: string;
  requestSha: string;
  verdict: 'ok' | 'insufficient_balance' | 'cost_or_balance_unknown';
  credits: number | null;
  balance: number | null;
  reasons: string[];
  fromObservedCharge?: boolean;
  /** Образы запроса, требующие внимания: missing блокирует отправку, changed и stale — предупреждения. */
  looks: SavedLookCheck[];
}

export type JobKind = 'submit' | 'regenerate' | 'accept' | 'contact_sheet' | 'tool' | 'check' | 'review' | 'animatic' | 'model_download';

/** Шаг задания: один вызов инструмента с его кодом завершения. */
export interface JobStepInfo {
  label: string;
  tool: string;
  status: 'pending' | 'running' | 'done' | 'failed';
  code: number | null;
}

export interface JobInfo {
  id: string;
  /** Проект задания; отсутствие значения означает общее задание приложения. */
  project?: string | null;
  kind: JobKind;
  title: string;
  /** interrupted: по сохранённым сведениям задание выполнялось, когда программа закрылась или завершилась сбоем. */
  status: 'running' | 'done' | 'failed' | 'interrupted';
  startedAt: string;
  finishedAt: string | null;
  /** Хвост журнала; полный лог в localDir/jobs/<id>.log. У заданий прошлых сеансов в списке пуст и читается из файла через get. */
  log: string;
  code: number | null;
  /** Причина первого обязательного сбоя, пригодная для показа без открытия журнала. */
  error?: string;
  /** Только для failed по явной остановке пользователем в текущем сеансе. */
  cancelledByUser?: boolean;
  /** Ошибка сохранения истории текущего сеанса; не меняет итог предметного задания. */
  storageError?: string;
  steps: JobStepInfo[];
  /** Загрузка весов относится к приложению, а не к данным текущего клипа. */
  modelDownload?: { model: 'song-timing-v1' | VocalModelId; directory: string };
  /** Сведения загружены из localDir/jobs/<id>.json, задание запускалось в прошлом сеансе программы. */
  previousSession?: boolean;
}

/** Подпись и причина задания, прерванного закрытием программы. */
export const JOB_INTERRUPTED_MESSAGE = projectDataTexts.jobInterrupted;

/** Остаток кредитов платного провайдера: единицы — как отдаёт его адаптер; checkedAt — время запроса (UTC, ISO 8601). */
export interface ProviderBalance {
  credits: number;
  checkedAt: string;
}

/** Сведения о прошлом сеансе программы для уведомления и отчёта разработчику. */
export interface PreviousSessionInfo {
  /** Прошлый сеанс начался, но не дошёл до штатного выхода. */
  crashed: boolean;
  startedAt: string | null;
  version: string | null;
}

/** Необработанная ошибка renderer для журнала сбоев: только текст, источник и стек. */
export interface RendererErrorReport {
  kind: 'error' | 'unhandledrejection';
  message: string;
  source?: string;
  stack?: string;
}

/** Проверка проекта из панели: какой инструмент и с какими ключами запускается. */
export type CheckId = 'lint' | 'views' | 'assets' | 'workspace' | 'status';

export interface CheckInfo {
  id: CheckId;
  label: string;
  description: string;
  tool: string;
  /** Проверка осмысленна только при наличии реестра сцен. */
  needsScenes: boolean;
}

export interface CheckOptions {
  /** lint_registry: предупреждения тоже считать ошибками. */
  strict?: boolean;
  /** shot_status: только кандидат next и очередь. */
  next?: boolean;
}

export interface ReviewOptions {
  /** Коды планов подряд по шкале: готовые идут клипами, остальные карточками. */
  shots: string[];
  /** Проверка параметров и медиа без кодирования и записи; рецепт выводится только в журнал задания. */
  planOnly: boolean;
}

/** Собранная проба стыков в plan/batches: MP4 и одноимённый JSON с рецептом. */
export interface ReviewInfo {
  dir: string;
  video: string;
  manifest: string;
  shots: string[];
  totalFrames: number;
  createdAt: string;
}

export type DurationRule = 'min_supported_strictly_greater_than_window' | 'min_supported_not_less_than_window' | 'exact_window';

export const DURATION_RULES: DurationRule[] = ['min_supported_strictly_greater_than_window', 'min_supported_not_less_than_window', 'exact_window'];

export const DURATION_RULE_LABELS: Record<DurationRule, string> = generationTexts.durationRules;

/** Настройки видео; неизвестные параметры сохраняются для подключаемых провайдеров. */
export interface VideoGenerationSettings {
  provider: string;
  /** Только явный выбор пользователя; старое имя провайдера само по себе выбором не считается. */
  provider_selected?: boolean;
  resolution: string;
  aspect_ratio: string;
  watermark: boolean;
  duration_rule: DurationRule;
  model?: string;
  options?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface ImageGenerationSettings {
  provider: string;
  /** Только явный выбор пользователя; отсутствие маркера оставляет генерацию ненастроенной. */
  provider_selected?: boolean;
  aspect_ratio?: string;
  resolution?: string;
  /** Платный провайдер: предпочтительная модель генерации. Агент-исполнитель: модель агента, вызывающего встроенный генератор. */
  model?: string;
  outputs?: number;
  watermark?: boolean;
  options?: Record<string, unknown>;
  [key: string]: unknown;
}

/** Независимые настройки медиа: отсутствующий блок не наследуется из другого. */
export interface GenerationSettings {
  video: VideoGenerationSettings | null;
  image: ImageGenerationSettings | null;
  [key: string]: unknown;
}

// Значения по умолчанию не выбирают провайдера: его выбирает пользователь в настройках проекта.
export const DEFAULT_VIDEO_GENERATION: VideoGenerationSettings = {
  provider: '',
  resolution: '1080p',
  aspect_ratio: '16:9',
  watermark: false,
  duration_rule: 'min_supported_strictly_greater_than_window'
};

// Параметры запроса по умолчанию задаёт реестр провайдеров (MediaProviderInfo.defaults).
export const DEFAULT_IMAGE_GENERATION: ImageGenerationSettings = { provider: '' };

export const DEFAULT_GENERATION: GenerationSettings = {
  video: null,
  image: null
};

/** Редактируемая часть plan/project.json; прочие поля файла сохраняются как есть. */
export interface ProjectSettings {
  /** Постоянные инструкции текстовому агенту; в JSON — agent_instructions, без изменения содержимого. */
  agentInstructions?: string;
  name: string;
  animaticVideo: string;
  /** null, если блока в файле нет: панель предлагает заполнить. */
  generation: GenerationSettings | null;
}

export interface AcceptOptions {
  expectedCleanup?: CleanupAttempt[];
  expectedResultToken?: string;
  /** Явное согласие заменить уже принятый комплект: прежний переезжает в assets/replaced/Mxx. */
  replaceExisting?: boolean;
  /** full: оригинал целиком совпадает с окном; cut: участок оригинала в секундах. */
  mode: 'full' | 'cut';
  cutStart?: number;
  cutEnd?: number;
  speed?: string;
  /**
   * Скорость по частям участка вместо speed: конец каждой части в секундах оригинала (кадр сетки
   * проекта) и её скорость; последняя часть кончается концом участка.
   */
  speedParts?: AcceptSpeedPart[];
  holdFirst?: number;
  holdLast?: number;
}

/** Часть участка со своей скоростью: конец в секундах оригинала и скорость десятичной дробью. */
export interface AcceptSpeedPart {
  end: number;
  speed: string;
}

export interface ExportBundleOptions {
  /** Папка пакета: пустая, вне репозитория или внутри plan/batches. */
  target: string;
  /** Скопировать медиа в media/ пакета, иначе пути относительны проекту. */
  copy: boolean;
}

export interface BundleInfo {
  dir: string;
  createdAt: string | null;
  shots: number;
  videos: number;
  copied: boolean;
}

/** План в собранном аниматике: глава плеера и вид входа (клип, карточка, карточка опор). */
export interface AnimaticShot {
  id: string;
  title: string;
  original: string;
  sequence: string;
  sequenceTitle: string;
  start: number;
  end: number;
  frames: number;
  action: string;
  camera: string;
  lipsync: boolean;
  media: 'video' | 'card' | 'keyframes';
  /** Абсолютный путь карточки для планов без клипа. */
  cardPath: string | null;
  lastCardPath: string | null;
}

/** Один фрагмент связан с заданием, выбранным диапазоном и отдельным путём результата. */
export interface AnimaticFragment {
  job: JobInfo;
  /** Путь MP4 от корня проекта; другой запуск не заменяет этот файл. */
  video: string;
  from: string;
  to: string;
}

export interface AnimaticView {
  built: {
    videoPath: string | null;
    manifestPath: string;
    videoSha256: string | null;
    duration: number;
    totalFrames: number;
    builtAt: string;
    /** Проба собрана по текущему сценарию и материалам; это диагностика самой сборки. */
    fresh: boolean;
    counts: { video: number; cards: number; keyframes: number };
  } | null;
  shots: AnimaticShot[];
  /** Карточки plan/animatic/cards нарисованы по текущему реестру. */
  cardsFresh: boolean;
  problems: string[];
}

/** Дашборд сцен: всё известное о плане в одной карточке; только чтение. */
export interface DashboardShot {
  /** Источник материала по актуальному сценарию; история принятого комплекта не меняет выбор. */
  derivedFrom: string | null;
  id: string;
  title: string;
  sequenceTitle: string;
  original: string;
  start: number;
  end: number;
  frames: number;
  camera: string;
  action: string;
  continuity: string;
  notes: string;
  lipsync: boolean;
  references: { id: string; name: string; imagePath: string | null }[];
  state: ShotProductionState;
  stageLabel: string;
  /** Комплект в assets/shots: оригинал против принятого монтажа, рецепт, промпт, входы. */
  asset: {
    dir: string;
    video: string | null;
    original: string | null;
    originalMedia: string | null;
    edit: AssetEdit;
    prompt: string | null;
    request: { provider: string; model: string; parameters: Record<string, unknown> } | null;
    inputs: { path: string; role: string }[];
    lipsync: boolean;
    audio: string | null;
  } | null;
  /** Последний пакет плана, если комплекта ещё нет. */
  package: {
    dir: string;
    stageLabel: string;
    prompt: string | null;
    request: { model: string; parameters: Record<string, unknown>; downloads: string[] } | null;
    preview: string[];
  } | null;
  packagesCount: number;
  /** Картинка карточки: опора или кадр видео принятого комплекта, без комплекта — опора попытки или карточка аниматика. */
  thumbnail: string | null;
  /** Метка версии картинки комплекта для адреса; null у опоры попытки и карточки аниматика. */
  thumbnailVersion?: string | null;
  /** Опоры: входы принятого запроса или кандидаты и принятые опоры последнего пакета. */
  keyframes: { imagePath: string; label: string; approved: boolean }[];
  cardPath: string | null;
  animaticMedia: 'video' | 'card' | 'keyframes' | null;
  /** Состояние и его строки с подписями из словаря свойств (как во врезке непрерывности). */
  before: { state: EntityState; lines: string[]; checklist: string[] } | null;
  after: { state: EntityState; lines: string[]; checklist: string[] } | null;
}

export interface DashboardView {
  shots: DashboardShot[];
  summary: { total: number; completed: number; stale: number; progress: number; planned: number; duration: number; completedSeconds: number };
  problems: string[];
}

/** Числовой параметр эффекта или сборки: подпись, диапазон, значение по умолчанию и шаг (1 — целое). */
export interface EffectParamSpec {
  name: string;
  title: string;
  min: number;
  max: number;
  default: number;
  step: number;
  /** Подсказка простыми словами: что меняет параметр и какие значения к чему ведут. */
  hint: string;
}

/** Опора-состояние сборки из опор: время из описания, кадр смены и растворение по рецепту, файл опоры. */
export interface StaticShotState {
  frame: string;
  timeSeconds: number;
  fromFrame: number;
  /** Растворение всего кадра в кадрах: 0 — меняется только отличие от базовой опоры. */
  dissolveFrames: number;
  path: string;
  approved: boolean;
}

/** Шаг «Сборка» попытки плана из опор: состояния, параметры, причина недоступности и последний предпросмотр. */
export interface StaticShotView {
  shot: string;
  fps: number;
  frames: number;
  states: StaticShotState[];
  params: Record<string, number>;
  specs: EffectParamSpec[];
  /** Почему собрать нельзя; пусто — можно. */
  problem: string;
  /** fresh — собран из текущих опор и параметров: только такой предпросмотр принимается. */
  preview: { path: string; fresh: boolean; version: string } | null;
  /** Рецепт сохранён пользователем; иначе моменты смены по времени опор и параметры по умолчанию. */
  saved: boolean;
  /** Идущее задание сборки или приёмки этой попытки: открытая заново панель продолжает следить за ним; пусто — задания нет. */
  jobId: string;
}

/** Рецепт сборки из опор: кадр смены каждой опоры по порядку и параметры. */
export interface StaticShotRecipe {
  schema_version: number;
  /** dissolve_frames — растворение всего кадра в кадрах; без поля — смена только отличий. */
  states: { frame: string; from_frame: number; dissolve_frames?: number }[];
  params: Record<string, number>;
}
