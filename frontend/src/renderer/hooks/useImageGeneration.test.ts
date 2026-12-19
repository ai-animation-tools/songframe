import type * as React from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReferenceImageGenerationInput } from '@shared/reference-image-generation';
import type { CoverGenerationSession } from '@shared/cover-generation';
import { settle } from '../testing/hookHarness';
import { useImageGeneration } from './useImageGeneration';

const fixture = vi.hoisted(() => ({
  states: [] as unknown[],
  refs: [] as { current: unknown }[],
  callbacks: [] as { value: unknown; deps: readonly unknown[] }[],
  effects: [] as { deps: readonly unknown[]; cleanup?: () => void }[],
  pending: [] as (() => void)[],
  stateIndex: 0,
  refIndex: 0,
  callbackIndex: 0,
  effectIndex: 0,
  notify: vi.fn(),
  describeError: (error: unknown) => (error instanceof Error ? error.message : String(error))
}));

// Минимальный стенд исполняет реальные обработчики hook и очистку эффектов; API заменён управляемыми promise.
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.states)) fixture.states[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.states[index],
      (value: unknown) => {
        fixture.states[index] = typeof value === 'function' ? value(fixture.states[index]) : value;
      }
    ];
  },
  useRef: (initial: unknown) => fixture.refs[fixture.refIndex++] ?? (fixture.refs[fixture.refIndex - 1] = { current: initial }),
  useCallback: (value: unknown, deps: readonly unknown[]) => {
    const index = fixture.callbackIndex++;
    const old = fixture.callbacks[index];
    if (!old || deps.some((value, n) => !Object.is(value, old.deps[n]))) fixture.callbacks[index] = { value, deps };
    return fixture.callbacks[index].value;
  },
  useEffect: (effect: () => (() => void) | void, deps: readonly unknown[]) => {
    const index = fixture.effectIndex++;
    const old = fixture.effects[index];
    if (!old || deps.some((value, n) => !Object.is(value, old.deps[n]))) {
      fixture.pending.push(() => {
        old?.cleanup?.();
        fixture.effects[index] = { deps, cleanup: effect() ?? undefined };
      });
    }
  }
}));
vi.mock('../state', () => ({
  useApp: () => ({
    notify: fixture.notify,
    describeError: fixture.describeError,
    aiAccess: {
      agent: { provider: null, selected: false, available: false, message: '' },
      image: { provider: 'codex', selected: true, available: true, message: '' },
      video: { provider: null, selected: false, available: false, message: '' }
    }
  })
}));

const prepared: CoverGenerationSession = {
  id: 'reference-session',
  prompt: 'Герой <&>',
  status: 'idle',
  image: null,
  error: null,
  provider: 'codex',
  model: null,
  preparing: false,
  requestSha: 'sha',
  approvalToken: 'token',
  quote: null
};
const ready: CoverGenerationSession = { ...prepared, status: 'ready', image: { path: '/temporary/full.png', width: 1536, height: 1024 } };
const result = { id: prepared.id, path: '/temporary/accepted.png', prompt: prepared.prompt };
const api = {
  list: vi.fn(),
  resume: vi.fn(),
  create: vi.fn(),
  prepare: vi.fn(),
  generate: vi.fn(),
  view: vi.fn(),
  accept: vi.fn(),
  attach: vi.fn(),
  close: vi.fn()
};
function RenderHook(input?: ReferenceImageGenerationInput, place?: { page: string; shot?: string }) {
  fixture.stateIndex = fixture.refIndex = fixture.callbackIndex = fixture.effectIndex = 0;
  const value = useImageGeneration('/project', input, place);
  for (const effect of fixture.pending.splice(0)) effect();
  return value;
}
function unmount() {
  for (const effect of fixture.effects) effect.cleanup?.();
}
async function prepareReady() {
  await RenderHook().start('Герой <&>');
  await RenderHook().generate({ approvalToken: 'token', promptConfirmed: true });
  return RenderHook();
}

