import { productionTexts } from '@shared/texts/production';
/** Получение по уже существующему ID не создаёт повторной платной отправки; без ID исход выясняет пользователь по истории генераций сервиса. */
import { useState, type ReactElement } from 'react';
import { Alert, Stack, Typography } from '@mui/material';
import DownloadIcon from '@mui/icons-material/Download';
import UploadFileIcon from '@mui/icons-material/UploadFile';
import BlockIcon from '@mui/icons-material/Block';
import RestoreIcon from '@mui/icons-material/Restore';
import { useApp } from '../../../state';
import { OFFLINE_MESSAGE } from '../../../network';
import { aiActionProblem } from '@shared/ai-access';
import { ExternalLink } from '../../../components/ExternalLink';
import { SlottedText } from '../../../components/SlottedText';
import { ActionButton } from '../../../components/ActionButton';
import { BUSY_REASON } from '../constants';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { mediaProviderInfo, normalizeMediaProvider, sameMediaProvider } from '@shared/media-providers';
import type { PackageView } from '@shared/types';
import { REQUEST_IN_FLIGHT } from '../planPath';

const RESUMABLE = [...REQUEST_IN_FLIGHT, 'download_failed', 'download_partial'];

export function PackageResume({
  pkg,
  busy,
  busyReason = BUSY_REASON,
  providerAvailable,
  onResume,
  onAttach,
  onNotCreated
}: {
  pkg: PackageView;
  busy: boolean;
  /** Почему busy блокирует действия: идёт операция. */
  busyReason?: string;
  providerAvailable: boolean;
  onResume(): void;
  /** Файлы результата, найденного пользователем в истории генераций сервиса. */
  onAttach(files: string[], partial: boolean): void;
  /** Генерации нет в истории сервиса: попытка снова ждёт подтверждения отправки. */
  onNotCreated(): void;
}): ReactElement | null {
  const [confirmNotCreated, setConfirmNotCreated] = useState(false);
  const [partial, setPartial] = useState<string[]>([]);
  const { online, aiAccess } = useApp();
  const request = pkg.request;
  // Решение уже принято: повторяет только незавершённый возврат, без поиска оригинала и отправки.
  if (request?.notCreatedRecovery)
    return (
      <Stack spacing={1} sx={{ mb: 2 }}>
        <Alert severity="warning">{productionTexts.packageResume.resetPending}</Alert>
        <ActionButton
          variant="contained"
          startIcon={<RestoreIcon />}
          disabled={busy}
          disabledReason={busyReason}
          onClick={onNotCreated}
          sx={{ alignSelf: 'start' }}
        >
          {productionTexts.packageResume.finishReset}
        </ActionButton>
      </Stack>
    );
  if (request?.attemptStatus === 'failed') return <Alert severity="error">{productionTexts.packageResume.orderFailed}</Alert>;
  if (
    !request ||
    (!RESUMABLE.includes(request.attemptStatus ?? '') &&
      // Получение оборвалось после скачивания (например, приложение закрыли): этап пакета не дошёл до вопроса о результате.
      !(request.attemptStatus === 'downloaded' && ['submitted', 'image_submitted'].includes(pkg.stage)))
  )
    return null;
  const kind = request.kind === 'image' ? 'image' : 'video';
  const provider = mediaProviderInfo(normalizeMediaProvider(request.provider), kind);
  const title = provider?.title ?? request.provider ?? productionTexts.packageResume.service;
  const history = provider?.generationHistory ?? productionTexts.packageResume.history({ title });
  // Доступность нового исполнителя не определяет вход в исходный сервис. Его проверит Go при получении.
  // После записи последнего оригинала остаётся локальная проверка и переход к приёмке.
  const local = request.attemptStatus === 'downloaded' && (request.manualResult || !!request.generationId);
  const unavailable = local
    ? null
    : online === false
      ? OFFLINE_MESSAGE
      : !providerAvailable
        ? productionTexts.packageResume.providerMissing({ title })
        : sameMediaProvider(request.provider, aiAccess?.[kind].provider)
          ? aiActionProblem(aiAccess, kind)
          : null;
  // Без ID задания продолжить получение нельзя: исход выясняет пользователь в истории генераций сервиса.
  const unknown = !request.generationId && !request.manualResult && ['submission_unknown', 'submitting'].includes(request.attemptStatus ?? '');
  const attach = async (): Promise<void> => {
    const files = await window.api.dialog.pickFiles({
      title: kind === 'image' ? productionTexts.packageResume.imageHistory : productionTexts.packageResume.videoHistory,
      filters: [
        kind === 'image'
          ? { name: productionTexts.packageResume.image, extensions: ['png', 'jpg', 'jpeg', 'webp'] }
          : { name: productionTexts.packageResume.video, extensions: ['mp4'] }
      ],
      multiple: true
    });
    if (!files.length) return;
    if (kind === 'image' && request.outputs && files.length < request.outputs) setPartial(files);
    else onAttach(files, false);
  };
  return (
    <Stack spacing={1} sx={{ mb: 2 }}>
      <Typography variant="body2">
        {kind === 'image' ? productionTexts.packageResume.receivingImage({ frameId: request.frameId }) : productionTexts.packageResume.receivingVideo}
        {request.provider ? ` · ${title}` : ''}
        {request.model ? ` · ${request.model}` : ''}
      </Typography>
      {unknown ? (
        <>
          <Alert severity="warning">
            {request.attachPending ? (
              productionTexts.packageResume.interrupted
            ) : (
              <>
                {' '}
                <SlottedText
                  text={productionTexts.packageResume.unknownDescription({ title, history: '{history}' })}
                  slots={{ history: provider?.generationHistoryUrl ? <ExternalLink href={provider.generationHistoryUrl}>{history}</ExternalLink> : history }}
                />
                <br />
                {productionTexts.packageResume.recoveryDescription}
              </>
            )}
          </Alert>
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            <ActionButton variant="contained" startIcon={<UploadFileIcon />} disabled={busy} disabledReason={busyReason} onClick={() => void attach()}>
              {productionTexts.packageResume.upload}
            </ActionButton>
            {!request.attachPending && (
              <ActionButton startIcon={<BlockIcon />} disabled={busy} disabledReason={busyReason} onClick={() => setConfirmNotCreated(true)}>
                {productionTexts.packageResume.notCreated}
              </ActionButton>
            )}
          </Stack>
          <ConfirmationDialog
            open={partial.length > 0}
            title={productionTexts.packageResume.partialTitle}
            confirmLabel={productionTexts.packageResume.partialConfirm}
            confirmIcon={<UploadFileIcon />}
            onClose={() => setPartial([])}
            onConfirm={() => {
              onAttach(partial, true);
              setPartial([]);
            }}
          >
            <Typography>{productionTexts.packageResume.partial({ count: partial.length, ordered: request.outputs ?? 0 })}</Typography>
          </ConfirmationDialog>
          <ConfirmationDialog
            open={confirmNotCreated}
            title={productionTexts.packageResume.notCreatedTitle}
            confirmLabel={productionTexts.packageResume.notCreatedConfirm}
            confirmIcon={<BlockIcon />}
            confirmColor="warning"
            onClose={() => setConfirmNotCreated(false)}
            onConfirm={() => {
              setConfirmNotCreated(false);
              onNotCreated();
            }}
          >
            <Typography variant="body2">{productionTexts.packageResume.notCreatedDescription({ title })}</Typography>
            <Alert severity="warning" sx={{ mt: 1 }}>
              {productionTexts.packageResume.duplicateWarning}
            </Alert>
          </ConfirmationDialog>
        </>
      ) : (
        <>
          <Typography variant="body2">{productionTexts.packageResume.saved(request.downloads.length)}</Typography>
          <ActionButton
            startIcon={<DownloadIcon />}
            sx={{ alignSelf: 'start' }}
            disabled={busy || !!unavailable}
            disabledReason={busy ? busyReason : unavailable}
            onClick={() => onResume()}
          >
            {productionTexts.packageResume.resume}
          </ActionButton>
        </>
      )}
    </Stack>
  );
}
