/** Локальные родители диагностики меняют только props: программы, аккаунты и сеть не вызываются. */
import { useEffect, useRef, useState } from 'react';
import { Alert, List, Stack } from '@mui/material';
import FactCheckIcon from '@mui/icons-material/FactCheck';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import type { EnvironmentCheck, ProviderBalance } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { environmentTexts } from '@shared/texts/environment';
import { providerTexts } from '@shared/texts/providers';
import { formatDateTime } from '../format';
import { ActionButton } from '../components/ActionButton';
import { EnvironmentCheckRow, type ProviderAuthStatus, type ProviderLogin } from '../pages/EnvironmentPage/components/EnvironmentCheckRow';
import { EnvironmentDiagnostics } from '../pages/EnvironmentPage/components/EnvironmentDiagnostics';

export const STORY_BALANCE = { credits: 1250, checkedAt: '2026-11-22T10:15:30.000Z' };
// Поиск по тексту нормализует неразрывный пробел между разрядами.
export const STORY_BALANCE_TEXT = environmentTexts
  .balance({ credits: STORY_BALANCE.credits, checkedAt: formatDateTime(STORY_BALANCE.checkedAt) })
  .replaceAll('\u00a0', ' ');
export const ENVIRONMENT_STORY_PROVIDER = 'story-media-provider';
export const ENVIRONMENT_STORY_LOGIN_URL = 'https://provider.example.invalid/authorize?session=storybook';
export const ENVIRONMENT_STORY_LONG_PATH =
  'D:\\Рабочие материалы музыкального клипа\\Отдельно установленные ресурсы и локальные модели\\Подготовка производства и дополнительных материалов\\vocal-model';

export function environmentCheck(overrides: Partial<EnvironmentCheck> = {}): EnvironmentCheck {
  return {
    id: 'story-provider-client',
    label: 'Клиент провайдера изображений',
    ok: true,
    detail: providerTexts.bundledClient,
    hint: 'Клиент встроен в приложение; если проверка не проходит, переустановите приложение.',
    productionOnly: false,
    bundled: true,
    status: 'done',
    elapsedMs: 428,
    ...overrides
  };
}

/** Строка необязательной внешней программы Git или Git LFS в форме, которую отдаёт проверка среды Go. */
export function environmentExternalCheck(id: 'git' | 'git-lfs', overrides: Partial<EnvironmentCheck> = {}): EnvironmentCheck {
  const lfs = id === 'git-lfs';
  return environmentCheck({
    id,
    label: lfs ? environmentTexts.gitLfsLabel : environmentTexts.gitLabel,
    detail: lfs ? 'git-lfs/3.4.1 (GitHub; linux amd64; go 1.22.2)' : 'git version 2.43.0',
    hint: lfs ? environmentTexts.gitLfsHint : environmentTexts.gitHint,
    bundled: false,
    external: true,
    productionOnly: true,
    elapsedMs: 12,
    ...overrides
  });
}

/** Необязательные зависимости не мешают успешному итогу основных ресурсов: Git есть, Git LFS не установлен. */
export function environmentChecks(): EnvironmentCheck[] {
  return [
    environmentCheck(),
    environmentCheck({ id: 'ffmpeg', label: 'Встроенный FFmpeg', detail: 'FFmpeg 7.1 · resources/media/ffmpeg', productionOnly: true, elapsedMs: 97 }),
    environmentExternalCheck('git'),
    environmentExternalCheck('git-lfs', { ok: false, detail: environmentTexts.gitLfsMissing, elapsedMs: 18 })
  ];
}

export function environmentProviderCheck(overrides: Partial<EnvironmentCheck> = {}): EnvironmentCheck {
  return environmentCheck({
    id: ENVIRONMENT_STORY_PROVIDER,
    label: 'Демонстрационный провайдер изображений',
    detail: 'Клиент провайдера доступен в поставке.',
    loginProvider: ENVIRONMENT_STORY_PROVIDER,
    ...overrides
  });
}

interface EnvironmentProviderStoryProps {
  initialStatus?: ProviderAuthStatus;
  initialWaiting?: boolean;
  offline?: boolean;
  failCheckOnce?: boolean;
  checkStatus?: EnvironmentCheck['status'];
  checkOk?: boolean;
  allowCompletion?: boolean;
  /** Остаток кредитов; показывается только при выполненном входе. */
  balance?: ProviderBalance | null;
}

