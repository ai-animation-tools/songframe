import type { ScenarioIssueSource } from '@shared/scenario-workflow';
import { scenarioTexts } from '@shared/texts/scenario';
import { commonTexts } from '@shared/texts/common';
import { type ReactElement, useState } from 'react';
import { usePageLoading } from '../../components/PageLoader';
import { Alert, AlertTitle, Button, Paper, Stack, Typography } from '@mui/material';
import { ScenarioSaveButton, ScenarioToolbar, ScenarioPartsEditor, SceneRegistry } from './components';
import { ScenesSaveDialog } from '../../components/ScenesSaveDialog';
import { useScenario } from './useScenario';
import { useScenarioWorkflow } from './useScenarioWorkflow';
import { useScenarioCheck } from './useScenarioCheck';
import { ScenarioCheckPanel, type CheckIssueFocus } from './components/ScenarioCheckPanel';
import { ActionButton } from '../../components/ActionButton';
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward';
import { PreviousClipsEditor } from './components/PreviousClipsEditor';
import { ScenarioSteps } from './components/ScenarioSteps';
import { ScenarioWorkflowPanel } from './components/ScenarioWorkflowPanel';
import { PageActionBar } from '../../components/PageActionBar';
import { useStickyTop } from '../../hooks/useStickyTop';
import ReplayIcon from '@mui/icons-material/Replay';
import AddIcon from '@mui/icons-material/Add';
import TimelineIcon from '@mui/icons-material/Timeline';
import { LinkedText } from '../../components/LinkedText';
import { DraftRestoreAlert } from '../../components/DraftRestoreAlert';
import { unsavedDraftsReason } from './shotNavigation';
import { maxVideoSeconds } from '@shared/media-providers';

/**
 * Страница сценария: общий черновик сценария и списка предыдущих клипов, проходы агента по
 * сценарию с выбором вложений для кастинга и планов (ScenarioConfirmation), проверка сценария агентом и сохранение с учётом производства. Пока планов нет, блок частей раскрыт, а на
 * месте планов — подсказка о подготовке постановки.
 */
