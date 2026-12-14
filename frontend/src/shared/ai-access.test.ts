/** Доступ каждого исполнителя зависит от выбора и результата проверки, даже при одинаковом пояснении. */
import { describe, expect, it } from 'vitest';
import { aiActionProblem, type AiAccess } from './ai-access';
import { aiAccessTexts } from './texts/ai-access';

const ready: AiAccess = {
  agent: { provider: 'claude', selected: true, available: true, message: '' },
  image: { provider: 'codex', selected: true, available: true, message: '' },
  video: { provider: 'test', selected: true, available: true, message: '' }
};

const kinds = ['agent', 'image', 'video'] as const;
const fallback = {
  agent: aiAccessTexts.availableAgentRequired,
  image: aiAccessTexts.mediaProviderRequired({ kind: 'image' }),
  video: aiAccessTexts.mediaProviderRequired({ kind: 'video' })
};

describe('причина блокировки ИИ', () => {
  it('до проверки блокирует всё и по умолчанию проверяет текстового агента', () => {
    expect(aiActionProblem(undefined)).toBe(aiAccessTexts.checking);
    for (const kind of kinds) expect(aiActionProblem(null, kind)).toBe(aiAccessTexts.checking);
    const agent = { provider: null, selected: false, available: false, message: 'Выберите агента.' };
    const access = { ...ready, agent };
    expect(aiActionProblem(access)).toBe(agent.message);
    expect(aiActionProblem(access, 'image')).toBeNull();
    expect(aiActionProblem(access, 'video')).toBeNull();
  });

  it.each(kinds)('%s: выбор и доступность обязательны только для своего действия', (kind) => {
    // Одинаковая диагностика при успехе и отказе исключает решение по тексту ответа.
    const message = 'Проверка завершена.';
    const access = structuredClone(ready);
    const executor = access[kind];
    executor.message = message;
    expect(aiActionProblem(access, kind)).toBeNull();
    for (const flag of ['selected', 'available'] as const) {
      executor[flag] = false;
      expect(aiActionProblem(access, kind)).toBe(message);
      for (const other of kinds) if (other !== kind) expect(aiActionProblem(access, other)).toBeNull();
      executor.message = '';
      expect(aiActionProblem(access, kind)).toBe(fallback[kind]);
      executor[flag] = true;
      expect(aiActionProblem(access, kind)).toBeNull();
      executor.message = message;
    }
  });

  it('для ожидания и трёх разных настроек предусмотрены отдельные непустые подсказки', () => {
    const reasons = [aiAccessTexts.checking, ...Object.values(fallback)];
    expect(reasons.every((reason) => reason.trim())).toBe(true);
    expect(new Set(reasons).size).toBe(reasons.length);
  });
});
