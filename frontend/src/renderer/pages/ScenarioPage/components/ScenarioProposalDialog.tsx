import { ProposalVersions } from './ProposalVersions';
import { useProposalNote } from '../useProposalNote';
import type { useScenarioWorkflow } from '../useScenarioWorkflow';
import { AgentButton } from '../../../components/AgentButton';
import { ScenarioConfirmation } from './ScenarioConfirmation';
import { scenarioTexts } from '@shared/texts/scenario';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { useId, useState, type ReactElement } from 'react';
import { Alert, TextField, Button, Box, Dialog, DialogActions, DialogContent, DialogTitle, LinearProgress, Stack, Typography } from '@mui/material';
import type { ScenarioProposal } from '@shared/scenario-workflow';
import type { AgentSettings } from '@shared/agents';
import { AgentIcon } from '../../../components/AgentIcon';
import { ActionButton } from '../../../components/ActionButton';
import { DestructiveButton } from '../../../components/DestructiveButton';
import CancelOutlinedIcon from '@mui/icons-material/CancelOutlined';
import CheckIcon from '@mui/icons-material/Check';
import { ScenarioCastComparison } from './ScenarioCastComparison';
import { ScenarioTreatmentComparison } from './ScenarioTreatmentComparison';
import { ScenarioScenesComparison } from './ScenarioScenesComparison';
import { ScenarioContinuityComparison } from './ScenarioContinuityComparison';

const PASS_LABELS: Record<ScenarioProposal['pass'], string> = {
  story: scenarioTexts.story.title,
  cast: scenarioTexts.casting.title,
  treatment: scenarioTexts.proposal.castAndTreatment,
  scenes: navigationTexts.pages.scenario,
  revise: scenarioTexts.proposal.revision,
  bounds: scenarioTexts.proposal.boundaries
};

