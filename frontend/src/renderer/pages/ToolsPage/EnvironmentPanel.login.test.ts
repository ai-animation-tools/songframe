/** Страница восстанавливает вход из локального снимка API, без CLI, браузера и сети. */
import type * as React from 'react';
import { environmentTexts } from '@shared/texts/environment';
import type { EnvironmentCheck, ProviderBalance } from '@shared/types';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { EnvironmentPanel } from './EnvironmentPanel';
import type { ProviderLogin } from './components/EnvironmentCheckRow';

const app = vi.hoisted(() => ({ online: true, state: null, describeError: String, refreshAiAccess: vi.fn(async () => undefined), notify: vi.fn() }));
vi.mock('react', async (original) => ({ ...(await original<typeof React>()), ...(await import('../../testing/hookHarness')).hookMocks }));
vi.mock('../../state', () => ({ useApp: () => app }));

const provider = 'test';
const url = 'https://provider.example.invalid/authorize';
const check: EnvironmentCheck = {
  id: provider,
  label: 'Демонстрационный провайдер',
  ok: true,
  detail: 'Готов',
  hint: '',
  productionOnly: false,
  loginProvider: provider
};

describe('«Инструменты» после возврата к входу', () => {
  const activeLogins = vi.fn<() => Promise<Record<string, string>>>();
  const checkEnvironment = vi.fn(async () => [check]);
  const providerAuth = vi.fn<(id: string) => Promise<{ status: 'authenticated' | 'unauthenticated' }>>();
  const providerBalance = vi.fn<(id: string) => Promise<ProviderBalance | null>>();
  const loginProvider = vi.fn<(id: string) => Promise<{ ok: boolean; message: string }>>();
  const cancelLogin = vi.fn(async () => undefined);
  const unsubscribe = vi.fn();
  const onLoginUrl = vi.fn(() => unsubscribe);
  let harness: HookHarness;
  const render = (tab: 'overview' | 'components' | 'diagnostics' = 'overview') => harness.render(() => EnvironmentPanel({ tab }));

  /** Строка строится настоящей страницей. В тесте читаем её props без монтирования MUI. */
  function row(): ProviderLogin {
    const root = render() as React.ReactElement<{ children: React.ReactElement<{ logins?: Record<string, ProviderLogin> }>[] }>;
    return root.props.children.find((child) => child?.props?.logins)?.props.logins?.[provider] as ProviderLogin;
  }

  beforeEach(() => {
    harness = new HookHarness();
    vi.useFakeTimers();
    vi.clearAllMocks();
    loginProvider.mockReset().mockResolvedValue({ ok: true, message: 'Готово' });
    providerBalance.mockReset().mockResolvedValue(null);
    activeLogins.mockReset().mockResolvedValue({});
    providerAuth.mockReset().mockResolvedValue({ status: 'unauthenticated' });
    vi.stubGlobal('window', {
      api: { environment: { activeLogins, check: checkEnvironment, providerAuth, providerBalance, loginProvider, cancelLogin, onLoginUrl } }
    });
  });
  afterEach(() => {
    harness.unmount();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('при прямом переходе к установке не трогает аккаунт, а между вкладками сохраняет одну проверку', async () => {
    providerAuth.mockResolvedValue({ status: 'authenticated' });
    expect(render('components')).toBeNull();
    await settle();
    expect(checkEnvironment).not.toHaveBeenCalled();
    expect(activeLogins).not.toHaveBeenCalled();
    render();
    await settle();
    expect(row().status).toBe('authenticated');
    render('components');
    expect(unsubscribe).toHaveBeenCalledOnce();
    render('diagnostics');
    await settle();
    expect(row().status).toBe('authenticated');
    expect(checkEnvironment).toHaveBeenCalledOnce();
    expect(providerBalance).toHaveBeenCalledOnce();
  });

  it('показывает продолжающийся вход и ссылку, отменяет тот же вход и перечитывает доступ', async () => {
    activeLogins
      .mockResolvedValueOnce({ [provider]: '' })
      .mockResolvedValueOnce({ [provider]: url })
      .mockResolvedValueOnce({});
    render();
    await settle();
    expect(row()).toMatchObject({ loggingIn: true, authorizeUrl: '' });
    expect(providerAuth).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    expect(row()).toMatchObject({ loggingIn: true, authorizeUrl: url });
    await row().onLogin();
    expect(loginProvider).not.toHaveBeenCalled();
    row().onCancel?.();
    expect(cancelLogin).toHaveBeenCalledWith(provider);
    await vi.advanceTimersByTimeAsync(1000);
    expect(row()).toMatchObject({ loggingIn: false, authorizeUrl: undefined, status: 'unauthenticated' });
    expect(providerAuth).toHaveBeenCalledOnce();
    expect(app.refreshAiAccess).toHaveBeenCalledOnce();
  });

  it('откладывает проверку аккаунта до первого успешного снимка входов', async () => {
    activeLogins.mockRejectedValueOnce(new Error('Временный отказ чтения'));
    providerAuth.mockResolvedValue({ status: 'authenticated' });
    render();
    await settle();
    expect(row().status).toBe('checking');
    await row().onLogin();
    expect(loginProvider).not.toHaveBeenCalled();
    expect(providerAuth).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    expect(row().status).toBe('authenticated');
    expect(providerBalance).toHaveBeenCalledWith(provider);
  });

  it('ответ снимка после ухода не запускает проверку и не оставляет таймер', async () => {
    const read = deferred<Record<string, string>>();
    activeLogins.mockReturnValueOnce(read.promise);
    render();
    await settle();
    harness.unmount();
    read.resolve({ [provider]: url });
    await settle();
    expect(unsubscribe).toHaveBeenCalledOnce();
    expect(providerAuth).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('итог отмены виден после возврата, когда первый экземпляр страницы уже ушёл', async () => {
    const result = deferred<{ ok: boolean; message: string }>();
    loginProvider.mockReturnValueOnce(result.promise);
    render();
    await settle();
    const login = row().onLogin();
    expect(loginProvider).toHaveBeenCalledExactlyOnceWith(provider);
    harness.unmount();
    harness = new HookHarness();
    activeLogins.mockResolvedValueOnce({ [provider]: url });
    render();
    await settle();
    expect(row()).toMatchObject({ loggingIn: true, authorizeUrl: url });
    row().onCancel?.();
    const message = 'Ожидание остановлено пользователем.';
    result.resolve({ ok: false, message });
    await login;
    expect(app.notify).toHaveBeenCalledExactlyOnceWith(message, 'error');
    expect(cancelLogin).toHaveBeenCalledExactlyOnceWith(provider);
    expect(loginProvider).toHaveBeenCalledOnce();
    expect(providerAuth).toHaveBeenCalledOnce();
    expect(providerBalance).not.toHaveBeenCalled();
    expect(app.refreshAiAccess).toHaveBeenCalledOnce();
  });

  it('двойное нажатие открывает один вход, затем перечитывает статус, доступ и остаток', async () => {
    const result = deferred<{ ok: boolean; message: string }>();
    const balance = { credits: 0, checkedAt: '2026-10-25T10:00:00Z' };
    providerBalance.mockResolvedValue(balance);
    loginProvider.mockReturnValueOnce(result.promise);
    render();
    await settle();
    const login = row();
    expect(login.status).toBe('unauthenticated');
    expect(providerBalance).not.toHaveBeenCalled();
    const first = login.onLogin();
    const second = login.onLogin();
    expect(loginProvider).toHaveBeenCalledExactlyOnceWith(provider);
    expect(row().loggingIn).toBe(true);
    expect(app.notify).not.toHaveBeenCalled();
    providerAuth.mockResolvedValue({ status: 'authenticated' });
    const message = 'Проверка завершена.';
    result.resolve({ ok: true, message });
    await Promise.all([first, second]);
    await settle();
    expect(app.notify).toHaveBeenCalledExactlyOnceWith(message, 'success');
    expect(row()).toMatchObject({ loggingIn: false, status: 'authenticated', balance });
    expect(providerAuth.mock.calls).toEqual([[provider], [provider]]);
    expect(providerBalance).toHaveBeenCalledExactlyOnceWith(provider);
    expect(app.refreshAiAccess).toHaveBeenCalledOnce();
    expect(cancelLogin).not.toHaveBeenCalled();
  });

  it('после смены аккаунта не показывает прежний остаток, пока сервис отвечает на новый запрос', async () => {
    const next = deferred<ProviderBalance | null>();
    const previous = { credits: 50, checkedAt: '2026-10-25T10:00:00Z' };
    const current = { credits: 7, checkedAt: '2026-10-25T10:01:00Z' };
    providerAuth.mockResolvedValue({ status: 'authenticated' });
    providerBalance.mockResolvedValueOnce(previous).mockReturnValueOnce(next.promise);
    render();
    await settle();
    expect(row().balance).toEqual(previous);
    await row().onLogin();
    await settle();
    expect(row().status).toBe('authenticated');
    expect(row().balance).toBeUndefined();
    next.resolve(current);
    await settle();
    expect(row().balance).toEqual(current);
  });

  it('после ошибки проверки повторяет только диагностику и не возвращает поздний остаток', async () => {
    const old = deferred<ProviderBalance | null>();
    providerAuth.mockResolvedValue({ status: 'authenticated' });
    providerBalance.mockReturnValueOnce(old.promise);
    render();
    await settle();
    expect(providerBalance).toHaveBeenCalledExactlyOnceWith(provider);
    const reason = 'Диагностика недоступна';
    providerAuth.mockRejectedValueOnce(reason);
    const retry = row().onCheck!;
    await Promise.all([retry(), retry()]);
    expect(row()).toMatchObject({ status: 'unknown', message: environmentTexts.authCheckFailed(reason) });
    expect(providerAuth).toHaveBeenCalledTimes(2);
    old.resolve({ credits: 50, checkedAt: '2026-10-25T10:00:00Z' });
    await settle();
    expect(row().balance).toBeUndefined();
    expect(providerBalance).toHaveBeenCalledOnce();
    await row().onCheck!();
    expect(row().status).toBe('authenticated');
    expect(providerBalance).toHaveBeenCalledTimes(2);
    expect(loginProvider).not.toHaveBeenCalled();
  });
});
