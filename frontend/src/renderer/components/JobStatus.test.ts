/** Сообщение у действия показывает исход задания без раскрытия журнала и без запуска браузера. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { JOB_INTERRUPTED_MESSAGE, type JobInfo } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { JobStatus } from './JobStatus';

function job(overrides: Partial<JobInfo> = {}): JobInfo {
  return {
    id: 'repeat-m44',
    kind: 'regenerate',
    title: 'Подготовка повтора M44',
    status: 'running',
    startedAt: '2026-10-27T10:00:00Z',
    finishedAt: null,
    log: 'Служебный полный журнал не должен появляться в сообщении',
    code: null,
    steps: [],
    ...overrides
  };
}

const render = (props: Parameters<typeof JobStatus>[0] = {}): string =>
  renderToStaticMarkup(createElement(MemoryRouter, null, createElement(JobStatus, props)));

describe('Результат операции у действия', () => {
  it('не показывает пустую панель без операции', () => {
    expect(render()).toBe('');
  });

  it('показывает ожидание ответа API до получения задания', () => {
    const html = render({ running: true, label: 'Подготовка повтора M44' });
    expect(html).toContain('role="progressbar"');
    expect(html).toContain('Подготовка повтора M44');
  });

  it('показывает идущее задание заметной плашкой с прошедшим временем', () => {
    const html = render({ job: job({ startedAt: new Date(Date.now() - 125_000).toISOString() }) });
    expect(html).toContain('role="status"');
    expect(html).toContain('2 мин 5 с');
    expect(commonTexts.job.elapsed(42)).toBe('42 с');
  });

  it('показывает выполняющееся задание без содержимого журнала', () => {
    const html = render({ job: job() });
    expect(html).toContain('role="progressbar"');
    expect(html).toContain('Подготовка повтора M44');
    expect(html).not.toContain('Служебный полный журнал');
  });

  // При отказе API записи ещё нет. У завершившегося задания ссылка должна вести к его собственной записи.
  it.each([
    { status: 'failed', id: 'repeat-m44', code: 3, error: "M44: провайдер снимка 'gptunnel'; для повтора требуется другой провайдер." },
    { status: 'interrupted', id: 'previous-m44', code: null, error: JOB_INTERRUPTED_MESSAGE }
  ] as const)('показывает причину $status и ведёт в журнал задания', (result) => {
    const value = job({ ...result, log: 'LOG-ONLY' });
    const html = render({ job: value });
    expect(html).toContain('role="alert"');
    expect(html).toContain('MuiAlert-standardError');
    expect(html).toContain(renderToStaticMarkup(value.title));
    expect(html).toContain(renderToStaticMarkup(result.error));
    expect(html).not.toContain(renderToStaticMarkup(commonTexts.job.failedWithCode({ code: result.code })));
    expect(html).toContain(`href="/jobs?job=${result.id}"`);
    expect(html).toContain(renderToStaticMarkup(commonTexts.job.openLog));
    expect(html).not.toContain(renderToStaticMarkup(value.log));
    expect(html).not.toContain('role="progressbar"');
  });

  it('показывает успешное завершение вместо индикатора выполнения', () => {
    const value = job({ status: 'done', code: 0 });
    const html = render({ job: value });
    expect(html).toContain('MuiAlert-standardSuccess');
    expect(html).toContain(renderToStaticMarkup(commonTexts.job.done({ title: value.title })));
    expect(html).toContain(renderToStaticMarkup(value.title));
    expect(html).not.toContain('role="progressbar"');
    expect(html).not.toContain('href="/jobs');
    expect(html).not.toContain(renderToStaticMarkup(commonTexts.job.openLog));
  });

  it('показывает ошибку вызова API без созданного задания', () => {
    const error = 'Папка проекта недоступна.';
    const html = render({ error });
    expect(html).toContain('MuiAlert-standardError');
    expect(html).toContain(renderToStaticMarkup(commonTexts.job.failed));
    expect(html).toContain(renderToStaticMarkup(error));
    expect(html).toContain('href="/jobs"');
    expect(html).not.toContain('undefined');
    expect(html).not.toContain('role="progressbar"');
  });

  it.each([3, 17])('объясняет код завершения %i, если инструмент не сообщил причину', (code) => {
    const value = job({ status: 'failed', code });
    const html = render({ job: value });
    const message = commonTexts.job.failedWithCode({ code });
    expect(message).toContain(String(code));
    expect(html).toContain(renderToStaticMarkup(message));
    expect(html).toContain(`href="/jobs?job=${value.id}"`);
    expect(html).not.toContain(renderToStaticMarkup(value.log));
  });
});