beforeEach(() => {
  fixture.states = [];
  fixture.refs = [];
  fixture.callbacks = [];
  fixture.effects = [];
  fixture.pending = [];
  vi.clearAllMocks();
  api.list.mockResolvedValue([]);
  api.create.mockResolvedValue({ ...prepared, requestSha: null, approvalToken: null });
  api.prepare.mockResolvedValue(prepared);
  api.generate.mockResolvedValue(ready);
  api.accept.mockResolvedValue(result);
  api.close.mockResolvedValue(undefined);
  vi.stubGlobal('window', { api: { referenceImages: api } });
});

describe('жизненный цикл генерации референса', () => {
  it('инвалидация удаляет цену, токен и готовый кандидат; старые callbacks не отправляют и не принимают результат', async () => {
    const previous = await prepareReady();
    expect(previous.session?.image).toEqual(ready.image);
    expect(previous.invalidate()).toBe(true);
    expect(RenderHook().session).toBeNull();
    expect(RenderHook().preparedSha).toBeNull();
    expect(api.close).toHaveBeenCalledExactlyOnceWith('reference-session');
    const accepted = vi.fn();
    await previous.accept(accepted);
    await previous.generate({ approvalToken: 'token', promptConfirmed: true });
    await previous.next();
    expect(accepted).not.toHaveBeenCalled();
    expect(api.accept).not.toHaveBeenCalled();
    expect(api.generate).toHaveBeenCalledTimes(1);
    expect(api.prepare).toHaveBeenCalledTimes(1);

    const next = { ...prepared, id: 'edited-session', prompt: '  Только мой текст\n', requestSha: 'new-sha', approvalToken: 'new-token' };
    api.create.mockResolvedValue({ ...next, requestSha: null, approvalToken: null });
    api.prepare.mockResolvedValue(next);
    await RenderHook({ images: [] }).start(next.prompt);
    expect(api.create).toHaveBeenLastCalledWith('/project', next.prompt, { images: [] });
    await RenderHook().generate({ approvalToken: 'token', promptConfirmed: true });
    expect(api.generate).toHaveBeenCalledTimes(1);
    await RenderHook().generate({ approvalToken: 'new-token', promptConfirmed: true });
    expect(api.generate).toHaveBeenLastCalledWith('edited-session', 'new-sha', { approvalToken: 'new-token', promptConfirmed: true });
  });

  it('не разрешает инвалидацию во время отправки или незавершённой привязки оплаченного оригинала', async () => {
    await RenderHook().start('Герой');
    let finish!: (value: CoverGenerationSession) => void;
    api.generate.mockReturnValueOnce(
      new Promise<CoverGenerationSession>((resolve) => {
        finish = resolve;
      })
    );
    const submitting = RenderHook().generate({ approvalToken: 'token', promptConfirmed: true });
    expect(RenderHook().invalidate()).toBe(false);
    expect(RenderHook().editPrompt()).toBe(false);
    finish(ready);
    await submitting;
    await RenderHook().accept(async () => {
      throw new Error('Привязка не сохранена');
    });
    expect(RenderHook().attachmentPending).toBe(true);
    expect(RenderHook().invalidate()).toBe(false);
    expect(RenderHook().editPrompt()).toBe(false);
    expect(api.close).not.toHaveBeenCalled();
  });

  it('передаёт текущий текст и опоры один раз; повтор готовит прежнюю сессию без новой отправки', async () => {
    const input = { images: [{ path: '/uploads/hero.png', label: 'Анфас' }] };
    const snapshot = {
      ...prepared,
      prompt: 'Герой. Контекст и стиль клипа.',
      referenceImages: [{ path: '/snapshot/hero.png', label: 'Анфас', sha256: 'a'.repeat(64), bytes: 100 }]
    };
    api.create.mockResolvedValue({ ...snapshot, requestSha: null, approvalToken: null });
    api.prepare.mockResolvedValue(snapshot);
    await RenderHook(input).start('  Герой  ');
    expect(api.create).toHaveBeenCalledExactlyOnceWith('/project', '  Герой  ', input);
    await RenderHook({ images: [] }).next();
    expect(api.create).toHaveBeenCalledTimes(1);
    expect(api.prepare.mock.calls).toEqual([
      ['reference-session', { page: 'cast' }],
      ['reference-session', { page: 'cast' }]
    ]);
    expect(RenderHook().session).toEqual(snapshot);
    expect(api.generate).not.toHaveBeenCalled();
  });

  it('правка текста снимает кандидата и согласие; новая подготовка сохраняет выбранные опоры', async () => {
    const input = { images: [{ path: '/uploads/hero.png', label: 'Анфас' }] };
    await RenderHook(input).start('Герой <&>');
    await RenderHook(input).generate({ approvalToken: 'token', promptConfirmed: true });
    const previous = RenderHook(input);
    expect(previous.editPrompt()).toBe(true);
    expect(RenderHook(input).session).toBeNull();
    expect(RenderHook(input).preparedSha).toBeNull();
    expect(api.close).toHaveBeenCalledExactlyOnceWith('reference-session');
    const accepted = vi.fn();
    await previous.accept(accepted);
    expect(accepted).not.toHaveBeenCalled();
    const edited = { ...prepared, id: 'edited-session', prompt: 'Герой в профиль', requestSha: 'edited-sha', approvalToken: 'edited-token' };
    api.create.mockResolvedValueOnce({ ...edited, requestSha: null, approvalToken: null });
    api.prepare.mockResolvedValueOnce(edited);
    await RenderHook(input).start(edited.prompt);
    expect(api.create).toHaveBeenLastCalledWith('/project', edited.prompt, input);
    expect(api.generate).toHaveBeenCalledTimes(1);
    await RenderHook(input).generate({ approvalToken: 'token', promptConfirmed: true });
    expect(api.generate).toHaveBeenCalledTimes(1);
  });

  it('подготовка не отправляет генерацию, двойной клик отправляет ровно один согласованный запрос', async () => {
    const initial = RenderHook();
    await Promise.all([initial.start('Герой <&>'), initial.start('Герой <&>')]);
    expect(api.create).toHaveBeenCalledExactlyOnceWith('/project', 'Герой <&>', { images: [] });
    expect(api.generate).not.toHaveBeenCalled();
    const current = RenderHook();
    await Promise.all([
      current.generate({ approvalToken: 'token', promptConfirmed: true }),
      current.generate({ approvalToken: 'token', promptConfirmed: true })
    ]);
    expect(api.generate).toHaveBeenCalledExactlyOnceWith('reference-session', 'sha', { approvalToken: 'token', promptConfirmed: true });
  });

  it('отклоняет устаревший токен и принимает полный оригинал без параметров обрезки', async () => {
    await RenderHook().start('Герой');
    await RenderHook().generate({ approvalToken: 'old-token', promptConfirmed: true });
    expect(api.generate).not.toHaveBeenCalled();
    await RenderHook().generate({ approvalToken: 'token', promptConfirmed: true });
    const accepted = vi.fn();
    await RenderHook().accept(accepted);
    expect(api.accept).toHaveBeenCalledExactlyOnceWith('reference-session');
    expect(accepted).toHaveBeenCalledExactlyOnceWith(result);
    unmount();
    expect(api.close).not.toHaveBeenCalled();
  });

  it('при ошибке attach сохраняет кандидата и повторяет привязку без новой генерации и повторного accept', async () => {
    await RenderHook().start(prepared.prompt);
    const confirmed = RenderHook();
    const approval = { approvalToken: 'token', promptConfirmed: true } as const;
    await confirmed.generate(approval);
    const failure = new Error('Не удалось сохранить привязку');
    const attach = vi.fn().mockRejectedValueOnce(failure).mockResolvedValueOnce(undefined);
    await RenderHook().accept(attach);
    expect(RenderHook().error).toBe(failure.message);
    expect(RenderHook().session?.image).toEqual(ready.image);
    expect(RenderHook().attachmentPending).toBe(true);
    expect(attach).toHaveBeenCalledExactlyOnceWith(result);
    // У старого обработчика ещё есть согласование, поэтому проверяем и его, и текущее окно.
    await confirmed.generate(approval);
    await RenderHook().generate(approval);
    await RenderHook().accept(attach);
    expect(api.accept).toHaveBeenCalledExactlyOnceWith(prepared.id);
    expect(attach.mock.calls).toStrictEqual([[result], [result]]);
    expect(api.create).toHaveBeenCalledTimes(1);
    expect(api.prepare).toHaveBeenCalledExactlyOnceWith(prepared.id, { page: 'cast' });
    expect(api.generate).toHaveBeenCalledTimes(1);
    expect(api.close).not.toHaveBeenCalled();
    expect(RenderHook().error).toBeNull();
  });

  it('закрывает поздно созданную сессию после ухода и не готовит запрос', async () => {
    let finish!: (value: CoverGenerationSession) => void;
    api.create.mockReturnValue(
      new Promise<CoverGenerationSession>((resolve) => {
        finish = resolve;
      })
    );
    const starting = RenderHook().start('Герой');
    unmount();
    finish(prepared);
    await starting;
    expect(api.close).toHaveBeenCalledExactlyOnceWith('reference-session');
    expect(api.prepare).not.toHaveBeenCalled();
  });

  it('уход до окончания accept не применяет результат к следующему объекту', async () => {
    const current = await prepareReady();
    let finish!: (value: typeof result) => void;
    api.accept.mockReturnValue(
      new Promise<typeof result>((resolve) => {
        finish = resolve;
      })
    );
    const accepted = vi.fn();
    const accepting = current.accept(accepted);
    unmount();
    finish(result);
    await accepting;
    expect(accepted).not.toHaveBeenCalled();
    expect(api.close).toHaveBeenCalledExactlyOnceWith('reference-session');
  });
});