export function ScenarioPage(): ReactElement {
  const scenario = useScenario();
  const workflow = useScenarioWorkflow(scenario.project, scenario.acceptWorkflowUpdate);
  // Правки проверки записывают реестр: страница перечитывает его, как после применения прохода сцен.
  const check = useScenarioCheck(scenario.project, () => scenario.acceptWorkflowUpdate('scenes'));
  // Раскрытие блока частей: пока пользователь его не переключал, он раскрыт только у сценария без планов.
  const [partsOpen, setPartsOpen] = useState<boolean | null>(null);
  const [reviseRequest, setReviseRequest] = useState<{ ids: string[]; note: string; issue: ScenarioIssueSource; seq: number } | null>(null);
  const [checkFocus, setCheckFocus] = useState<CheckIssueFocus | null>(null);
  const {
    view,
    loadError,
    retry,
    scenes,
    setScenes,
    selected,
    setSelected,
    revealShot,
    clearReveal,
    openShotState,
    problems,
    hasShots,
    brief,
    busy,
    cast,
    entityOptions,
    referenceOptions,
    propertiesOf,
    duration,
    scenesDirty,
    partsFromTiming,
    updatePart,
    saveScenes,
    saveRequest,
    confirmSaveScenes,
    cancelSaveScenes,
    keepUseless,
    notify
  } = scenario;

  // Отступ закреплённого списка планов: шапка, панель действий и зазор сетки.
  const { barRef, stickyTop } = useStickyTop([view]);
  // Пока данные страницы не готовы, общий прелоадер оболочки показывает индикатор.
  usePageLoading(!view && !loadError);
  if (loadError)
    return (
      <Alert
        severity="error"
        action={
          <Button startIcon={<ReplayIcon />} onClick={retry}>
            {commonTexts.retry}
          </Button>
        }
      >
        <LinkedText text={loadError} />
      </Alert>
    );
  if (!view) return <></>;

  // Предупреждение карты всегда последнее. Остальные сообщения независимы даже при совпадении текста.
  const warnings = view.referencesStale ? [...view.problems, scenarioTexts.main.referencesRefresh] : view.problems;

  // Нерешённые проблемы отчёта проверки у выбранного плана — плашкой над его карточкой.
  const shotIssues = selected
    ? (check.view?.report?.issues ?? [])
        .map((issue, index) => ({ issue, index }))
        .filter(({ issue }) => !issue.fixed && !issue.resolved && issue.shots.includes(selected))
    : [];
  const workflowView = workflow.view;
  const reviseReason = !workflowView
    ? commonTexts.operationPending
    : workflowView.canRevise
      ? null
      : !workflowView.treatmentApproved
        ? scenarioTexts.workflow.approveTreatmentReason
        : workflowView.proposal?.status === 'ready'
          ? scenarioTexts.workflow.resolveProposal
          : scenarioTexts.workflow.agentBusy;

  return (
    <Stack spacing={2} inert={busy || undefined} aria-busy={busy} sx={{ width: '100%', minWidth: 0, pb: 8 }}>
      <PageActionBar barRef={barRef}>
        <ScenarioToolbar
          numberInputsValid={scenario.numberInputsValid}
          scenes={scenes}
          busy={busy || workflow.busy}
          hasShots={hasShots}
          scenesDirty={scenesDirty}
          foldersOnly={scenario.foldersOnly}
          referencesStale={view.referencesStale}
          problems={problems}
          saveScenes={saveScenes}
          keepUseless={keepUseless}
        />
      </PageActionBar>
      {scenario.draftBackup.offer ? (
        <DraftRestoreAlert offer={scenario.draftBackup.offer} onRestore={scenario.draftBackup.restore} onDiscard={scenario.draftBackup.discard} />
      ) : null}
      <ScenesSaveDialog request={saveRequest} busy={busy} onConfirm={(keep) => void confirmSaveScenes(keep)} onClose={cancelSaveScenes} />
      {warnings.length ? (
        <Alert severity="warning">
          <LinkedText text={warnings.join(' ')} disabledReason={unsavedDraftsReason(scenesDirty)} />
        </Alert>
      ) : null}
      <ScenarioSteps saved={view.scenes} workflow={workflow.view} dirty={scenesDirty} inputProblem={scenario.scenesInputProblem} />
      <PreviousClipsEditor
        key={`previous-${scenario.project}`}
        folders={scenario.folders}
        onChange={scenario.setFolders}
        onPick={scenario.pickPreviousFolder}
        locked={workflow.busy}
        defaultExpanded={!hasShots || scenario.folders.length > 0}
      />
      <ScenarioWorkflowPanel
        key={scenario.project}
        project={scenario.project}
        workflow={workflow}
        saved={view.scenes}
        selected={selected}
        hasShots={hasShots}
        scenesDirty={scenesDirty}
        editorBusy={busy}
        draftSaveProblem={scenario.numberInputsValid ? undefined : scenarioTexts.toolbar.fixNumberInput}
        scenesInputProblem={scenario.scenesInputProblem}
        reviseRequest={reviseRequest}
        shots={(view?.scenes?.scenes ?? []).map((shot) => ({ id: shot.id, action: shot.action }))}
        onResolveDrafts={scenario.resolveWorkflowDrafts}
      />
      <ScenarioCheckPanel
        key={`check-${scenario.project}`}
        check={check}
        blockedReason={busy || workflow.pending ? commonTexts.operationPending : null}
        reviseReason={reviseReason}
        focus={checkFocus}
        onRevise={(ids, note, issue) => setReviseRequest((current) => ({ ids, note, issue, seq: (current?.seq ?? 0) + 1 }))}
        scenesDirty={scenesDirty}
        editorBusy={busy}
        draftSaveProblem={scenario.numberInputsValid ? undefined : scenarioTexts.toolbar.fixNumberInput}
        entityName={(id) => cast?.entities.find((entity) => entity.id === id)?.name ?? id}
        onOpenShot={(shot, issue) =>
          issue.group === 'state'
            ? openShotState(
                shot,
                issue.entities.find((id) => id !== 'world'),
                'before'
              )
            : scenario.openShot(shot)
        }
        onResolveDrafts={scenario.resolveWorkflowDrafts}
      />
      {workflow.busy && (
        <Alert severity="warning">
          {/* Блокировка держится и пока готовое предложение ждёт решения, а не только во время работы агента. */}
          {workflow.view?.proposal?.status === 'ready' ? scenarioTexts.page.proposalEditingPaused : scenarioTexts.page.agentEditingPaused}
        </Alert>
      )}
      <Stack spacing={2} inert={workflow.busy || undefined} aria-busy={workflow.busy} sx={{ minWidth: 0 }}>
        {!scenes ? (
          <Paper variant="outlined" sx={{ p: 3 }}>
            <Typography color="text.secondary">{scenarioTexts.treatment.emptyHint}</Typography>
            <Stack direction="row" spacing={1} sx={{ mt: 2, flexWrap: 'wrap' }}>
              <ActionButton
                startIcon={<TimelineIcon />}
                onClick={partsFromTiming}
                disabled={busy || !view.timing}
                disabledReason={busy ? commonTexts.operationPending : scenarioTexts.prerequisites.timing}
              >
                {scenarioTexts.toolbar.partsFromTiming}
              </ActionButton>
              <Button startIcon={<AddIcon />} color="success" onClick={scenario.createScenario}>
                {scenarioTexts.treatment.createManually}
              </Button>
            </Stack>
          </Paper>
        ) : (
          <ScenarioPartsEditor
            resetKey={scenario.editorResetKey}
            onNumberValidityChange={scenario.setNumberValidity}
            scenes={scenes}
            setScenes={setScenes}
            expanded={partsOpen ?? !hasShots}
            onToggle={setPartsOpen}
            entityOptions={entityOptions}
            duration={duration}
            problems={hasShots ? [] : problems}
            busy={busy}
            hasTiming={!!view.timing}
            updatePart={updatePart}
            partsFromTiming={partsFromTiming}
          />
        )}
        {scenes && hasShots ? (
          <SceneRegistry
            onNumberValidityChange={scenario.setNumberValidity}
            busy={busy || workflow.busy}
            resetKey={scenario.editorResetKey}
            stickyTop={stickyTop}
            scenes={scenes}
            setScenes={setScenes}
            selected={selected}
            setSelected={setSelected}
            revealShot={revealShot}
            onRevealed={clearReveal}
            onOpenShotState={openShotState}
            leaveReason={unsavedDraftsReason(scenesDirty)}
            saveButton={
              <ScenarioSaveButton
                state={{
                  numberInputsValid: scenario.numberInputsValid,
                  scenes,
                  busy: busy || workflow.busy,
                  hasShots,
                  scenesDirty,
                  foldersOnly: scenario.foldersOnly,
                  referencesStale: view.referencesStale,
                  problems
                }}
                saveScenes={saveScenes}
              />
            }
            problems={problems}
            duration={duration}
            brief={brief}
            cast={cast}
            entityOptions={entityOptions}
            referenceOptions={referenceOptions}
            propertiesOf={propertiesOf}
            notify={notify}
            acceptedShots={workflow.view?.acceptedShots}
            lines={view.timing?.lines}
            lyrics={view.lyrics}
            maxVideoSeconds={maxVideoSeconds(view.videoProvider)}
            shotNotice={
              selected && shotIssues.length ? (
                <Alert
                  severity="warning"
                  action={
                    <ActionButton
                      size="small"
                      color="inherit"
                      startIcon={<ArrowUpwardIcon />}
                      title={scenarioTexts.check.toReportHint}
                      onClick={() => setCheckFocus((current) => ({ index: shotIssues[0].index, seq: (current?.seq ?? 0) + 1 }))}
                    >
                      {scenarioTexts.check.toReport}
                    </ActionButton>
                  }
                >
                  <AlertTitle>{scenarioTexts.check.shotNotice({ shot: selected })}</AlertTitle>
                  {shotIssues.map(({ issue, index }) => (
                    <Typography key={index} variant="body2">
                      {scenarioTexts.check.severities[issue.severity]} · {issue.title}
                    </Typography>
                  ))}
                </Alert>
              ) : null
            }
          />
        ) : scenes ? (
          <Paper variant="outlined" sx={{ p: 3 }}>
            <Typography color="text.secondary">{scenarioTexts.page.noShots}</Typography>
          </Paper>
        ) : null}
      </Stack>
    </Stack>
  );
}
