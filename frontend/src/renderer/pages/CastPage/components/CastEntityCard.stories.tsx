/** Карточки используют общую модель черновика, сохранения и привязок референсов. */
import { sourcesTexts } from '@shared/texts/sources';
import { componentsTexts } from '@shared/texts/components';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { castTexts } from '@shared/texts/cast';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { commonTexts } from '@shared/texts/common';
import { CastStory, castStoryOptions, castStoryTexts } from '../../../testing/castStories';

const meta = {
  title: 'Кастинг/Карточка сущности',
  component: CastStory,
  tags: ['!autodocs'],
  parameters: { songframe: castStoryOptions(), controls: { disable: true } },
  render: (args) => <CastStory key={JSON.stringify(args)} {...args} />
} satisfies Meta<typeof CastStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Entity: Story = { name: 'Персонаж · изображения · начальное состояние' };
export const Collapsed: Story = { name: 'Свёрнутые карточки разных сущностей', args: { collapsed: true } };
export const NoImages: Story = {
  name: 'Нет изображений · можно привязать общий референс',
  args: { variant: 'no-images' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(castTexts.imageMissing)).toBeVisible();
    await expect(canvas.getByRole('combobox', { name: castTexts.addImage })).toBeEnabled();
  }
};
export const BrokenImage: Story = { name: 'Утраченный файл · путь привязки сохранён', args: { variant: 'broken-image' } };
export const LongNames: Story = {
  name: 'Длинные имя, код, роль и описание',
  args: { variant: 'long' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const heading = canvas.getByRole('button', { name: /Олег Александрович.*председатель/, expanded: true });
    const card = heading.closest('[data-cast-entity]')!;
    // Документ может не прокручиваться, хотя статус уже вышел за рамку центрированной карточки.
    await waitFor(() => {
      const bounds = card.getBoundingClientRect();
      for (const item of heading.querySelectorAll('.MuiChip-root, .MuiAccordionSummary-expandIconWrapper')) {
        const rect = item.getBoundingClientRect();
        expect(rect.left).toBeGreaterThanOrEqual(bounds.left);
        expect(rect.right).toBeLessThanOrEqual(bounds.right);
      }
    });
    await userEvent.click(heading);
    await waitFor(() => expect(heading).toHaveAttribute('aria-expanded', 'false'));
    await userEvent.click(heading);
    await waitFor(() => expect(canvas.getByRole('textbox', { name: commonTexts.title })).toBeVisible());
  }
};
export const Vehicle: Story = {
  name: 'Транспорт · размеры, независимые ошибки, сброс и смена типа',
  tags: ['ci'],
  args: { variant: 'vehicle' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const length = () => canvas.getByRole('spinbutton', { name: castTexts.vehicleLength });
    const width = () => canvas.getByRole('spinbutton', { name: castTexts.vehicleWidth });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    await expect(length()).toHaveValue(7);
    await expect(width()).toHaveValue(null);
    await expect(canvas.getByText(castTexts.vehicleWidthHint)).toBeVisible();
    await expect(canvas.getByRole('spinbutton', { name: castTexts.vehicleHeight })).toHaveValue(3.2);
    await userEvent.clear(length());
    await userEvent.type(length(), '501');
    await userEvent.type(width(), '0');
    await expect(length()).toHaveAttribute('aria-invalid', 'true');
    await expect(width()).toHaveAttribute('aria-invalid', 'true');
    await expect(save()).toBeDisabled();
    await userEvent.clear(width());
    await expect(width()).toHaveAttribute('aria-invalid', 'false');
    await expect(save()).toBeDisabled();
    await userEvent.clear(length());
    await userEvent.type(length(), '500');
    await expect(save()).toBeEnabled();
    await userEvent.type(width(), '0');
    await expect(save()).toBeDisabled();
    await userEvent.click(canvas.getByRole('button', { name: castStoryTexts.reset }));
    await expect(length()).toHaveValue(7);
    await expect(width()).toHaveValue(null);
    await waitFor(() => expect(canvas.queryByText(commonTexts.unsavedChanges)).not.toBeInTheDocument());
    await userEvent.type(width(), '0');
    const heading = canvas.getByRole('button', { name: /Грузовик.*truck/ });
    await userEvent.click(heading);
    await waitFor(() => expect(canvas.queryByText(commonTexts.unsavedChanges)).not.toBeInTheDocument());
    await userEvent.click(heading);
    await expect(width()).toHaveValue(null);
    await userEvent.type(width(), '0');
    await expect(save()).toBeDisabled();
    await userEvent.click(canvas.getByRole('combobox', { name: commonTexts.type }));
    await userEvent.click(await within(canvasElement.ownerDocument.body).findByRole('option', { name: 'Предмет' }));
    await waitFor(() => expect(canvas.queryByRole('spinbutton', { name: castTexts.vehicleLength })).not.toBeInTheDocument());
    await expect(canvas.getByRole('spinbutton', { name: castTexts.height })).toHaveValue(3.2);
    await expect(save()).toBeEnabled();
  }
};
export const WithoutDictionary: Story = { name: 'Нет словаря · свои свойства состояния', args: { variant: 'no-dictionary' } };
export const World: Story = {
  name: 'Мир сцены · код, тип и удаление заблокированы',
  args: { variant: 'world' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('textbox', { name: commonTexts.code })).toBeDisabled();
    await expect(canvas.getByRole('combobox', { name: commonTexts.type })).toHaveAttribute('aria-disabled', 'true');
    await expect(canvas.getByRole('button', { name: castTexts.removeEntity({ name: 'Мир сцены' }) })).toBeDisabled();
    await userEvent.clear(canvas.getByRole('textbox', { name: commonTexts.title }));
    await userEvent.type(canvas.getByRole('textbox', { name: commonTexts.title }), 'Вечерний мир');
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
  }
};
export const SaveAndRetry: Story = {
  name: 'Правка → запрет генерации → ошибка сохранения → повтор',
  args: { failSaveOnce: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const name = canvas.getByRole('textbox', { name: commonTexts.title });
    // ActionButton меняет обёртку при блокировке: после перехода ищем текущий DOM-узел.
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    const generate = () => canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage });
    await expect(save()).toBeDisabled();
    await expect(generate()).toBeEnabled();
    await userEvent.clear(name);
    await userEvent.type(name, 'Олег после правки');
    await expect(canvas.getByText(commonTexts.unsavedChanges, { exact: true })).toBeInTheDocument();
    await expect(generate()).toBeDisabled();
    await userEvent.click(save());
    await canvas.findByText(castStoryTexts.failed);
    await expect(name).toHaveValue('Олег после правки');
    await expect(save()).toBeEnabled();
    await expect(generate()).toBeDisabled();
    await userEvent.click(save());
    await canvas.findByText(castStoryTexts.saved);
    await expect(canvas.getByRole('textbox', { name: commonTexts.title })).toHaveValue('Олег после правки');
    await expect(save()).toBeDisabled();
    await expect(generate()).toBeEnabled();
    await userEvent.click(generate());
    await canvas.findByText(castStoryTexts.generate('Олег после правки'));
    await userEvent.click(canvas.getByRole('button', { name: castStoryTexts.reset }));
    await expect(canvas.getByRole('textbox', { name: commonTexts.title })).toHaveValue('Олег');
  }
};
export const SharedReference: Story = {
  name: 'Общий референс · снять только одну привязку',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const removeShared = castTexts.removeImage({ name: 'Общий референс — вечерний свет' });
    await userEvent.click(canvas.getByRole('button', { name: removeShared }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.remove }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.queryByRole('button', { name: removeShared })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
    // Разворачиваем соседа: общий исходник и его отдельная привязка остаются доступны.
    await userEvent.click(canvas.getByRole('button', { name: /Дядя Паша.*pasha/ }));
    await canvas.findByRole('button', { name: removeShared });
    await userEvent.click(canvas.getByRole('button', { name: /Олег.*oleg/ }));
    await waitFor(() => expect(canvas.getAllByRole('combobox', { name: castTexts.addImage })).toHaveLength(1));
    await userEvent.click(canvas.getByRole('combobox', { name: castTexts.addImage }));
    await userEvent.click(await screen.findByRole('option', { name: 'Общий референс — вечерний свет' }));
    await expect(canvas.getByRole('button', { name: removeShared })).toBeInTheDocument();
    // Возврат той же привязки восстанавливает исходный порядок и снимает dirty.
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
  }
};
export const PrimaryReference: Story = {
  name: 'Основное изображение · сменить и восстановить порядок',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: 'Олег — профиль' }));
    const thumbnail = canvasElement.querySelector('[data-cast-entity="oleg"] .MuiAccordionSummary-root img');
    await expect(thumbnail).toHaveAttribute('src', expect.stringContaining('view=side'));
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeEnabled();
    await expect(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeDisabled();
    await userEvent.click(canvas.getByRole('button', { name: 'Олег — анфас' }));
    await expect(thumbnail).toHaveAttribute('src', expect.stringContaining('view=front'));
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
  }
};

