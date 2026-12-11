/** Карточка пакета монтажа: список собранных пакетов и запуск новой сборки. */
import { useState } from 'react';
import { Button } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { projectTexts } from '@shared/texts/project';
import { commonTexts } from '@shared/texts/common';
import { editBundleApi, EDIT_BUNDLE_PROJECT as PROJECT, EXTERNAL_EDIT_BUNDLE } from '../../../testing/editBundleStories';
import type { StoryOptions } from '../../../testing/storybook';
import { EditBundleCard } from './EditBundleCard';

/** Модель хранит задания дольше компонента и не обращается к Go. */
function bundleOptions(initial: 'ready' | 'running' | 'done' | 'failed' = 'ready'): StoryOptions {
  return { createApi: () => editBundleApi(PROJECT, initial) };
}

const meta = {
  title: 'Проект/Пакет монтажа',
  component: EditBundleCard,
  tags: ['!autodocs'],
  args: { project: PROJECT },
  parameters: { controls: { disable: true }, songframe: bundleOptions() }
} satisfies Meta<typeof EditBundleCard>;
export default meta;
type Story = StoryObj<typeof meta>;

export const BuildAvailable: Story = {
  name: 'Сборка доступна · кнопка активна',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByText(projectTexts.bundle.builtList);
    await expect(canvas.getByText(projectTexts.bundle.videos({ videos: 5, shots: 6 }))).toBeVisible();
    await expect(canvas.getByRole('button', { name: projectTexts.bundle.build })).toBeEnabled();
  }
};

/** Пересоздаёт карточку, сохраняя один экземпляр API истории. */
function ReopenedBundle() {
  const [revision, setRevision] = useState(0);
  return (
    <>
      <Button onClick={() => setRevision((value) => value + 1)}>Повторно открыть карточку</Button>
      <EditBundleCard project={PROJECT} key={revision} />
    </>
  );
}

export const RestoreRunningBundle: Story = {
  name: 'Повторный вход · идущая сборка получает сводку и список',
  tags: ['ci'],
  parameters: { songframe: bundleOptions('running') },
  render: () => <ReopenedBundle />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByRole('button', { name: projectTexts.bundle.building });
    await userEvent.click(canvas.getByRole('button', { name: 'Повторно открыть карточку' }));
    await canvas.findByRole('button', { name: projectTexts.bundle.building });
    await canvas.findByText(projectTexts.bundle.summary({ shots: 6, videos: 5, copied: 5 }), undefined, { timeout: 8000 });
    await expect(canvas.getByRole('button', { name: commonTexts.openFolder })).toBeVisible();
    await expect(canvas.getByText(projectTexts.bundle.builtList)).toBeVisible();
  }
};

export const RestoreFinishedBundle: Story = {
  name: 'Возврат после окончания · журнал восстанавливает сводку',
  tags: ['ci'],
  parameters: { songframe: bundleOptions('done') },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByText(projectTexts.bundle.summary({ shots: 6, videos: 5, copied: 5 }));
    await expect(canvas.getByRole('button', { name: commonTexts.openFolder })).toBeVisible();
  }
};

const openedExternal: string[] = [];
export const ExternalBundleWithBraces: Story = {
  name: 'Внешний пакет · фигурные скобки в пути к готовой папке',
  tags: ['ci'],
  parameters: {
    songframe: {
      createApi: () => ({
        ...editBundleApi(PROJECT, 'done', EXTERNAL_EDIT_BUNDLE),
        shell: { openPath: async (path: string) => void openedExternal.push(path) }
      })
    }
  },
  play: async ({ canvasElement }) => {
    openedExternal.length = 0;
    const canvas = within(canvasElement);
    await canvas.findByText(projectTexts.bundle.summary({ shots: 6, videos: 5, copied: 5 }));
    await expect(canvas.queryByText(projectTexts.bundle.builtList)).toBeNull();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.openFolder }));
    await waitFor(() => expect(openedExternal).toEqual([EXTERNAL_EDIT_BUNDLE]));
  }
};
