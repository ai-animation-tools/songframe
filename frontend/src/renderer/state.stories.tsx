/** Настоящий общий наблюдатель работает только с локальными ответами и таймерами истории. */
import { useEffect, useState } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { JobInfo } from '@shared/types';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { shellTexts } from '@shared/texts/shell';
import { AppProvider, useApp } from './state';
import { CRASH_NOTICE } from './diagnostics';
import { useJobResultOwner } from './hooks/backgroundJobs';
import { draftDialogOptions } from './testing/dialogDraftStories';

const options = draftDialogOptions();
const jobTitle = 'Карточки после навигации';
const project = options.app!.state!.current!;
const status = options.app!.status!;
/** Кнопка завершает короткое задание между опросами; повторной отправки API здесь нет. */
function Observation({ owner = false }: { owner?: boolean }) {
  const [present, setPresent] = useState(owner);
  const { status: view } = useApp();
  useJobResultOwner(project, '/project', present ? ['short-story-job'] : []);
  return (
    <Stack spacing={2}>
      <Typography>Название проекта: {view?.name}</Typography>
      <Button onClick={() => setPresent(false)}>Уйти от владельца результата</Button>
    </Stack>
  );
}
function BackgroundStory({ owner = false }: { owner?: boolean }) {
  useEffect(() => {
    const previous = window.location.hash;
    window.location.hash = '#/project';
    return () => {
      window.location.hash = previous;
    };
  }, []);
  return (
    <AppProvider>
      <Observation owner={owner} />
    </AppProvider>
  );
}
const meta = {
  title: 'Каркас/Фоновые результаты',
  component: BackgroundStory,
  tags: ['!autodocs'],
  parameters: {
    songframe: {
      ...options,
      route: '/project',
      createApi: () => {
        let completed = false;
        return {
          app: { state: async () => structuredClone(options.app!.state!) },
          agents: { getSettings: async () => null, list: async () => [] },
          ai: { access: async () => structuredClone(options.app!.aiAccess!) },
          diagnostics: { crashNotice: async () => null },
          projects: { status: async () => ({ ...structuredClone(status), name: completed ? 'Результат перечитан' : status.name }) },
          jobs: {
            list: async (): Promise<JobInfo[]> => {
              completed = true;
              return [
                {
                  id: 'short-story-job',
                  project,
                  kind: 'tool',
                  title: jobTitle,
                  status: 'done',
                  startedAt: new Date().toISOString(),
                  finishedAt: new Date().toISOString(),
                  log: '',
                  code: 0,
                  steps: [{ tool: 'update_scene_views', label: 'Карточки', status: 'done', code: 0 }]
                }
              ];
            }
          }
        };
      }
    }
  }
} satisfies Meta<typeof BackgroundStory>;
export default meta;
type Story = StoryObj<typeof meta>;
export const ShortWithoutOwner: Story = {
  name: 'Короткое задание · без живого владельца итог не теряется',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await waitFor(() => expect(canvas.getByText('Название проекта: Результат перечитан')).toBeVisible(), { timeout: 5000 });
    await expect(screen.getByText(commonTexts.job.done({ title: jobTitle }))).toBeVisible();
  }
};
export const OwnerUnmounted: Story = {
  name: 'Уход от наблюдателя · общий итог снова доступен',
  args: { owner: true },
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: 'Уйти от владельца результата' }));
    await waitFor(() => expect(within(canvasElement.ownerDocument.body).getByText(commonTexts.job.done({ title: jobTitle }))).toBeVisible(), { timeout: 5000 });
  }
};

export const ProfileRecovered: Story = {
  name: 'Старт · восстановление профиля возвращает предупреждение о сбое',
  tags: ['ci'],
  render: () => (
    <AppProvider>
      <Typography>Профиль открыт</Typography>
    </AppProvider>
  ),
  parameters: {
    songframe: {
      ...options,
      createApi: () => {
        let stateReads = 0;
        let noticeReads = 0;
        return {
          app: {
            state: async () => {
              if (++stateReads === 1) throw new Error('Профиль временно недоступен.');
              return { ...structuredClone(options.app!.state!), current: null };
            }
          },
          agents: { getSettings: async () => null, list: async () => [] },
          ai: { access: async () => structuredClone(options.app!.aiAccess!) },
          jobs: { list: async () => [] },
          diagnostics: {
            crashNotice: async () => {
              if (++noticeReads === 1) throw new Error('Диагностика временно недоступна.');
              return { crashed: true, startedAt: '2026-01-02T03:04:05Z', version: 'mock' };
            }
          }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: shellTexts.retry }));
    await expect(await canvas.findByText('Профиль открыт')).toBeVisible();
    // LinkedText делит сообщение на текст и ссылку внутри одного уведомления.
    const notice = await screen.findByRole('alert');
    await expect(notice).toBeVisible();
    await expect(notice).toHaveTextContent(CRASH_NOTICE);
    await expect(within(notice).getByRole('link', { name: `«${navigationTexts.pages.jobs}»` })).toHaveAttribute('href', '/jobs');
  }
};

/** Модель выдаёт старый фоновый ответ только после применения нового полного снимка. */
let releaseOldStatus: () => void;
function StatusAfterRename() {
  const { status: view, refresh, refreshStatus } = useApp();
  const [finished, setFinished] = useState(false);
  const rename = async (): Promise<void> => {
    const old = refreshStatus();
    await refresh();
    releaseOldStatus();
    await old;
    setFinished(true);
  };
  return (
    <Stack spacing={2}>
      <Typography>{view?.name}</Typography>
      <Button disabled={!view || finished} onClick={() => void rename()}>
        Переименовать во время проверки статуса
      </Button>
      {finished ? <Typography>Оба чтения завершены</Typography> : null}
    </Stack>
  );
}

export const DelayedStatusAfterRename: Story = {
  name: 'Переименование · поздний фоновый статус сохраняет новое название',
  tags: ['ci'],
  render: () => (
    <AppProvider>
      <StatusAfterRename />
    </AppProvider>
  ),
  parameters: {
    songframe: {
      ...options,
      createApi: () => {
        let reads = 0;
        return {
          app: { state: async () => structuredClone(options.app!.state!) },
          agents: { getSettings: async () => null, list: async () => [] },
          ai: { access: async () => structuredClone(options.app!.aiAccess!) },
          diagnostics: { crashNotice: async () => null },
          jobs: { list: async () => [] },
          projects: {
            status: async () => {
              const request = ++reads;
              if (request === 2) await new Promise<void>((resolve) => (releaseOldStatus = resolve));
              return { ...structuredClone(status), name: request < 3 ? 'Прежнее имя' : 'Новое имя' };
            }
          }
        };
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText('Прежнее имя')).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: 'Переименовать во время проверки статуса' }));
    await expect(await canvas.findByText('Оба чтения завершены')).toBeVisible();
    await expect(canvas.getByText('Новое имя')).toBeVisible();
    await expect(canvas.queryByText('Прежнее имя')).not.toBeInTheDocument();
  }
};
