/**
 * Локальная модель покупок для курса в долларах: хранит список в замыкании одной истории и ведёт себя как
 * сохранение Go: ID назначается новым, список сортируется по месяцу, неверное значение отклоняется русской ошибкой.
 */
import type { SpendPurchase } from '@shared/types';
import type { ApiOverrides } from './storybook';

export interface PurchasesStoryModel {
  purchases?: SpendPurchase[];
  /** Чтение покупок завершается ошибкой с этим текстом. */
  loadError?: string;
  /** Сохранение отклоняется ошибкой с этим текстом. */
  saveError?: string;
}

export interface PurchasesStorySession {
  api: ApiOverrides;
  /** Сохранённый сейчас список. */
  list: () => SpendPurchase[];
  /** Сколько раз вызвано сохранение. */
  saves: () => number;
}

export const STORY_PURCHASE_ERROR = 'Покупка не сохранена в модели истории.';

/** Покупки-образцы: обмен рублей, пакет кредитов и годовая подписка. */
export const STORY_PURCHASES: SpendPurchase[] = [
  { id: 'p-1', date: '2026-09-12', kind: 'once', provider: '', unit: 'RUB', usd: 50, units: 4500 },
  { id: 'p-2', date: '2026-10-03', kind: 'once', provider: 'test', unit: 'credits', usd: 20, units: 400 },
  { id: 'p-3', date: '2026-11-16', kind: 'yearly', provider: 'test', unit: 'credits', usd: 120, units: 3600 }
];

export function purchasesStoryApi(initial: PurchasesStoryModel = {}): PurchasesStorySession {
  let stored = (initial.purchases ?? []).map((item) => ({ ...item }));
  let saves = 0;
  let nextId = 100;
  return {
    list: () => stored.map((item) => ({ ...item })),
    saves: () => saves,
    api: {
      spend: {
        purchases: async () => {
          if (initial.loadError) throw new Error(initial.loadError);
          return stored.map((item) => ({ ...item }));
        },
        savePurchases: async (list) => {
          saves++;
          if (initial.saveError) throw new Error(initial.saveError);
          for (const item of list) {
            if (!(item.usd > 0) || !(item.units > 0)) throw new Error('Сумма и число единиц должны быть больше нуля.');
          }
          stored = list.map((item) => ({ ...item, id: item.id || `p-${nextId++}` })).sort((a, b) => a.date.localeCompare(b.date));
          return stored.map((item) => ({ ...item }));
        }
      }
    }
  };
}
