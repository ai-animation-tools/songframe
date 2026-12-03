import { checkedDerivedRecipe, derivedRecipeProblem, type DerivedShotRecipe, type DerivedShotView } from '@shared/derived-shot';
import { derivedShotTexts as texts } from '@shared/texts/derived-shot';

export interface DerivedRecipeDraft {
  mode: DerivedShotRecipe['mode'] | '';
  start: string;
  end: string;
  frame: string;
  /** Дорисовка кадров у «Подогнать скоростью» (smooth: true в рецепте). Новый рецепт и переход к этому
   * способу — с дорисовкой; выключается отметкой «Без дорисовки кадров». У других способов в рецепт не попадает. */
  smooth: boolean;
}

export function recipeDraft(recipe: DerivedShotRecipe | null): DerivedRecipeDraft {
  return {
    mode: recipe?.mode ?? '',
    start: recipe && 'start_frame' in recipe ? String(recipe.start_frame) : '0',
    end: recipe && 'end_frame_exclusive' in recipe ? String(recipe.end_frame_exclusive) : '',
    frame: recipe?.mode === 'still' ? String(recipe.frame) : '0',
    smooth: recipe?.mode === 'fit' ? recipe.smooth === true : true
  };
}

/** Пустое поле не превращается в нулевой кадр: пользователь должен задать все параметры выбранной операции. */
export function draftRecipe(draft: DerivedRecipeDraft): DerivedShotRecipe | null {
  const frame = (value: string): number => (/^\d+$/.test(value) ? Number(value) : NaN);
  try {
    if (!draft.mode) return null;
    return checkedDerivedRecipe(
      draft.mode === 'still'
        ? { mode: draft.mode, frame: frame(draft.frame) }
        : draft.mode === 'trim'
          ? { mode: draft.mode, start_frame: frame(draft.start) }
          : draft.mode === 'fit' && draft.smooth
            ? { mode: draft.mode, start_frame: frame(draft.start), end_frame_exclusive: frame(draft.end), smooth: true }
            : { mode: draft.mode, start_frame: frame(draft.start), end_frame_exclusive: frame(draft.end) }
    );
  } catch {
    return null;
  }
}

/** Конец обрезки следует из начала и длины плана; пустое начало не даёт числа. */
export function trimEndFrame(draft: DerivedRecipeDraft, targetFrames: number): string {
  return /^\d+$/.test(draft.start) ? String(Number(draft.start) + targetFrames) : '';
}

/** Начало обрезки для введённого конца; конец раньше длины плана или не целое число — null. */
export function startForTrimEnd(end: string, targetFrames: number): number | null {
  if (!/^\d+$/.test(end) || Number(end) < targetFrames) return null;
  return Number(end) - targetFrames;
}

export function sameRecipe(left: DerivedShotRecipe | null, right: DerivedShotRecipe | null): boolean {
  return JSON.stringify(recipeDraft(left)) === JSON.stringify(recipeDraft(right));
}

export function recipeInfo(recipe: DerivedShotRecipe, frames: number): string {
  if (recipe.mode === 'still') return texts.stillInfo({ frame: recipe.frame, frames });
  if (recipe.mode === 'trim') return texts.trimInfo({ start: recipe.start_frame, end: recipe.start_frame + frames, frames });
  const length = recipe.end_frame_exclusive - recipe.start_frame;
  if (recipe.mode === 'repeat') return texts.repeatInfo({ length, cycles: Math.floor(frames / length), rest: frames % length, frames });
  const fit = `${texts.fitInfo({ length, frames, speed: (length / frames).toFixed(3) })} ${length < frames ? texts.slowed : length > frames ? texts.accelerated : texts.sameSpeed}`;
  return recipe.mode === 'fit' ? `${fit} ${recipe.smooth ? texts.smoothInfo : texts.plainInfo}` : fit;
}

/** Приёмка связана с показанным рецептом и кандидатом, а не только с наличием видео. */
export function derivedActionReasons(view: DerivedShotView, draft: DerivedRecipeDraft, busy: boolean) {
  const recipe = draftRecipe(draft);
  const dirty = JSON.stringify(draft) !== JSON.stringify(recipeDraft(view.recipe));
  const shapeProblem = !draft.mode ? texts.chooseModeReason : !recipe ? texts.invalidFrames : null;
  const boundsProblem = recipe ? derivedRecipeProblem(recipe, view.targetFrames, view.sourceFrames) : null;
  const build = busy ? texts.busy : (view.problem ?? view.toolsProblem ?? shapeProblem ?? boundsProblem);
  const preview = view.preview;
  const accept = busy
    ? texts.busy
    : (view.problem ??
      view.toolsProblem ??
      (dirty ? texts.saveFirst : null) ??
      (!preview ? texts.noPreview : preview.accepted ? texts.alreadyAccepted : (preview.problem ?? (!preview.fresh ? texts.stale : null))) ??
      (preview && !sameRecipe(recipe, preview.recipe) ? texts.previewDiffers : null));
  return { recipe, dirty, shapeProblem, boundsProblem, build, accept, save: busy ? texts.busy : (shapeProblem ?? (!dirty ? texts.noChanges : null)) };
}
