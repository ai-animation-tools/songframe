/** Необязательная консультация перед съёмкой. Совет меняет выбор только после явного применения. */
import { useEffect, useState, type ReactElement } from 'react';
import { Alert, Box, Paper, Stack, Typography } from '@mui/material';
import CancelOutlinedIcon from '@mui/icons-material/CancelOutlined';
import CheckIcon from '@mui/icons-material/Check';
import CloseIcon from '@mui/icons-material/Close';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import type { ProductionShootingAdvice, ProductionShootingOption } from '@shared/production-workflow';
import { ActionButton } from '../../../components/ActionButton';
import { AgentButton } from '../../../components/AgentButton';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { JobStatus } from '../../../components/JobStatus';
import { LinkedText } from '../../../components/LinkedText';
import { useApp } from '../../../state';
import { BUSY_REASON } from '../constants';
import { shootingMethodLabel } from './ShootingModelChoice';

const texts = productionTexts.shootingChoice;

function optionLabel(option: ProductionShootingOption): string {
  return texts.namedOption({ method: shootingMethodLabel(option.method), model: option.model });
}

export function ShootingAdvicePanel({
  project,
  shot,
  options,
  busy,
  applied,
  onReloadChoices,
  onApply
}: {
  project: string;
  shot: string;
  options: ProductionShootingOption[];
  busy: boolean;
  applied?: boolean;
  onReloadChoices(): void;
  onApply(option: ProductionShootingOption, keyframes: number | null): void;
}): ReactElement {
  const { describeError } = useApp();
  const [confirm, setConfirm] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [advice, setAdvice] = useState<ProductionShootingAdvice | null>(null);

  const runningId = advice?.status === 'running' ? advice.jobId : undefined;
  useEffect(() => {
    if (!runningId) return;
    let active = true;
    const poll = async (): Promise<void> => {
      try {
        const next = await window.api.productionWorkflow.shootingAdvice(project, shot, runningId);
        if (!active) return;
        setAdvice(next);
        setError(null);
        if (next.status === 'ready') onReloadChoices();
        if (next.status !== 'running') return;
      } catch (reason) {
        if (!active) return;
        setAdvice({ jobId: runningId, status: 'failed', message: describeError(reason), report: null });
        return;
      }
      timer = window.setTimeout(() => void poll(), 1000);
    };
    let timer = window.setTimeout(() => void poll(), 1000);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [project, shot, runningId, describeError, onReloadChoices]);

  const start = async (): Promise<void> => {
    setConfirm(false);
    setAdvice(null);
    setError(null);
    setPending(true);
    try {
      setAdvice(await window.api.productionWorkflow.startShootingAdvice(project, shot));
    } catch (reason) {
      setError(describeError(reason));
    } finally {
      setPending(false);
    }
  };

  const cancel = async (): Promise<void> => {
    if (!runningId || pending) return;
    setError(null);
    setPending(true);
    try {
      const job = await window.api.agents.cancel(runningId);
      if (job.status === 'cancelled') setAdvice({ jobId: runningId, status: 'cancelled', message: '', report: null });
    } catch (reason) {
      setError(describeError(reason));
    } finally {
      setPending(false);
    }
  };

  const usable = options.filter((option) => !!option.model && !option.unavailable);
  const report = advice?.status === 'ready' ? advice.report : null;
  const recommended =
    report && usable.find((option) => option.id === report.optionId && (report.keyframes === null || option.keyframeCounts?.includes(report.keyframes)));
  const alternative = report?.alternative && usable.find((option) => option.id === report.alternative?.optionId);
  const askReason = busy || pending ? BUSY_REASON : usable.length ? null : texts.noOptions;
  const failed = advice && (advice.status === 'failed' || advice.status === 'invalid' || advice.status === 'interrupted');

  return (
    <Stack spacing={1} alignItems="flex-start" sx={{ width: '100%', maxWidth: 680 }}>
      {runningId || (pending && !advice) ? <JobStatus running label={texts.running} /> : null}
      {runningId ? (
        <ActionButton startIcon={<CancelOutlinedIcon />} onClick={() => void cancel()} disabled={pending} disabledReason={BUSY_REASON}>
          {texts.stop}
        </ActionButton>
      ) : !report && !(pending && !advice) ? (
        <AgentButton title={texts.askHint} onClick={() => setConfirm(true)} disabled={!!askReason} disabledReason={askReason}>
          {texts.ask}
        </AgentButton>
      ) : null}
      {error || failed ? (
        <Alert severity="warning">
          <LinkedText text={(error ?? advice?.message) || texts.failed} />
        </Alert>
      ) : null}
      {advice?.status === 'cancelled' ? (
        <Typography role="status" variant="body2">
          {texts.stopped}
        </Typography>
      ) : null}
      {applied && !report && !runningId ? (
        <Typography role="status" variant="body2">
          {texts.applied}
        </Typography>
      ) : null}
      {report ? (
        <Paper variant="outlined" sx={{ p: 2, width: '100%', minWidth: 0 }}>
          <Stack spacing={1}>
            <Typography variant="subtitle2">{texts.recommendation}</Typography>
            {recommended ? (
              <Typography variant="body2" fontWeight={600}>
                {report.keyframes === null ? optionLabel(recommended) : texts.withKeyframes(optionLabel(recommended), report.keyframes)}
              </Typography>
            ) : null}
            {report.optionId && !recommended ? <Alert severity="warning">{texts.outdated}</Alert> : null}
            <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
              {report.reason}
            </Typography>
            {report.optionId && report.warning ? (
              <Alert severity="warning" sx={{ overflowWrap: 'anywhere' }}>
                {report.warning}
              </Alert>
            ) : null}
            {alternative && report.alternative ? (
              <Box>
                <Typography variant="body2" fontWeight={600}>
                  {texts.alternative({ option: optionLabel(alternative) })}
                </Typography>
                <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
                  {report.alternative.reason}
                </Typography>
              </Box>
            ) : null}
            <Stack direction="row" gap={1} flexWrap="wrap">
              <ActionButton size="small" startIcon={<CloseIcon />} onClick={() => setAdvice(null)}>
                {report.optionId ? texts.dismiss : commonTexts.close}
              </ActionButton>
              {recommended ? (
                <ActionButton
                  size="small"
                  variant="contained"
                  startIcon={<CheckIcon />}
                  disabled={busy}
                  disabledReason={BUSY_REASON}
                  onClick={() => {
                    onApply(recommended, report.keyframes);
                    setAdvice(null);
                  }}
                >
                  {texts.apply}
                </ActionButton>
              ) : null}
            </Stack>
          </Stack>
        </Paper>
      ) : null}
      <ConfirmationDialog
        open={confirm}
        title={texts.confirmTitle}
        description={texts.confirmText}
        confirmLabel={texts.ask}
        confirmAgent={{}}
        confirmDisabled={!!askReason}
        confirmDisabledReason={askReason}
        onClose={() => setConfirm(false)}
        onConfirm={() => void start()}
      />
    </Stack>
  );
}
