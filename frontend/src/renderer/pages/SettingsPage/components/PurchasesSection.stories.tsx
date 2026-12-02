/** Покупки для курса в долларах: пустой список, добавление, изменение, удаление и ошибки чтения и сохранения. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fireEvent, userEvent, waitFor, within } from 'storybook/test';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { commonTexts } from '@shared/texts/common';
import { purchasesTexts } from '@shared/texts/purchases';
import {
  purchasesStoryApi,
  STORY_PURCHASE_ERROR,
  STORY_PURCHASES,
  type PurchasesStoryModel,
  type PurchasesStorySession
} from '../../../testing/purchasesStories';
import { PurchasesSection } from './PurchasesSection';

const meta = {
  title: 'Страницы/Настройки/Покупки для расчёта в долларах',
  component: PurchasesSection,
  tags: ['ci'],
  // Сервис кредитов в историях — тестовый провайдер реестра, только на время истории.
  beforeEach: () => registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo)
} satisfies Meta<typeof PurchasesSection>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Сессия модели текущей истории: play читает сохранённый список. */
let session: PurchasesStorySession = purchasesStoryApi();

function withPurchases(model: PurchasesStoryModel = {}) {
  return () => {
    session = purchasesStoryApi(model);
    return session.api;
  };
}

const dialog = purchasesTexts.dialog;
const service = testProviderInfo.title;

export const Empty: Story = {
  name: 'Пусто · объяснение, зачем нужны покупки',
  parameters: { songframe: { shell: 'block', createApi: withPurchases() } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(purchasesTexts.empty)).toBeVisible();
    await expect(canvas.getByText(purchasesTexts.hint)).toBeVisible();
    await expect(canvas.queryByRole('table')).not.toBeInTheDocument();
  }
};

export const WithPurchases: Story = {
  name: 'Список · дата, сервис или рубли, вид покупки, сумма и цена',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ purchases: STORY_PURCHASES }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText('12.09.2026')).toBeVisible();
    await expect(canvas.getByText(`${purchasesTexts.rubles} · ${purchasesTexts.exchange}`)).toBeVisible();
    await expect(canvas.getByText(purchasesTexts.amount({ usd: 50, units: 4500, unit: 'RUB' }))).toBeVisible();
    await expect(canvas.getByText(purchasesTexts.rate({ usd: 50, units: 4500, unit: 'RUB' }))).toBeVisible();
    await expect(canvas.getByText(purchasesTexts.amount({ usd: 20, units: 400, unit: 'credits' }))).toBeVisible();
    await expect(canvas.getByText(purchasesTexts.rate({ usd: 20, units: 400, unit: 'credits' }))).toBeVisible();
    await expect(canvas.getByText(`${service} · ${purchasesTexts.kinds.once}`)).toBeVisible();
    await expect(canvas.getByText(`${service} · ${purchasesTexts.kinds.yearly}`)).toBeVisible();
    await expect(canvas.queryByText(purchasesTexts.empty)).not.toBeInTheDocument();
  }
};

export const Add: Story = {
  name: 'Добавление · годовая подписка сервиса из реестра, список сортируется по дате',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ purchases: STORY_PURCHASES }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const add = await canvas.findByRole('button', { name: purchasesTexts.add });
    // Кнопка доступна после чтения списка.
    await waitFor(() => expect(add).toBeEnabled());
    await userEvent.click(add);
    const form = within(await screen.findByRole('dialog', { name: dialog.addTitle }));
    // Пока суммы не введены, сохранить нельзя.
    await expect(form.getByRole('button', { name: commonTexts.save })).toBeDisabled();
    fireEvent.change(form.getByLabelText(dialog.date), { target: { value: '2026-08-16' } });
    // Годовая подписка: сумма и кредиты — за год.
    await userEvent.click(form.getByRole('combobox', { name: dialog.kind }));
    await userEvent.click(await screen.findByRole('option', { name: purchasesTexts.kinds.yearly }));
    await expect(form.getByText(dialog.yearlyHint)).toBeVisible();
    await userEvent.click(form.getByRole('combobox', { name: dialog.service }));
    await userEvent.click(await screen.findByRole('option', { name: service }));
    await expect(form.getByRole('combobox', { name: dialog.service })).toHaveTextContent(service);
    await userEvent.type(form.getByRole('textbox', { name: dialog.usdYear }), '10,5');
    await userEvent.type(form.getByRole('textbox', { name: dialog.unitsYear }), '200');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(await canvas.findByText(purchasesTexts.amount({ usd: 10.5, units: 200, unit: 'credits' }))).toBeVisible();
    await expect(session.saves()).toBe(1);
    await expect(canvas.getAllByText(`${service} · ${purchasesTexts.kinds.yearly}`)).toHaveLength(2);
    // Август идёт первым в списке и получил ID.
    const saved = session.list();
    await expect(saved).toHaveLength(4);
    await expect(saved[0]).toMatchObject({ date: '2026-08-16', kind: 'yearly', provider: TEST_PROVIDER, unit: 'credits', usd: 10.5, units: 200 });
    await expect(saved[0].id).not.toBe('');
  }
};

