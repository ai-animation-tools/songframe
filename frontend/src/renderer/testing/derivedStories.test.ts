/** Модель повторной сборки хранит последнюю пробу независимо от завершения нового задания. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DerivedShotRecipe } from '@shared/derived-shot';
import { createDerivedScenario, DERIVED_BUILD_FAILURE, DERIVED_RECIPE, derivedPreview } from './derivedStories';

let model: ReturnType<typeof createDerivedScenario>;
beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  model?.dispose();
  vi.useRealTimers();
});

/** Время двигает только таймеры локального API: запуск отвечает раньше завершения задания. */
async function start(recipe: DerivedShotRecipe = DERIVED_RECIPE) {
  const pending = model.api.derivedShots.build('/synthetic', 'M02', recipe);
  await vi.advanceTimersByTimeAsync(400);
  return pending;
}
const view = () => model.api.derivedShots.view('/synthetic', 'M02');

describe('последняя проба в модели производного плана', () => {
  it('сохраняет показанный результат во время сборки и после сбоя, успешный повтор заменяет его', async () => {
    const previous = derivedPreview();
    model = createDerivedScenario({ view: { preview: previous }, failBuildOnce: true });
    const started = await start();
    expect(started.preview).toEqual(previous);
    expect(started.job?.status).toBe('running');
    await vi.advanceTimersByTimeAsync(1000);
    const failed = await view();
    expect(failed.job?.status).toBe('failed');
    expect(failed.job?.error).toBe(DERIVED_BUILD_FAILURE);
    expect(failed.preview).toEqual(previous);
    await start();
    await vi.advanceTimersByTimeAsync(1000);
    const done = await view();
    expect(done.job?.status).toBe('done');
    expect(done.preview?.id).not.toBe(previous.id);
    expect(done.preview?.fresh).toBe(true);
    expect(previous.id).toBe('preview-1');
  });

  it('после изменения рецепта оставляет прежнюю пробу устаревшей при сбое новой сборки', async () => {
    const previous = derivedPreview();
    model = createDerivedScenario({ view: { preview: previous }, failBuildOnce: true });
    const recipe: DerivedShotRecipe = { mode: 'repeat', start_frame: 2, end_frame_exclusive: 32 };
    const started = await start(recipe);
    expect(started.preview).toMatchObject({ id: previous.id, recipe: previous.recipe, fresh: false });
    await vi.advanceTimersByTimeAsync(1000);
    expect((await view()).preview).toMatchObject({ id: previous.id, recipe: previous.recipe, fresh: false });
  });

  it('не придумывает готовую пробу при сбое первой сборки', async () => {
    model = createDerivedScenario({ failBuildOnce: true });
    expect((await start()).preview).toBeNull();
    await vi.advanceTimersByTimeAsync(1000);
    const failed = await view();
    expect(failed.job?.status).toBe('failed');
    expect(failed.preview).toBeNull();
  });
});
