/**
 * Адаптер группы referenceImages: методы вызывают Go, ответ Go проходит без
 * ручной проверки, а необязательный SHA опоры не превращается в пустой ключ.
 */
import { describe, expect, it, vi } from 'vitest';
import type { CoverGenerationSession } from '@shared/cover-generation';
import { createApi, type Bindings } from './api';

function bindings(referenceImages: Record<string, unknown>): Bindings {
  const missing = async () => {
    throw new Error('binding не настроен в тесте');
  };
  return {
    app: missing,
    shell: missing,
    native: missing,
    components: missing,
    jobs: missing,
    projects: missing,
    timing: missing,
    sheets: missing,
    sources: missing,
    savedLooks: missing,
    cast: missing,
    schemes: missing,
    scenario: missing,
    tools: missing,
    checks: missing,
    agents: missing,
    ai: missing,
    videoReview: missing,
    referenceImages: async () => referenceImages as never,
    environment: missing,
    media: missing,
    scenarioWorkflow: missing,
    productionWorkflow: missing,
    production: missing,
    spend: missing,
    animatic: missing,
    promptLog: missing,
    projectHistory: missing,
    montage: missing,
    montageWindow: missing,
    cameraWindow: missing,
    derivedShots: missing,
    effects: missing,
    updates: missing,
    events: async () => ({ on: () => () => undefined })
  } as Bindings;
}

const session: CoverGenerationSession = {
  id: 'session-1',
  prompt: 'Референс лодки.',
  view: 'front',
  referenceImages: [{ path: '/tmp/songframe-cover-1/references/R001.png', label: 'Лодка', sha256: 'a'.repeat(64), bytes: 120 }],
  status: 'idle',
  image: null,
  error: null,
  provider: 'test',
  model: null,
  preparing: false,
  requestSha: 'b'.repeat(64),
  approvalToken: 'token-1',
  quote: { credits: 3, balance: 100, verdict: 'ok', fromObservedCharge: true, priceInfo: 'По списанию от 22.12.2026.' }
};

