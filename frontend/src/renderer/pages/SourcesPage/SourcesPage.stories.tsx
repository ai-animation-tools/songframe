/** Полная страница проверяет передачу несохранённых исходников и изображений только выбранного объекта. */
import { REFERENCE_VIEW_LABELS } from '@shared/types';
import { componentsTexts } from '@shared/texts/components';
import { referenceImageTexts } from '@shared/texts/reference-images';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { deferred } from '../../testing/hookHarness';
import { expect, spyOn, userEvent, waitFor, within } from 'storybook/test';
import { sheetTexts } from '@shared/texts/sheets';
import { sourcesTexts } from '@shared/texts/sources';
import { castTexts } from '@shared/texts/cast';
import { expectDescriptionSaved, expectReferenceConfirmation } from '../../testing/referencePagePlay';
import { OPEN_CAST, OPEN_SOURCES, ReferencePagesJourney } from '../../testing/ReferencePagesJourney';
import { commonTexts } from '@shared/texts/common';
import { IMAGE_STORY_PATH, IMAGE_STORY_PROJECT, IMAGE_STORY_STYLE } from '../../testing/imageStories';
import {
  REFERENCE_PAGE_NAME,
  REFERENCE_PAGE_SAVED,
  REFERENCE_PAGE_PROFILE,
  REFERENCE_PAGE_BACK,
  REFERENCE_PAGE_NOTE,
  REFERENCE_PAGE_PROFILE_NOTE,
  REFERENCE_PAGE_DRAFT_NOTE,
  REFERENCE_PAGE_ORIGINAL_PROMPT,
  REFERENCE_PAGE_SHARED_DESCRIPTION,
  REFERENCE_PAGE_READ_ERROR,
  REFERENCE_PAGE_SAVE_ERROR,
  referencePageSnapshot,
  REFERENCE_PAGE_UPLOAD,
  REFERENCE_PAGE_DRAFT_IDEA,
  REFERENCE_PAGE_DRAFT_LYRICS,
  referencePageInspection,
  referencePageOptions
} from '../../testing/referencePageStories';
import { SourcesPage } from './SourcesPage';
import { expectImplicitCloseBlocked } from '../../testing/dialogStories';
import { SAVED_LOOKS_STORY_CHECKED_AT, savedLooksStoryCalls } from '../../testing/savedLooksStories';
import { formatDateTime } from '../../format';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { ANCHOR_HIGHLIGHT_ATTR } from '../../hooks/useAnchorTarget';

const meta = {
  title: 'Страницы/Исходники',
  component: SourcesPage,
  tags: ['!autodocs'],
  parameters: { songframe: referencePageOptions('sources') }
} satisfies Meta<typeof SourcesPage>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ScenarioIdea: Story = {
  name: 'Идея клипа · переход из сценария',
  tags: ['ci'],
  parameters: { songframe: { ...referencePageOptions('sources'), route: '/project/sources?anchor=clip-idea' } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const field = await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    const card = field.closest('[data-anchor="clip-idea"]');
    await waitFor(() => expect(card).toHaveFocus());
    await expect(card).toHaveAttribute(ANCHOR_HIGHLIGHT_ATTR);
    await userEvent.click(field);
    await expect(field).toHaveFocus();
  }
};
export const ReferenceAdviceUnderReferences: Story = {
  name: 'Рекомендации по референсам — сразу под блоком «Референсы», в его колонке',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const references = (await canvas.findByText(sourcesTexts.references)).closest('.MuiPaper-root');
    const advice = canvas.getByRole('heading', { name: castTexts.advice.title, level: 2 }).closest('.MuiAccordion-root');
    await expect(references).not.toBeNull();
    await expect(advice).not.toBeNull();
    // Одна колонка: панель — следующий соседний элемент блока референсов.
    await expect(references!.nextElementSibling).toBe(advice);
  }
};

export const ReferenceDraftContext: Story = {
  tags: ['ci'],
  name: 'Референс — черновик контекста и загруженный вид объекта',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const idea = await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.clear(idea);
    await userEvent.type(idea, REFERENCE_PAGE_DRAFT_IDEA);
    const lyrics = canvas.getByRole('textbox', { name: sourcesTexts.lyrics });
    await userEvent.clear(lyrics);
    await userEvent.type(lyrics, REFERENCE_PAGE_DRAFT_LYRICS.replaceAll('[', '[['));
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await userEvent.click(
      await canvas.findByRole('button', { name: (name) => name.startsWith(sourcesTexts.pickReferenceImages({ name: REFERENCE_PAGE_NAME })) })
    );
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    for (const label of [sourcesTexts.referenceSupports, sourcesTexts.referenceConstructor]) {
      const summary = within(dialog).getByRole('button', { name: (name) => name.startsWith(label) });
      await expect(summary).toHaveAttribute('aria-expanded', 'false');
      await userEvent.click(summary);
    }
    await expect(within(dialog).getAllByRole('img')).toHaveLength(2);
    const draft = within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt });
    await waitFor(() => {
      if (within(dialog).getByRole<HTMLInputElement>('checkbox', { name: sourcesTexts.referenceVisualStyle }).disabled)
        throw new Error('Контекст ещё читается.');
    });
    await expect(draft.value).not.toContain(IMAGE_STORY_STYLE);
    await expect(draft.value).not.toContain(REFERENCE_PAGE_NOTE);
    await expect(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceVisualStyle })).not.toBeChecked();
    await expect(draft.value).not.toContain(REFERENCE_PAGE_DRAFT_IDEA);
    await expect(draft.value).not.toContain(REFERENCE_PAGE_DRAFT_LYRICS);
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceIdea }));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceLyrics }));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceVisualStyle }));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label: REFERENCE_VIEW_LABELS.front }) }));
    await waitFor(() => expect(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const prompt = await expectReferenceConfirmation(confirmation);
    await expect(prompt).toContain(REFERENCE_PAGE_DRAFT_IDEA);
    await expect(prompt).toContain(REFERENCE_PAGE_DRAFT_LYRICS);
    await expect(prompt).toContain(IMAGE_STORY_STYLE);
    await expect(referencePageInspection().creates[0].input).toMatchObject({
      images: [{ path: REFERENCE_PAGE_UPLOAD, label: REFERENCE_VIEW_LABELS.other }]
    });
    await expect(referencePageInspection().contexts).toEqual([
      {
        project: IMAGE_STORY_PROJECT,
        drafts: { idea: REFERENCE_PAGE_DRAFT_IDEA, lyrics: REFERENCE_PAGE_DRAFT_LYRICS }
      }
    ]);
    await expect(within(confirmation).getAllByRole('img')).toHaveLength(1);
    await expect(referencePageInspection().generations).toBe(0);
    await userEvent.click(within(confirmation).getByRole('button', { name: commonTexts.cancel }));
    const returned = await screen.findByRole('textbox', { name: sourcesTexts.referenceImagePrompt });
    await expect(returned).not.toHaveAttribute('readonly');
    await expect(returned).toHaveValue(prompt);
    await expect(referencePageInspection().generations).toBe(0);
    await expect(referencePageSnapshot().sourceSaves).toBe(0);
  }
};

