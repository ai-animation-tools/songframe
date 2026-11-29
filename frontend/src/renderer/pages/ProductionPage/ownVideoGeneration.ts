/**
 * Черновик входов генерации своего видео: порядок изображений, их роли и промпт, по которым видео сделано вне приложения.
 * Роли по умолчанию следуют за порядком кадров (первый — первый кадр, последний — последний кадр, остальные — промежуточные;
 * референсы не считаются), пока пользователь не выбрал роль сам. Проверка здесь только объясняет недоступность загрузки; окончательно входы
 * проверяет Go (формат файла, роли, предел числа входов).
 */
import { productionTexts } from '@shared/texts/production';
import type { OwnVideoGeneration, OwnVideoInputRole } from '@shared/types';

const texts = productionTexts.ownVideo.generation;

/** Предел числа входов генерации; тот же предел проверяет Go. */
export const OWN_VIDEO_INPUT_LIMIT = 20;

/** Вход черновика: id строки списка (файл может повторяться — например, один кадр первым и последним), путь и роль. */
export interface OwnVideoDraftInput {
  id: string;
  file: string;
  role: OwnVideoInputRole;
  /** Роль выбрана пользователем и при перестановке не пересчитывается. */
  chosen: boolean;
}

/** Роль по умолчанию для кадра на позиции index среди count кадров (референсы не считаются). */
export function defaultRole(index: number, count: number): OwnVideoInputRole {
  if (index === 0) return 'first';
  return index === count - 1 ? 'last' : 'middle';
}

/**
 * Пересчитать роли входов, которые пользователь не выбирал сам: по позиции среди кадров, то есть входов не с ролью
 * «Референс». Референс всегда выбран пользователем и порядок кадров не сдвигает.
 */
export function withDefaultRoles(inputs: OwnVideoDraftInput[]): OwnVideoDraftInput[] {
  const frames = inputs.filter((input) => input.role !== 'reference').length;
  let frame = -1;
  return inputs.map((input) => {
    if (input.role !== 'reference') frame += 1;
    return input.chosen ? input : { ...input, role: defaultRole(frame, frames) };
  });
}

/** Переставить вход на offset позиций (−1 — выше, 1 — ниже); за пределы списка не выходит. */
export function moveInput(inputs: OwnVideoDraftInput[], index: number, offset: number): OwnVideoDraftInput[] {
  const target = index + offset;
  if (index < 0 || index >= inputs.length || target < 0 || target >= inputs.length) return inputs;
  const next = [...inputs];
  [next[index], next[target]] = [next[target], next[index]];
  return withDefaultRoles(next);
}

/** Почему черновик нельзя загрузить: роль не на своём месте или слишком много входов; null — можно. */
export function generationProblem(inputs: OwnVideoDraftInput[]): string | null {
  if (inputs.length > OWN_VIDEO_INPUT_LIMIT) return texts.limit({ limit: OWN_VIDEO_INPUT_LIMIT });
  for (const index of inputs.keys()) {
    const problem = roleProblem(inputs, index);
    if (problem) return problem;
  }
  return null;
}

/**
 * Ошибка роли входа на позиции index: «Первый кадр» — только первым среди кадров, «Последний кадр» — только последним
 * среди кадров; референсы в подсчёт не входят. null — роль допустима.
 */
export function roleProblem(inputs: OwnVideoDraftInput[], index: number): string | null {
  const role = inputs[index].role;
  if (role === 'reference') return null;
  const frames = inputs.filter((input) => input.role !== 'reference');
  const frame = inputs.slice(0, index).filter((input) => input.role !== 'reference').length;
  if (role === 'first' && frame !== 0) return texts.firstNotFirst;
  if (role === 'last' && frame !== frames.length - 1) return texts.lastNotLast;
  return null;
}

/** Сведения для Go: пустой раздел — пустой список и пустой промпт, как у видео без генерации; без правки нет editSource. */
export function generationOf(inputs: OwnVideoDraftInput[], prompt: string, editSource: string | null = null): OwnVideoGeneration {
  return { inputs: inputs.map(({ file, role }) => ({ file, role })), prompt: prompt.trim(), ...(editSource ? { editSource } : {}) };
}
