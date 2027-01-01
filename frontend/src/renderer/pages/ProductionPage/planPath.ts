import { generationTexts } from '@shared/texts/generation';
import { productionTexts } from '@shared/texts/production';
/**
 * Путь плана: какие шаги есть, на каком шаге план и что сказать пользователю. Чистая функция над
 * снимками страницы и панели: своего состояния у пути нет, источник истины — workflow.json попытки.
 */
import type { ProductionPass, ProductionWorkflowView } from '@shared/production-workflow';
import type { PackageView, ShotProduction } from '@shared/types';
import { formatClock } from '../../format';
import { sheetOrderSeconds } from './ownDescription';
import { formatEditSeconds } from './editVideo';

export type PlanStepKey = 'edit' | 'description' | 'frames' | 'references' | 'prompt' | 'speech' | 'request' | 'generation' | 'assemble' | 'result';
export type PlanStepStatus = 'done' | 'current' | 'future';
/** action — ход пользователя, wait — ждём агента или сервис, done — план принят. */
export type PlanTone = 'action' | 'wait' | 'done';

export interface PlanStep {
  key: PlanStepKey;
  title: string;
  status: PlanStepStatus;
  summary: string | null;
}
export interface PlanPath {
  steps: PlanStep[];
  current: PlanStepKey;
  /** Все шаги пройдены: результат принят. */
  finished: boolean;
  now: string;
  tone: PlanTone;
}

/** Попытка по референсам: видео строится по картинкам места и героев, опор Codex нет. */
export function referencesAttempt(pkg: PackageView | null): boolean {
  return pkg?.generationMethod === 'references';
}

/** Попытка правки готового видео: описания и опор нет, сервис меняет исходный ролик по просьбе пользователя. */
export function editAttempt(pkg: PackageView | null): boolean {
  return pkg?.generationMethod === 'edit';
}

/** Попытка отправлена и ещё не завершена: повторная оплата и удаление запрещены. */
export const REQUEST_IN_FLIGHT = [
  'submitting',
  'submission_unknown',
  'submitted',
  'running',
  'watermark_free_pending',
  'outputs_pending',
  'download_pending',
  'downloading',
  'polling'
];

/** Этапы, на которых утверждённую опору возвращают на доработку в самой попытке (shot_workflow reopen). */
export const FRAME_REOPEN_STAGES = ['keyframes_review', 'prompt_review', 'image_request_choice', 'needs_revision'];

/**
 * Из попытки можно начать новую с теми же опорами (productionWorkflow.retryWithFrames): все опоры
 * утверждены, а вернуть опору на месте уже нельзя; не своё видео и не во время отправки. Go
 * проверяет то же и дополнительно — файлы опор.
 */
export function canRetryWithFrames(pkg: PackageView): boolean {
  return (
    !referencesAttempt(pkg) &&
    !editAttempt(pkg) &&
    !pkg.request?.ownVideo &&
    pkg.stage !== 'description_review' &&
    !FRAME_REOPEN_STAGES.includes(pkg.stage) &&
    pkg.keyframes.length > 0 &&
    pkg.keyframes.every((frame) => frame.approved) &&
    !REQUEST_IN_FLIGHT.includes(pkg.request?.attemptStatus ?? '')
  );
}

/**
 * Из попытки можно начать новую только с первой опорой (productionWorkflow.retryFirstFrame): описание
 * принято, опор не меньше двух и первая утверждена — остальные в новую попытку не идут, и неудачную
 * опору не нужно утверждать, чтобы от неё отказаться; не своё видео и не во время отправки. В отличие
 * от повтора с теми же опорами доступна и до отправки: число опор на месте не меняется. Go проверяет
 * то же и дополнительно — файл первой опоры.
 */
export function canRetryFirstFrame(pkg: PackageView): boolean {
  return (
    !referencesAttempt(pkg) &&
    !editAttempt(pkg) &&
    !pkg.request?.ownVideo &&
    pkg.stage !== 'description_review' &&
    pkg.keyframes.length >= 2 &&
    pkg.keyframes[0].approved &&
    !REQUEST_IN_FLIGHT.includes(pkg.request?.attemptStatus ?? '')
  );
}

