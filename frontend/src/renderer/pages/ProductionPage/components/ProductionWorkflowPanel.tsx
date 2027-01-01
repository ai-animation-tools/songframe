import { productionTexts } from '@shared/texts/production';
/**
 * Работа агента в шагах пути: задание, предложение, следующее действие и доработка. Запрос видео
 * (следующий этап request) собирает приложение без агента: кнопка «Подготовить запрос» обычная.
 * Путь показывает панель в нескольких шагах, и каждая часть живёт в шаге своего этапа (parts):
 * задание и его предложение — в шаге этапа задания, доработка — в шаге этапа, который она переделает,
 * следующее действие — в текущем шаге. Предложение решается целиком в окне сравнения; на самом
 * шаге его текст не повторяется.
 */
import { useCallback, useEffect, useRef, useState, type ReactElement } from 'react';
import { Alert, Button, MenuItem, Stack, TextField, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import EditIcon from '@mui/icons-material/Edit';
import EditNoteIcon from '@mui/icons-material/EditNote';
import ReceiptLongOutlinedIcon from '@mui/icons-material/ReceiptLongOutlined';
import VideoFileOutlinedIcon from '@mui/icons-material/VideoFileOutlined';
import type {
  ProductionAttemptMethod,
  ProductionPass,
  ProductionShootingChoices,
  ProductionShootingOption,
  ProductionWorkflowStart,
  ProductionSheet
} from '@shared/production-workflow';
import type { PackageView } from '@shared/types';
import { DEFAULT_KEYFRAME_LIMIT, keyframeLimit, mediaProviderInfo } from '@shared/media-providers';
import { AgentButton } from '../../../components';
import { ActionButton } from '../../../components/ActionButton';
import { AgentJobCard } from '../../../components/AgentJobCard';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import type { ProductionWorkflow } from '../useProductionWorkflow';
import { ProductionProposalDialog } from './ProductionProposalDialog';
import { ProductionFrameGenerationConfirm } from './ProductionFrameGenerationButton';
import type { ShotFrameSource } from './ShotFrameDialog';
import { SheetEditor } from './ReferenceSheet';
import { ReferencesMethodChoice, type AttemptMethod } from './ReferencesMethodChoice';
import { LinkedText } from '../../../components/LinkedText';
import { BUSY_REASON } from '../constants';
import { useApp } from '../../../state';
import { ShootingAdvicePanel } from './ShootingAdvicePanel';
import { ShootingModelChoice, shootingModelProblem } from './ShootingModelChoice';
import type { VideoGuideSetup } from './VideoGuideDialog';

/** Подпись следующего прохода агента: кнопка называет шаг, а не «продолжить». */
const CONTINUE_LABELS: Partial<Record<ProductionPass, string>> = {
  prompt: productionTexts.productionWorkflowPanel.continuePrompt
};

/**
 * Видеопромпт, который новая попытка с теми же опорами перенесла из прежней и по которому ещё ничего не решено:
 * главное действие — утвердить его как есть, агент его только переписывает.
 */
export interface CarriedPrompt {
  /** Почему утвердить нельзя (занятость, промпт длиннее предела провайдера); null — можно. */
  approveReason: string | null;
  onApprove(): void;
}

/** Какие части панели показывает этот её экземпляр; без раскладки — все. */
export interface WorkflowPanelParts {
  /** Проблемы попытки и следующее действие агента: текущий шаг пути. */
  current: boolean;
  /** Карточка последнего задания и окно его предложения: шаг этапа задания. */
  job: boolean;
  /** Доработка с замечанием: шаг этапа, который она переделает (reviseStage). */
  revise: boolean;
  /** Ошибка запуска: шаг, откуда запускали, иначе шаг задания. */
  error: boolean;
}

const ALL_PARTS: WorkflowPanelParts = { current: true, job: true, revise: true, error: true };

export function ProductionWorkflowPanel({
  workflow,
  shotFrames,
  shownProblem,
  packageDir,
  decisionToken,
  decision,
  packageBusy,
  questionOpen = false,
  reviseOpen,
  reviseOpener = true,
  onReviseOpen,
  onAcceptProposal,
  onReviseProposal,
  onWriteOwn,
  onOwnVideo,
  onVideoGuide,
  onBeforePrepare,
  descriptionReason,
  defaultMethod,
  onMethodChange,
  parts = ALL_PARTS,
  carriedPrompt,
  onLaunch
}: {
  shotFrames?: ShotFrameSource;
  workflow: ProductionWorkflow;
  /** Эту причину уже показывает текущий шаг над опорами. */
  shownProblem?: string | null;
  packageDir: string | undefined;
  decisionToken?: string;
  decision?: PackageView['decision'];
  packageBusy: boolean;
  /** На шаге открыт вопрос попытки: действия агента ждут ответа и не показываются. */
  questionOpen?: boolean;
  reviseOpen: boolean;
  /** Показывать ли кнопку, открывающую поле замечания; false — её показывает шаг рядом со своими действиями. */
  reviseOpener?: boolean;
  onReviseOpen(open: boolean): void;
  /** Принять предложение; у видеопромпта с переводом — с вариантом, выбранным к отправке. */
  onAcceptProposal(): Promise<boolean>;
  onReviseProposal(note: string): Promise<boolean>;
  /**
   * Свой текст без агента: описание для плана без попытки (рядом с «Подготовить описание»; method — выбранный способ новой
   * попытки) или видеопромпт, когда следующий этап попытки — промпт (рядом с его подготовкой агентом).
   */
  onWriteOwn?(method?: ProductionAttemptMethod, sheet?: ProductionSheet, shootingModel?: string): void;
  /** Своё готовое видео плана без описания, опор и промпта: рядом с подготовкой описания у плана без попытки. */
  onOwnVideo?(): void;
  /** Открыть окно видео-эталона для новой попытки. */
  onVideoGuide?(setup: VideoGuideSetup): void;
  /**
   * Проверка перед подготовкой описания агентом (сохранённые образы героев): вызывает proceed сразу или после ответа;
   * looks — выбранные герои с образами, если образов больше, чем примет модель; references — выбран способ «По референсам».
   */
  onBeforePrepare?(proceed: (looks?: string[]) => void, references: boolean, shootingModel?: string): void;
  /** Почему описание сейчас не начинается (идёт проверка перед ним); null — можно. */
  descriptionReason?: string | null;
  /** Способ последней попытки плана: с него начинается выбор способа новой попытки; нет — по опорам. */
  defaultMethod?: AttemptMethod;
  onMethodChange?(method: AttemptMethod): void;
  parts?: WorkflowPanelParts;
  /** Перенесённый неутверждённый видеопромпт, когда следующий этап — промпт; без него — обычная подготовка агентом. */
  carriedPrompt?: CarriedPrompt;
  /** Запуск агента из этого экземпляра: путь показывает ошибку запуска рядом с нажатой кнопкой. */
  onLaunch?(): void;
}): ReactElement {
  // Замечание к опоре уже в списке замечаний и уходит в создание опоры: в поле доработки агентом его не подставляем.
  const savedNote = decision?.verdict === 'revise' && decision.stage !== 'keyframes_review' ? (decision.note ?? '') : '';
  // Возврат уже содержит замечание: для явного запуска агенту не нужно вводить его второй раз.
  const [noteDraft, setNoteDraft] = useState<{ token?: string; text: string }>({ token: decisionToken, text: savedNote });
  const note = noteDraft.token === decisionToken ? noteDraft.text : savedNote;
  const setNote = (text: string): void => setNoteDraft({ token: decisionToken, text });
  const [confirmFrameRetry, setConfirmFrameRetry] = useState(false);
  const [validation, setValidation] = useState<string | null>(null);
  const view = workflow.view;
  const { describeError } = useApp();
  const proposal = view?.proposal;
  // К выбору съёмки возвращаемся, когда у предыдущего предложения уже нечего решать.
  const reviewable = !!proposal && proposal.status !== 'running' && proposal.status !== 'applied';
  const canAct = !!view && !view.paid && !questionOpen && !view.job?.status.match(/running/) && !reviewable;
  const problems = view?.problems.filter((problem) => problem !== shownProblem);
  const busy = workflow.busy || packageBusy;
  const framesStage = view?.proposal?.stage === 'frames';
  const reviseArea = useRef<HTMLDivElement>(null);
  // Указания перед видеопромптом необязательны и не записываются в попытку: они идут в задание агента.
  const promptNext = view?.nextStage === 'prompt';
  const [instructionOpen, setInstructionOpen] = useState(false);
  const [instruction, setInstruction] = useState('');
  // Переписывание перенесённого промпта агентом заменит текст, который можно утвердить как есть: сначала подтверждение.
  const [confirmRewrite, setConfirmRewrite] = useState(false);
  const carried = promptNext ? carriedPrompt : undefined;
  // Число опор выбирается перед подготовкой описания; 0 — «авто». Речевой план ручной генерации — всегда одна опора.
  const [keyframes, setKeyframes] = useState(0);
  // Способ новой попытки выбирается до описания среди доступных для плана вариантов.
  const [methodChoice, setMethodChoice] = useState<AttemptMethod | null>(null);
  const selected = methodChoice ?? defaultMethod;
  const method: ProductionAttemptMethod =
    selected === 'sheet' && view?.sheetAvailable ? 'sheet' : selected === 'references' && view?.referencesAvailable ? 'references' : 'keyframes';
  const byVideoGuide = selected === 'videoGuide' && !!view?.externalEditAvailable && !!onVideoGuide;
  const [chosenModel, setChosenModel] = useState<Pick<ProductionShootingOption, 'method' | 'model'> | null>(null);
  const [appliedAdvice, setAppliedAdvice] = useState(false);
  const [choices, setChoices] = useState<ProductionShootingChoices | null>(null);
  const [choicesError, setChoicesError] = useState<string | null>(null);
  const [catalogRevision, setCatalogRevision] = useState(0);
  const reloadChoices = useCallback(() => setCatalogRevision((revision) => revision + 1), []);
  const checkChoices = parts.current && !packageDir && canAct && !view.staticShot && !view.derivedFrom && !view.manual && !view.singleFrame;
  useEffect(() => {
    if (!checkChoices || !view?.project || !view.shot) return;
    let active = true;
    window.api.productionWorkflow.shootingChoices(view.project, view.shot).then(
      (loaded) => {
        if (!active) return;
        setChoices(loaded);
        setChoicesError(null);
      },
      (error: unknown) => active && setChoicesError(describeError(error))
    );
    return () => {
      active = false;
    };
  }, [checkChoices, view?.project, view?.shot, view?.videoProvider, catalogRevision, describeError]);
  const shootingOptions = choices?.options ?? [];
  const shootingModel = !byVideoGuide && chosenModel?.method === method ? chosenModel.model : '';
  const selectionProblem = shootingModelProblem(shootingOptions, method, shootingModel);
  const [sheetDraft, setSheetDraft] = useState<ProductionSheet>({ path: '', notes: '' });
  const sheet = method === 'sheet' ? sheetDraft : undefined;
  const prepareReason = descriptionReason ?? selectionProblem ?? (sheet && !sheet.path ? productionTexts.sheet.required : null);
  const chooseMethod = (method: AttemptMethod): void => {
    setMethodChoice(method);
    setChosenModel(null);
    setAppliedAdvice(false);
    onMethodChange?.(method);
  };
  const applyShootingAdvice = ({ method, model }: ProductionShootingOption, count: number | null): void => {
    chooseMethod(method === 'replace' || method === 'motion' ? 'videoGuide' : method);
    setChosenModel({ method, model });
    if (count !== null) setKeyframes(count);
    setAppliedAdvice(true);
  };
  const byReferences = method === 'references';
  // Плану из опор видео не генерируется: предел провайдера видео к нему не относится. Одна опора — неподвижный
  // кадр с наездом сборки, больше — смены состояний.
  const limit = view?.staticShot ? DEFAULT_KEYFRAME_LIMIT : keyframeLimit(view?.videoProvider);
  useEffect(() => {
    if (reviseOpen) reviseArea.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, [reviseOpen]);
  const errorAlert =
    workflow.error && parts.error ? (
      <Alert severity="error">
        <LinkedText text={workflow.error} />
      </Alert>
    ) : null;
  const start = async (action: ProductionWorkflowStart['action'], looks?: string[]): Promise<void> => {
    if (busy) return;
    if (action === 'revise' && !note.trim()) {
      setValidation(productionTexts.productionWorkflowPanel.noteRequired);
      return;
    }
    setValidation(null);
    onLaunch?.();
    const instructionText = action === 'continue' && promptNext ? instruction.trim() : '';
    await workflow.start({
      action,
      note: action === 'revise' ? note.trim() : instructionText || undefined,
      keyframes: action === 'prepare' && !view?.singleFrame && method === 'keyframes' ? Math.min(keyframes, limit) : undefined,
      looks,
      method: action === 'prepare' && (view?.referencesAvailable || sheet) ? method : undefined,
      sheet: action === 'prepare' ? sheet : undefined,
      ...(action === 'prepare' && !packageDir && shootingModel ? { shootingModel } : {})
    });
  };
  const reviseStage = view?.reviseStage ?? undefined;
  // Сервер разрешает исправить описание при устаревшем кадре источника, даже если
  // следующий шаг — промпт или ещё открыт вопрос. Иначе путь исправления исчезнет из панели.
  const descriptionRevision = reviseStage === 'description';
  // Опора агента применяется сама; окно нужно, только если применить её нельзя.
  const quietFrames = proposal?.stage === 'frames' && proposal.status === 'ready' && !proposal.stale && !workflow.error;
  const requestNext = view?.nextStage === 'request';
  const continueLabel = view?.nextStage ? CONTINUE_LABELS[view.nextStage] : undefined;
  const reason = busy ? BUSY_REASON : !packageDir ? view?.reasons.prepare : view?.reasons.continue;
  const primaryDisabled = busy || !(packageDir ? view?.canContinue : view?.canPrepare);
  return (
    <Stack spacing={1.5}>
      {parts.current && problems?.length ? (
        <Alert severity="warning">
          <LinkedText text={problems.join(' ')} />
        </Alert>
      ) : null}
      {parts.job && view?.job ? (
        <AgentJobCard
          compact
          job={view.job}
          retryKind={framesStage ? 'image' : 'agent'}
          // Повтор опор выполняет программа-исполнитель провайдера изображений проекта, а не выбранный текстовый агент.
          retryProvider={framesStage ? (mediaProviderInfo(view.imageProvider, 'image')?.executor ?? view.job.provider) : undefined}
          onCancel={workflow.cancel}
          onRetry={() => {
            if (busy) return;
            if (framesStage) {
              if (!view.canGenerateFrames) return;
              if (mediaProviderInfo(view.imageProvider, 'image')?.executor) setConfirmFrameRetry(true);
              else void workflow.generateFrames();
              return;
            }
            // Снимок запуска принадлежит предложению Go: шаги панели и перемонтирование его не меняют.
            if (view.retry) {
              onLaunch?.();
              void workflow.start(view.retry);
            } else if (!packageDir && (view.proposal?.stage === 'description' || view.canPrepare)) {
              // У прежнего предложения нет снимка: сначала обычный выбор образов, затем новый запуск.
              if (onBeforePrepare) onBeforePrepare((looks) => void start('prepare', looks), byReferences, shootingModel || undefined);
              else void start('prepare');
            } else void start(view.canContinue ? 'continue' : 'revise');
          }}
        />
      ) : null}
      {parts.job ? (
        <ProductionFrameGenerationConfirm
          provider={view?.imageProvider}
          frame={view?.nextFrame}
          open={confirmFrameRetry}
          disabled={busy || !view?.canGenerateFrames}
          disabledReason={busy ? BUSY_REASON : (view?.reasons.frames ?? view?.reasons.generateFrame)}
          onClose={() => setConfirmFrameRetry(false)}
          onGenerate={() => void workflow.generateFrames()}
        />
      ) : null}
      {parts.job && reviewable && proposal && !quietFrames ? (
        <ProductionProposalDialog
          key={proposal.id}
          proposal={proposal}
          sheet={view?.sheet}
          error={workflow.error}
          provider={view?.job?.provider ?? null}
          videoProvider={view?.videoProvider ?? null}
          promptMaxChars={view?.promptMaxChars}
          busy={busy}
          onApply={onAcceptProposal}
          onRevise={onReviseProposal}
          onDiscard={workflow.discard}
          // Исправления отказа: у новой попытки описание сразу готовится заново тем же выбором опор.
          fixRestarts={!packageDir}
          onFixScenario={async () => {
            if (!(await workflow.fixScenario())) return false;
            if (!packageDir) void start('prepare');
            return true;
          }}
        />
      ) : null}
      {parts.current && canAct && (!packageDir || continueLabel || requestNext) ? (
        <Stack spacing={0.5} sx={{ alignItems: 'flex-start' }}>
          {packageDir && promptNext && instructionOpen ? (
            <TextField
              sx={{ alignSelf: 'stretch' }}
              label={productionTexts.productionWorkflowPanel.instruction}
              multiline
              fullWidth
              minRows={2}
              maxRows={8}
              autoFocus
              disabled={busy}
              helperText={productionTexts.productionWorkflowPanel.instructionHint}
              value={instruction}
              onChange={(event) => setInstruction(event.target.value)}
            />
          ) : null}
          {packageDir ? (
            <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'flex-start', flexWrap: 'wrap' }}>
              {requestNext ? (
                <ActionButton
                  variant="contained"
                  startIcon={<ReceiptLongOutlinedIcon />}
                  disabled={primaryDisabled}
                  disabledReason={reason ?? productionTexts.productionWorkflowPanel.loadingReason}
                  title={view?.sheet ? productionTexts.sheet.requestHint : productionTexts.productionWorkflowPanel.prepareRequestHint}
                  onClick={() => {
                    if (busy) return;
                    onLaunch?.();
                    void workflow.prepareRequest();
                  }}
                >
                  {productionTexts.productionWorkflowPanel.prepareRequest}
                </ActionButton>
              ) : carried ? (
                <>
                  <ActionButton
                    variant="contained"
                    startIcon={<CheckIcon />}
                    disabled={busy || !!carried.approveReason}
                    disabledReason={busy ? BUSY_REASON : carried.approveReason}
                    title={productionTexts.productionWorkflowPanel.approveCarriedHint}
                    onClick={carried.onApprove}
                  >
                    {productionTexts.productionWorkflowPanel.approveCarried}
                  </ActionButton>
                  <AgentButton
                    disabled={primaryDisabled}
                    disabledReason={reason ?? productionTexts.productionWorkflowPanel.loadingReason}
                    title={productionTexts.productionWorkflowPanel.rewriteCarriedHint}
                    onClick={() => setConfirmRewrite(true)}
                  >
                    {productionTexts.productionWorkflowPanel.rewriteCarried}
                  </AgentButton>
                  <ConfirmationDialog
                    open={confirmRewrite}
                    title={productionTexts.productionWorkflowPanel.rewriteCarriedTitle}
                    description={productionTexts.productionWorkflowPanel.rewriteCarriedDescription}
                    confirmLabel={productionTexts.productionWorkflowPanel.rewriteCarried}
                    confirmAgent={{}}
                    confirmDisabled={primaryDisabled}
                    confirmDisabledReason={reason}
                    cancelAutoFocus
                    onClose={() => setConfirmRewrite(false)}
                    onConfirm={() => {
                      setConfirmRewrite(false);
                      void start('continue');
                    }}
                  />
                </>
              ) : (
                <AgentButton
                  variant="contained"
                  disabled={primaryDisabled}
                  disabledReason={reason ?? productionTexts.productionWorkflowPanel.loadingReason}
                  title={productionTexts.productionWorkflowPanel.continueHint}
                  onClick={() => void start('continue')}
                >
                  {continueLabel}
                </AgentButton>
              )}
              {onWriteOwn && promptNext ? (
                // Свой промпт не требует агента: доступен при той же готовности попытки, что и подготовка промпта.
                <ActionButton
                  startIcon={<EditNoteIcon />}
                  title={productionTexts.ownPromptDialog.writeOwnHint}
                  disabled={busy || !view?.canContinue}
                  disabledReason={busy ? BUSY_REASON : (view?.reasons.continue ?? productionTexts.productionWorkflowPanel.loadingReason)}
                  onClick={() => onWriteOwn()}
                >
                  {productionTexts.ownDescriptionDialog.writeOwn}
                </ActionButton>
              ) : null}
            </Stack>
          ) : (
            <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
              {view?.referencesAvailable || view?.sheetAvailable || view?.sheetReason || view?.externalEditAvailable || view?.externalEditUnavailableReason ? (
                <ReferencesMethodChoice
                  view={view}
                  method={byVideoGuide ? 'videoGuide' : method}
                  disabled={busy || !!descriptionReason}
                  onChange={chooseMethod}
                />
              ) : null}
              {checkChoices ? (
                <>
                  {!choices && !choicesError ? (
                    <Typography role="status" variant="body2" color="text.secondary">
                      {productionTexts.shootingChoice.loading}
                    </Typography>
                  ) : null}
                  {choicesError ? <Alert severity="warning">{productionTexts.shootingChoice.choiceError({ reason: choicesError })}</Alert> : null}
                  {choices?.reason && choices.reason !== reason && !view?.problems.includes(choices.reason) ? (
                    <Typography variant="body2" color="text.secondary">
                      {choices.reason}
                    </Typography>
                  ) : null}
                  {byVideoGuide ? null : (
                    <ShootingModelChoice
                      options={shootingOptions}
                      method={method}
                      value={shootingModel}
                      disabled={busy || !!descriptionReason}
                      onChange={(model) => {
                        setChosenModel(model ? { method, model } : null);
                        setAppliedAdvice(false);
                      }}
                    />
                  )}
                  {view && shootingOptions.length ? (
                    <ShootingAdvicePanel
                      project={view.project}
                      shot={view.shot}
                      options={shootingOptions}
                      busy={busy || !!descriptionReason}
                      applied={appliedAdvice && !selectionProblem}
                      onReloadChoices={reloadChoices}
                      onApply={applyShootingAdvice}
                    />
                  ) : null}
                </>
              ) : null}
              {sheet && view ? (
                <SheetEditor project={view.project} shot={view.shot} shotFrames={shotFrames} sheet={sheet} busy={busy} onChange={setSheetDraft} />
              ) : null}
              <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'flex-start', flexWrap: 'wrap' }}>
                {method !== 'keyframes' || byVideoGuide ? null : (
                  <TextField
                    select
                    size="small"
                    sx={{ width: 120 }}
                    label={productionTexts.productionWorkflowPanel.keyframes}
                    // Речевой план ручной генерации делается по одной опоре: выбор заблокирован, причина — в подсказке.
                    value={view?.singleFrame ? 1 : Math.min(keyframes, limit)}
                    disabled={busy || !!view?.singleFrame}
                    title={
                      view?.singleFrame
                        ? productionTexts.productionWorkflowPanel.keyframesManual
                        : productionTexts.productionWorkflowPanel.keyframesHint({ limit })
                    }
                    onChange={(event) => {
                      setKeyframes(Number(event.target.value));
                      setAppliedAdvice(false);
                    }}
                  >
                    {view?.singleFrame ? null : <MenuItem value={0}>{productionTexts.productionWorkflowPanel.keyframesAuto}</MenuItem>}
                    {Array.from({ length: limit }, (_, index) => index + 1).map((count) => (
                      <MenuItem key={count} value={count}>
                        {count}
                      </MenuItem>
                    ))}
                  </TextField>
                )}
                {byVideoGuide ? (
                  <ActionButton
                    variant="contained"
                    startIcon={<VideoFileOutlinedIcon />}
                    disabled={busy}
                    disabledReason={BUSY_REASON}
                    onClick={() => {
                      const guideMode = chosenModel?.method;
                      onVideoGuide?.({
                        options: shootingOptions,
                        ...(guideMode === 'replace' || guideMode === 'motion' ? { mode: guideMode, model: chosenModel?.model } : {})
                      });
                    }}
                  >
                    {productionTexts.videoGuide.configure}
                  </ActionButton>
                ) : (
                  <AgentButton
                    variant="contained"
                    disabled={primaryDisabled || !!prepareReason}
                    disabledReason={prepareReason ?? reason ?? productionTexts.productionWorkflowPanel.loadingReason}
                    title={sheet ? productionTexts.sheet.prepareHint : productionTexts.productionWorkflowPanel.prepareHint}
                    onClick={() =>
                      onBeforePrepare && !sheet
                        ? onBeforePrepare((looks) => void start('prepare', looks), byReferences, shootingModel || undefined)
                        : void start('prepare')
                    }
                  >
                    {productionTexts.productionWorkflowPanel.prepare}
                  </AgentButton>
                )}
                {onWriteOwn && !byVideoGuide ? (
                  // Своё описание не требует агента: доступно при той же готовности плана, что и подготовка.
                  <ActionButton
                    startIcon={<EditNoteIcon />}
                    title={
                      sheet
                        ? productionTexts.sheet.writeHint
                        : byReferences
                          ? productionTexts.ownDescriptionDialog.writeOwnReferencesHint
                          : productionTexts.ownDescriptionDialog.writeOwnHint
                    }
                    disabled={busy || !view?.canPrepare || !!prepareReason}
                    disabledReason={busy ? BUSY_REASON : (prepareReason ?? view?.reasons.prepare ?? productionTexts.productionWorkflowPanel.loadingReason)}
                    onClick={() => onWriteOwn(method, sheet, shootingModel || undefined)}
                  >
                    {productionTexts.ownDescriptionDialog.writeOwn}
                  </ActionButton>
                ) : null}
                {onOwnVideo ? (
                  // Сервис и агент не участвуют: готовность плана проверяет Go при загрузке, отказ показывает окно.
                  <ActionButton
                    startIcon={<VideoFileOutlinedIcon />}
                    title={productionTexts.ownVideo.openHint}
                    disabled={busy || !!descriptionReason}
                    disabledReason={busy ? BUSY_REASON : (descriptionReason ?? null)}
                    onClick={onOwnVideo}
                  >
                    {productionTexts.ownVideo.open}
                  </ActionButton>
                ) : null}
              </Stack>
            </Stack>
          )}
          {packageDir && promptNext && !instructionOpen ? (
            <Button size="small" startIcon={<EditIcon />} disabled={busy} onClick={() => setInstructionOpen(true)}>
              {productionTexts.productionWorkflowPanel.instructionOpen}
            </Button>
          ) : null}
          {primaryDisabled && !byVideoGuide && !busy && reason && !view?.problems.includes(reason) ? (
            <Typography variant="caption" color="text.secondary">
              <LinkedText text={reason} />
            </Typography>
          ) : null}
        </Stack>
      ) : null}
      {/* Пока видеопромпта нет и ничего не возвращено на доработку, дорабатывать нечего: доработка повторила бы
          «Подготовить видеопромпт» с указаниями. */}
      {parts.revise && view?.canRevise && (descriptionRevision || (!(promptNext && decision?.verdict !== 'revise') && !questionOpen)) && !reviewable ? (
        reviseOpen || savedNote ? (
          <Stack spacing={1} ref={reviseArea}>
            <TextField
              label={
                savedNote
                  ? productionTexts.productionWorkflowPanel.savedNote
                  : reviseStage
                    ? reviseStage === 'description' && view?.sheet
                      ? productionTexts.sheet.note
                      : reviseStage === 'description' && view?.generationMethod === 'references'
                        ? productionTexts.productionWorkflowPanel.noteForReferences
                        : productionTexts.productionWorkflowPanel.noteFor[reviseStage]
                    : productionTexts.productionWorkflowPanel.note
              }
              multiline
              fullWidth
              minRows={3}
              maxRows={8}
              autoFocus={!savedNote}
              helperText={productionTexts.productionWorkflowPanel.noteHint}
              value={note}
              onChange={(event) => setNote(event.target.value)}
            />
            {validation ? <Alert severity="warning">{validation}</Alert> : null}
            <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
              <AgentButton
                disabled={busy || !note.trim()}
                disabledReason={busy ? BUSY_REASON : productionTexts.productionWorkflowPanel.noteReason}
                onClick={() => void start('revise')}
              >
                {productionTexts.productionWorkflowPanel.revise}
              </AgentButton>
            </Stack>
          </Stack>
        ) : reviseOpener ? (
          <Button size="small" startIcon={<EditIcon />} sx={{ alignSelf: 'flex-start' }} disabled={busy} onClick={() => onReviseOpen(true)}>
            {reviseStage ? productionTexts.productionWorkflowPanel.reviseOpenFor[reviseStage] : productionTexts.productionWorkflowPanel.reviseOpen}
          </Button>
        ) : null
      ) : null}
      {errorAlert}
    </Stack>
  );
}