export const SharedAppearanceRoundTrip: Story = {
  tags: ['ci'],
  name: 'Общее описание — исходники → кастинг → исходники и очистка',
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    let description = canvas.getByRole('textbox', { name: sourcesTexts.entityDescription });
    await expect(description).toHaveAccessibleDescription(sourcesTexts.entityDescriptionHint);
    await userEvent.clear(description);
    await userEvent.type(description, REFERENCE_PAGE_SHARED_DESCRIPTION);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().manifest.references[0].description).toBe(REFERENCE_PAGE_SHARED_DESCRIPTION));
    await expect(await screen.findByText(sourcesTexts.saved)).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: OPEN_CAST }));
    description = await canvas.findByRole('textbox', { name: castTexts.appearance });
    await expect(description).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
    await expect(description).toHaveAccessibleDescription(castTexts.sharedDescriptionHint);
    const changed = 'Общий текст после правки в кастинге.';
    await userEvent.clear(description);
    await userEvent.type(description, changed);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().manifest.references[0].description).toBe(changed));
    await expect(await screen.findByText(castTexts.saved)).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: OPEN_SOURCES }));
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    description = canvas.getByRole('textbox', { name: sourcesTexts.entityDescription });
    await expect(description).toHaveValue(changed);
    await userEvent.clear(description);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().manifest.references[0].description).toBe(''));
    await waitFor(() => expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled());
    await userEvent.click(canvas.getByRole('button', { name: OPEN_CAST }));
    await expect(await canvas.findByRole('textbox', { name: castTexts.appearance })).toHaveValue('');
    await userEvent.click(canvas.getByRole('button', { name: castTexts.supplement }));
    await waitFor(() => expect(referencePageSnapshot().supplements).toBe(1));
    await expect(canvas.getByRole('textbox', { name: castTexts.appearance })).toHaveValue('');
    await expect(referencePageSnapshot().cast.entities.find((entity) => entity.id === 'hero')?.appearance).toBe('');
    await expect(referencePageInspection().generations).toBe(0);
  }
};

export const SharedAppearanceSaveFailure: Story = {
  tags: ['ci'],
  name: 'Общее описание — ошибка исходников сохраняет черновик для повтора',
  parameters: { songframe: referencePageOptions('sources', { failSourceSaveOnce: true }) },
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const before = referencePageSnapshot();
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const description = canvas.getByRole('textbox', { name: sourcesTexts.entityDescription });
    await userEvent.clear(description);
    await userEvent.type(description, REFERENCE_PAGE_SHARED_DESCRIPTION);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(REFERENCE_PAGE_SAVE_ERROR)).toBeVisible();
    await expect(description).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
    await expect(referencePageSnapshot()).toEqual({ ...before, sourceSaves: 1 });
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(sourcesTexts.saved)).toBeInTheDocument();
    await expectDescriptionSaved(before, 'sources');
    await userEvent.click(canvas.getByRole('button', { name: OPEN_CAST }));
    await expect(await canvas.findByRole('textbox', { name: castTexts.appearance })).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
  }
};

export const OriginalImagePromptHistory: Story = {
  tags: ['ci'],
  name: 'Исходный промпт — история изображения вне нового запроса',
  parameters: { songframe: referencePageOptions('sources', { originalPrompt: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const original = canvas.getByRole('textbox', { name: sourcesTexts.imagePrompt });
    await expect(original).toHaveValue(REFERENCE_PAGE_ORIGINAL_PROMPT);
    await expect(original).toHaveAccessibleDescription(sourcesTexts.imagePromptHint);
    await expect(original).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    const action = () => within(dialog).getByRole<HTMLButtonElement>('button', { name: sourcesTexts.generateReferenceImage });
    await waitFor(() => {
      if (action().disabled) throw new Error('Контекст ещё читается.');
    });
    await expect(within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt }).value).not.toContain(
      'Исторический запрос:'
    );
    await userEvent.click(action());
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const prepared = await expectReferenceConfirmation(confirmation);
    await expect(prepared).not.toContain('Исторический запрос:');
    await expect(referencePageInspection().generations).toBe(0);
    await userEvent.click(within(confirmation).getByRole('button', { name: commonTexts.cancel }));
    const returned = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    await userEvent.click(within(returned).getByRole('button', { name: commonTexts.cancel }));
    const restored = await canvas.findByRole('textbox', { name: sourcesTexts.imagePrompt });
    // После отмены пользователь возвращается к чтению истории конкретного изображения.
    await userEvent.click(restored);
    await expect(restored).toHaveFocus();
    await expect(restored).toHaveValue(REFERENCE_PAGE_ORIGINAL_PROMPT);
    await expect(restored).toHaveAccessibleDescription(sourcesTexts.imagePromptHint);
  }
};

