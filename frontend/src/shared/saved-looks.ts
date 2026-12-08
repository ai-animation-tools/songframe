/**
 * Сохранённые образы сущностей: облик героя, предмета или локации, который провайдер видео хранит в
 * аккаунте и держит в генерации и там, где опора его не показывает. Владелец образа — референс на
 * «Исходниках»; привязки и статусы ведёт Go (window.api.savedLooks) в каталоге состояния, проект не
 * меняется. Здесь — типы контракта и чистые правила окна образа.
 */

/** Ограничения образа у провайдера видео проекта. */
export interface SavedLookRules {
  /** Предел длины имени в символах; имя уникально в аккаунте. */
  nameMaxChars: number;
  /** Сколько дополнительных снимков нужно образу. */
  extraMin: number;
  extraMax: number;
  /** Общие виды образов, которые провайдер хранит. */
  kinds: string[];
  /** Главный снимок нельзя сменить без удаления и создания образа заново. */
  coverFixed: boolean;
  /** Провайдер не создаёт образ без описания облика. */
  descriptionRequired: boolean;
}

/** none — образа нет, ready — создан, stale — после создания у референса добавлен снимок или удалён снимок образа, missing — образа нет в аккаунте. */
export type SavedLookStatus = 'none' | 'ready' | 'stale' | 'missing';

export interface SavedLookState {
  reference: string;
  status: SavedLookStatus;
  look?: string;
  name?: string;
  /** ID образов аккаунта, которые подходят референсу: известны по нему самому или по референсу с общим снимком. */
  matches: string[];
}

export interface SavedLook {
  id: string;
  name: string;
}

/** Референс, по которому образ известен приложению: clip — имя папки проекта ('' у текущего), hero — имя референса. */
export interface SavedLookOwner {
  clip: string;
  hero: string;
  current: boolean;
}

/** Образ библиотеки аккаунта; owners пуст — образ сделан вне приложения или в другой установке. */
export interface AccountLook extends SavedLook {
  owners: SavedLookOwner[];
}

export interface SavedLooksReport {
  account: string;
  /** Образов в аккаунте: место в пределе библиотеки провайдера. */
  count: number;
  states: SavedLookState[];
  looks: AccountLook[];
}

export interface SavedLooksView {
  /** Провайдер видео проекта хранит образы; false — блока образов нет. */
  supported: boolean;
  provider: string;
  rules: SavedLookRules | null;
  /** null — статусы неизвестны, причина в error. */
  report: SavedLooksReport | null;
  /** Почему статусы неизвестны или не обновлены; при previous — причина, по которой список образов не обновился. */
  error: string;
  /** Когда библиотека образов получена у провайдера (ISO 8601, UTC); '' — не получена. */
  checkedAt: string;
  /** Report построен по прежней библиотеке (checkedAt): обновить её не удалось, причина в error. */
  previous: boolean;
}

/** Новый образ из сохранённых снимков референса: пути — как в описи (внутри source). */
export interface SavedLookInput {
  name: string;
  description: string;
  kind: string;
  cover: string;
  extra: string[];
}

/** Герой «В кадре» плана и его образ: по ним окно своего видеопромпта предлагает метки героев. */
export interface ShotLook {
  code: string;
  name: string;
  /** Вид сущности кастинга (character, prop, …). */
  kind: string;
  status: SavedLookStatus;
  look?: string;
  lookName?: string;
}

export interface ShotLooksView {
  /** Провайдер видео проекта хранит образы; false — меток героев не предлагается. */
  supported: boolean;
  /** Модель и предел посчитаны для попытки «По референсам»: облик героев без образа держат картинки, а не опоры. */
  references: boolean;
  /** Модель, которую сборка запроса плана пробует первой, и сколько образов она примет (0 — не принимает). */
  model: string;
  limit: number;
  /** Виды сущностей, чей образ принимает модель. */
  kinds: string[];
  heroes: ShotLook[];
  /** Почему статусы неизвестны; статусы героев тогда none. */
  error: string;
}

/**
 * Образ замороженного запроса, требующий внимания перед отправкой: missing — образа нет в аккаунте (отправка
 * невозможна), changed — у референса теперь другой образ или привязки нет, stale — снимки референса изменились.
 */
export interface SavedLookCheck {
  code: string;
  entity: string;
  name: string;
  status: 'missing' | 'changed' | 'stale';
}

/** Образ сущности в замороженном запросе видео: код сущности кастинга, её имя, ID и имя образа аккаунта. */
export interface SavedLookUse {
  code: string;
  entity: string;
  look: string;
  name: string;
}

/** Метка сущности в видеопромпте: до заморозки запроса приложение заменяет её разметкой провайдера или убирает. */
export function savedLookMark(code: string): string {
  return `[@${code}]`;
}

/**
 * Вставляет метку героя за курсором или за выделением (выделенное упоминание остаётся: метка ставится после него).
 * Слева от метки — пробел, если там не пробел и не начало текста; справа — пробел, если дальше буква или цифра.
 * Возвращает новый текст и позицию курсора сразу после метки.
 */
export function insertSavedLookMark(text: string, start: number, end: number, code: string): { text: string; caret: number } {
  return insertPromptMark(text, start, end, savedLookMark(code));
}