export const LocalStateRemoval: Story = {
  name: 'Убрать поле одного персонажа · словарь и сосед сохраняются',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.stateEditor.removeLocalProperty({ label: 'Одежда' }) }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: componentsTexts.stateEditor.removeLocal }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.queryByRole('combobox', { name: 'Одежда' })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: /Дядя Паша.*pasha/ }));
    await expect(await canvas.findByRole('combobox', { name: 'Одежда' })).toHaveValue('Светлая рубашка');
    await userEvent.click(canvas.getByRole('button', { name: /Олег.*oleg/ }));
    const hero = within(canvasElement.querySelector<HTMLElement>('[data-cast-entity="oleg"]')!);
    await userEvent.click(await hero.findByRole('combobox', { name: componentsTexts.stateEditor.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Одежда' }));
    await userEvent.click(hero.getByRole('button', { name: componentsTexts.stateEditor.addDictionaryProperty }));
    await expect(hero.getByRole('combobox', { name: 'Одежда' })).toHaveFocus();
    await userEvent.type(hero.getByRole('combobox', { name: 'Одежда' }), 'Синяя куртка');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await canvas.findByText(castStoryTexts.saved);
    await expect(hero.getByRole('combobox', { name: 'Одежда' })).toHaveValue('Синяя куртка');
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
  }
};

export const SavedLook: Story = {
  name: 'Статус сохранённого образа · длинные имена не выходят за рамку, переход к референсу',
  args: { variant: 'long', savedLook: 'missing' },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const chips = await canvas.findAllByText(`${savedLooksTexts.status.missing}: Образ с очень длинным именем`);
    const card = chips[0].closest('[data-cast-entity]')!;
    await waitFor(() => {
      const bounds = card.getBoundingClientRect();
      for (const item of card.querySelectorAll('.MuiChip-root')) expect(item.getBoundingClientRect().right).toBeLessThanOrEqual(bounds.right);
    });
    await userEvent.click(canvas.getByRole('button', { name: savedLooksTexts.openFromCast }));
    await expect(await canvas.findByText(castStoryTexts.open)).toBeVisible();
  }
};

