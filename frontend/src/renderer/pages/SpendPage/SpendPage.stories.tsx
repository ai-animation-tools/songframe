/** Настоящая страница «Расход» на локальной модели журнала: таблица по планам, фильтры, записи без даты, расход вне приложения и экспорт. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fireEvent, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { productionTexts } from '@shared/texts/production';
import { spendTexts as texts } from '@shared/texts/spend';
import type { ShotSpend, SpendRow } from '@shared/types';
import { spendAmount } from '../../components/SpendChips';
import { createStoryApi, type StoryOptions } from '../../testing/storybook';
import { emptySpend, spendEntry } from '../../testing/spendStories';
import { createSpendPageApi, outsideRow, regularSpendRows, spendRow, type SpendPageCalls, type SpendPageStoryModel } from '../../testing/spendPageStories';
import { monthLabel } from './spendTable';
import { SpendPage } from './SpendPage';

const PROJECT = '/mock/Клип про дорогу';

/** Сводка плана M01 для окна «Расход M01». */
const SHOTS: Record<string, ShotSpend> = {
  M01: {
    ...emptySpend(),
    attempts: 1,
    videos: 1,
    acceptedSeconds: 5,
    entries: [spendEntry('M01', { provider: TEST_PROVIDER, status: 'sent', amount: 120, unit: 'credits', accepted: true, at: '2026-11-05T10:00:00Z' })]
  }
};

/** Историям нужны вызовы, которые страница передала модели: они доступны через holder после монтирования. */
interface Holder {
  calls: SpendPageCalls | null;
}

function options(model: SpendPageStoryModel, holder: Holder = { calls: null }): StoryOptions {
  return {
    shell: 'page',
    route: '/project/spend',
    // Рабочая область окна 1320×860 за вычетом боковой навигации.
    workspaceWidth: 1084,
    app: { state: { packaged: false, problems: [], localDir: '/mock/state', current: PROJECT, history: [], platform: 'linux' } },
    createApi: () => {
      const spend = createSpendPageApi({ shots: SHOTS, ...model });
      holder.calls = spend.calls;
      const session = createStoryApi(spend.overrides);
      session.onCleanup(registerMediaProviderForTests(TEST_PROVIDER, testProviderInfo));
      return session;
    }
  };
}

/** Записи без суммы в $: покупок нет. */
const withoutUsd = (rows: SpendRow[]): SpendRow[] => rows.map((row) => ({ ...row, usd: null }));

const meta = {
  title: 'Страницы/Расход',
  component: SpendPage,
  tags: ['!autodocs'],
  parameters: { songframe: options({ rows: regularSpendRows() }), controls: { disable: true } }
} satisfies Meta<typeof SpendPage>;
export default meta;
type Story = StoryObj<typeof meta>;

const body = (canvasElement: HTMLElement) => within(canvasElement.ownerDocument.body);
const groupIds = (canvasElement: HTMLElement): string[] =>
  within(canvasElement)
    .getAllByTestId('spend-group')
    .map((group) => group.dataset.group ?? '');

export const Empty: Story = {
  name: 'Пусто · расхода нет, добавить можно',
  tags: ['ci'],
  parameters: { songframe: options({ rows: [] }) },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByText(texts.empty);
    await expect(screen.queryByTestId('spend-table')).not.toBeInTheDocument();
    await expect(screen.getByRole('button', { name: texts.add })).toBeEnabled();
    await expect(screen.getByRole('button', { name: texts.exportCsv })).toBeDisabled();
  }
};

export const Regular: Story = {
  name: 'Клип · планы, кастинг и вне приложения, итоги по единицам и в $',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const table = within(await screen.findByTestId('spend-table'));
    await expect(groupIds(canvasElement)).toEqual(['plan:M01', 'plan:M02', 'plan:M03', 'plan:M10', 'casting', 'outside']);
    const m02 = within(canvasElement.querySelector<HTMLElement>('[data-group="plan:M02"]')!);
    // Неизвестная сумма не ноль: она названа отдельно, а рубли и кредиты не сложены.
    await expect(m02.getByText(texts.table.unknown({ count: 1 }))).toBeVisible();
    // Рубли стоят в колонке «Потеряно» и в «Итого» строки плана.
    await expect(m02.getAllByText(spendAmount({ amount: 300, unit: 'RUB' }))).toHaveLength(2);
    // Итог в $ только по записям с курсом, остальные посчитаны.
    const summary = within(screen.getByTestId('spend-summary'));
    await expect(summary.getByTestId('spend-total-usd')).toHaveTextContent(spendAmount({ amount: 40.8, unit: 'USD' }));
    await expect(summary.getByText(texts.summary.noUsd({ count: 3 }))).toBeVisible();
    await expect(summary.getByText(texts.summary.unknown({ count: 1 }))).toBeVisible();
    await expect(screen.getByText(texts.count({ shown: 12, total: 12 }))).toBeVisible();
    // Таблица помещается в рабочую область окна без горизонтальной прокрутки.
    const container = canvasElement.querySelector<HTMLElement>('[data-testid="spend-table"] .MuiTableContainer-root')!;
    await expect(container.scrollWidth).toBeLessThanOrEqual(container.clientWidth);
    // Строка плана ведёт в окно расхода и к плану на «Производстве».
    await expect(table.getByRole('button', { name: texts.table.openPlan({ shot: 'M01' }) })).toBeVisible();
  }
};