/** Просмотр отделён от публикации: закрытие диалога ничего не применяет. Окно и строка действий такие же, как у производства. */
export function ScenarioProposalDialog({
  project,
  workflow,
  onRevise,
  proposal,
  provider,
  acceptedIds = [],
  open,
  busy: pending,
  error,
  onApply,
  onDiscard,
  onClose
}: {
  project: string;
  workflow: ReturnType<typeof useScenarioWorkflow>;
  onRevise(paths: string[]): void;
  proposal: ScenarioProposal;
  provider: AgentSettings['provider'] | null;
  /** Принятые планы из текущего вида: предупреждение выделяет затронутые предложением границы. */
  acceptedIds?: string[];
  open: boolean;
  busy: boolean;
  error: string | null;
  onApply(): void;
  onDiscard(): void;
  onClose(): void;
}): ReactElement {
  const titleId = useId();
  const plans = proposal.plans;
  const t = scenarioTexts.proposal;
  const labels = scenarioTexts.story;
  const selected = plans?.versions.find((v) => v.id === proposal.id);
  const [comparison, setComparison] = useState(selected?.parentId || 'current');
  const other = plans?.versions.find((v) => v.id === comparison);
  const name = (id: string) => labels.version((plans?.versions.findIndex((v) => v.id === id) ?? -1) + 1);
  const { note, setNote, saveNote, saving } = useProposalNote(project, plans ? proposal.id : undefined, plans?.draft, pending, workflow.saveRevision);
  const busy = pending || saving;
  const [revise, setRevise] = useState(!!note);
  const [confirm, setConfirm] = useState(false);
  const leave = async () => {
    if (!busy && (await saveNote())) onClose();
  };
  const next = proposal.after.scenes;
  const blocked = busy ? commonTexts.operationPending : proposal.stale ? t.staleReason : plans?.castRequired ? t.planReturn : null;

  const affectedAccepted = acceptedIds.filter((id) => proposal.changedIds.includes(id));
  return (
    <Dialog
      open={open}
      onClose={() => void leave()}
      aria-labelledby={titleId}
      maxWidth={false}
      fullWidth
      slotProps={{ paper: { sx: { width: 'calc(100% - 32px)', height: 'calc(100% - 32px)', maxHeight: 'calc(100% - 32px)', m: 2 } } }}
    >
      <DialogTitle id={titleId}>{scenarioTexts.proposal.scenarioTitle({ pass: PASS_LABELS[proposal.pass] })}</DialogTitle>
      {/* Запись большого реестра занимает десятки секунд: показываем, что работа идёт. */}
      {busy ? <LinearProgress aria-label={scenarioTexts.proposal.applying} /> : null}
      <DialogContent dividers>
        <Stack spacing={3}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            {provider ? <AgentIcon provider={provider} /> : null}
            <Typography fontWeight={600}>{scenarioTexts.proposal.agentTitle({ pass: PASS_LABELS[proposal.pass] })}</Typography>
          </Stack>
          <Alert severity="info">{scenarioTexts.proposal.notApplied}</Alert>
          {plans && (
            <>
              <ProposalVersions
                versions={plans.versions}
                selected={proposal.id}
                comparison={comparison}
                current={t.currentPlans}
                disabled={busy}
                onSelect={(id) => void saveNote(id)}
                onCompare={setComparison}
              />
              {selected?.note && <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{selected.note}</Typography>}
              {plans.message && <Alert severity="warning">{plans.message}</Alert>}
              {plans.castRequired && (
                <Alert severity="warning">
                  {plans.castRequired} {t.planReturn}
                </Alert>
              )}
              <Typography variant="h6">{t.distribution}</Typography>
              {next?.sequences.map((part) => (
                <Stack key={part.id}>
                  <Typography fontWeight={600}>{t.planPart(part.title, part.occurrence ?? 1, part.start, part.end)}</Typography>
                  <Typography>{part.episodeIds?.map((id) => next.story?.outline?.episodes.find((ep) => ep.id === id)?.action ?? id).join(' · ')}</Typography>
                  <Typography>{part.direction}</Typography>
                </Stack>
              ))}
              {!blocked && !revise && (
                <Button sx={{ alignSelf: 'flex-start' }} onClick={() => setRevise(true)}>
                  {labels.revise}
                </Button>
              )}
              {revise && (
                <Stack spacing={1}>
                  <TextField disabled={busy} multiline minRows={3} label={labels.note} value={note} onChange={(e) => setNote(e.target.value)} />
                  <AgentButton
                    sx={{ alignSelf: 'flex-start' }}
                    disabled={!!blocked || !note.trim()}
                    disabledReason={blocked ?? scenarioTexts.revise.explainChanges}
                    onClick={() => setConfirm(true)}
                  >
                    {labels.send}
                  </AgentButton>
                  <ScenarioConfirmation
                    project={project}
                    open={confirm}
                    title={labels.send}
                    description={t.planRevision}
                    confirmLabel={labels.send}
                    onClose={() => setConfirm(false)}
                    onConfirm={async (paths) => {
                      setConfirm(false);
                      if (await saveNote()) onRevise(paths);
                    }}
                  />
                </Stack>
              )}
              {affectedAccepted.length > 0 && <Alert severity="warning">{t.planImpact(affectedAccepted)}</Alert>}
            </>
          )}
          {proposal.explanation && <Alert severity="info">{proposal.explanation}</Alert>}
          {proposal.pass === 'bounds' && affectedAccepted.length > 0 && (
            <Alert severity="warning">{scenarioTexts.proposal.boundsAccepted({ ids: affectedAccepted })}</Alert>
          )}
          {proposal.stale && <Alert severity="warning">{proposal.message || scenarioTexts.proposal.sourcesChanged}</Alert>}
          {proposal.warnings.map((warning) => (
            <Alert key={warning} severity="warning">
              {warning}
            </Alert>
          ))}
          {proposal.pass === 'treatment' ? (
            <>
              <ScenarioCastComparison before={proposal.before.cast} after={proposal.after.cast} />
              <ScenarioTreatmentComparison before={proposal.before.treatment} after={proposal.after.treatment} />
            </>
          ) : (
            <>
              {!plans?.castRequired && (
                <Typography>{plans ? t.planChanges(proposal.changedIds) : scenarioTexts.proposal.changedShots({ ids: proposal.changedIds })}</Typography>
              )}
              <ScenarioScenesComparison
                key={comparison}
                left={other ? name(other.id) : undefined}
                right={plans ? name(proposal.id) : undefined}
                before={other?.scenes ?? proposal.before.scenes}
                after={proposal.after.scenes}
                selectedIds={proposal.selectedIds}
                changedIds={other ? [] : proposal.changedIds}
              />
              {proposal.pass === 'revise' && proposal.before.scenes && proposal.after.scenes && (
                <ScenarioContinuityComparison
                  project={project}
                  before={proposal.before.scenes}
                  after={proposal.after.scenes}
                  selectedIds={proposal.selectedIds}
                />
              )}
            </>
          )}
        </Stack>
      </DialogContent>
      {/* Ошибка применения — над кнопками, вне прокрутки: сравнение длинное, и вверху её не видно. */}
      {error ? (
        <Box sx={{ px: 3, pt: 2 }}>
          <Alert severity="error" sx={{ maxHeight: 160, overflowY: 'auto' }}>
            {error}
          </Alert>
        </Box>
      ) : null}
      {/* Порядок как в подтверждениях: закрытие без действия слева, применение последним справа. */}
      <DialogActions sx={{ gap: 1, flexWrap: 'wrap' }}>
        <ActionButton startIcon={<CancelOutlinedIcon />} disabled={busy} disabledReason={commonTexts.operationPending} onClick={() => void leave()}>
          {scenarioTexts.proposal.close}
        </ActionButton>
        <Box sx={{ flex: 1 }} />
        <DestructiveButton
          label={scenarioTexts.proposal.discard}
          description={scenarioTexts.proposal.discardDescription}
          confirmLabel={scenarioTexts.proposal.discardConfirm}
          disabled={busy}
          disabledReason={commonTexts.operationPending}
          onConfirm={onDiscard}
        />
        <DestructiveButton
          label={
            plans
              ? t.applyPlans
              : proposal.pass === 'treatment'
                ? scenarioTexts.proposal.applyTreatment
                : proposal.pass === 'bounds'
                  ? scenarioTexts.proposal.applyBounds
                  : scenarioTexts.proposal.applyScenes
          }
          description={proposal.pass === 'bounds' ? scenarioTexts.proposal.applyBoundsDescription : scenarioTexts.proposal.applyDescription}
          confirmLabel={commonTexts.apply}
          startIcon={<CheckIcon />}
          variant="contained"
          disabled={!!blocked || proposal.status !== 'ready'}
          disabledReason={blocked ?? (proposal.status !== 'ready' ? t.notReady : null)}
          onConfirm={onApply}
        />
      </DialogActions>
    </Dialog>
  );
}