export const UnsavedReferenceNavigation: Story = {
  name: 'Переход к референсу · черновик блокирует кнопку и ссылку до успешного сохранения',
  tags: ['ci'],
  args: { savedLook: 'ready', failSaveOnce: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const appearance = canvas.getByRole<HTMLTextAreaElement>('textbox', { name: castTexts.appearance });
    const initial = appearance.value;
    const open = () => canvas.getByRole('button', { name: savedLooksTexts.openFromCast });
    const link = () => canvas.getByRole('link', { name: '«Исходники»' });
    await expect(open()).toBeEnabled();
    await expect(link()).toHaveAttribute('href', '/project/sources');
    await userEvent.type(appearance, ' Новая деталь.');
    await expect(open()).toBeDisabled();
    await expect(link()).toHaveAttribute('aria-disabled', 'true');
    await expect(link()).not.toHaveAttribute('href');
    await userEvent.hover(open().parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(castTexts.saveFirst);
    await userEvent.unhover(open().parentElement!);
    // Возврат к сохранённому тексту снимает запрет без записи.
    await userEvent.clear(appearance);
    await userEvent.type(appearance, initial);
    await expect(open()).toBeEnabled();
    await expect(link()).toHaveAttribute('href', '/project/sources');
    await userEvent.type(appearance, ' Новая деталь.');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await canvas.findByText(castStoryTexts.failed);
    await expect(appearance).toHaveValue(`${initial} Новая деталь.`);
    await expect(open()).toBeDisabled();
    await expect(link()).toHaveAttribute('aria-disabled', 'true');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await canvas.findByText(castStoryTexts.saved);
    await expect(open()).toBeEnabled();
    await expect(link()).toHaveAttribute('href', '/project/sources');
    await userEvent.click(open());
    await expect(await canvas.findByText(castStoryTexts.open)).toBeVisible();
  }
};
