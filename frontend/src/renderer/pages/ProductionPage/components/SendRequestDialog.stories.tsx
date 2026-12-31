/** Истории проходят рабочее подтверждение, оценку и отправку; платная сторона заменена локальной моделью. */
import { DELIVERY_PROJECT, deliveryPackage } from '../../../testing/deliveryStories';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { mediaParameterLabel } from '@shared/media-providers';
import { generationTexts } from '@shared/texts/generation';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { productionTexts } from '@shared/texts/production';
import { expectImplicitCloseBlocked } from '../../../testing/dialogStories';
import { componentsTexts } from '@shared/texts/components';
import { commonTexts } from '@shared/texts/common';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { finishQuote, SendRequestStory, sendRequestOptions } from '../../../testing/sendRequestStories';

const labels = productionTexts.sendRequestDialog;
const meta = {
  title: 'Производство/Отправка/Подтверждение запроса',
  component: SendRequestStory,
  beforeEach() {
    spyOn(window.api.production, 'quote');
    spyOn(window.api.production, 'submit');
  },
  // Диалог управляет фокусом и Escape; последовательности выполняются только в Canvas.
  tags: ['!autodocs'],
  parameters: { songframe: sendRequestOptions(), controls: { disable: true } },
  render: (args) => <SendRequestStory key={JSON.stringify(args)} {...args} />
} satisfies Meta<typeof SendRequestStory>;
export default meta;
type Story = StoryObj<typeof meta>;
type PlayContext = Parameters<NonNullable<Story['play']>>[0];
const screenOf = ({ canvasElement }: PlayContext) => within(canvasElement.ownerDocument.body);

async function dialogOf(context: PlayContext) {
  const dialog = await screenOf(context).findByRole('dialog', { name: labels.title });
  // После появления Paper MUI ещё переводит фокус; не посылаем Escape в незавершённый переход.
  await new Promise<void>((resolve) => setTimeout(resolve, 250));
  return within(dialog);
}

async function ready(context: PlayContext) {
  const dialog = await dialogOf(context);
  await waitFor(() => expect(dialog.getByRole('button', { name: labels.refresh })).toBeEnabled());
  return dialog;
}

async function closed(context: PlayContext): Promise<void> {
  await waitFor(() => expect(screenOf(context).queryByRole('dialog')).not.toBeInTheDocument());
}

async function counts(context: PlayContext, quotes: number, submits: number): Promise<void> {
  await waitFor(() => expect(screenOf(context).getByTestId('send-counts')).toHaveTextContent(`Проверок стоимости: ${quotes}. Попыток отправки: ${submits}.`));
  // Модель считает только прошедшие валидацию вызовы. Лишнее обращение со старой оценкой тоже ошибка.
  await expect(window.api.production.quote).toHaveBeenCalledTimes(quotes);
  await expect(window.api.production.submit).toHaveBeenCalledTimes(submits);
}

export const KnownPrice: Story = {
  tags: ['ci'],
  name: 'Цена по прошлому списанию · одна отправка запускает получение',
  parameters: { songframe: sendRequestOptions({ quote: 'observed' }) },
  play: async (context) => {
    const dialog = await ready(context);
    const pkg = deliveryPackage('video', 'prepared');
    await expect(dialog.getByText('Оценка: 12 кредитов. Остаток: 100 кредитов. По списанию от 22.12.2026. По таблице — 10 кредитов.')).toBeVisible();
    await expect(dialog.queryByText(generationTexts.priceFromObservedCharge, { exact: false })).not.toBeInTheDocument();
    const parameters = within(dialog.getByRole('region', { name: productionTexts.requestParameters.heading }));
    await expect(parameters.getByRole('rowheader', { name: mediaParameterLabel(TEST_PROVIDER, 'duration') })).toBeVisible();
    await expect(parameters.getByRole('cell', { name: '8' })).toBeVisible();
    await expect(dialog.getByText(pkg.request!.promptText!)).toBeVisible();
    await expect(dialog.queryByRole('button', { name: labels.agree })).not.toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await counts(context, 1, 0);
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await closed(context);
    await counts(context, 1, 1);
    await expect(window.api.production.submit).toHaveBeenCalledWith(DELIVERY_PROJECT, pkg.dir, pkg.request!.sha256, pkg.decisionToken, 'send-story-quote-1');
    await expect(screenOf(context).getByText(productionTexts.useProductionPage.requestStarted({ shot: 'M02' }))).toBeInTheDocument();
  }
};
export const FinalConsent: Story = {
  tags: ['ci'],
  name: 'Финал по черновику · отдельное согласие на неизвестную стоимость',
  parameters: { songframe: sendRequestOptions({ final: true, quote: 'unknown' }) },
  play: async (context) => {
    const draft = productionTexts.videoDraft;
    const dialog = within(await screenOf(context).findByRole('dialog', { name: draft.confirm }));
    await waitFor(() => expect(dialog.getByLabelText(draft.source('demo-video-01'))).toBeVisible());
    await expect(dialog.getByRole('region', { name: draft.prompt })).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(await dialog.findByRole('button', { name: labels.agree }));
    await counts(context, 1, 0);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await closed(context);
    await counts(context, 1, 1);
  }
};

