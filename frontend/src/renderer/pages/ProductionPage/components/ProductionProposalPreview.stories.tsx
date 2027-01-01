/** Предложения четырёх этапов и сохранение после явного решения пользователя. */
import { withoutSubmission } from '../../../testing/productionPlay';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import { productionTexts } from '@shared/texts/production';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { ProductionProposal } from '@shared/production-workflow';
import { ProposalPreviewStory } from '../../../testing/proposalPreviewStories';
import { storyAccess } from '../../../testing/commonStories';
import { WORKFLOW_STORY_DESCRIPTION, workflowProposal } from '../../../testing/productionWorkflowStories';

const labels = productionTexts.productionProposalPreview;
const dialogLabels = productionTexts.productionProposalDialog;

/** Масштаб открытого просмотра (data-zoom-value), проценты: 100 — 1:1. */
const zoomOf = (dialog: HTMLElement): string | null => dialog.querySelector('[data-zoom-value]')?.getAttribute('data-zoom-value') ?? null;
const zoomViewport = (dialog: HTMLElement): HTMLElement => dialog.querySelector<HTMLElement>('[data-zoom-viewport]')!;

const meta = {
  ...withoutSubmission,
  title: 'Производство/Подготовка/Предложение и сравнение',
  component: ProposalPreviewStory,
  // Подтверждения и галерея переводят фокус: взаимодействия выполняются в отдельном Canvas.
  tags: ['!autodocs'],
  parameters: { controls: { disable: true } },
  render: (args) => <ProposalPreviewStory key={JSON.stringify(args)} {...args} />
} satisfies Meta<typeof ProposalPreviewStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const SheetDuration: Story = {
  name: 'По листу · длительность в предложении агента учитывает переход',
  tags: ['ci'],
  args: {
    sheet: { path: '/mock/story-frame-a.png', notes: '' },
    initialProposal: workflowProposal('description', {
      after: { schemaVersion: 1, stage: 'description', description: WORKFLOW_STORY_DESCRIPTION, requestSeconds: 6 }
    })
  },
  play: async ({ canvasElement }) => {
    await expect(within(canvasElement).getByText('7 с')).toBeVisible();
  }
};

