/** Подтверждение стоимости и параметры генерации; числовые формы принадлежат plural.ts. */
import { countLabel } from '../plural';

type Credits = number | null | undefined;

function credits(value: Credits): string {
  return typeof value === 'number' ? countLabel(value, 'кредит', 'кредита', 'кредитов') : 'неизвестно';
}

type Estimate = { cost: Credits; balance: Credits };

const estimate = ({ cost, balance }: Estimate) => `Оценка: ${credits(cost)}. Остаток: ${credits(balance)}.`;

/** Сервис может не вернуть списание. Нулевую сумму отличаем от неизвестной, оценку не прибавляем к оплате. */
function charge({
  quotedCredits,
  creditsConsumed,
  estimated = false,
  refundedCredits = 0
}: {
  quotedCredits?: number | null;
  creditsConsumed: number | null;
  estimated?: boolean;
  refundedCredits?: number;
}): string {
  if (creditsConsumed === null) {
    if (quotedCredits == null) return 'Списание неизвестно';
    return estimated ? `${credits(quotedCredits)} по оценке · Списание неизвестно` : `Оценка ${credits(quotedCredits)} · Списание неизвестно`;
  }
  let result = `Списано ${credits(creditsConsumed)}`;
  if (quotedCredits != null && quotedCredits !== creditsConsumed) {
    const difference = creditSum(Math.abs(creditsConsumed - quotedCredits));
    result = `Оценка ${credits(quotedCredits)} · ${result} · На ${credits(difference)} ${creditsConsumed > quotedCredits ? 'больше' : 'меньше'}`;
  }
  if (refundedCredits > 0) result += ` · Возвращено ${credits(refundedCredits)} · Итого ${credits(creditSum(creditsConsumed - refundedCredits))}`;
  return result;
}

/** Убирает погрешность сложения и вычитания дробных кредитов. */
function creditSum(value: number): number {
  return Number(value.toFixed(10));
}

/** В расходах сумма уже за вычетом возврата. С оценкой сравниваем первоначальное списание, без ручной цены. */
function spendCharge(row: {
  amount: number | null;
  unit: string | null;
  userAmount?: boolean;
  estimated: boolean;
  quotedCredits?: number | null;
  refundedCredits?: number;
}): string | null {
  if (row.userAmount || row.unit !== 'credits') return null;
  const { amount, quotedCredits, estimated, refundedCredits = 0 } = row;
  if (!estimated && !refundedCredits && (quotedCredits == null || amount === quotedCredits)) return null;
  return charge({
    quotedCredits,
    creditsConsumed: estimated || amount == null ? null : creditSum(amount + refundedCredits),
    estimated,
    refundedCredits
  });
}

export const generationTexts = {
  credits,
  charge,
  spendCharge,
  estimate,
  insufficientBalance: (values: Estimate) => `${estimate(values)} Кредитов недостаточно.`,
  balanceUnconfirmed: (values: Estimate) => `${estimate(values)} Остаток кредитов не подтверждён, отправка недоступна.`,
  priceFromObservedCharge: 'Оценка по предыдущему списанию за запрос с теми же параметрами.',
  priceAndBalanceUnknown: 'Оценка и остаток неизвестны. Чтобы разрешить один запрос, нажмите «Я согласен», затем подтвердите отправку.',
  priceAfterCharges: ({ balance, provider }: { balance: Credits; provider: string }) =>
    `Оценка недоступна. Остаток: ${credits(balance)}. ${provider} не сообщает цену заранее. Если сервис сообщит списание, приложение сможет учесть его при следующей оценке. Чтобы разрешить этот запрос, нажмите «Я согласен».`,
  unknownPrice: ({ balance }: { balance: Credits }) =>
    `Оценка недоступна. Остаток: ${credits(balance)}. Чтобы разрешить один запрос с неизвестным списанием, нажмите «Я согласен».`,
  durationRules: {
    min_supported_strictly_greater_than_window: 'Ближайшая поддерживаемая длительность строго больше окна',
    min_supported_not_less_than_window: 'Ближайшая поддерживаемая длительность не меньше окна',
    exact_window: 'Ровно окно плана'
  }
} as const;