const QUESTION_STEPS: Record<string, PlanStepKey> = {
  description_review: 'description',
  keyframes_review: 'frames',
  image_request_choice: 'frames',
  prompt_review: 'prompt',
  request_choice: 'request',
  downloaded: 'result',
  edit_review: 'result'
};

const PROPOSAL_STEPS: Record<ProductionPass, PlanStepKey> = { description: 'description', frames: 'frames', prompt: 'prompt', request: 'request' };

const texts = productionTexts.planPath;

/** Вопрос задан на шаге пути: шаг, которому принадлежит пользовательское решение. */
export function questionStep(stage: string): PlanStepKey | null {
  return QUESTION_STEPS[stage] ?? null;
}

/** Речевой план у провайдера без липсинка: видео создаётся вне приложения, шаг запроса — ручная генерация без отправки. */
export function manualGeneration(pkg: PackageView | null, workflow: ProductionWorkflowView | null): boolean {
  // После сборки видео настройки проекта относятся уже к следующей попытке.
  return pkg?.request && pkg.request.kind !== 'image' ? pkg.request.mode === 'manual' : !!workflow?.manual;
}

/** Текущий шаг: незавершённая работа агента важнее этапа попытки, открытый вопрос — важнее фактов. */
function currentStep(shot: ShotProduction, pkg: PackageView | null, workflow: ProductionWorkflowView | null, newAttempt: boolean): PlanStepKey {
  // У принятого комплекта своя шапка, даже если агент уже начал описание новой попытки.
  if (!pkg && shot.asset && !newAttempt) return 'result';
  const proposal = workflow?.proposal;
  if (proposal && proposal.status !== 'applied') return PROPOSAL_STEPS[proposal.stage];
  if (!pkg) return 'description';
  if (pkg.request?.notCreatedRecovery) return pkg.request.kind === 'image' ? 'frames' : 'request';
  const asked = pkg.pendingDecision ? questionStep(pkg.pendingDecision.stage) : null;
  // У правки нет шагов описания и опор: их вопросы относятся к видеопромпту.
  if (asked) return editAttempt(pkg) && (asked === 'description' || asked === 'frames') ? 'prompt' : asked;
  const { stage, request } = pkg;
  if (stage.startsWith('image_')) return 'frames';
  if (stage === 'downloaded' || stage === 'edit_review' || stage === 'accepted') return 'result';
  // Видео ручной генерации загружается заданием приложения: шага ожидания сервиса у такого плана нет.
  if (manualGeneration(pkg, workflow) && (stage === 'submitted' || stage === 'request_choice')) return 'request';
  if (stage === 'submitted') return 'generation';
  if (request && request.kind !== 'image' && REQUEST_IN_FLIGHT.includes(request.attemptStatus ?? '')) return 'generation';
  if (stage === 'request_choice') return 'request';
  // Возврат с замечанием остаётся на шаге, с которого вернули.
  const returned = stage === 'needs_revision' && pkg.decision ? questionStep(pkg.decision.stage) : null;
  if (returned) return returned;
  // Принятое описание оставляет этап прежним до первой опоры: путь идёт дальше по ответу.
  const descriptionAccepted = pkg.decision?.stage === 'description_review' && pkg.decision.verdict === 'approve';
  // Правка начинается с видеопромпта: «Правка» — окно, из которого попытка создана, и на шаге только просмотр.
  if (editAttempt(pkg)) return pkg.prompt?.approved ? 'request' : 'prompt';
  if (pkg.generationMethod === 'sheet') {
    if (stage === 'description_review' && !descriptionAccepted) return 'description';
    return pkg.prompt?.approved ? 'request' : 'prompt';
  }
  if (referencesAttempt(pkg)) {
    const references = pkg.references ?? [];
    if ((stage === 'description_review' && !descriptionAccepted) || !references.length) return 'description';
    if (references.some((reference) => !reference.approved)) return 'references';
    if (!pkg.prompt?.approved) return 'prompt';
    return 'request';
  }
  if ((stage === 'description_review' && !descriptionAccepted) || !pkg.keyframes.length) return 'description';
  if (pkg.keyframes.some((frame) => !frame.approved)) return 'frames';
  // План из опор собирается приложением: видеопромпта и запроса у него нет.
  if (shot.staticShot) return 'assemble';
  if (!pkg.prompt?.approved) return 'prompt';
  if (shot.lipsync && !pkg.speech) return 'speech';
  return 'request';
}