export const AddRubles: Story = {
  name: 'Добавление · обмен рублей без выбора сервиса',
  parameters: { songframe: { shell: 'block', createApi: withPurchases() } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const add = await canvas.findByRole('button', { name: purchasesTexts.add });
    // Кнопка доступна после чтения списка.
    await waitFor(() => expect(add).toBeEnabled());
    await userEvent.click(add);
    const form = within(await screen.findByRole('dialog', { name: dialog.addTitle }));
    await userEvent.click(form.getByRole('radio', { name: dialog.rubles }));
    await expect(form.queryByRole('combobox', { name: dialog.service })).not.toBeInTheDocument();
    await expect(form.queryByRole('combobox', { name: dialog.kind })).not.toBeInTheDocument();
    await userEvent.type(form.getByRole('textbox', { name: dialog.usd }), '50');
    await userEvent.type(form.getByRole('textbox', { name: dialog.unitsRubles }), '4500');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await expect(await canvas.findByText(`${purchasesTexts.rubles} · ${purchasesTexts.exchange}`)).toBeVisible();
    await expect(session.list()[0]).toMatchObject({ provider: '', unit: 'RUB', kind: 'once', usd: 50, units: 4500 });
    await expect(canvas.queryByText(purchasesTexts.empty)).not.toBeInTheDocument();
  }
};

export const Edit: Story = {
  name: 'Изменение · правка суммы сохраняет список целиком',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ purchases: STORY_PURCHASES }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: purchasesTexts.editPurchase(`${service} 03.10.2026`) }));
    const form = within(await screen.findByRole('dialog', { name: dialog.editTitle }));
    await expect(form.getByRole('textbox', { name: dialog.usd })).toHaveValue('20');
    await userEvent.clear(form.getByRole('textbox', { name: dialog.usd }));
    await userEvent.type(form.getByRole('textbox', { name: dialog.usd }), '25');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await expect(await canvas.findByText(purchasesTexts.amount({ usd: 25, units: 400, unit: 'credits' }))).toBeVisible();
    await expect(session.list()).toHaveLength(3);
    await expect(session.list()[1]).toMatchObject({ id: 'p-2', usd: 25, kind: 'once' });
  }
};

export const Remove: Story = {
  name: 'Удаление · подтверждение, отказ ничего не меняет',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ purchases: STORY_PURCHASES }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const open = () => canvas.findByRole('button', { name: purchasesTexts.deletePurchase(`${service} 16.11.2026`) });
    await userEvent.click(await open());
    let confirm = within(await screen.findByRole('dialog', { name: purchasesTexts.deleteTitle }));
    await userEvent.click(confirm.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(session.saves()).toBe(0);

    await userEvent.click(await open());
    confirm = within(await screen.findByRole('dialog', { name: purchasesTexts.deleteTitle }));
    await userEvent.click(confirm.getByRole('button', { name: purchasesTexts.delete }));
    await waitFor(() => expect(canvas.queryByText(`${service} · ${purchasesTexts.kinds.yearly}`)).not.toBeInTheDocument());
    await expect(session.list().map((item) => item.id)).toEqual(['p-1', 'p-2']);
  }
};

export const SaveError: Story = {
  name: 'Ошибка сохранения · остаётся в диалоге, введённое не теряется',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ purchases: STORY_PURCHASES, saveError: STORY_PURCHASE_ERROR }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: purchasesTexts.editPurchase(`${service} 03.10.2026`) }));
    const form = within(await screen.findByRole('dialog', { name: dialog.editTitle }));
    await userEvent.type(form.getByRole('textbox', { name: dialog.usd }), '5');
    await userEvent.click(form.getByRole('button', { name: commonTexts.save }));
    await expect(await form.findByText(purchasesTexts.saveFailed(STORY_PURCHASE_ERROR))).toBeVisible();
    await expect(form.getByRole('textbox', { name: dialog.usd })).toHaveValue('205');
    // Список на странице остался прежним.
    await userEvent.click(form.getByRole('button', { name: commonTexts.cancel }));
    await expect(canvas.queryByText(purchasesTexts.amount({ usd: 205, units: 400, unit: 'credits' }))).not.toBeInTheDocument();
  }
};

export const LoadError: Story = {
  name: 'Ошибка чтения · причина видна, добавление недоступно',
  parameters: { songframe: { shell: 'block', createApi: withPurchases({ loadError: STORY_PURCHASE_ERROR }) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(purchasesTexts.loadFailed(STORY_PURCHASE_ERROR))).toBeVisible();
    await expect(canvas.getByRole('button', { name: purchasesTexts.add })).toBeDisabled();
    await expect(canvas.queryByText(purchasesTexts.empty)).not.toBeInTheDocument();
  }
};
