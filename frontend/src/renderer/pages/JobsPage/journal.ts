/** Хронология опирается на явную связь с заданием, даже когда его итог отличается от итога отправки. */
import type { AgentJob } from '@shared/agents';
import { agentTitle, isAgentProvider } from '@shared/agent-providers';
import { mediaProviderInfo } from '@shared/media-providers';
import { jobsTexts } from '@shared/texts/jobs';
import { promptLogTexts } from '@shared/texts/prompt-log';
import type { JobInfo, PromptLogStatus, PromptLogSummary } from '@shared/types';
import type { ProjectLog } from './usePromptLog';

/** Цвет итога: заметный чип, а не серая подпись. */
export const STATUS_COLORS: Record<PromptLogStatus, 'success' | 'error' | 'warning' | 'info'> = {
  running: 'info',
  completed: 'success',
  failed: 'error',
  cancelled: 'warning',
  interrupted: 'warning'
};

export type JournalFilter = keyof typeof jobsTexts.filters;

type Job = { type: 'agent'; job: AgentJob } | { type: 'tool'; job: JobInfo };
export type Row = (Job | { type: 'send'; job: PromptLogSummary }) & {
  project: string;
  sends: PromptLogSummary[];
  status: PromptLogStatus;
  title: string;
  executor: string;
  key: string;
};

export function executorTitle(entry: Pick<PromptLogSummary, 'kind' | 'executor'>): string {
  if (entry.kind === 'agent' || entry.kind === 'agent_images') return isAgentProvider(entry.executor) ? agentTitle(entry.executor) : entry.executor;
  return mediaProviderInfo(entry.executor, entry.kind)?.title ?? entry.executor;
}

export function journalJobs(agents: AgentJob[], tools: JobInfo[]): Job[] {
  return [...agents.map((job) => ({ type: 'agent' as const, job })), ...tools.map((job) => ({ type: 'tool' as const, job }))];
}

export function journalRows(jobs: Job[], logs: ProjectLog[]): Row[] {
  const rows = new Map<string, Row>();
  const rowKey = (project: string, type: Row['type'], id: string) => JSON.stringify([project, type, id]);
  for (const entry of jobs) {
    const project = entry.job.project ?? '';
    const key = rowKey(project, entry.type, entry.job.id);
    const status = entry.job.status;
    rows.set(key, {
      ...entry,
      key,
      project,
      sends: [],
      status: status === 'done' ? 'completed' : entry.type === 'tool' && entry.job.cancelledByUser ? 'cancelled' : status,
      title: entry.type === 'agent' ? promptLogTexts.title(entry.job.task) : entry.job.title,
      executor: entry.type === 'agent' ? agentTitle(entry.job.provider) : jobsTexts.tool
    });
  }
  for (const { project, entries } of logs) {
    for (const send of entries) {
      // Для старых платных записей и обложек связь по времени или названию неоднозначна.
      const owner =
        send.kind === 'agent' || send.kind === 'agent_images'
          ? rows.get(rowKey(project, 'agent', send.id))
          : send.jobId && rows.get(rowKey(project, 'tool', send.jobId));
      if (owner) {
        owner.sends.push(send);
        if (owner.type === 'tool') owner.executor = executorTitle(send);
      } else {
        const key = rowKey(project, 'send', send.id);
        rows.set(key, {
          key,
          project,
          type: 'send',
          job: send,
          sends: [send],
          status: send.status,
          title: promptLogTexts.title(send.title),
          executor: executorTitle(send)
        });
      }
    }
  }
  return [...rows.values()].sort((a, b) => b.job.startedAt.localeCompare(a.job.startedAt));
}

export function matchesRow(row: Row, filter: JournalFilter, query: string): boolean {
  const statuses = [row.status, ...row.sends.map((send) => send.status)];
  if (filter === 'running' && !statuses.includes('running')) return false;
  if (filter === 'sent' && !row.sends.length) return false;
  if (filter === 'errors' && !statuses.some((status) => status === 'failed' || status === 'interrupted')) return false;
  if (!query || row.sends.some((send) => send.promptMatch)) return true;
  const fields = [row.job.id, row.title, row.executor];
  if (row.type === 'agent') fields.push(row.job.task, row.job.provider);
  if (row.type === 'tool') fields.push(...row.job.steps.map((step) => step.tool));
  for (const send of row.sends)
    fields.push(send.id, send.jobId ?? '', send.title, promptLogTexts.title(send.title), send.executor, executorTitle(send), send.place?.shot ?? '');
  return fields.some((field) => field.toLowerCase().includes(query));
}