/** Итог шага «Правка»: длина участка, откуда он взят, число картинок и образов. */
function editSummary(pkg: PackageView | null): string | null {
  const edit = pkg?.edit;
  if (!edit) return null;
  const attemptNumber = /attempt-(\d+)$/.exec((edit.package ?? '').replaceAll('\\', '/'))?.[1];
  const from =
    edit.from === 'external'
      ? texts.editFromGuide
      : edit.from === 'attempt'
        ? texts.editFromAttempt({ number: attemptNumber ? String(Number(attemptNumber)) : null })
        : edit.video === 'accepted'
          ? texts.editFromAccepted
          : texts.editFromOriginal;
  return texts.editSummary({
    seconds: formatEditSeconds(edit.seconds),
    from,
    images: pkg?.references?.length ?? 0,
    looks: edit.looks.length
  });
}

/** У листа до подготовки заказа показываем расчёт с запасом. Сохранённое видео
 * и повтор уже имеют окончательную длительность, в том числе в старых попытках. */
export function requestDuration(pkg: PackageView): number | undefined {
  const base = pkg.timing?.request_seconds;
  const ordered = pkg.request?.parameters?.duration;
  if (pkg.generationMethod === 'sheet' || pkg.request?.sheet) {
    if (pkg.request) return Number(ordered ?? base);
    return base ? sheetOrderSeconds(base) : undefined;
  }
  return base ?? Number(ordered);
}

/** Итог шага в его свёрнутой строке. */
function stepSummary(key: PlanStepKey, pkg: PackageView | null, manual: boolean): string | null {
  const frames = pkg?.keyframes.length ?? 0;
  const approved = pkg?.keyframes.filter((frame) => frame.approved).length ?? 0;
  switch (key) {
    case 'edit':
      return editSummary(pkg);
    case 'description':
      if (pkg?.generationMethod === 'sheet') return texts.descriptionSheetSummary(requestDuration(pkg));
      return referencesAttempt(pkg)
        ? texts.descriptionReferencesSummary({ references: pkg?.references?.length ?? 0, seconds: pkg?.timing?.request_seconds })
        : texts.descriptionSummary({ frames, seconds: pkg?.timing?.request_seconds });
    case 'references':
      return texts.referencesSummary({
        approved: pkg?.references?.filter((reference) => reference.approved).length ?? 0,
        references: pkg?.references?.length ?? 0
      });
    case 'frames':
      return texts.framesSummary({ approved, frames });
    case 'prompt':
      return texts.promptSummary({ characters: pkg?.prompt?.text.length ?? 0 });
    case 'speech':
      return pkg?.speech
        ? texts.speechSummary({
            start: formatClock(pkg.speech.start),
            end: formatClock(pkg.speech.end),
            seconds: productionTexts.productionSpeechPanel.seconds(pkg.speech.end - pkg.speech.start)
          })
        : null;
    case 'request':
      if (manual) return texts.manualSummary;
      if (!pkg?.request?.generationId) return pkg?.request?.attemptStatus === 'submission_unknown' ? productionTexts.attemptLabels.submission_unknown : null;
      return texts.requestSummary({ charge: generationTexts.charge(pkg.request) });
    case 'generation':
      return texts.generationSummary;
    case 'assemble':
      return texts.assembleSummary;
    case 'result':
      return texts.resultSummary;
  }
}

