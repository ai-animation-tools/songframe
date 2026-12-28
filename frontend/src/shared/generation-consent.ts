/** Согласие на неизвестную цену разрешает только неизвестную стоимость, но не подтверждённую нехватку средств. */
import { generationTexts } from './texts/generation';
export interface GenerationPrice {
  credits: number | null;
  balance: number | null;
  verdict: 'ok' | 'insufficient_balance' | 'cost_or_balance_unknown';
  fromObservedCharge?: boolean;
  /** Основание оценки и возможное расхождение с предыдущим списанием, подготовленные сервисом. */
  priceInfo?: string;
}

export function canAgreeToUnknownCost(quote: GenerationPrice | null | undefined): boolean {
  return quote?.verdict === 'cost_or_balance_unknown' && quote.credits === null;
}

export function priceAllowsGeneration(quote: GenerationPrice | null | undefined, agreedToUnknownCost = false): boolean {
  return quote?.verdict === 'ok' || (agreedToUnknownCost && canAgreeToUnknownCost(quote));
}

export function formatCredits(value: number | null | undefined): string {
  return generationTexts.credits(value);
}

export interface PriceNotice {
  severity: 'info' | 'warning' | 'error';
  text: string;
}

/** Пока согласие не дано, кроме оценки показываем действие, требуемое для отправки. */
export function priceNotice(
  quote: GenerationPrice | null | undefined,
  provider: { title: string; learnsPriceFromCharges: boolean } | null
): PriceNotice | null {
  if (!quote) return null;
  const values = { cost: quote.credits, balance: quote.balance };
  if (quote.verdict === 'ok') return { severity: 'info', text: confirmedEstimate(quote) };
  const source = priceSource(quote);
  if (quote.verdict === 'insufficient_balance') return { severity: 'error', text: generationTexts.insufficientBalance(values) + source };
  if (!canAgreeToUnknownCost(quote)) return { severity: 'warning', text: generationTexts.balanceUnconfirmed(values) + source };
  if (quote.balance === null) return { severity: 'warning', text: generationTexts.priceAndBalanceUnknown + source };
  if (provider?.learnsPriceFromCharges)
    return {
      severity: 'info',
      text: generationTexts.priceAfterCharges({ balance: quote.balance, provider: provider.title }) + source
    };
  return { severity: 'warning', text: generationTexts.unknownPrice({ balance: quote.balance }) + source };
}

/** Сохраняет пояснение из оценки и не дублирует его общей подписью источника. */
function priceSource(quote: GenerationPrice): string {
  if (quote.priceInfo) return ` ${quote.priceInfo}`;
  return quote.fromObservedCharge && quote.credits !== null ? ` ${generationTexts.priceFromObservedCharge}` : '';
}

/** Последнее подтверждение промпта после отдельного согласия на неизвестную цену не предлагает согласиться снова. */
export function confirmedEstimate(quote: GenerationPrice): string {
  return generationTexts.estimate({ cost: quote.credits, balance: quote.balance }) + priceSource(quote);
}