export const SavedLooks: Story = {
  name: 'Образы героев · итоговый текст и какой образ уходит у какого героя',
  parameters: { songframe: sendRequestOptions({ savedLooks: true }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText('Лодка {look:11} плывёт к причалу {look:12}; у причала лодка {look:11} замедляется.')).toBeVisible();
    const list = dialog.getByRole('list', { name: savedLooksTexts.requestLooks });
    await expect(within(list).getByText(savedLooksTexts.requestLook({ entity: 'Лодка', name: 'Лодка у причала' }))).toBeVisible();
    await expect(within(list).getByText(savedLooksTexts.requestLook({ entity: 'Причал', name: 'Причал' }))).toBeVisible();
    // В таблице параметров нет служебных имён и JSON: образы показаны отдельным блоком, звук имеет понятную подпись.
    const parameters = dialog.getByRole('region', { name: productionTexts.requestParameters.heading });
    await expect(within(parameters).getByText(mediaParameterLabel(TEST_PROVIDER, 'keepOriginalSound'))).toBeVisible();
    for (const hidden of ['elements', 'keepOriginalSound', 'bindName', '[{', productionTexts.requestParameters.looks])
      await expect(within(parameters).queryByText(hidden, { exact: false })).not.toBeInTheDocument();
    await counts(context, 1, 0);
  }
};
export const SavedLookMissing: Story = {
  tags: ['ci'],
  name: 'Образы героев · образа нет в аккаунте: отправка заблокирована, переход к референсу',
  parameters: {
    songframe: sendRequestOptions({
      savedLooks: true,
      lookChecks: [
        { code: 'boat', entity: 'Лодка', name: 'Лодка у причала', status: 'missing' },
        { code: 'pier', entity: 'Причал', name: 'Причал', status: 'stale' }
      ]
    })
  },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(savedLooksTexts.checkMissing({ entity: 'Лодка', name: 'Лодка у причала' }))).toBeVisible();
    await expect(dialog.getByText(savedLooksTexts.checkStale({ entity: 'Причал', name: 'Причал' }))).toBeVisible();
    await expect(dialog.getByRole('button', { name: `${savedLooksTexts.openFromCast}: Лодка` })).toBeEnabled();
    // У устаревшего образа переход не нужен: образ тот же, генерация получит прежний облик.
    await expect(dialog.queryByRole('button', { name: `${savedLooksTexts.openFromCast}: Причал` })).not.toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await counts(context, 1, 0);
  }
};
export const SavedLookWarnings: Story = {
  name: 'Образы героев · другой образ у референса — предупреждение, отправка доступна',
  parameters: {
    songframe: sendRequestOptions({ savedLooks: true, lookChecks: [{ code: 'boat', entity: 'Лодка', name: 'Лодка у причала', status: 'changed' }] })
  },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(savedLooksTexts.checkChanged({ entity: 'Лодка', name: 'Лодка у причала' }))).toBeVisible();
    await expect(dialog.getByRole('button', { name: `${savedLooksTexts.openFromCast}: Лодка` })).toBeEnabled();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await counts(context, 1, 0);
  }
};
export const LostLooks: Story = {
  name: 'Образы героев · модель без образов: кто из героев потеряет облик',
  parameters: { songframe: sendRequestOptions({ lostLooks: ['Лодка', 'Причал'] }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(savedLooksTexts.lostLooks({ entities: 'Лодка, Причал' }))).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await counts(context, 1, 0);
  }
};
export const UnknownPrice: Story = {
  tags: ['ci'],
  name: 'Цена и остаток неизвестны · отдельное согласие на одну попытку',
  parameters: { songframe: sendRequestOptions({ quote: 'unknown' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(generationTexts.priceAndBalanceUnknown)).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await expect(dialog.getByText(labels.agreed)).toBeInTheDocument();
    await counts(context, 1, 0);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await closed(context);
    await counts(context, 1, 1);
  }
};
export const RegionalConfirmation: Story = {
  tags: ['ci'],
  name: 'Kling · подтверждение запроса China Mainland с неизвестной ценой',
  parameters: {
    songframe: sendRequestOptions({
      quote: 'unknown',
      provider: 'kling-cn',
      video: { model: 'kling-video-v4_5_preview', resolution: '1080p' },
      inputs: 'frames'
    })
  },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(/провайдер Kling China Mainland, команда image_to_video, модель kling-video-v4_5_preview/)).toBeVisible();
    await expect(dialog.getByRole('row', { name: 'Разрешение 1080p' })).toBeVisible();
    await expect(dialog.getByRole('row', { name: 'Длительность, с 8' })).toBeVisible();
    await expect(dialog.getByText(generationTexts.priceAndBalanceUnknown)).toBeVisible();
    await expect(dialog.getByText(labels.paymentDescription({ providerTitle: 'Kling China Mainland' }))).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.refresh }));
    await counts(context, 2, 0);
    await waitFor(() => expect(dialog.getByRole('button', { name: labels.agree })).toBeEnabled());
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
  }
};

