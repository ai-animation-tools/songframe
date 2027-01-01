import { commonTexts } from '@shared/texts/common';
import RefreshIcon from '@mui/icons-material/Refresh';
import { productionTexts } from '@shared/texts/production';
/** Производство: список планов и путь выбранного плана с решениями, просмотром материалов запроса и подтверждением платной отправки. */
import { useState, type ReactElement } from 'react';
import { usePageLoading } from '../../components/PageLoader';
import { Alert, Button, Box, Paper, Stack, Typography } from '@mui/material';
import { AiProblemAlert, ListDetailLayout } from '../../components';
import {
  AcceptResultDialog,
  DerivedShotPanel,
  FragmentPreviewDialog,
  ProductionPath,
  ProductionOperationNotice,
  ProductionShotCard,
  ProductionShotList,
  ProductionToolbar,
  RegenerateDialog,
  SendRequestDialog
} from './components';
import { EditVideoDialog } from './components/EditVideoDialog';
import { OwnVideoDialog } from './components/OwnVideoDialog';
import { VideoGuideDialog, type VideoGuideSetup } from './components/VideoGuideDialog';
import type { ProductionEditInput } from '@shared/production-workflow';
import type { ManualVideo, OwnVideoGeneration } from '@shared/types';
import { useApp } from '../../state';
import { useProductionPage } from './useProductionPage';
import { attemptOriginals, unacceptedResults } from './decisions';
import { attemptLabel, type PlanPath } from './planPath';
import { PageActionBar } from '../../components/PageActionBar';
import DeleteForeverIcon from '@mui/icons-material/DeleteForever';
import { DestructiveButton } from '../../components/DestructiveButton';
import { useStickyTop } from '../../hooks/useStickyTop';
import { ANCHORS } from '../../components/linkTargets';
import { LinkedText } from '../../components/LinkedText';
import { BUSY_REASON } from './constants';
import { shotFrameSource } from './components/ShotFrameDialog';

