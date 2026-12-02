/** Чистая логика раздела покупок: черновик окна, проверка полей, подпись даты и вида покупки. */
import { isPaidMediaProvider, MEDIA_PROVIDER_IDS, mediaProviderTitle } from '@shared/media-providers';
import { purchasesTexts } from '@shared/texts/purchases';
import type { SpendPurchase } from '@shared/types';

export interface PurchaseDraft {
  id: string;
  /** День покупки ГГГГ-ММ-ДД, как значение поля даты. */
  date: string;
  /** Что куплено: кредиты сервиса или рубли за доллары. */
  unit: SpendPurchase['unit'];
  /** Вид покупки кредитов; у рублей не показывается и сохраняется как once. */
  kind: SpendPurchase['kind'];
  provider: string;
  usd: string;
  units: string;
}

/** Платные сервисы реестра, чьи покупки измеряются кредитами; рубли — отдельный вид покупки. */
export function purchaseProviders(extra: string[] = []): string[] {
  return MEDIA_PROVIDER_IDS.filter((id) => isPaidMediaProvider(id) || extra.includes(id));
}

/** Сегодняшний день ГГГГ-ММ-ДД по местному времени. */
function today(now: Date): string {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

export function newDraft(now: Date = new Date()): PurchaseDraft {
  return { id: '', date: today(now), unit: 'credits', kind: 'once', provider: purchaseProviders()[0] ?? '', usd: '', units: '' };
}

export function draftFromPurchase(purchase: SpendPurchase): PurchaseDraft {
  return {
    id: purchase.id,
    date: purchase.date,
    unit: purchase.unit,
    kind: purchase.kind,
    provider: purchase.provider,
    usd: String(purchase.usd).replace('.', ','),
    units: String(purchase.units).replace('.', ',')
  };
}

/** Число из поля ввода: запятая или точка, пробелы игнорируются; неразборчивое значение — NaN. */
export function parseAmount(value: string): number {
  const text = value.replace(/\s/g, '').replace(',', '.');
  return text === '' ? NaN : Number(text);
}

export interface DraftErrors {
  date?: string;
  usd?: string;
  units?: string;
  provider?: string;
}

export function draftErrors(draft: PurchaseDraft): DraftErrors {
  const errors: DraftErrors = {};
  if (!/^\d{4}-\d{2}-\d{2}$/.test(draft.date.trim())) errors.date = purchasesTexts.dialog.invalidDate;
  if (!(parseAmount(draft.usd) > 0)) errors.usd = purchasesTexts.dialog.invalidUsd;
  if (!(parseAmount(draft.units) > 0)) errors.units = purchasesTexts.dialog.invalidUnits;
  if (draft.unit === 'credits' && !draft.provider) errors.provider = purchasesTexts.dialog.needService;
  return errors;
}

export function draftToPurchase(draft: PurchaseDraft): SpendPurchase {
  const credits = draft.unit === 'credits';
  return {
    id: draft.id,
    date: draft.date.trim(),
    kind: credits ? draft.kind : 'once',
    provider: credits ? draft.provider : '',
    unit: draft.unit,
    usd: parseAmount(draft.usd),
    units: parseAmount(draft.units)
  };
}

/** «16.11.2026» из «2026-11-16»; неразборчивое значение возвращается как есть. */
export function dateLabel(date: string): string {
  const [year, month, day] = date.split('-');
  return year && month && day ? `${day}.${month}.${year}` : date;
}

/** Что куплено: название сервиса из реестра или «Рубли». */
export function purchaseTitle(purchase: SpendPurchase): string {
  return purchase.unit === 'RUB' ? purchasesTexts.rubles : mediaProviderTitle(purchase.provider);
}

/** Вид покупки для списка: у рублей — «Обмен», у кредитов — разовая или подписка. */
export function purchaseKind(purchase: SpendPurchase): string {
  return purchase.unit === 'RUB' ? purchasesTexts.exchange : purchasesTexts.kinds[purchase.kind];
}