export function EnvironmentProviderStory({
  initialStatus = 'unauthenticated',
  initialWaiting = false,
  offline = false,
  failCheckOnce = false,
  checkStatus = 'done',
  checkOk = true,
  allowCompletion = false,
  balance
}: EnvironmentProviderStoryProps) {
  const [status, setStatus] = useState(initialStatus);
  const [waiting, setWaiting] = useState(initialWaiting);
  const [message, setMessage] = useState<string | undefined>(
    initialStatus === 'unknown' ? 'Проверка аккаунта не ответила. Повторите проверку входа.' : undefined
  );
  const [notice, setNotice] = useState<string | null>(null);
  const failed = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current !== null) clearTimeout(timer.current);
    },
    []
  );

  const checkLogin = (): Promise<void> => {
    if (offline || timer.current !== null) return Promise.resolve();
    setStatus('checking');
    setNotice(null);
    // Таймер имитирует отдельный ответ проверки и уничтожается вместе с историей.
    timer.current = setTimeout(() => {
      timer.current = null;
      if (failCheckOnce && !failed.current) {
        failed.current = true;
        setStatus('unknown');
        setMessage('Не удалось проверить вход: демонстрационный ответ недоступен. Повторите проверку.');
      } else {
        setStatus('authenticated');
        setMessage(undefined);
      }
    }, 650);
    return Promise.resolve();
  };
  const login: ProviderLogin = {
    status,
    message,
    loggingIn: waiting,
    offline,
    authorizeUrl: waiting ? ENVIRONMENT_STORY_LOGIN_URL : undefined,
    onLogin: async () => {
      if (offline || waiting) return;
      setNotice(null);
      setWaiting(true);
    },
    onCheck: checkLogin,
    balance,
    onCancel: () => {
      setWaiting(false);
      setStatus('unauthenticated');
      setNotice('Вход отменён. Демонстрационный аккаунт не подключён.');
    }
  };
  return (
    <Stack spacing={2}>
      <List disablePadding>
        <EnvironmentCheckRow
          check={environmentProviderCheck({
            status: checkStatus,
            ok: checkOk,
            detail: checkOk ? 'Клиент провайдера доступен в поставке.' : 'Клиент провайдера недоступен.'
          })}
          category="core"
          logins={{ [ENVIRONMENT_STORY_PROVIDER]: login }}
        />
      </List>
      {notice && <Alert severity="info">{notice}</Alert>}
      {allowCompletion && waiting && (
        <ActionButton
          startIcon={<CheckCircleOutlineIcon />}
          onClick={() => {
            setWaiting(false);
            setStatus('authenticated');
            setNotice('Подтверждение получено только локальной моделью.');
          }}
        >
          Подтвердить вход в модели
        </ActionButton>
      )}
    </Stack>
  );
}

interface EnvironmentDiagnosticsStoryProps {
  failFirst?: boolean;
}

export function EnvironmentDiagnosticsStory({ failFirst = false }: EnvironmentDiagnosticsStoryProps) {
  const [checks, setChecks] = useState<EnvironmentCheck[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const failed = useRef(false);
  const timers = useRef<ReturnType<typeof setTimeout>[]>([]);
  useEffect(() => () => timers.current.forEach(clearTimeout), []);
  const run = (): void => {
    if (loading) return;
    setLoading(true);
    setError(null);
    setChecks(environmentChecks().map((check) => ({ ...check, ok: false, status: 'pending' })));
    timers.current.push(
      setTimeout(() => setChecks(environmentChecks().map((check, index) => ({ ...check, status: index === 0 ? 'running' : 'pending' }))), 250)
    );
    timers.current.push(
      setTimeout(() => {
        setLoading(false);
        if (failFirst && !failed.current) {
          failed.current = true;
          // При обрыве остаются только завершённые строки, как в родителе рабочей страницы.
          setChecks([environmentCheck()]);
          setError('Демонстрационный worker завершился без ответа');
        } else {
          setChecks(environmentChecks());
        }
      }, 1000)
    );
  };
  return (
    <Stack spacing={2}>
      <ActionButton variant="contained" startIcon={<FactCheckIcon />} disabled={loading} disabledReason={commonTexts.waitForCheck} onClick={run}>
        {loading ? commonTexts.checking : commonTexts.check}
      </ActionButton>
      <EnvironmentDiagnostics checks={checks} loading={loading} error={error} />
    </Stack>
  );
}
