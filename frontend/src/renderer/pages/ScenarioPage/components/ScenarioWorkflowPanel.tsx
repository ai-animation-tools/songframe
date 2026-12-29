import { ANCHORS } from '../../../components/linkTargets';
import { unsavedDraftsReason } from '../shotNavigation';
import { StoryPanel } from './StoryPanel';
import type { ScenesFile } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { commonTexts } from '@shared/texts/common';
import CompareArrowsIcon from '@mui/icons-material/CompareArrows';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { useEffect, useRef, useState, type ReactElement } from 'react';
import { Alert, Button, Chip, Paper, Stack, Typography } from '@mui/material';
import { ActionButton } from '../../../components/ActionButton';
import type { ScenarioIssueSource, ScenarioPass } from '@shared/scenario-workflow';
import { AgentButton } from '../../../components/AgentButton';
import { AiProblemAlert } from '../../../components/AiProblemAlert';
import { AgentJobCard } from '../../../components/AgentJobCard';
import type { useScenarioWorkflow } from '../useScenarioWorkflow';
import { ScenarioDraftConflictDialog } from './ScenarioDraftConflictDialog';
import { ScenarioReviseDialog, type ReviseShotOption } from './ScenarioReviseDialog';
import { ScenarioProposalDialog } from './ScenarioProposalDialog';
import { LinkedText } from '../../../components/LinkedText';
import { ScenarioConfirmation } from './ScenarioConfirmation';

