import { describe, expect, it } from 'vitest';
import type { PromptLogSummary } from '@shared/types';
import { retryJob } from '../../testing/dialogDraftStories';
import { historyStoryJob } from '../../testing/jobHistoryStories';
import { journalJobs, journalRows, matchesRow } from './journal';

const send: PromptLogSummary = {
  id: retryJob.id,
  kind: 'agent_images',
  title: 'Иллюстрация',
  executor: retryJob.provider,
  model: '',
  place: { page: 'sources' },
  startedAt: retryJob.startedAt,
  finishedAt: retryJob.finishedAt,
  status: 'completed',
  error: '',
  paid: false
};
const video: PromptLogSummary = {
  ...send,
  id: 'video-1',
  kind: 'video',
  title: 'Производство',
  place: { page: 'production', shot: 'M03' },
  executor: 'service',
  paid: true,
  jobId: historyStoryJob.id
};

describe('Единый журнал заданий', () => {
  it('связывает отправку только со своим заданием в своём проекте, сохраняет старые и отдельные строки', () => {
    const jobs = journalJobs([retryJob], [historyStoryJob]);
    const old = { ...video, id: 'old', jobId: undefined };
    const rows = journalRows(jobs, [
      { project: '/другой-клип', entries: [send, video], error: null },
      { project: retryJob.project, entries: [send, video, old], error: null }
    ]);
    expect(rows).toHaveLength(5);
    expect(rows.filter((row) => row.type === 'send').map((row) => row.job.id)).toEqual([send.id, video.id, old.id]);
    expect(rows[0]).toMatchObject({ type: 'agent', status: 'failed', sends: [send] });
    expect(rows.at(-1)).toMatchObject({ type: 'tool', status: 'completed', sends: [video] });
  });
  it('ищет по обоим номерам, плану, исполнителю, названию задания и тексту связанной отправки', () => {
    const [row] = journalRows(journalJobs([], [historyStoryJob]), [{ project: retryJob.project, entries: [video], error: null }]);
    for (const field of [video.id, historyStoryJob.id, 'm03', 'service', 'производство', 'синтетического']) expect(matchesRow(row, 'sent', field)).toBe(true);
    expect(matchesRow(row, 'all', 'строка из промпта')).toBe(false);
    const [match] = journalRows(journalJobs([], [historyStoryJob]), [
      { project: retryJob.project, entries: [{ ...video, promptMatch: true, status: 'failed' }], error: null }
    ]);
    expect(matchesRow(match, 'errors', 'строка из промпта')).toBe(true);
    expect(matchesRow(match, 'running', '')).toBe(false);
  });
  it('оставляет общие задания без отправок и отличает явную остановку от ошибки', () => {
    const [row] = journalRows(journalJobs([], [{ ...historyStoryJob, project: null, status: 'failed', cancelledByUser: true }]), []);
    expect(matchesRow(row, 'all', '')).toBe(true);
    expect(matchesRow(row, 'sent', '')).toBe(false);
    expect(matchesRow(row, 'errors', '')).toBe(false);
  });
});
