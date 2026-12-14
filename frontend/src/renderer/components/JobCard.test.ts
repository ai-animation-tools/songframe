/** Карточка отделяет ошибку записи от итога задания и не запускает сохранение при показе. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import { button } from '../testing/productionButtons';
import { historyStoryJob } from '../testing/jobHistoryStories';
import { JobCard } from './JobCard';

describe('сохранение истории в карточке задания', () => {
  it('показывает предупреждение и отдельное действие у успешного задания без повторного запуска', () => {
    const saveHistory = vi.fn();
    vi.stubGlobal('window', { api: { jobs: { saveHistory } } });
    try {
      const html = renderToStaticMarkup(createElement(JobCard, { job: historyStoryJob }));
      expect(html).toContain(componentsTexts.job.storageWarning);
      expect(button(html, componentsTexts.job.saveHistory)).not.toMatch(/<button[^>]*\bdisabled=/);
      expect(html).toContain(historyStoryJob.storageError);
      expect(html).toContain(componentsTexts.job.success);
      expect(html).not.toContain('role="progressbar"');
      expect(saveHistory).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  // Независимо от записи истории карточка должна сохранить код и журнал самого инструмента.
  it.each([false, true])('показывает отказ инструмента при сбое истории %s', (storageFailed) => {
    const code = 7;
    const log = 'M12: остановка инструмента';
    const storageError = storageFailed ? historyStoryJob.storageError : undefined;
    const job = { ...historyStoryJob, status: 'failed' as const, code, log, error: 'Ошибка инструмента', storageError };
    const html = renderToStaticMarkup(createElement(JobCard, { job }));
    const label = componentsTexts.job.exitCode({ code });
    expect(label.match(/\d+/g)).toEqual([String(code)]);
    expect(html).toContain(renderToStaticMarkup(label));
    expect(html).toContain(log);
    expect(html).not.toContain(componentsTexts.job.success);
    expect(html).not.toContain('role="progressbar"');
    if (storageFailed) {
      expect(html).toContain(componentsTexts.job.storageWarning);
      expect(html).toContain(storageError);
      expect(button(html, componentsTexts.job.saveHistory)).not.toMatch(/<button[^>]*\bdisabled=/);
    } else {
      expect(html).not.toContain(componentsTexts.job.storageWarning);
      expect(html).not.toContain(renderToStaticMarkup(componentsTexts.job.saveHistory));
    }
  });

  it('сохраняет идущее состояние при сбое записи и экранирует диагностику', () => {
    const storageError = '<script>ошибка</script>';
    const html = renderToStaticMarkup(createElement(JobCard, { job: { ...historyStoryJob, status: 'running', code: null, storageError } }));
    expect(html).toContain('role="progressbar"');
    expect(html).toContain(`aria-label="${renderToStaticMarkup(commonTexts.job.running)}"`);
    expect(html).toContain(renderToStaticMarkup(storageError));
    expect(html).not.toContain('<script>');
    expect(button(html, componentsTexts.job.saveHistory)).not.toMatch(/<button[^>]*\bdisabled=/);
  });
});