export const InsufficientBalance: Story = {
  name: 'Недостаточно средств · согласие не обходит блокировку',
  parameters: { songframe: sendRequestOptions({ quote: 'insufficient' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.queryByRole('button', { name: labels.agree })).not.toBeInTheDocument();
    await expect(dialog.getByText(generationTexts.insufficientBalance({ cost: 12, balance: 2 }))).toBeInTheDocument();
    await counts(context, 1, 0);
  }
};
export const UnknownBalance: Story = {
  name: 'Цена известна без остатка · согласие на неизвестную цену недоступно',
  parameters: { songframe: sendRequestOptions({ quote: 'unknownBalance' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(generationTexts.balanceUnconfirmed({ cost: 12, balance: null }))).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.queryByRole('button', { name: labels.agree })).not.toBeInTheDocument();
    await counts(context, 1, 0);
  }
};
export const QuoteLoading: Story = {
  name: 'Проверка стоимости · можно отменить ожидание',
  parameters: { songframe: sendRequestOptions({ quotePending: true }) },
  play: async (context) => {
    const dialog = await dialogOf(context);
    await expect(dialog.getByText(labels.checking({ providerTitle: testProviderInfo.title }))).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: labels.refresh })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await closed(context);
    await counts(context, 1, 0);
    await userEvent.click(screenOf(context).getByRole('button', { name: 'Открыть подтверждение' }));
    await dialogOf(context);
    await counts(context, 2, 0);
  }
};
/** Ответ первой попытки приходит либо во время новой оценки, либо после согласия на вторую. */
async function lateQuote(context: PlayContext, first: 'price' | 'error', afterConsent: boolean): Promise<void> {
  const firstDialog = await dialogOf(context);
  const original = deliveryPackage('video', 'prepared');
  await counts(context, 1, 0);
  await expect(window.api.production.quote).toHaveBeenNthCalledWith(1, DELIVERY_PROJECT, original.dir, original.request!.sha256, original.decisionToken);
  await userEvent.click(firstDialog.getByRole('button', { name: commonTexts.cancel }));
  await closed(context);
  await userEvent.click(screenOf(context).getByRole('button', { name: 'Открыть вторую попытку' }));
  const dialog = await dialogOf(context);
  const current = [DELIVERY_PROJECT, `${DELIVERY_PROJECT}/plan/batches/M02-video-attempt-02`, 'f'.repeat(64), 'e'.repeat(64)];
  await counts(context, 2, 0);
  await expect(window.api.production.quote).toHaveBeenNthCalledWith(2, ...current);
  const confirm = () => dialog.getByRole('button', { name: labels.confirm });
  const checking = labels.checking({ providerTitle: testProviderInfo.title });
  const failure = 'Ошибка оценки первой попытки.';
  const finishFirst = async () => {
    finishQuote(1, first === 'error' ? new Error(failure) : undefined);
    // Даём React отобразить и результат, и завершение ожидания до отрицательных проверок.
    await new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done())));
    await expect(dialog.queryByText(failure)).not.toBeInTheDocument();
    await expect(dialog.queryByText(generationTexts.estimate({ cost: 12, balance: 100 }))).not.toBeInTheDocument();
  };
  if (!afterConsent) await finishFirst();
  await expect(dialog.getByText(checking)).toBeVisible();
  await expect(dialog.getByRole('button', { name: labels.refresh })).toBeDisabled();
  await expect(confirm()).toBeDisabled();
  finishQuote(2);
  await dialog.findByText(generationTexts.priceAndBalanceUnknown);
  await expect(confirm()).toBeDisabled();
  await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
  await expect(dialog.getByText(labels.agreed)).toBeVisible();
  if (afterConsent) await finishFirst();
  await expect(dialog.getByText(generationTexts.priceAndBalanceUnknown)).toBeVisible();
  await expect(dialog.getByText(labels.agreed)).toBeVisible();
  await expect(confirm()).toBeEnabled();
  await counts(context, 2, 0);
  await userEvent.click(confirm());
  await closed(context);
  await counts(context, 2, 1);
  await expect(window.api.production.submit).toHaveBeenCalledWith(...current, 'send-story-quote-2', 'send-story-quote-2');
}