/** Фраза шапки: что происходит и чей сейчас ход. */
function nowState(
  current: PlanStepKey,
  pkg: PackageView | null,
  workflow: ProductionWorkflowView | null,
  receiving: boolean,
  manual: boolean
): { now: string; tone: PlanTone } {
  const action = (text: string): { now: string; tone: PlanTone } => ({ now: texts.now({ text }), tone: 'action' });
  const wait = (text: string): { now: string; tone: PlanTone } => ({ now: texts.now({ text }), tone: 'wait' });
  const proposal = workflow?.proposal;
  if (proposal?.status === 'running') return wait(proposal.stage === 'frames' ? texts.frameWorking : texts.agentWorking);
  if (proposal && proposal.status !== 'applied') return action(proposal.status === 'ready' && !proposal.stale ? texts.proposalReady : texts.proposalProblem);
  if (pkg?.request?.notCreatedRecovery) return action(productionTexts.packageResume.finishReset);
  const status = pkg?.request?.attemptStatus;
  if (status === 'downloaded' && pkg?.request?.manualResult && !pkg.request.generationId && ['submitted', 'image_submitted'].includes(pkg.stage))
    return receiving ? wait(texts.manualUploading) : action(productionTexts.packageResume.resume);
  if (status === 'prepared' && receiving) return wait(texts.checkingRequest);
  // Платная опора проходит те же состояния заказа внутри шага «Опоры».
  if (current === 'generation' || (current === 'frames' && pkg?.request?.kind === 'image')) {
    if (status === 'failed') return action(productionTexts.attemptLabels.failed);
    if (status === 'submission_unknown') return action(texts.unknownSubmission);
    if (status === 'submitting') return receiving ? wait(texts.sendingRequest) : action(texts.unknownSubmission);
    if (pkg?.request?.generationId && (REQUEST_IN_FLIGHT.includes(status ?? '') || pkg.stage === 'image_submitted'))
      return receiving ? wait(texts.waitService) : action(texts.receiveResult);
  }
  const pending = pkg?.pendingDecision;
  if (pending?.frame) return action(texts.frameQuestion({ frame: pending.frame }));
  if (pending && pending.stage === 'request_choice') return action(texts.sendRequest);
  if (pending && questionStep(pending.stage) === 'result') return action(texts.reviewResult);
  if (pending) return action(texts.questionOpen);
  switch (current) {
    case 'description':
      return action(texts.prepareDescription);
    case 'frames':
      // В шапке предлагаем только доступное действие. Сама причина остаётся на шаге.
      if (workflow?.reasons.frames) return action(texts.framesBlocked);
      if (workflow?.nextFrame && workflow.reasons.generateFrame) return action(texts.importFrame({ frame: workflow.nextFrame }));
      return action(workflow?.nextFrame ? texts.chooseFrame({ frame: workflow.nextFrame }) : texts.questionOpen);
    case 'edit':
      return action(texts.preparePrompt);
    case 'references':
      return action(texts.approveReferences);
    case 'prompt':
      return action(texts.preparePrompt);
    case 'speech':
      return action(texts.prepareSpeech);
    case 'request':
      if (pkg?.request?.ownVideo) return receiving ? wait(texts.manualUploading) : action(texts.uploadOwnVideo);
      if (manual) return receiving ? wait(texts.manualUploading) : action(pkg?.request ? texts.uploadManual : texts.buildManual);
      return action(pkg?.request ? texts.sendRequest : texts.prepareRequest);
    case 'generation':
      return action(texts.receiveResult);
    case 'assemble':
      return action(texts.assemble);
    case 'result':
      return action(texts.reviewResult);
  }
}

/** Попытка своего видео плана: без описания, опор и промпта, видео пользователь сделал сам. */
export function ownVideoAttempt(pkg: PackageView | null): boolean {
  return !!pkg?.request?.ownVideo;
}

/**
 * Шаги пути плана. Срез речи есть только у речевого плана; newAttempt — пользователь сам начал
 * новую попытку; receiving — приложение сейчас отправляет запрос или получает результат. У попытки
 * своего видео путь короткий: «Своё видео» (загрузка, если она не состоялась) и «Результат». У
 * плана из опор — «Сборка»: приложение собирает видео из опор, предпросмотр
 * принимается там же.
 */
