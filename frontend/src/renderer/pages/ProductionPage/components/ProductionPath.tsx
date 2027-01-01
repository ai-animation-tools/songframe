import { productionTexts } from '@shared/texts/production';
import { savedLooksTexts } from '@shared/texts/saved-looks';
/**
 * Вертикальный путь плана: открыт текущий шаг со всем, что нужно сейчас; пройденные шаги свёрнуты в
 * итог и открываются для чтения, будущие приглушены. Путь только компонует блоки: состояние и
 * решения остаются у useProductionPage и useProductionWorkflow, файлы и согласования — у Go.
 */
import { useEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { Alert, Box, Chip, LinearProgress, Paper, Stack, Step, StepButton, StepContent, StepLabel, Stepper, Typography } from '@mui/material';
import { DEFAULT_KEYFRAME_LIMIT, keyframeLimit, mediaProviderInfo, normalizeMediaProvider } from '@shared/media-providers';
import type { KeyframeNoteScope, ManualVideo, PackageView, ShotProduction } from '@shared/types';
import { ReferenceSheet } from './ReferenceSheet';
import type { ProductionAttemptMethod, ProductionPass, ProductionWorkflowView, ProductionSheet } from '@shared/production-workflow';
import { BUSY_REASON } from '../constants';
import { editAttempt, manualGeneration, planPath, questionStep, referencesAttempt, REQUEST_IN_FLIGHT, type PlanPath, type PlanStepKey } from '../planPath';
import { useProductionWorkflow, type ProductionWorkflow } from '../useProductionWorkflow';
import { AcceptedAsset } from './AcceptedAsset';
import { AcceptedKitPanel } from './AcceptedKitPanel';
import { useApp } from '../../../state';
import { FrameActions } from './FrameActions';
import { useFrameCreation } from '../useFrameCreation';
import { ShotFramesLimitAlert } from './InputLimitAlerts';
import UploadFileIcon from '@mui/icons-material/UploadFile';
import { ManualGeneration, ManualGenerationInfo } from './ManualGeneration';
import { PackageDecision } from './PackageDecision';
import { PackageKeyframes } from './PackageKeyframes';
import { PackageEditView } from './PackageEditView';
import { PackageReferences, referenceName } from './PackageReferences';
import { CompositionPanel } from './CompositionPanel';
import { PackageNotices } from './PackageNotices';
import { PackageRequest } from './PackageRequest';
import { PackageResult } from './PackageResult';
import { PackageResume } from './PackageResume';
import { PackageTextSection } from './PackageTextSection';
import { PromptLimitAlert } from './PromptLimitAlert';
import { PromptVariantsText, promptVariantText } from './PromptVariantsText';
import { RequestChangeDialog } from './RequestChangeDialog';
import { ActionButton } from '../../../components/ActionButton';
import { LinkedText } from '../../../components/LinkedText';
import { promptOverLimit } from '../promptLimit';
import AutoFixHighIcon from '@mui/icons-material/AutoFixHigh';
import MovieIcon from '@mui/icons-material/Movie';
import EditNoteIcon from '@mui/icons-material/EditNote';
import EditIcon from '@mui/icons-material/Edit';
import { initialDraft, ownText, type OwnDescriptionDraft } from '../ownDescription';
import { OwnDescriptionDialog } from './OwnDescriptionDialog';
import { OwnPromptDialog } from './OwnPromptDialog';
import { GenerationMethodChoice } from './GenerationMethodChoice';
import { ProductionSpeechPanel, SpeechSlice } from './ProductionSpeechPanel';
import { ProductionWorkflowPanel } from './ProductionWorkflowPanel';
import { StaticShotPanel } from './StaticShotPanel';
import type { ShotFrameSource } from './ShotFrameDialog';
import { useSavedLooksCheck } from '../useSavedLooksCheck';
import type { VideoGuideSetup } from './VideoGuideDialog';

/** Вопросы результата на случай, когда прежний ответ уже записан: решение доступно всегда. */
function resultQuestion(pkg: PackageView): NonNullable<PackageView['pendingDecision']> | null {
  if (pkg.stage !== 'downloaded' && pkg.stage !== 'edit_review') return null;
  return {
    stage: pkg.stage,
    question: productionTexts.planPath.resultQuestion,
    options: pkg.stage === 'downloaded' ? ['accept', 'retry', 'review', 'revise'] : ['accept', 'revise']
  };
}

/** Своё видео не повторяется по запросу и не дорабатывается агентом: у результата остаются приёмка и проба стыков. */
const OWN_VIDEO_EXCLUDED = ['retry', 'revise'];
/**
 * У результата попытки правки нет описания, которое доработал бы агент: «Доработать» на вопросе о результате не
 * предлагается (видеопромпт дорабатывается на его шаге, а другая правка — кнопкой «Исправить деталь»).
 */
function withoutAgentOptions(question: NonNullable<PackageView['pendingDecision']>, pkg: PackageView): NonNullable<PackageView['pendingDecision']> {
  // Запрос финала не редактируется и не повторяется, в том числе после закрытия сохранённого вопроса.
  if (pkg.request?.finalSource) return { ...question, options: question.options.filter((option) => option !== 'retry' && option !== 'revise') };
  if (pkg.request?.ownVideo) return { ...question, options: question.options.filter((option) => !OWN_VIDEO_EXCLUDED.includes(option)) };
  if (editAttempt(pkg) && questionStep(question.stage) === 'result') return { ...question, options: question.options.filter((option) => option !== 'revise') };
  return question;
}

/** Этапы, на которых видеопромпт меняется своим текстом или доработкой агента: запрос ещё не отправлен. */
const PROMPT_CHANGE_STAGES = ['prompt_review', 'request_choice'];

/**
 * Номер попытки, из которой новая попытка с теми же опорами перенесла видеопромпт, пока по нему ничего не решено:
 * перенос пишет этап prompt_review без вопроса и без решения, а retry_of называет исходную попытку. Любой ответ,
 * свой текст или применённый промпт агента записывают решение, и пометка снимается. Номер — из имени папки
 * исходной попытки, как в подписи «Попытка N»; без номера пометки нет.
 */
export function carriedPromptSource(pkg: PackageView | null): string | null {
  if (!pkg?.retryOf || !pkg.prompt || pkg.prompt.approved || pkg.stage !== 'prompt_review' || pkg.pendingDecision || pkg.decision) return null;
  const number = /attempt-(\d+)$/.exec(pkg.retryOf.replaceAll('\\', '/'))?.[1];
  return number ? String(Number(number)) : null;
}

export function ProductionPath({
  project,
  shot,
  pkg,
  packageSelection,
  orderRunning,
  newAttempt,
  note,
  setNote,
  busy,
  busyReason = BUSY_REASON,
  providers,
  speechBusy,
  onBusyChange,
  onApplied,
  onPath,
  onDecide,
  onSubmit,
  onAccept,
  onRecut,
  onRegenerate,
  onContactSheet,
  onResume,
  onAttachResult,
  onAttachManual,
  onNotCreated,
  onSelectImage,
  onReopenFrame,
  onRestoreFrame,
  onReplaceFrame,
  onReplaceFrameWith,
  shotFrames,
  defaultMethod,
  onKeepForScene,
  onNewAttempt,
  onSetKeyframeNote,
  onSpeechPrepared,
  onOwnVideo,
  onVideoGuide,
  onReplaceVideo,
  onEditVideo
}: {
  project: string;
  shot: ShotProduction;
  pkg: PackageView | null;
  /** Выбор попытки: ключ панели, смена сбрасывает её черновики. */
  packageSelection: string;
  /** Страница уже получила задание отправки или получения, а панель ещё ждёт очередного опроса. */
  orderRunning: boolean;
  /** Пользователь сам начал новую попытку: принятый план не показывается пройденным. */
  newAttempt: boolean;
  note: string;
  setNote(value: string): void;
  busy: boolean;
  busyReason?: string;
  /** Найдена ли программа каждого платного провайдера (по id). */
  providers: Record<string, boolean>;
  speechBusy: boolean;
  onBusyChange(busy: boolean): void;
  onApplied(packageDir: string | null): Promise<void>;
  /** Шапка плана показывает фразу «Сейчас»: путь сообщает её наверх. */
  onPath(path: PlanPath): void;
  /** after выполняется после записи ответа: доработка запускает агента той же кнопкой. */
  onDecide(verdict: string, noteScope?: KeyframeNoteScope, after?: () => Promise<void>): void;
  onSubmit(): void;
  onAccept(): void;
  /** «Изменить участок» принятого плана: окно приёмки с прежним участком комплекта. */
  onRecut(): void;
  onRegenerate(): void;
  onContactSheet(): void;
  onResume(): void;
  onAttachResult(files: string[], partial: boolean): void;
  /** Видео, созданное вне приложения по пакету ручной генерации. */
  onAttachManual(video: ManualVideo): void;
  onNotCreated(): void;
  onSelectImage(index: number): void;
  onReopenFrame(frame: string, note: string, scope: KeyframeNoteScope): Promise<boolean>;
  /** Прежний вариант опоры снова кандидат. */
  onRestoreFrame(frame: string, variant: string): void;
  /** Свой файл вместо утверждённой опоры; без обработчика кнопки на карточке нет. */
  onReplaceFrame?(frame: string): void;
  /** Кадр принятого плана (путь из «Взять кадр») вместо утверждённой опоры; без обработчика кнопки нет. */
  onReplaceFrameWith?(frame: string, path: string): Promise<boolean>;
  /** Принятые планы клипа для «Взять кадр» у опор; без них кнопки нет. */
  shotFrames?: ShotFrameSource;
  /** Способ последней попытки плана: им по умолчанию начинается новая попытка; нет попыток — по опорам. */
  defaultMethod?: 'references' | 'keyframes';
  onKeepForScene(): void;
  /** Начать новую попытку с описания: решает предупреждение о смене постановки, пока у попытки открыт вопрос. */
  onNewAttempt?(): void;
  onSetKeyframeNote(id: number, active: boolean): void;
  onSpeechPrepared(): Promise<void>;
  /** Открыть окно своего видео плана (новая попытка без описания, опор и промпта). */
  onOwnVideo?(): void;
  /** Открыть окно новой попытки по видео-эталону. */
  onVideoGuide?(setup: VideoGuideSetup): void;
  /** Заменить видео, загруженное вручную в попытку, пока результат не принят. */
  onReplaceVideo?(): void;
  /** Открыть окно «Исправить деталь»: packageDir — попытка с результатом, пустая строка — принятый комплект плана. */
  onEditVideo?(packageDir: string): void;
}): ReactElement {
  const packageDir = pkg?.dir;
  const workflow: ProductionWorkflow = useProductionWorkflow(project, shot.id, packageDir, onApplied);
  const view = workflow.view;
  const { notify, describeError } = useApp();
  // Получение переживает уход со страницы. До отправки общая занятость может относиться к другой операции.
  const receiving = orderRunning || (pkg?.request?.attemptStatus !== 'prepared' && !!view?.busy);
  const [sheetSelected, setSheetSelected] = useState(false);
  const path = planPath(shot, pkg, view, newAttempt, receiving, sheetSelected);
  const manual = manualGeneration(pkg, view);
  // Утверждение перенесённого видеопромпта: идёт запись ответа; после неё — вид панели, прочитанный до записи:
  // пока панель не перечитала попытку, её следующий этап ещё «видеопромпт», и действия не показываются.
  const [approvingCarried, setApprovingCarried] = useState(false);
  const [carriedBefore, setCarriedBefore] = useState<ProductionWorkflowView | null | undefined>(undefined);
  // Решения ждут и операции страницы, и задания агента; панель учитывает задание сама.
  const blocked = busy || workflow.busy || approvingCarried;
  const [opened, setOpened] = useState<Record<string, boolean>>({});
  const [reviseOpen, setReviseOpen] = useState(false);
  // Шаг, из которого последний раз запускали агента: ошибка запуска показывается рядом с нажатой кнопкой.
  const [launchStep, setLaunchStep] = useState<PlanStepKey | null>(null);
  // «Изменить» на вопросе «Отправить»: окно выбора модели и параметров запроса.
  const [changingRequest, setChangingRequest] = useState(false);
  // Своё описание: черновик открытого редактора; null — редактор закрыт.
  const [ownDescription, setOwnDescription] = useState<OwnDescriptionDraft | null>(null);
  // Способ новой попытки, которую создаст своё описание; у описания существующей попытки способ уже задан.
  const [ownSetup, setOwnSetup] = useState<{ method?: ProductionAttemptMethod; shootingModel?: string }>({});
  // Свой видеопромпт: текст открытого редактора; null — редактор закрыт.
  const [ownPrompt, setOwnPrompt] = useState<string | null>(null);
  const [ownError, setOwnError] = useState<string | null>(null);
  // Перед описанием плана — вопрос о героях без сохранённого образа, если модель плана держит облик по образу.
  // План из опор видео не генерирует, ручная генерация получает текст без меток: им вопрос не задаётся.
  const looksCheck = useSavedLooksCheck(project, shot.id, pkg?.dir ?? '');
  const looksApply = !(view?.staticShot ?? shot.staticShot) && !view?.manual;
  const beforeDescription = (proceed: (looks?: string[]) => void, agent: boolean, references = false, shootingModel?: string): void =>
    looksApply ? looksCheck.check(proceed, agent, references, shootingModel) : proceed();
  // Видеопромпт с переводом: переключатель «Оригинал / Перевод» только для чтения, утверждается и уходит
  // в запрос оригинал. Перевод к отправке бывает лишь у попытки, утверждённой так раньше: его отмечает Chip.
  const variants = pkg?.prompt?.variants;
  const sentTranslation = !!pkg?.prompt?.approved && variants?.selected === 'translation';
  // Промпт на согласовании длиннее предела провайдера: утвердить нельзя, только вернуть агенту. Предел — для оригинала.
  const overLimit =
    pkg?.prompt && !pkg.prompt.approved ? promptOverLimit(promptVariantText(pkg.prompt.text, variants, 'original'), view?.promptMaxChars) : null;
  const reportBusy = useRef(onBusyChange);
  reportBusy.current = onBusyChange;
  useEffect(() => reportBusy.current(workflow.busy), [workflow.busy]);
  // После ухода с попытки её завершение больше не опрашивается этой панелью.
  useEffect(() => () => reportBusy.current(false), []);
  const reportPath = useRef(onPath);
  reportPath.current = onPath;
  const pathKey = `${path.now}\0${path.tone}\0${path.current}`;
  useEffect(() => reportPath.current(path), [pathKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const stageOfProposal = view?.proposal?.stage;
  // Описание и видеопромпт, принятые или возвращённые в окне предложения, Go решает той же операцией, что применяет: вопрос
  // о них («Сгенерировать опоры по этому плану?», «Утвердить видеопромпт?») не показывается между применением и ответом.
  // Опоры решаются на своём вопросе.
  const acceptProposal = (): Promise<boolean> =>
    stageOfProposal === 'description' || stageOfProposal === 'prompt' ? workflow.apply({ verdict: 'approve', note: '' }) : workflow.apply();
  const reviseProposal = (text: string): Promise<boolean> =>
    workflow.apply({ verdict: 'revise', note: text }, async (applied) => {
      if (!applied.packageDir) return;
      await window.api.productionWorkflow.start({ project, shot: shot.id, packageDir: applied.packageDir, action: 'revise', note: text });
    });

  /**
   * Редактор своего описания: текущее описание и план опор (или картинки запроса) попытки либо пустой черновик новой
   * попытки выбранного способа.
   */
  const openOwnDescription = (method?: ProductionAttemptMethod, sheet?: ProductionSheet, shootingModel?: string): void => {
    setOwnError(null);
    const references = pkg ? byReferences : method === 'references';
    setOwnSetup(pkg ? {} : { method, ...(shootingModel ? { shootingModel } : {}) });
    setOwnDescription(
      initialDraft({
        description: pkg?.description,
        sheet: pkg?.sheet ?? sheet,
        requestSeconds: pkg?.timing?.request_seconds,
        framePrompts: pkg ? (view?.framePrompts ?? []) : [],
        references: references ? (pkg?.references ?? []).flatMap((reference) => (reference.source ? [reference.source] : [])) : null,
        window: pkg?.timing?.window_seconds ?? shot.end - shot.start,
        manual: !!view?.singleFrame,
        staticShot: !!(view?.staticShot ?? shot.staticShot)
      })
    );
  };
  // Сохранение сразу принимает описание: автор своего текста — сам пользователь.
  const saveOwnDescription = async (draft: OwnDescriptionDraft): Promise<void> => {
    setOwnError(null);
    const saved = await workflow.saveOwn({ ...ownText(draft), ...ownSetup, approve: true });
    if (saved) setOwnDescription(null);
  };
  const openOwnPrompt = (): void => {
    setOwnError(null);
    // Свой промпт заменяет оригинал: редактор начинается с него, даже если к отправке выбран перевод.
    setOwnPrompt(pkg?.prompt?.variants?.original ?? pkg?.prompt?.text ?? (pkg?.edit?.from === 'external' ? pkg.edit.request : ''));
  };
  // Свой промпт тоже утверждается сразу; запрос после него готовится заново.
  const saveOwnPrompt = async (prompt: string): Promise<void> => {
    setOwnError(null);
    const saved = await workflow.saveOwn({ stage: 'prompt', prompt, approve: true });
    if (saved) setOwnPrompt(null);
  };
  /**
   * Перенесённый видеопромпт утверждается как есть — тем же ответом «Принять» этапа prompt_review, что и промпт агента
   * (shot_workflow decide без вопроса берёт этап попытки): файл не переписывается и своим текстом не помечается.
   * Токен — показанной попытки: если текст на диске изменился после показа, Go откажет и попросит обновить вид.
   */
  const approveCarriedPrompt = async (): Promise<void> => {
    if (!pkg || blocked) return;
    const before = workflow.view;
    setApprovingCarried(true);
    try {
      await window.api.production.decide(project, pkg.dir, 'approve', '', pkg.decisionToken);
      setCarriedBefore(before);
      await onApplied(pkg.dir);
      notify(productionTexts.productionWorkflowPanel.carriedApproved, 'success');
    } catch (error) {
      notify(describeError(error), 'error');
    } finally {
      setApprovingCarried(false);
    }
  };
  // Ошибка сохранения видна в окне редактора: оно остаётся открытым для исправления.
  const ownOpen = ownDescription !== null || ownPrompt !== null;
  useEffect(() => {
    if (ownOpen && workflow.error) setOwnError(workflow.error);
  }, [ownOpen, workflow.error]);
  /**
   * Свой текст этапа доступен, пока агент не работает и нет непринятого предложения или открытого вопроса попытки.
   * Вопрос о тексте того же этапа (промпт агента сверх предела) не мешает: свой текст заменит его. Видеопромпт
   * меняется и при вопросе об отправке, пока подготовленный запрос не отправлен: запрос соберётся заново (как Go
   * ownReplacesQuestion).
   */
  const replacesQuestion = (stage: 'description' | 'prompt'): boolean =>
    pkg?.pendingDecision?.stage === `${stage}_review` ||
    (stage === 'prompt' && pkg?.pendingDecision?.stage === 'request_choice' && pkg.request?.attemptStatus === 'prepared');
  const ownReasonFor = (stage: 'description' | 'prompt'): string | null | undefined =>
    blocked
      ? busyReason
      : view?.proposal && view.proposal.status !== 'applied'
        ? productionTexts.productionWorkflowPanel.loadingReason
        : pkg?.pendingDecision && !replacesQuestion(stage)
          ? productionTexts.main.workflow.resolveQuestionFirst
          : null;
  const ownReason = ownReasonFor('description');
  const promptReason = ownReasonFor('prompt');
  const carriedFrom = carriedPromptSource(pkg);
  // Утверждённый перенесённый промпт: панель ещё показывает вид до записи ответа, его действия устарели.
  const carriedSettling = carriedBefore !== undefined && carriedBefore === workflow.view;
  // У показанного промпта своё окно открывает «Изменить» под текстом: вторая кнопка с тем же окном не нужна.
  // После замены листа остаётся прежний текст без утверждения. Открываем его для повторной сверки сразу после описания.
  const promptEditable = !!pkg?.prompt && !!view && !view.paid && (PROMPT_CHANGE_STAGES.includes(pkg.stage) || (!!pkg.sheet && view.nextStage === 'prompt'));
  // У утверждённого промпта доработку с агентом открывает кнопка рядом с «Изменить», одинаково до и после сборки запроса;
  // поле замечания остаётся в панели агента. Go разрешает её и при вопросе об отправке неотправленного запроса.
  const promptRevisable = promptEditable && !!pkg?.prompt?.approved;
  const promptRevision = !!view?.canRevise && view.reviseStage === 'prompt';
  // Способ генерации меняется, пока запрос не подготовлен: до утверждения промпта — на шаге «Видеопромпт», после — на шаге
  // «Запрос» (свой промпт утверждается сразу при сохранении). Речевой план без липсинка — всегда вручную.
  // У способа видео проекта без сервиса все попытки ручные: выбирать нечего.
  const projectManual = !!mediaProviderInfo(view?.videoProvider, 'video')?.manual;
  const byReferences = referencesAttempt(pkg);
  const bySheet = pkg?.generationMethod === 'sheet';
  const byEdit = editAttempt(pkg);
  const byVideoGuide = pkg?.edit?.from === 'external';
  const guideMotion = byVideoGuide && !!pkg.edit?.motionDirection;
  const methodShown = !!pkg && !!view && !view.singleFrame && !projectManual && !view.paid && !pkg.request && !byReferences && !bySheet && !byEdit;
  // Имена сущностей кастинга для подписей референсов; пока кастинг не прочитан или без сущности — её код.
  const [entityNames, setEntityNames] = useState<Record<string, string>>({});
  const hasReferences = !!pkg?.references?.length;
  useEffect(() => {
    if (!hasReferences) return;
    let active = true;
    window.api.cast.view(project).then(
      (cast) => active && setEntityNames(Object.fromEntries((cast.cast?.entities ?? []).map((entity) => [entity.id, entity.name]))),
      () => undefined
    );
    return () => {
      active = false;
    };
  }, [project, hasReferences]);
  // Метки входов видеопромпта: исходное видео правки [#V01] и картинки [#R01]…; героев предлагает окно само.
  const inputMarks = [
    ...(byEdit && !guideMotion
      ? [
          {
            mark: '[#V01]',
            label: productionTexts.ownPromptDialog.marks.video,
            hint: productionTexts.ownPromptDialog.marks.videoHint
          }
        ]
      : []),
    ...((byEdit && !guideMotion) || byReferences
      ? (pkg?.references ?? []).map((reference) => ({
          mark: `[#${reference.id}]`,
          label: productionTexts.ownPromptDialog.marks.picture({
            id: reference.id,
            name: byVideoGuide
              ? productionTexts.videoGuide.photo
              : byEdit && !reference.entity
                ? productionTexts.editVideo.inputs.picture
                : referenceName(reference, entityNames)
          }),
          hint: productionTexts.ownPromptDialog.marks.pictureHint({ id: reference.id })
        }))
      : [])
  ];
  const methodReason = view?.derivedFrom ? view.reasons.continue : promptReason;
  const methodChoice = (
    <GenerationMethodChoice
      method={view?.generationMethod === 'manual' ? 'manual' : 'provider'}
      disabledReason={methodReason}
      videoProvider={view?.videoProvider}
      onChange={(method) => void workflow.setGenerationMethod(method)}
    />
  );

  const createFrame = useFrameCreation(project, pkg, workflow.generateFrames, onApplied);

  // Части панели агента живут в шагах своих этапов: задание и его предложение — в шаге этапа задания,
  // доработка — в шаге этапа, который она переделает. Иначе завершённое описание и его доработка
  // висели бы в шаге опор. Этап без открытого шага в пути показывается в текущем шаге.
  const reachable = (pass: ProductionPass | null | undefined): PlanStepKey =>
    path.steps.find((step) => step.key === pass && step.status !== 'future')?.key ?? path.current;
  const jobStep = reachable(view?.job ? view.proposal?.stage : null);
  const reviseStep = reachable(view?.canRevise ? view.reviseStage : null);
  const panelSteps = new Set<PlanStepKey>([path.current, jobStep, reviseStep]);
  const errorStep = launchStep && panelSteps.has(launchStep) ? launchStep : jobStep;
  // Свёрнутый пройденный шаг раскрывается сам, когда в нём ждёт задание, предложение или открытая доработка.
  const proposalWaits = !!view?.proposal && view.proposal.status !== 'running' && view.proposal.status !== 'applied';
  const jobWaits = !!view?.job && (view.job.status === 'running' || view.job.status === 'failed' || proposalWaits);
  const attention = (key: PlanStepKey): boolean => (key === jobStep && jobWaits) || (key === reviseStep && reviseOpen);

  // Ошибка стыка может прийти и в попытке, и в проходе плана. Показываем её
  // над опорами один раз. Условия кнопок от совпадения текстов не зависят.
  const framesReason = path.current === 'frames' && !blocked && !view?.replaceFrame ? view?.reasons.frames : null;
  const panel = (step: PlanStepKey, questionOpen: boolean): ReactNode => (
    // questionOpen скрывает действия: и при открытом вопросе, и пока панель не перечитала утверждённый перенесённый промпт.
    <ProductionWorkflowPanel
      key={`${project}:${shot.id}:${packageSelection}`}
      workflow={workflow}
      shotFrames={shotFrames}
      shownProblem={framesReason}
      packageDir={packageDir}
      decisionToken={pkg?.decisionToken}
      decision={pkg?.decision}
      packageBusy={busy}
      questionOpen={questionOpen || (step === 'prompt' && carriedSettling)}
      reviseOpen={reviseOpen}
      reviseOpener={!(step === 'prompt' && promptRevisable)}
      onReviseOpen={setReviseOpen}
      onAcceptProposal={acceptProposal}
      onReviseProposal={reviseProposal}
      onWriteOwn={
        !pkg
          ? (method, sheet, shootingModel) =>
              method === 'sheet'
                ? openOwnDescription(method, sheet, shootingModel)
                : beforeDescription(() => openOwnDescription(method, undefined, shootingModel), false, method === 'references', shootingModel)
          : view?.nextStage === 'prompt' && !promptEditable
            ? openOwnPrompt
            : undefined
      }
      carriedPrompt={
        carriedFrom
          ? {
              approveReason: promptReason ?? (overLimit ? productionTexts.promptLimit.approveReason(overLimit) : null),
              onApprove: () => void approveCarriedPrompt()
            }
          : undefined
      }
      defaultMethod={defaultMethod}
      onMethodChange={(method) => setSheetSelected(method === 'sheet')}
      onBeforePrepare={(proceed, references, shootingModel) => beforeDescription(proceed, true, references, shootingModel)}
      descriptionReason={looksCheck.checking ? savedLooksTexts.beforeChecking : null}
      onOwnVideo={!pkg ? onOwnVideo : undefined}
      onVideoGuide={!pkg ? onVideoGuide : undefined}
      parts={{ current: step === path.current, job: step === jobStep, revise: step === reviseStep, error: step === errorStep }}
      onLaunch={() => setLaunchStep(step)}
    />
  );

  const providerAvailable = providers[normalizeMediaProvider(pkg?.request?.provider) ?? ''] === true;
  const aiKind = pkg?.request?.kind === 'image' ? 'image' : 'video';
  // «Исправить деталь» у результата попытки: нужен полученный оригинал; причину недоступности даёт Go (reasons.edit),
  // в том числе когда правки у плана нет вовсе — тогда в решении о результате кнопка выключена, а не скрыта.
  const hasOriginal = !!pkg && pkg.request?.kind !== 'image' && !!pkg.request?.downloads.length;
  const editReason = blocked ? busyReason : (view?.reasons.edit ?? (view ? null : productionTexts.productionWorkflowPanel.loadingReason));
  const editOpen =
    pkg && !pkg.request?.draft && onEditVideo && view?.editAvailable && hasOriginal ? (
      <ActionButton
        size="small"
        startIcon={<AutoFixHighIcon />}
        sx={{ alignSelf: 'flex-start' }}
        title={productionTexts.editVideo.openHint}
        disabled={!!editReason}
        disabledReason={editReason}
        onClick={() => onEditVideo(pkg.dir)}
      >
        {productionTexts.editVideo.open}
      </ActionButton>
    ) : null;
  const decision = (key: PlanStepKey): ReactNode => {
    if (!pkg) return null;
    const pending = pkg.pendingDecision && questionStep(pkg.pendingDecision.stage) === key ? pkg.pendingDecision : null;
    const asked = pending ?? (key === 'result' ? resultQuestion(pkg) : null);
    if (!asked) return null;
    const withAgent = withoutAgentOptions(asked, pkg);
    // Решение о полученном видео: «Собрать пробу стыков» стоит у просмотра результата, а не среди ответов.
    const resultStep = key === 'result' && withAgent.stage === 'downloaded';
    const shown = resultStep ? { ...withAgent, options: withAgent.options.filter((option) => option !== 'review') } : withAgent;
    // Подготовленный запрос видео собирает приложение: доработка на его вопросе меняет модель и параметры без агента.
    const finalRequest = shown.stage === 'request_choice' && !!pkg.request?.finalSource;
    const requestChange = shown.stage === 'request_choice' && !finalRequest && !manual && pkg.request?.kind !== 'image';
    const token = pkg.resultToken;
    return (
      <PackageDecision
        aiKind={aiKind}
        verdictReasons={key === 'prompt' && overLimit ? { approve: productionTexts.promptLimit.approveReason(overLimit) } : undefined}
        suggestedNote={key === 'prompt' && overLimit ? productionTexts.promptLimit.reviseNote(overLimit) : undefined}
        sendingBlocked={['submitting', 'submission_unknown'].includes(pkg.request?.attemptStatus ?? '')}
        pending={shown}
        finalRequest={finalRequest}
        lastFrame={!!shown.frame && pkg.keyframes.find((frame) => frame.id === shown.frame)?.role === 'last'}
        note={note}
        setNote={setNote}
        busy={blocked}
        busyReason={busyReason}
        revisionByAgent={!shown.frame && shown.stage !== 'image_request_choice'}
        approveLabel={(byReferences || bySheet) && shown.stage === 'description_review' ? productionTexts.packageDecision.approveDescription : undefined}
        approveHint={
          bySheet && shown.stage === 'description_review'
            ? productionTexts.sheet.approveHint
            : byReferences && shown.stage === 'description_review'
              ? productionTexts.packageDecision.approveDescriptionHint
              : undefined
        }
        onChangeRequest={requestChange ? () => setChangingRequest(true) : undefined}
        result={
          resultStep
            ? {
                inputs: bySheet ? 'sheet' : byReferences ? 'references' : byEdit ? 'edit' : 'frames',
                draft: pkg.request?.draft
                  ? {
                      ...pkg.request.draft,
                      disabledReason: pkg.request.manualResult
                        ? productionTexts.videoDraft.manual
                        : !token
                          ? productionTexts.packageResult.resultUnconfirmed
                          : undefined,
                      onPrepare: () => {
                        if (token) void workflow.prepareFinal(token);
                      }
                    }
                  : undefined,
                onEdit: !pkg.request?.draft && onEditVideo && hasOriginal ? () => onEditVideo(pkg.dir) : undefined,
                editReason
              }
            : undefined
        }
        onDecide={(verdict, scope) => {
          // Без открытого вопроса приёмка и повтор не нуждаются в ответе: открываются сразу.
          if (!pending && verdict === 'accept') return onAccept();
          if (!pending && verdict === 'retry') return onRegenerate();
          const agentRevision = verdict === 'revise' && !shown.frame && shown.stage !== 'image_request_choice';
          const text = note.trim();
          onDecide(verdict, scope, agentRevision ? () => workflow.start({ action: 'revise', note: text }).then(() => undefined) : undefined);
        }}
      />
    );
  };

  const request = pkg ? <PackageRequest pkg={pkg} busy={blocked} busyReason={busyReason} providerAvailable={providerAvailable} onSubmit={onSubmit} /> : null;
  const resume = pkg ? (
    <PackageResume
      key={`${pkg.dir}:${pkg.request?.dir}:${pkg.request?.sha256}:${pkg.request?.generationId ?? ''}`}
      pkg={pkg}
      busy={blocked}
      busyReason={busyReason}
      providerAvailable={providerAvailable}
      onResume={onResume}
      onAttach={onAttachResult}
      onNotCreated={onNotCreated}
    />
  ) : null;
  const result = pkg ? <PackageResult pkg={pkg} busy={blocked} busyReason={busyReason} onContactSheet={onContactSheet} onSelectImage={onSelectImage} /> : null;

  // Заметная индикация ожидания сервиса: и для видео, и для платной опоры.
  const attemptStatus = pkg?.request?.attemptStatus ?? '';
  const waiting =
    receiving && REQUEST_IN_FLIGHT.includes(attemptStatus) && (attemptStatus === 'submitting' || pkg?.request?.generationId) ? (
      <Stack spacing={1}>
        <LinearProgress aria-label={productionTexts.planPath.titles.generation} />
        <Typography variant="body2" color="text.secondary">
          {attemptStatus === 'submitting' ? productionTexts.planPath.submissionWait : productionTexts.planPath.generationWait}
        </Typography>
      </Stack>
    ) : null;

  // Опора этой попытки создаётся: задание агента на опору (вид Go относится к выбранной попытке) или запрос
  // изображения у провайдера в пути. Общая занятость view.busy сюда не годится: она учитывает любые задания проекта.
  const frameRunning =
    (view?.proposal?.stage === 'frames' && (view.proposal.status === 'running' || view.job?.status === 'running')) ||
    (receiving && pkg?.request?.kind === 'image' && REQUEST_IN_FLIGHT.includes(attemptStatus));

  /** Содержимое шага: current — рабочий вид, иначе только чтение материалов. */
  const body = (key: PlanStepKey, current: boolean): ReactNode => {
    if (current && pkg?.request?.notCreatedRecovery) return resume;
    const asked = !!pkg?.pendingDecision && questionStep(pkg.pendingDecision.stage) === key;
    switch (key) {
      case 'description':
        return (
          <>
            {pkg?.description ? <PackageTextSection title={productionTexts.packageCard.description} text={pkg.description} maxHeight={260} /> : null}
            {pkg?.sheet ? <ReferenceSheet sheet={pkg.sheet} /> : null}
            {pkg?.description && view && !(bySheet && pkg.request) ? (
              <ActionButton
                size="small"
                startIcon={<EditNoteIcon />}
                sx={{ alignSelf: 'flex-start' }}
                title={
                  bySheet
                    ? productionTexts.sheet.editHint
                    : byReferences
                      ? productionTexts.ownDescriptionDialog.editReferencesHint
                      : productionTexts.ownDescriptionDialog.editHint
                }
                disabled={!!ownReason}
                disabledReason={ownReason}
                onClick={() => openOwnDescription()}
              >
                {productionTexts.ownDescriptionDialog.edit}
              </ActionButton>
            ) : null}
            {(current || (!path.finished && panelSteps.has(key))) && view?.droppedShotFrames ? <ShotFramesLimitAlert dropped={view.droppedShotFrames} /> : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
            {current ? decision(key) : null}
          </>
        );
      case 'frames':
        return (
          <>
            {current && view?.composition ? (
              <CompositionPanel composition={view.composition} busy={blocked} onToggle={(enabled) => void workflow.setComposition(enabled)} />
            ) : null}
            {/* Пройденный шаг: снимок, по которому создавались опоры, — для сравнения с ними. */}
            {!current && view?.composition?.enabled && view.composition.frames.length ? <CompositionPanel composition={view.composition} /> : null}
            {current && framesReason ? (
              view?.problems.includes(framesReason) ? (
                <Alert severity="warning">
                  <LinkedText text={framesReason} />
                </Alert>
              ) : (
                <Typography variant="body2" color="text.secondary">
                  {framesReason}
                </Typography>
              )
            ) : null}
            {pkg ? (
              <PackageKeyframes
                pkg={pkg}
                busy={blocked}
                busyReason={busyReason}
                onReopen={onReopenFrame}
                onRestore={onRestoreFrame}
                onReplace={onReplaceFrame}
                onReplaceWith={onReplaceFrameWith}
                shotFrames={shotFrames}
                onSetNote={onSetKeyframeNote}
                copies={Object.fromEntries((view?.framePrompts ?? []).flatMap((prompt) => (prompt.copyOf ? [[prompt.id, prompt.copyOf]] : [])))}
                composition={view?.composition?.enabled ? view.composition.frames : []}
                renderActions={
                  current && view
                    ? (frame) => (
                        <FrameActions
                          frame={frame}
                          view={view}
                          busy={blocked}
                          onGenerate={(instruction) => createFrame(frame.id, instruction)}
                          onImport={workflow.importFrames}
                          shotFrames={shotFrames}
                        />
                      )
                    : undefined
                }
              />
            ) : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
            {current && pkg?.request?.kind === 'image' ? (
              <>
                {waiting}
                {request}
                {waiting ? null : resume}
                {result}
              </>
            ) : null}
            {current ? decision(key) : null}
          </>
        );
      case 'edit':
        return pkg ? <PackageEditView pkg={pkg} entityNames={entityNames} /> : null;
      case 'references':
        return (
          <>
            {pkg ? (
              <PackageReferences
                shot={shot.id}
                project={project}
                pkg={pkg}
                entityNames={entityNames}
                busy={blocked}
                busyReason={busyReason}
                editReason={view?.canEditReferences ? null : (view?.reasons.references ?? productionTexts.packageReferences.loadingReason)}
                shotFrames={shotFrames}
                onApprove={() => void workflow.approveReferences()}
                onRemove={(id) => void workflow.removeReference(id)}
                onReplace={(id, path) => workflow.replaceReference(id, path)}
              />
            ) : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
            {current ? decision(key) : null}
          </>
        );
      case 'prompt':
        return (
          <>
            {current && pkg?.sheet ? <ReferenceSheet sheet={pkg.sheet} /> : null}
            {current && methodShown && !pkg?.prompt?.approved ? methodChoice : null}
            {view?.generationMethod === 'manual' && !(methodShown && current) ? (
              <Chip color="info" label={productionTexts.generationMethod.chosenManual} sx={{ alignSelf: 'flex-start' }} />
            ) : null}
            {overLimit ? <PromptLimitAlert over={overLimit} videoProvider={view?.videoProvider} /> : null}
            {carriedFrom ? (
              <Chip
                color="info"
                label={productionTexts.productionWorkflowPanel.carriedFrom({ number: carriedFrom })}
                title={productionTexts.productionWorkflowPanel.carriedHint}
                sx={{ alignSelf: 'flex-start' }}
              />
            ) : null}
            {pkg?.prompt ? (
              <PromptVariantsText
                text={pkg.prompt.text}
                variants={variants}
                title={(characters) => productionTexts.packageCard.promptTitle({ approved: !!pkg.prompt?.approved, characters })}
                status={sentTranslation ? productionTexts.promptVariants.selected({ translation: true }) : undefined}
                statusHint={sentTranslation ? productionTexts.promptVariants.sentTranslationHint : undefined}
                warning={sentTranslation}
                maxHeight={220}
              />
            ) : null}
            {promptEditable ? (
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <ActionButton
                  size="small"
                  startIcon={<EditNoteIcon />}
                  title={productionTexts.ownPromptDialog.editHint}
                  disabled={!!promptReason}
                  disabledReason={promptReason}
                  onClick={openOwnPrompt}
                >
                  {productionTexts.ownDescriptionDialog.edit}
                </ActionButton>
                {promptRevisable && !reviseOpen && (blocked || promptRevision) ? (
                  <ActionButton
                    size="small"
                    startIcon={<EditIcon />}
                    title={productionTexts.productionWorkflowPanel.revisePromptHint}
                    disabled={blocked}
                    disabledReason={blocked ? busyReason : null}
                    onClick={() => setReviseOpen(true)}
                  >
                    {productionTexts.productionWorkflowPanel.reviseOpenFor.prompt}
                  </ActionButton>
                ) : null}
              </Stack>
            ) : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
            {current ? decision(key) : null}
          </>
        );
      case 'speech':
        return pkg ? (
          <ProductionSpeechPanel
            key={`speech:${pkg.dir}`}
            project={project}
            pkg={pkg}
            busy={speechBusy}
            busyReason={busyReason}
            onPrepared={onSpeechPrepared}
          />
        ) : null;
      case 'request':
        return manual ? (
          <>
            {current && methodShown && pkg?.prompt?.approved ? methodChoice : null}
            {pkg ? (
              <ManualGeneration
                key={`manual:${pkg.dir}:${pkg.request?.dir ?? ''}`}
                pkg={pkg}
                view={view}
                busy={blocked}
                busyReason={busyReason}
                onBuild={() => void workflow.buildManual()}
                onAttach={onAttachManual}
              />
            ) : null}
            {pkg?.stage === 'submitted' && pkg.request?.manualResult ? resume : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
          </>
        ) : (
          <>
            {current && methodShown && pkg?.prompt?.approved ? methodChoice : null}
            {/* Шаг «Речь» уже свёрнут: срез повторяется здесь, чтобы прослушать его перед отправкой. */}
            {pkg?.speech && pkg.request?.kind !== 'image' ? <SpeechSlice speech={pkg.speech} /> : null}
            {pkg?.request?.kind !== 'image' ? request : null}
            {current || (!path.finished && panelSteps.has(key)) ? panel(key, asked) : null}
            {current ? decision(key) : null}
          </>
        );
      case 'generation':
        return (
          <>
            {current ? waiting : null}
            {!waiting && pkg?.request?.kind !== 'image' ? resume : null}
          </>
        );
      case 'assemble':
        return pkg ? <StaticShotPanel key={pkg.dir} project={project} packageDir={pkg.dir} hasAsset={!!shot.asset} onApplied={() => onApplied(null)} /> : null;
      case 'result': {
        const decided = current ? decision(key) : null;
        // У полученного видео правка — один из ответов решения; отдельная кнопка нужна, только когда решения нет.
        const videoDecision = !!decided && pkg?.stage === 'downloaded';
        return (
          <>
            {pkg?.request?.kind !== 'image' ? result : null}
            {/* Проба стыков сопровождает просмотр результата: вопрос она не закрывает. */}
            {current && pkg?.stage === 'downloaded' && pkg.request?.kind !== 'image' ? (
              <ActionButton
                size="small"
                startIcon={<MovieIcon />}
                sx={{ alignSelf: 'flex-start' }}
                title={productionTexts.resultDecision.reviewHint}
                disabled={blocked}
                disabledReason={blocked ? busyReason : null}
                onClick={() => onDecide('review')}
              >
                {productionTexts.verdictLabels.review}
              </ActionButton>
            ) : null}
            {pkg?.request?.manualGeneration ? <ManualGenerationInfo record={pkg.request.manualGeneration} /> : null}
            {/* Решение о результате — сразу под ним: прежний принятый комплект ниже лишь для сравнения. */}
            {decided}
            {videoDecision ? null : editOpen}
            {pkg?.request?.mode === 'manual' && pkg.request.manualResult && pkg.stage !== 'accepted' && onReplaceVideo ? (
              <ActionButton
                size="small"
                startIcon={<UploadFileIcon />}
                sx={{ alignSelf: 'flex-start' }}
                title={productionTexts.ownVideo.replaceHint}
                disabled={blocked}
                disabledReason={busyReason}
                onClick={onReplaceVideo}
              >
                {productionTexts.ownVideo.replace}
              </ActionButton>
            ) : null}
            {shot.asset ? <AcceptedAsset asset={shot.asset} ownVideo={!!shot.asset.ownVideo} /> : null}
          </>
        );
      }
    }
  };

  return (
    <Stack spacing={1.5}>
      {looksCheck.dialog}
      {ownDescription ? (
        <OwnDescriptionDialog
          project={project}
          shot={shot.id}
          windowSeconds={pkg?.timing?.window_seconds ?? shot.end - shot.start}
          initial={ownDescription}
          shotFrames={shotFrames}
          limit={view?.staticShot ? DEFAULT_KEYFRAME_LIMIT : keyframeLimit(view?.videoProvider)}
          manual={!!view?.singleFrame}
          busy={workflow.busy}
          error={ownError}
          onClose={() => setOwnDescription(null)}
          onSave={(draft) => void saveOwnDescription(draft)}
        />
      ) : null}
      {changingRequest && pkg ? (
        <RequestChangeDialog
          project={project}
          shot={shot.id}
          packageDir={pkg.dir}
          provider={view?.videoProvider}
          busy={workflow.busy}
          onClose={() => setChangingRequest(false)}
          onConfirm={(change) => workflow.prepareRequest(change)}
        />
      ) : null}
      {ownPrompt !== null ? (
        <OwnPromptDialog
          project={project}
          shot={shot.id}
          initial={ownPrompt}
          limit={view?.promptMaxChars}
          inputMarks={inputMarks}
          videoGuide={byVideoGuide}
          sheet={pkg?.sheet}
          looksMethod={byEdit ? 'edit' : undefined}
          busy={workflow.busy}
          error={ownError}
          onClose={() => setOwnPrompt(null)}
          onSave={(prompt) => void saveOwnPrompt(prompt)}
        />
      ) : null}
      {pkg ? (
        <PackageNotices
          pkg={pkg}
          shownProblem={framesReason}
          busy={blocked}
          busyReason={busyReason}
          frameRunning={frameRunning}
          canOpenRevision={!!view?.canRevise}
          onKeepForScene={onKeepForScene}
          onOpenRevision={() => setReviseOpen(true)}
          onNewAttempt={onNewAttempt}
        />
      ) : null}
      {/* Комплект открывается отдельно от шагов любой рабочей попытки. */}
      {!pkg && shot.asset && !newAttempt ? (
        <AcceptedKitPanel
          project={project}
          shot={shot}
          busy={busy}
          busyReason={busyReason}
          onRecut={onRecut}
          onEditVideo={view?.editAvailable && onEditVideo ? () => onEditVideo('') : undefined}
          editReason={view?.reasons.edit ?? (view ? null : productionTexts.productionWorkflowPanel.loadingReason)}
        />
      ) : (
        <Paper variant="outlined" sx={{ p: 2 }}>
          <Stepper orientation="vertical" nonLinear activeStep={path.steps.findIndex((step) => step.key === path.current)}>
            {path.steps.map((step) => {
              const done = step.status === 'done';
              const current = step.status === 'current' || (path.finished && step.key === 'result');
              const expanded = current || (done && (opened[step.key] ?? attention(step.key)));
              const label = (
                <Box>
                  <Typography variant="subtitle2" color={step.status === 'future' ? 'text.secondary' : undefined}>
                    {step.title}
                  </Typography>
                  {/* В раскрытом запросе сумма показана у номера заказа. */}
                  {step.summary && !(expanded && step.key === 'request' && pkg?.request?.generationId) ? (
                    <Typography variant="caption" color="text.secondary">
                      {step.summary}
                    </Typography>
                  ) : null}
                </Box>
              );
              return (
                <Step key={step.key} completed={done} active={current} expanded={expanded} disabled={step.status === 'future'} data-plan-step={step.key}>
                  {done ? (
                    <StepButton onClick={() => setOpened((value) => ({ ...value, [step.key]: !expanded }))}>{label}</StepButton>
                  ) : (
                    <StepLabel>{label}</StepLabel>
                  )}
                  <StepContent>
                    <Stack spacing={1.5} sx={{ pt: 1, minWidth: 0 }}>
                      {expanded ? body(step.key, current && !path.finished) : null}
                    </Stack>
                  </StepContent>
                </Step>
              );
            })}
          </Stepper>
        </Paper>
      )}
    </Stack>
  );
}