export const OldPriceWhileLoading: Story = {
  tags: ['ci'],
  name: 'Другая попытка · старая цена во время оценки',
  parameters: { songframe: sendRequestOptions({ switchAttempt: true }) },
  play: (context) => lateQuote(context, 'price', false)
};
export const OldErrorWhileLoading: Story = {
  tags: ['ci'],
  name: 'Другая попытка · старая ошибка во время оценки',
  parameters: { songframe: sendRequestOptions({ switchAttempt: true }) },
  play: (context) => lateQuote(context, 'error', false)
};
export const OldPriceAfterConsent: Story = {
  tags: ['ci'],
  name: 'Другая попытка · старая цена после согласия',
  parameters: { songframe: sendRequestOptions({ switchAttempt: true }) },
  play: (context) => lateQuote(context, 'price', true)
};
export const OldErrorAfterConsent: Story = {
  tags: ['ci'],
  name: 'Другая попытка · старая ошибка после согласия',
  parameters: { songframe: sendRequestOptions({ switchAttempt: true }) },
  play: (context) => lateQuote(context, 'error', true)
};

export const QuoteFailure: Story = {
  name: 'Ошибка оценки · повторная проверка восстанавливает отправку',
  parameters: { songframe: sendRequestOptions({ failQuoteOnce: true }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText('Не удалось получить оценку. Повторите проверку стоимости.')).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.refresh }));
    await waitFor(() => expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled());
    await expect(dialog.queryByText('Не удалось получить оценку. Повторите проверку стоимости.')).not.toBeInTheDocument();
    await counts(context, 2, 0);
  }
};
export const RefreshResetsConsent: Story = {
  tags: ['ci'],
  name: 'Обновление оценки · прежнее согласие сбрасывается',
  parameters: { songframe: sendRequestOptions({ quote: 'unknown' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(generationTexts.priceAndBalanceUnknown)).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.refresh }));
    await counts(context, 2, 0);
    await waitFor(() => expect(dialog.getByRole('button', { name: labels.agree })).toBeEnabled());
    await expect(dialog.queryByText(labels.agreed)).not.toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
  }
};
export const MissingHash: Story = {
  name: 'Нет SHA · стоимость не проверяется, отправка заблокирована',
  parameters: { songframe: sendRequestOptions({ missingSha: true }) },
  play: async (context) => {
    const dialog = await dialogOf(context);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await counts(context, 0, 0);
    await userEvent.hover(dialog.getByRole('button', { name: labels.confirm }).parentElement!);
    await expect(await screenOf(context).findByRole('tooltip')).toHaveTextContent(labels.hashMissing);
  }
};
export const MismatchedHash: Story = {
  name: 'Оценка для другого SHA · рабочий hook отклоняет ответ',
  parameters: { songframe: sendRequestOptions({ quote: 'mismatch' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText(productionTexts.useRequestQuote.quoteMismatch)).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await counts(context, 1, 0);
  }
};
export const Offline: Story = {
  name: 'Нет сети · проверка и отправка недоступны',
  parameters: { songframe: sendRequestOptions({ offline: true }) },
  play: async (context) => {
    const dialog = await dialogOf(context);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: labels.refresh })).toBeDisabled();
    await counts(context, 0, 0);
  }
};
export const Busy: Story = {
  name: 'Другая операция выполняется · отправка заблокирована',
  args: { busy: true },
  play: async (context) => {
    const dialog = await dialogOf(context);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: labels.refresh })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: commonTexts.cancel })).toBeEnabled();
    await counts(context, 1, 0);
  }
};
export const SubmitFailure: Story = {
  tags: ['ci'],
  name: 'Ошибка отправки · новая оценка и новое согласие для повтора',
  parameters: { songframe: sendRequestOptions({ quote: 'unknown', failSubmitOnce: true }) },
  play: async (context) => {
    const dialog = await ready(context);
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await expect(await dialog.findByText(/Не удалось отправить запрос\. Проверьте состояние пакета\./)).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.queryByRole('button', { name: labels.agree })).not.toBeInTheDocument();
    await counts(context, 1, 1);
    await userEvent.click(dialog.getByRole('button', { name: labels.refresh }));
    await waitFor(() => expect(dialog.getByRole('button', { name: labels.agree })).toBeEnabled());
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await closed(context);
    await counts(context, 2, 2);
    await expect(screenOf(context).getByText(productionTexts.useProductionPage.requestStarted({ shot: 'M02' }))).toBeInTheDocument();
  }
};
export const SubmitPending: Story = {
  name: 'Отправка выполняется · повтор и закрытие недоступны',
  parameters: { songframe: sendRequestOptions({ submitPending: true }) },
  play: async (context) => {
    const dialog = await ready(context);
    await userEvent.dblClick(dialog.getByRole('button', { name: labels.confirm }));
    await counts(context, 1, 1);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: labels.refresh })).toBeDisabled();
    await expect(dialog.getByRole('button', { name: commonTexts.cancel })).toBeDisabled();
    await expectImplicitCloseBlocked(screenOf(context).getByRole('dialog'));
    await counts(context, 1, 1);
  }
};
export const CancelAndReopen: Story = {
  name: 'Escape и фон сохраняют согласие · явная отмена сбрасывает его',
  tags: ['ci'],
  parameters: { songframe: sendRequestOptions({ quote: 'unknown' }) },
  play: async (context) => {
    let dialog = await ready(context);
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    // После согласия кнопка выключается и браузер снимает с неё фокус; проверяем Escape внутри модального окна.
    await expectImplicitCloseBlocked(screenOf(context).getByRole('dialog'));
    await expect(dialog.getByText(labels.agreed)).toBeInTheDocument();
    await counts(context, 1, 0);
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await closed(context);
    await counts(context, 1, 0);
    await userEvent.click(screenOf(context).getByRole('button', { name: 'Открыть подтверждение' }));
    dialog = await ready(context);
    await expect(dialog.getByRole('button', { name: labels.agree })).toBeEnabled();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await counts(context, 2, 0);
  }
};
export const ImageReferences: Story = {
  tags: ['ci'],
  name: 'Запрос опоры · повтор файла, недоступная картинка и число вариантов',
  parameters: { songframe: sendRequestOptions({ inputs: 'references' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(await dialog.findByText(labels.imageUnavailable)).toBeVisible();
    await expect(dialog.getByText('Референс (Изображение 2): inputs/missing.png')).toBeVisible();
    const first = 'Референс (Изображение 1)';
    const third = 'Референс (Изображение 3)';
    await expect(dialog.getAllByRole('img').map((image) => image.getAttribute('alt'))).toEqual([first, third]);
    await expect(dialog.getByRole('rowheader', { name: mediaParameterLabel(TEST_PROVIDER, 'imageCount') })).toBeVisible();
    await expect(dialog.getByRole('cell', { name: '3' })).toBeVisible();
    const thumbnail = dialog.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: third }) });
    await userEvent.click(thumbnail);
    const gallery = await screenOf(context).findByRole('dialog', { name: /Изображение 3/ });
    // Диалог появляется до загрузки изображения и расчёта масштаба.
    await waitFor(() => expect(within(gallery).getByRole('img', { name: third })).toBeVisible());
    await waitFor(() => expect(within(gallery).getByRole('slider', { name: componentsTexts.imageZoom.label })).toBeEnabled());
    await userEvent.keyboard('{ArrowLeft}');
    await waitFor(() => expect(within(gallery).getByRole('img', { name: first })).toBeVisible());
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(gallery).not.toBeInTheDocument());
    await expect(thumbnail).toHaveFocus();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeVisible();
    await counts(context, 1, 0);
  }
};