/** Вставка готовой метки видеопромпта ([@код], [#R01], [#V01]) по тем же правилам пробелов, что у метки героя. */
export function insertPromptMark(text: string, start: number, end: number, mark: string): { text: string; caret: number } {
  const position = Math.max(start, end);
  const before = text.slice(0, position);
  const after = text.slice(position);
  const prefixed = (before === '' || /\s$/.test(before) ? '' : ' ') + mark;
  const gap = /^[\p{L}\p{N}]/u.test(after) ? ' ' : '';
  return { text: before + prefixed + gap + after, caret: before.length + prefixed.length };
}

/** Виды образа, которые общий код знает; костюм — отдельный образ одежды для переодевания героя. */
export const SAVED_LOOK_KINDS = ['character', 'vehicle', 'location', 'prop', 'costume'] as const;

/** Статус образа референса; провайдер без образов или неизвестные статусы — null. */
export function savedLookState(view: SavedLooksView | null, reference: string): SavedLookState | null {
  if (!view?.supported || !view.report) return null;
  return view.report.states.find((state) => state.reference === reference) ?? { reference, status: 'none', matches: [] };
}

/** Вид нового образа по виду референса: свой вид референса, если провайдер его хранит, иначе первый доступный. */
export function defaultSavedLookKind(referenceKind: string, rules: SavedLookRules): string {
  return rules.kinds.includes(referenceKind) ? referenceKind : (rules.kinds[0] ?? '');
}

/** Имя нового образа по имени референса в пределах длины провайдера (по символам, не по UTF-16). */
export function defaultSavedLookName(referenceName: string, rules: SavedLookRules): string {
  const name = referenceName.trim();
  return rules.nameMaxChars > 0 ? Array.from(name).slice(0, rules.nameMaxChars).join('').trim() : name;
}

/** Длина имени в символах, как её считает провайдер. */
export function savedLookNameLength(name: string): number {
  return Array.from(name.trim()).length;
}

/** Вопрос перед описанием плана: сущности «В кадре» без действующего образа и выбор героев сверх предела модели. */
export interface DescriptionLooksQuestion {
  model: string;
  /** Попытка «По референсам»: облик героев без образа держат картинки шага «Референсы». */
  references: boolean;
  limit: number;
  /**
   * Сущности видов, которые принимает модель, без образа или с образом, которого нет в аккаунте. У попытки «По опорам» —
   * только движущиеся виды (MOVING_LOOK_KINDS): остальное держат опоры.
   */
  without: ShotLook[];
  /**
   * Сущности принимаемых видов с образом, если их больше предела модели: из них пользователь выбирает, чей облик держать
   * образом. Персонажи первыми, остальные в порядке кастинга (тот же порядок у Go). Пусто — выбирать не нужно.
   */
  choose: ShotLook[];
}

/**
 * Виды, о которых попытка «По опорам» спрашивает без образа: персонаж и транспорт поворачиваются и движутся между
 * опорами, и модель видео рисует их сама — облик там держит образ. Место, предметы и костюм видны на опорах, и
 * вопрос о них только останавливал бы описание.
 */
const MOVING_LOOK_KINDS = ['character', 'vehicle'];

/**
 * Нужен ли вопрос перед описанием плана: модель плана принимает сохранённые образы, а у части сущностей в кадре
 * образа нет или образов больше, чем модель примет (тогда героев выбирает пользователь, а агент описания получает только
 * выбранных). null — спрашивать не о чем: модель образы не принимает,
 * статусы неизвестны (сбой списка — сборка запроса проверит сама) или всё в порядке.
 */
export function descriptionLooksQuestion(view: ShotLooksView): DescriptionLooksQuestion | null {
  if (!view.supported || view.limit <= 0 || view.error) return null;
  const eligible = view.heroes.filter((hero) => view.kinds.includes(hero.kind));
  const asked = view.references ? eligible : eligible.filter((hero) => MOVING_LOOK_KINDS.includes(hero.kind));
  const without = asked.filter((hero) => hero.status === 'none' || hero.status === 'missing');
  const withLook = eligible.filter((hero) => hero.status === 'ready' || hero.status === 'stale');
  const ordered = [...withLook.filter((hero) => hero.kind === 'character'), ...withLook.filter((hero) => hero.kind !== 'character')];
  const choose = ordered.length > view.limit ? ordered : [];
  return without.length || choose.length ? { model: view.model, references: view.references, limit: view.limit, without, choose } : null;
}

/**
 * Образы аккаунта для выбора готового образа референса: matching — подходят ему (общий снимок, тот же герой в другом
 * клипе), free — приложению неизвестны (сделаны на сайте провайдера), other — известны только по другим героям; их
 * привязка требует подтверждения, ту же проверку повторяет Go. Порядок внутри групп — порядок библиотеки.
 */
export function groupAccountLooks(looks: AccountLook[], state: SavedLookState): { matching: AccountLook[]; free: AccountLook[]; other: AccountLook[] } {
  const matching = looks.filter((look) => state.matches.includes(look.id));
  const rest = looks.filter((look) => !state.matches.includes(look.id));
  return { matching, free: rest.filter((look) => !look.owners.length), other: rest.filter((look) => look.owners.length > 0) };
}