export const PriceComparison: Story = {
  name: 'Оценка и списание · расхождения, неизвестная и ручная сумма',
  tags: ['ci'],
  parameters: {
    songframe: options({
      rows: [
        spendRow({ amount: 56, refundedCredits: 4, quotedCredits: 40, priceInfo: 'По таблице от 29.11.2026.', usd: 2.8 }),
        spendRow({ shot: 'M02', amount: 48, quotedCredits: 48, estimated: true, usd: 2.4 }),
        spendRow({ shot: 'M03', amount: 50, quotedCredits: 48, userAmount: true, usd: 2.5 }),
        spendRow({ shot: 'M04', amount: null, usd: null }),
        spendRow({ shot: '', part: '', kind: 'image', source: 'casting', status: 'casting', note: 'Лодка на воде', amount: 10, quotedCredits: 12, usd: 0.5 })
      ],
      shots: {
        M01: {
          ...emptySpend(),
          attempts: 1,
          videos: 1,
          entries: [
            spendEntry('M01', {
              provider: TEST_PROVIDER,
              amount: 56,
              refundedCredits: 4,
              quotedCredits: 40,
              priceInfo: 'По таблице от 29.11.2026.',
              unit: 'credits',
              accepted: true
            })
          ]
        }
      }
    })
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const table = await screen.findByTestId('spend-table');
    const charge = 'Оценка 40 кредитов · Списано 60 кредитов · На 20 кредитов больше · Возвращено 4 кредита · Итого 56 кредитов';
    await expect(table).toHaveTextContent(charge);
    await expect(table).toHaveTextContent('Оценка 12 кредитов · Списано 10 кредитов · На 2 кредита меньше');
    await expect(table).toHaveTextContent('48 кредитов по оценке · Списание неизвестно');
    await expect(table).not.toHaveTextContent(/Списано (48|50)/);
    await expect(table).toHaveTextContent(texts.table.unknown({ count: 1 }));
    await expect(screen.getByTestId('spend-total-usd')).toHaveTextContent(spendAmount({ amount: 8.2, unit: 'USD' }));
    await userEvent.click(screen.getByRole('button', { name: texts.table.openSpend({ shot: 'M01' }) }));
    const dialog = within(await screen.findByRole('dialog', { name: productionTexts.shotSpend.title({ shot: 'M01' }) }));
    await waitFor(() => expect(dialog.getByText(charge)).toBeVisible());
    await waitFor(() => expect(dialog.getByText('По таблице от 29.11.2026.')).toBeVisible());
  }
};

export const RegionalCharges: Story = {
  name: 'Kling · опора и видео оплачены через разные подключения',
  tags: ['ci'],
  parameters: {
    songframe: options({
      rows: [
        spendRow({ id: 'image', kind: 'image', provider: 'kling', amount: 10, usd: null }),
        spendRow({ id: 'video', kind: 'video', provider: 'kling-cn', amount: 120, usd: null })
      ],
      shots: {
        M01: {
          ...emptySpend(),
          attempts: 1,
          images: 1,
          videos: 1,
          entries: [
            spendEntry('M01', { kind: 'image', provider: 'kling', amount: 10, unit: 'credits', accepted: true }),
            spendEntry('M01', { kind: 'video', provider: 'kling-cn', amount: 120, unit: 'credits', accepted: true })
          ]
        }
      }
    })
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const row = await screen.findByTestId('spend-group');
    await expect(row).toHaveTextContent('10 кредитов (Kling Global)');
    await expect(row).toHaveTextContent('120 кредитов (Kling China Mainland)');
    await userEvent.click(screen.getByRole('button', { name: texts.table.openSpend({ shot: 'M01' }) }));
    const dialog = within(await screen.findByRole('dialog', { name: productionTexts.shotSpend.title({ shot: 'M01' }) }));
    await expect(await dialog.findByText(productionTexts.shotSpend.imageSent({ source: 'Kling Global' }))).toBeVisible();
    await expect(await dialog.findByText(productionTexts.shotSpend.videoSent({ source: 'Kling China Mainland' }))).toBeVisible();
  }
};