/** После перестановки сохраняются роли, но в каждой позиции теперь другой файл. */
async function checkFrames(dialog: ReturnType<typeof within>, files: string[]) {
  const images = dialog.getAllByRole('img') as HTMLImageElement[];
  await expect(images.map((image) => image.alt)).toEqual(['Первый кадр', 'Последний кадр']);
  await waitFor(() => expect(images.every((image) => image.naturalWidth > 0)).toBe(true));
  await expect(images.map((image) => new URL(image.src).pathname.split('/').pop())).toEqual(files);
}

export const ChangedRequest: Story = {
  tags: ['ci'],
  name: 'Новая версия запроса · кадры меняются местами, промпт и согласие обновляются',
  parameters: { songframe: sendRequestOptions({ quote: 'unknown', inputs: 'frames' }) },
  play: async (context) => {
    let dialog = await ready(context);
    await checkFrames(dialog, ['story-frame-a.png', 'story-frame-b.png']);
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await closed(context);
    await userEvent.click(screenOf(context).getByRole('button', { name: 'Открыть изменённый запрос' }));
    dialog = await ready(context);
    await checkFrames(dialog, ['story-frame-b.png', 'story-frame-a.png']);
    const literal = dialog.getByText('Камера [отъезжает](от ворот). - Оставить вывеску **как есть**.');
    await expect(literal.textContent).toBe('Камера [отъезжает](от ворот).\n- Оставить вывеску **как есть**.');
    await expect(dialog.getByText(labels.hash({ sha256: 'f'.repeat(64) }))).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.agree })).toBeEnabled();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await counts(context, 2, 0);
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await counts(context, 2, 0);
    await userEvent.click(dialog.getByRole('button', { name: labels.confirm }));
    await closed(context);
    await counts(context, 2, 1);
    const current = [DELIVERY_PROJECT, deliveryPackage('video', 'prepared').dir, 'f'.repeat(64), 'e'.repeat(64)];
    await expect(window.api.production.quote).toHaveBeenLastCalledWith(...current);
    await expect(window.api.production.submit).toHaveBeenCalledWith(...current, 'send-story-quote-2', 'send-story-quote-2');
  }
};

export const SheetRequest: Story = {
  name: 'По листу · при неизвестной цене показываем копию запроса и его назначение панелей',
  parameters: { songframe: sendRequestOptions({ inputs: 'sheet', quote: 'unknown' }) },
  play: async (context) => {
    const dialog = await ready(context);
    await expect(dialog.getByText('Панно слева задаёт фон.')).toBeVisible();
    await expect(dialog.queryByText('Черновик описания в попытке')).not.toBeInTheDocument();
    await expect(dialog.getByRole('img')).toHaveAttribute('src', expect.stringContaining('story-frame-a.png'));
    await expect(dialog.getByText(productionTexts.sheet.duration(8, 5), { exact: false })).toBeVisible();
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.agree }));
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeEnabled();
    await userEvent.click(dialog.getByRole('button', { name: labels.refresh }));
    await counts(context, 2, 0);
    await expect(dialog.getByRole('button', { name: labels.confirm })).toBeDisabled();
  }
};
