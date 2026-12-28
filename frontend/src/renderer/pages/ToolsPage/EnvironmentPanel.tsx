import { environmentTexts } from '@shared/texts/environment';
import { commonTexts } from '@shared/texts/common';
import { type ReactElement, useCallback, useEffect, useRef, useState } from 'react';
import { Alert, LinearProgress, List, Stack, Typography } from '@mui/material';
import FactCheckIcon from '@mui/icons-material/FactCheck';
import type { EnvironmentCheck, ProviderBalance } from '@shared/types';
import { useApp } from '../../state';
import { ApplicationResources, EnvironmentDiagnostics } from './components';
import { ActionButton } from '../../components/ActionButton';
import { EnvironmentCheckRow, type ProviderAuthStatus, type ProviderLogin } from './components/EnvironmentCheckRow';

/** Интервал чтения локального снимка входов, включая завершение во время навигации. */
const LOGIN_POLL_MS = 1000;

/** Обзор и диагностика пользуются одной проверкой и одним ожиданием входа. */
export function EnvironmentPanel({ tab }: { tab: 'overview' | 'components' | 'diagnostics' }): ReactElement | null {
  const hidden = tab === 'components';
  const { state, refreshAiAccess, notify, describeError, online } = useApp();
  const [checks, setChecks] = useState<EnvironmentCheck[] | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [elapsedMs, setElapsedMs] = useState<number | null>(null);
  // Состояние входа по id платного провайдера: строки и кнопки входа задают проверки среды (loginProvider).
  const [auth, setAuth] = useState<Record<string, { status: ProviderAuthStatus; message?: string }>>({});
  const [loggingIn, setLoggingIn] = useState<Record<string, boolean>>({});
  const [activeLogins, setActiveLogins] = useState<Record<string, string> | null>(null);
  // Остаток кредитов по id провайдера: запрашивается без блокировки страницы и только при выполненном входе.
  const [balances, setBalances] = useState<Record<string, ProviderBalance>>({});
  // Номер последнего запроса остатка: поздний ответ прежнего запроса не затирает свежий.
  const balanceRequest = useRef<Record<string, number>>({});
  const authInFlight = useRef(new Map<string, Promise<void>>());
  const loginInFlight = useRef(new Set<string>());
  const latestLogins = useRef<Record<string, string> | null>(null);
  const authWaitingForLogin = useRef(new Set<string>());
  const mounted = useRef(false);
  const initialCheckStarted = useRef(false);
  const inFlight = useRef<Promise<void> | null>(null);
  const lastChecks = useRef<EnvironmentCheck[] | null>(null);

  const refreshBalance = useCallback((provider: string, authenticated: boolean): void => {
    const request = (balanceRequest.current[provider] ?? 0) + 1;
    balanceRequest.current[provider] = request;
    const apply = (balance: ProviderBalance | null): void => {
      if (!mounted.current || balanceRequest.current[provider] !== request) return;
      setBalances((previous) => {
        const next = { ...previous };
        if (balance) next[provider] = balance;
        else delete next[provider];
        return next;
      });
    };
    // После смены аккаунта подтверждённый вход может появиться раньше ответа о новом остатке.
    apply(null);
    if (!authenticated) return;
    // Недоступный остаток не ошибка: строка просто не показывается.
    void Promise.resolve()
      .then(() => window.api.environment.providerBalance(provider))
      .then(apply, () => apply(null));
  }, []);

  const checkAuth = useCallback(
    (provider: string): Promise<void> => {
      if (!mounted.current) return Promise.resolve();
      const current = authInFlight.current.get(provider);
      if (current) return current;
      setAuth((previous) => ({ ...previous, [provider]: { status: 'checking' } }));
      // Проверяем вход через программу провайдера: неизвестный результат не означает выход из аккаунта.
      const pending = Promise.resolve()
        .then(() => window.api.environment.providerAuth(provider))
        .then((result) => {
          if (!mounted.current) return;
          setAuth((previous) => ({ ...previous, [provider]: { status: result.status, message: result.message } }));
          refreshBalance(provider, result.status === 'authenticated');
        })
        .catch((reason) => {
          if (!mounted.current) return;
          refreshBalance(provider, false);
          setAuth((previous) => ({ ...previous, [provider]: { status: 'unknown', message: environmentTexts.authCheckFailed(describeError(reason)) } }));
        })
        .finally(() => {
          authInFlight.current.delete(provider);
        });
      authInFlight.current.set(provider, pending);
      return pending;
    },
    [describeError, refreshBalance]
  );

  const load = useCallback((): Promise<void> => {
    if (!mounted.current) return Promise.resolve();
    if (inFlight.current) return inFlight.current;
    setBusy(true);
    setError(null);
    setElapsedMs(null);
    // До завершения проверки вход показывается как проверяемый; без запроса входа после неё он неизвестен.
    setAuth({});
    const started = performance.now();
    const progressChecks: EnvironmentCheck[] = [];
    let acceptingProgress = true;
    const authRequested = new Set<string>();
    const checkAuthWhenReady = (check: EnvironmentCheck): void => {
      const provider = check.loginProvider;
      if (!provider || authRequested.has(provider) || !check.ok || (check.status !== 'done' && check.status !== undefined)) return;
      authRequested.add(provider);
      // Диагностика аккаунта ждёт первый снимок ожиданий и окончание уже начатого входа.
      if (!latestLogins.current || Object.hasOwn(latestLogins.current, provider)) authWaitingForLogin.current.add(provider);
      else void checkAuth(provider);
    };
    const onProgress = (check: EnvironmentCheck): void => {
      if (!mounted.current || !acceptingProgress) return;
      const index = progressChecks.findIndex((item) => item.id === check.id);
      if (index < 0) progressChecks.push(check);
      else progressChecks[index] = check;
      setChecks([...progressChecks]);
      checkAuthWhenReady(check);
    };
    // Повторный эффект StrictMode использует тот же запрос; старые результаты остаются до первого события новой проверки.
    const pending = Promise.resolve()
      .then(() => window.api.environment.check(onProgress))
      .then((next) => {
        lastChecks.current = next;
        if (!mounted.current) return;
        setChecks(next);
        next.forEach(checkAuthWhenReady);
      })
      .catch((reason) => {
        if (!mounted.current) return;
        setError(describeError(reason));
        // При обрыве worker сохраняем готовые результаты, но не оставляем незавершённые строки с бесконечным spinner.
        if (progressChecks.length) setChecks(progressChecks.filter((check) => check.status === 'done' || check.status === undefined));
      })
      .finally(() => {
        acceptingProgress = false;
        inFlight.current = null;
        if (!mounted.current) return;
        setElapsedMs(performance.now() - started);
        setBusy(false);
      });
    inFlight.current = pending;
    return pending;
  }, [checkAuth, describeError]);

  useEffect(() => {
    mounted.current = true;
    // Прямой вход в установку не требует обращения к аккаунту. Возврат на обзор
    // не повторяет уже выполненную проверку и запрос остатка.
    if (!hidden && !initialCheckStarted.current) {
      initialCheckStarted.current = true;
      void load();
    }
    return () => {
      mounted.current = false;
    };
  }, [hidden, load]);

  // Итог повторной проверки виден в уведомлении, даже если строки результатов ниже экрана.
  const recheck = async (): Promise<void> => {
    lastChecks.current = null;
    await load();
    const next = lastChecks.current as EnvironmentCheck[] | null;
    if (!next || !mounted.current) return;
    const missing = next.filter((check) => !check.ok).map((check) => check.label);
    notify(missing.length ? environmentTexts.checksMissing(missing.join(', ')) : environmentTexts.allAvailable, missing.length ? 'warning' : 'success');
  };

  useEffect(() => {
    if (hidden) return;
    let active = true;
    let reading = false;
    let timer: ReturnType<typeof setTimeout>;
    // Событие ускоряет показ ссылки. Снимок Go восстанавливает её после навигации
    // и позволяет заметить завершение входа, даже если исходная страница размонтирована.
    const read = async (): Promise<void> => {
      if (!active || reading) return;
      clearTimeout(timer);
      reading = true;
      try {
        const next = await window.api.environment.activeLogins();
        if (!active) return;
        const finished = new Set(Object.keys(latestLogins.current ?? {}).filter((provider) => !Object.hasOwn(next, provider)));
        latestLogins.current = next;
        setActiveLogins(next);
        for (const provider of authWaitingForLogin.current) {
          if (Object.hasOwn(next, provider)) continue;
          authWaitingForLogin.current.delete(provider);
          if (!finished.has(provider)) void checkAuth(provider);
        }
        for (const provider of finished) {
          if (loginInFlight.current.has(provider)) continue;
          // Перечитываем аккаунт и общий доступ после прежнего запроса, если он ещё шёл.
          void Promise.resolve(authInFlight.current.get(provider))
            .then(async () => {
              if (!active) return;
              await checkAuth(provider);
              if (active) await refreshAiAccess();
            })
            .catch((reason: unknown) => {
              if (active) notify(describeError(reason), 'error');
            });
        }
      } catch {
        // Временный отказ не снимает ожидание и не запускает вход повторно.
      } finally {
        reading = false;
        if (active) timer = setTimeout(() => void read(), LOGIN_POLL_MS);
      }
    };
    const stop = window.api.environment.onLoginUrl(() => void read());
    void read();
    return () => {
      active = false;
      clearTimeout(timer);
      stop();
    };
  }, [hidden, checkAuth, describeError, notify, refreshAiAccess]);

  if (hidden) return null;

  const login = async (provider: string): Promise<void> => {
    if (!activeLogins || Object.hasOwn(activeLogins, provider) || loginInFlight.current.has(provider)) return;
    loginInFlight.current.add(provider);
    setLoggingIn((previous) => ({ ...previous, [provider]: true }));
    try {
      // Штатная программа провайдера открывает браузер сама; страница не получает и не сохраняет токены.
      const result = await window.api.environment.loginProvider(provider);
      notify(result.message, result.ok ? 'success' : 'error');
    } catch (reason) {
      notify(describeError(reason), 'error');
    } finally {
      loginInFlight.current.delete(provider);
      if (mounted.current) {
        setLoggingIn((previous) => ({ ...previous, [provider]: false }));
      }
      // После любой попытки входа заново узнаём текущий аккаунт, включая отмену и ошибку браузерного входа.
      await authInFlight.current.get(provider);
      await checkAuth(provider);
      // Доступность ИИ хранится во всём приложении: другие страницы сразу видят новый вход.
      await refreshAiAccess().catch((reason: unknown) => notify(describeError(reason), 'error'));
    }
  };

  const loginProviders = [...new Set((checks ?? []).flatMap((check) => (check.loginProvider ? [check.loginProvider] : [])))];
  const logins: Record<string, ProviderLogin> = Object.fromEntries(
    loginProviders.map((provider) => [
      provider,
      {
        status: activeLogins === null ? 'checking' : (auth[provider]?.status ?? (busy ? 'checking' : 'unknown')),
        message: auth[provider]?.message,
        loggingIn: loggingIn[provider] === true || (activeLogins !== null && Object.hasOwn(activeLogins, provider)),
        offline: !online,
        onLogin: () => login(provider),
        onCheck: () => checkAuth(provider),
        balance: balances[provider],
        authorizeUrl: activeLogins?.[provider],
        onCancel: () => void window.api.environment.cancelLogin(provider).catch((reason: unknown) => notify(describeError(reason), 'error'))
      }
    ])
  );
  const anyLoggingIn = Object.values(loggingIn).some(Boolean) || Object.keys(activeLogins ?? {}).length > 0;

  const problems = state?.problems?.map((problem) => (
    <Alert key={problem} severity="warning">
      {problem}
    </Alert>
  ));

  if (tab === 'overview') {
    return (
      <Stack spacing={2}>
        {problems}
        {busy && <LinearProgress aria-label={environmentTexts.checkingEnvironment} />}
        {error && <Alert severity="error">{checks?.length ? environmentTexts.checkInterrupted(error) : environmentTexts.checkFailed(error)}</Alert>}
        {!busy && !error && !checks?.length && <Alert severity="info">{environmentTexts.noResults}</Alert>}
        <ProviderOverview checks={checks} logins={logins} />
      </Stack>
    );
  }
  return (
    <Stack spacing={2}>
      {problems}
      <ApplicationResources state={state} />
      <Stack direction="row" spacing={2} alignItems="center" justifyContent="space-between">
        <Typography variant="body2" color="text.secondary">
          {elapsedMs !== null && environmentTexts.elapsed((elapsedMs / 1000).toLocaleString('ru-RU', { minimumFractionDigits: 1, maximumFractionDigits: 1 }))}
        </Typography>
        <ActionButton
          variant="contained"
          startIcon={<FactCheckIcon />}
          onClick={() => void recheck()}
          disabled={busy || anyLoggingIn}
          disabledReason={busy ? commonTexts.waitForCheck : environmentTexts.waitForLogin}
        >
          {busy ? commonTexts.checking : commonTexts.check}
        </ActionButton>
      </Stack>
      <EnvironmentDiagnostics checks={checks} loading={busy} error={error} />
    </Stack>
  );
}

/** В обзоре управляем аккаунтами. Технические строки клиентов и внешних программ остаются в диагностике. */
function ProviderOverview({ checks, logins }: { checks: EnvironmentCheck[] | null; logins: Record<string, ProviderLogin> }) {
  const providers = checks?.filter((check) => check.loginProvider);
  if (!providers?.length) return null;
  return (
    <List disablePadding sx={{ display: 'grid', gap: 2 }}>
      {providers.map((check) => (
        <EnvironmentCheckRow key={check.id} check={check} category="core" logins={logins} />
      ))}
    </List>
  );
}