export function ProductionPage(): ReactElement {
  const [path, setPath] = useState<{ key: string; value: PlanPath } | null>(null);
  const [fragmentOpen, setFragmentOpen] = useState(false);
  // Окно своего видео плана: план, идёт ли запуск загрузки и отказ Go при последней попытке.
  // replaceDir — замена видео, загруженного вручную в эту попытку, а не новая попытка своего видео.
  const [ownVideo, setOwnVideo] = useState<{ shot: string; busy: boolean; error: string | null; replaceDir?: string } | null>(null);
  // Окно новой попытки из видео: свой эталон, результат попытки или принятый комплект (пустой packageDir).
  const [editVideo, setEditVideo] = useState<{ shot: string; packageDir: string; external?: VideoGuideSetup; busy: boolean; error: string | null } | null>(
    null
  );
  const { describeError, notify } = useApp();
  const {
    project,
    loadError,
    reload,
    view,
    selected,
    setSelected,
    noteFor,
    setNoteFor,
    busyFor,
    operationFor,
    reportWorkflowBusy,
    workflowBusyFor,
    packageSelection,
    selectedPackage,
    newAttempt,
    selectPackage,
    filter,
    setFilter,
    acceptance,
    acceptBusy,
    closeAccept,
    confirmAccept,
    markAcceptEdited,
    updateAcceptOptions,
    openAccept,
    openRecut,
    acceptAfterUpload,
    captureNavigation,
    confirmSend,
    setConfirmSend,
    confirmRequest,
    confirmRegenerate,
    setConfirmRegenerate,
    discardPackage,
    retryWithFrames,
    retryFirstFrame,
    discardBroken,
    load,
    shot,
    visible,
    act,
    decide,
    reopenFrame,
    restoreFrame,
    replaceFrame,
    replaceFrameWith,
    keepPackageForScene,
    keepAcceptedForScene,
    setKeyframeNote,
    selectImage
  } = useProductionPage();

  // Отступ закреплённого блока и прокрутки к карточке: шапка, панель действий и зазор сетки.
  const { barRef: toolbarRef, stickyTop } = useStickyTop([view]);

  // Пока данные страницы не готовы, общий прелоадер оболочки показывает индикатор.
  usePageLoading(!view && !loadError);
  // Причина чтения остаётся рядом с прежними данными; повтор не сбрасывает открытые формы.
  const readFailure = loadError ? (
    <Alert
      severity="error"
      action={
        !view ? (
          <Button startIcon={<RefreshIcon />} onClick={() => void reload()}>
            {commonTexts.refresh}
          </Button>
        ) : undefined
      }
    >
      <LinkedText text={loadError} />
    </Alert>
  ) : null;
  if (!view) return readFailure ?? <></>;
  const operation = selectedPackage ? operationFor(selectedPackage.dir) : null;
  // Смена плана или попытки сбрасывает черновики пути и устаревшую фразу шапки.
  const pathKey = `${project}:${shot?.id ?? ''}:${packageSelection}`;
  /**
   * Своё видео: отказ Go (не MP4, план занят) остаётся в окне; после запуска открывается новая попытка,
   * а по завершении загрузки — окно приёмки (с заменой принятого комплекта, если он есть). Входы генерации и промпт
   * передаются только новой попытке: замена загруженного видео их не меняет.
   */
  const uploadOwnVideo = async (video: ManualVideo, generation: OwnVideoGeneration): Promise<void> => {
    if (!ownVideo) return;
    const target = ownVideo.shot;
    const replaceDir = ownVideo.replaceDir;
    // Намерение проверяется от нажатия: поздний ответ после ухода и возврата не трогает новый ввод.
    const currentNavigation = captureNavigation();
    const pendingDialog = { shot: target, busy: true, error: null, replaceDir };
    setOwnVideo(pendingDialog);
    try {
      if (replaceDir) {
        const job = await window.api.production.replaceManual(project, replaceDir, video);
        setOwnVideo((current) => (current === pendingDialog ? null : current));
        if (currentNavigation()) {
          acceptAfterUpload(job, replaceDir, target);
        }
        await act(productionTexts.ownVideo.replaceStarted, async () => job, replaceDir, target);
        return;
      }
      const started = await window.api.production.attachOwnVideo(project, target, video, generation);
      setOwnVideo((current) => (current === pendingDialog ? null : current));
      if (currentNavigation()) {
        selectPackage(started.packageDir);
        acceptAfterUpload(started.job, started.packageDir, target);
      }
      await act(productionTexts.ownVideo.started, async () => started.job, started.packageDir, target);
    } catch (error) {
      // Поздний ответ освобождает только своё окно, не закрывая и не переписывая новый черновик.
      setOwnVideo((current) => (current === pendingDialog ? { ...pendingDialog, busy: false, error: describeError(error) } : current));
    }
  };

  /**
   * Правка готового видео: Go вырезает участок и создаёт новую попытку; отказ остаётся в окне, после успеха страница
   * открывает новую попытку на шаге «Видеопромпт».
   */
  const createEdit = async (input: ProductionEditInput): Promise<void> => {
    if (!editVideo) return;
    // Как загрузка своего видео: ответ долгой обработки принадлежит окну и намерению в момент нажатия.
    const currentNavigation = captureNavigation();
    const pendingDialog = { ...editVideo, busy: true, error: null };
    setEditVideo(pendingDialog);
    try {
      const created = await window.api.productionWorkflow.createEdit(input);
      setEditVideo((current) => (current === pendingDialog ? null : current));
      if (currentNavigation() && created.packageDir) selectPackage(created.packageDir);
      await load();
      notify(editVideo.external ? productionTexts.videoGuide.started : productionTexts.editVideo.started, 'success');
    } catch (error) {
      setEditVideo((current) => (current === pendingDialog ? { ...pendingDialog, busy: false, error: describeError(error) } : current));
    }
  };

  return (
    <Stack spacing={2} sx={{ width: '100%', minWidth: 0, pb: 8, '--shot-card-scroll-margin': `${stickyTop}px` }}>
      <PageActionBar barRef={toolbarRef}>
        <ProductionToolbar view={view} filter={filter} onFilter={setFilter} onRefresh={() => void reload()} />
      </PageActionBar>
      {readFailure}
      {/* План из опор собирается приложением: сервис видео ему не нужен. */}
      {!shot?.derivedFrom ? <AiProblemAlert kinds={shot?.staticShot ? ['agent', 'image'] : ['agent', 'image', 'video']} /> : null}
      {view.problems.length ? (
        <Alert severity="warning">
          <LinkedText text={view.problems.join(' ')} />
        </Alert>
      ) : null}
      {/* Папку без читаемого описания не всегда удаётся сопоставить с планом. */}
      {view.broken.map((item) => (
        <Alert
          key={item.dir}
          severity="error"
          sx={{ overflowWrap: 'anywhere' }}
          action={
            <DestructiveButton
              label={productionTexts.productionPage.deleteFolder}
              description={productionTexts.productionPage.deleteFolderDescription({ relative: item.relative })}
              confirmLabel={productionTexts.productionPage.deleteFolder}
              startIcon={<DeleteForeverIcon />}
              disabled={busyFor(item.dir)}
              disabledReason={BUSY_REASON}
              onConfirm={() => discardBroken(item)}
            />
          }
        >
          {productionTexts.productionPage.brokenHint({ relative: item.relative, reason: item.reason })}
        </Alert>
      ))}
      {shot?.derivedFrom || shot?.staticShot ? null : !Object.values(view.tools.providers).every(Boolean) ? (
        <Alert severity="info">{productionTexts.productionPage.paidProviderMissing}</Alert>
      ) : null}

      {/* Пока планов нет, предупреждение выше объясняет следующий шаг без пустых панелей выбора. */}
      {view.shots.length ? (
        <>
          {/* Ширина списка меняется разделителем и запоминается: на широком мониторе карточки встают в несколько колонок. */}
          <ListDetailLayout
            storageKey="songframe.production.list-width"
            defaultWidth={280}
            stickyTop={stickyTop}
            list={<ProductionShotList shots={visible} selected={selected} onSelect={setSelected} filter={filter} onResetFilter={() => setFilter('all')} />}
            detail={
              shot ? (
                <Stack spacing={2}>
                  {operation ? <ProductionOperationNotice operation={operation} stickyTop={stickyTop} /> : null}
                  <ProductionShotCard
                    shot={shot}
                    busy={busyFor('') || !!shot.packages.find((pkg) => busyFor(pkg.dir) || workflowBusyFor(pkg.dir))}
                    operation={operationFor()}
                    onRegenerate={(id) => setConfirmRegenerate({ shot: id })}
                    selectedPackage={packageSelection}
                    onOpenPackage={selectPackage}
                    now={shot.derivedFrom || path?.key !== pathKey ? null : { text: path.value.now, tone: path.value.tone }}
                    onNewAttempt={shot.derivedFrom || (!shot.packages.length && !shot.asset) ? undefined : () => selectPackage('__new__')}
                    onOwnVideo={shot.derivedFrom || shot.staticShot ? undefined : () => setOwnVideo({ shot: shot.id, busy: false, error: null })}
                    onDiscardAttempt={discardPackage}
                    onRetryWithFrames={retryWithFrames}
                    onRetryFirstFrame={retryFirstFrame}
                    onFragment={() => setFragmentOpen(true)}
                    project={project}
                    onSpendChanged={() => void load()}
                    onKeepAccepted={() => keepAcceptedForScene(shot.id)}
                  />

                  {shot.derivedFrom ? (
                    <DerivedShotPanel key={`${project}:${shot.id}`} project={project} shot={shot.id} onApplied={load} />
                  ) : (
                    <Box tabIndex={-1} data-anchor={ANCHORS.productionWorkflow}>
                      <ProductionPath
                        key={pathKey}
                        project={project}
                        shot={shot}
                        pkg={selectedPackage}
                        packageSelection={packageSelection}
                        orderRunning={operation?.job?.kind === 'submit' && operation.job.status === 'running'}
                        newAttempt={newAttempt}
                        onNewAttempt={shot.derivedFrom || (!shot.packages.length && !shot.asset) ? undefined : () => selectPackage('__new__')}
                        note={selectedPackage ? noteFor(selectedPackage) : ''}
                        setNote={(value) => selectedPackage && setNoteFor(selectedPackage, value)}
                        busy={busyFor('') || (!!selectedPackage && busyFor(selectedPackage.dir))}
                        busyReason={BUSY_REASON}
                        providers={view.tools.providers}
                        speechBusy={!!selectedPackage && (busyFor(selectedPackage.dir) || workflowBusyFor(selectedPackage.dir))}
                        onBusyChange={(value) => reportWorkflowBusy(packageSelection, value)}
                        onApplied={async (dir) => {
                          if (dir) selectPackage(dir);
                          await load();
                        }}
                        onPath={(value) => setPath({ key: pathKey, value })}
                        onDecide={(verdict, noteScope, after) => selectedPackage && decide(selectedPackage, verdict, noteScope, after)}
                        onReopenFrame={(frame, note, scope) => (selectedPackage ? reopenFrame(selectedPackage, frame, note, scope) : Promise.resolve(false))}
                        onRestoreFrame={(frame, variant) => selectedPackage && restoreFrame(selectedPackage, frame, variant)}
                        onReplaceFrame={(frame) => selectedPackage && void replaceFrame(selectedPackage, frame)}
                        onReplaceFrameWith={async (frame, path) => {
                          return selectedPackage ? replaceFrameWith(selectedPackage, frame, path) : false;
                        }}
                        shotFrames={shotFrameSource(project, view.shots, shot.id)}
                        defaultMethod={shot.packages.at(-1)?.generationMethod === 'references' ? 'references' : 'keyframes'}
                        onKeepForScene={() => selectedPackage && keepPackageForScene(selectedPackage)}
                        onSetKeyframeNote={(id, active) => selectedPackage && setKeyframeNote(selectedPackage, id, active)}
                        onSubmit={() => setConfirmSend(selectedPackage)}
                        onSelectImage={(index) => selectedPackage && selectImage(selectedPackage, index)}
                        onAccept={() => selectedPackage && openAccept(selectedPackage, !!shot.asset, shot.lipsync)}
                        onRecut={() => openRecut(shot)}
                        onRegenerate={() => selectedPackage && setConfirmRegenerate({ shot: shot.id, source: selectedPackage })}
                        onContactSheet={() =>
                          selectedPackage &&
                          act(
                            productionTexts.productionPage.summaryStarted,
                            () => window.api.production.contactSheet(project, selectedPackage.dir),
                            selectedPackage.dir
                          )
                        }
                        onResume={() =>
                          selectedPackage &&
                          act(
                            productionTexts.productionPage.resumeStarted,
                            () => window.api.production.resume(project, selectedPackage.dir),
                            selectedPackage.dir
                          )
                        }
                        onAttachResult={(files, partial) =>
                          selectedPackage &&
                          act(
                            productionTexts.productionPage.importStarted,
                            () => window.api.production.attachResult(project, selectedPackage.dir, files, partial),
                            selectedPackage.dir
                          )
                        }
                        onAttachManual={(video) =>
                          selectedPackage &&
                          act(
                            productionTexts.manualGeneration.started,
                            async () => {
                              const currentNavigation = captureNavigation();
                              const job = await window.api.production.attachManual(project, selectedPackage.dir, video);
                              if (currentNavigation()) acceptAfterUpload(job, selectedPackage.dir, shot.id);
                              return job;
                            },
                            selectedPackage.dir
                          )
                        }
                        onNotCreated={() =>
                          selectedPackage &&
                          act(
                            productionTexts.productionPage.submissionReset,
                            () => window.api.production.markNotCreated(project, selectedPackage.dir),
                            selectedPackage.dir
                          )
                        }
                        onSpeechPrepared={load}
                        onOwnVideo={() => setOwnVideo({ shot: shot.id, busy: false, error: null })}
                        onVideoGuide={(external) => setEditVideo({ shot: shot.id, packageDir: '', external, busy: false, error: null })}
                        onEditVideo={(packageDir) => setEditVideo({ shot: shot.id, packageDir, busy: false, error: null })}
                        onReplaceVideo={() => selectedPackage && setOwnVideo({ shot: shot.id, busy: false, error: null, replaceDir: selectedPackage.dir })}
                      />
                    </Box>
                  )}
                </Stack>
              ) : null
            }
          />
          {shot ? null : (
            <Paper variant="outlined" sx={{ p: 3 }}>
              <Typography color="text.secondary">{productionTexts.productionPage.chooseShot}</Typography>
            </Paper>
          )}
        </>
      ) : null}

      {ownVideo ? (
        <OwnVideoDialog
          key={`${project}:${ownVideo.shot}`}
          shot={ownVideo.shot}
          replace={!!ownVideo.replaceDir}
          unaccepted={unacceptedResults(view.shots.find((item) => item.id === ownVideo.shot)?.packages ?? [], ownVideo.replaceDir)}
          originals={attemptOriginals(view.shots.find((item) => item.id === ownVideo.shot)?.packages ?? [], ownVideo.replaceDir)}
          busy={ownVideo.busy}
          error={ownVideo.error}
          onClose={() => setOwnVideo(null)}
          onUpload={(video, generation) => void uploadOwnVideo(video, generation)}
        />
      ) : null}

      {editVideo?.external ? (
        <VideoGuideDialog
          key={`${project}:${editVideo.shot}`}
          project={project}
          shot={editVideo.shot}
          setup={editVideo.external}
          busy={editVideo.busy}
          error={editVideo.error}
          onClose={() => setEditVideo(null)}
          onCreate={(input) => void createEdit(input)}
        />
      ) : editVideo ? (
        <EditVideoDialog
          key={`${project}:${editVideo.shot}:${editVideo.packageDir}`}
          project={project}
          shot={editVideo.shot}
          packageDir={editVideo.packageDir}
          shotFrames={shotFrameSource(project, view.shots, editVideo.shot)}
          busy={editVideo.busy}
          error={editVideo.error}
          onClose={() => setEditVideo(null)}
          onCreate={(input) => void createEdit(input)}
        />
      ) : null}

      {/* Ключ по проекту: задание и выбор фрагмента не переходят в другой проект. */}
      <FragmentPreviewDialog
        key={project}
        open={fragmentOpen}
        project={project}
        shots={view.shots}
        initialShot={selected}
        onClose={() => setFragmentOpen(false)}
      />

      <SendRequestDialog
        key={`${project}:${confirmSend?.dir ?? ''}:${confirmSend?.decisionToken ?? ''}:${confirmSend ? 'open' : 'closed'}`}
        project={project}
        pkg={confirmSend}
        busy={!!confirmSend && busyFor(confirmSend.dir)}
        onClose={() => setConfirmSend(null)}
        onConfirm={confirmRequest}
      />

      <RegenerateDialog
        shot={confirmRegenerate?.shot ?? null}
        attempt={confirmRegenerate?.source && attemptLabel(confirmRegenerate.source)}
        problem={
          confirmRegenerate?.source ? confirmRegenerate.source.retryProblem : view.shots.find((item) => item.id === confirmRegenerate?.shot)?.regenerateProblem
        }
        onClose={() => setConfirmRegenerate(null)}
        onConfirm={() => {
          const { shot: id, source } = confirmRegenerate!;
          setConfirmRegenerate(null);
          void act(productionTexts.productionPage.retryStarted, () => window.api.production.regenerate(project, id, source?.dir), '', id);
        }}
      />

      <AcceptResultDialog
        key={acceptance?.id}
        kind={acceptance?.recut ? 'recut' : 'accept'}
        target={acceptance?.target ?? null}
        options={acceptance?.options ?? { mode: 'full' }}
        busy={acceptBusy}
        error={acceptance?.error}
        onOptions={updateAcceptOptions}
        onDraftEdit={markAcceptEdited}
        onClose={closeAccept}
        onPreview={
          acceptance?.recut
            ? (options) => window.api.production.recutPreview(project, acceptance.target.shot, options)
            : acceptance
              ? (options) => window.api.production.cutPreview(project, acceptance.target.dir, options)
              : undefined
        }
        onConfirm={() => void confirmAccept()}
      />
    </Stack>
  );
}
