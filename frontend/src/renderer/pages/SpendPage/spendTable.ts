/**
 * Чистая логика страницы «Расход»: фильтры записей, суммы по единицам и в долларах, строки таблицы
 * по планам и их сортировка. Единицы не складываются: кредиты разных сервисов, рубли и доллары
 * считаются каждая отдельно; общий итог в $ — только по записям, у которых он известен (usd).
 * Неизвестная сумма (amount null) в итоги не входит и не равна нулю: её число показывается отдельно.
 * Своя опора без цены неизвестным расходом не считается: цена необязательна, и тревоги нет.
 */
import type { SpendRow, SpendRowStatus } from '@shared/types';

export type KindFilter = SpendRow['kind'] | 'all';
export type SourceFilter = SpendRow['source'] | 'all';
export type StatusFilter = SpendRowStatus | 'all';

/** Выбранные фильтры; from и to — день ГГГГ-ММ-ДД включительно, пусто — граница не задана. */
export interface SpendFilter {
  from: string;
  to: string;
  /** ID части сценария или all. */
  part: string;
  kind: KindFilter;
  source: SourceFilter;
  status: StatusFilter;
}

export const EMPTY_FILTER: SpendFilter = { from: '', to: '', part: 'all', kind: 'all', source: 'all', status: 'all' };

/** Фильтр по дате включён: записи без даты тогда не показываются. */
export function hasDateFilter(filter: SpendFilter): boolean {
  return filter.from !== '' || filter.to !== '';
}

/** Фильтры отличаются от исходных. */
export function isFiltered(filter: SpendFilter): boolean {
  return hasDateFilter(filter) || filter.part !== 'all' || filter.kind !== 'all' || filter.source !== 'all' || filter.status !== 'all';
}

/** День записи ГГГГ-ММ-ДД: как он записан в журнале (первые десять знаков RFC 3339); пусто — даты нет. */
export function dayOf(at: string): string {
  return at.length >= 10 ? at.slice(0, 10) : '';
}

/** Месяц записи ГГГГ-ММ; пусто — даты нет. */
export function monthOf(at: string): string {
  return dayOf(at).slice(0, 7);
}

/** Первый и последний день месяца ГГГГ-ММ. */
export function monthBounds(month: string): { from: string; to: string } {
  const [year, number] = month.split('-').map(Number);
  const last = new Date(Date.UTC(year, number, 0)).getUTCDate();
  return { from: `${month}-01`, to: `${month}-${String(last).padStart(2, '0')}` };
}

/** Записи, подходящие под все фильтры; порядок исходный. */
export function filterRows(rows: readonly SpendRow[], filter: SpendFilter): SpendRow[] {
  const dated = hasDateFilter(filter);
  return rows.filter((row) => {
    if (dated) {
      const day = dayOf(row.at);
      if (!day || (filter.from && day < filter.from) || (filter.to && day > filter.to)) return false;
    }
    return (
      (filter.part === 'all' || row.part === filter.part) &&
      (filter.kind === 'all' || row.kind === filter.kind) &&
      (filter.source === 'all' || row.source === filter.source) &&
      (filter.status === 'all' || row.status === filter.status)
    );
  });
}

/** Сумма в одной единице; для кредитов единица — ещё и сервис. */
export interface UnitSum {
  key: string;
  provider: string | null;
  unit: string | null;
  amount: number;
}

/** Суммы набора записей: по единицам, в долларах и число записей без суммы и без $. */
export interface Bucket {
  sums: UnitSum[];
  /** Сумма $ по записям, у которых она известна. */
  usd: number;
  /** Есть ли хоть одна запись с известной суммой в $. */
  hasUsd: boolean;
  /** Записи с неизвестной суммой; своя опора без цены сюда не входит. */
  unknown: number;
  /** Свои опоры без цены: не расход и не неизвестный расход, в $ тоже не ожидаются. */
  unpriced: number;
  /** Записи без суммы в $: нет даты, суммы или курса. */
  noUsd: number;
  /** Записи, чья сумма в $ оценена: трата сверх купленного по текущей средней цене. */
  usdEstimated: number;
  count: number;
}

/** Ключ единицы: кредиты разных сервисов раздельно, рубли и доллары — по единице. */
export function unitKey(row: Pick<SpendRow, 'provider' | 'unit'>): string {
  return row.unit === 'credits' ? `credits|${row.provider ?? ''}` : (row.unit ?? '');
}

/** Порядок единиц в ячейке: кредиты сервисов (по ключу), рубли, доллары, прочее. */
function unitRank(sum: UnitSum): number {
  if (sum.unit === 'credits') return 0;
  if (sum.unit === 'RUB') return 1;
  if (sum.unit === 'USD') return 2;
  return 3;
}

export function emptyBucket(): Bucket {
  return { sums: [], usd: 0, hasUsd: false, unknown: 0, unpriced: 0, noUsd: 0, usdEstimated: 0, count: 0 };
}

/** Своя опора, у которой цена не указана: это не неизвестный расход. */
export function isUnpricedOwn(row: Pick<SpendRow, 'own' | 'amount'>): boolean {
  return row.own && row.amount === null;
}

/** Добавляет запись в набор. */
export function addRow(bucket: Bucket, row: SpendRow): void {
  bucket.count++;
  if (isUnpricedOwn(row)) {
    bucket.unpriced++;
    return;
  }
  if (row.usd === null) bucket.noUsd++;
  else {
    bucket.usd += row.usd;
    bucket.hasUsd = true;
    if (row.usdEstimated) bucket.usdEstimated++;
  }
  if (row.amount === null) {
    bucket.unknown++;
    return;
  }
  const key = unitKey(row);
  const found = bucket.sums.find((sum) => sum.key === key);
  if (found) found.amount += row.amount;
  else bucket.sums.push({ key, provider: row.unit === 'credits' ? row.provider : null, unit: row.unit, amount: row.amount });
  bucket.sums.sort((a, b) => unitRank(a) - unitRank(b) || a.key.localeCompare(b.key));
}

