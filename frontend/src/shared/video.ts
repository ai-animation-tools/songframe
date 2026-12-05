/** Частоты кадров проекта: поле fps в plan/project.json, скопированное в реестр plan/scenes.json.
 * Кадровая сетка проекта общая для сценария, принятых клипов и ручного монтажа; @link ../../docs/montage.md.
 */
export const FRAME_RATES = [24, 25, 30] as const;

/** Частота кадров проекта: одно из FRAME_RATES. */
export type FrameRate = (typeof FRAME_RATES)[number];

/** Частота нового проекта по умолчанию и шкала, пока проект не открыт. */
export const DEFAULT_FPS: FrameRate = 30;

/**
 * Допуск границы монтажного участка, секунды: окно приёмки вводит границу номером кадра и передаёт
 * её секунды до тысячных (cutSeconds; кадр 25 при 30 кадрах/с — 0,833). Тот же допуск у Go (cutFrame
 * в internal/production): секунды кадра до тысячных возвращаются к тому же кадру.
 */
export const CUT_TOLERANCE_SECONDS = 0.0005 + 1e-9;

/** Кадр сетки fps для границы участка в секундах или null, если граница между кадрами. */
export function cutFrameOf(seconds: number, fps: number): number | null {
  if (!Number.isFinite(seconds) || seconds < 0) return null;
  const frame = Math.round(seconds * fps);
  return Number.isSafeInteger(frame) && Math.abs(seconds - frame / fps) <= CUT_TOLERANCE_SECONDS ? frame : null;
}

/** Секунды кадра frame до тысячных: так окно приёмки передаёт границу участка в Go и так пишет её секунды на экране. */
export function cutSeconds(frame: number, fps: number): number {
  return Math.round((frame / fps) * 1000) / 1000;
}

/** Половина кадра округляется вверх, как Decimal в build_review, с поправкой на погрешность Number. */
export function secondsToFrames(seconds: number, fps: number): number {
  const scaled = seconds * fps;
  return Math.floor(scaled + 0.5 + Number.EPSILON * Math.max(1, Math.abs(scaled)) * 4);
}

/**
 * Длина принятого участка в кадрах, как её считает Go (build_review): кадры движения —
 * (конец − начало) / скорость с округлением половины вверх, плюс удержания первого и последнего
 * кадра. Скорость — десятичная дробь с точкой или запятой; частное считается точно в целых числах,
 * чтобы граница округления (половина кадра) совпала с Go. null — граница участка не на сетке,
 * скорость не положительная дробь, удержание не целое неотрицательное или движение короче кадра:
 * такой участок Go отклонит сам.
 */
export function cutResultFrames(startFrame: number | null, endFrame: number | null, speed: string, holdFirst = 0, holdLast = 0): number | null {
  if (startFrame === null || endFrame === null || endFrame <= startFrame) return null;
  if (![holdFirst, holdLast].every((hold) => Number.isSafeInteger(hold) && hold >= 0)) return null;
  const match = /^\s*(\d+)(?:[.,](\d*))?\s*$/.exec(speed);
  if (!match) return null;
  const fraction = match[2] ?? '';
  const numerator = BigInt(match[1] + fraction);
  const denominator = 10n ** BigInt(fraction.length);
  if (numerator === 0n) return null;
  // (span · den / num) с округлением половины вверх: ⌊(2 · span · den + num) / (2 · num)⌋.
  const span = BigInt(endFrame - startFrame);
  const motion = (2n * span * denominator + numerator) / (2n * numerator);
  if (motion < 1n) return null;
  return holdFirst + Number(motion) + holdLast;
}

/** Итог подгонки конца участка под окно: кадр конца или почему его не подобрать. */
export type CutEndFit = { endFrame: number; frames: number } | { reason: 'invalid' | 'holdsTooLong' | 'originalTooShort'; neededFrames?: number };

/**
 * Конец участка, при котором план совпадёт с окном: кадры движения (конец − начало) / скорость с
 * округлением половины вверх плюс удержания дают windowFrames (cutResultFrames). Среди концов,
 * дающих окно, выбирается ближайший к windowFrames − удержания × скорость; при скорости меньше 1
 * точного совпадения может не быть — тогда конец даёт ближайшую меньшую длину, недостающее
 * пользователь добирает удержанием (итог участка покажет разницу). Конец не дальше оригинала
 * (originalFrames, если известна длина).
 */
