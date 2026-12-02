/**
 * Локальная модель страницы «Расход» для историй: записи журнала, части сценария, правка даты записи,
 * добавление, правка и удаление расхода вне приложения и экспорт CSV без настоящего журнала Go.
 * Правила повторяют Go: сумма вне приложения — целое больше нуля, для кредитов нужен сервис, примечание обязательно.
 * Курс в $ — фиксированный, как будто покупки есть (hasPurchases); без них у записей usd null.
 */
import type { ShotSpend, SpendOutside, SpendPage, SpendRef, SpendRow } from '@shared/types';
import { TEST_PROVIDER } from '@shared/testing/media-provider';
import type { ApiOverrides } from './storybook';
import { createSpendModel } from './spendStories';

/** Части сценария демонстрационного клипа. */
export const SPEND_PARTS = [
  { id: 'p1', title: 'Вступление' },
  { id: 'p2', title: 'Куплет' },
  { id: 'p3', title: 'Припев' }
];

/** Курс в $ за единицу, как у покупок в «Настройках». */
const RATES: Record<string, number> = { credits: 0.05, RUB: 0.011, USD: 1 };

/** Сумма в $ по курсу; null — покупок нет или нет суммы и даты. */
function usdOf(row: Pick<SpendRow, 'amount' | 'unit' | 'at'>, hasPurchases: boolean): number | null {
  if (!hasPurchases || row.amount === null || !row.at || !row.unit || !(row.unit in RATES)) return null;
  return Math.round(row.amount * RATES[row.unit] * 100) / 100;
}

let sequence = 0;

/** Запись журнала: по умолчанию принятое видео плана M01 с известной суммой в кредитах тестового сервиса. */
export function spendRow(overrides: Partial<SpendRow> = {}): SpendRow {
  sequence++;
  const id = overrides.id ?? `row-${sequence}`;
  const ref: SpendRef = {
    shot: overrides.shot ?? 'M01',
    attempt: `plan/batches/${overrides.shot ?? 'M01'}-attempt-01`,
    kind: overrides.kind ?? 'video',
    provider: overrides.provider ?? TEST_PROVIDER,
    requestSha256: id,
    generationId: null,
    frame: '',
    fileSha256: ''
  };
  return {
    id,
    ref,
    shot: 'M01',
    part: 'p1',
    kind: 'video',
    own: false,
    source: 'plan',
    status: 'accepted',
    provider: TEST_PROVIDER,
    amount: 100,
    unit: 'credits',
    estimated: false,
    usd: 5,
    usdEstimated: false,
    at: '2026-11-05T10:00:00Z',
    note: '',
    outsideId: '',
    outside: null,
    ...overrides
  };
}

/** Строка вне приложения по полям окна. */
export function outsideRow(id: string, value: SpendOutside, hasPurchases = true): SpendRow {
  const at = `${value.date}T00:00:00Z`;
  return spendRow({
    id: `outside:${id}`,
    shot: '',
    part: '',
    source: 'outside',
    status: 'outside',
    kind: value.kind,
    provider: value.unit === 'credits' ? value.provider : null,
    amount: value.amount,
    unit: value.unit,
    usd: usdOf({ amount: value.amount, unit: value.unit, at }, hasPurchases),
    at,
    note: value.note,
    outsideId: id,
    outside: value
  });
}