export const Sorting: Story = {
  name: 'Таблица · сортировка по колонкам, кастинг и вне приложения в конце',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByTestId('spend-table');
    await userEvent.click(screen.getByRole('button', { name: texts.table.usd }));
    await waitFor(() => expect(groupIds(canvasElement)).toEqual(['plan:M01', 'plan:M02', 'plan:M10', 'plan:M03', 'casting', 'outside']));
    await userEvent.click(screen.getByRole('button', { name: texts.table.usd }));
    await waitFor(() => expect(groupIds(canvasElement)).toEqual(['plan:M03', 'plan:M10', 'plan:M02', 'plan:M01', 'casting', 'outside']));
    await userEvent.click(screen.getByRole('button', { name: texts.table.shot }));
    await userEvent.click(screen.getByRole('button', { name: texts.table.shot }));
    await waitFor(() => expect(groupIds(canvasElement)[0]).toBe('plan:M10'));
  }
};

export const ShotDialog: Story = {
  name: 'Строка плана · окно «Расход Mxx»',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await userEvent.click(await screen.findByRole('button', { name: texts.table.openSpend({ shot: 'M01' }) }));
    await expect(await screen.findByRole('dialog', { name: productionTexts.shotSpend.title({ shot: 'M01' }) })).toBeVisible();
  }
};

export const Undated: Story = {
  name: 'Записи без даты · указать день и сохранить',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const section = within(await screen.findByTestId('spend-undated'));
    await expect(section.getAllByTestId('spend-undated-row')).toHaveLength(2);
    await expect(section.getByRole('button', { name: texts.undated.saveRow({ record: 'M03' }) })).toBeDisabled();
    const setDate = spyOn(window.api.spend, 'setDate');
    fireEvent.change(section.getByLabelText(texts.undated.dateLabel({ record: 'M03' })), { target: { value: '2026-11-04' } });
    await userEvent.click(section.getByRole('button', { name: texts.undated.saveRow({ record: 'M03' }) }));
    await screen.findByText(texts.undated.saved);
    await expect(setDate).toHaveBeenCalledTimes(1);
    await expect(setDate).toHaveBeenCalledWith(PROJECT, expect.objectContaining({ shot: 'M03' }), '2026-11-04');
    await waitFor(() => expect(within(screen.getByTestId('spend-undated')).getAllByTestId('spend-undated-row')).toHaveLength(1));
    // У записи появился месяц, а с ним и курс: без $ осталось две записи.
    await expect(within(screen.getByTestId('spend-summary')).getByText(texts.summary.noUsd({ count: 2 }))).toBeVisible();
  }
};

export const NoUndated: Story = {
  name: 'Записи без даты · раздел скрыт, когда их нет',
  parameters: { songframe: options({ rows: regularSpendRows().filter((row) => row.at) }) },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByTestId('spend-table');
    await expect(screen.queryByTestId('spend-undated')).not.toBeInTheDocument();
  }
};

export const NoPurchases: Story = {
  name: 'Без покупок · доллары не считаются, ссылка на «Настройки»',
  tags: ['ci'],
  parameters: { songframe: options({ rows: withoutUsd(regularSpendRows()), hasPurchases: false }) },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const summary = within(await screen.findByTestId('spend-summary'));
    await expect(summary.getByText(texts.summary.noPurchases)).toBeVisible();
    await expect(summary.getByRole('link', { name: texts.summary.openSettings })).toHaveAttribute('href', '/settings');
    await expect(summary.getByTestId('spend-total-usd')).toHaveTextContent(texts.summary.none);
    // Суммы в своих единицах остаются.
    await expect(summary.getByText(spendAmount({ amount: 500, unit: 'RUB' }), { exact: false })).toBeVisible();
  }
};

