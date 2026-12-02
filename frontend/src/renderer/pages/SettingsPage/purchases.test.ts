import { describe, expect, it } from 'vitest';
import type { SpendPurchase } from '@shared/types';
import { dateLabel, draftErrors, draftFromPurchase, draftToPurchase, newDraft, parseAmount, purchaseKind } from './purchases';

const credits: SpendPurchase = { id: 'p1', date: '2026-03-16', kind: 'yearly', provider: 'test', unit: 'credits', usd: 20.5, units: 400 };

describe('покупки для расчёта в долларах', () => {
  it('разбирает число с запятой и отклоняет пустое', () => {
    expect(parseAmount('12,5')).toBe(12.5);
    expect(parseAmount('1 000')).toBe(1000);
    expect(parseAmount('')).toBeNaN();
    expect(parseAmount('abc')).toBeNaN();
  });

  it('собирает покупку из черновика и обратно', () => {
    const draft = draftFromPurchase(credits);
    expect(draft).toMatchObject({ date: '2026-03-16', kind: 'yearly', usd: '20,5', units: '400' });
    expect(draftToPurchase(draft)).toEqual(credits);
  });

  it('рубли сохраняются без сервиса и разовой покупкой', () => {
    const draft = { ...draftFromPurchase(credits), unit: 'RUB' as const };
    expect(draftToPurchase(draft)).toMatchObject({ provider: '', kind: 'once' });
  });

  it('проверяет поля черновика', () => {
    expect(draftErrors(newDraft(new Date(2026, 10, 5)))).toMatchObject({ usd: expect.any(String), units: expect.any(String) });
    expect(draftErrors(draftFromPurchase(credits))).toEqual({});
    expect(draftErrors({ ...draftFromPurchase(credits), date: '' }).date).toBeDefined();
  });

  it('подписывает дату и вид покупки', () => {
    expect(dateLabel('2026-11-16')).toBe('16.11.2026');
    expect(dateLabel('плохо')).toBe('плохо');
    expect(purchaseKind(credits)).toBe('Годовая подписка');
    expect(purchaseKind({ ...credits, unit: 'RUB', kind: 'once' })).toBe('Обмен');
  });
});

describe('тексты покупок', () => {
  it('форматирует сумму и курс покупки', async () => {
    const { purchasesTexts } = await import('@shared/texts/purchases');
    expect(purchasesTexts.amount({ usd: 20, units: 400, unit: 'credits' })).toBe('$ 20 за 400 кредитов');
    expect(purchasesTexts.amount({ usd: 10, units: 1, unit: 'credits' })).toBe('$ 10 за 1 кредит');
    expect(purchasesTexts.amount({ usd: 10.5, units: 900, unit: 'RUB' })).toBe('$ 10,5 за 900 ₽');
    expect(purchasesTexts.rate({ usd: 20, units: 400, unit: 'credits' })).toBe('0,05 $ за кредит');
    expect(purchasesTexts.rate({ usd: 10, units: 900, unit: 'RUB' })).toBe('0,0111 $ за ₽');
  });
});
