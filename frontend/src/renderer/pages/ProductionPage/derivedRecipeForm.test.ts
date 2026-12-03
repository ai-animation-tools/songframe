import { describe, expect, it } from 'vitest';
import { checkedDerivedRecipe } from '@shared/derived-shot';
import { draftRecipe, recipeDraft, recipeInfo, sameRecipe, startForTrimEnd, trimEndFrame } from './derivedRecipeForm';

describe('кадровая форма производного плана', () => {
  it.each(['', '-1', '1.5', ' 1 ', 'NaN', '9007199254740992'])('не принимает нецелое или пустое поле %s', (start) => {
    expect(draftRecipe({ mode: 'trim', start, end: '', frame: '0', smooth: false })).toBeNull();
  });
  it('сохраняет явный нулевой кадр и исключающую правую границу', () => {
    expect(draftRecipe({ mode: 'fit', start: '0', end: '45', frame: '0', smooth: false })).toEqual({ mode: 'fit', start_frame: 0, end_frame_exclusive: 45 });
    expect(draftRecipe({ mode: 'repeat', start: '45', end: '45', frame: '0', smooth: false })).toBeNull();
    expect(sameRecipe({ start_frame: 3, mode: 'trim' }, { mode: 'trim', start_frame: 3 })).toBe(true);
    expect(recipeDraft(null).mode).toBe('');
  });
  it('дорисовка — по умолчанию у нового рецепта, в рецепт попадает только у «Подогнать скоростью» и переживает обратное чтение', () => {
    expect(recipeDraft(null).smooth).toBe(true);
    expect(recipeDraft({ mode: 'trim', start_frame: 3 }).smooth).toBe(true);
    expect(recipeDraft({ mode: 'fit', start_frame: 0, end_frame_exclusive: 45 }).smooth).toBe(false);
    const smooth = draftRecipe({ mode: 'fit', start: '0', end: '45', frame: '0', smooth: true });
    expect(smooth).toEqual({ mode: 'fit', start_frame: 0, end_frame_exclusive: 45, smooth: true });
    expect(recipeDraft(smooth).smooth).toBe(true);
    expect(draftRecipe({ mode: 'repeat', start: '0', end: '45', frame: '0', smooth: true })).toEqual({
      mode: 'repeat',
      start_frame: 0,
      end_frame_exclusive: 45
    });
    expect(sameRecipe(smooth, { mode: 'fit', start_frame: 0, end_frame_exclusive: 45 })).toBe(false);
    expect(recipeInfo({ mode: 'fit', start_frame: 5, end_frame_exclusive: 35, smooth: true }, 90)).toContain('Повторы кадров убираются');
    expect(recipeInfo({ mode: 'fit', start_frame: 5, end_frame_exclusive: 35 }, 90)).toContain('Без дорисовки');
    for (const recipe of [
      { mode: 'fit', start_frame: 0, end_frame_exclusive: 10, smooth: false },
      { mode: 'repeat', start_frame: 0, end_frame_exclusive: 10, smooth: true },
      { mode: 'trim', start_frame: 0, smooth: true }
    ])
      expect(() => checkedDerivedRecipe(recipe)).toThrow();
  });
  it('объясняет замедление, ускорение, частичный последний цикл и точное удержание', () => {
    expect(recipeInfo({ mode: 'fit', start_frame: 5, end_frame_exclusive: 35 }, 90)).toContain('скорость 0.333×. Движение будет замедлено');
    expect(recipeInfo({ mode: 'fit', start_frame: 5, end_frame_exclusive: 185 }, 90)).toContain('скорость 2.000×. Движение будет ускорено');
    expect(recipeInfo({ mode: 'repeat', start_frame: 5, end_frame_exclusive: 35 }, 95)).toContain('полных повторов 3, затем 5 кадров');
    expect(recipeInfo({ mode: 'still', frame: 10 }, 90)).toBe('Кадр 10 удерживается 90 кадров без движения.');
    expect(recipeInfo({ mode: 'trim', start_frame: 10 }, 90)).toContain('Кадры [10, 100)');
  });

  it('конец обрезки — другая запись начала при длине плана', () => {
    expect(trimEndFrame(recipeDraft({ mode: 'trim', start_frame: 10 }), 90)).toBe('100');
    expect(trimEndFrame({ mode: 'trim', start: '', end: '', frame: '0', smooth: false }, 90)).toBe('');
    expect(startForTrimEnd('120', 90)).toBe(30);
    expect(startForTrimEnd('90', 90)).toBe(0);
    expect(startForTrimEnd('89', 90)).toBeNull();
    expect(startForTrimEnd('', 90)).toBeNull();
    expect(startForTrimEnd('1.5', 90)).toBeNull();
  });
});
