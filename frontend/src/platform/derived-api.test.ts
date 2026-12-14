/**
 * Адаптер группы derivedShots: четыре метода идут в DerivedShotService без изменения рецепта
 * (Go сам проверяет его), задание вида приводится к JobInfo
 * контракта, ошибка Go становится SERVICE_FAILED. Bindings подменяются целиком.
 */
import { describe, expect, it, vi } from 'vitest';
import type { DerivedShotRecipe } from '@shared/derived-shot';
import { createApi, type Bindings } from './api';
import { expectApiFailure, serviceFailure } from './api-test-helpers';

const recipe: DerivedShotRecipe = { mode: 'repeat', start_frame: 12, end_frame_exclusive: 72 };

const view = {
  project: '/клип',
  shot: 'M05',
  title: 'Вступление',
  action: '',
  sourceShot: 'M03',
  sourceTitle: 'Двор',
  sourcePath: '/клип/assets/shots/M03/video.mp4',
  sourceVersion: 'source-v2',
  targetVersion: 'target-v3',
  sourceFrames: 150,
  targetFrames: 90,
  recipe,
  preview: null,
  job: null,
  problem: null,
  toolsProblem: null,
  hasAsset: false,
  targetExists: false
};

/** Задание Go: поля modelDownload и error адаптер не передаёт в контракт. */
const goJob = {
  id: 'job-1',
  project: '/клип',
  kind: 'tool',
  title: 'Сборка производного плана M05',
  status: 'running',
  startedAt: '2026-11-06T12:00:00Z',
  finishedAt: null,
  log: '',
  code: null,
  steps: [],
  modelDownload: null,
  error: null
};

function harness(derivedShots: Record<string, unknown>) {
  const b = { derivedShots: async () => derivedShots as never } as unknown as Bindings;
  return createApi(b);
}

describe('derivedShots поверх DerivedShotService', () => {
  it('передаёт рецепт без изменений и возвращает вид', async () => {
    const View = vi.fn(async () => view);
    const Save = vi.fn(async () => view);
    const api = harness({ View, Save });
    await expect(api.derivedShots.view('/клип', 'M05')).resolves.toStrictEqual(view);
    await expect(api.derivedShots.save('/клип', 'M05', recipe)).resolves.toStrictEqual(view);
    expect(View).toHaveBeenCalledWith('/клип', 'M05');
    expect(Save).toHaveBeenCalledWith('/клип', 'M05', recipe);
  });

  it('сборка и приёмка приводят задание к контракту', async () => {
    const Build = vi.fn(async () => ({ ...view, job: goJob }));
    const Accept = vi.fn(async () => ({ ...view, job: goJob }));
    const api = harness({ Build, Accept });
    const built = await api.derivedShots.build(view.project, view.shot, structuredClone(recipe));
    expect(Build).toHaveBeenCalledExactlyOnceWith(view.project, view.shot, recipe);
    expect(Accept).not.toHaveBeenCalled();
    expect(built.job?.id).toBe('job-1');
    expect(built.job).not.toHaveProperty('modelDownload');
    expect(built.job).not.toHaveProperty('error');
    await api.derivedShots.accept('/клип', 'M05', 'id-1', 'a'.repeat(64), 'target-v3', true);
    expect(Build).toHaveBeenCalledOnce();
    expect(Accept).toHaveBeenCalledWith('/клип', 'M05', 'id-1', 'a'.repeat(64), 'target-v3', true);
  });

  it('первое принятие передаёт показанное отсутствие цели и replace=false по умолчанию', async () => {
    const Accept = vi.fn(async () => view);
    await harness({ Accept }).derivedShots.accept('/клип', 'M05', 'candidate', 'result', 'target-absent');
    expect(Accept).toHaveBeenCalledExactlyOnceWith('/клип', 'M05', 'candidate', 'result', 'target-absent', false);
  });

  it('при отказе сборки сохраняет рецепт и не запускает повтор, запись или приёмку', async () => {
    const failure = serviceFailure('Материал источника устарел.');
    const Build = vi.fn().mockRejectedValue(failure.cause);
    const Save = vi.fn();
    const Accept = vi.fn();
    const api = harness({ Build, Save, Accept });
    // У вызывающего кода остаётся свой черновик даже после неудачной сборки.
    const draft = structuredClone(recipe);
    await expectApiFailure(api.derivedShots.build(view.project, view.shot, draft), 'derivedShots.build', failure);
    expect(Build).toHaveBeenCalledExactlyOnceWith(view.project, view.shot, recipe);
    expect(draft).toStrictEqual(recipe);
    expect(Save).not.toHaveBeenCalled();
    expect(Accept).not.toHaveBeenCalled();
  });
});
