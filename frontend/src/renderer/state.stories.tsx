/** Настоящий общий наблюдатель работает только с локальными ответами и таймерами истории. */
import { useEffect, useState } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { JobInfo } from '@shared/types';
import { AppProvider, useApp } from './state';
import { useJobResultOwner } from './hooks/backgroundJobs';
import { draftDialogOptions } from './testing/dialogDraftStories';

const options = draftDialogOptions();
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
                  title: 'Карточки после навигации',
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
    await expect(screen.getByText('Карточки после навигации: выполнено.')).toBeVisible();
  }
};
export const OwnerUnmounted: Story = {
  name: 'Уход от наблюдателя · общий итог снова доступен',
  args: { owner: true },
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: 'Уйти от владельца результата' }));
    await waitFor(() => expect(within(canvasElement.ownerDocument.body).getByText('Карточки после навигации: выполнено.')).toBeVisible(), { timeout: 5000 });
  }
};