/** Доменные действия создают новое предложение; повтор всегда заново собирает контекст. */
export function ScenarioWorkflowPanel({
  project,
  saved,
  workflow,
  selected,
  hasShots,
  scenesDirty,
  editorBusy,
  draftSaveProblem,
  scenesInputProblem,
  reviseRequest = null,
  shots = [],
  onResolveDrafts
}: {
  project: string;
  saved: ScenesFile | null;
  workflow: ReturnType<typeof useScenarioWorkflow>;
  selected: string | null;
  /** В сценарии есть планы: только тогда выбирается план, который дорабатывает агент. */
  hasShots: boolean;
  scenesDirty: boolean;
  editorBusy: boolean;
  /** Видимый незавершённый ввод нельзя записать перед действием; остаются возврат и явный сброс. */
  draftSaveProblem?: string;
  /** Чего не хватает для подробного сценария: разметки или кастинга. */
  scenesInputProblem?: string | null;
  /** Доработка из отчёта хранит планы, замечание и ссылку на исходную проблему. seq различает повторные запросы. */
  reviseRequest?: { ids: string[]; note: string; issue: ScenarioIssueSource; seq: number } | null;
  /** Сохранённые планы сценария по порядку: из них в окне доработки отмечают несколько. */
  shots?: ReviseShotOption[];
  onResolveDrafts(action: 'save' | 'discard'): Promise<boolean>;
}): ReactElement {
  const [preview, setPreview] = useState(false);
  const [revise, setRevise] = useState(false);
  const [reviseIds, setReviseIds] = useState<string[]>([]);
  const [note, setNote] = useState('');
  // Проблема отчёта, из которой открыта доработка: применённое предложение отметит её исправленной.
  const [reviseIssue, setReviseIssue] = useState<ScenarioIssueSource>();
  const [pendingAction, setPendingAction] = useState<(() => Promise<unknown>) | null>(null);
  // Части и сценарий запускаются только после подтверждения: окно называет, что сделает агент, а при принятых
  // планах — и последствия для них.
  const [confirmPass, setConfirmPass] = useState<Exclude<ScenarioPass, 'revise' | 'story' | 'cast'> | null>(null);
  // Предложение сверяется с хешами сохранённых документов: запись правок перед применением сделала бы его устаревшим.
  const [saveBlocked, setSaveBlocked] = useState(false);
  const [resolving, setResolving] = useState(false);
  const activeProject = useRef<string | null>(project);
  useEffect(() => {
    activeProject.current = project;
    return () => {
      activeProject.current = null;
    };
  }, [project]);
  const { view, error, busy } = workflow;
  const disabled = busy || editorBusy || resolving;
  // Причина блокировки агентских кнопок видна в их подсказке.
  const busyReason = disabled
    ? commonTexts.operationPending
    : view?.busy
      ? scenarioTexts.workflow.agentBusy
      : view?.proposal && view.proposal.status === 'ready'
        ? scenarioTexts.workflow.resolveProposal
        : null;
  // Причина для обычных кнопок панели: их блокирует только выполняемая операция.
  const operationReason = disabled ? commonTexts.operationPending : null;
  const guard = (action: () => Promise<unknown>, blockSave = false): void => {
    if (!scenesDirty) {
      void action();
      return;
    }
    setSaveBlocked(blockSave);
    setPendingAction(() => action);
  };
  const acceptedShots = view?.acceptedShots ?? [];
  /**
   * Запуск прохода. Доработка открывает своё окно с замечанием. Части и сценарий спрашивают подтверждение; повтор
   * сбоя (confirm = false) — только при принятых планах, ради предупреждения о них.
   */
  const begin = (pass: ScenarioPass, ids?: string[], confirm = true): void => {
    if (pass === 'story' || pass === 'cast') return;
    if (pass === 'revise') {
      // Неотправленное замечание из отчёта остаётся связано с исходной проблемой и её планами.
      if (reviseIssue === undefined || !note.trim()) {
        setReviseIssue(undefined);
        setReviseIds(ids?.length ? ids : selected ? [selected] : []);
      }
      setRevise(true);
    } else if (confirm || acceptedShots.length) setConfirmPass(pass);
    else guard(() => workflow.start(pass));
  };
  const resolve = async (action: 'save' | 'discard'): Promise<void> => {
    setResolving(true);
    try {
      // Ожидавшее сохранения действие старой папки не продолжается после переключения проекта.
      if ((await onResolveDrafts(action)) && activeProject.current === project) {
        const continuation = pendingAction;
        setPendingAction(null);
        await continuation?.();
      }
    } finally {
      if (activeProject.current === project) setResolving(false);
    }
  };
  // Запрос из отчёта проверки открывает то же окно доработки с планами проблемы и её описанием.
  useEffect(() => {
    if (!reviseRequest) return;
    setReviseIds(reviseRequest.ids);
    setNote(reviseRequest.note);
    setReviseIssue(reviseRequest.issue);
    setRevise(true);
  }, [reviseRequest]);
  const early = view?.proposal?.pass === 'story' || view?.proposal?.pass === 'cast';
  const proposal = early ? null : view?.proposal;
  const proposalPending = (early || !!proposal?.plans) && view?.proposal?.status === 'ready';
  const leaveReason = unsavedDraftsReason(scenesDirty);
  const byStory = !!saved?.story?.outline;
  const legacy = !byStory && !!saved?.sequences.length;
  const planProblem =
    busyReason ??
    (byStory
      ? view?.castStage?.problem ||
        (!view?.castStage?.approved ? scenarioTexts.proposal.planHint : scenesInputProblem || (!view.canStartScenes ? view.problems[0] : null))
      : view?.canStartScenes
        ? scenesInputProblem
        : legacy
          ? scenarioTexts.workflow.approveTreatmentHint
          : scenarioTexts.proposal.planHint);
  const panel = (
    <Paper variant="outlined" data-anchor={ANCHORS.plans} tabIndex={-1} sx={{ p: 2 }}>
      <Stack spacing={2}>
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <Typography variant="h6" component="h2">
            {scenarioTexts.workflow.title}
          </Typography>
          {view && legacy && (
            <Chip
              size="small"
              color={view.treatmentApproved ? 'success' : 'default'}
              label={view.treatmentApproved ? scenarioTexts.workflow.treatmentApproved : scenarioTexts.workflow.treatmentUnapproved}
            />
          )}
        </Stack>
        <Typography variant="body2" color="text.secondary">
          {byStory ? scenarioTexts.proposal.planStart : scenarioTexts.workflow.description}
        </Typography>
        <AiProblemAlert kinds={['agent']} />
        {view?.problems.length ? <ProblemList problems={view.problems} leaveReason={leaveReason} /> : null}
        {view && planProblem && !busyReason && !view.problems.includes(planProblem) && !view.castStage?.problem && (
          <Typography variant="body2">
            <LinkedText text={planProblem} disabledReason={leaveReason} />
          </Typography>
        )}
        {view?.scenesNeedReview && (
          <Alert severity="warning">
            <LinkedText
              disabledReason={leaveReason}
              text={scenarioTexts.workflow.scenesNeedReview(view.changedInputs, view.canApproveScenes ? 'scenes' : view.canApproveCurrent ? 'pair' : null)}
            />
          </Alert>
        )}
        {/* При остановке доработки один опрос ещё показывает отменённое задание.
            Повтор из его карточки запустил бы первый проход без выбранной редакции. */}
        {view?.job && !early && (!proposal?.plans || view.job.status === 'running' || view.job.id === proposal.jobId) && (
          <AgentJobCard
            compact
            job={view.job}
            onCancel={workflow.cancel}
            onRetry={() => {
              if (proposal && !disabled) begin(proposal.pass, proposal.selectedIds, false);
            }}
          />
        )}
        {/* Итог задания и применения дублируется в Snackbar (useScenarioWorkflow); здесь — состояние текущего предложения рядом с его действиями. */}
        {proposal && (
          <Stack spacing={1}>
            {proposal.status === 'applied' ? (
              <Alert severity="success">{proposal.message || scenarioTexts.workflow.proposalAppliedSentence}</Alert>
            ) : (
              proposal.message && <Alert severity={['ready', 'running', 'cancelled'].includes(proposal.status) ? 'info' : 'warning'}>{proposal.message}</Alert>
            )}
            {proposal.stale && proposal.status !== 'applied' && <Alert severity="warning">{scenarioTexts.workflow.proposalStale}</Alert>}
            {proposal.status !== 'applied' && proposal.status !== 'running' && (
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                {proposal.status === 'ready' && (
                  <ActionButton
                    variant="outlined"
                    startIcon={<CompareArrowsIcon />}
                    disabled={disabled || (!!proposal.plans && !!view?.busy)}
                    disabledReason={operationReason ?? scenarioTexts.workflow.agentBusy}
                    onClick={() => setPreview(true)}
                  >
                    {scenarioTexts.workflow.reviewProposal}
                  </ActionButton>
                )}
                {!proposal.plans && (proposal.stale || proposal.status !== 'ready') && (
                  <AgentButton
                    variant="outlined"
                    disabled={disabled}
                    disabledReason={operationReason}
                    onClick={() => begin(proposal.pass, proposal.selectedIds)}
                  >
                    {scenarioTexts.workflow.newProposal}
                  </AgentButton>
                )}
                {proposal.status !== 'ready' && (
                  <DestructiveButton
                    label={scenarioTexts.proposal.discard}
                    description={scenarioTexts.proposal.discardDescription}
                    confirmLabel={scenarioTexts.proposal.discardConfirm}
                    variant="outlined"
                    size="medium"
                    disabled={disabled}
                    disabledReason={operationReason}
                    onConfirm={() => void workflow.discard()}
                  />
                )}
              </Stack>
            )}
          </Stack>
        )}
        {/* Ошибка запуска, утверждения или обновления показывается прямо над кнопками, которые её вызвали. */}
        {error && !early && (
          <Alert severity="error">
            <LinkedText text={error} disabledReason={leaveReason} />
          </Alert>
        )}
        <Stack spacing={1}>
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            <AgentButton
              variant="outlined"
              disabled={disabled || proposalPending || !view?.canStartScenes || !!scenesInputProblem}
              disabledReason={planProblem}
              onClick={() => begin('scenes')}
            >
              {scenarioTexts.workflow.createScenes}
            </AgentButton>
            {hasShots && (
              <AgentButton
                variant="outlined"
                title={scenarioTexts.workflow.proposeBoundsHint}
                disabled={disabled || proposalPending || !view?.canStartBounds}
                disabledReason={busyReason ?? (!view?.treatmentApproved ? scenarioTexts.workflow.approveTreatmentReason : scenarioTexts.workflow.fixRegistry)}
                onClick={() => begin('bounds')}
              >
                {scenarioTexts.workflow.proposeBounds}
              </AgentButton>
            )}
            {hasShots && (
              <AgentButton
                variant="outlined"
                disabled={disabled || proposalPending || !view?.canRevise || !selected}
                disabledReason={
                  busyReason ??
                  (!view?.treatmentApproved
                    ? scenarioTexts.workflow.approveTreatmentReason
                    : !selected
                      ? scenarioTexts.workflow.selectShot
                      : scenarioTexts.workflow.fixRegistry)
                }
                onClick={() => begin('revise')}
              >
                {scenarioTexts.revise.title}
              </AgentButton>
            )}
          </Stack>
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            {view?.canApproveCurrent && (
              <ActionButton startIcon={<CheckCircleIcon />} disabled={disabled} disabledReason={operationReason} onClick={() => guard(workflow.approve)}>
                {scenarioTexts.workflow.approveTreatment}
              </ActionButton>
            )}
            {view?.canApproveScenes && (
              <ActionButton startIcon={<CheckCircleIcon />} disabled={disabled} disabledReason={operationReason} onClick={() => guard(workflow.approveScenes)}>
                {scenarioTexts.workflow.approveScenes}
              </ActionButton>
            )}
          </Stack>
        </Stack>
        <ScenarioDraftConflictDialog
          open={!!pendingAction}
          busy={resolving || editorBusy}
          saveBlockedReason={saveBlocked ? scenarioTexts.drafts.applyNeedsSaved : draftSaveProblem}
          onResolve={(action) => void resolve(action)}
          onClose={() => setPendingAction(null)}
        />
        <ScenarioConfirmation
          project={confirmPass === 'scenes' ? project : undefined}
          open={!!confirmPass}
          title={confirmPass ? scenarioTexts.workflow.confirmTitle[confirmPass] : ''}
          description={
            byStory && confirmPass === 'scenes'
              ? scenarioTexts.proposal.planStart
              : confirmPass
                ? scenarioTexts.workflow.confirmDescription[confirmPass]
                : undefined
          }
          confirmLabel={
            confirmPass === 'bounds'
              ? scenarioTexts.workflow.proposeBounds
              : confirmPass === 'scenes'
                ? scenarioTexts.workflow.createScenes
                : scenarioTexts.workflow.createTreatment
          }
          confirmColor={acceptedShots.length ? 'warning' : 'primary'}
          cancelAutoFocus
          onClose={() => setConfirmPass(null)}
          onConfirm={(paths) => {
            const pass = confirmPass;
            setConfirmPass(null);
            if (pass) guard(() => (pass === 'scenes' ? workflow.startPlans(paths) : workflow.start(pass)));
          }}
        >
          {confirmPass && acceptedShots.length ? (
            <Alert severity="warning" sx={{ mt: 2 }}>
              {scenarioTexts.accepted[confirmPass]({ shots: acceptedShots })} {scenarioTexts.accepted.kept}
            </Alert>
          ) : null}
        </ScenarioConfirmation>
        <ScenarioReviseDialog
          open={revise}
          shots={shots}
          ids={reviseIds}
          onIds={setReviseIds}
          acceptedIds={reviseIds.filter((id) => acceptedShots.includes(id))}
          note={note}
          busy={disabled}
          onNote={setNote}
          onClose={() => setRevise(false)}
          onStart={() => {
            const text = note.trim();
            if (!text || !reviseIds.length) return;
            setRevise(false);
            const issue = reviseIssue;
            const ids = [...reviseIds];
            // Разрешение черновика и старт могут завершиться отменой или ошибкой. До успешного старта
            // замечание и связь с проблемой остаются для повтора, после старта прежний текст очищается.
            guard(async () => {
              if ((await workflow.start('revise', text, ids, issue)) && activeProject.current === project) {
                setNote('');
                setReviseIssue(undefined);
              }
            });
          }}
        />
        {proposal && preview && (
          <ScenarioProposalDialog
            project={project}
            key={proposal.id}
            workflow={workflow}
            onRevise={(paths) =>
              guard(async () => {
                if (await workflow.startPlans(paths, proposal.id)) setPreview(false);
              }, true)
            }
            proposal={proposal}
            provider={view?.job?.provider ?? null}
            acceptedIds={acceptedShots}
            open
            busy={busy || editorBusy || resolving}
            error={error}
            onClose={() => setPreview(false)}
            onApply={() =>
              guard(async () => {
                if (await workflow.apply()) setPreview(false);
              }, true)
            }
            onDiscard={() =>
              guard(async () => {
                if (await workflow.discard()) setPreview(false);
              })
            }
          />
        )}
      </Stack>
    </Paper>
  );
  return (
    <>
      <StoryPanel project={project} saved={saved} workflow={workflow} disabled={disabled} guard={guard} />
      <StoryPanel casting leaveReason={leaveReason} project={project} saved={saved} workflow={workflow} disabled={disabled} guard={guard} />
      {panel}
    </>
  );
}

/** Длинный перечень (например, по каждому из 59 планов) не должен занимать весь экран: показываем начало и раскрываем по запросу. */
function ProblemList({ problems, leaveReason }: { problems: string[]; leaveReason: string | null }): ReactElement {
  const [expanded, setExpanded] = useState(false);
  const shown = expanded ? problems : problems.slice(0, 3);
  return (
    <Alert
      severity="warning"
      action={
        problems.length > 3 ? (
          <Button color="inherit" size="small" onClick={() => setExpanded((value) => !value)}>
            {expanded ? scenarioTexts.workflow.collapseProblems : scenarioTexts.workflow.showAllProblems({ count: problems.length })}
          </Button>
        ) : undefined
      }
    >
      <Stack component="ul" spacing={0.25} sx={{ m: 0, pl: 2 }}>
        {shown.map((problem) => (
          <li key={problem}>
            <LinkedText text={problem} disabledReason={leaveReason} />
          </li>
        ))}
      </Stack>
    </Alert>
  );
}