export const ReferenceSupportNotes: Story = {
  tags: ['ci'],
  name: 'Примечания опор — черновик, явное включение и исключение изображения',
  parameters: { songframe: referencePageOptions('sources', { multipleImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const note = canvas.getAllByRole('textbox', { name: sourcesTexts.imageDescription })[0];
    await expect(note).toHaveValue(REFERENCE_PAGE_NOTE);
    await expect(note).toHaveAccessibleDescription(sourcesTexts.imageNoteHint);
    await userEvent.clear(note);
    await userEvent.type(note, REFERENCE_PAGE_DRAFT_NOTE);
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    for (const label of [sourcesTexts.referenceSupports, sourcesTexts.referenceConstructor]) {
      await userEvent.click(within(dialog).getByRole('button', { name: (name) => name.startsWith(label) }));
    }
    const prompt = () => within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt }).value;
    const toggle = within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceSupportNotes });
    await waitFor(() => expect(toggle).toBeEnabled());
    await expect(toggle).not.toBeChecked();
    await expect(prompt()).not.toContain(REFERENCE_PAGE_NOTE);
    await expect(prompt()).not.toContain(REFERENCE_PAGE_DRAFT_NOTE);
    await expect(prompt()).not.toContain(REFERENCE_PAGE_PROFILE_NOTE);
    await userEvent.click(toggle);
    await expect(prompt()).toContain(REFERENCE_PAGE_DRAFT_NOTE);
    await expect(prompt()).toContain(REFERENCE_PAGE_PROFILE_NOTE);
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label: REFERENCE_VIEW_LABELS.side }) }));
    await waitFor(() =>
      expect(prompt()).toContain(sourcesTexts.referenceSupportNoteItem({ number: 1, label: REFERENCE_VIEW_LABELS.front }) + ':\n' + REFERENCE_PAGE_DRAFT_NOTE)
    );
    await expect(prompt()).not.toContain(REFERENCE_PAGE_PROFILE_NOTE);
    await waitFor(() => expect(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const prepared = await expectReferenceConfirmation(confirmation);
    await expect(prepared).toContain(REFERENCE_PAGE_DRAFT_NOTE);
    await expect(prepared).not.toContain(REFERENCE_PAGE_PROFILE_NOTE);
    await expect(referencePageInspection().creates[0].input?.images).toMatchObject([
      { path: `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_SAVED}`, label: REFERENCE_VIEW_LABELS.front },
      { path: `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_BACK}`, label: REFERENCE_VIEW_LABELS.back }
    ]);
    await expect(referencePageInspection().creates[0].input?.images.some((image) => image.path.endsWith(REFERENCE_PAGE_PROFILE))).toBe(false);
    await expect(referencePageInspection().generations).toBe(0);
  }
};

/** Фон проверяется кликом по контейнеру MUI вне Paper: это тот же путь закрытия, что и у настоящего backdrop. */
async function preserveSourceDialog(dialog: HTMLElement, verify: () => Promise<void>): Promise<void> {
  await expectImplicitCloseBlocked(dialog, verify);
}

export const GenerationExplicitCancellation: Story = {
  tags: ['ci'],
  name: 'Генерация — Esc и фон сохраняют черновик, опоры и кандидата на странице',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const idea = await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.clear(idea);
    await userEvent.type(idea, REFERENCE_PAGE_DRAFT_IDEA);
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const before = referencePageSnapshot();
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    const local = within(dialog);
    await userEvent.click(local.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.referenceSupports) }));
    const supportName = sourcesTexts.referenceUseImage({ label: REFERENCE_VIEW_LABELS.front });
    await waitFor(() => expect(local.getByRole('checkbox', { name: supportName })).toBeEnabled());
    await userEvent.click(local.getByRole('checkbox', { name: supportName }));
    const draft = local.getByRole('textbox', { name: sourcesTexts.referenceImagePrompt });
    await userEvent.clear(draft);
    await userEvent.type(draft, 'Несохранённый промпт страницы без опор.');
    await preserveSourceDialog(dialog, async () => {
      await expect(local.getByRole('textbox', { name: sourcesTexts.referenceImagePrompt })).toHaveValue('Несохранённый промпт страницы без опор.');
      await expect(local.getByRole('checkbox', { name: supportName })).not.toBeChecked();
      await expect(referencePageInspection()).toMatchObject({ creates: [], generations: 0, closes: [] });
    });
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(local.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    await expectReferenceConfirmation(confirmation);
    await userEvent.click(within(confirmation).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.accept })).toBeEnabled());
    const candidate = referencePageInspection().sessions[0];
    await preserveSourceDialog(dialog, async () => {
      await expect(local.getByRole('img', { name: REFERENCE_PAGE_NAME })).toBeVisible();
      await expect(local.getByRole('button', { name: sourcesTexts.accept })).toBeEnabled();
      await expect(referencePageInspection().sessions[0]).toEqual(candidate);
      await expect(referencePageInspection()).toMatchObject({ closes: [], generations: 1 });
    });
    await userEvent.click(local.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(referencePageInspection().closes).toEqual([candidate.id]));
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(canvas.getByRole('textbox', { name: sourcesTexts.idea })).toHaveValue(REFERENCE_PAGE_DRAFT_IDEA);
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const reopened = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    await expect(within(reopened).getByRole('textbox', { name: sourcesTexts.referenceImagePrompt })).not.toHaveValue('Несохранённый промпт страницы без опор.');
    await expect(within(reopened).getByRole('button', { name: sourcesTexts.accept })).toBeDisabled();
  }
};

