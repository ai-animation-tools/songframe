/** Продолжение существующей попытки и ручное выяснение исхода никогда не выполняют новую платную отправку. */
import { testProviderInfo } from '@shared/testing/media-provider';
import { OFFLINE_MESSAGE } from '../../../network';
import { withoutSubmission } from '../../../testing/productionPlay';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { productionTexts } from '@shared/texts/production';
import { RECEIVE_ERROR, receivingPackage, resultStoryOptions, ResumeStory } from '../../../testing/resultStories';

const meta = {
  ...withoutSubmission,
  title: 'Производство/Пакет/Получение результата',
  component: ResumeStory,
  // Подтверждение и галерея управляют фокусом: взаимодействия выполняются только в Canvas.
  tags: ['!autodocs'],
  parameters: { controls: { disable: true }, songframe: resultStoryOptions({ pkg: receivingPackage() }) }
} satisfies Meta<typeof ResumeStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ExistingId: Story = {
  name: 'Сохранённый ID · продолжение без новой отправки',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    // Строка получения называет модель запроса, а не служебную команду провайдера.
    await expect(canvas.getByText(`${productionTexts.packageResume.receivingVideo}`, { exact: false })).toHaveTextContent('Демонстрационная модель');
    await expect(canvas.getByText(`${productionTexts.packageResume.receivingVideo}`, { exact: false })).not.toHaveTextContent('image_to_video');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.resume })).toBeDisabled();
    await canvas.findByText('Получение продолжено по ID: demo-video-01');
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: demo-video-01'));
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('получение: 1;');
    await expect(canvas.getByText('Принять полученный результат?')).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.resume })).toBeEnabled();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('получение: 0;');
  }
};

export const FailureRetry: Story = {
  name: 'Ошибка получения · повтор с тем же ID',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('download_failed'), failFirst: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await canvas.findByText(RECEIVE_ERROR);
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: download_failed; ID: demo-video-01');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: demo-video-01'));
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('получение: 2;');
    await expect(canvas.queryByText(RECEIVE_ERROR)).not.toBeInTheDocument();
  }
};

export const PartialDownload: Story = {
  name: 'Часть оригиналов получена · сохранить при продолжении',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('download_pending', { partial: true }), failFirst: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(productionTexts.packageResume.saved(1))).toBeInTheDocument();
    const original = canvasElement.querySelector('video');
    await expect(original).toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: productionTexts.verdictLabels.accept })).not.toBeInTheDocument();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('оригиналов: 1;');
    // Тот же файл оригинала; метка ?v= — токен результата, он меняется с составом полученных оригиналов.
    const file = (): string | undefined => canvasElement.querySelector('video')?.getAttribute('src')?.split('?')[0];
    const source = file();
    await expect(source).toBeTruthy();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await canvas.findByText(RECEIVE_ERROR);
    await expect(file()).toBe(source);
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: download_pending');
    await expect(canvas.queryByRole('button', { name: productionTexts.verdictLabels.accept })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded'));
    await expect(file()).toBe(source);
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('оригиналов: 2;');
    await expect(canvas.getByText('Принять полученный результат?')).toBeInTheDocument();
  }
};

export const ImageExistingId: Story = {
  name: 'Изображение по сохранённому ID · кандидат требует отдельного выбора',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('outputs_pending', { kind: 'image' }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(productionTexts.packageResume.receivingImage({ frameId: 'K02' }), { exact: false })).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await canvas.findByRole('button', { name: productionTexts.packageResult.select });
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: demo-image-01');
    await expect(canvas.getByText('Опора K02: кандидат не выбран; утверждена: false.')).toBeInTheDocument();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор кандидата: 0;');
  }
};

export const UnknownAttach: Story = {
  args: { providerAvailable: false },
  name: 'Неизвестный исход без ID · файл из истории сервиса',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('submission_unknown', { unknown: true }) }, true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResume.resume })).not.toBeInTheDocument();
    // Ручной результат доступен без сети: файл уже скачан пользователем из истории сервиса.
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.upload }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: нет; ручной результат: true'));
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор файлов: 1;');
    await expect(canvasElement.querySelector('video')).toBeInTheDocument();
  }
};

export const RegionalHistory: Story = {
  name: 'Kling · история исходного подключения China Mainland без номера заказа',
  tags: ['ci'],
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('submission_unknown', { unknown: true, provider: 'kling-cn' }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const open = spyOn(window.api.shell, 'openExternal').mockResolvedValue(undefined);
    const history = canvas.getByRole('link', { name: /klingai\.com/ });
    await expect(history).toHaveAttribute('href', 'https://klingai.com/');
    history.focus();
    await userEvent.keyboard('{Enter}');
    await expect(open).toHaveBeenCalledWith('https://klingai.com/');
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.upload })).toBeEnabled();
    await expect(canvas.queryByRole('button', { name: productionTexts.packageRequest.send })).not.toBeInTheDocument();
  }
};

