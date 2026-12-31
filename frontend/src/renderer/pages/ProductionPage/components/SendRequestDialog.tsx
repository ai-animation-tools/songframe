import { productionTexts } from '@shared/texts/production';
import CheckIcon from '@mui/icons-material/Check';
import RefreshIcon from '@mui/icons-material/Refresh';
/** Общее подтверждение платной отправки с замороженным промптом, входами и хешем запроса. */
import { useEffect, useRef, useState, type ReactElement } from 'react';
import { Alert, Stack, Typography } from '@mui/material';
import SendIcon from '@mui/icons-material/Send';
import { canAgreeToUnknownCost, priceAllowsGeneration, priceNotice } from '@shared/generation-consent';
import { mediaProviderInfo, normalizeMediaProvider } from '@shared/media-providers';
import { aiActionProblem } from '@shared/ai-access';
import type { PackageView } from '@shared/types';
import { RequestInputs } from './RequestInputs';
import { useApp } from '../../../state';
import { useRequestQuote } from '../useRequestQuote';
import { RequestModelSelection } from './RequestModelSelection';
import { RequestParameters } from '../../../components/RequestParameters';
import { DraftSource } from './DraftSource';
import { RequestPrompt } from './RequestPrompt';
import { RequestLookChecks } from './RequestLookChecks';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { SheetPreview } from './SheetPreview';
import { SheetNotes } from './ReferenceSheet';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { ActionButton } from '../../../components/ActionButton';
import { BUSY_REASON } from '../constants';