export const OwnKeyframeWithoutPrice: Story = {
  name: 'Своя опора без цены · «Без цены», предупреждения о неизвестном расходе нет',
  tags: ['ci'],
  parameters: {
    songframe: options({
      rows: [
        spendRow({ id: 'p1', amount: 100, usd: 5 }),
        spendRow({ id: 'p2', shot: 'M02', part: 'p2', own: true, kind: 'image', provider: null, amount: null, unit: null, usd: null }),
        spendRow({ id: 'p3', shot: 'M03', part: 'p1', own: true, kind: 'image', provider: null, amount: null, unit: null, usd: null, at: '' })
      ]
    })
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const summary = within(await screen.findByTestId('spend-summary'));
    await expect(summary.queryByText(texts.summary.unknown({ count: 1 }), { exact: false })).not.toBeInTheDocument();
    await expect(summary.queryByText(texts.summary.noUsd({ count: 1 }), { exact: false })).not.toBeInTheDocument();
    const m02 = within(canvasElement.querySelector<HTMLElement>('[data-group="plan:M02"]')!);
    await expect(m02.getAllByText(texts.table.unpriced).length).toBeGreaterThan(0);
    await expect(m02.queryByText(texts.table.unknown({ count: 1 }))).not.toBeInTheDocument();
    const undated = within(screen.getByTestId('spend-undated'));
    await expect(undated.getByText(texts.undated.unpricedAmount)).toBeVisible();
    await expect(undated.queryByText(texts.undated.unknownAmount)).not.toBeInTheDocument();
  }
};

export const NoRate: Story = {
  name: 'Без курса · часть записей без $, итог по остальным',
  tags: ['ci'],
  parameters: {
    songframe: options({ rows: [spendRow({ id: 'k1', amount: 100, usd: 5 }), spendRow({ id: 'k2', shot: 'M02', part: 'p2', amount: 40, usd: null })] })
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const summary = within(await screen.findByTestId('spend-summary'));
    await expect(summary.queryByText(texts.summary.noPurchases)).not.toBeInTheDocument();
    await expect(summary.getByTestId('spend-total-usd')).toHaveTextContent(spendAmount({ amount: 5, unit: 'USD' }));
    await expect(summary.getByText(texts.summary.noUsd({ count: 1 }))).toBeVisible();
    await expect(within(screen.getByTestId('spend-table')).getByText(texts.table.noUsdChip({ count: 1 }))).toBeVisible();
  }
};

export const OverBalance: Story = {
  name: 'Сверх купленного · сумма в $ по оценке отмечена в плане и итоге',
  tags: ['ci'],
  parameters: {
    songframe: options({
      rows: [
        spendRow({ id: 'e1', amount: 100, usd: 5 }),
        spendRow({ id: 'e2', shot: 'M02', part: 'p2', amount: 60, usd: 3, usdEstimated: true }),
        spendRow({ id: 'e3', shot: 'M02', part: 'p2', status: 'lost', amount: 40, usd: 2, usdEstimated: true })
      ]
    })
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const summary = within(await screen.findByTestId('spend-summary'));
    const chip = summary.getByText(texts.summary.usdEstimated({ count: 2 }));
    await expect(chip).toBeVisible();
    await expect(chip.closest('[title]')).toHaveAttribute('title', texts.summary.usdEstimatedHint);
    const m02 = within(canvasElement.querySelector<HTMLElement>('[data-group="plan:M02"]')!);
    await expect(m02.getByText(texts.table.usdEstimatedChip({ count: 2 }))).toBeVisible();
    // План, где все суммы посчитаны по купленному, пометки не получает.
    const m01 = within(canvasElement.querySelector<HTMLElement>('[data-group="plan:M01"]')!);
    await expect(m01.queryByText(texts.table.usdEstimatedChip({ count: 1 }))).not.toBeInTheDocument();
  }
};

export const Filtered: Story = {
  name: 'Фильтры · месяц, статус, записи без даты скрыты и названы',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByText(texts.count({ shown: 12, total: 12 }));
    await userEvent.click(screen.getByRole('combobox', { name: texts.filters.month }));
    await userEvent.click(await screen.findByRole('option', { name: monthLabel('2026-11') }));
    await screen.findByText(texts.count({ shown: 5, total: 12 }));
    await expect(screen.getByText(texts.filters.undatedHidden({ count: 2 }))).toBeVisible();
    await userEvent.click(screen.getByRole('combobox', { name: texts.filters.status }));
    await userEvent.click(await screen.findByRole('option', { name: texts.filters.statuses.accepted }));
    await screen.findByText(texts.count({ shown: 2, total: 12 }));
    await expect(groupIds(canvasElement)).toEqual(['plan:M01', 'plan:M10']);
    // Записи без даты остаются в своём разделе: фильтры на него не действуют.
    await expect(screen.getByTestId('spend-undated')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: texts.filters.reset }));
    await screen.findByText(texts.count({ shown: 12, total: 12 }));
  }
};

