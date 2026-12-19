import { productionTexts } from '@shared/texts/production';
/** Черновик замечания и платное подтверждение относятся к показанному вопросу, а не ко всему плану. */
import type { Api } from '@shared/api';
import { attemptLabel, attemptLabelOf } from './planPath';
import type { AcceptOptions, CleanupAttempt, JobInfo, PackageView, ProductionView, ResultMedia, ShotProduction } from '@shared/types';
import { cutSeconds, ratioDecimal } from '@shared/video';

export function decisionNoteKey(pkg: PackageView): string {
  return `${pkg.dir}\0${pkg.decisionToken ?? JSON.stringify(pkg.pendingDecision)}`;
}

/** До вызова API различаем причины отказа по ключу решения. Окно получает прежнее сообщение через Error.message. */
class DecisionError extends Error {
  constructor(readonly reason: keyof typeof productionTexts.decisions) {
    super(productionTexts.decisions[reason]);
  }
}

/** Проверяет показанный запрос и согласие до единственной отправки. Повтор после ошибки требует нового подтверждения. */
export async function sendConfirmedRequest(
  api: Api,
  project: string,
  pkg: PackageView,
  quoteToken?: string,
  unknownCostConsentToken?: string
): Promise<JobInfo | void> {
  if (!pkg.request?.sha256) throw new DecisionError('requestHashMissing');
  if (!quoteToken) throw new DecisionError('quoteRequired');
  // Go атомарно связывает разрешение и отправку с этим снимком запроса.
  if (unknownCostConsentToken) {
    // Согласие относится к показанной оценке; новая подготовка или обновление цены потребуют другого токена.
    if (unknownCostConsentToken !== quoteToken) throw new DecisionError('consentMismatch');
    return api.production.submit(project, pkg.dir, pkg.request.sha256, pkg.decisionToken, quoteToken, unknownCostConsentToken);
  } else {
    return api.production.submit(project, pkg.dir, pkg.request.sha256, pkg.decisionToken, quoteToken);
  }
}

/** Приёмка связана с показанными оригиналами; токен вопроса не заменяет токен результата. */
export interface AcceptTarget {
  shot: string;
  dir: string;
  /** Частота кадров проекта: шкала windowFrames, originalFrames и секунд участка. */
  fps: number;
  resultToken?: string;
  /** У плана уже есть комплект в assets: приёмка возможна только с явной заменой. */
  hasAsset?: boolean;
  /** Длина окна плана и запрошенного оригинала в кадрах: при расхождении «целиком» заведомо не подходит. */
  windowFrames?: number;
  originalFrames?: number;
  /**
   * Настоящие кадр и частота оригинала (ffprobe), если они не совпадают с кадром 1920×1080 и частотой
   * проекта: «целиком» без перекодирования недоступно, видео приводится к кадру проекта участком.
   */
  frameMismatch?: { width: number; height: number; frameRate: string };
  /** Речевой план без подготовленного WAV принять нельзя: accept_shot требует точный срез песни. */
  speechMissing?: boolean;
  /** Другие попытки плана, которые приёмка удалит, с оплаченной генерацией или загруженным видео (production.acceptCleanup). */
  cleanup?: CleanupAttempt[];
}

export function acceptTargetFor(pkg: PackageView, hasAsset: boolean, fps: number, lipsync = false): AcceptTarget {
  const window = pkg.timing?.frames ?? (pkg.timing?.window_seconds ? Math.round(pkg.timing.window_seconds * fps) : undefined);
  // У повтора по сохранённому запросу длительность есть только в параметрах запроса.
  const requested = pkg.timing?.request_seconds ?? Number(pkg.request?.parameters?.duration);
  const original = requested > 0 ? Math.round(requested * fps) : undefined;
  return {
    shot: pkg.shot,
    dir: pkg.dir,
    fps,
    resultToken: pkg.resultToken,
    hasAsset,
    windowFrames: window,
    originalFrames: original,
    speechMissing: lipsync && !pkg.speech
  };
}

/**
 * Уточняет цель приёмки настоящими параметрами оригинала: длина берётся из видео, а не из запроса
 * (у своего видео и ручной генерации запроса к сервису нет), несовпадающие кадр или частота закрывают «целиком».
 */
export function withResultMedia(target: AcceptTarget, media: ResultMedia | null): AcceptTarget {
  if (!media) return target;
  const originalFrames = media.seconds > 0 ? Math.round(media.seconds * target.fps) : target.originalFrames;
  const sameFrame = media.width === 1920 && media.height === 1080 && media.frameRate === `${target.fps}/1`;
  return { ...target, originalFrames, frameMismatch: sameFrame ? undefined : { width: media.width, height: media.height, frameRate: media.frameRate } };
}