export const Description: Story = {
  name: 'Описание · принятие записывает сразу · отклонение подтверждается и убирает',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    const saved = canvas.getByTestId('saved-materials');
    await expect(saved).toHaveTextContent('Герой стоит перед воротами.');
    // Сравнение и есть просмотр перед решением: «Принять» применяет без второго подтверждения.
    await userEvent.click(canvas.getByRole('button', { name: labels.apply }));
    await expect(body.queryByRole('dialog')).not.toBeInTheDocument();
    await waitFor(() => expect(saved).toHaveTextContent(WORKFLOW_STORY_DESCRIPTION));
    await expect(canvas.queryByRole('button', { name: labels.apply })).not.toBeInTheDocument();
    await expect(canvas.getByText('Согласование в этой модели не выполнялось.')).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await userEvent.click(canvas.getByRole('button', { name: labels.discard }));
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeEnabled();
    await userEvent.click(canvas.getByRole('button', { name: labels.discard }));
    await userEvent.click(within(body.getByRole('dialog')).getByRole('button', { name: labels.discardConfirm }));
    await waitFor(() => expect(canvas.getByText('Предложения нет.')).toBeInTheDocument());
    await expect(saved).toHaveTextContent('Герой стоит перед воротами.');
  }
};
export const FirstDescription: Story = {
  name: 'Первое описание · сохранённых материалов ещё нет',
  args: { initialProposal: workflowProposal('description', { before: '' }) }
};
export const DescriptionFrameCopy: Story = {
  name: 'Описание с копией опоры · вместо промпта пояснение',
  tags: ['ci'],
  args: {
    initialProposal: (() => {
      const proposal = workflowProposal('description');
      if (proposal.after?.stage !== 'description') return proposal;
      const [first, last] = proposal.after.keyframes ?? [];
      const keyframes = [
        first,
        { ...last, id: 'K02', role: 'middle' as const, timeSeconds: 6 },
        { id: 'K03', role: 'last' as const, timeSeconds: 8, prompt: '', referencePaths: [], copyOf: 'K02' }
      ];
      return { ...proposal, after: { ...proposal.after, keyframes } };
    })()
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(labels.copyOf({ source: 'K02' }))).toBeVisible();
  }
};
export const DescriptionShotFrameCopy: Story = {
  name: 'Описание с первой опорой из кадра другого плана · пояснение вместо промпта',
  tags: ['ci'],
  args: {
    initialProposal: (() => {
      const proposal = workflowProposal('description');
      if (proposal.after?.stage !== 'description') return proposal;
      const [first, ...rest] = proposal.after.keyframes ?? [];
      const copy = { ...first, prompt: '', referencePaths: [], copyOf: 'plan/batches/M02-attempt-01/continuity/M01-last.png' };
      return { ...proposal, after: { ...proposal.after, keyframes: [copy, ...rest] } };
    })()
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(labels.copyOfShotFrame({ shot: 'M01', position: 'last' }))).toBeVisible();
  }
};
export const DescriptionReferences: Story = {
  name: 'Описание по референсам · миниатюры: картинка места и кадр принятого плана · галерея с подписями R01, R02',
  tags: ['ci'],
  args: {
    initialProposal: (() => {
      const proposal = workflowProposal('description');
      if (proposal.after?.stage !== 'description') return proposal;
      const { keyframes: _keyframes, ...after } = proposal.after;
      // Имена файлов — из набора витрины, иначе миниатюра покажет ошибку загрузки.
      const references = [
        // R01 — кадр принятого плана: до применения у него только превью-вложение, путь в пакете ещё пуст.
        { id: 'R01', role: 'start' as const, path: 'plan/batches/M02-attempt-01/continuity/M01-last.png', preview: '/mock/attachments/story-frame-a.png' },
        {
          id: 'R02',
          role: 'place' as const,
          entity: 'garden',
          path: 'assets/locations/story-image.png',
          preview: '/mock/project/assets/locations/story-image.png'
        }
      ];
      return { ...proposal, after: { ...after, references } };
    })()
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    await expect(canvas.getByText(labels.referencesTitle({ count: 2 }))).toBeVisible();
    await expect(canvas.getByText(labels.reference({ id: 'R01', name: productionTexts.packageReferences.start, file: 'M01-last.png' }))).toBeVisible();
    await expect(
      canvas.getByText(labels.reference({ id: 'R02', name: productionTexts.packageReferences.placeOf({ name: 'garden' }), file: 'story-image.png' }))
    ).toBeVisible();
    // Картинки видны миниатюрами, а не только строками.
    await expect(canvas.getByRole('img', { name: 'R01' })).toBeVisible();
    await expect(canvas.getByRole('img', { name: 'R02' })).toBeVisible();
    // Щелчок открывает общую галерею с подписью референса и видом «Референс».
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: 'R02' }) }));
    const dialog = await body.findByRole('dialog');
    await expect(within(dialog).getByText(new RegExp(labels.referenceGalleryKind))).toBeVisible();
    await expect(within(dialog).getByText(/R02/)).toBeVisible();
    // Галерею закрываем: проверка доступности смотрит на итоговое состояние истории.
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.close }));
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
  }
};
export const DescriptionReferencesNoPreview: Story = {
  name: 'Описание по референсам · у кадра плана нет файла: вместо картинки пояснение, подпись остаётся',
  args: {
    initialProposal: (() => {
      const proposal = workflowProposal('description');
      if (proposal.after?.stage !== 'description') return proposal;
      const { keyframes: _keyframes, ...after } = proposal.after;
      const references = [
        { id: 'R01', role: 'start' as const, path: 'plan/batches/M02-attempt-01/continuity/M01-last.png' },
        {
          id: 'R02',
          role: 'place' as const,
          entity: 'garden',
          path: 'assets/locations/story-image.png',
          preview: '/mock/project/assets/locations/story-image.png'
        }
      ];
      return { ...proposal, after: { ...after, references } };
    })()
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(labels.referenceNoPreview)).toBeVisible();
    await expect(canvas.getByText(labels.reference({ id: 'R01', name: productionTexts.packageReferences.start, file: 'M01-last.png' }))).toBeVisible();
    await expect(canvas.queryByRole('img', { name: 'R01' })).not.toBeInTheDocument();
    await expect(canvas.getByRole('img', { name: 'R02' })).toBeVisible();
  }
};
export const Prompt: Story = {
  name: 'Видеопромпт · сравнение текстов',
  args: { initialProposal: workflowProposal('prompt') }
};
/** Видеопромпт на языке провайдера с русским переводом. */
const translatedPrompt = (): ProductionProposal =>
  workflowProposal('prompt', {
    after: {
      schemaVersion: 1,
      stage: 'prompt',
      prompt: 'Camera slowly pushes in to the old gate, the window light warms up.',
      translation: 'Камера медленно приближается к старым воротам, свет в окне теплеет.'
    }
  });
