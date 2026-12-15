/** Подтверждение удаления работает с локальным счётчиком и сохраняет отмену без последствий. */
import { useState, type ComponentProps } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Alert, Stack } from '@mui/material';
import { expect, fn, userEvent, waitFor, within } from 'storybook/test';
import { commonTexts } from '@shared/texts/common';
import { DestructiveButton } from './DestructiveButton';
function DeletePreview(args: ComponentProps<typeof DestructiveButton>) {
  const [removed, setRemoved] = useState(false);
  return (
    <Stack spacing={2} alignItems="flex-start">
      <DestructiveButton
        {...args}
        disabled={args.disabled || removed}
        disabledReason={removed ? 'Демонстрационный объект уже удалён.' : args.disabledReason}
        onConfirm={() => {
          args.onConfirm();
          setRemoved(true);
        }}
      />
      <Alert severity="info">{removed ? 'Объект удалён в демонстрации.' : 'Объект сохранён.'}</Alert>
    </Stack>
  );
}
const meta: Meta<typeof DestructiveButton> = {
  title: 'Общие/Удаление',
  component: DestructiveButton,
  render: (args) => <DeletePreview {...args} />,
  args: { label: 'Удалить попытку', description: 'Удаляется только демонстрационный объект. Отмена сохранит его.', onConfirm: fn() }
};
export default meta;
type Story = StoryObj<typeof meta>;
export const Confirmation: Story = {
  name: 'Отмена и подтверждение',
  tags: ['ci'],
  play: async ({ canvasElement, args }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const remove = () => canvas.getByRole('button', { name: args.label });
    await userEvent.click(remove());
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(args.onConfirm).not.toHaveBeenCalled();
    await expect(remove()).toBeEnabled();
    await userEvent.click(remove());
    const reopened = within(await screen.findByRole('dialog'));
    await userEvent.click(reopened.getByRole('button', { name: commonTexts.delete }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(args.onConfirm).toHaveBeenCalledTimes(1);
    await expect(remove()).toBeDisabled();
  }
};
export const Blocked: Story = { name: 'Удаление недоступно', args: { disabled: true, disabledReason: 'Дождитесь завершения текущей операции.' } };

export const VisibleConsequences: Story = {
  name: 'Последствия изменения состояния · отдельный Alert',
  tags: ['ci'],
  args: { descriptionSeverity: 'warning' },
  play: async ({ canvasElement, args }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(within(canvasElement).getByRole('button', { name: args.label }));
    const dialog = await screen.findByRole('dialog');
    await expect(within(dialog).getByRole('alert')).toHaveTextContent(args.description);
  }
};

// Фокус после отмены с клавиатуры — рамка цвета кнопки: фон за подписью не меняется, и axe проверяет контраст подписи.
export const KeyboardCancelFocus: Story = {
  name: 'Отмена с клавиатуры · фокус рамкой без заливки',
  tags: ['ci'],
  play: async ({ canvasElement, args }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const button = within(canvasElement).getByRole('button', { name: args.label });
    await userEvent.tab();
    await expect(button).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await screen.findByRole('dialog');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(button).toHaveFocus();
    await expect(args.onConfirm).not.toHaveBeenCalled();
    await expect(button).toBeEnabled();
    await expect(button).toHaveClass('Mui-focusVisible');
    const style = getComputedStyle(button);
    await expect(style.outlineStyle).toBe('solid');
    await expect(style.outlineColor).toBe(style.color);
    await expect(style.backgroundColor).toBe('rgba(0, 0, 0, 0)');
    await expect(button.querySelector('.MuiTouchRipple-ripplePulsate')).toBeNull();
    await expect(within(canvasElement).getByRole('alert')).toHaveTextContent('Объект сохранён.');
  }
};