export function bucketOf(rows: readonly SpendRow[]): Bucket {
  const bucket = emptyBucket();
  for (const row of rows) addRow(bucket, row);
  return bucket;
}

/** Итог показанных записей: принятое, потерянное и остальное (в работе, кастинг, вне приложения) отдельно. */
export interface SpendSummary {
  accepted: Bucket;
  lost: Bucket;
  other: Bucket;
  total: Bucket;
  /** Единицы всех записей в порядке показа. */
  units: UnitSum[];
}

export function summarize(rows: readonly SpendRow[]): SpendSummary {
  const total = bucketOf(rows);
  return {
    accepted: bucketOf(rows.filter((row) => row.status === 'accepted')),
    lost: bucketOf(rows.filter((row) => row.status === 'lost')),
    other: bucketOf(rows.filter((row) => row.status !== 'accepted' && row.status !== 'lost')),
    total,
    units: total.sums
  };
}

/** Строка таблицы: план, «Кастинг» или «Вне приложения». */
export interface SpendGroup {
  id: string;
  kind: 'plan' | 'casting' | 'outside';
  shot: string;
  part: string;
  rows: SpendRow[];
  accepted: Bucket;
  lost: Bucket;
  working: Bucket;
  total: Bucket;
}

/** Записи по планам; кастинг и расход вне приложения — отдельными строками в конце, если они есть. */
export function groupRows(rows: readonly SpendRow[]): SpendGroup[] {
  const plans = new Map<string, SpendRow[]>();
  const casting: SpendRow[] = [];
  const outside: SpendRow[] = [];
  for (const row of rows) {
    if (row.source === 'casting') casting.push(row);
    else if (row.source === 'outside') outside.push(row);
    else plans.set(row.shot, [...(plans.get(row.shot) ?? []), row]);
  }
  const make = (id: string, kind: SpendGroup['kind'], shot: string, items: SpendRow[]): SpendGroup => ({
    id,
    kind,
    shot,
    part: items.find((row) => row.part)?.part ?? '',
    rows: items,
    accepted: bucketOf(items.filter((row) => row.status === 'accepted')),
    lost: bucketOf(items.filter((row) => row.status === 'lost')),
    working: bucketOf(items.filter((row) => row.status === 'working')),
    total: bucketOf(items)
  });
  const groups = [...plans].map(([shot, items]) => make(`plan:${shot}`, 'plan', shot, items));
  if (casting.length) groups.push(make('casting', 'casting', '', casting));
  if (outside.length) groups.push(make('outside', 'outside', '', outside));
  return groups;
}

export type SortColumn = 'shot' | 'part' | 'accepted' | 'lost' | 'working' | 'total' | 'usd';
export interface SortState {
  column: SortColumn;
  direction: 'asc' | 'desc';
}

/** Сортировка по умолчанию: планы по коду, как в списке планов. */
export const DEFAULT_SORT: SortState = { column: 'shot', direction: 'asc' };

/** Коды планов сравниваются по числам внутри: M2 раньше M10. */
function compareText(a: string, b: string): number {
  return a.localeCompare(b, 'ru', { numeric: true });
}

/**
 * Строки планов в порядке сортировки; «Кастинг» и «Вне приложения» всегда остаются в конце.
 * Колонки сумм сравниваются по сумме в $: в разных единицах сумму честно сравнить нельзя, а записи
 * без $ идут как нулевые; при равенстве порядок — по коду плана.
 */
export function sortGroups(groups: readonly SpendGroup[], sort: SortState, partTitle: (id: string) => string): SpendGroup[] {
  const plans = groups.filter((group) => group.kind === 'plan');
  const tail = groups.filter((group) => group.kind !== 'plan');
  const sign = sort.direction === 'asc' ? 1 : -1;
  const value = (group: SpendGroup): number => {
    const bucket = sort.column === 'accepted' ? group.accepted : sort.column === 'lost' ? group.lost : sort.column === 'working' ? group.working : group.total;
    return bucket.usd;
  };
  plans.sort((a, b) => {
    const result =
      sort.column === 'shot' ? compareText(a.shot, b.shot) : sort.column === 'part' ? compareText(partTitle(a.part), partTitle(b.part)) : value(a) - value(b);
    return result * sign || compareText(a.shot, b.shot);
  });
  return [...plans, ...tail];
}

/** Записи в порядке показа таблицы: по строкам, внутри строки — исходный порядок. */
export function shownRows(groups: readonly SpendGroup[]): SpendRow[] {
  return groups.flatMap((group) => group.rows);
}

/** Месяцы записей по убыванию: для выбора месяца. */
export function monthsOf(rows: readonly SpendRow[]): string[] {
  return [...new Set(rows.map((row) => monthOf(row.at)).filter(Boolean))].sort().reverse();
}

/** Название месяца ГГГГ-ММ по-русски: «ноябрь 2026». */
export function monthLabel(month: string): string {
  const [year, number] = month.split('-').map(Number);
  const name = new Intl.DateTimeFormat('ru', { month: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(year, number - 1, 1)));
  return `${name} ${year}`;
}

/** День ГГГГ-ММ-ДД как ДД.ММ.ГГГГ. */
export function dayLabel(day: string): string {
  const [year, month, date] = day.split('-');
  return `${date}.${month}.${year}`;
}