export const FilteredEmpty: Story = {
  name: 'Фильтры · ничего не найдено',
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByTestId('spend-table');
    await userEvent.click(screen.getByRole('combobox', { name: texts.filters.source }));
    await userEvent.click(await screen.findByRole('option', { name: texts.filters.sources.casting }));
    await userEvent.click(screen.getByRole('combobox', { name: texts.filters.kind }));
    await userEvent.click(await screen.findByRole('option', { name: texts.filters.kinds.video }));
    await screen.findByText(texts.emptyFiltered);
    await expect(screen.getByRole('button', { name: texts.exportCsv })).toBeDisabled();
  }
};

export const OutsideAdd: Story = {
  name: 'Расход вне приложения · добавление с проверкой полей',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const section = within(await screen.findByTestId('spend-outside'));
    await expect(section.getAllByTestId('spend-outside-row')).toHaveLength(2);
    const add = spyOn(window.api.spend, 'addOutside');
    await userEvent.click(screen.getByRole('button', { name: texts.add }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.dialog.addTitle }));
    const save = dialog.getByRole('button', { name: texts.dialog.save });
    await expect(save).toBeDisabled();
    await userEvent.type(dialog.getByRole('spinbutton', { name: new RegExp(texts.dialog.amount) }), '250');
    await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(texts.dialog.note) }), 'Видео из кабинета другого сервиса');
    // Для кредитов нужен сервис.
    await expect(save).toBeDisabled();
    await userEvent.click(dialog.getByRole('combobox', { name: new RegExp(texts.dialog.provider) }));
    await userEvent.click(await screen.findByRole('option', { name: testProviderInfo.title }));
    await expect(save).toBeEnabled();
    // Случайное закрытие не теряет черновик.
    await userEvent.keyboard('{Escape}');
    await expect(screen.getByRole('dialog', { name: texts.dialog.addTitle })).toBeVisible();
    await expect(add).not.toHaveBeenCalled();
    await userEvent.click(save);
    await screen.findByText(texts.dialog.added);
    await waitFor(() => expect(within(screen.getByTestId('spend-outside')).getAllByTestId('spend-outside-row')).toHaveLength(3));
    await expect(within(screen.getByTestId('spend-outside')).getByText('Видео из кабинета другого сервиса')).toBeVisible();
    await expect(add).toHaveBeenCalledTimes(1);
    await expect(add).toHaveBeenCalledWith(
      PROJECT,
      expect.objectContaining({ kind: 'video', amount: 250, unit: 'credits', provider: TEST_PROVIDER, note: 'Видео из кабинета другого сервиса' })
    );
    await expect(screen.queryByRole('dialog', { name: texts.dialog.addTitle })).not.toBeInTheDocument();
  }
};

export const OutsideRubles: Story = {
  name: 'Расход вне приложения · рубли без сервиса',
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const add = spyOn(window.api.spend, 'addOutside');
    await userEvent.click(await screen.findByRole('button', { name: texts.add }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.dialog.addTitle }));
    await userEvent.type(dialog.getByRole('spinbutton', { name: new RegExp(texts.dialog.amount) }), '90');
    await userEvent.type(dialog.getByRole('textbox', { name: new RegExp(texts.dialog.note) }), 'Оплата монтажёру');
    await userEvent.click(dialog.getByRole('combobox', { name: texts.dialog.unit }));
    await userEvent.click(await screen.findByRole('option', { name: texts.dialog.units.RUB }));
    await expect(dialog.queryByRole('combobox', { name: new RegExp(texts.dialog.provider) })).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: texts.dialog.save }));
    await screen.findByText(texts.dialog.added);
    await expect(within(screen.getByTestId('spend-outside')).getByText('Оплата монтажёру')).toBeVisible();
    await expect(add).toHaveBeenCalledTimes(1);
    await expect(add).toHaveBeenCalledWith(PROJECT, expect.objectContaining({ amount: 90, unit: 'RUB', provider: '', note: 'Оплата монтажёру' }));
  }
};