/**
 * Строки предупреждения окна приёмки об удаляемых оплаченных попытках: подпись попытки, что в ней оплачено и сколько.
 * Суммы разных сервисов и валют не складываются, а перечисляются; неизвестная часть делает сумму нижней границей.
 */
export function cleanupLines(attempts: CleanupAttempt[]): string[] {
  const texts = productionTexts.acceptResultDialog;
  return attempts.map((attempt) =>
    texts.cleanupItem({
      label: attemptLabelOf(attempt.relative),
      parts: texts.cleanupParts({ video: attempt.paidVideo, uploaded: attempt.uploadedVideo, images: attempt.paidImages }),
      price: texts.cleanupPrice({
        amounts: attempt.totals.map((total) => productionTexts.shotSpend.amount({ amount: total.amount, unit: total.unit })).join(' + '),
        unknown: attempt.unknown
      })
    })
  );
}

/** Оригинал короче окна удерживает последний кадр, длиннее — обрезается по окну; совпадающий принимается целиком.
 * Конец участка — секунды кадра до тысячных: так окно передаёт номер кадра в Go (cutSeconds). */
export function defaultAcceptOptions(target: AcceptTarget): AcceptOptions {
  const base: AcceptOptions = { mode: 'full', cutStart: 0, cutEnd: 0, speed: '1', holdFirst: 0, holdLast: 0 };
  const { windowFrames: window, originalFrames: original } = target;
  if (target.frameMismatch && window) {
    // Кадр или частота другие: участок по длине окна, недостающее удерживается последним кадром.
    const length = original ?? window;
    return { ...base, mode: 'cut', cutEnd: cutSeconds(Math.min(window, length), target.fps), holdLast: Math.max(0, window - length) };
  }
  if (!window || !original || window === original) return base;
  return { ...base, mode: 'cut', cutEnd: cutSeconds(Math.min(window, original), target.fps), holdLast: Math.max(0, window - original) };
}

/** Цель «Изменить участок» принятого плана: окно плана, папка комплекта; токена результата нет — источник сам комплект. */
export function recutTargetFor(shot: ShotProduction, fps: number): AcceptTarget {
  return { shot: shot.id, dir: shot.asset?.dir ?? '', fps, windowFrames: Math.round((shot.end - shot.start) * fps) };
}

/**
 * Уточняет цель «Изменить участок» длиной оригинала комплекта. Кадр и частота не сверяются: участок принятого
 * плана всегда собирается заново, и выбора «целиком», к которому относятся предупреждения о несовпадении, нет.
 */
export function withKitMedia(target: AcceptTarget, media: ResultMedia): AcceptTarget {
  return media.seconds > 0 ? { ...target, originalFrames: Math.round(media.seconds * target.fps) } : target;
}

/** Прежний участок принятого плана (accepted_edit): границы на кадрах до тысячных, скорость (или части скорости)
 * десятичной дробью, как её вводят в окне, удержания в кадрах. Манифест хранит скорость точной дробью («9/10»).
 * null — у комплекта нет участка оригинала (план не из видео или собран из опор). */
export function recutOptionsFor(shot: ShotProduction, fps: number): AcceptOptions | null {
  const edit = shot.asset?.edit;
  if (!edit?.sourceInterval || !shot.asset?.original) return null;
  const [start, end] = edit.sourceInterval;
  return {
    mode: 'cut',
    cutStart: cutSeconds(Math.round(start * fps), fps),
    cutEnd: cutSeconds(Math.round(end * fps), fps),
    ...(edit.speedParts.length > 1
      ? { speedParts: edit.speedParts.map((part) => ({ end: cutSeconds(Math.round(part.end * fps), fps), speed: ratioDecimal(part.speed) })) }
      : { speed: ratioDecimal(edit.speed || '1') }),
    holdFirst: Math.round(edit.holdFirst * fps),
    holdLast: Math.round(edit.holdLast * fps)
  };
}

/** Подставляет токен показанных оригиналов только после проверки согласия на замену комплекта. */
export async function acceptShownResult(api: Api, project: string, target: AcceptTarget, options: AcceptOptions): Promise<JobInfo> {
  if (!target.resultToken) throw new DecisionError('resultUnconfirmed');
  if (target.hasAsset && !options.replaceExisting) throw new DecisionError('replacementRequired');
  return api.production.accept(project, target.shot, target.dir, { ...options, expectedCleanup: target.cleanup, expectedResultToken: target.resultToken });
}