export const PromptTranslation: Story = {
  tags: ['ci'],
  name: 'Видеопромпт с переводом · переключатель только для чтения, отметки отправки нет',
  args: { initialProposal: translatedPrompt(), dialog: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    const variants = productionTexts.promptVariants;
    const after = translatedPrompt().after;
    if (after?.stage !== 'prompt' || !after.translation) throw new Error('В истории нет перевода.');
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    const dialog = within(await body.findByRole('dialog'));
    const proposed = within(dialog.getByRole('region', { name: labels.proposed }));
    // По умолчанию показан оригинал; выбора отправки нет: в запрос уходит оригинал.
    await expect(proposed.getByText(after.prompt)).toBeInTheDocument();
    await expect(proposed.queryByText(variants.selected({ translation: false }))).not.toBeInTheDocument();
    // Переключатель меняет только показанный текст, отметки «К отправке» не появляется.
    await userEvent.click(proposed.getByRole('button', { name: variants.translation }));
    await expect(proposed.getByText(after.translation)).toBeInTheDocument();
    await expect(proposed.queryByText(after.prompt)).not.toBeInTheDocument();
    await expect(proposed.queryByText(variants.selected({ translation: true }))).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: labels.apply }));
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
  }
};
export const PromptTranslationPreview: Story = {
  name: 'Видеопромпт с переводом · превью без отметки отправки',
  args: { initialProposal: translatedPrompt() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const variants = productionTexts.promptVariants;
    await expect(canvas.getByRole('group', { name: variants.view })).toBeInTheDocument();
    await expect(canvas.queryByText(variants.selected({ translation: false }))).not.toBeInTheDocument();
  }
};
export const FirstPrompt: Story = {
  name: 'Первый видеопромпт · пустая левая колонка',
  args: { initialProposal: workflowProposal('prompt', { before: '' }) }
};
export const Frames: Story = {
  name: 'Кандидаты опор · галерея, повторное открытие и отдельное согласование',
  args: { initialProposal: workflowProposal('frames') },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: labels.candidate({ id: 'K01' }) }) }));
    let gallery = body.getByRole('dialog');
    await expect(within(gallery).getByText(componentsTexts.gallery.position({ kind: labels.galleryKind, position: 1, total: 2 }))).toBeInTheDocument();
    await expect(within(gallery).getByRole('button', { name: componentsTexts.gallery.previousImage })).toBeDisabled();
    await userEvent.keyboard('{ArrowRight}');
    await expect(within(gallery).getByText(componentsTexts.gallery.position({ kind: labels.galleryKind, position: 2, total: 2 }))).toBeInTheDocument();
    // Двойной щелчок — 1:1, масштаб держится при листании (сброс при закрытии проверяет история просмотра изображений).
    await userEvent.dblClick(zoomViewport(gallery));
    await expect(zoomOf(gallery)).toBe('100');
    await userEvent.keyboard('{ArrowLeft}');
    await expect(zoomOf(gallery)).toBe('100');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: componentsTexts.gallery.openLarge({ label: labels.candidate({ id: 'K02' }) }) }));
    gallery = body.getByRole('dialog');
    await expect(within(gallery).getByText(componentsTexts.gallery.position({ kind: labels.galleryKind, position: 2, total: 2 }))).toBeInTheDocument();
    await expect(within(gallery).getByRole('slider')).toBeInTheDocument();
    await userEvent.click(within(gallery).getByRole('button', { name: commonTexts.close }));
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: labels.apply }));
    await waitFor(() => expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Сохранены кандидаты: K01, K02. Все требуют отдельного утверждения.'));
  }
};
export const Running: Story = {
  name: 'Агент работает · предложение ещё не получено',
  args: { initialProposal: workflowProposal('description', { status: 'running', after: null }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText('Предложение ещё не получено.')).toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: labels.apply })).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: labels.discard })).not.toBeInTheDocument();
  }
};
export const ReadyWithoutMaterials: Story = {
  name: 'Готово без материалов · применение заблокировано',
  args: { initialProposal: workflowProposal('description', { after: null }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeDisabled();
    await expect(canvas.getByRole('button', { name: labels.discard })).toBeEnabled();
  }
};
export const Stale: Story = {
  name: 'Исходные материалы изменились · предложение устарело',
  args: { initialProposal: workflowProposal('description', { stale: true }) },
  play: ReadyWithoutMaterials.play
};
export const Invalid: Story = {
  name: 'Ответ не прошёл проверку · исходный текст и причина',
  args: {
    initialProposal: workflowProposal('description', {
      status: 'invalid',
      after: null,
      agentText: '{"stage":"description","description":"Герой у ворот","requestSeconds":0}',
      message: 'Длительность должна соответствовать настройкам проекта; план опор отсутствует.'
    })
  },
  play: ReadyWithoutMaterials.play
};
export const Refused: Story = {
  name: 'Штатный отказ агента · противоречие в постановке',
  args: {
    initialProposal: workflowProposal('description', {
      status: 'invalid',
      after: null,
      refused: true,
      agentText: 'В постановке герой одновременно находится внутри машины и у ворот. Уточните его положение перед подготовкой.',
      message: 'Агент отказался готовить предложение.'
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText(labels.refusalReason)).toBeInTheDocument();
    // В отказе нечего дорабатывать: подсказка ведёт к исправлению замечания через отклонение.
    await expect(canvas.getByText(productionTexts.productionProposalPreview.refusedHint)).toBeVisible();
    await expect(canvas.queryByText(labels.validationReason)).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeDisabled();
  }
};
export const FramesModerated: Story = {
  name: 'Опоры: генератор отклонил по правилам содержания · причина в уведомлении',
  args: {
    initialProposal: workflowProposal('frames', {
      status: 'invalid',
      after: null,
      message: `${productionTexts.main.images.framesModerated({ provider: 'Codex' })} Сообщение агента: «The request was rejected by the content policy.»`
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const alert = canvas.getAllByRole('alert').find((item) => item.textContent?.includes('Переформулируйте опору нейтрально'));
    await expect(alert).toBeDefined();
    await expect(alert).toHaveTextContent('The request was rejected by the content policy.');
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeDisabled();
  }
};
export const Failed: Story = {
  name: 'Задание завершилось ошибкой · прежние материалы сохранены',
  args: {
    initialProposal: workflowProposal('prompt', { status: 'failed', after: null, message: 'Агент завершился с ошибкой. Сохранённый видеопромпт не изменён.' })
  },
  play: ReadyWithoutMaterials.play
};
export const Interrupted: Story = {
  name: 'Задание прервано · можно отклонить',
  args: { initialProposal: workflowProposal('prompt', { status: 'interrupted', after: null, message: 'Задание оборвалось при закрытии программы.' }) },
  play: ReadyWithoutMaterials.play
};
export const Cancelled: Story = {
  name: 'Подготовка остановлена пользователем · можно отклонить',
  args: { initialProposal: workflowProposal('prompt', { status: 'cancelled', after: null, message: productionTexts.main.workflow.jobCancelled }) },
  play: ReadyWithoutMaterials.play
};
export const Applied: Story = {
  name: 'Уже применено · действий предложения больше нет',
  args: { initialProposal: workflowProposal('description', { status: 'applied', before: WORKFLOW_STORY_DESCRIPTION }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByRole('button', { name: labels.apply })).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: labels.discard })).not.toBeInTheDocument();
  }
};
export const Busy: Story = {
  name: 'Попытка занята · просмотр доступен, запись заблокирована',
  args: { busy: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeDisabled();
    await expect(canvas.getByRole('button', { name: labels.discard })).toBeDisabled();
  }
};
export const SameText: Story = {
  name: 'Одинаковые тексты · применение не запрещается сравнением',
  args: {
    initialProposal: workflowProposal('prompt', { before: 'Камера неподвижна.', after: { schemaVersion: 1, stage: 'prompt', prompt: 'Камера неподвижна.' } })
  },
  play: async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole('button', { name: labels.apply })).toBeEnabled();
  }
};
export const SaveFailureRetry: Story = {
  name: 'Сбой записи · сохранённое не теряется · повтор и сброс во время записи',
  args: { failFirst: true, delay: 500 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const apply = (): Promise<void> => userEvent.click(canvas.getByRole('button', { name: labels.apply }));
    await apply();
    await waitFor(() => expect(canvas.getByText('Не удалось сохранить изменения. Материалы и предложение сохранены для повтора.')).toBeInTheDocument());
    await expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Герой стоит перед воротами.');
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeEnabled();
    await apply();
    await waitFor(() => expect(canvas.getByTestId('saved-materials')).toHaveTextContent(WORKFLOW_STORY_DESCRIPTION));
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await apply();
    await expect(canvas.getByRole('status')).toHaveTextContent('Сохраняем изменения…');
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await expect(canvas.queryByRole('status')).not.toBeInTheDocument();
    // Ждём дольше отложенной записи: отменённый таймер не должен вернуть ошибку или изменить исходные материалы.
    await new Promise((resolve) => setTimeout(resolve, 600));
    await expect(canvas.queryByText('Не удалось сохранить изменения. Материалы и предложение сохранены для повтора.')).not.toBeInTheDocument();
    await expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Герой стоит перед воротами.');
    await expect(canvas.getByRole('button', { name: labels.apply })).toBeEnabled();
  }
};