export const GenerationWaitingExplicitCancellation: Story = {
  tags: ['ci'],
  name: 'Генерация — ожидание на странице закрывается только явной отменой',
  parameters: { songframe: referencePageOptions('sources', { generating: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const before = referencePageSnapshot();
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    const local = within(dialog);
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(local.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    await expectReferenceConfirmation(confirmation);
    await userEvent.click(within(confirmation).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    await waitFor(() => expect(referencePageInspection().sessions[0]?.status).toBe('generating'));
    const session = referencePageInspection().sessions[0];
    await preserveSourceDialog(dialog, async () => {
      await expect(local.getByRole('status')).toBeVisible();
      await expect(referencePageInspection().sessions[0]).toEqual(session);
      await expect(referencePageInspection()).toMatchObject({ closes: [], generations: 1 });
    });
    await userEvent.click(local.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(referencePageInspection().closes).toEqual([session.id]));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(referencePageSnapshot()).toEqual(before);
    // Возврат фокуса проверяется до нового действия; затем поле даёт прочитать или скопировать описание.
    await waitFor(() => expect(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toHaveFocus());
    await userEvent.click(canvas.getByRole('textbox', { name: sourcesTexts.entityDescription }));
    await expect(canvas.getByRole('textbox', { name: sourcesTexts.entityDescription })).toHaveFocus();
  }
};

export const NewKindExplicitCancellation: Story = {
  tags: ['ci'],
  name: 'Новый тип — Esc и фон сохраняют три поля до явной отмены',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.addKind }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.newKind });
    const local = within(dialog);
    await userEvent.type(local.getByRole('textbox', { name: commonTexts.label }), 'Машина героя');
    await userEvent.clear(local.getByRole('textbox', { name: commonTexts.code }));
    await userEvent.type(local.getByRole('textbox', { name: commonTexts.code }), 'hero_car');
    await userEvent.type(local.getByRole('textbox', { name: sourcesTexts.kindDirectory }), 'hero-cars');
    const before = referencePageSnapshot();
    await preserveSourceDialog(dialog, async () => {
      await expect(local.getByRole('textbox', { name: commonTexts.label })).toHaveValue('Машина героя');
      await expect(local.getByRole('textbox', { name: commonTexts.code })).toHaveValue('hero_car');
      await expect(local.getByRole('textbox', { name: sourcesTexts.kindDirectory })).toHaveValue('hero-cars');
      await expect(referencePageSnapshot()).toEqual(before);
    });
    await userEvent.click(local.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.queryByText('Машина героя · hero-cars/')).not.toBeInTheDocument();
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.addKind }));
    const reopened = await screen.findByRole('dialog', { name: sourcesTexts.newKind });
    for (const name of [commonTexts.label, commonTexts.code, sourcesTexts.kindDirectory])
      await expect(within(reopened).getByRole('textbox', { name })).toHaveValue('');
  }
};

function previewName(view: string): string {
  return componentsTexts.gallery.openLarge({ label: sourcesTexts.referenceImageAlt({ name: REFERENCE_PAGE_NAME, view }) });
}

function isHeroPreview(name: string): boolean {
  return Object.values(REFERENCE_VIEW_LABELS).some((view) => previewName(view) === name);
}

export const PreviewAndProtectedRemoval: Story = {
  name: 'Изображения — просмотр и запрет удаления используемого без потери формы',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('sources', { multipleImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const description = canvas.getByRole('textbox', { name: sourcesTexts.entityDescription });
    await userEvent.clear(description);
    await userEvent.type(description, 'Несохранённая внешность');
    await userEvent.click(canvas.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.pickReferenceImages({ name: REFERENCE_PAGE_NAME })) }));
    const before = referencePageSnapshot();
    const previews = () => canvas.getAllByRole('button', { name: isHeroPreview });
    const front = canvas.getByRole('button', { name: previewName(REFERENCE_VIEW_LABELS.front) });
    await userEvent.click(front);
    let gallery = await screen.findByRole('dialog');
    await userEvent.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}');
    await expect(within(gallery).getByRole('img')).toHaveAttribute('src', window.api.shell.fileUrl(REFERENCE_PAGE_UPLOAD));
    await userEvent.click(within(gallery).getByRole('button', { name: commonTexts.close }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(front).toHaveFocus();
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.removeReferenceImage({ view: REFERENCE_VIEW_LABELS.front }) }));
    gallery = await screen.findByRole('dialog');
    await userEvent.click(within(gallery).getByRole('button', { name: commonTexts.delete }));
    await expect(
      await within(description.closest<HTMLElement>('[id$="-details"]')!).findByText(
        referenceImageTexts.imageInUse + ' ' + sourcesTexts.referenceRemovalUsedBy({ names: REFERENCE_PAGE_NAME })
      )
    ).toBeVisible();
    await waitFor(() => expect(previews()).toHaveLength(4));
    await expect(description).toHaveValue('Несохранённая внешность');
    await expect(referencePageSnapshot()).toEqual(before);
    // Неиспользуемый вид удаляется отдельно; выбранные кастингом остаются на месте.
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.removeReferenceImage({ view: REFERENCE_VIEW_LABELS.back }) }));
    gallery = await screen.findByRole('dialog');
    await userEvent.click(within(gallery).getByRole('button', { name: commonTexts.delete }));
    await waitFor(() => expect(previews()).toHaveLength(3));
    for (const view of [REFERENCE_VIEW_LABELS.front, REFERENCE_VIEW_LABELS.side, REFERENCE_VIEW_LABELS.other])
      await expect(canvas.getByRole('button', { name: previewName(view) })).toBeVisible();
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(description).toHaveValue('Несохранённая внешность');
    description.focus();
  }
};
export const RemovalReadFailure: Story = {
  name: 'Удаление — ошибка чтения кастинга сохраняет референс и черновик',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('sources', { failCastRead: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const description = canvas.getByRole('textbox', { name: sourcesTexts.entityDescription });
    const before = referencePageSnapshot();
    await userEvent.type(description, ' Черновик');
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.removeReference({ name: REFERENCE_PAGE_NAME }) }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.delete }));
    await expect(
      await within(description.closest<HTMLElement>('[id$="-details"]')!).findByText(sourcesTexts.referenceRemovalCheckFailed + ' ' + REFERENCE_PAGE_READ_ERROR)
    ).toBeVisible();
    await expect(description).toHaveValue(before.manifest.references[0].description + ' Черновик');
    await expect(await canvas.findByRole('button', { name: previewName(REFERENCE_VIEW_LABELS.front) })).toBeVisible();
    await expect(referencePageSnapshot()).toEqual(before);
    description.focus();
  }
};
export const ExternalGenerationSupport: Story = {
  name: 'Референс — прикреплённая опора не добавляется в исходники',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    const local = within(dialog);
    await userEvent.click(local.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.referenceSupports) }));
    await userEvent.click(local.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.additionalSupports) }));
    await expect(
      await local.findByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label: sourcesTexts.additionalSupportLabel({ name: 'story-image.png' }) }) })
    ).toBeChecked();
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(local.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const prepared = await expectReferenceConfirmation(confirmation);
    await expect(referencePageInspection().creates[0].input?.images.map((image) => image.path)).toEqual([
      `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_SAVED}`,
      REFERENCE_PAGE_UPLOAD
    ]);
    await userEvent.click(within(confirmation).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.accept })).toBeEnabled());
    await userEvent.click(local.getByRole('button', { name: sourcesTexts.accept }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(await canvas.findByRole('button', { name: previewName(REFERENCE_VIEW_LABELS.front) })).toBeVisible();
    await expect(referencePageInspection()).toMatchObject({ generations: 1, attachments: [] });
    await expect(canvas.getAllByRole('textbox', { name: sourcesTexts.imagePrompt }).at(-1)).toHaveValue(prepared);
    await expect(canvas.getAllByRole('button', { name: isHeroPreview })).toHaveLength(2);
    await expect(referencePageSnapshot().manifest.references[0].files).toHaveLength(1);
    await expect(referencePageSnapshot().sourceSaves).toBe(0);
    canvas.getByRole('textbox', { name: sourcesTexts.entityDescription }).focus();
  }
};
/** Смена типа сохранённого референса: перед сохранением видно, переедут ли изображения в папку нового типа. */
async function changeHeroKind(canvasElement: HTMLElement, label: string, open = true): Promise<void> {
  const canvas = within(canvasElement);
  const screen = within(canvasElement.ownerDocument.body);
  if (open) await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
  await userEvent.click(await canvas.findByRole('combobox', { name: commonTexts.type }));
  await userEvent.click(await screen.findByRole('option', { name: label }));
}

