/** Числовой черновик сообщает форме ошибку, а сброс, отключение и удаление поля освобождают действие. */
import { useState, type ComponentProps, type ReactElement } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button, Stack, Typography } from '@mui/material';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { commonTexts } from '@shared/texts/common';
import { NumberField } from './NumberField';

/** Настоящий владелец числа и действия: ошибочная строка не меняет модель и запрещает её отправку. */
function NumberPreview(args: ComponentProps<typeof NumberField>): ReactElement {
  const [value, setValue] = useState(args.value);
  // Готовность появляется после первого отчёта поля: play не гоняется с его начальной синхронизацией строки.
  const [valid, setValid] = useState<boolean | null>(null);
  const [shown, setShown] = useState(true);
  const [disabled, setDisabled] = useState(false);
  const [resetKey, setResetKey] = useState({});
  const [renders, setRenders] = useState(0);
  const [saved, setSaved] = useState<string | null>(null);
  return (
    <Stack spacing={2} sx={{ maxWidth: 480 }}>
      {shown ? (
        <NumberField {...args} value={value} onChange={setValue} onValidityChange={(next) => setValid(next)} disabled={disabled} resetKey={resetKey} />
      ) : null}
      <Button disabled={valid !== true} onClick={() => setSaved(value === undefined ? 'не задано' : String(value))}>
        {commonTexts.save}
      </Button>
      <Button onClick={() => setRenders((current) => current + 1)}>Обновить соседний блок</Button>
      <Button onClick={() => setResetKey({})}>Отменить ввод</Button>
      <Button onClick={() => setDisabled((current) => !current)}>{disabled ? 'Включить поле' : 'Выключить поле'}</Button>
      <Button onClick={() => setShown((current) => !current)}>{shown ? 'Убрать поле' : 'Вернуть поле'}</Button>
      <Typography data-testid="number-model">{value === undefined ? 'не задано' : String(value)}</Typography>
      <Typography data-testid="number-saved">{saved ?? 'нет записи'}</Typography>
      <Typography>Обновлений соседнего блока: {renders}</Typography>
    </Stack>
  );
}

const meta = {
  title: 'Общие/Числовое поле',
  component: NumberField,
  render: (args) => <NumberPreview {...args} />,
  args: { label: 'Число', value: 6, min: 2, max: 10, onChange: () => undefined }
} satisfies Meta<typeof NumberField>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RequiredInput: Story = {
  name: 'Обязательное число · пустота, диапазон и исправление',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const input = canvas.getByRole('spinbutton', { name: 'Число' });
    const save = canvas.getByRole('button', { name: commonTexts.save });
    await waitFor(() => expect(save).toBeEnabled());
    await userEvent.clear(input);
    await expect(input).toHaveAttribute('aria-invalid', 'true');
    await expect(save).toBeDisabled();
    await expect(canvas.getByTestId('number-model')).toHaveTextContent('6');
    await userEvent.type(input, '1');
    await expect(save).toBeDisabled();
    // Новая inline-функция после рендера родителя не снимает регистрацию ошибки.
    await userEvent.click(canvas.getByRole('button', { name: 'Обновить соседний блок' }));
    await expect(save).toBeDisabled();
    await expect(canvas.getByTestId('number-saved')).toHaveTextContent('нет записи');
    await userEvent.clear(input);
    await userEvent.type(input, '11');
    await expect(save).toBeDisabled();
    await userEvent.clear(input);
    await userEvent.type(input, '8');
    await expect(save).toBeEnabled();
    await userEvent.click(save);
    await expect(canvas.getByTestId('number-saved')).toHaveTextContent('8');
  }
};

export const OptionalInput: Story = {
  name: 'Необязательное число · пустота удаляет значение',
  tags: ['ci'],
  args: { optional: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.clear(canvas.getByRole('spinbutton', { name: 'Число' }));
    await expect(canvas.getByTestId('number-model')).toHaveTextContent('не задано');
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(canvas.getByTestId('number-saved')).toHaveTextContent('не задано');
  }
};

export const ResetAndUnmount: Story = {
  name: 'Сброс, закрытое и удалённое поле · блокировка снимается',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const input = () => canvas.getByRole('spinbutton', { name: 'Число' });
    const save = canvas.getByRole('button', { name: commonTexts.save });
    await userEvent.clear(input());
    await userEvent.click(canvas.getByRole('button', { name: 'Отменить ввод' }));
    await waitFor(() => expect(input()).toHaveValue(6));
    await expect(save).toBeEnabled();
    await userEvent.clear(input());
    await userEvent.click(canvas.getByRole('button', { name: 'Выключить поле' }));
    await expect(save).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: 'Включить поле' }));
    await expect(save).toBeDisabled();
    await userEvent.click(canvas.getByRole('button', { name: 'Убрать поле' }));
    await expect(save).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: 'Вернуть поле' }));
    await expect(input()).toHaveValue(6);
    await expect(save).toBeEnabled();
  }
};

export const OwnerRange: Story = {
  name: 'Допустимый владельцу выход за диапазон',
  tags: ['ci'],
  args: { outsideAllowed: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const input = canvas.getByRole('spinbutton', { name: 'Число' });
    await userEvent.clear(input);
    await userEvent.type(input, '12');
    await expect(canvas.getByTestId('number-model')).toHaveTextContent('12');
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
  }
};