const longParagraph =
  'Герой медленно подходит к воротам, останавливается у левого столба и смотрит на освещённое окно. Сохранить цвет куртки, форму машины и направление вечернего света. ';
const longProposal: ProductionProposal = workflowProposal('description', {
  before: Array.from({ length: 20 }, (_, index) => `Сохранённый фрагмент ${index + 1}. ${longParagraph.repeat(2)}`).join('\n\n'),
  after: {
    schemaVersion: 1,
    stage: 'description',
    description: Array.from({ length: 24 }, (_, index) => `Предложенный фрагмент ${index + 1}. ${longParagraph.repeat(2)}`).join('\n\n'),
    requestSeconds: 8,
    keyframes: [
      {
        id: 'K01',
        role: 'first',
        timeSeconds: 0,
        prompt: longParagraph.repeat(4),
        referencePaths: ['source/очень длинное название папки с референсами/сохранить форму старых ворот и одежду героя/начало/story-image.png']
      },
      {
        id: 'K02',
        role: 'last',
        timeSeconds: 8,
        prompt: longParagraph.repeat(4),
        referencePaths: ['source/очень длинное название папки с референсами/сохранить форму старых ворот и одежду героя/конец/story-image.png']
      }
    ]
  }
});
export const LongDialog: Story = {
  name: 'Полный диалог · длинные тексты и пути · локальная прокрутка · ошибка и повтор',
  args: { initialProposal: longProposal, dialog: true, failFirst: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    // Длинный сохранённый текст модели прокручивается локально и тоже доступен с клавиатуры.
    await expect(canvas.getByRole('region', { name: 'Сохранённые материалы' })).toHaveAttribute('tabindex', '0');
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    let dialog = body.getByRole('dialog', { name: dialogLabels.title({ stage: productionTexts.passLabels.description }) });
    await waitFor(() => expect(within(dialog).getByRole('button', { name: dialogLabels.close })).toBeVisible());
    // Колонки прокручиваются локально и доступны с клавиатуры под своими заголовками.
    for (const name of [productionTexts.productionProposalPreview.current, productionTexts.productionProposalPreview.proposed]) {
      const column = within(dialog).getByRole('region', { name });
      await expect(column).toHaveAttribute('tabindex', '0');
      await waitFor(() => expect(column.scrollHeight).toBeGreaterThan(column.clientHeight));
    }
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    dialog = body.getByRole('dialog', { name: dialogLabels.title({ stage: productionTexts.passLabels.description }) });
    // Повторно открытый диалог становится доступным после начала появления, как и при первом открытии.
    await waitFor(() => expect(within(dialog).getByRole('button', { name: labels.apply })).toBeVisible());
    await userEvent.click(within(dialog).getByRole('button', { name: labels.apply }));
    await waitFor(() => expect(within(dialog).getByText('Не удалось сохранить изменения. Материалы и предложение сохранены для повтора.')).toBeInTheDocument());
    await expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Сохранённый фрагмент 1.');
    // Кнопка заблокирована на время записи и включается заново только после ошибки.
    await waitFor(() => expect(within(dialog).getByRole('button', { name: labels.apply })).toBeEnabled());
    await userEvent.click(within(dialog).getByRole('button', { name: labels.apply }));
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Предложенный фрагмент 1.');
    await userEvent.click(canvas.getByRole('button', { name: 'Сбросить модель' }));
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    await expect(body.getByRole('dialog', { name: dialogLabels.title({ stage: productionTexts.passLabels.description }) })).toBeInTheDocument();
    await userEvent.click(body.getByRole('button', { name: dialogLabels.close }));
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
  }
};