export const KindChangeMovesFiles: Story = {
  name: 'Тип референса — смена переносит изображения в папку нового типа',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await changeHeroKind(canvasElement, 'Локация');
    await expect(await canvas.findByText(sourcesTexts.kindMovesFiles({ dir: 'locations' }))).toBeVisible();
    await changeHeroKind(canvasElement, 'Персонаж', false);
    await waitFor(() => expect(canvas.queryByText(sourcesTexts.kindMovesFiles({ dir: 'locations' }))).not.toBeInTheDocument());
  }
};

export const PinnedKindChangeKeepsFiles: Story = {
  name: 'Тип референса — при готовых материалах изображения остаются на месте',
  parameters: { songframe: referencePageOptions('sources', { pinnedReferences: { hero: ['M01', 'M02'] } }) },
  play: async ({ canvasElement }) => {
    await changeHeroKind(canvasElement, 'Локация');
    const notice = sourcesTexts.kindKeepsFiles({ dir: REFERENCE_PAGE_SAVED.slice(0, REFERENCE_PAGE_SAVED.lastIndexOf('/')), shots: ['M01', 'M02'] });
    await expect(await within(canvasElement).findByText(notice)).toBeVisible();
  }
};

export const TrackPlayback: Story = {
  name: 'Трек — общий плеер с громкостью вместо встроенного',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const play = await canvas.findByRole('button', { name: commonTexts.player.play });
    const audio = canvasElement.querySelector('audio');
    // Встроенные элементы WebKitGTK не регулируют громкость: страница показывает общий плеер.
    await expect(audio).not.toHaveAttribute('controls');
    await expect(canvas.getByRole('slider', { name: commonTexts.player.volume })).toBeInTheDocument();
    await expect(canvas.getByRole('slider', { name: commonTexts.player.position })).toBeInTheDocument();
    await userEvent.click(play);
    await waitFor(() => expect(audio?.paused).toBe(false), { timeout: 10000 });
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.player.pause }));
    await waitFor(() => expect(audio?.paused).toBe(true));
  }
};

/** Открывает карточку героя и окно его образа. */
async function openSavedLook(canvasElement: HTMLElement): Promise<HTMLElement> {
  const canvas = within(canvasElement);
  await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
  await userEvent.click(await canvas.findByRole('button', { name: savedLooksTexts.openDialog }));
  return within(canvasElement.ownerDocument.body).findByRole('dialog', { name: savedLooksTexts.dialogTitle({ name: REFERENCE_PAGE_NAME }) });
}

export const SavedLookCreate: Story = {
  name: 'Сохранённый образ — плашка, создание из сохранённых снимков и статус',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('sources', { multipleImages: true, savedLooks: { looks: [{ id: '7', name: 'Чужой' }] } }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(savedLooksTexts.bannerTitle)).toBeVisible();
    await expect(canvas.getByText(savedLooksTexts.accountCount({ count: 1 }), { exact: false })).toBeVisible();
    await expect(canvas.getByRole('link', { name: savedLooksTexts.helpLink })).toHaveAttribute('href', expect.stringContaining('anchor=saved-looks'));
    await expect((await canvas.findAllByText(savedLooksTexts.status.none))[0]).toBeVisible();
    const dialog = await openSavedLook(canvasElement);
    const panel = within(dialog);
    // Окно с набранным описанием не закрывается Escape: закрытие — только кнопкой.
    await userEvent.type(panel.getByRole('textbox', { name: savedLooksTexts.description }), 'Mechanic, about 40.');
    await expectImplicitCloseBlocked(dialog);
    const name = panel.getByRole('textbox', { name: savedLooksTexts.name });
    await userEvent.clear(name);
    await userEvent.type(name, 'чужой');
    await expect(panel.getByText(savedLooksTexts.nameTaken)).toBeVisible();
    await expect(panel.getByRole('button', { name: savedLooksTexts.create })).toBeDisabled();
    await userEvent.clear(name);
    await userEvent.type(name, REFERENCE_PAGE_NAME);
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.create }));
    await expect(await panel.findByText(savedLooksTexts.readyNotice({ name: REFERENCE_PAGE_NAME }))).toBeVisible();
    await expect(savedLooksStoryCalls()).toEqual([
      [
        'create',
        'hero',
        {
          name: REFERENCE_PAGE_NAME,
          description: 'Mechanic, about 40.',
          kind: 'character',
          cover: REFERENCE_PAGE_SAVED,
          extra: [REFERENCE_PAGE_PROFILE, REFERENCE_PAGE_BACK]
        }
      ]
    ]);
    await userEvent.click(panel.getByRole('button', { name: commonTexts.close }));
    await expect(await canvas.findByText(`${savedLooksTexts.status.ready}: ${REFERENCE_PAGE_NAME}`)).toBeVisible();
  }
};

