/** Ручное редактирование словаря использует рабочую валидацию и сохранённый снимок общей модели. */
import { commonTexts } from '@shared/texts/common';
import { castTexts } from '@shared/texts/cast';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { CastStory, castStoryOptions, castStoryTexts } from '../../../testing/castStories';

const meta = {
  title: 'Кастинг/Словарь свойств',
  component: CastStory,
  tags: ['!autodocs'],
  args: { mode: 'properties' },
  parameters: { songframe: castStoryOptions(), controls: { disable: true } },
  render: (args) => <CastStory key={JSON.stringify(args)} {...args} />
} satisfies Meta<typeof CastStory>;
export default meta;
type Story = StoryObj<typeof meta>;

const requiredField = (label: string) => (name: string) => name.replace(/\s*\*$/, '') === label;

/** Поля монтируются до завершения анимации: ждём раскрытия, чтобы клик не пришёлся на соседнюю строку. */
async function openDictionary(canvasElement: HTMLElement): Promise<void> {
  const canvas = within(canvasElement);
  await userEvent.click(canvas.getByRole('button', { name: (name) => name.includes(castTexts.propertiesTitle) }));
  await waitFor(() =>
    expect(canvas.getByRole('textbox', { name: requiredField(castTexts.newPropertyCode) }).closest('.MuiCollapse-root')).toHaveClass('MuiCollapse-entered')
  );
}

export const Dictionary: Story = { name: 'Типы · значения · проверка · использование у сущностей' };
export const EmptyDictionary: Story = { name: 'Нет словаря · создание первого свойства', args: { variant: 'no-dictionary' } };
export const NoKinds: Story = { name: 'Нет типов и сущностей', args: { variant: 'no-kinds' } };
export const LongTexts: Story = { name: 'Длинные подписи и подсказки', args: { variant: 'long' } };
export const InvalidDictionary: Story = { name: 'Пустая подпись и повтор кода · сохранение запрещено', args: { variant: 'invalid' } };
export const AddValidateSave: Story = {
  name: 'Добавить свойство · валидация · сохранение фиксирует код',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await openDictionary(canvasElement);
    const key = canvas.getByRole('textbox', { name: requiredField(castTexts.newPropertyCode) });
    const label = canvas.getByRole('textbox', { name: requiredField(commonTexts.label) });
    // При смене disabled рабочая ActionButton создаёт новый узел; старую ссылку не сохраняем.
    const add = () => canvas.getByRole('button', { name: castTexts.addProperty });
    await userEvent.type(key, 'clothes');
    await expect(key).toHaveValue('clothes');
    await userEvent.type(label, 'Головной убор');
    await expect(label).toHaveValue('Головной убор');
    await expect(canvas.getByText(castTexts.propertyCodeTaken({ key: 'clothes' }))).toBeInTheDocument();
    await expect(add()).toBeDisabled();
    await userEvent.clear(key);
    await userEvent.type(key, 'Bad-Key');
    await expect(key).toHaveValue('Bad-Key');
    await expect(add()).toBeDisabled();
    await userEvent.clear(key);
    await userEvent.type(key, 'hat');
    await expect(key).toHaveValue('hat');
    await expect(add()).toBeEnabled();
    await userEvent.click(add());
    const freshCode = canvas.getByRole('textbox', { name: requiredField(commonTexts.code) });
    await expect(freshCode).toHaveValue('hat');
    await expect(canvas.getByText(castTexts.propertiesChanged)).toBeInTheDocument();
    // У новой строки код ещё редактируется; повтор немедленно блокирует общее сохранение.
    await userEvent.clear(freshCode);
    await userEvent.type(freshCode, 'clothes');
    await expect(freshCode).toHaveValue('clothes');
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
    await userEvent.clear(freshCode);
    await userEvent.type(freshCode, 'hat');
    await expect(freshCode).toHaveValue('hat');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await canvas.findByText(castStoryTexts.saved);
    await expect(canvas.queryByRole('textbox', { name: requiredField(commonTexts.code) })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: castTexts.editProperty({ name: 'Головной убор' }) }));
    await expect(canvas.queryByRole('textbox', { name: requiredField(commonTexts.code) })).not.toBeInTheDocument();
    await expect(canvas.getAllByRole('textbox', { name: requiredField(commonTexts.label) })[0]).toHaveValue('Головной убор');
  }
};
export const RemoveUsedProperty: Story = {
  name: 'Используемое свойство · отменить удаление и подтвердить',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await openDictionary(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: castTexts.removeProperty({ name: 'Одежда' }) }));
    let dialog = within(await screen.findByRole('dialog'));
    await expect(dialog.getByText(castTexts.removePropertyDescription({ kind: 'Персонаж', key: 'clothes', usage: 2 }))).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
    await userEvent.click(canvas.getByRole('button', { name: castTexts.removeProperty({ name: 'Одежда' }) }));
    dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.delete }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.queryByRole('button', { name: castTexts.removeProperty({ name: 'Одежда' }) })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
    const checkValues = async () => {
      const states = within(canvas.getByRole('region', { name: castStoryTexts.states }));
      await expect(states.getByText(/Олег: clothes = Синяя куртка/)).toBeInTheDocument();
      await expect(states.getByText(/Дядя Паша: clothes = Светлая рубашка/)).toBeInTheDocument();
    };
    await checkValues();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await canvas.findByText(castStoryTexts.saved)).toBeVisible();
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
    await expect(canvas.queryByRole('button', { name: castTexts.removeProperty({ name: 'Одежда' }) })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: castTexts.editProperty({ name: 'Настроение' }) })).toBeVisible();
    await checkValues();
    await userEvent.click(canvas.getByRole('button', { name: castStoryTexts.reset }));
    await openDictionary(canvasElement);
    await expect(canvas.getByRole('button', { name: castTexts.removeProperty({ name: 'Одежда' }) })).toBeInTheDocument();
  }
};