export function SendRequestDialog({
  project,
  pkg,
  busy,
  onClose,
  onConfirm
}: {
  project: string;
  pkg: PackageView | null;
  busy: boolean;
  onClose(): void;
  onConfirm(quoteToken?: string, unknownCostConsentToken?: string): Promise<void>;
}): ReactElement {
  const { describeError, aiAccess } = useApp();
  const aiProblem = aiActionProblem(aiAccess, pkg?.request?.kind === 'image' ? 'image' : 'video');
  const { quote, error, loading, refreshQuote, consumeQuote } = useRequestQuote(project, pkg);
  // Название и правила цены берём у провайдера запроса из реестра, а не по имени сервиса.
  const providerInfo = pkg?.request ? mediaProviderInfo(normalizeMediaProvider(pkg.request.provider), pkg.request.kind === 'image' ? 'image' : 'video') : null;
  const providerTitle = providerInfo?.title ?? pkg?.request?.provider ?? productionTexts.sendRequestDialog.service;
  const notice = priceNotice(quote, providerInfo);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const sendingNow = useRef(false);
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState<string | null>(null);
  const [unknownCostConsentToken, setUnknownCostConsentToken] = useState<string | null>(null);
  const agreedToUnknownCost = !!quote && unknownCostConsentToken === quote.token;
  useEffect(() => {
    // Обновление оценки или пакета требует отдельного согласия, даже если SHA запроса прежний.
    setUnknownCostConsentToken(null);
  }, [quote?.token, project, pkg?.dir, pkg?.decisionToken]);
  useEffect(() => {
    setSendError(null);
  }, [pkg]);
  // Причины по тем же ветвям, что и блокировка кнопок: подсказка выключенной кнопки говорит, что сделать дальше.
  const commonReason =
    aiProblem ?? (sending ? productionTexts.sendRequestDialog.sending : busy ? BUSY_REASON : loading ? productionTexts.sendRequestDialog.quotePending : null);
  const priceReason = !quote
    ? productionTexts.sendRequestDialog.quoteRequired
    : quote.verdict === 'insufficient_balance'
      ? productionTexts.sendRequestDialog.insufficient
      : canAgreeToUnknownCost(quote) && !agreedToUnknownCost
        ? productionTexts.sendRequestDialog.unknownBalance
        : !priceAllowsGeneration(quote, agreedToUnknownCost)
          ? productionTexts.sendRequestDialog.balanceUnconfirmed
          : null;
  // Образа запроса нет в аккаунте: оплата с ним не состоится, запрос собирается заново.
  const looksMissing = !!quote?.looks.some((look) => look.status === 'missing');
  const confirmReason =
    commonReason ??
    (!pkg?.request?.sha256
      ? productionTexts.sendRequestDialog.hashMissing
      : (priceReason ??
        (quote?.requestSha !== pkg.request.sha256 ? productionTexts.sendRequestDialog.quoteMismatch : looksMissing ? savedLooksTexts.sendBlocked : null)));
  const confirm = async (): Promise<void> => {
    if (sendingNow.current || aiProblem || looksMissing || !priceAllowsGeneration(quote, agreedToUnknownCost)) return;
    sendingNow.current = true;
    const token = quote?.token;
    const consentToken = agreedToUnknownCost ? token : undefined;
    setUnknownCostConsentToken(null);
    consumeQuote();
    setSending(true);
    setSendError(null);
    try {
      await onConfirm(token, consentToken);
    } catch (reason) {
      if (mounted.current) setSendError(describeError(reason));
    } finally {
      sendingNow.current = false;
      if (mounted.current) setSending(false);
    }
  };
  // Плеер черновика и длинный промпт не должны вытеснять цену за границу окна.
  const draftOrder = pkg?.request?.draft || pkg?.request?.finalSource;
  const payment = (
    <>
      <Alert severity="warning">{productionTexts.sendRequestDialog.paymentDescription({ providerTitle })}</Alert>
      <Stack spacing={1}>
        {loading ? <Alert severity="info">{productionTexts.sendRequestDialog.checking({ providerTitle })}</Alert> : null}
        {error ? <Alert severity="error">{error}</Alert> : null}
        {quote?.looks.length ? <RequestLookChecks checks={quote.looks} /> : null}
        {quote && notice ? (
          <Alert severity={notice.severity}>
            {notice.text}
            {/* Технические причины инструмента нужны, только когда цену не узнать обычным путём. */}
            {quote.reasons.length && notice.severity !== 'info' ? ` ${quote.reasons.join(' ')}` : ''}
            {canAgreeToUnknownCost(quote) ? (
              <Stack spacing={1} sx={{ mt: 1 }}>
                {agreedToUnknownCost ? <Typography variant="body2">{productionTexts.sendRequestDialog.agreed}</Typography> : null}
                <ActionButton
                  startIcon={<CheckIcon />}
                  sx={{ alignSelf: 'start' }}
                  disabled={!!aiProblem || loading || sending || busy || agreedToUnknownCost}
                  disabledReason={commonReason ?? productionTexts.sendRequestDialog.consentGiven}
                  onClick={() => setUnknownCostConsentToken(quote.token)}
                >
                  {productionTexts.sendRequestDialog.agree}
                </ActionButton>
              </Stack>
            ) : null}
          </Alert>
        ) : null}
        <ActionButton
          startIcon={<RefreshIcon />}
          sx={{ alignSelf: 'start' }}
          disabled={!!aiProblem || loading || sending || busy}
          disabledReason={commonReason}
          onClick={refreshQuote}
        >
          {productionTexts.sendRequestDialog.refresh}
        </ActionButton>
      </Stack>
      {sendError ? <Alert severity="error">{productionTexts.sendRequestDialog.sendError({ sendError })}</Alert> : null}
    </>
  );
  // Сравниваем с длительностью подготовленного заказа, даже если описание меняли после подбора параметров.
  const seconds = pkg?.request?.parameters.duration;
  const windowSeconds = pkg?.timing?.window_seconds;
  return (
    <ConfirmationDialog
      open={!!pkg}
      explicitCancelOnly
      onClose={onClose}
      title={pkg?.request?.finalSource ? productionTexts.videoDraft.confirm : productionTexts.sendRequestDialog.title}
      cancelDisabled={sending}
      cancelDisabledReason={productionTexts.sendRequestDialog.sendPending}
      closeDisabled={sending}
      confirmDisabled={
        !!aiProblem ||
        busy ||
        sending ||
        loading ||
        !pkg?.request?.sha256 ||
        !priceAllowsGeneration(quote, agreedToUnknownCost) ||
        quote?.requestSha !== pkg.request.sha256 ||
        looksMissing
      }
      confirmDisabledReason={confirmReason}
      confirmLabel={productionTexts.sendRequestDialog.confirm}
      confirmIcon={<SendIcon />}
      onConfirm={() => void confirm()}
    >
      {pkg?.request ? (
        <Stack spacing={2} sx={{ mt: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
          <Typography variant="body2">
            {pkg.request.finalSource ? productionTexts.videoDraft.confirmHint : productionTexts.sendRequestDialog.description}
          </Typography>
          {draftOrder ? payment : null}
          {pkg.request.draft ? <Alert severity="info">{productionTexts.videoDraft.draftHint}</Alert> : null}
          {pkg.request.finalSource ? (
            <>
              <DraftSource source={pkg.request.finalSource} path={pkg.request.draftPath} />
              <Typography variant="body2">{productionTexts.videoDraft.finalHint}</Typography>
            </>
          ) : null}
          <RequestModelSelection selection={pkg.request.modelSelection} />
          <Typography variant="body2">
            {productionTexts.sendRequestDialog.requestSummary({
              shot: pkg.shot,
              image: pkg.request.kind === 'image' && pkg.request.frameId,
              frameId: pkg.request.frameId,
              provider: providerInfo?.title ?? pkg.request.provider,
              command: pkg.request.command,
              model: pkg.request.model
            })}
          </Typography>
          <RequestParameters parameters={pkg.request.parameters} provider={normalizeMediaProvider(pkg.request.provider)} looksShown />
          {pkg.request.promptText ? (
            <RequestPrompt draft={!!pkg.request.finalSource} text={pkg.request.promptText} looks={pkg.request.savedLooks} lostLooks={pkg.request.lostLooks} />
          ) : null}
          {pkg.request.sheet ? (
            <>
              <Alert severity="warning">
                {productionTexts.sheet.risk} {typeof seconds === 'number' && windowSeconds ? productionTexts.sheet.duration(seconds, windowSeconds) : null}
              </Alert>
              <SheetNotes sheet={pkg.request.sheet} />
            </>
          ) : null}
          {pkg.request.sheet?.panels?.length && pkg.request.inputs[0]?.imagePath ? (
            <SheetPreview
              key={pkg.decisionToken}
              sheet={{ ...pkg.request.sheet, path: pkg.request.inputs[0].imagePath, version: pkg.request.sha256 ?? undefined }}
            />
          ) : (
            <RequestInputs key={pkg.decisionToken} request={pkg.request} edit={pkg.edit} />
          )}
          {!draftOrder ? payment : null}
          <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace', overflowWrap: 'anywhere' }}>
            {productionTexts.sendRequestDialog.hash({ sha256: pkg.request.sha256 })}
          </Typography>
        </Stack>
      ) : null}
    </ConfirmationDialog>
  );
}
