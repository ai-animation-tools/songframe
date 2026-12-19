/** Просмотр оригиналов, отдельный выбор кандидата и приёмка используют рабочие блоки и локальную модель API. */
import { DELIVERY_PROJECT, DELIVERY_RESULT_TOKEN } from '../../../testing/deliveryStories';
import { commonTexts } from '@shared/texts/common';
import { withoutSubmission } from '../../../testing/productionPlay';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { productionTexts } from '@shared/texts/production';
import { componentsTexts } from '@shared/texts/components';
import { receivedPackage, RESULT_ERROR, resultStoryOptions, ResultStory } from '../../../testing/resultStories';

/** Масштаб открытого просмотра (data-zoom-value), проценты: 100 — 1:1. */
const zoomOf = (dialog: HTMLElement): string | null => dialog.querySelector('[data-zoom-value]')?.getAttribute('data-zoom-value') ?? null;
const zoomViewport = (dialog: HTMLElement): HTMLElement => dialog.querySelector<HTMLElement>('[data-zoom-viewport]')!;

const summaryName = (index: number) =>
  componentsTexts.gallery.openLarge({
    label: productionTexts.packageResult.summaryLabel({ filename: `story-image.png?summary=${index}` })
  });
const meta = {
  ...withoutSubmission,
  title: 'Производство/Пакет/Полученный результат',
  component: ResultStory,
  // Последовательности галереи и подтверждения переводят фокус и предназначены для Canvas.
  tags: ['!autodocs'],
  parameters: { controls: { disable: true }, songframe: resultStoryOptions() }
} satisfies Meta<typeof ResultStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const VideoPreview: Story = {
  name: 'Видео получено полностью · просмотр и создание сводки',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const video = canvasElement.querySelector('video');
    await expect(video).toBeInTheDocument();
    await waitFor(() => expect(video?.duration).toBe(8));
    await video?.play();
    await waitFor(() => expect(video?.paused).toBe(false));
    video?.pause();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResult.createSummary }));
    await canvas.findByRole('button', { name: summaryName(1) });
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResult.createSummary })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept })).toBeEnabled();
  }
};

export const SummaryGallery: Story = {
  name: 'Техническая сводка · галерея, клавиатура и повторное открытие',
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('video', { previews: true }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: summaryName(1) }));
    let dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(within(dialog).getByRole('button', { name: componentsTexts.gallery.previousImage })).toBeDisabled();
    await userEvent.keyboard('{ArrowRight}');
    await expect(within(dialog).getByRole('img')).toHaveAttribute('src', expect.stringContaining('summary=2'));
    // Двойной щелчок — 1:1 (сброс при закрытии проверяет история просмотра изображений).
    await userEvent.dblClick(zoomViewport(dialog));
    await expect(zoomOf(dialog)).toBe('100');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: summaryName(1) }));
    dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(within(dialog).getByRole('img')).toHaveAttribute('src', expect.stringContaining('summary=1'));
    await expect(within(dialog).getByRole('slider')).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.close }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  }
};

export const RetryVideo: Story = {
  tags: ['ci'],
  name: 'Повтор результата · подготовка запроса без отправки',
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('video', { question: true }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.retry }));
    const dialog = await screen.findByRole('dialog');
    await expect(dialog).toHaveTextContent(productionTexts.regenerateDialog.fromResult({ attempt: productionTexts.planPath.attempt({ number: '1' }) }));
    await userEvent.click(within(dialog).getByRole('button', { name: productionTexts.regenerateDialog.confirm }));
    await waitFor(() => expect(canvas.getByTestId('delivery-state')).toHaveTextContent('Статус: prepared; ID: нет'));
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
  }
};

export const AcceptVideo: Story = {
  name: 'Принять видео · отмена и отдельное подтверждение участка',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept }));
    let dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(
      within(dialog).getByText(
        productionTexts.acceptResultDialog.durationMismatch({ original: { frames: 240, seconds: '8' }, window: { frames: 150, seconds: '5' } })
      )
    ).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept }));
    dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await userEvent.click(within(dialog).getByRole('button', { name: productionTexts.acceptResultDialog.accept }));
    await canvas.findByText(/Результат принят в assets\/shots\/M02/);
    await expect(canvas.queryByRole('button', { name: productionTexts.verdictLabels.accept })).not.toBeInTheDocument();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 1.');
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await expect(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept })).toBeEnabled();
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  }
};