export const SavedLookRemove: Story = {
  name: 'Сохранённый образ — удаление из аккаунта только после подтверждения',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('sources', {
      multipleImages: true,
      savedLooks: { looks: [{ id: '7', name: 'Механик' }], bindings: { hero: { look: '7' } } }
    })
  },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await openSavedLook(canvasElement);
    await userEvent.click(within(dialog).getByRole('button', { name: savedLooksTexts.remove }));
    const confirmation = await screen.findByRole('dialog', { name: `${savedLooksTexts.remove}?` });
    await expect(confirmation).toHaveTextContent(savedLooksTexts.removeDescription({ name: 'Механик' }));
    await expect(savedLooksStoryCalls()).toEqual([]);
    await userEvent.click(within(confirmation).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(confirmation).not.toBeInTheDocument());
    await expect(savedLooksStoryCalls()).toEqual([]);
    await expect(within(dialog).getByText(savedLooksTexts.readyNotice({ name: REFERENCE_PAGE_NAME }))).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: savedLooksTexts.remove }));
    const retry = await screen.findByRole('dialog', { name: `${savedLooksTexts.remove}?` });
    await userEvent.click(within(retry).getByRole('button', { name: savedLooksTexts.remove }));
    await expect(await within(dialog).findByRole('tab', { name: savedLooksTexts.tabCreate })).toBeVisible();
    await expect(savedLooksStoryCalls()).toEqual([['remove', '7']]);
  }
};

export const SavedLookStaleAndBind: Story = {
  name: 'Сохранённый образ — устаревший образ, отвязка и привязка готового из аккаунта',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('sources', {
      multipleImages: true,
      savedLooks: {
        looks: [
          { id: '7', name: 'Механик' },
          { id: '8', name: 'Механик с сайта' }
        ],
        bindings: { hero: { look: '7', stale: true } }
      }
    })
  },
  play: async ({ canvasElement }) => {
    const dialog = await openSavedLook(canvasElement);
    const panel = within(dialog);
    await expect(panel.getByText(savedLooksTexts.staleNotice({ name: 'Механик' }))).toBeVisible();
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.unbind }));
    await userEvent.click(await panel.findByRole('tab', { name: savedLooksTexts.tabChoose }));
    await userEvent.click(panel.getByRole('radio', { name: 'Механик с сайта' }));
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.bind }));
    await expect(await panel.findByText(savedLooksTexts.readyNotice({ name: 'Механик с сайта' }))).toBeVisible();
    await expect(savedLooksStoryCalls()).toEqual([
      ['unbind', 'hero'],
      ['bind', 'hero', '8', false]
    ]);
  }
};

// Каждый запуск refresh устанавливает собственный барьер, включая повтор истории и смену темы.
let completeSavedLookRefresh: (() => void) | null = null;

export const SavedLookBindDuringRefresh: Story = {
  name: 'Сохранённый образ — позднее обновление не отменяет привязку',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('sources', {
      savedLooks: {
        looks: [{ id: '8', name: 'Готовый механик' }],
        waitForRefresh: () => new Promise<void>((resolve) => (completeSavedLookRefresh = resolve))
      }
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const refresh = await canvas.findByRole('button', { name: savedLooksTexts.refresh });
    await userEvent.click(refresh);
    await expect(refresh).toBeDisabled();
    await expect(canvas.getByText(savedLooksTexts.loading)).toBeVisible();
    const dialog = await openSavedLook(canvasElement);
    const panel = within(dialog);
    await userEvent.click(panel.getByRole('tab', { name: savedLooksTexts.tabChoose }));
    await userEvent.click(panel.getByRole('radio', { name: 'Готовый механик' }));
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.bind }));
    await expect(await panel.findByText(savedLooksTexts.readyNotice({ name: 'Готовый механик' }))).toBeVisible();
    await userEvent.click(panel.getByRole('button', { name: commonTexts.close }));
    await expect(await canvas.findByText(`${savedLooksTexts.status.ready}: Готовый механик`)).toBeVisible();
    await expect(savedLooksStoryCalls()).toEqual([
      ['view', true],
      ['bind', 'hero', '8', false]
    ]);

    if (!completeSavedLookRefresh) throw new Error('Обновление библиотеки не началось.');
    completeSavedLookRefresh();
    // Кадр пропускает цепочку старого ответа и React commit: статус проверяется уже после её завершения.
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    await expect(canvas.getByText(`${savedLooksTexts.status.ready}: Готовый механик`)).toBeVisible();
    await expect(refresh).toBeEnabled();
    await expect(canvas.queryByText(savedLooksTexts.loading)).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: savedLooksTexts.openDialog }));
    const reopened = await within(canvasElement.ownerDocument.body).findByRole('dialog', {
      name: savedLooksTexts.dialogTitle({ name: REFERENCE_PAGE_NAME })
    });
    await expect(within(reopened).getByText(savedLooksTexts.readyNotice({ name: 'Готовый механик' }))).toBeVisible();
  }
};

export const SavedLookOtherHero: Story = {
  name: 'Сохранённый образ — выбор по группам, образ другого героя только после подтверждения',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('sources', {
      multipleImages: true,
      savedLooks: {
        looks: [
          { id: '7', name: 'Механик' },
          { id: '8', name: 'С сайта' },
          { id: '9', name: 'Рыбак', owners: [{ clip: 'prichal', hero: 'Рыбак', current: false }] }
        ],
        matches: { hero: ['7'] }
      }
    })
  },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await openSavedLook(canvasElement);
    const panel = within(dialog);
    await userEvent.click(panel.getByRole('tab', { name: savedLooksTexts.tabChoose }));
    await expect(panel.getByRole('radiogroup', { name: savedLooksTexts.matchingLabel })).toHaveTextContent('Механик');
    await expect(panel.getByRole('radiogroup', { name: savedLooksTexts.freeLabel })).toHaveTextContent('С сайта');
    await expect(panel.queryByRole('radio', { name: /Рыбак/ })).not.toBeInTheDocument();
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.otherLabel({ count: 1 }) }));
    await userEvent.click(await panel.findByRole('radio', { name: /Рыбак/ }));
    await expect(panel.getByText(savedLooksTexts.owner({ clip: 'prichal', hero: 'Рыбак' }))).toBeVisible();
    await userEvent.click(panel.getByRole('button', { name: savedLooksTexts.bind }));
    const confirmation = await screen.findByRole('dialog', { name: savedLooksTexts.foreignTitle });
    await expect(confirmation).toHaveTextContent(
      savedLooksTexts.foreignDescription({ look: 'Рыбак', owners: savedLooksTexts.owner({ clip: 'prichal', hero: 'Рыбак' }), name: REFERENCE_PAGE_NAME })
    );
    await expect(savedLooksStoryCalls()).toEqual([]);
    await userEvent.click(within(confirmation).getByRole('button', { name: savedLooksTexts.bind }));
    await expect(await panel.findByText(savedLooksTexts.readyNotice({ name: 'Рыбак' }))).toBeVisible();
    await expect(savedLooksStoryCalls()).toEqual([['bind', 'hero', '9', true]]);
  }
};