/** Предложенный видеопромпт длиннее предела провайдера: принять нельзя, доработка начинается с готового замечания. */
export const PromptOverLimit: Story = {
  tags: ['ci'],
  name: 'Видеопромпт сверх предела · принять нельзя, замечание о сокращении',
  args: { initialProposal: workflowProposal('prompt'), dialog: true, promptMaxChars: 40 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    const dialog = within(await body.findByRole('dialog'));
    const text = workflowProposal('prompt').after;
    const chars = Array.from(text?.stage === 'prompt' ? text.prompt : '').length;
    const over = { chars, limit: 40 };
    await expect(dialog.getByText(productionTexts.promptLimit.title)).toBeInTheDocument();
    await expect(dialog.getByRole('button', { name: labels.apply })).toBeDisabled();
    // Без перевода — один текст, без переключателя и выбора отправки.
    await expect(dialog.queryByRole('group', { name: productionTexts.promptVariants.view })).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: productionTexts.verdictLabels.revise }));
    await expect(dialog.getByRole('textbox', { name: productionTexts.productionWorkflowPanel.note })).toHaveValue(productionTexts.promptLimit.reviseNote(over));
  }
};

/** Замечание доработки введено: «Принять» недоступна, иначе предложение применится и замечание пропадёт. */
export const ReviseNoteBlocksApply: Story = {
  tags: ['ci'],
  name: 'Доработка · пока введено замечание, принять нельзя; пустое поле снимает блокировку',
  args: { initialProposal: workflowProposal('description'), dialog: true },
  // Выбранный агент нужен кнопке доработки: история проверяет её подтверждение.
  parameters: { songframe: { app: { online: true, agentProvider: 'codex', aiAccess: storyAccess } } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(document.body);
    await userEvent.click(canvas.getByRole('button', { name: dialogLabels.open }));
    const dialog = within(await body.findByRole('dialog'));
    // Кнопка с причиной недоступности обёрнута подсказкой: после смены состояния её ищут заново.
    const apply = () => dialog.getByRole('button', { name: labels.apply });
    await userEvent.click(dialog.getByRole('button', { name: productionTexts.verdictLabels.revise }));
    const note = dialog.getByRole('textbox', { name: productionTexts.productionWorkflowPanel.note });
    // Открытое пустое поле не мешает принять.
    await expect(apply()).toBeEnabled();
    await userEvent.type(note, 'Герой выходит из дома.');
    await waitFor(() => expect(apply()).toBeDisabled());
    await expect(apply()).toHaveAttribute('title', expect.stringContaining(productionTexts.packageDecision.noteFilled));
    // Доработка применяет предложение и запускает агента только после подтверждения; отказ ничего не применяет.
    await userEvent.click(dialog.getByRole('button', { name: productionTexts.productionWorkflowPanel.revise }));
    const confirmation = within(await body.findByRole('dialog', { name: labels.reviseConfirmTitle }));
    await expect(confirmation.getByText(labels.reviseConfirmDescription)).toBeVisible();
    await userEvent.click(confirmation.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(body.queryByRole('dialog', { name: labels.reviseConfirmTitle })).not.toBeInTheDocument());
    // Одни пробелы замечанием не считаются.
    await userEvent.clear(note);
    await userEvent.type(note, '   ');
    await waitFor(() => expect(apply()).toBeEnabled());
    await userEvent.clear(note);
    await expect(apply()).toBeEnabled();
    await expect(canvas.getByTestId('saved-materials')).toHaveTextContent('Герой стоит перед воротами.');
  }
};