describe('window.api.referenceImages', () => {
  it('передаёт архивные DTO и возобновляет получение без подготовки и оплаты', async () => {
    const attempts = [
      { sessionId: 'old-session', attemptId: 'attempt-2', prompt: '  Исходный промпт\n', provider: 'test', status: 'submitted', number: 2 },
      {
        sessionId: 'unknown-session',
        attemptId: 'attempt-1',
        prompt: 'Другой запрос',
        provider: 'test',
        status: 'unknown',
        problem: 'Не сохранён ID отправки',
        number: 1
      }
    ];
    const service = {
      List: vi.fn(async () => attempts),
      Resume: vi.fn(async () => ({ ...session, prompt: attempts[0].prompt, view: 'side' })),
      Create: vi.fn(),
      Prepare: vi.fn(),
      Generate: vi.fn()
    };
    const api = createApi(bindings(service));
    await expect(api.referenceImages.list('/клип')).resolves.toEqual(attempts);
    expect(service.List).toHaveBeenCalledExactlyOnceWith('/клип');
    await expect(api.referenceImages.resume('/клип', 'old-session', 'attempt-2')).resolves.toMatchObject({ prompt: attempts[0].prompt, view: 'side' });
    expect(service.Resume).toHaveBeenCalledExactlyOnceWith('/клип', 'old-session', 'attempt-2');
    expect(service.Create).not.toHaveBeenCalled();
    expect(service.Prepare).not.toHaveBeenCalled();
    expect(service.Generate).not.toHaveBeenCalled();
  });

  it('передаёт сессии, согласие и полный оригинал как есть', async () => {
    const service = {
      Inspect: vi.fn(async () => session.referenceImages),
      Create: vi.fn(async (_project: string, _prompt: string, _input: { images: object[] } | null) => session),
      Prepare: vi.fn(async () => ({ ...session, preparing: false })),
      Generate: vi.fn(async () => ({ ...session, status: 'generating', requestSha: null, approvalToken: null })),
      View: vi.fn(async () => session),
      Accept: vi.fn(async () => ({ id: 'session-1', path: '/tmp/songframe-cover-1/accepted.png' })),
      Close: vi.fn(async () => undefined)
    };
    const api = createApi(bindings(service));
    const input = { images: [{ path: '/клип/source/boat.png', label: 'Лодка' }], view: 'front' as const };
    await expect(api.referenceImages.inspect(input)).resolves.toEqual(session.referenceImages);
    await expect(api.referenceImages.create('/клип', 'Референс лодки.', input)).resolves.toEqual(session);
    expect(service.Create).toHaveBeenCalledWith('/клип', 'Референс лодки.', { images: [{ path: '/клип/source/boat.png', label: 'Лодка' }], view: 'front' });
    expect(Object.keys(service.Create.mock.calls[0]?.[2]?.images[0] ?? {})).toEqual(['path', 'label']);
    await api.referenceImages.create('/клип', 'Без опор.');
    expect(service.Create).toHaveBeenLastCalledWith('/клип', 'Без опор.', null);
    await expect(api.referenceImages.prepare('session-1', { page: 'production', shot: 'M04' })).resolves.toMatchObject({
      quote: { verdict: 'ok', fromObservedCharge: true, priceInfo: 'По списанию от 22.12.2026.' }
    });
    expect(service.Prepare).toHaveBeenCalledExactlyOnceWith('session-1', { page: 'production', shot: 'M04' });
    const approval = { approvalToken: 'token-1', promptConfirmed: true as const, allowUnknownCost: true };
    await expect(api.referenceImages.generate('session-1', 'b'.repeat(64), approval)).resolves.toMatchObject({ status: 'generating' });
    expect(service.Generate).toHaveBeenCalledWith('session-1', 'b'.repeat(64), approval);
    await expect(api.referenceImages.accept('session-1')).resolves.toEqual({ id: 'session-1', path: '/tmp/songframe-cover-1/accepted.png' });
    expect(service.Accept).toHaveBeenCalledWith('session-1');
    await api.referenceImages.close('session-1');
    expect(service.Close).toHaveBeenCalledWith('session-1');
  });

  it('референс: SHA опоры, контекст без черновиков, приёмка и привязка', async () => {
    const reference = {
      Create: vi.fn(async () => session),
      Context: vi.fn(async () => ({ clipName: 'Клип', idea: '', lyrics: '', visualStyle: '' })),
      Accept: vi.fn(async () => ({ id: 'session-1', path: '/клип/plan/reference-images/session-1/image-jobs/a/out.png', prompt: 'Лодка' })),
      Attach: vi.fn(async () => undefined)
    };
    const api = createApi(bindings(reference));
    await api.referenceImages.create('/клип', 'Лодка', { images: [{ path: '/клип/source/boat.png', label: 'Лодка', sha256: 'c'.repeat(64) }] });
    expect(reference.Create).toHaveBeenCalledWith('/клип', 'Лодка', { images: [{ path: '/клип/source/boat.png', label: 'Лодка', sha256: 'c'.repeat(64) }] });
    await expect(api.referenceImages.context('/клип')).resolves.toEqual({ clipName: 'Клип', idea: '', lyrics: '', visualStyle: '' });
    expect(reference.Context).toHaveBeenCalledWith('/клип', null);
    await api.referenceImages.context('/клип', { idea: '' });
    expect(reference.Context).toHaveBeenLastCalledWith('/клип', { idea: '' });
    await expect(api.referenceImages.accept('session-1')).resolves.toMatchObject({ prompt: 'Лодка' });
    await api.referenceImages.attach('session-1', 'boat');
    expect(reference.Attach).toHaveBeenCalledWith('session-1', 'boat', '');
    await api.referenceImages.attach('session-1', 'boat', 'side');
    expect(reference.Attach).toHaveBeenLastCalledWith('session-1', 'boat', 'side');
  });

  it('показывает отказ Go своим текстом и не ограничивает подготовку сроком оболочки', async () => {
    vi.useFakeTimers();
    try {
      let finish: (value: CoverGenerationSession) => void = () => undefined;
      const api = createApi(bindings({ Prepare: () => new Promise((resolve) => (finish = resolve)) }));
      const pending = api.referenceImages.prepare('session-1');
      await vi.advanceTimersByTimeAsync(60_000);
      finish(session);
      await expect(pending).resolves.toEqual(session);
    } finally {
      vi.useRealTimers();
    }
    const error = Object.assign(new Error('Сессия обложки закрыта. Откройте генерацию заново.'), { name: 'RuntimeError' });
    const api = createApi(bindings({ View: async () => Promise.reject(error) }));
    await expect(api.referenceImages.view('session-1')).rejects.toMatchObject({
      code: 'SERVICE_FAILED',
      method: 'referenceImages.view',
      message: error.message
    });
  });
});
