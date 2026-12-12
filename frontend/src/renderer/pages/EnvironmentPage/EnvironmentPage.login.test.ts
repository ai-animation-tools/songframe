/** Страница восстанавливает вход из локального снимка API, без CLI, браузера и сети. */
import type * as React from 'react';
import type { EnvironmentCheck } from '@shared/types';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HookHarness, deferred, settle } from '../../testing/hookHarness';
import { EnvironmentPage } from './EnvironmentPage';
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

describe('«Окружение» после возврата к входу', () => {
  const activeLogins = vi.fn<() => Promise<Record<string, string>>>();
  const checkEnvironment = vi.fn(async () => [check]);
  const providerAuth = vi.fn<(id: string) => Promise<{ status: 'authenticated' | 'unauthenticated' }>>();
  const providerBalance = vi.fn(async () => null);
  const loginProvider = vi.fn<(id: string) => Promise<{ ok: boolean; message: string }>>();
  const cancelLogin = vi.fn(async () => undefined);
  const unsubscribe = vi.fn();
  const onLoginUrl = vi.fn(() => unsubscribe);
  let harness: HookHarness;
  const render = () => harness.render(EnvironmentPage);

  /** Строка строится настоящей страницей. В тесте читаем её props без монтирования MUI. */
  function row(): ProviderLogin {
    const root = render() as React.ReactElement<{ children: React.ReactElement<{ logins?: Record<string, ProviderLogin> }>[] }>;
    return root.props.children.find((child) => child?.props?.logins)?.props.logins?.[provider] as ProviderLogin;
  }

  beforeEach(() => {
    harness = new HookHarness();
    vi.useFakeTimers();
    vi.clearAllMocks();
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
    harness.unmount();
    harness = new HookHarness();
    activeLogins.mockResolvedValueOnce({ [provider]: url });
    render();
    await settle();
    row().onCancel?.();
    result.resolve({ ok: false, message: 'Вход отменён.' });
    await login;
    expect(app.notify).toHaveBeenCalledWith('Вход отменён.', 'error');
    expect(cancelLogin).toHaveBeenCalledWith(provider);
  });
});
