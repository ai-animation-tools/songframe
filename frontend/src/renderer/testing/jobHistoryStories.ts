/** Локальная модель повторного сохранения: первый отказ, затем успех без повторного запуска задания. */
import type { JobInfo } from '@shared/types';
import type { ApiOverrides } from './storybook';

export const historyStoryJob: JobInfo = {
  id: 'tool-history-1',
  project: '/mock/dialog-draft',
  kind: 'tool',
  title: 'Подготовка синтетического отчёта',
  status: 'done',
  startedAt: '2026-01-01T10:00:00.000Z',
  finishedAt: '2026-01-01T10:01:00.000Z',
  log: 'Отчёт подготовлен.\nПредметное задание завершено.',
  code: 0,
  steps: [{ label: 'Подготовка', tool: 'synthetic', status: 'done', code: 0 }],
  storageError: 'Не удалось записать историю: каталог недоступен.'
};

/** Ответ завершается явно из play: ожидание и повтор не зависят от скорости компьютера. */
export function createJobHistoryStory() {
  let job = structuredClone(historyStoryJob);
  let calls = 0;
  let finish: (() => void) | null = null;
  const api: ApiOverrides = {
    jobs: {
      list: async () => [structuredClone(job)],
      get: async () => structuredClone(job),
      saveHistory: async (id) => {
        if (id !== job.id) throw new Error('В истории нет такого задания.');
        calls++;
        return new Promise<JobInfo>((resolve, reject) => {
          finish = () => {
            finish = null;
            if (calls === 1) {
              reject(new Error('Каталог истории пока недоступен.'));
            } else {
              const { storageError: _storageError, ...saved } = job;
              job = saved;
              resolve(structuredClone(job));
            }
          };
        });
      }
    }
  };
  return {
    api,
    calls: () => calls,
    finish: () => {
      if (!finish) throw new Error('Нет ожидающего сохранения истории.');
      finish();
    }
  };
}
