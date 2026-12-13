/** Адаптер сохраняет предупреждение во всех ответах заданий и повторяет только запись истории. */
import { describe, expect, it, vi } from 'vitest';
import { createApi, type Bindings } from './api';

/** Подставляется только сервис заданий; остальные bindings при этих вызовах не нужны. */
function bindings(methods: Record<string, unknown>): Bindings {
  return { jobs: async () => methods } as unknown as Bindings;
}

const job = {
  id: 'tool-1',
  project: '/synthetic/project',
  kind: 'tool',
  title: 'Синтетическое задание',
  status: 'done',
  startedAt: '2026-01-01T10:00:00.000Z',
  finishedAt: '2026-01-01T10:01:00.000Z',
  code: 0,
  log: 'Готово',
  error: null,
  modelDownload: null,
  steps: [],
  storageError: 'Не удалось сохранить журнал.'
};

describe('window.api.jobs.saveHistory', () => {
  it('передаёт ID только SaveHistory и сохраняет storageError отдельно от предметного итога', async () => {
    const SaveHistory = vi.fn(async () => job);
    const api = createApi(bindings({ SaveHistory }));
    const result = await api.jobs.saveHistory(job.id);
    expect(SaveHistory).toHaveBeenCalledExactlyOnceWith(job.id);
    expect(result).toMatchObject({ status: 'done', code: 0, storageError: job.storageError });
    expect(result).not.toHaveProperty('error');
    expect(result).not.toHaveProperty('modelDownload');
  });

  it('сохраняет предупреждение также через List и Get', async () => {
    const api = createApi(bindings({ List: async () => [job], Get: async () => job }));
    expect((await api.jobs.list())[0]).toMatchObject({ storageError: job.storageError, status: 'done' });
    expect(await api.jobs.get(job.id)).toMatchObject({ storageError: job.storageError, status: 'done' });
  });

  it.each([null, undefined])('убирает очищенный storageError %s после успешной записи', async (storageError) => {
    const api = createApi(bindings({ SaveHistory: async () => ({ ...job, storageError }) }));
    const result = await api.jobs.saveHistory(job.id);
    expect(result).not.toHaveProperty('storageError');
    expect(result).toMatchObject({ status: 'done', code: 0, log: 'Готово' });
  });

  it('показывает отказ сервиса и не повторяет SaveHistory автоматически', async () => {
    const SaveHistory = vi.fn(async () => {
      throw Object.assign(new Error('Каталог состояния недоступен.'), { name: 'RuntimeError' });
    });
    const api = createApi(bindings({ SaveHistory }));
    await expect(api.jobs.saveHistory(job.id)).rejects.toMatchObject({ code: 'SERVICE_FAILED', message: 'Каталог состояния недоступен.' });
    expect(SaveHistory).toHaveBeenCalledExactlyOnceWith(job.id);
  });
});

it('передаёт причину остановки через отмену, список и опрос без повторного запроса', async () => {
  const stopped = { ...job, status: 'failed', code: -1, cancelledByUser: true, error: 'same' };
  const failed = { ...job, status: 'failed', code: -1, error: stopped.error };
  const Cancel = vi.fn(async () => stopped);
  const Get = vi.fn(async () => stopped);
  const api = createApi({ ...bindings({ Get, List: async () => [stopped, failed] }), timing: async () => ({ Cancel }) } as unknown as Bindings);
  expect(await api.timing.cancel(job.id)).toMatchObject({ cancelledByUser: true, status: 'failed', code: -1 });
  expect(await api.jobs.get(job.id)).toMatchObject({ cancelledByUser: true });
  const list = await api.jobs.list();
  expect(list.map((item) => item.cancelledByUser)).toEqual([true, undefined]);
  expect(Cancel).toHaveBeenCalledExactlyOnceWith(job.id);
  expect(Get).toHaveBeenCalledExactlyOnceWith(job.id);
});
