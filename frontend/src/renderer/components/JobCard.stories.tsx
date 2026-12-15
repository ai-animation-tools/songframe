/** Карточка сохраняет только историю: ожидание, отказ, явный повтор и защита свежих данных. */
import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import { Stack, Typography } from '@mui/material';
import { componentsTexts } from '@shared/texts/components';
import { jobsTexts } from '@shared/texts/jobs';
import { createJobHistoryStory, historyStoryJob } from '../testing/jobHistoryStories';
import { ActionButton } from './ActionButton';
import { JobCard } from './JobCard';

let model = createJobHistoryStory();
const meta = {
  title: 'Общие/Карточка задания',
  component: JobCard,
  args: { job: historyStoryJob },
  parameters: {
    songframe: {
      createApi: () => {
        model = createJobHistoryStory();
        return model.api;
      }
    }
  }
} satisfies Meta<typeof JobCard>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ReadingPreviousLog: Story = {
  name: 'Прошлый сеанс · текст журнала загружается',
  tags: ['ci'],
  args: {
    job: { ...historyStoryJob, previousSession: true, log: '', storageError: undefined },
    logPlaceholder: <Typography role="status">{jobsTexts.readingToolLog}</Typography>
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const status = canvas.getByRole('status');
    await expect(status).toBeVisible();
    await expect(status).toHaveTextContent(jobsTexts.readingToolLog);
    await expect(canvas.queryByText(componentsTexts.job.emptyLog)).not.toBeInTheDocument();
  }
};

export const SaveHistory: Story = {
  name: 'История не сохранена · ожидание, отказ и повтор',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(componentsTexts.job.success)).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.job.saveHistory }));
    await expect(canvas.getByRole('button', { name: componentsTexts.job.savingHistory })).toBeDisabled();
    await expect(model.calls()).toBe(1);
    model.finish();
    await expect(await canvas.findByText(componentsTexts.job.historySaveFailed({ reason: 'Каталог истории пока недоступен.' }))).toBeVisible();
    await expect(model.calls()).toBe(1);
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.job.saveHistory }));
    await expect(canvas.getByRole('button', { name: componentsTexts.job.savingHistory })).toBeDisabled();
    model.finish();
    await expect(await canvas.findByText(componentsTexts.job.historySaved)).toBeVisible();
    await expect(canvas.queryByText(componentsTexts.job.storageWarning)).not.toBeInTheDocument();
    await expect(canvas.getByText(componentsTexts.job.success)).toBeVisible();
    await expect(model.calls()).toBe(2);
  }
};

/** Смена входного снимка во время запроса имитирует очередной опрос задания. */
function NewSnapshot() {
  const [job, setJob] = useState(historyStoryJob);
  return (
    <Stack spacing={2}>
      <ActionButton onClick={() => setJob({ ...historyStoryJob, title: 'Новое состояние задания', log: 'Свежий журнал', storageError: 'Новый сбой записи.' })}>
        Получить новый снимок
      </ActionButton>
      <JobCard job={job} />
    </Stack>
  );
}

export const LateResponse: Story = {
  name: 'Поздний ответ не заменяет свежие данные',
  tags: ['ci'],
  render: () => <NewSnapshot />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.job.saveHistory }));
    model.finish();
    await canvas.findByText(componentsTexts.job.historySaveFailed({ reason: 'Каталог истории пока недоступен.' }));
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.job.saveHistory }));
    await userEvent.click(canvas.getByRole('button', { name: 'Получить новый снимок' }));
    model.finish();
    await expect(await canvas.findByRole('button', { name: componentsTexts.job.saveHistory })).toBeEnabled();
    await expect(canvas.getByText('Новое состояние задания')).toBeVisible();
    await expect(canvas.getByText('Свежий журнал')).toBeVisible();
    await expect(canvas.getByText('Новый сбой записи.')).toBeVisible();
    await expect(canvas.queryByText(componentsTexts.job.historySaved)).not.toBeInTheDocument();
    await expect(model.calls()).toBe(2);
  }
};
