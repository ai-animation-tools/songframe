/** Способ генерации видео попытки: выбор и причина недоступности; выбранный способ остаётся только в памяти истории. */
import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import { Stack, Typography } from '@mui/material';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import type { ProductionGenerationMethod } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { GenerationMethodChoice } from './GenerationMethodChoice';

const texts = productionTexts.generationMethod;
const LOCKED = 'Сначала ответьте на вопрос пакета.';

function MethodStory({ reason = null, videoProvider = null }: { reason?: string | null; videoProvider?: string | null }) {
  const [method, setMethod] = useState<ProductionGenerationMethod>('provider');
  return (
    <Stack spacing={2}>
      <GenerationMethodChoice method={method} disabledReason={reason} videoProvider={videoProvider} onChange={setMethod} />
      <Typography data-testid="method">Способ: {method}.</Typography>
    </Stack>
  );
}

const meta = {
  title: 'Производство/Видеопромпт/Способ генерации',
  component: MethodStory,
  tags: ['!autodocs'],
  parameters: { controls: { disable: true } }
} satisfies Meta<typeof MethodStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Choose: Story = {
  name: 'Выбор · провайдер проекта или вручную вне приложения',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(texts.hint)).toBeVisible();
    await expect(canvas.getByRole('radio', { name: new RegExp(texts.provider) })).toBeChecked();
    await userEvent.click(canvas.getByRole('radio', { name: new RegExp(texts.manual) }));
    await expect(canvas.getByTestId('method')).toHaveTextContent('Способ: manual.');
    await userEvent.click(canvas.getByRole('radio', { name: new RegExp(texts.provider) }));
    await expect(canvas.getByTestId('method')).toHaveTextContent('Способ: provider.');
  }
};

export const Locked: Story = {
  name: 'Недоступно · причина вместо подсказки',
  args: { reason: LOCKED },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(LOCKED)).toBeVisible();
    await expect(canvas.getByRole('radio', { name: new RegExp(texts.manual) })).toBeDisabled();
  }
};

export const NamedProvider: Story = {
  name: 'Провайдер видео проекта назван · без провайдера общий текст',
  tags: ['ci'],
  args: { videoProvider: TEST_PROVIDER },
  // Тестовый провайдер есть в реестре только на время истории.
  beforeEach: () => registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const named = texts.providerNamed({ provider: testProviderInfo.title });
    await expect(canvas.getByRole('radio', { name: new RegExp(named) })).toBeChecked();
  }
};
