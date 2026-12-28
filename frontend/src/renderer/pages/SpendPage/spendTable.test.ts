import { describe, expect, it } from 'vitest';
import type { SpendRow } from '@shared/types';
import { EMPTY_FILTER, filterRows, groupRows, monthBounds, monthsOf, shownRows, sortGroups, summarize } from './spendTable';

let counter = 0;
function row(overrides: Partial<SpendRow>): SpendRow {
  counter++;
  return {
    id: `r${counter}`,
    ref: { shot: '', attempt: '', kind: 'video', provider: '', requestSha256: '', generationId: null, frame: '', fileSha256: '' },
    shot: 'M01',
    part: 'p1',
    kind: 'video',
    own: false,
    source: 'plan',
    status: 'accepted',
    provider: 'svc',
    amount: 10,
    unit: 'credits',
    estimated: false,
    usd: 1,
    usdEstimated: false,
    at: '2026-11-05T10:00:00Z',
    note: '',
    outsideId: '',
    outside: null,
    ...overrides
  };
}

describe('filterRows', () => {
  const rows = [row({ at: '2026-10-31T23:00:00Z' }), row({ at: '2026-11-15T10:00:00Z' }), row({ at: '' }), row({ kind: 'image', status: 'lost' })];

  it('без фильтров оставляет все записи, включая без даты', () => {
    expect(filterRows(rows, EMPTY_FILTER)).toHaveLength(4);
  });

  it('фильтр по дате исключает записи без даты и берёт границы включительно', () => {
    const november = monthBounds('2026-11');
    expect(filterRows(rows, { ...EMPTY_FILTER, ...november }).map((item) => item.id)).toEqual([rows[1].id, rows[3].id]);
    expect(filterRows(rows, { ...EMPTY_FILTER, from: '2026-10-31', to: '2026-10-31' })).toHaveLength(1);
  });

  it('фильтры вида и статуса сочетаются', () => {
    expect(filterRows(rows, { ...EMPTY_FILTER, kind: 'image', status: 'lost' })).toHaveLength(1);
    expect(filterRows(rows, { ...EMPTY_FILTER, kind: 'image', status: 'accepted' })).toHaveLength(0);
  });
});

describe('monthBounds и monthsOf', () => {
  it('последний день месяца учитывает високосный год', () => {
    expect(monthBounds('2028-02')).toEqual({ from: '2028-02-01', to: '2028-02-29' });
  });

  it('месяцы идут от нового к старому без повторов', () => {
    expect(monthsOf([row({ at: '2026-09-01T00:00:00Z' }), row({ at: '2026-11-01T00:00:00Z' }), row({ at: '2026-11-20T00:00:00Z' }), row({ at: '' })])).toEqual([
      '2026-11',
      '2026-09'
    ]);
  });
});

describe('summarize', () => {
  it('учитывает только сумму записи, даже когда перед отправкой одобрена другая оценка', () => {
    const summary = summarize([
      row({ amount: 60, quotedCredits: 40 }),
      row({ amount: 48, quotedCredits: 48, estimated: true }),
      row({ amount: 50, quotedCredits: 48, userAmount: true }),
      row({ amount: null, quotedCredits: 17, usd: null })
    ]);
    expect(summary.total.sums.map((sum) => sum.amount)).toEqual([158]);
    expect(summary.total.unknown).toBe(1);
  });

  it('не складывает разные единицы и сервисы, а $ считает только по известным', () => {
    const summary = summarize([
      row({ amount: 10, usd: 0.5 }),
      row({ amount: 5, usd: null, status: 'lost' }),
      row({ amount: 7, provider: 'other', usd: 0.7 }),
      row({ amount: 100, unit: 'RUB', provider: null, usd: 1.1, status: 'working' }),
      row({ amount: null, usd: null })
    ]);
    expect(summary.total.sums.map((sum) => [sum.key, sum.amount])).toEqual([
      ['credits|other', 7],
      ['credits|svc', 15],
      ['RUB', 100]
    ]);
    expect(summary.total.usd).toBeCloseTo(2.3);
    expect(summary.total.noUsd).toBe(2);
    expect(summary.total.unknown).toBe(1);
    expect(summary.lost.sums).toEqual([{ key: 'credits|svc', provider: 'svc', unit: 'credits', amount: 5 }]);
    expect(summary.other.sums.map((sum) => sum.key)).toEqual(['RUB']);
  });

  it('своя опора без цены не неизвестный расход и не запись без $, но отмечена как без цены', () => {
    const summary = summarize([row({ amount: 10, usd: 1 }), row({ own: true, kind: 'image', amount: null, usd: null, provider: null, unit: null })]);
    expect(summary.total.unknown).toBe(0);
    expect(summary.total.unpriced).toBe(1);
    expect(summary.total.noUsd).toBe(0);
    expect(summary.total.count).toBe(2);
    expect(summary.total.sums.map((sum) => sum.key)).toEqual(['credits|svc']);
  });

  it('чужая запись без суммы остаётся неизвестной, своя опора с ценой — обычной суммой', () => {
    const summary = summarize([row({ amount: null, usd: null }), row({ own: true, amount: 4, usd: 0.2 })]);
    expect(summary.total.unknown).toBe(1);
    expect(summary.total.unpriced).toBe(0);
    expect(summary.total.sums.map((sum) => [sum.key, sum.amount])).toEqual([['credits|svc', 4]]);
  });

  it('считает записи с оценённой суммой в $, но не те, где $ нет', () => {
    const summary = summarize([row({ usd: 2, usdEstimated: true }), row({ usd: 1 }), row({ usd: null, usdEstimated: true, status: 'lost' })]);
    expect(summary.total.usdEstimated).toBe(1);
    expect(summary.accepted.usdEstimated).toBe(1);
    expect(summary.lost.usdEstimated).toBe(0);
  });
});

describe('groupRows и sortGroups', () => {
  const rows = [
    row({ shot: 'M10', usd: 5 }),
    row({ shot: 'M2', usd: 1, status: 'lost' }),
    row({ shot: 'M2', usd: 2 }),
    row({ source: 'casting', shot: '', part: '', status: 'casting' }),
    row({ source: 'outside', shot: '', part: '', status: 'outside' })
  ];

  it('собирает строку на план, затем кастинг и вне приложения', () => {
    const groups = groupRows(rows);
    expect(groups.map((group) => group.id)).toEqual(['plan:M10', 'plan:M2', 'casting', 'outside']);
    expect(groups[1].lost.usd).toBe(1);
    expect(groups[1].total.usd).toBe(3);
  });

  it('сортирует планы по числам в коде, а кастинг и вне приложения оставляет в конце', () => {
    const groups = groupRows(rows);
    expect(sortGroups(groups, { column: 'shot', direction: 'asc' }, (id) => id).map((group) => group.id)).toEqual([
      'plan:M2',
      'plan:M10',
      'casting',
      'outside'
    ]);
    expect(sortGroups(groups, { column: 'shot', direction: 'desc' }, (id) => id).map((group) => group.id)).toEqual([
      'plan:M10',
      'plan:M2',
      'casting',
      'outside'
    ]);
    expect(sortGroups(groups, { column: 'total', direction: 'desc' }, (id) => id)[0].id).toBe('plan:M10');
  });

  it('порядок экспорта совпадает с порядком показа строк', () => {
    const sorted = sortGroups(groupRows(rows), { column: 'shot', direction: 'asc' }, (id) => id);
    expect(shownRows(sorted).map((item) => item.shot)).toEqual(['M2', 'M2', 'M10', '', '']);
  });
});
