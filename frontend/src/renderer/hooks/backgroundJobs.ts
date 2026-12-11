/** Какая страница сама сообщает об итоге задания: на других страницах итог показывает общий наблюдатель. */
import { useEffect } from 'react';
import { commonTexts } from '@shared/texts/common';
import { notificationsTexts } from '@shared/texts/notifications';
import { navigationTexts } from '@shared/texts/navigation';
import type { JobInfo, JobKind } from '@shared/types';
import type { AgentJob } from '@shared/agents';

type ResultChannel = 'tool' | 'agent';

/** Реестр только живых предметных наблюдателей; освобождение экземпляра отзывает его IDs. */
export class ResultOwners {
  private entries = new Map<symbol, { project: string; route: string; channel: ResultChannel; ids: readonly string[] }>();

  /** Регистрация принадлежит экземпляру страницы и снимается его cleanup, включая смену проекта. */
  register(project: string, route: string, channel: ResultChannel, ids: readonly string[]): () => void {
    const token = Symbol();
    this.entries.set(token, { project, route, channel, ids });
    return () => {
      this.entries.delete(token);
    };
  }

  /** Один маршрут не означает владения: нужен тот же проект, канал и реально прочитанное задание. */
  has(project: string | null, route: string, channel: ResultChannel, id: string | undefined): boolean {
    return (
      !!project &&
      !!id &&
      [...this.entries.values()].some((owner) => owner.project === project && owner.route === route && owner.channel === channel && owner.ids.includes(id))
    );
  }
}

export const resultOwners = new ResultOwners();

/** Страница регистрирует лишь IDs, чей результат она действительно читает и показывает. */
export function useJobResultOwner(project: string, route: string, ids: readonly string[], channel: ResultChannel = 'tool'): void {
  const key = JSON.stringify([...new Set(ids)].sort());
  useEffect(() => resultOwners.register(project, route, channel, JSON.parse(key) as string[]), [project, route, channel, key]);
}

const OWNER_ROUTES: Record<JobKind, string[]> = {
  submit: ['/project/production'],
  regenerate: ['/project/production'],
  accept: ['/project/production'],
  contact_sheet: ['/project/production'],
  check: ['/project/checks'],
  // Ручную пробу экспортирует «Монтаж пробы», пробу стыков собирают «Проверки».
  review: ['/project/checks', '/project/montage'],
  animatic: ['/project/animatic'],
  model_download: ['/project/timing'],
  // Общие инструменты запускают монтаж, пакет монтажёра и проверки — каждая из этих страниц сообщает сама.
  tool: ['/project/montage', '/project', '/project/checks']
};

/** Маршрут из hash без параметров: «#/project/montage?shots=…» → «/project/montage». */
export function routeOf(hash: string): string {
  return hash.replace(/^#/, '').split('?')[0] || '/';
}

export function isDerivedJob(job: Partial<Pick<JobInfo, 'steps'>>): boolean {
  return !!job.steps?.some((step) => step.tool === 'derive_shot');
}

/** Новый итог учитывается и без промежуточного running; старую историю при входе не объявляем заново. */
export function newFinishedResult(
  job: { status: string; startedAt: string; previousSession?: boolean },
  previousStatus: string | undefined,
  observerStartedAt: number
): boolean {
  return (
    job.status !== 'running' &&
    (previousStatus === 'running' || (previousStatus === undefined && !job.previousSession && Date.parse(job.startedAt) >= observerStartedAt))
  );
}

/** Производная проба использует те же правила короткого задания, что остальные операции. */
export function newDerivedResult(job: JobInfo, previousStatus: string | undefined, observerStartedAt: number): boolean {
  return isDerivedJob(job) && newFinishedResult(job, previousStatus, observerStartedAt);
}

export function ownerShowsResult(
  job: Pick<JobInfo, 'kind'> & Partial<Pick<JobInfo, 'steps' | 'id' | 'project'>>,
  route: string,
  project: string | null = null
): boolean {
  if ((job.project != null && job.project !== project) || !resultOwners.has(project, route, 'tool', job.id)) return false;
  if (job.steps?.some((step) => ['align_lyrics', 'separate_vocals'].includes(step.tool))) return route === '/project/timing';
  // Ролик с эффектом плана: итог показывает страница «Эффекты».
  if (job.steps?.some((step) => step.tool === 'shot_effects')) return route === '/project/effects';
  // Производные планы сообщает только общий наблюдатель, в том числе после повторного открытия производства.
  if (isDerivedJob(job)) return false;
  return OWNER_ROUTES[job.kind].includes(route);
}

export function finishedNotice(job: Pick<JobInfo, 'title' | 'status' | 'error'>): { message: string; severity: 'success' | 'error' } {
  return job.status !== 'done'
    ? { message: notificationsTexts.backgroundJobFailed({ title: job.title, error: job.error }), severity: 'error' }
    : { message: commonTexts.job.done({ title: job.title }), severity: 'success' };
}

/** Задание рекомендаций по референсам (scenarioworkflow.AdviceTask): его итог показывает «Кастинг». */
export const REFERENCE_ADVICE_TASK = 'ai-clip-reference-advice';

/**
 * Задания агента ведут страницы «Сценарий», «Кастинг» (рекомендации по референсам) и «Производство» (опоры
 * провайдера-агента тоже); правило совпадает с системными уведомлениями.
 */
function agentPage(task: string): { route: string; page: string } {
  if (task === REFERENCE_ADVICE_TASK) return { route: '/project/cast', page: navigationTexts.pages.cast };
  return task.startsWith('ai-clip-scenario:') || task === 'ai-clip-scenario'
    ? { route: '/project/scenario', page: navigationTexts.pages.scenario }
    : { route: '/project/production', page: navigationTexts.pages.production };
}

export function agentOwnerShowsResult(
  job: Pick<AgentJob, 'task'> & Partial<Pick<AgentJob, 'id' | 'project'>>,
  route: string,
  project: string | null = null
): boolean {
  return job.project === project && resultOwners.has(project, route, 'agent', job.id) && agentPage(job.task).route === route;
}

export function agentFinishedNotice(job: Pick<AgentJob, 'task' | 'status'>): { message: string; severity: 'success' | 'warning' | 'error' } {
  const page = agentPage(job.task).page;
  if (job.status === 'completed') return { message: notificationsTexts.backgroundAgentCompleted({ page }), severity: 'success' };
  if (job.status === 'cancelled') return { message: notificationsTexts.backgroundAgentCancelled({ page }), severity: 'warning' };
  return { message: notificationsTexts.backgroundAgentFailed({ page }), severity: 'error' };
}