export const SavedLookListError: Story = {
  name: 'Сохранённый образ — статусы неизвестны без входа, страница работает',
  parameters: { songframe: referencePageOptions('sources', { savedLooks: { listError: 'Войдите в сервис на странице «Инструменты».' } }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(savedLooksTexts.bannerTitle)).toBeVisible();
    const environment = canvas.getByRole('link', { name: '«Инструменты»' });
    await expect(environment).toBeVisible();
    await expect(environment).toHaveAttribute('href', '/tools');
    await expect(savedLooksStoryCalls()).toEqual([]);
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(canvas.queryByRole('button', { name: savedLooksTexts.openDialog })).not.toBeInTheDocument();
  }
};

export const SavedLookPreviousStatuses: Story = {
  name: 'Сохранённый образ — сервис не ответил: прежние статусы со временем, причиной и кнопкой «Обновить»',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('sources', {
      savedLooks: { looks: [{ id: '7', name: 'Механик' }], bindings: { hero: { look: '7' } }, previousError: 'Слишком много запросов.' }
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText(savedLooksTexts.previousStatuses({ at: formatDateTime(SAVED_LOOKS_STORY_CHECKED_AT), reason: 'Слишком много запросов.' }))
    ).toBeVisible();
    await expect(await canvas.findByText(`${savedLooksTexts.status.ready}: ${REFERENCE_PAGE_NAME}`)).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: savedLooksTexts.refresh }));
    await expect(savedLooksStoryCalls()).toEqual([['view', true]]);
  }
};

export const SavedLookUnsupported: Story = {
  name: 'Сохранённый образ — провайдер видео без образов: ни плашки, ни кнопки',
  parameters: { songframe: referencePageOptions('sources', { savedLooks: { supported: false } }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(canvas.queryByText(savedLooksTexts.bannerTitle)).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: savedLooksTexts.openDialog })).not.toBeInTheDocument();
  }
};

export const SavedLookNeedsSave: Story = {
  name: 'Сохранённый образ — новые снимки сначала сохраняются',
  parameters: { songframe: referencePageOptions('sources', { savedLooks: {} }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await userEvent.click(
      await canvas.findByRole('button', { name: (name) => name.startsWith(sourcesTexts.pickReferenceImages({ name: REFERENCE_PAGE_NAME })) })
    );
    await waitFor(() => expect(canvas.getByRole('button', { name: savedLooksTexts.openDialog })).toBeDisabled());
  }
};

export const SavedLookFromCast: Story = {
  name: 'Сохранённый образ — статус в кастинге ведёт к референсу на «Исходниках»',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('cast', { savedLooks: { looks: [{ id: '7', name: 'Механик' }], bindings: { hero: { look: '7' } } } })
  },
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText(`${savedLooksTexts.status.ready}: Механик`)).toBeVisible();
    await userEvent.click(await canvas.findByRole('button', { name: savedLooksTexts.openFromCast }));
    await waitFor(() => expect(canvasElement.querySelector('[data-anchor="reference-hero"]')).toHaveAttribute(ANCHOR_HIGHLIGHT_ATTR));
    await expect(await canvas.findByText(savedLooksTexts.bannerTitle)).toBeVisible();
  }
};

/** Первый референс показывает сохранённую внешность; её явная очистка переживает запись и повторное открытие. */
export const FirstReferenceAppearance: Story = {
  tags: ['ci'],
  name: 'Первый референс — перенос внешности и явная очистка',
  parameters: { songframe: referencePageOptions('sources', { firstReference: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.newReference }));
    const card = canvas.getByRole('textbox', { name: sourcesTexts.referenceId }).closest('.MuiAccordion-root')!;
    const fields = within(card as HTMLElement);
    await userEvent.type(fields.getByRole('textbox', { name: commonTexts.title }), REFERENCE_PAGE_NAME);
    const id = fields.getByRole('textbox', { name: sourcesTexts.referenceId });
    await userEvent.clear(id);
    await userEvent.type(id, 'hero');
    const description = fields.getByRole('textbox', { name: sourcesTexts.entityDescription });
    await expect(description).toHaveValue('Красная куртка, тёмные волосы.');
    await userEvent.click(fields.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.pickReferenceImages({ name: REFERENCE_PAGE_NAME })) }));
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() =>
      expect(referencePageSnapshot().manifest.references.find((ref) => ref.id === 'hero')?.description).toBe('Красная куртка, тёмные волосы.')
    );
    await waitFor(() => expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled());
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await userEvent.clear(canvas.getByRole('textbox', { name: sourcesTexts.entityDescription }));
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().cast.entities.find((entity) => entity.id === 'hero')?.appearance).toBe(''));
    await waitFor(() => expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled());
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(canvas.getByRole('textbox', { name: sourcesTexts.entityDescription })).toHaveValue('');
  }
};

export const TrackCoverPreview: Story = {
  name: 'Обложка из трека — показ без изменения исходников',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('sources', { trackCover: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByRole('img', { name: sourcesTexts.cover })).toBeVisible();
    await expect(canvas.queryByRole('button', { name: sourcesTexts.removeCover })).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: sourcesTexts.generateCover })).not.toBeInTheDocument();
    await expect(referencePageSnapshot().sourceSaves).toBe(0);
  }
};

