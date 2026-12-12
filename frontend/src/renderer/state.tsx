/**
 * Состояние приложения в рендерере: комплекс, текущий проект и его статус, уведомления.
 *
 * - отказ первого app.state показывает экран ошибки с повтором вместо бесконечной загрузки;
 * - onReady сообщает Go о готовности окна после первого успешного app.state (smoke-проверка).
 */

import { type ReactElement, createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Alert, AlertTitle, Box, Button, Snackbar } from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import { shellTexts } from '@shared/texts/shell';
import { LinkedText } from './components/LinkedText';
import { CRASH_NOTICE } from './diagnostics';
import type { AppState, ProjectStatus } from '@shared/types';
import type { AgentSettings } from '@shared/agents';
import type { AiAccess } from '@shared/ai-access';
import { offlineAccess, useOnline } from './network';
import { agentFinishedNotice, agentOwnerShowsResult, finishedNotice, newFinishedResult, ownerShowsResult, routeOf } from './hooks/backgroundJobs';

type Severity = 'success' | 'info' | 'warning' | 'error';

export interface AppContextValue {
  state: AppState | null;
  status: ProjectStatus | null;
  loading: boolean;
  /** Без сети содержит причину «Нет подключения к сети» для всех исполнителей. */
  aiAccess: AiAccess | null;
  /** Компьютер подключён к сети; без неё сетевые действия заблокированы. */
  online: boolean;
  refreshAiAccess(): Promise<void>;
  /** Немедленно блокирует AI-действия перед сохранением новых настроек. */
  invalidateAiAccess(): void;
  agentProvider: AgentSettings['provider'] | null;
  setAgentProvider(provider: AgentSettings['provider'] | null): void;
  refresh(): Promise<void>;
  /** Перечитывает только статус текущего проекта: он вычисляется из файлов, которые меняют страницы, задания и внешние программы. */
  refreshStatus(): Promise<void>;
  openProject(path: string): Promise<ProjectStatus>;
  closeProject(): Promise<void>;
  /** persist: сообщение не закрывается само и по клику мимо, только крестиком. */
  notify(message: string, severity?: Severity, options?: { persist?: boolean }): void;
  /** Текст ошибки вызова для пользователя без технического префикса вызова. */
  describeError(error: unknown): string;
}

const AppContext = createContext<AppContextValue | null>(null);

/** Управляемое значение для изолированных компонентов: без вызовов Go, опроса заданий и работы с проектом. */
export function AppValueProvider({ value, children }: { value: AppContextValue; children: ReactNode }): ReactElement {
  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
}

export function describeError(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  return message.replace(/^Error invoking remote method '[^']+': (Error: )?/, '');
}