// Архивный запрос принадлежит прежней попытке, поэтому новые поля конструктора не участвуют в получении.
describe('восстановление архивной попытки референса', () => {
  const attempt = { sessionId: 'reference-session', attemptId: 'attempt-2', number: 2, provider: 'test', prompt: '  Исходный портрет\n', status: 'submitted' };
  it.each([{ page: 'sources' }, { page: 'production', shot: 'M04' }])(
    'после получения из архива «Ещё» использует место открытого окна — $page',
    async (place) => {
      api.resume.mockResolvedValue({ ...ready, prompt: attempt.prompt });
      await RenderHook(undefined, place).resume(attempt);
      expect(api.prepare).not.toHaveBeenCalled();
      await RenderHook(undefined, place).next(attempt.prompt);
      expect(api.prepare).toHaveBeenCalledExactlyOnceWith(attempt.sessionId, place);
      expect(api.create).not.toHaveBeenCalled();
      expect(api.generate).not.toHaveBeenCalled();
    }
  );
  it('читает архив проекта и принимает сохранённый промпт и ракурс без create, prepare и generate', async () => {
    api.list.mockResolvedValue([attempt]);
    api.resume.mockResolvedValue({ ...ready, prompt: attempt.prompt, view: 'side' });
    api.accept.mockResolvedValue({ ...result, prompt: attempt.prompt, view: 'side' });
    RenderHook();
    await Promise.resolve();
    expect(RenderHook().archive).toEqual([attempt]);
    expect(api.list).toHaveBeenCalledExactlyOnceWith('/project');
    await RenderHook({ images: [], view: 'front' }).resume(attempt);
    expect(api.resume).toHaveBeenCalledExactlyOnceWith('/project', attempt.sessionId, attempt.attemptId);
    expect(RenderHook().session).toMatchObject({ prompt: attempt.prompt, view: 'side' });
    expect(RenderHook().preparedSha).toBeNull();
    expect(RenderHook().promptChanged(attempt.prompt)).toBe(false);
    const accepted = vi.fn();
    await RenderHook().accept(accepted);
    expect(accepted).toHaveBeenCalledExactlyOnceWith({ ...result, prompt: attempt.prompt, view: 'side' });
    expect(api.create).not.toHaveBeenCalled();
    expect(api.prepare).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
  });

  it('получает в фоне через существующий poll и не угадывает отсутствующий ракурс', async () => {
    vi.useFakeTimers();
    try {
      api.resume.mockResolvedValue({ ...prepared, prompt: attempt.prompt, status: 'generating', requestSha: null, approvalToken: null, view: 'other' });
      api.view.mockResolvedValue({ ...ready, prompt: attempt.prompt, view: 'other' });
      await RenderHook({ images: [], view: 'front' }).resume(attempt);
      expect(RenderHook().session?.status).toBe('generating');
      await vi.advanceTimersByTimeAsync(500);
      expect(api.view).toHaveBeenCalledExactlyOnceWith(attempt.sessionId);
      expect(RenderHook().session).toMatchObject({ status: 'ready', view: 'other' });
      expect(api.create).not.toHaveBeenCalled();
      expect(api.prepare).not.toHaveBeenCalled();
      expect(api.generate).not.toHaveBeenCalled();
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it('завершает чтение архива с ошибкой без открытия сессии и новой отправки', async () => {
    const failure = new Error('Архив не прочитан');
    api.list.mockRejectedValueOnce(failure);
    RenderHook();
    await settle();
    expect(RenderHook()).toMatchObject({ archiveError: failure.message, archiveLoading: false, archive: [], session: null, error: null });
    expect(api.list).toHaveBeenCalledExactlyOnceWith('/project');
    expect(api.resume).not.toHaveBeenCalled();
    expect(api.create).not.toHaveBeenCalled();
    expect(api.prepare).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
  });

  // При успешном чтении запрет относится к конкретной записи. Проверяем его и у прямого вызова.
  it.each(['prepared', 'unknown'])('не возобновляет запись архива %s с причиной отказа', async (status) => {
    const blocked = { ...attempt, status, problem: status === 'prepared' ? 'Запрос не отправлен' : 'Не сохранён ID отправки' };
    api.list.mockResolvedValueOnce([blocked]);
    RenderHook();
    await settle();
    const loaded = RenderHook();
    expect(loaded).toMatchObject({ archiveError: null, archiveLoading: false, archive: [blocked] });
    const result = await loaded.resume(loaded.archive[0]);
    expect(api.resume).not.toHaveBeenCalled();
    expect(result).toBeNull();
    expect(RenderHook()).toMatchObject({ session: null, working: false, archive: [blocked] });
    expect(api.create).not.toHaveBeenCalled();
    expect(api.prepare).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
  });

  it('закрывает повторно открытый ID, даже если его прежняя сессия уже закрыта', async () => {
    api.resume.mockResolvedValue(ready);
    await RenderHook().resume(attempt);
    expect(RenderHook().invalidate()).toBe(true);
    expect(api.close).toHaveBeenCalledTimes(1);
    await RenderHook().resume({ ...attempt, status: 'downloaded' });
    unmount();
    expect(api.close.mock.calls).toEqual([[attempt.sessionId], [attempt.sessionId]]);
    expect(api.create).not.toHaveBeenCalled();
    expect(api.prepare).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
  });

  it('закрывает позднее восстановление после ухода, двойной клик не начинает два получения', async () => {
    let finish!: (value: CoverGenerationSession) => void;
    api.resume.mockReturnValue(
      new Promise<CoverGenerationSession>((resolve) => {
        finish = resolve;
      })
    );
    const current = RenderHook();
    const restoring = current.resume(attempt);
    await current.resume(attempt);
    unmount();
    finish(ready);
    await restoring;
    expect(api.resume).toHaveBeenCalledTimes(1);
    expect(api.close).toHaveBeenCalledExactlyOnceWith(attempt.sessionId);
    expect(api.create).not.toHaveBeenCalled();
    expect(api.prepare).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
  });
});