export const ArchivedReference: Story = {
  tags: ['ci'],
  name: 'Архив изображений — локальный оригинал добавляется в черновик с прежним промптом и ракурсом',
  parameters: { songframe: referencePageOptions('sources', { archive: 'downloaded', secondAttempt: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    const before = referencePageSnapshot();
    for (const index of [0, 1]) {
      await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
      const dialog = within(await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage }));
      await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.referenceArchive }));
      await userEvent.click((await dialog.findAllByRole('radio'))[index]);
      await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.referenceArchiveOpen }));
      await waitFor(() => expect(dialog.getByRole('button', { name: sourcesTexts.accept })).toBeEnabled());
      await expect(referencePageSnapshot()).toEqual(before);
      await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.accept }));
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
      await expect(canvas.getAllByRole('textbox', { name: sourcesTexts.imagePrompt }).at(-1)).toHaveValue('  Архивный портрет механика сбоку.\n');
      await expect(canvas.getAllByRole('combobox', { name: sourcesTexts.view }).at(-1)).toHaveTextContent(REFERENCE_VIEW_LABELS.side);
      await expect(referencePageSnapshot()).toEqual(before);
      expect(referencePageInspection().closes).toHaveLength(index + 1);
    }
    await expect(referencePageInspection()).toMatchObject({
      creates: [],
      preparations: 0,
      generations: 0,
      attachments: [],
      resumes: ['attempt-1', 'attempt-2'].map((attemptId) => ({ project: IMAGE_STORY_PROJECT, sessionId: 'archived-image', attemptId }))
    });
    const save = spyOn(window.api.sources, 'save');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    expect(save.mock.calls[0][1].references[0].files.slice(-2).map((file) => file.sourcePath)).toEqual([IMAGE_STORY_PATH, '/mock/second/story-image.png']);
    expect(referencePageInspection().closes).toHaveLength(2);
  }
};

export const LateIdeaImport: Story = {
  tags: ['ci'],
  name: 'Импорт идеи · поздний ответ сохраняет новый ввод',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const field = await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    const file = deferred<string>();
    const choose = spyOn(window.api.dialog, 'pickFiles').mockResolvedValue(['/mock/idea.txt']);
    const read = spyOn(window.api.shell, 'readText').mockReturnValueOnce(file.promise).mockResolvedValueOnce('Новый файл');
    try {
      const pick = canvas.getByRole('button', { name: new RegExp(sourcesTexts.uploadIdea) });
      await userEvent.click(pick);
      await waitFor(() => expect(read).toHaveBeenCalledWith('/mock/idea.txt'));
      await userEvent.clear(field);
      await userEvent.type(field, 'Моя новая идея');
      file.resolve('Старая идея');
      await file.promise;
      await expect(field).toHaveValue('Моя новая идея');
      await userEvent.click(pick);
      await waitFor(() => expect(field).toHaveValue('Новый файл'));
    } finally {
      choose.mockRestore();
      read.mockRestore();
    }
  }
};

/** Реальный редактор возвращает только выбранные результаты. Запись описи остаётся явным действием страницы. */
export const SheetWorkspaceExport: Story = {
  tags: ['ci'],
  name: 'Редактор листов · два одноимённых PNG, черновик формы и связь с кастингом',
  parameters: { songframe: referencePageOptions('sources', { multipleImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const idea = await canvas.findByRole('textbox', { name: sourcesTexts.idea });
    await userEvent.clear(idea);
    await userEvent.type(idea, REFERENCE_PAGE_DRAFT_IDEA);
    const before = referencePageSnapshot();
    for (let i = 1; i <= 2; i++) {
      const open = canvas.getByRole('button', { name: sheetTexts.title });
      open.focus();
      await userEvent.keyboard('{Enter}');
      const exportButton = await screen.findByRole('button', { name: sheetTexts.addToSources }, { timeout: 6000 });
      await waitFor(() => expect(exportButton).toBeEnabled());
      await userEvent.click(exportButton);
      if (i === 1) {
        const preview = await screen.findByRole('dialog', { name: sheetTexts.output });
        await userEvent.click(within(preview).getByRole('button', { name: sheetTexts.cancel }));
        await waitFor(() => expect(preview).not.toBeInTheDocument());
        await expect(canvas.queryByText(sourcesTexts.newFile)).not.toBeInTheDocument();
        await userEvent.click(exportButton);
      }
      const dialog = within(await screen.findByRole('dialog', { name: sheetTexts.output }, { timeout: 6000 }));
      await userEvent.click(dialog.getByRole('combobox', { name: sourcesTexts.sheetTarget }));
      await userEvent.click(await screen.findByRole('option', { name: /Механик · hero/ }));
      await userEvent.click(dialog.getByRole('button', { name: sheetTexts.addToSources }));
      await waitFor(() => expect(canvas.getAllByText(sourcesTexts.newFile)).toHaveLength(i), { timeout: 6000 });
      await expect(canvas.getAllByText(sourcesTexts.imageNoteSheetHint)).toHaveLength(i);
      await expect(idea).toHaveValue(REFERENCE_PAGE_DRAFT_IDEA);
      await expect(referencePageSnapshot()).toEqual(before);
    }
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().sourceSaves).toBe(1));
    await waitFor(() => expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled());
    const saved = referencePageSnapshot();
    const files = saved.manifest.references[0].files;
    await expect(files).toHaveLength(5);
    await expect(new Set(files.map((item) => item.path)).size).toBe(5);
    await expect(saved.cast.entities[0].images).toEqual([...before.cast.entities[0].images, files[3].path, files[4].path]);
    await expect(saved.cast.entities[1]).toEqual(before.cast.entities[1]);
    // Go записывает явный null, если у файла нет промпта. Остальные поля соседней карточки остаются прежними.
    const other = before.manifest.references[1];
    await expect(saved.manifest.references[1]).toEqual({ ...other, files: other.files.map((file) => ({ ...file, prompt: null })) });
    await expect(canvas.getByRole('textbox', { name: sourcesTexts.idea })).toHaveValue(REFERENCE_PAGE_DRAFT_IDEA);
  }
};