/** Проба стыков собирается с соседями по шкале: предыдущий план, сам план и следующий. */
export function reviewShots(view: ProductionView, shotId: string): string[] {
  const index = view.shots.findIndex((shot) => shot.id === shotId);
  if (index === -1) return [shotId];
  return view.shots.slice(Math.max(0, index - 1), index + 2).map((shot) => shot.id);
}

/** Маршрут монтажа для пробы стыков: соседи по шкале и результат показанной попытки на дорожке сцены. */
export function reviewMontageRoute(view: ProductionView, pkg: PackageView, project: string): string {
  const download = pkg.request?.downloads[0];
  const root = project.replace(/[\\/]+$/, '');
  const relative =
    download && (download.startsWith(root + '/') || download.startsWith(root + '\\')) ? download.slice(root.length + 1).replaceAll('\\', '/') : null;
  const source = relative ? `&source=${encodeURIComponent(`${pkg.shot}:${relative}`)}` : '';
  return `/project/montage?shots=${reviewShots(view, pkg.shot).join(',')}${source}`;
}

/** regenerate_shot печатает JSON с полем package: это папка новой попытки, которую страница открывает сама. */
export function regeneratedPackage(log: string): string | null {
  const matches = log.match(/\{[^\n]*"package"[^\n]*\}/g);
  for (const candidate of (matches ?? []).reverse()) {
    try {
      const data = JSON.parse(candidate) as { package?: unknown };
      if (typeof data.package === 'string' && data.package) return data.package;
    } catch {
      // Строка журнала не является JSON целиком: проверяем предыдущие.
    }
  }
  return null;
}

/** В очереди остаются сохранённые неотправленные запросы, включая опоры изображений. */
export function isQueuedPackage(pkg: PackageView): boolean {
  return pkg.relative.replaceAll('\\', '/').startsWith('plan/awaiting/') && pkg.request?.attemptStatus === 'prepared';
}

/** park переименовывает папку попытки в ID плана: перенос узнаём по плану и неизменному SHA запроса. */
export function relocatedPackage(pkg: PackageView, view: ProductionView): PackageView | null {
  if (!pkg.request?.sha256) return null;
  const candidates = view.shots
    .filter((shot) => shot.id === pkg.shot)
    .flatMap((shot) => shot.packages)
    .filter((candidate) => isQueuedPackage(candidate) && candidate.request?.sha256 === pkg.request?.sha256);
  return candidates.length === 1 ? candidates[0] : null;
}

/** Попытка с оплаченной генерацией: у сервиса есть номер задания или списание. Её удаление кредиты не возвращает. */
export function isPaidAttempt(pkg: PackageView): boolean {
  return !!pkg.request?.generationId || (pkg.request?.creditsConsumed ?? null) !== null;
}

/** Скачанный оригинал видео попытки плана: исходник своего видео, собранного из него вне приложения. */
export interface AttemptOriginal {
  label: string;
  /** Абсолютный путь оригинала: Go копирует его в попытку своего видео как «Исходное видео правки». */
  path: string;
  paid: boolean;
}

/**
 * Оригиналы видео попыток плана, кроме exceptDir, по порядку попыток. Своё видео часто собирают из оригинала попытки
 * (обрезка, заплатка), а приёмка удаляет попытки плана: выбранный исходником оригинал уходит в комплект и сохраняется.
 */
export function attemptOriginals(packages: PackageView[], exceptDir?: string): AttemptOriginal[] {
  return packages.flatMap((pkg) => {
    const path = pkg.dir !== exceptDir && pkg.request?.kind !== 'image' ? pkg.request?.downloads.find((file) => /\.mp4$/i.test(file)) : undefined;
    return path ? [{ label: attemptLabel(pkg), path, paid: isPaidAttempt(pkg) }] : [];
  });
}

/**
 * Непринятые результаты попыток плана, кроме exceptDir, одной строкой для предупреждения: приёмка другого видео
 * очищает рабочие попытки плана вместе с ними. null — таких нет.
 */
export function unacceptedResults(packages: PackageView[], exceptDir?: string): string | null {
  const waiting = packages.filter((pkg) => pkg.dir !== exceptDir && pkg.stage !== 'accepted' && pkg.request?.attemptStatus === 'downloaded');
  if (!waiting.length) return null;
  return waiting.map((pkg) => productionTexts.ownVideo.unacceptedAttempt({ label: attemptLabel(pkg), paid: isPaidAttempt(pkg) })).join(', ');
}
