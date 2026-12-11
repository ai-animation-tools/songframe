/** Обновление по кнопке: renderer видит только состояние, адрес пакета и путь к файлу остаются в Go. */
import { useCallback, useEffect, useRef, useState, type ReactElement } from 'react';
import { Alert, LinearProgress, Paper, Stack, Typography } from '@mui/material';
import DownloadIcon from '@mui/icons-material/Download';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import InstallDesktopIcon from '@mui/icons-material/InstallDesktop';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import { commonTexts } from '@shared/texts/common';
import { updatesTexts } from '@shared/texts/updates';
import type { UpdateView } from '@shared/updates';
import { ActionButton } from '../../../components/ActionButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { useApp } from '../../../state';
import { ExternalLink } from '../../../components/ExternalLink';

type Action = 'check' | 'download' | 'install';

export function AppUpdates(): ReactElement {
  const { online } = useApp();
  const [view, setView] = useState<UpdateView | null>(null);
  const [running, setRunning] = useState<Action | null>(null);
  const [confirm, setConfirm] = useState(false);
  const lifetime = useRef({ active: false, readSequence: 0, actionSequence: 0 });

  /** Опрос читает только Go-состояние; старый снимок не заменяет результат завершившегося действия. */
  const read = useCallback(async () => {
    const scope = lifetime.current;
    const sequence = ++scope.readSequence;
    const next = await window.api.updates.view();
    if (scope.active && sequence === scope.readSequence) setView(next);
  }, []);
  useEffect(() => {
    const scope = { active: true, readSequence: 0, actionSequence: 0 };
    lifetime.current = scope;
    // Состояние живёт в Go: повторный вход восстанавливает и прогресс, и его дальнейшее наблюдение.
    void read().catch(() => undefined);
    return () => {
      scope.active = false;
    };
  }, [read]);

  const status = view?.status;
  const downloading = status === 'downloading' || running === 'download';
  useEffect(() => {
    if (!downloading) return;
    let cancelled = false;
    let polling = false;
    const update = async (): Promise<void> => {
      if (cancelled || polling) return;
      polling = true;
      try {
        await read();
      } catch {
        // Временный отказ чтения не завершает загрузку: следующий опрос восстановит состояние Go.
      } finally {
        polling = false;
      }
    };
    const timer = setInterval(() => void update(), 500);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [downloading, read]);

  async function run(action: Action): Promise<void> {
    const scope = lifetime.current;
    const sequence = ++scope.actionSequence;
    scope.readSequence++;
    setRunning(action);
    try {
      const next = await window.api.updates[action]();
      if (scope.active && sequence === scope.actionSequence) {
        // Ответ действия новее уже начатого polling; его поздний снимок больше не применяется.
        scope.readSequence++;
        setView(next);
      }
    } finally {
      if (scope.active && sequence === scope.actionSequence) setRunning(null);
    }
  }

  const canDownload = !!view?.version && (status === 'available' || (status === 'error' && running === null));
  const busyReason = running || downloading ? commonTexts.waitForCurrentOperation : null;
  const networkReason = online ? busyReason : updatesTexts.offline;
  const percent = Math.floor((view?.progress ?? 0) * 100);
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack spacing={1.5}>
        <Typography fontWeight={600}>{updatesTexts.title}</Typography>
        <Typography variant="body2" color="text.secondary">
          {updatesTexts.description}
        </Typography>
        {view && <Typography variant="body2">{updatesTexts.currentVersion({ version: view.currentVersion })}</Typography>}
        {view?.message && status !== 'downloading' && (
          <Alert severity={status === 'error' ? 'error' : status === 'current' ? 'success' : 'info'}>{view.message}</Alert>
        )}
        {view?.releaseUrl && status !== 'current' && (
          <ExternalLink href={view.releaseUrl} sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, alignSelf: 'flex-start' }}>
            {updatesTexts.releaseNotes}
            <OpenInNewIcon fontSize="inherit" aria-hidden="true" />
          </ExternalLink>
        )}
        {downloading && (
          <Stack spacing={0.5}>
            <LinearProgress variant="determinate" value={percent} aria-label={updatesTexts.downloading} />
            <Typography variant="body2" color="text.secondary" role="status">
              {updatesTexts.progress({ percent })}
            </Typography>
          </Stack>
        )}
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
          <ActionButton
            variant={canDownload || status === 'ready' ? 'text' : 'contained'}
            startIcon={<RefreshIcon />}
            onClick={() => void run('check')}
            disabled={!online || !!running || downloading}
            disabledReason={networkReason}
          >
            {running === 'check' ? updatesTexts.checking : updatesTexts.check}
          </ActionButton>
          {(canDownload || downloading) && (
            <ActionButton
              variant="contained"
              startIcon={<DownloadIcon />}
              onClick={() => void run('download')}
              disabled={!online || !!running || downloading}
              disabledReason={networkReason}
            >
              {downloading ? updatesTexts.downloading : updatesTexts.download}
            </ActionButton>
          )}
          {status === 'ready' && (
            <ActionButton
              variant="contained"
              startIcon={view?.installable ? <InstallDesktopIcon /> : <FolderOpenIcon />}
              onClick={() => (view?.installable ? setConfirm(true) : void run('install'))}
              disabled={!!running}
              disabledReason={busyReason}
            >
              {view?.installable ? updatesTexts.install : updatesTexts.reveal}
            </ActionButton>
          )}
        </Stack>
      </Stack>
      <ConfirmationDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        title={updatesTexts.confirmTitle}
        onConfirm={() => {
          setConfirm(false);
          void run('install');
        }}
        confirmLabel={updatesTexts.install}
        confirmIcon={<InstallDesktopIcon />}
      >
        <Typography variant="body2">{updatesTexts.confirmText({ version: view?.version ?? '' })}</Typography>
      </ConfirmationDialog>
    </Paper>
  );
}
