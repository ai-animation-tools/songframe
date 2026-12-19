/** Настоящая страница открывает рабочий диалог; API ограничен локальной моделью витрины. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import { commonTexts } from '@shared/texts/common';
import { jobsTexts } from '@shared/texts/jobs';
import { componentsTexts } from '@shared/texts/components';
import type { PreviousSessionInfo } from '@shared/types';
import { draftDialogOptions, retryJob } from '../../testing/dialogDraftStories';
import { checkDraftDialog } from '../../testing/dialogDraftPlay';
import { formatDateTime } from '../../format';
import { JobsPage } from './JobsPage';
import { createAgentListStory, createJobHistoryStory, createToolLogStory, historyStoryJob } from '../../testing/jobHistoryStories';
const meta = { title: 'Страницы/Журнал заданий', component: JobsPage, tags: ['!autodocs'], parameters: { songframe: draftDialogOptions(true) } } satisfies Meta<
  typeof JobsPage
>;
export default meta;
type Story = StoryObj<typeof meta>;
export const PreserveDialogDraft: Story = {
  name: 'Черновик окна · случайное закрытие и явная отмена',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByText(retryJob.task));
    await checkDraftDialog(canvasElement, 'retry', commonTexts.retry);
  }
};

/** Страница журнала с локальной моделью диагностики: сбой прошлого сеанса задаётся параметром, сохранения считаются. */
function crashOptions(previous: PreviousSessionInfo | null, saved: { count: number }) {
  const base = draftDialogOptions(true);
  return {
    ...base,
    createApi: () => ({
      ...base.createApi?.(),
      agents: { list: async () => [] },
      diagnostics: {
        previousSession: async () => previous,
        saveReport: async () => {
          saved.count += 1;
          return '/mock/songframe-diagnostics.txt';
        }
      }
    })
  };
}

const crashSaved = { count: 0 };

export const PreviousSessionCrashed: Story = {
  name: 'Сбой прошлого сеанса · предупреждение и сохранение отчёта',
  tags: ['ci'],
  parameters: { songframe: crashOptions({ crashed: true, startedAt: '2026-11-20T08:15:30.000Z', version: '1.1.0' }, crashSaved) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const alert = await canvas.findByText(jobsTexts.previousCrashTitle);
    await expect(alert).toBeVisible();
    const warning = within(canvas.getByRole('alert'));
    await expect(warning.getByText(jobsTexts.previousCrash({ startedAt: formatDateTime('2026-11-20T08:15:30.000Z'), version: '1.1.0' }))).toBeVisible();
    await expect(canvas.getByRole('alert')).toHaveTextContent('1.1.0');
    const before = crashSaved.count;
    await userEvent.click(warning.getByRole('button', { name: jobsTexts.saveReportShort }));
    await expect(await canvas.findByText(jobsTexts.reportSaved({ path: '/mock/songframe-diagnostics.txt' }))).toBeVisible();
    await expect(crashSaved.count).toBe(before + 1);
  }
};

export const PreviousSessionClean: Story = {
  name: 'Прошлый сеанс завершён штатно · предупреждения нет',
  tags: ['ci'],
  parameters: { songframe: crashOptions(null, { count: 0 }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByText(jobsTexts.empty);
    await expect(canvas.queryByText(jobsTexts.previousCrashTitle)).not.toBeInTheDocument();
  }
};

let historyModel = createJobHistoryStory();
export const SaveToolHistory: Story = {
  name: 'История инструмента · отказ сохранения и явный повтор',
  tags: ['ci'],
  parameters: {
    songframe: {
      ...draftDialogOptions(true),
      createApi: () => {
        historyModel = createJobHistoryStory();
        return {
          ...draftDialogOptions(true).createApi?.(),
          ...historyModel.api,
          agents: { list: async () => [] },
          diagnostics: { previousSession: async () => null }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByText(historyStoryJob.title));
    await userEvent.click(await canvas.findByRole('button', { name: componentsTexts.job.saveHistory }));
    await expect(canvas.getByRole('button', { name: componentsTexts.job.savingHistory })).toBeDisabled();
    historyModel.finish();
    await expect(await canvas.findByText(componentsTexts.job.historySaveFailed({ reason: 'Каталог истории пока недоступен.' }))).toBeVisible();
    await expect(historyModel.calls()).toBe(1);
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.job.saveHistory }));
    historyModel.finish();
    await expect(await canvas.findByText(componentsTexts.job.historySaved)).toBeVisible();
    await expect(canvas.queryByText(componentsTexts.job.storageWarning)).not.toBeInTheDocument();
    await expect(canvas.getByText(componentsTexts.job.success)).toBeVisible();
    await expect(historyModel.calls()).toBe(2);
  }
};

export const RetryToolLogRead: Story = {
  name: 'Прошлый сеанс · отказ чтения текста и повтор',
  tags: ['ci'],
  parameters: {
    songframe: {
      ...draftDialogOptions(true),
      createApi: () => ({ ...crashOptions(null, { count: 0 }).createApi(), ...createToolLogStory() })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByText(historyStoryJob.title));
    await expect(await canvas.findByText(jobsTexts.toolLogReadFailed({ reason: 'Временный отказ чтения.' }))).toBeVisible();
    await expect(canvas.queryByText(componentsTexts.job.emptyLog)).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.retry }));
    await expect(await canvas.findByText('Текст задания прошлого сеанса.')).toBeVisible();
    await expect(canvas.queryByText(jobsTexts.toolLogReadFailed({ reason: 'Временный отказ чтения.' }))).not.toBeInTheDocument();
  }
};

export const RetryAgentListRead: Story = {
  name: 'Задания агентов · полученный итог переживает отказ списка',
  tags: ['ci'],
  parameters: {
    songframe: {
      ...draftDialogOptions(true),
      createApi: () => ({ ...crashOptions(null, { count: 0 }).createApi(), ...createAgentListStory(retryJob) })
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const failure = jobsTexts.agentListReadFailed({ reason: 'Временный отказ списка.' });
    await expect(await canvas.findByText(failure)).toBeVisible();
    await userEvent.click(await canvas.findByText(retryJob.task));
    await expect(canvas.getByText('Ответ уже получен.')).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.retry }));
    await expect(await canvas.findByText('Предыдущее предложение')).toBeVisible();
    await expect(canvas.getByText('Ответ уже получен.')).toBeVisible();
    await expect(canvas.queryByText(failure)).not.toBeInTheDocument();
  }
};