/** Обычный клип: принятое, потерянное, в работе, кастинг, расход вне приложения, неизвестная сумма и записи без даты. */
export function regularSpendRows(): SpendRow[] {
  return [
    spendRow({ id: 'a1', shot: 'M01', part: 'p1', amount: 120, usd: 6 }),
    spendRow({ id: 'a2', shot: 'M01', part: 'p1', kind: 'image', amount: 10, usd: 0.5, at: '2026-10-28T10:00:00Z' }),
    spendRow({ id: 'a3', shot: 'M01', part: 'p1', status: 'lost', amount: 60, usd: 3, at: '2026-10-29T10:00:00Z' }),
    spendRow({ id: 'a4', shot: 'M02', part: 'p2', status: 'working', amount: 80, usd: 4 }),
    spendRow({ id: 'a5', shot: 'M02', part: 'p2', status: 'lost', provider: null, unit: 'RUB', amount: 300, usd: 3.3, at: '2026-10-30T10:00:00Z' }),
    spendRow({ id: 'a6', shot: 'M02', part: 'p2', status: 'working', amount: null, usd: null }),
    spendRow({ id: 'a7', shot: 'M10', part: 'p3', provider: null, unit: 'RUB', amount: 500, usd: 5.5, at: '2026-11-12T10:00:00Z' }),
    spendRow({
      id: 'c1',
      shot: '',
      part: '',
      source: 'casting',
      status: 'casting',
      kind: 'image',
      amount: 30,
      usd: 1.5,
      at: '2026-10-12T10:00:00Z',
      note: 'Рыжий кот на крыльце'
    }),
    outsideRow('o1', { date: '2026-11-03', kind: 'video', amount: 100, unit: 'credits', provider: TEST_PROVIDER, note: 'Видео из кабинета сервиса' }),
    outsideRow('o2', { date: '2026-10-20', kind: 'image', amount: 12, unit: 'USD', provider: '', note: 'Лицензия на футаж' }),
    spendRow({ id: 'u1', shot: 'M03', part: 'p1', status: 'lost', amount: 50, usd: null, at: '' }),
    spendRow({ id: 'u2', shot: '', part: '', source: 'casting', status: 'casting', kind: 'image', amount: 20, usd: null, at: '', note: 'Старая лестница' })
  ];
}

export interface SpendPageStoryModel {
  rows: SpendRow[];
  parts?: SpendPage['parts'];
  /** В «Настройках» есть покупки; без них usd у записей null. */
  hasPurchases?: boolean;
  /** Путь файла, который «выбрал» пользователь при экспорте; null — отмена выбора. */
  exportPath?: string | null;
  /** Сводки планов для окна «Расход Mxx». */
  shots?: Record<string, ShotSpend>;
}

/** Что страница передала модели: для проверок в play. */
export interface SpendPageCalls {
  dates: { shot: string; date: string }[];
  exports: string[][];
  deleted: string[];
}

export function createSpendPageApi(model: SpendPageStoryModel): { overrides: ApiOverrides; calls: SpendPageCalls; rows(): SpendRow[] } {
  const hasPurchases = model.hasPurchases ?? true;
  let rows = structuredClone(model.rows);
  let outsideSequence = 100;
  const shots = createSpendModel(model.shots ?? {});
  const calls: SpendPageCalls = { dates: [], exports: [], deleted: [] };

  /** Правила Go для строки вне приложения. */
  const validate = (value: SpendOutside): void => {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(value.date)) throw new Error('Укажите дату расхода.');
    if (!Number.isInteger(value.amount) || value.amount <= 0) throw new Error('Сумма должна быть целым числом больше нуля.');
    if (value.unit === 'credits' && !value.provider) throw new Error('Для кредитов укажите сервис.');
    if (!value.note.trim()) throw new Error('Примечание обязательно.');
  };

  const overrides: ApiOverrides = {
    spend: {
      page: async () => structuredClone({ rows, parts: model.parts ?? SPEND_PARTS, hasPurchases }),
      setDate: async (_project, ref, date) => {
        const row = rows.find((item) => item.ref.requestSha256 === ref.requestSha256 && item.ref.shot === ref.shot);
        if (!row) throw new Error('Запись расхода не найдена: обновите страницу.');
        if (row.at) throw new Error('У записи уже есть дата.');
        row.at = `${date}T00:00:00Z`;
        row.usd = usdOf(row, hasPurchases);
        calls.dates.push({ shot: ref.shot, date });
      },
      addOutside: async (_project, value) => {
        validate(value);
        const id = `o${++outsideSequence}`;
        rows.push(outsideRow(id, structuredClone(value), hasPurchases));
        return id;
      },
      updateOutside: async (_project, id, value) => {
        validate(value);
        const index = rows.findIndex((row) => row.outsideId === id);
        if (index < 0) throw new Error('Строка расхода не найдена: обновите страницу.');
        rows[index] = outsideRow(id, structuredClone(value), hasPurchases);
      },
      deleteOutside: async (_project, id) => {
        if (!rows.some((row) => row.outsideId === id)) throw new Error('Строка расхода не найдена: обновите страницу.');
        rows = rows.filter((row) => row.outsideId !== id);
        calls.deleted.push(id);
      },
      exportCsv: async (_project, ids) => {
        calls.exports.push(ids);
        return model.exportPath === undefined ? '/mock/Загрузки/spend.csv' : model.exportPath;
      }
    },
    production: { spend: async (_project, shot) => shots.spend(shot) }
  };
  return { overrides, calls, rows: () => structuredClone(rows) };
}