export function AppProvider({ children, onReady }: { children: ReactNode; onReady?: () => Promise<void> }): ReactElement {
  const [state, setState] = useState<AppState | null>(null);
  const [status, setStatus] = useState<ProjectStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [agentProvider, updateAgentProvider] = useState<AgentSettings['provider'] | null>(null);
  const [aiAccess, setAiAccess] = useState<AiAccess | null>(null);
  const scope = useRef(0);
  const currentPath = useRef<string | null>(null);
  const statusOrder = useRef({ issued: 0, applied: 0 });
  const [toast, setToast] = useState<{ message: string; severity: Severity; persist?: boolean } | null>(null);
  const [startupError, setStartupError] = useState<string | null>(null);
  const [startupRetried, setStartupRetried] = useState(false);
  const [previousCrash, setPreviousCrash] = useState(false);
  const crashNoticeRequest = useRef<Promise<void> | null>(null);
  const readySent = useRef(false);

  const notify = useCallback(
    (message: string, severity: Severity = 'info', options: { persist?: boolean } = {}) => setToast({ message, severity, persist: options.persist }),
    []
  );
  const online = useOnline();

  // Успешный ответ, включая null, потребляет одноразовое уведомление Go. Отказ оставляет чтение доступным.
  const readCrashNotice = useCallback((recovering = false) => {
    crashNoticeRequest.current ??= window.api.diagnostics
      .crashNotice()
      .then(async (notice) => {
        // Таймаут renderer не отменяет вызов Go. Если первый ответ потерялся после
        // потребления уведомления, при восстановлении сведения ещё доступны для журнала.
        const info = recovering && notice === null ? await window.api.diagnostics.previousSession() : notice;
        setPreviousCrash(info?.crashed === true);
      })
      .catch(() => {
        crashNoticeRequest.current = null;
      });
    return crashNoticeRequest.current;
  }, []);
  useEffect(() => {
    void readCrashNotice();
  }, [readCrashNotice]);
  const profileReady = state !== null;
  useEffect(() => {
    if (!startupRetried || !profileReady) return;
    let active = true;
    // Восстановление профиля может обогнать первоначальный ответ. Ждём его, чтобы не потребить предупреждение дважды.
    void Promise.resolve(crashNoticeRequest.current).then(() => {
      if (active) void readCrashNotice(true);
    });
    return () => {
      active = false;
    };
  }, [startupRetried, profileReady, readCrashNotice]);
  useEffect(() => {
    // Раннее успешное чтение запоминается. Показываем предупреждение после выхода из экрана восстановления.
    if (profileReady && previousCrash) notify(CRASH_NOTICE, 'warning', { persist: true });
  }, [profileReady, previousCrash, notify]);

  const refreshStatus = useCallback(async () => {
    const path = currentPath.current;
    if (!path) return;
    const current = scope.current;
    const request = ++statusOrder.current.issued;
    try {
      const next = await window.api.projects.status(path);
      if (scope.current === current && currentPath.current === path && request > statusOrder.current.applied) {
        statusOrder.current.applied = request;
        setStatus(next);
      }
    } catch {
      // Статус шапки вторичен: ошибку чтения покажет страница, которая работает с этими файлами.
    }
  }, []);

  // Пользователь мог поменять файлы проекта вне приложения: при возврате в окно статус пересчитывается.
  useEffect(() => {
    const onFocus = (): void => void refreshStatus();
    window.addEventListener('focus', onFocus);
    return () => window.removeEventListener('focus', onFocus);
  }, [refreshStatus]);

  // Задания выполняются в Go и переживают уход со страницы: об итоге сообщаем и там, где пользователь сейчас.
  useEffect(() => {
    const knownJobs = new Map<string, string>();
    const knownAgents = new Map<string, string>();
    const observerStartedAt = Date.now();
    let active = true;
    let polling = false;
    const handle = setInterval(async () => {
      if (polling) return;
      polling = true;
      try {
        const [toolsResult, agentsResult] = await Promise.allSettled([window.api.jobs.list(), window.api.agents.list()]);
        if (!active) return;
        // Отказ одного канала не освобождает ещё идущий запрос другого. Успешный
        // снимок обрабатывается независимо, пропущенная история остаётся для повтора.
        const jobs = toolsResult.status === 'fulfilled' ? toolsResult.value : [];
        const agentJobs = agentsResult.status === 'fulfilled' ? agentsResult.value : [];
        const route = routeOf(window.location.hash);
        // В том числе короткое задание меняет файлы между опросами. Пропущенный снимок
        // списка не стирает уже замеченный итог и не создаёт повторного уведомления.
        const finishedJobs = jobs.filter((job) => newFinishedResult(job, knownJobs.get(job.id), observerStartedAt));
        const finishedAgents = agentJobs.filter((job) => newFinishedResult(job, knownAgents.get(job.id), observerStartedAt));
        if (finishedJobs.length || finishedAgents.length) void refreshStatus();
        for (const job of finishedJobs) {
          if (ownerShowsResult(job, route, currentPath.current)) continue;
          const notice = finishedNotice(job);
          notify(notice.message, notice.severity);
        }
        for (const job of finishedAgents) {
          if (agentOwnerShowsResult(job, route, currentPath.current)) continue;
          const notice = agentFinishedNotice(job);
          notify(notice.message, notice.severity);
        }
        for (const job of jobs) knownJobs.set(job.id, job.status);
        for (const job of agentJobs) knownAgents.set(job.id, job.status);
      } catch {
        // Следующий опрос восстанавливает наблюдение без повторного запуска действия.
      } finally {
        polling = false;
      }
    }, 3000);
    return () => {
      active = false;
      clearInterval(handle);
    };
  }, [notify, refreshStatus]);

  const invalidateAiAccess = useCallback(() => {
    scope.current += 1;
    setAiAccess(null);
  }, []);

  const refresh = useCallback(async () => {
    invalidateAiAccess();
    const current = scope.current;
    const [next, agent] = await Promise.all([window.api.app.state(), window.api.agents.getSettings()]);
    if (current !== scope.current) return;
    const request = ++statusOrder.current.issued;
    const nextStatus = next.current ? await window.api.projects.status(next.current) : null;
    if (current !== scope.current) return;
    // У статуса общий порядок применения. При смене проекта берём его собственный
    // снимок, даже если опрос прежнего проекта начался позже чтения нового.
    if (currentPath.current !== next.current || request > statusOrder.current.applied) {
      statusOrder.current.applied = request;
      setStatus(nextStatus);
    }
    // Локальный просмотр появляется до проверки CLI и входа; AI-действия пока остаются заблокированы.
    currentPath.current = next.current;
    setState(next);
    updateAgentProvider(agent?.provider ?? null);
    setLoading(false);
    setStartupError(null);
    try {
      const access = await window.api.ai.access(next.current);
      // Ответ старой проверки не может разрешить ИИ после смены проекта или настроек.
      if (current === scope.current) setAiAccess(access);
    } catch (error) {
      // Сбой диагностики блокирует только ИИ, сохраняя просмотр и редактирование проекта.
      if (current === scope.current) notify(describeError(error), 'error');
    }
  }, [invalidateAiAccess, notify]);

  // Проверка читает сохранённые настройки заново, поэтому одинаковый provider с новым путём CLI тоже обновляет доступность.
  const setAgentProvider = useCallback(
    (provider: AgentSettings['provider'] | null) => {
      updateAgentProvider(provider);
      void refresh().catch((error) => notify(describeError(error), 'error'));
    },
    [refresh, notify]
  );

  // Первый отказ app.state оставлял бы бесконечную загрузку: без снимка приложения показываем причину и повтор.
  const start = useCallback(() => {
    refresh().catch((error) => {
      setLoading(false);
      if (currentPath.current === null) setStartupError(describeError(error));
      notify(describeError(error), 'error');
    });
  }, [refresh, notify]);
  useEffect(start, [start]);

  // Готовность окна подтверждается один раз после commit первого снимка app.state: smoke Go ждёт этого вызова.
  useEffect(() => {
    if (!state || readySent.current || !onReady) return;
    readySent.current = true;
    void onReady().catch((error: unknown) => notify(describeError(error), 'error'));
  }, [state, onReady, notify]);

  const openProject = useCallback(
    async (path: string) => {
      invalidateAiAccess();
      const current = scope.current;
      let next: ProjectStatus;
      try {
        next = await window.api.projects.open(path);
      } catch (error) {
        // Отказ выбора не закрывает прежний проект: перечитываем его доступность тем же путём,
        // что после успеха. Поздний отказ не вмешивается в более новый выбор или настройки.
        if (current === scope.current) await refresh().catch(() => undefined);
        throw error;
      }
      await refresh();
      return next;
    },
    [refresh, invalidateAiAccess]
  );

  const closeProject = useCallback(async () => {
    invalidateAiAccess();
    const current = scope.current;
    try {
      await window.api.projects.close();
    } catch (error) {
      // Ошибка закрытия тоже оставляет фактический выбор у Go; сбой повторного чтения
      // сохраняет блокировку AI и не подменяет исходную причину отказа.
      if (current === scope.current) await refresh().catch(() => undefined);
      throw error;
    }
    await refresh();
  }, [refresh, invalidateAiAccess]);

  const value = useMemo<AppContextValue>(
    () => ({
      state,
      status,
      loading,
      aiAccess: online ? aiAccess : offlineAccess(aiAccess),
      online,
      refreshAiAccess: refresh,
      invalidateAiAccess,
      agentProvider,
      setAgentProvider,
      refresh,
      refreshStatus,
      openProject,
      closeProject,
      notify,
      describeError
    }),
    [state, status, loading, aiAccess, online, agentProvider, setAgentProvider, invalidateAiAccess, refresh, refreshStatus, openProject, closeProject, notify]
  );

  // Проверки доступности, сделанные без сети, устарели: после восстановления связи повторяем их.
  const wasOnline = useRef(online);
  useEffect(() => {
    if (online && !wasOnline.current) void refresh().catch(() => {});
    wasOnline.current = online;
  }, [online, refresh]);

  return (
    <AppContext.Provider value={value}>
      {startupError && !state ? (
        <Box sx={{ p: 3 }}>
          <Alert severity="error">
            <AlertTitle>{shellTexts.startupError}</AlertTitle>
            {startupError}
            <Box sx={{ mt: 2 }}>
              <Button
                variant="outlined"
                startIcon={<RefreshIcon />}
                onClick={() => {
                  setStartupError(null);
                  setLoading(true);
                  setStartupRetried(true);
                  start();
                }}
              >
                {shellTexts.retry}
              </Button>
            </Box>
          </Alert>
        </Box>
      ) : (
        children
      )}
      <Snackbar
        open={!!toast}
        autoHideDuration={toast?.persist ? null : toast?.severity === 'error' ? 8000 : 3500}
        onClose={(_, reason) => {
          // Ошибку нельзя потерять случайным кликом по странице: она закрывается крестиком или по таймеру.
          if (reason === 'clickaway' && (toast?.severity === 'error' || toast?.persist)) return;
          setToast(null);
        }}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
      >
        <Alert severity={toast?.severity ?? 'info'} variant="filled" onClose={() => setToast(null)} sx={{ maxWidth: 640 }}>
          {/* Отсылки «на странице «…»» в уведомлении ведут к цели. */}
          <LinkedText text={toast?.message ?? ''} />
        </Alert>
      </Snackbar>
    </AppContext.Provider>
  );
}

/** Контекст приложения или null вне AppProvider: для общих элементов, которые рисуются и в статической разметке тестов. */
export function useOptionalApp(): AppContextValue | null {
  return useContext(AppContext);
}

export function useApp(): AppContextValue {
  const value = useContext(AppContext);
  // eslint-disable-next-line no-restricted-syntax -- Ошибка программного контракта hook; пользовательским сообщением интерфейса не является.
  if (!value) throw new Error('useApp вне AppProvider');
  return value;
}