export function fitCutEnd(startFrame: number | null, speed: string, windowFrames: number, holdFirst = 0, holdLast = 0, originalFrames?: number): CutEndFit {
  if (startFrame === null || !Number.isSafeInteger(windowFrames) || windowFrames <= 0) return { reason: 'invalid' };
  if (cutResultFrames(0, 1000, speed, holdFirst, holdLast) === null) return { reason: 'invalid' };
  const motion = windowFrames - holdFirst - holdLast;
  if (motion < 1) return { reason: 'holdsTooLong' };
  const factor = Number(speed.replace(',', '.'));
  const guess = Math.max(1, Math.round(motion * factor));
  // Длина движения не убывает с длиной отрезка: ищем рядом с оценкой самый длинный отрезок не длиннее окна.
  let best: { span: number; frames: number } | null = null;
  for (let span = Math.max(1, guess - 2); span <= guess + 2; span++) {
    const frames = cutResultFrames(0, span, speed, holdFirst, holdLast);
    if (frames === null || frames > windowFrames) continue;
    if (!best || frames > best.frames || (frames === best.frames && Math.abs(span - motion * factor) < Math.abs(best.span - motion * factor))) {
      best = { span, frames };
    }
  }
  if (!best) return { reason: 'invalid' };
  const endFrame = startFrame + best.span;
  if (originalFrames !== undefined && endFrame > originalFrames) return { reason: 'originalTooShort', neededFrames: endFrame };
  return { endFrame, frames: best.frames };
}

/** Участок длиной в окно у края оригинала: кадры начала и конца или почему его не поставить. */
export type EdgeCut =
  { startFrame: number; endFrame: number; frames: number } | { reason: 'invalid' | 'holdsTooLong' | 'originalTooShort'; neededFrames?: number };

/**
 * Участок, прижатый к началу (edge 'start') или концу ('end') оригинала, длиной в окно плана при этой
 * скорости и удержаниях: длина отрезка — та же, что подобрала бы подгонка конца от кадра 0 (fitCutEnd),
 * поэтому при скорости меньше 1 итог может быть на кадр-два короче окна — недостачу добирает удержание
 * последнего кадра. originalFrames — длина оригинала в кадрах проекта.
 */
export function windowCutAtEdge(edge: 'start' | 'end', originalFrames: number, speed: string, windowFrames: number, holdFirst = 0, holdLast = 0): EdgeCut {
  if (!Number.isSafeInteger(originalFrames) || originalFrames <= 0) return { reason: 'invalid' };
  const fitted = fitCutEnd(0, speed, windowFrames, holdFirst, holdLast);
  if (!('endFrame' in fitted)) return fitted;
  const span = fitted.endFrame;
  if (span > originalFrames) return { reason: 'originalTooShort', neededFrames: span };
  return edge === 'start'
    ? { startFrame: 0, endFrame: span, frames: fitted.frames }
    : { startFrame: originalFrames - span, endFrame: originalFrames, frames: fitted.frames };
}

/** Итог подгонки скорости под окно: скорость десятичной дробью с точкой и длина в кадрах или почему её не подобрать. */
export type SpeedFit = { speed: string; frames: number } | { reason: 'invalid' | 'holdsTooLong' };

/**
 * Скорость до сотых, при которой отрезок startFrame–endFrame с удержаниями займёт окно плана: самая
 * быстрая из скоростей с шагом 0,01, при которой кадров движения (cutResultFrames, как у Go) не больше,
 * чем окно без удержаний. Точной скорости до сотых может не быть: тогда итог на кадр-другой короче окна,
 * недостачу добирает удержание последнего кадра (как у подгонки конца).
 */
