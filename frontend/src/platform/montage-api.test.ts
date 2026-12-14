/**
 * Адаптер группы montage: все шесть методов идут в MontageService без преобразования черновика
 * (Go сам проверяет и нормализует его). Проверяются аргументы bindings,
 * `id ?? null` при сохранении, приведение задания экспорта и применения к JobInfo контракта и
 * отмена выбора файла пробы. Bindings подменяются целиком: Wails runtime и Go не запускаются.
 */
import { describe, expect, it, vi } from 'vitest';
import type { MontageDraft } from '@shared/montage';
import { createApi, type Bindings } from './api';
import { expectApiFailure, serviceFailure } from './api-test-helpers';

const draft: MontageDraft = {
  schema_version: 1,
  name: 'Режиссёрская версия',
  audio: { path: 'source/track.wav', start_frame: 0, end_frame_exclusive: 90 },
  clips: [],
  base_scenes_sha256: 'a'.repeat(64),
  base_manifest_sha256: {}
};

/** Задание Go: поля modelDownload и error адаптер не передаёт в контракт. */
const goJob = {
  id: 'job-1',
  project: '/клип',
  kind: 'tool',
  title: 'Применение монтажа',
  status: 'running',
  startedAt: '2026-11-05T12:00:00Z',
  finishedAt: null,
  log: '',
  code: null,
  steps: [],
  modelDownload: null,
  error: null
};

function harness(montage: Record<string, unknown>) {
  const b = { montage: async () => montage as never } as unknown as Bindings;
  return createApi(b);
}

describe('montage поверх MontageService', () => {
  it('передаёт последний экспорт из каталога вместе с актуальным заданием', async () => {
    const lastExport = { job: { ...goJob, status: 'done' }, video: 'plan/batches/review-manual-session/review.mp4' };
    const view = { scenarioStatus: 'ready', problems: [], lastExport };
    const View = vi.fn(async () => view);
    await expect(harness({ View }).montage.view('/клип')).resolves.toStrictEqual(view);
    expect(View).toHaveBeenCalledWith('/клип');
  });

  it('передаёт черновик без изменений, сохраняет новый черновик с id null', async () => {
    const saved = { id: 'id-1', name: draft.name, updatedAt: '2026-11-05T12:00:00.000Z' };
    const Save = vi.fn(async () => saved);
    const Load = vi.fn(async () => structuredClone(draft));
    const api = harness({ Save, Load });
    await expect(api.montage.save('/клип', draft)).resolves.toStrictEqual(saved);
    await api.montage.save('/клип', draft, 'id-1');
    expect(Save.mock.calls).toStrictEqual([
      ['/клип', draft, null],
      ['/клип', draft, 'id-1']
    ]);
    await expect(api.montage.load('/клип', 'id-1')).resolves.toStrictEqual(draft);
    expect(Load).toHaveBeenCalledWith('/клип', 'id-1');
  });

  it('удаление черновика передаёт проект и идентификатор', async () => {
    const Remove = vi.fn(async () => undefined);
    await expect(harness({ Remove }).montage.remove('/клип', 'id-1')).resolves.toBeUndefined();
    expect(Remove).toHaveBeenCalledWith('/клип', 'id-1');
  });

  it('экспорт и применение возвращают задание контракта', async () => {
    const Export = vi.fn(async () => ({ job: goJob, video: 'plan/reviews/montage/latest/review.mp4', newField: 'новое поле Go' }));
    const Apply = vi.fn(async () => goJob);
    const api = harness({ Export, Apply });
    const exported = await api.montage.export('/клип', draft);
    expect(exported.video).toBe('plan/reviews/montage/latest/review.mp4');
    expect(exported).toHaveProperty('newField', 'новое поле Go');
    expect(exported.job).not.toHaveProperty('modelDownload');
    expect(exported.job).not.toHaveProperty('error');
    expect(exported.job.id).toBe('job-1');
    const applied = await api.montage.apply('/клип', draft);
    expect(applied).toStrictEqual(exported.job);
    expect(Export).toHaveBeenCalledWith('/клип', draft);
    expect(Apply).toHaveBeenCalledWith('/клип', draft);
  });

  it('различает отмену диалога, отказ сервиса и путь сохранённой копии без нового экспорта', async () => {
    const project = goJob.project;
    const video = 'plan/batches/review-manual-session/review.mp4';
    const missing = 'нет.mp4';
    const target = '/copies/review.mp4';
    const failure = serviceFailure('Проба монтажа не найдена.');
    const SaveVideo = vi.fn().mockResolvedValueOnce(null).mockRejectedValueOnce(failure.cause).mockResolvedValueOnce(target);
    const Export = vi.fn();
    const api = harness({ SaveVideo, Export });
    // Только готовая проба доходит до диалога. Отказ до выбора файла нельзя принять за отмену.
    await expect(api.montage.saveVideo(project, video)).resolves.toBeNull();
    expect(SaveVideo).toHaveBeenCalledExactlyOnceWith(project, video);
    await expectApiFailure(api.montage.saveVideo(project, missing), 'montage.saveVideo', failure);
    expect(SaveVideo).toHaveBeenCalledTimes(2);
    expect(SaveVideo).toHaveBeenLastCalledWith(project, missing);
    await expect(api.montage.saveVideo(project, video)).resolves.toBe(target);
    expect(SaveVideo).toHaveBeenCalledTimes(3);
    expect(SaveVideo).toHaveBeenLastCalledWith(project, video);
    expect(Export).not.toHaveBeenCalled();
  });
});