export const OutsideEditDelete: Story = {
  name: 'Расход вне приложения · правка и удаление с подтверждением',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    const section = within(await screen.findByTestId('spend-outside'));
    const update = spyOn(window.api.spend, 'updateOutside');
    const remove = spyOn(window.api.spend, 'deleteOutside');
    await userEvent.click(section.getByRole('button', { name: texts.outside.editRow({ note: 'Лицензия на футаж' }) }));
    const dialog = within(await screen.findByRole('dialog', { name: texts.dialog.editTitle }));
    const note = dialog.getByRole('textbox', { name: new RegExp(texts.dialog.note) });
    await expect(note).toHaveValue('Лицензия на футаж');
    await userEvent.clear(note);
    await userEvent.type(note, 'Лицензия на музыку');
    await userEvent.click(dialog.getByRole('button', { name: texts.dialog.save }));
    await screen.findByText(texts.dialog.saved);
    await expect(update).toHaveBeenCalledTimes(1);
    await expect(update).toHaveBeenCalledWith(PROJECT, 'o2', {
      date: '2026-10-20',
      kind: 'image',
      amount: 12,
      unit: 'USD',
      provider: '',
      note: 'Лицензия на музыку'
    });
    await expect(await within(screen.getByTestId('spend-outside')).findByText('Лицензия на музыку')).toBeVisible();

    await userEvent.click(within(screen.getByTestId('spend-outside')).getByRole('button', { name: texts.outside.deleteRow({ note: 'Лицензия на музыку' }) }));
    const confirm = within(await screen.findByRole('dialog', { name: texts.outside.deleteTitle }));
    await expect(remove).not.toHaveBeenCalled();
    await userEvent.click(confirm.getByRole('button', { name: texts.outside.delete }));
    await screen.findByText(texts.outside.deleted);
    await expect(remove).toHaveBeenCalledTimes(1);
    await expect(remove).toHaveBeenCalledWith(PROJECT, 'o2');
    await waitFor(() => expect(within(screen.getByTestId('spend-outside')).getAllByTestId('spend-outside-row')).toHaveLength(1));
    await expect(screen.queryByText('Лицензия на музыку')).not.toBeInTheDocument();
    await expect(within(screen.getByTestId('spend-outside')).getByText('Видео из кабинета сервиса')).toBeVisible();
  }
};

const exportHolder: Holder = { calls: null };

export const Export: Story = {
  name: 'Экспорт CSV · показанные строки в показанном порядке',
  tags: ['ci'],
  parameters: { songframe: options({ rows: regularSpendRows() }, exportHolder) },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByTestId('spend-table');
    await userEvent.click(screen.getByRole('button', { name: texts.exportCsv }));
    await screen.findByText(texts.exported({ path: '/mock/Загрузки/spend.csv' }));
    await expect(exportHolder.calls!.exports).toHaveLength(1);
    await expect(exportHolder.calls!.exports[0]).toEqual(['a1', 'a2', 'a3', 'a4', 'a5', 'a6', 'u1', 'a7', 'c1', 'u2', 'outside:o1', 'outside:o2']);
    // С фильтром в файл идут только оставшиеся строки.
    await userEvent.click(screen.getByRole('combobox', { name: texts.filters.status }));
    await userEvent.click(await screen.findByRole('option', { name: texts.filters.statuses.accepted }));
    await userEvent.click(screen.getByRole('button', { name: texts.exportCsv }));
    await waitFor(() => expect(exportHolder.calls!.exports[1]).toEqual(['a1', 'a2', 'a7']));
    await expect(exportHolder.calls!.exports).toHaveLength(2);
  }
};

const cancelHolder: Holder = { calls: null };

export const ExportCancelled: Story = {
  name: 'Экспорт CSV · отмена выбора файла без сообщений',
  parameters: {
    songframe: options(
      { rows: [outsideRow('o9', { date: '2026-11-03', kind: 'video', amount: 5, unit: 'USD', provider: '', note: 'Единственная строка' })], exportPath: null },
      cancelHolder
    )
  },
  play: async ({ canvasElement }) => {
    const screen = body(canvasElement);
    await screen.findByTestId('spend-table');
    await userEvent.click(screen.getByRole('button', { name: texts.exportCsv }));
    await waitFor(() => expect(cancelHolder.calls!.exports).toHaveLength(1));
    await expect(screen.queryByText(texts.dialog.saved)).not.toBeInTheDocument();
    await expect(screen.queryByText(texts.exported({ path: '/mock/Загрузки/spend.csv' }))).not.toBeInTheDocument();
  }
};
