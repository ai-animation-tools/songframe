/** Подтверждение использует ту же проверку, что меню и запуск; готовое окно реагирует на смену черновика. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fn, within } from 'storybook/test';
import { montageTexts } from '@shared/texts/montage';
import { montageDraft, montageView } from '../../../testing/montageStories';
import { MontageApplyDialog } from './MontageApplyDialog';

const meta = {
  title: 'Монтаж/Применение',
  component: MontageApplyDialog,
  tags: ['!autodocs'],
  args: { open: true, draft: montageDraft(), view: montageView(), busy: false, onClose: fn(), onApply: fn() }
} satisfies Meta<typeof MontageApplyDialog>;
export default meta;
type Story = StoryObj<typeof meta>;
export const UnacceptedAttempt: Story = {
  name: 'Рабочая попытка · подтверждение заблокировано с причиной',
  tags: ['ci'],
  play: async ({ canvasElement, args }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const confirm = await screen.findByRole('button', { name: montageTexts.applyToScenes });
    await expect(confirm).toBeDisabled();
    await expect(args.onApply).not.toHaveBeenCalled();
  }
};
