/** Запись журнала показывает прерванное задание прошлого сеанса и действие копирования без запуска окна. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { JOB_INTERRUPTED_MESSAGE, type JobInfo } from '@shared/types';
import { componentsTexts } from '@shared/texts/components';
import { jobsTexts } from '@shared/texts/jobs';
import { button } from '../../../testing/productionButtons';
import { ToolJobEntry } from './ToolJobEntry';

function job(overrides: Partial<JobInfo> = {}): JobInfo {
  return {
    id: 'mh1-1',
    kind: 'submit',
    title: 'Отправка M12',
    status: 'done',
    startedAt: '2026-10-28T08:20:30Z',
    finishedAt: '2026-10-28T08:25:00Z',
    log: '$ отправка\nготово',
    code: 0,
    steps: [{ label: 'отправка', tool: 'media_request', status: 'done', code: 0 }],
    ...overrides
  };
}

const render = (value: JobInfo): string => renderToStaticMarkup(createElement(ToolJobEntry, { job: value, onCopy: () => undefined }));

describe('Запись задания в журнале', () => {
  it('показывает прерванное задание прошлого сеанса с датой и причиной', () => {
    const html = render(job({ status: 'interrupted', code: null, previousSession: true, log: '', error: JOB_INTERRUPTED_MESSAGE }));
    expect(html).toContain(renderToStaticMarkup(componentsTexts.job.interrupted));
    expect(html).toContain(renderToStaticMarkup(componentsTexts.job.previousSession));
    expect(html).toContain(renderToStaticMarkup(JOB_INTERRUPTED_MESSAGE));
    expect(button(html, jobsTexts.copyLog)).not.toMatch(/<button[^>]*\bdisabled=/);
    expect(html).toContain(renderToStaticMarkup(jobsTexts.readingToolLog));
    expect(html).not.toContain(renderToStaticMarkup(componentsTexts.job.emptyLog));
    expect(html).toContain('dateTime="2026-10-28T08:20:30.000Z"');
    expect(html).not.toContain('role="progressbar"');
  });

  it('у каждой записи есть кнопка «Скопировать журнал»', () => {
    const html = render(job());
    expect(button(html, jobsTexts.copyLog)).not.toMatch(/<button[^>]*\bdisabled=/);
    expect(html).not.toContain(renderToStaticMarkup(jobsTexts.readingToolLog));
    expect(html).toContain(renderToStaticMarkup(componentsTexts.job.success));
    expect(html).not.toContain(renderToStaticMarkup(componentsTexts.job.previousSession));
    expect(html).not.toContain(renderToStaticMarkup(JOB_INTERRUPTED_MESSAGE));
  });
});