export function planPath(
  shot: ShotProduction,
  pkg: PackageView | null,
  workflow: ProductionWorkflowView | null,
  newAttempt = false,
  receiving = false,
  sheetSelected = false
): PlanPath {
  const manual = manualGeneration(pkg, workflow);
  const own = ownVideoAttempt(pkg);
  const byReferences = referencesAttempt(pkg);
  const bySheet = pkg ? pkg.generationMethod === 'sheet' : sheetSelected || !!workflow?.sheet;
  const byEdit = editAttempt(pkg);
  const byVideoGuide = pkg?.edit?.from === 'external';
  // Финал заказывают по готовой работе. У него нет шагов изменения исходной постановки и промпта.
  const keys: PlanStepKey[] = pkg?.request?.finalSource
    ? ['request', 'generation', 'result']
    : own
      ? ['request', 'result']
      : byEdit
        ? ['edit', 'prompt', 'request', 'generation', 'result']
        : bySheet
          ? ['description', 'prompt', 'request', 'generation', 'result']
          : byReferences
            ? ['description', 'references', 'prompt', 'request', 'generation', 'result']
            : shot.staticShot
              ? ['description', 'frames', 'assemble', 'result']
              : [
                  'description',
                  'frames',
                  'prompt',
                  ...(shot.lipsync ? (['speech'] as const) : []),
                  'request',
                  ...(manual ? [] : (['generation'] as const)),
                  'result'
                ];
  const current = currentStep(shot, pkg, workflow, newAttempt);
  const index = keys.indexOf(current);
  const finished = current === 'result' && (pkg ? pkg.stage === 'accepted' : !!shot.asset);
  const steps = keys.map((key, position): PlanStep => {
    const status: PlanStepStatus = position < index || finished ? 'done' : position === index ? 'current' : 'future';
    return {
      key,
      title:
        own && key === 'request'
          ? texts.titles.ownVideo
          : manual && key === 'request'
            ? texts.titles.manual
            : byVideoGuide && key === 'edit'
              ? texts.titles.videoGuide
              : texts.titles[key],
      status,
      summary:
        status === 'future'
          ? manual && key === 'request'
            ? texts.after.manual
            : shot.staticShot && key === 'result'
              ? texts.after.staticResult
              : bySheet && key === 'prompt'
                ? texts.after.references
                : byReferences && key === 'prompt'
                  ? texts.after.promptByReferences
                  : byEdit && key === 'prompt'
                    ? byVideoGuide
                      ? productionTexts.videoGuide.promptAfter
                      : texts.after.promptByEdit
                    : texts.after[key]
          : status === 'done' || (key === 'frames' && !!pkg?.keyframes.length) || (key === 'references' && !!pkg?.references?.length)
            ? stepSummary(key, pkg, manual)
            : null
    };
  });
  return finished
    ? { steps, current, finished, now: texts.finished, tone: 'done' }
    : { steps, current, finished, ...nowState(current, pkg, workflow, receiving, manual) };
}

// Значение в списке попыток. Выбор комплекта хранится отдельно от путей рабочих папок.
export const ACCEPTED_KIT = '__accepted__';

/** Какая попытка открывается сама: с открытым вопросом, иначе последняя. */
export function defaultAttempt(packages: PackageView[]): PackageView | null {
  return packages.find((pkg) => pkg.pendingDecision) ?? packages.at(-1) ?? null;
}

/**
 * Какую попытку страница закрепляет за планом, пока пользователь сам не выбирал: попытку непринятого предложения агента
 * («__new__» — новая подготовка), иначе defaultAttempt; null — попыток нет. Попытка предложения закрепляется, чтобы
 * после его отклонения или применения просмотр остался на ней, а не ушёл на попытку с открытым вопросом.
 */
export function initialAttempt(shot: Pick<ShotProduction, 'packages' | 'proposal'>): string | null {
  if (shot.proposal) return shot.proposal.packageDir ?? '__new__';
  return defaultAttempt(shot.packages)?.dir ?? null;
}

/** Подпись рабочей попытки в списке и подтверждении удаления. */
export function attemptLabel(pkg: PackageView): string {
  return attemptLabelOf(pkg.relative);
}

/** Подпись попытки по её папке от корня проекта: «Попытка N» по номеру в имени, иначе по имени без служебного пути. */
export function attemptLabelOf(relative: string): string {
  const name = relative.replaceAll('\\', '/').split('/').at(-1) ?? relative;
  const number = /attempt-(\d+)$/.exec(name)?.[1];
  return texts.attempt({ number: number ? String(Number(number)) : name });
}