export const ZeroSectionRetry: Story = {
  tags: ['ci'],
  name: 'Нулевой участок · ошибка без приёмки и повтор с исходным результатом',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const original = canvasElement.querySelector('video')?.getAttribute('src');
    const accept = spyOn(window.api.production, 'accept');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept }));
    let dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    const end = within(dialog).getByRole('spinbutton', { name: productionTexts.acceptResultDialog.cutEnd });
    await userEvent.clear(end);
    await userEvent.type(end, '0');
    // Нулевой участок останавливается в форме, до вызова приёмки.
    await expect(within(dialog).getByTestId('accept-cut-result')).toHaveTextContent(productionTexts.acceptResultDialog.cutResultInvalid);
    await expect(within(dialog).getByRole('button', { name: productionTexts.acceptResultDialog.accept })).toBeDisabled();
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
    await expect(canvasElement.querySelector('video')).toHaveAttribute('src', original);
    await expect(canvas.queryByText(/Результат принят в assets/)).not.toBeInTheDocument();
    await expect(accept).not.toHaveBeenCalled();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept }));
    dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(within(dialog).getByRole('spinbutton', { name: productionTexts.acceptResultDialog.cutEnd })).toHaveValue(150);
    await userEvent.click(within(dialog).getByRole('button', { name: productionTexts.acceptResultDialog.accept }));
    await canvas.findByText(/Результат принят в assets\/shots\/M02/);
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 1.');
    // Результат задания может появиться до завершения перехода MUI при закрытии диалога.
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(accept).toHaveBeenCalledTimes(1);
  }
};

export const Review: Story = {
  name: 'Монтажная проба · переход с оригиналом, вопрос о результате сохраняется',
  args: { showDecision: true },
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('video', { question: true }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.review }));
    const route = await canvas.findByText(/Открыт маршрут: \/project\/montage/);
    await expect(route).toHaveTextContent('shots=M01,M02,M03');
    await expect(route).toHaveTextContent('source=M02%3Aplan%2Fbatches%2FM02-video-attempt-01');
    await expect(route).toHaveTextContent('Вопрос о результате сохранён');
    await expect(canvas.getByText('Принять полученный результат?')).toBeInTheDocument();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
  }
};

export const FullScreen: Story = {
  name: 'Оригинал · «На весь экран» открывает просмотр приложения с той же позиции',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const video = canvasElement.querySelector('video');
    await expect(video).toHaveAttribute('controls');
    await waitFor(() => expect(video?.duration).toBe(8));
    if (video) video.currentTime = 3;
    await waitFor(() => expect(video?.currentTime).toBe(3));
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.videoPlayer.fullscreen }));
    const dialog = await screen.findByRole('dialog');
    const full = dialog.querySelector('video');
    await expect(full).toHaveAttribute('src', video?.getAttribute('src'));
    await waitFor(() => expect(full?.currentTime).toBe(3));
    if (full) full.currentTime = 5;
    await waitFor(() => expect(full?.currentTime).toBe(5));
    await userEvent.click(within(dialog).getByRole('button', { name: componentsTexts.videoFullscreen.exit }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => expect(video?.currentTime).toBe(5));
    // Удерживаем обработчик метаданных второго открытия, чтобы проверить именно ранний Escape.
    const document = canvasElement.ownerDocument;
    const holdMetadata = (event: Event): void => {
      if ((event.target as Element).closest('[role="dialog"]')) event.stopPropagation();
    };
    document.addEventListener('loadedmetadata', holdMetadata, true);
    try {
      if (video) {
        video.volume = 0.7;
        video.muted = true;
      }
      await userEvent.click(canvas.getByRole('button', { name: componentsTexts.videoPlayer.fullscreen }));
      await screen.findByRole('dialog');
      await userEvent.keyboard('{Escape}');
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
      await expect(video).toMatchObject({ currentTime: 5, volume: 0.7, muted: true, paused: true });
    } finally {
      document.removeEventListener('loadedmetadata', holdMetadata, true);
    }
  }
};