export function fitCutSpeed(startFrame: number | null, endFrame: number | null, windowFrames: number, holdFirst = 0, holdLast = 0): SpeedFit {
  if (startFrame === null || endFrame === null || endFrame <= startFrame || !Number.isSafeInteger(windowFrames) || windowFrames <= 0)
    return { reason: 'invalid' };
  if (![holdFirst, holdLast].every((hold) => Number.isSafeInteger(hold) && hold >= 0)) return { reason: 'invalid' };
  const motion = windowFrames - holdFirst - holdLast;
  if (motion < 1) return { reason: 'holdsTooLong' };
  const span = endFrame - startFrame;
  // Кадров движения тем меньше, чем выше скорость: от оценки снизу идём к первой скорости, что влезает в окно.
  for (let hundredths = Math.max(1, Math.floor((span * 100) / motion) - 1); ; hundredths++) {
    const speed = hundredthsDecimal(hundredths);
    const frames = cutResultFrames(startFrame, endFrame, speed, holdFirst, holdLast);
    if (frames === null) return { reason: 'invalid' };
    if (frames <= windowFrames) return { speed, frames };
  }
}

/** Сотые доли в записи поля скорости: 70 → «0.7», 100 → «1», 125 → «1.25». */
function hundredthsDecimal(hundredths: number): string {
  const whole = Math.floor(hundredths / 100);
  const rest = hundredths % 100;
  return rest ? `${whole}.${String(rest).padStart(2, '0').replace(/0$/, '')}` : String(whole);
}

/**
 * Спокойный диапазон скорости участка: за его пределами замедление или ускорение заметно на быстром
 * движении (рывки, дёрганая моторика), поэтому окно приёмки предупреждает о нём.
 */
export const CALM_SPEED = { min: 0.7, max: 1.2 } as const;

/** Скорость, записанная дробью, вне CALM_SPEED; нераспознанная запись — не предупреждение (её отклонит итог участка). */
export function speedOutsideCalm(speed: string | undefined): boolean {
  const value = Number((speed ?? '1').replace(',', '.'));
  return Number.isFinite(value) && value > 0 && (value < CALM_SPEED.min || value > CALM_SPEED.max);
}

/** Часть участка со своей скоростью: кадр конца на сетке проекта (null — граница между кадрами) и скорость. */
export interface SpeedPartFrames {
  endFrame: number | null;
  speed: string;
}

/**
 * Длина участка из частей в кадрах, как её считает Go: кадры движения каждой части округляются
 * отдельно (cutResultFrames), затем складываются с удержаниями. Частей не меньше двух, концы по
 * возрастанию; null — участок такой Go отклонит.
 */
export function partsResultFrames(startFrame: number | null, parts: SpeedPartFrames[], holdFirst = 0, holdLast = 0): number | null {
  if (startFrame === null || parts.length < 2) return null;
  if (![holdFirst, holdLast].every((hold) => Number.isSafeInteger(hold) && hold >= 0)) return null;
  let from = startFrame;
  let motion = 0;
  for (const part of parts) {
    const frames = cutResultFrames(from, part.endFrame, part.speed);
    if (frames === null || part.endFrame === null) return null;
    motion += frames;
    from = part.endFrame;
  }
  return holdFirst + motion + holdLast;
}

/**
 * Скорость из манифеста (точная дробь «9/10») в записи поля скорости: десятичная дробь с точкой.
 * Дробь со знаменателем из двоек и пятёрок переводится точно, иначе — до шести знаков; десятичная
 * запись остаётся как есть.
 */
export function ratioDecimal(ratio: string): string {
  const match = /^\s*(\d+)\s*\/\s*(\d+)\s*$/.exec(ratio);
  if (!match) return ratio;
  const numerator = BigInt(match[1]);
  const denominator = BigInt(match[2]);
  if (denominator === 0n) return ratio;
  let rest = denominator;
  let digits = 0;
  for (const prime of [2n, 5n]) while (rest % prime === 0n) rest /= prime;
  if (rest === 1n) {
    while (10n ** BigInt(digits) % denominator !== 0n) digits++;
    const scaled = (numerator * 10n ** BigInt(digits)) / denominator;
    const text = scaled.toString().padStart(digits + 1, '0');
    return digits ? `${text.slice(0, -digits)}.${text.slice(-digits)}`.replace(/\.?0+$/, '') : text;
  }
  return String(Number((Number(numerator) / Number(denominator)).toFixed(6)));
}
