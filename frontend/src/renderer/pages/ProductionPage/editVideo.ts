/**
 * Расчёты окна «Исправить деталь»: начальный участок исходника, проверка участка по пределам режима правки и счёт
 * картинок с образами. Чистые функции без состояния: пределы и длину исходников сообщает Go (productionWorkflow.editOptions),
 * окончательную проверку делает он же при создании попытки.
 */
import { productionTexts } from '@shared/texts/production';
import type { CastView, PackageEdit } from '@shared/types';
import type { ProductionEditOptions, ProductionEditSource } from '@shared/production-workflow';

/** Изображение и подпись; для кастинга сохраняется код героя. */
export interface EditItem {
  path: string;
  entity?: string;
  label: string;
}

/** Изображения сущностей «В кадре» плана с файлами, доступными для просмотра. */
export function editCastImages(heroes: ProductionEditOptions['heroes'], cast: CastView | null): EditItem[] {
  return heroes.flatMap((hero) => {
    const entity = cast?.cast?.entities.find((item) => item.id === hero.code);
    return (entity?.images ?? []).flatMap((relative, index) => {
      const path = cast?.imagePaths[relative];
      return path ? [{ path, entity: hero.code, label: productionTexts.editVideo.inputs.castImage({ name: hero.name, index: index + 1 }) }] : [];
    });
  });
}

/** Участок исходника в секундах. */
export interface EditSegment {
  start: number;
  end: number;
}

/** Секунды до тысячных: убирает хвосты двоичной дроби, чтобы поля не показывали 6.000000001. */
function round3(value: number): number {
  return Math.round(value * 1000) / 1000;
}

/** Конец участка до тысячных, не дальше конца ролика: округление вверх вывело бы конец за ролик (121 кадр при 24 к/с — 5,0417 с). */
export function editSegmentEnd(value: number, total: number): number {
  return Math.min(round3(value), Math.floor(total * 1000) / 1000);
}

/**
 * Участок, с которого начинается окно. Исходник не длиннее max — целиком. У оригинала комплекта — принятый участок
 * (acceptedStart–acceptedEnd), расширенный до max поровну в обе стороны в пределах ролика (у границы недостающее берётся с другой
 * стороны); принятый участок не короче max обрезается до max от своего начала. Иначе — первые max секунд.
 */
export function initialEditSegment(source: Pick<ProductionEditSource, 'seconds' | 'acceptedStart' | 'acceptedEnd'>, maxSeconds: number): EditSegment {
  const total = source.seconds;
  if (total <= maxSeconds) return { start: 0, end: editSegmentEnd(total, total) };
  const { acceptedStart, acceptedEnd } = source;
  if (acceptedStart == null || acceptedEnd == null || acceptedEnd <= acceptedStart) return { start: 0, end: round3(maxSeconds) };
  const length = acceptedEnd - acceptedStart;
  if (length >= maxSeconds) {
    const start = Math.min(acceptedStart, total - maxSeconds);
    return { start: round3(start), end: editSegmentEnd(start + maxSeconds, total) };
  }
  const extra = (maxSeconds - length) / 2;
  let start = acceptedStart - extra;
  let end = acceptedEnd + extra;
  if (start < 0) {
    end -= start;
    start = 0;
  }
  if (end > total) {
    start -= end - total;
    end = total;
  }
  return { start: round3(Math.max(0, start)), end: editSegmentEnd(end, total) };
}

/** Чем участок не годится: invalid — не заданы или вне ролика, short и long — длина вне предела режима. null — годится. */
export type EditSegmentProblem = 'invalid' | 'short' | 'long' | 'invalidStart' | 'shortSource' | 'lateStart';

export interface EditSegmentLimits {
  minSeconds: number;
  maxSeconds: number;
}

export function editSegmentProblem(segment: Partial<EditSegment>, total: number, limits: EditSegmentLimits): EditSegmentProblem | null {
  const { start, end } = segment;
  if (start === undefined || end === undefined || start < 0 || end > total + 5e-4 || end <= start) return 'invalid';
  // Допуск на тысячные: длина считается из округлённых секунд полей.
  const length = round3(end - start);
  if (length < limits.minSeconds - 1e-6) return 'short';
  if (length > limits.maxSeconds + 1e-6) return 'long';
  return null;
}

/** У эталона режиссёр задаёт только начало. Сравниваем без округления полей до долей секунды. */
export function guideProblem(start: number | undefined, total: number, windowSeconds: number, limits: EditSegmentLimits): EditSegmentProblem | null {
  if (start === undefined || start < 0 || !Number.isFinite(start)) return 'invalidStart';
  if (windowSeconds < limits.minSeconds) return 'short';
  if (windowSeconds > limits.maxSeconds) return 'long';
  if (windowSeconds > total + 1e-6) return 'shortSource';
  return start + windowSeconds > total + 1e-6 ? 'lateStart' : null;
}

export function editSegmentProblemText(problem: EditSegmentProblem, limits: EditSegmentLimits, windowSeconds?: number): string {
  if (problem === 'invalidStart') return productionTexts.videoGuide.invalidStart;
  if (problem === 'shortSource' || problem === 'lateStart') return productionTexts.videoGuide[problem](formatEditSeconds(windowSeconds ?? 0));
  const texts = productionTexts.editVideo.segment;
  return problem === 'invalid' ? texts.invalid : texts[problem]({ min: formatEditSeconds(limits.minSeconds), max: formatEditSeconds(limits.maxSeconds) });
}

/** Длина участка в секундах до тысячных. */
export function editSegmentLength(segment: EditSegment): number {
  return round3(segment.end - segment.start);
}

/** Секунды для текста: до двух знаков без лишних нулей, десятичная запятая. */
export function formatEditSeconds(value: number): string {
  return String(Math.round(value * 100) / 100).replace('.', ',');
}

/** Участок исходника одинаково обозначен в правке и при подтверждении её отправки. */
export function editSegmentLabel(edit: PackageEdit): string {
  return productionTexts.packageEdit.segment({
    start: formatEditSeconds(edit.startSeconds),
    end: formatEditSeconds(edit.endSeconds),
    seconds: formatEditSeconds(edit.seconds)
  });
}
