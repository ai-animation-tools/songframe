/** Общие проверки отказов window.api на подставных bindings Wails. */
import { expect } from 'vitest';
import { ApiError, type ApiMethod } from './api';

/** Текст задаёт сервис. Ожидание сохраняет исходную строку, даже если адаптер изменит сообщение ошибки. */
export function serviceFailure(message: string) {
  return { code: 'SERVICE_FAILED' as const, message, cause: Object.assign(new Error(message), { name: 'RuntimeError' }) };
}

/** Проверяем отказ на одном запросе. Копия ошибки с тем же текстом теряет исходную причину сбоя. */
export async function expectApiFailure(pending: Promise<unknown>, method: ApiMethod, { code, message, cause }: Pick<ApiError, 'code' | 'message' | 'cause'>) {
  await expect(pending).rejects.toBeInstanceOf(ApiError);
  await pending.catch((error: ApiError) => {
    expect(error).toMatchObject({ method, code, message });
    expect(error.cause).toBe(cause);
  });
}
