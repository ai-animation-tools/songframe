/** Карточка отделяет ошибку записи от итога задания и не запускает сохранение при показе. */
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { componentsTexts } from '@shared/texts/components';
import { historyStoryJob } from '../testing/jobHistoryStories';
import { JobCard } from './JobCard';

describe('сохранение истории в карточке задания', () => {
  it('показывает предупреждение и отдельное действие у успешного задания без повторного запуска', () => {
    const saveHistory = vi.fn();
    vi.stubGlobal('window', { api: { jobs: { saveHistory } } });
    try {
      const html = renderToStaticMarkup(createElement(JobCard, { job: historyStoryJob }));
      expect(html).toContain(componentsTexts.job.storageWarning);
      expect(html).toContain(componentsTexts.job.saveHistory);
      expect(html).toContain(historyStoryJob.storageError);
      expect(html).toContain(componentsTexts.job.success);
      expect(html).not.toContain('role="progressbar"');
      expect(saveHistory).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('не предлагает сохранение без storageError и сохраняет предметную ошибку отдельно', () => {
    const html = renderToStaticMarkup(
      createElement(JobCard, { job: { ...historyStoryJob, status: 'failed', code: 7, error: 'Ошибка инструмента', storageError: undefined } })
    );
    expect(html).toContain('код 7');
    expect(html).not.toContain(componentsTexts.job.storageWarning);
    expect(html).not.toContain(componentsTexts.job.saveHistory);
  });

  it('сохраняет идущее состояние при сбое записи и экранирует диагностику', () => {
    const html = renderToStaticMarkup(
      createElement(JobCard, { job: { ...historyStoryJob, status: 'running', code: null, storageError: '<script>ошибка</script>' } })
    );
    expect(html).toContain('role="progressbar"');
    expect(html).toContain('&lt;script&gt;ошибка&lt;/script&gt;');
    expect(html).not.toContain('<script>');
    expect(html).toContain(componentsTexts.job.saveHistory);
  });
});
