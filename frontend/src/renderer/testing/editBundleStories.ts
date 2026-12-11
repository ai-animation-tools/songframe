/** Локальный менеджер пакетов: задание переживает remount карточки, terminal обновляет журнал и список. */
import type { BundleInfo, JobInfo } from '@shared/types';
import type { ApiOverrides } from './storybook';

export const EDIT_BUNDLE_PROJECT = '/mock/bundle-project';
export const EDIT_BUNDLE_TARGET = `${EDIT_BUNDLE_PROJECT}/plan/batches/edit-bundle-20261104-1200`;

/** Пустое состояние содержит готовый список без задания; running заканчивается после нескольких чтений. */
export function editBundleApi(project = EDIT_BUNDLE_PROJECT, initial: 'ready' | 'running' | 'done' | 'failed' = 'ready'): ApiOverrides {
  const target = project === EDIT_BUNDLE_PROJECT ? EDIT_BUNDLE_TARGET : `${project}/plan/batches/edit-bundle-20261104-1200`;
  const bundle: BundleInfo = { dir: target, createdAt: '2026-11-04T12:00:00.000Z', shots: 6, videos: 5, copied: true };
  let polls = 0;
  let job: JobInfo | null =
    initial === 'ready'
      ? null
      : {
          id: 'edit-bundle-story',
          project,
          kind: 'tool',
          title: 'Пакет для монтажёра',
          status: initial,
          startedAt: '2026-11-04T12:00:00.000Z',
          finishedAt: null,
          log: '',
          code: null,
          steps: [{ tool: 'export_edit_bundle', label: 'Экспорт пакета', status: initial, code: null }]
        };
  const finish = (): void => {
    if (!job) return;
    job = {
      ...job,
      status: job.status === 'failed' ? 'failed' : 'done',
      finishedAt: '2026-11-04T12:00:05.000Z',
      log: JSON.stringify({ target, shots: 6, videos: 5, copied_files: 5 }),
      error: job.status === 'failed' ? 'Не удалось сохранить пакет.' : undefined,
      steps: job.steps.map((step) => ({ ...step, status: job?.status === 'failed' ? 'failed' : 'done' }))
    };
  };
  if (job?.status !== 'running') finish();
  return {
    jobs: {
      list: async () => (job ? [{ ...structuredClone(job), log: '' }] : []),
      get: async (id) => {
        if (!job || job.id !== id) return null;
        if (job.status === 'running' && ++polls >= 4) finish();
        return structuredClone(job);
      }
    },
    production: { listBundles: async () => (!job || job.status === 'done' ? [structuredClone(bundle)] : []) }
  };
}