export const ChooseImage: Story = {
  name: 'Изображения · галерея и выбор кандидата без утверждения опоры',
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('image') }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      canvas.getByRole('button', {
        name: componentsTexts.gallery.openLarge({ label: productionTexts.packageResult.candidateLabel({ frame: 'K02 · ', variant: 2 }) })
      })
    );
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(within(dialog).getByRole('img')).toHaveAttribute('src', expect.stringContaining('variant=2'));
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const select = spyOn(window.api.production, 'selectImage');
    await userEvent.click(canvas.getAllByRole('button', { name: productionTexts.packageResult.select })[1]);
    await canvas.findByText('Утвердить опору K02?');
    await expect(select).toHaveBeenCalledTimes(1);
    await expect(select).toHaveBeenCalledWith(DELIVERY_PROJECT, receivedPackage('image').dir, 1, DELIVERY_RESULT_TOKEN);
    await expect(canvas.getByText('Опора K02: кандидат выбран; утверждена: false.')).toBeInTheDocument();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор кандидата: 1;');
    await expect(canvas.getAllByRole('button', { name: productionTexts.packageResult.select })[0]).toBeDisabled();
    await expect(canvas.getByRole('button', { name: productionTexts.packageDecision.approve({ frame: 'K02' }) })).toBeEnabled();
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await expect(canvas.getByText('Опора K02: кандидат не выбран; утверждена: false.')).toBeInTheDocument();
    await expect(canvas.getAllByRole('button', { name: productionTexts.packageResult.select })[1]).toBeEnabled();
  }
};

export const MissingImageToken: Story = {
  name: 'Изображения без resultToken · выбор заблокирован',
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('image', { token: false }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    for (const button of canvas.getAllByRole('button', { name: productionTexts.packageResult.select })) {
      await expect(button).toBeDisabled();
      await expect(button).toHaveAttribute('title', expect.stringContaining(productionTexts.packageResult.resultUnconfirmed));
    }
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('выбор кандидата: 0');
  }
};

export const MissingVideoToken: Story = {
  name: 'Видео без resultToken · подтверждение приёмки заблокировано',
  parameters: { songframe: resultStoryOptions({ pkg: receivedPackage('video', { token: false }) }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept }));
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(dialog).toBeVisible());
    const button = within(dialog).getByRole('button', { name: productionTexts.acceptResultDialog.accept });
    await expect(button).toBeDisabled();
    await expect(button).toHaveAttribute('title', expect.stringContaining(productionTexts.acceptResultDialog.resultUnconfirmed));
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('delivery-state')).toHaveTextContent('приёмка: 0.');
  }
};

export const Busy: Story = {
  name: 'Занято · просмотр доступен, приёмка и запись заблокированы',
  args: { busy: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvasElement.querySelector('video')).toHaveAttribute('controls');
    for (const name of [productionTexts.verdictLabels.accept, productionTexts.packageResult.createSummary]) {
      await expect(canvas.getByRole('button', { name })).toBeDisabled();
    }
  }
};

export const SummaryFailureRetry: Story = {
  name: 'Ошибка создания сводки · оригинал сохраняется для повтора',
  parameters: { songframe: resultStoryOptions({ failFirst: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const original = canvasElement.querySelector('video')?.getAttribute('src');
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResult.createSummary }));
    await canvas.findByText(RESULT_ERROR);
    await expect(canvasElement.querySelector('video')).toHaveAttribute('src', original);
    await expect(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept })).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: productionTexts.packageResult.createSummary }));
    await canvas.findByRole('button', { name: summaryName(1) });
    await expect(canvas.queryByText(RESULT_ERROR)).not.toBeInTheDocument();
  }
};

export const SummaryJob: Story = {
  name: 'Техническая сводка · задание блокирует действия до готовых изображений',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const summary = canvas.getByRole('button', { name: productionTexts.packageResult.createSummary });
    await expect(summary).toBeEnabled();
    await userEvent.click(summary);
    // Сводка — задание contact_sheet: пока оно идёт, повтор и приёмка ждут его завершения.
    await waitFor(() => expect(canvas.getByRole('button', { name: productionTexts.packageResult.createSummary })).toBeDisabled());
    await expect(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept })).toBeDisabled();
    await canvas.findByRole('button', { name: summaryName(2) });
    await expect(canvas.getByRole('button', { name: summaryName(1) })).toBeVisible();
    await expect(canvas.queryByRole('button', { name: productionTexts.packageResult.createSummary })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: productionTexts.verdictLabels.accept })).toBeEnabled();
  }
};
