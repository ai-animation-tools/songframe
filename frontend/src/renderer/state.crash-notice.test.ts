/** Стартовое восстановление исполняется на настоящем provider с подставным профилем. */
import { isValidElement, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { shellTexts } from '@shared/texts/shell';
import type { AppState, PreviousSessionInfo } from '@shared/types';
import { CRASH_NOTICE } from './diagnostics';
import { AppProvider } from './state';
import { deferred, HookHarness, settle } from './testing/hookHarness';

vi.mock('react', async (original) => ({ ...(await original<typeof import('react')>()), ...(await import('./testing/hookHarness')).hookMocks }));
vi.mock('./network', () => ({ useOnline: () => true }));

const profile: AppState = { current: null, packaged: false, problems: [], localDir: '/synthetic/profile', history: [], platform: 'linux' };
const crash: PreviousSessionInfo = { crashed: true, startedAt: '2026-01-02T03:04:05Z', version: 'test' };

/** Находит кнопку экрана или параметры открытого Snackbar в результате provider. */
function find<P extends { children?: ReactNode }>(node: ReactNode, match: (value: P) => boolean): P | undefined {
  if (Array.isArray(node)) {
    for (const child of node) {
      const result = find(child, match);
      if (result) return result;
    }
  }
  if (isValidElement<P>(node)) return match(node.props) ? node.props : find(node.props.children, match);
}

function mount(first: Promise<PreviousSessionInfo | null>, recoverWith: PreviousSessionInfo | null = crash) {
  const harness = new HookHarness();
  const readState = vi.fn().mockRejectedValueOnce(new Error('Профиль недоступен')).mockResolvedValue(profile);
  const readNotice = vi.fn().mockReturnValueOnce(first).mockResolvedValue(recoverWith);
  const previousSession = vi.fn().mockResolvedValue(null);
  vi.stubGlobal('window', {
    api: {
      app: { state: readState },
      agents: { getSettings: vi.fn().mockResolvedValue(null), list: vi.fn().mockResolvedValue([]) },
      ai: { access: vi.fn().mockResolvedValue(null) },
      jobs: { list: vi.fn().mockResolvedValue([]) },
      diagnostics: { crashNotice: readNotice, previousSession }
    },
    location: { hash: '#/' },
    addEventListener: vi.fn(),
    removeEventListener: vi.fn()
  });
  const render = () => harness.render(() => AppProvider({ children: 'Рабочая область' }));
  const retry = () => find<{ children?: ReactNode; onClick: () => void }>(render(), (value) => value.children === shellTexts.retry)!.onClick();
  const warning = () => find<{ children?: ReactNode; text?: string }>(render(), (value) => value.text === CRASH_NOTICE);
  const persistent = () => find<{ children?: ReactNode; open?: boolean; autoHideDuration?: number | null }>(render(), (value) => value.open === true);
  render();
  return { render, readState, readNotice, previousSession, retry, warning, persistent, unmount: () => harness.unmount() };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Уведомление при восстановлении профиля', () => {
  it('повторяет отказавшее чтение только после успешного старта и показывает постоянное предупреждение', async () => {
    vi.useFakeTimers();
    const first = deferred<PreviousSessionInfo | null>();
    const app = mount(first.promise);
    first.reject(new Error('Доступ к диагностике закрыт'));
    await settle();
    expect(app.readNotice).toHaveBeenCalledTimes(1);
    expect(app.warning()).toBeUndefined();
    app.retry();
    await settle();
    app.render();
    await settle();
    app.render();
    expect(app.readState).toHaveBeenCalledTimes(2);
    expect(app.readNotice).toHaveBeenCalledTimes(2);
    expect(app.warning()).toBeDefined();
    expect(app.persistent()?.autoHideDuration).toBeNull();
    app.unmount();
  });

  it.each([null, crash])('не запрашивает второй раз успешно прочитанное уведомление (%j)', async (result) => {
    vi.useFakeTimers();
    const app = mount(Promise.resolve(result));
    await settle();
    expect(app.warning()).toBeUndefined();
    app.retry();
    await settle();
    app.render();
    await settle();
    app.render();
    expect(app.readNotice).toHaveBeenCalledTimes(1);
    expect(app.previousSession).not.toHaveBeenCalled();
    expect(Boolean(app.warning())).toBe(Boolean(result));
    app.unmount();
  });

  it('ждёт ещё выполняющееся чтение и повторяет его после позднего отказа', async () => {
    vi.useFakeTimers();
    const first = deferred<PreviousSessionInfo | null>();
    const app = mount(first.promise);
    await settle();
    app.retry();
    await settle();
    app.render();
    await settle();
    expect(app.readNotice).toHaveBeenCalledTimes(1);
    first.reject(new Error('Поздний отказ диагностики'));
    await settle();
    app.render();
    expect(app.readNotice).toHaveBeenCalledTimes(2);
    expect(app.warning()).toBeDefined();
    app.unmount();
  });

  it.each([crash, null])('после потери первого ответа проверяет сохранённые сведения о прошлом сеансе (%j)', async (result) => {
    vi.useFakeTimers();
    const first = deferred<PreviousSessionInfo | null>();
    const app = mount(first.promise, null);
    app.previousSession.mockResolvedValue(result);
    first.reject(new Error('Время ожидания ответа истекло'));
    await settle();
    app.retry();
    await settle();
    app.render();
    await settle();
    app.render();
    expect(app.readNotice).toHaveBeenCalledTimes(2);
    expect(app.previousSession).toHaveBeenCalledTimes(1);
    expect(Boolean(app.warning())).toBe(Boolean(result));
    app.unmount();
  });
});
