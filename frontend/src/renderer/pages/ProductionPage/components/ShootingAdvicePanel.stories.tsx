/** Консультация по локальной модели агента. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fn, userEvent, within } from 'storybook/test';
import type { ProductionShootingAdvice } from '@shared/production-workflow';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import { storyAccess } from '../../../testing/commonStories';
import { createStoryApi, type StoryOptions } from '../../../testing/storybook';
import { ShootingAdvicePanel } from './ShootingAdvicePanel';

const texts = productionTexts.shootingChoice;

const meta = {
  title: 'Производство/Совет о съёмке',
  component: ShootingAdvicePanel,
  args: {
    project: '/mock/project',
    shot: 'M04',
    busy: false,
    options: [{ id: 'keyframes:pro', method: 'keyframes', model: 'test-video-pro', keyframeCounts: [2], condition: 'Нужны две опоры.', unavailable: '' }],
    onReloadChoices: fn(),
    onApply: fn()
  }
} satisfies Meta<typeof ShootingAdvicePanel>;
export default meta;
type Story = StoryObj<typeof meta>;

function storyAdvice(read: () => Promise<ProductionShootingAdvice>): StoryOptions {
  return {
    app: { aiAccess: storyAccess, agentProvider: 'codex' },
    createApi: () =>
      createStoryApi({
        productionWorkflow: {
          startShootingAdvice: async () => ({ status: 'running', jobId: 'advice', report: null, message: '' }),
          shootingAdvice: read
        }
      })
  };
}

async function ask(screen: ReturnType<typeof within>): Promise<void> {
  await userEvent.click(screen.getByRole('button', { name: texts.ask }));
  const confirm = within(await screen.findByRole('dialog', { name: texts.confirmTitle }));
  await userEvent.click(confirm.getByRole('button', { name: texts.ask }));
}

export const NeedMoreMaterial: Story = {
  tags: ['ci'],
  name: 'Недостаточно материала · причина без предлагаемой модели',
  parameters: {
    songframe: storyAdvice(async () => ({
      status: 'ready',
      jobId: 'advice',
      message: '',
      report: { optionId: null, keyframes: null, reason: 'Для точного стыка нужен первый кадр.', warning: null, alternative: null }
    }))
  },
  play: async ({ canvasElement, args }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await ask(screen);
    await expect(await screen.findByText('Для точного стыка нужен первый кадр.', {}, { timeout: 5000 })).toBeVisible();
    await expect(screen.queryByRole('button', { name: texts.apply })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: commonTexts.close }));
    await expect(args.onApply).not.toHaveBeenCalled();
  }
};

export const CatalogReadFails: Story = {
  tags: ['ci'],
  name: 'Каталог перестал отвечать · после ошибки консультацию можно повторить',
  parameters: {
    songframe: storyAdvice(async () => {
      throw new Error('Не удалось прочитать каталог моделей.');
    })
  },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await ask(screen);
    await expect(await screen.findByText('Не удалось прочитать каталог моделей.', {}, { timeout: 5000 })).toBeVisible();
    await expect(screen.queryByRole('button', { name: texts.stop })).not.toBeInTheDocument();
    await expect(screen.getByRole('button', { name: texts.ask })).toBeEnabled();
  }
};

export const UnavailableCount: Story = {
  tags: ['ci'],
  name: 'Число опор больше недоступно · совет нельзя применить',
  parameters: {
    songframe: storyAdvice(async () => ({
      status: 'ready',
      jobId: 'advice',
      message: '',
      report: { optionId: 'keyframes:pro', keyframes: 3, reason: 'Нужна промежуточная поза.', warning: null, alternative: null }
    }))
  },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await ask(screen);
    await expect(await screen.findByText(texts.outdated, {}, { timeout: 5000 })).toBeVisible();
    await expect(screen.queryByRole('button', { name: texts.apply })).not.toBeInTheDocument();
  }
};