export const CancelFilePicker: Story = {
  name: 'Ручной выбор отменён · попытка не меняется',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('submitting', { unknown: true }), cancelPicker: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.upload }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор файлов: 1;'));
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: submitting; ID: нет; ручной результат: false; оригиналов: 0');
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.notCreated })).toBeEnabled();
  }
};

export const NotCreated: Story = {
  name: 'Задание не создано · отмена, подтверждение и новый вопрос',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('submission_unknown', { unknown: true }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.notCreated }));
    let dialog = await screen.findByRole('dialog');
    await expect(within(dialog).getByRole('alert')).toHaveTextContent(productionTexts.packageResume.duplicateWarning);
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(within(dialog).getByRole('alert')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: submission_unknown');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.notCreated }));
    dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await userEvent.click(within(dialog).getByRole('button', { name: productionTexts.packageResume.notCreatedConfirm }));
    await canvas.findByText(/Требуются новая оценка стоимости и отдельное подтверждение отправки/);
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: prepared; ID: нет');
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.notCreated })).toBeEnabled();
  }
};

export const PartialHistory: Story = {
  name: 'Частичный заказ опоры · отдельное подтверждение и повтор прерванного копирования',
  tags: ['ci'],
  parameters: {
    songframe: resultStoryOptions(
      {
        pkg: (() => {
          const pkg = receivingPackage('submission_unknown', { unknown: true, kind: 'image' });
          return { ...pkg, request: { ...pkg.request!, outputs: 3, attachPending: true } };
        })()
      },
      true
    )
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const labels = productionTexts.packageResume;
    await expect(canvas.getByText(labels.interrupted)).toBeVisible();
    await expect(canvas.queryByRole('button', { name: labels.notCreated })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: labels.upload }));
    await screen.findByRole('dialog', { name: labels.partialTitle });
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: submission_unknown');
    await userEvent.click(canvas.getByRole('button', { name: labels.upload }));
    await userEvent.click(await screen.findByRole('button', { name: labels.partialConfirm }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded'));
  }
};

export const DownloadInterrupted: Story = {
  args: { providerAvailable: false },
  name: 'Без входа · скачанный заказ с номером ждёт приёмки',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('downloaded') }, true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const resume = canvas.getByRole('button', { name: productionTexts.packageResume.resume });
    await expect(resume).toBeEnabled();
    await userEvent.click(resume);
    await canvas.findByText('Принять полученный результат?');
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: demo-video-01; ручной результат: false; оригиналов: 1');
  }
};

export const ManualInterrupted: Story = {
  args: { providerAvailable: false },
  name: 'Ручной оригинал уже сохранён · восстановить вопрос после прерывания',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('downloaded', { manual: true }) }, true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResume.upload })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.resume }));
    await waitFor(() => expect(canvas.queryByRole('button', { name: productionTexts.packageResume.resume })).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: downloaded; ID: нет; ручной результат: true; оригиналов: 1');
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор файлов: 0;');
  }
};

export const Busy: Story = {
  name: 'Занято · ручные решения заблокированы',
  args: { busy: true },
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage('submission_unknown', { unknown: true }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.upload })).toBeDisabled();
    await expect(canvas.getByRole('button', { name: productionTexts.packageResume.notCreated })).toBeDisabled();
  }
};

export const Offline: Story = {
  name: 'Без сети · получение по ID недоступно',
  parameters: { songframe: resultStoryOptions({ pkg: receivingPackage() }, true) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const button = canvas.getByRole('button', { name: productionTexts.packageResume.resume });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', expect.stringContaining(OFFLINE_MESSAGE));
  }
};

export const ProviderUnavailable: Story = {
  name: 'Программа провайдера отсутствует · причина блокировки',
  args: { providerAvailable: false },
  play: async ({ canvasElement }) => {
    const button = within(canvasElement).getByRole('button', { name: productionTexts.packageResume.resume });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', expect.stringContaining(productionTexts.packageResume.providerMissing({ title: testProviderInfo.title })));
  }
};

/** Уже записанное решение продолжает только возврат: загрузка и подтверждение отсутствия не повторяются. */
export const ResetInterrupted: Story = {
  name: 'Возврат к запросу прерван · завершение без новой отправки',
  parameters: {
    songframe: resultStoryOptions(
      {
        pkg: {
          ...receivingPackage('prepared', { unknown: true }),
          request: { ...receivingPackage('prepared', { unknown: true }).request!, notCreatedRecovery: true }
        }
      },
      true
    )
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResume.upload })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResume.finishReset }));
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResume.finishReset })).not.toBeInTheDocument();
  }
};
