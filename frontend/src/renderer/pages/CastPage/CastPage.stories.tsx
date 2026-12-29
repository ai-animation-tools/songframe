/** Настоящая страница состава передаёт привязки выбранной сущности в общий диалог генерации. */
import { REFERENCE_VIEW_LABELS } from '@shared/types';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { castTexts } from '@shared/texts/cast';
import { commonTexts } from '@shared/texts/common';
import { scenarioTexts } from '@shared/texts/scenario';
import type { ScenarioImpactShot } from '@shared/types';
import { expectDescriptionSaved, expectReferenceConfirmation } from '../../testing/referencePagePlay';
import { OPEN_CAST, OPEN_SOURCES, ReferencePagesJourney } from '../../testing/ReferencePagesJourney';
import { sourcesTexts } from '@shared/texts/sources';
import { IMAGE_STORY_PROJECT, IMAGE_STORY_STYLE } from '../../testing/imageStories';
import {
  REFERENCE_PAGE_UPLOAD,
  REFERENCE_PAGE_FOREIGN,
  REFERENCE_PAGE_NAME,
  REFERENCE_PAGE_NOTE,
  REFERENCE_PAGE_PROFILE_NOTE,
  REFERENCE_PAGE_SAVED,
  REFERENCE_PAGE_PROFILE,
  REFERENCE_PAGE_BACK,
  REFERENCE_PAGE_SHARED_DESCRIPTION,
  REFERENCE_PAGE_SAVE_ERROR,
  REFERENCE_PAGE_REQUIRED_IMAGE_ERROR,
  REFERENCE_PAGE_PRODUCTION_CHANGED,
  REFERENCE_PAGE_TEMPLATE_ERROR,
  referencePageChangeProduction,
  referencePageSnapshot,
  referencePageInspection,
  referencePageOptions
} from '../../testing/referencePageStories';
import { CastPage } from './CastPage';
import { componentsTexts } from '@shared/texts/components';
import { expectImplicitCloseBlocked } from '../../testing/dialogStories';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { ANCHOR_HIGHLIGHT_ATTR } from '../../hooks/useAnchorTarget';

const meta = { title: 'Страницы/Состав', component: CastPage, tags: ['!autodocs'], parameters: { songframe: referencePageOptions('cast') } } satisfies Meta<
  typeof CastPage
>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RequiredCastImage: Story = {
  name: 'Кастинг · отказ удаления последней картинки и сохранение замены',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { requiredCastImage: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const before = referencePageSnapshot();
    const remove = castTexts.removeImage({ name: `${REFERENCE_PAGE_NAME} — ${REFERENCE_VIEW_LABELS.front}` });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    await userEvent.click(await canvas.findByRole('button', { name: remove }));
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: commonTexts.remove }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(save());
    const notice = (await screen.findByText(/Кастинг не сохранён/)).closest('[role="alert"]');
    for (const line of REFERENCE_PAGE_REQUIRED_IMAGE_ERROR.split('\n')) await expect(notice).toHaveTextContent(line);
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(canvas.queryByRole('button', { name: remove })).not.toBeInTheDocument();
    await expect(canvas.getByText(castTexts.imageMissing)).toBeVisible();
    await expect(save()).toBeEnabled();

    await userEvent.click(canvas.getByRole('combobox', { name: castTexts.addImage }));
    await userEvent.click(await screen.findByRole('option', { name: `${REFERENCE_PAGE_NAME} — ${REFERENCE_VIEW_LABELS.side}` }));
    await userEvent.click(save());
    await expect(await screen.findByText(castTexts.saved)).toBeVisible();
    await expect(referencePageSnapshot().cast.entities[0].images).toEqual([REFERENCE_PAGE_PROFILE]);
    await expect(referencePageSnapshot().castSaves).toBe(1);
  }
};

export const UnsavedReferenceNavigation: Story = {
  name: 'Переход к референсу · кнопка и ссылка берегут черновик при ошибке сохранения',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { savedLooks: {}, failCastSaveOnce: true }) },
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const appearance = await canvas.findByRole<HTMLTextAreaElement>('textbox', { name: castTexts.appearance });
    const initial = appearance.value;
    const before = referencePageSnapshot();
    const open = () => canvas.getByRole('button', { name: savedLooksTexts.openFromCast });
    const link = () => canvas.getByRole('link', { name: '«Исходники»' });
    await waitFor(() => expect(open()).toBeEnabled());
    await userEvent.type(appearance, ' Новая деталь.');
    await expect(open()).toBeDisabled();
    await expect(link()).toHaveAttribute('aria-disabled', 'true');
    await expect(link()).not.toHaveAttribute('href');
    // Запрет действует и на мышь, и на клавиатуру; сохранённые документы не меняются.
    await userEvent.click(link());
    link().focus();
    await userEvent.keyboard('{Enter}');
    await expect(appearance).toHaveValue(`${initial} Новая деталь.`);
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(link()).toHaveFocus();
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(castTexts.saveFirst);
    await userEvent.click(appearance);
    await userEvent.clear(appearance);
    await userEvent.type(appearance, initial);
    await expect(open()).toBeEnabled();
    await expect(link()).toHaveAttribute('href', '/project/sources');
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.clear(appearance);
    await userEvent.type(appearance, REFERENCE_PAGE_SHARED_DESCRIPTION);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(REFERENCE_PAGE_SAVE_ERROR);
    await expect(appearance).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
    await expect(open()).toBeDisabled();
    await expect(link()).toHaveAttribute('aria-disabled', 'true');
    await expect(referencePageSnapshot().cast).toEqual(before.cast);
    await expect(referencePageSnapshot().manifest).toEqual(before.manifest);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(open()).toBeEnabled();
    await userEvent.click(open());
    // Настоящий переход выделяет нужный референс; раскрытие показывает сохранённое описание.
    await waitFor(() => expect(canvasElement.querySelector('[data-anchor="reference-hero"]')).toHaveAttribute(ANCHOR_HIGHLIGHT_ATTR));
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(await canvas.findByRole('textbox', { name: sourcesTexts.entityDescription })).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
    await userEvent.click(canvas.getByRole('button', { name: OPEN_CAST }));
    await canvas.findByRole('textbox', { name: castTexts.appearance });
    await expect(link()).toHaveAttribute('href', '/project/sources');
    await userEvent.click(link());
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(await canvas.findByRole('textbox', { name: sourcesTexts.entityDescription })).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
  }
};

const CAST_DIAGNOSTIC = 'Проверьте планы на странице «Сценарий».';
const ADVICE_DIAGNOSTIC = 'Не удалось прочитать совет. Проверьте проект на странице «Проверки».';
const SHOTS_DIAGNOSTIC = 'Не удалось прочитать таблицу. Проверьте данные на странице «Проект».';

export const UnsavedMessageNavigation: Story = {
  name: 'Ссылки сообщений кастинга · черновик сохраняется до записи или возврата',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('cast', {
      missingManifest: true,
      castProblems: [CAST_DIAGNOSTIC],
      adviceError: ADVICE_DIAGNOSTIC,
      entityShotsError: SHOTS_DIAGNOSTIC
    })
  },
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const role = await canvas.findByRole<HTMLInputElement>('textbox', { name: castTexts.role });
    const initial = role.value;
    // LinkedText разбивает сообщение между текстовыми узлами и ссылкой.
    const message = (text: string) => (content: string, element: Element | null) => content.length > 0 && element?.textContent === text;
    const missingSources = () => within(canvas.getByText(message(castTexts.sourcesMissing))).getByRole('link', { name: '«Исходники»' });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    await expect(missingSources()).toHaveAttribute('href', '/project/sources');
    await userEvent.type(role, ' Новая деталь.');
    await userEvent.click(missingSources());
    // В исходном сценарии здесь уже открывалась страница исходников и поле кастинга исчезало.
    await expect(canvas.getByRole('textbox', { name: castTexts.role })).toHaveValue(`${initial} Новая деталь.`);
    await expect(missingSources()).toHaveAttribute('aria-disabled', 'true');
    await expect(missingSources()).not.toHaveAttribute('href');
    missingSources().focus();
    await userEvent.keyboard('{Enter}');
    await expect(role).toHaveValue(`${initial} Новая деталь.`);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(castTexts.saveFirst);

    for (const name of [castTexts.advice.title, castTexts.entityShots.title, castTexts.propertiesTitle]) {
      await userEvent.click(canvas.getByRole('button', { name: new RegExp(name) }));
    }
    const otherLinks = [
      await within(canvas.getByText(message(CAST_DIAGNOSTIC))).findByRole('link', { name: '«Сценарий»' }),
      await within(await canvas.findByText(message(ADVICE_DIAGNOSTIC))).findByRole('link', { name: '«Проверки»' }),
      await within(await canvas.findByText(message(SHOTS_DIAGNOSTIC))).findByRole('link', { name: '«Проект»' }),
      await within(canvas.getByText(message(castTexts.propertiesHelp))).findByRole('link', { name: '«Сценарий»' })
    ];
    for (const link of otherLinks) {
      await expect(link).toHaveAttribute('aria-disabled', 'true');
      await expect(link).not.toHaveAttribute('href');
    }
    await userEvent.clear(role);
    await userEvent.type(role, initial);
    await expect(missingSources()).toHaveAttribute('href', '/project/sources');
    await expect(save()).toBeDisabled();
    await userEvent.type(role, ' Сохранённая деталь.');
    await userEvent.click(save());
    await screen.findByText(castTexts.saved);
    await expect(missingSources()).toHaveAttribute('href', '/project/sources');
    await userEvent.click(missingSources());
    await expect(canvas.queryByRole('textbox', { name: castTexts.role })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: OPEN_CAST }));
    await expect(await canvas.findByRole('textbox', { name: castTexts.role })).toHaveValue(`${initial} Сохранённая деталь.`);
  }
};

export const ReferenceIdentity: Story = {
  tags: ['ci'],
  name: 'Референс — внешность и опоры сохранённой сущности',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    for (const label of [sourcesTexts.referenceSupports, sourcesTexts.referenceConstructor]) {
      const summary = within(dialog).getByRole('button', { name: (name) => name.startsWith(label) });
      await expect(summary).toHaveAttribute('aria-expanded', 'false');
      await userEvent.click(summary);
    }
    await expect(within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt }).value).toContain(
      'Красная куртка, тёмные волосы.'
    );
    await expect(within(dialog).getAllByRole('img')).toHaveLength(1);
    const draft = within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt });
    await waitFor(() => {
      if (within(dialog).getByRole<HTMLInputElement>('checkbox', { name: sourcesTexts.referenceVisualStyle }).disabled)
        throw new Error('Контекст ещё читается.');
    });
    await expect(draft.value).not.toContain(IMAGE_STORY_STYLE);
    await expect(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceVisualStyle })).not.toBeChecked();
    await expect(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceIdea })).not.toBeChecked();
    await expect(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceLyrics })).not.toBeChecked();
    await waitFor(() => expect(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    // Общий генератор защищает подготовленный на странице кастинга текст и выбор той же сущности.
    const promptBeforeDismiss = draft.value;
    const castBeforeDismiss = referencePageSnapshot().cast;
    await expectImplicitCloseBlocked(dialog, async () => {
      await expect(draft).toHaveValue(promptBeforeDismiss);
      await expect(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label: REFERENCE_VIEW_LABELS.front }) })).toBeChecked();
      await expect(referencePageInspection()).toMatchObject({ closes: [], generations: 0 });
      await expect(referencePageSnapshot().cast).toEqual(castBeforeDismiss);
    });
    await userEvent.click(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const text = await expectReferenceConfirmation(confirmation);
    await expect(text).toContain(REFERENCE_PAGE_NAME);
    await expect(text).not.toContain('Ремонтирует ворота');
    await expect(text).not.toContain(REFERENCE_PAGE_NOTE);
    await expect(text).toContain(referencePageSnapshot().manifest.references[0].description);
    await expect(text).not.toContain(IMAGE_STORY_STYLE);
    await expect(referencePageInspection().creates[0].input).toMatchObject({
      images: [{ path: `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_SAVED}`, label: REFERENCE_VIEW_LABELS.front }]
    });
    await expect(referencePageInspection().generations).toBe(0);
    await userEvent.click(within(confirmation).getByRole('button', { name: commonTexts.cancel }));
    await userEvent.click(await within(dialog).findByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(referencePageInspection().generations).toBe(0);
    await expect(referencePageSnapshot().cast).toEqual(castBeforeDismiss);
    await expect(canvas.getByRole('textbox', { name: castTexts.appearance })).toHaveValue(castBeforeDismiss.entities[0].appearance);
  }
};

export const EntityCodeTyping: Story = {
  tags: ['ci'],
  name: 'Код сущности — непрерывный ввод сохраняет фокус и полный код',
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await canvas.findByRole('textbox', { name: castTexts.appearance });
    await userEvent.click(canvas.getByRole('button', { name: castTexts.addEntity }));
    // Раскрывается только новая карточка: поле кода прежней исчезает после сворачивания. Ждать нужно именно
    // поле новой сущности — до перерисовки единственным на странице остаётся поле прежней карточки.
    await waitFor(() => {
      const fields = canvas.getAllByRole<HTMLInputElement>('textbox', { name: commonTexts.code });
      expect(fields).toHaveLength(1);
      expect(fields[0].value).toMatch(/^entity_\d+$/);
    });
    const code = canvas.getByRole<HTMLInputElement>('textbox', { name: commonTexts.code });
    await userEvent.clear(code);
    await userEvent.type(code, 'street_workshop');
    // Тот же узел поля: карточка не пересоздавалась ни на одном символе.
    await expect(canvas.getByRole('textbox', { name: commonTexts.code })).toBe(code);
    await expect(code).toHaveFocus();
    await expect(code).toHaveValue('street_workshop');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(castTexts.saved)).toBeInTheDocument();
    const saved = referencePageSnapshot().cast.entities.find((entity) => entity.id === 'street_workshop');
    // Ключ карточки живёт только в памяти страницы и не попадает в cast.json.
    await expect(Object.keys(saved ?? {}).sort()).toEqual(['appearance', 'id', 'images', 'initial_state', 'kind', 'name', 'role', 'short_name']);
    await expect(canvas.getByRole('textbox', { name: commonTexts.code })).toHaveValue('street_workshop');
  }
};

export const EntityShotsTable: Story = {
  tags: ['ci'],
  name: 'Сущности по планам — таблица под рекомендациями открывает карточку сущности',
  parameters: { songframe: referencePageOptions('cast', { entityShots: true, stateFields: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const texts = castTexts.entityShots;
    // Сосед без изображений: предупреждение видно и у свёрнутого блока.
    await expect(await canvas.findByText(texts.withoutImages({ count: 1 }))).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(texts.title) }));
    const table = within(await canvas.findByRole('table', { name: texts.title }));
    await expect(table.getAllByText(texts.side({ side: scenarioTexts.viewpoint.sides.south, count: 2 }))).toHaveLength(2);
    await expect(table.getByRole('figure', { name: `${REFERENCE_PAGE_NAME}. ${REFERENCE_PAGE_NOTE}` })).toBeVisible();
    await userEvent.click(table.getByRole('button', { name: texts.openEntity({ name: 'Сосед' }) }));
    await waitFor(() => expect(canvas.getByRole('textbox', { name: commonTexts.code })).toHaveValue('neighbor'));
  }
};

export const SameViewImageLabels: Story = {
  tags: ['ci'],
  name: 'Изображения одного вида — подписи по заметке, без путей',
  parameters: { songframe: referencePageOptions('cast', { sameViewImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByRole('textbox', { name: castTexts.appearance });
    // Три изображения «Спереди»: у двух с заметкой подпись по её началу, третье без заметки остаётся с видом.
    await expect(canvas.getByTitle(REFERENCE_PAGE_SAVED)).toHaveTextContent(`${REFERENCE_PAGE_NAME} — ${REFERENCE_PAGE_NOTE}`);
    await expect(canvas.getByTitle(REFERENCE_PAGE_PROFILE)).toHaveTextContent(`${REFERENCE_PAGE_NAME} — Закрытая дверь`);
    await expect(canvas.getByTitle(REFERENCE_PAGE_BACK)).toHaveTextContent(`${REFERENCE_PAGE_NAME} — Спереди`);
    for (const path of [REFERENCE_PAGE_SAVED, REFERENCE_PAGE_PROFILE, REFERENCE_PAGE_BACK]) await expect(canvas.getByTitle(path)).not.toHaveTextContent('.png');
  }
};

export const SupplementPreservesSelection: Story = {
  tags: ['ci'],
  name: 'Дополнение — выбранные виды, порядок и основной сохраняются',
  parameters: { songframe: referencePageOptions('cast', { multipleImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByRole('textbox', { name: castTexts.appearance });
    const expected = [REFERENCE_PAGE_PROFILE, REFERENCE_PAGE_SAVED];
    await expect(referencePageSnapshot().cast.entities[0].images).toEqual(expected);
    await expect(canvas.getByTitle(REFERENCE_PAGE_PROFILE)).toHaveClass(/MuiChip-colorPrimary/);
    for (let count = 1; count <= 2; count++) {
      await userEvent.click(canvas.getByRole('button', { name: castTexts.supplement }));
      await waitFor(() => expect(referencePageSnapshot().supplements).toBe(count));
      await waitFor(() => expect(canvas.getByRole('button', { name: castTexts.supplement })).toBeEnabled());
      await expect(referencePageSnapshot().cast.entities[0].images).toEqual(expected);
      await expect(referencePageSnapshot().cast.entities[0].images).not.toContain(REFERENCE_PAGE_BACK);
      await expect(canvas.getByTitle(REFERENCE_PAGE_PROFILE)).toHaveClass(/MuiChip-colorPrimary/);
    }
    await expect(referencePageSnapshot().cast.entities.find((entity) => entity.id === 'garden')?.images).toEqual([REFERENCE_PAGE_FOREIGN]);
    await expect(referencePageInspection().generations).toBe(0);
  }
};

export const SupplementPreservesEmptySelection: Story = {
  tags: ['ci'],
  name: 'Дополнение — намеренно пустой выбор не заполняется автоматически',
  parameters: { songframe: referencePageOptions('cast', { multipleImages: true, emptySelection: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByRole('textbox', { name: castTexts.appearance });
    await expect(canvas.getByText(castTexts.imageMissing)).toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: castTexts.supplement }));
    await waitFor(() => expect(referencePageSnapshot().supplements).toBe(1));
    await expect(referencePageSnapshot().cast.entities[0].images).toEqual([]);
    await waitFor(() => expect(canvas.getByRole('button', { name: castTexts.supplement })).toBeEnabled());
    await expect(canvas.getByText(castTexts.imageMissing)).toBeInTheDocument();
  }
};

export const SharedAppearanceSaveFailure: Story = {
  tags: ['ci'],
  name: 'Общее описание — ошибка кастинга не меняет исходники',
  parameters: { songframe: referencePageOptions('cast', { failCastSaveOnce: true }) },
  render: () => <ReferencePagesJourney />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const before = referencePageSnapshot();
    const description = await canvas.findByRole('textbox', { name: castTexts.appearance });
    await userEvent.clear(description);
    await userEvent.type(description, REFERENCE_PAGE_SHARED_DESCRIPTION);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(REFERENCE_PAGE_SAVE_ERROR)).toBeVisible();
    await expect(description).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
    await expect(referencePageSnapshot()).toEqual({ ...before, castSaves: 1 });
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(castTexts.saved)).toBeInTheDocument();
    await expectDescriptionSaved(before, 'cast');
    await userEvent.click(canvas.getByRole('button', { name: OPEN_SOURCES }));
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(REFERENCE_PAGE_NAME) }));
    await expect(canvas.getByRole('textbox', { name: sourcesTexts.entityDescription })).toHaveValue(REFERENCE_PAGE_SHARED_DESCRIPTION);
  }
};

export const ReferenceSupportNotes: Story = {
  tags: ['ci'],
  name: 'Примечания опор — данные исходников, выбор и порядок кастинга',
  parameters: { songframe: referencePageOptions('cast', { multipleImages: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    for (const label of [sourcesTexts.referenceSupports, sourcesTexts.referenceConstructor]) {
      await userEvent.click(within(dialog).getByRole('button', { name: (name) => name.startsWith(label) }));
    }
    await expect(within(dialog).getAllByRole('img')).toHaveLength(2);
    const prompt = () => within(dialog).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.referenceImagePrompt }).value;
    const toggle = within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceSupportNotes });
    await waitFor(() => expect(toggle).toBeEnabled());
    await expect(toggle).not.toBeChecked();
    await expect(prompt()).not.toContain(REFERENCE_PAGE_NOTE);
    await expect(prompt()).not.toContain(REFERENCE_PAGE_PROFILE_NOTE);
    await userEvent.click(toggle);
    await expect(prompt()).toContain(
      sourcesTexts.referenceSupportNoteItem({ number: 1, label: REFERENCE_VIEW_LABELS.side }) + ':\n' + REFERENCE_PAGE_PROFILE_NOTE
    );
    await expect(prompt()).toContain(sourcesTexts.referenceSupportNoteItem({ number: 2, label: REFERENCE_VIEW_LABELS.front }) + ':\n' + REFERENCE_PAGE_NOTE);
    await expect(prompt()).not.toContain('Не выбирать автоматически');
    await userEvent.click(within(dialog).getByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label: REFERENCE_VIEW_LABELS.front }) }));
    await waitFor(() => expect(prompt()).toContain(REFERENCE_PAGE_PROFILE_NOTE));
    await expect(prompt()).not.toContain(REFERENCE_PAGE_NOTE);
    await waitFor(() => expect(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(within(dialog).getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    const prepared = await expectReferenceConfirmation(confirmation);
    await expect(prepared).toContain(
      sourcesTexts.referenceSupportNoteItem({ number: 1, label: REFERENCE_VIEW_LABELS.side }) + ':\n' + REFERENCE_PAGE_PROFILE_NOTE
    );
    await expect(prepared).not.toContain(REFERENCE_PAGE_NOTE);
    await expect(referencePageInspection().creates[0].input?.images).toMatchObject([
      { path: `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_PROFILE}`, label: REFERENCE_VIEW_LABELS.side }
    ]);
    await expect(referencePageInspection().generations).toBe(0);
  }
};

export const LocalStateFields: Story = {
  name: 'Состояние объекта · локальное удаление, возврат и ошибка сохранения',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true, failCastSaveOnce: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const texts = componentsTexts.stateEditor;
    await canvas.findByRole('combobox', { name: 'Куртка' });
    const before = referencePageSnapshot();
    await expect(canvas.queryByRole('combobox', { name: 'Поза' })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: texts.removeLocalProperty({ label: 'Куртка' }) }));
    let dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.getByRole('combobox', { name: 'Куртка' })).toHaveValue('синяя');
    await userEvent.click(canvas.getByRole('button', { name: texts.removeLocalProperty({ label: 'Куртка' }) }));
    dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: texts.removeLocal }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(canvas.queryByRole('combobox', { name: 'Куртка' })).not.toBeInTheDocument();
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(REFERENCE_PAGE_SAVE_ERROR);
    await expect(referencePageSnapshot().cast).toEqual(before.cast);
    await expect(canvas.queryByRole('combobox', { name: 'Куртка' })).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(referencePageSnapshot().cast.entities[0].initial_state).toEqual({ scar: 'на щеке' });
    await expect(referencePageSnapshot().cast.entities.find((entity) => entity.id === 'neighbor')?.initial_state).toEqual({ coat: 'белая' });
    await expect(referencePageSnapshot().cast.properties).toEqual(before.cast.properties);
    await userEvent.click(canvas.getByRole('combobox', { name: texts.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Куртка' }));
    await userEvent.click(canvas.getByRole('button', { name: texts.addDictionaryProperty }));
    const coat = canvas.getByRole('combobox', { name: 'Куртка' });
    await expect(coat).toHaveFocus();
    await userEvent.click(canvas.getByRole('combobox', { name: texts.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Поза' }));
    await userEvent.click(canvas.getByRole('button', { name: texts.addDictionaryProperty }));
    await expect(canvas.getByRole('combobox', { name: 'Поза' })).toHaveValue('');
    await userEvent.type(coat, 'красная');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await waitFor(() => expect(referencePageSnapshot().cast.entities[0].initial_state.coat).toBe('красная'));
    await expect(canvas.getByRole('combobox', { name: 'Куртка' })).toHaveValue('красная');
    await expect(canvas.queryByRole('combobox', { name: 'Поза' })).not.toBeInTheDocument();
    await expect(referencePageSnapshot().cast.entities.find((entity) => entity.id === 'neighbor')?.initial_state).toEqual({ coat: 'белая' });
    await userEvent.click(canvas.getByRole('textbox', { name: castTexts.appearance }));
  }
};

export const EntityHeight: Story = {
  name: 'Рост сущности · ошибка блокирует сохранение, пустое поле снимает рост',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const field = await canvas.findByRole('spinbutton', { name: castTexts.height });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    const before = referencePageSnapshot();
    await expect(field).toHaveValue(null);
    // Ноль в пустом поле меняет только видимый ввод. Записывать прежний снимок с такой строкой нельзя.
    await userEvent.type(field, '0');
    await expect(field).toHaveAttribute('aria-invalid', 'true');
    await expect(canvas.getByText(commonTexts.unsavedChanges)).toBeVisible();
    await expect(save()).toBeDisabled();
    await userEvent.hover(save().parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(castTexts.fixNumberInput);
    await userEvent.unhover(save().parentElement!);
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.clear(field);
    await userEvent.type(field, '1.25');
    await expect(save()).toBeEnabled();
    await userEvent.click(save());
    await screen.findByText(castTexts.saved);
    await expect(referencePageSnapshot().cast.entities[0].height).toBe(1.25);
    // Пустое поле — рост не задан: ключ уходит из файла.
    await userEvent.clear(canvas.getByRole('spinbutton', { name: castTexts.height }));
    await userEvent.click(save());
    await waitFor(() => expect(referencePageSnapshot().cast.entities[0]).not.toHaveProperty('height'));
  }
};

export const RemoveEntityWithInvalidHeight: Story = {
  name: 'Рост сущности · удаление карточки освобождает сохранение',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const field = await canvas.findByRole('spinbutton', { name: castTexts.height });
    const save = () => canvas.getByRole('button', { name: commonTexts.save });
    const removeLabel = castTexts.removeEntity({ name: REFERENCE_PAGE_NAME });
    const before = referencePageSnapshot();
    await userEvent.type(field, '0');
    await expect(save()).toBeDisabled();
    await userEvent.click(canvas.getByRole('button', { name: removeLabel }));
    const dialog = within(await screen.findByRole('dialog', { name: `${removeLabel}?` }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.delete }));
    await waitFor(() => expect(field).not.toBeInTheDocument());
    await waitFor(() => expect(save()).toBeEnabled());
    await expect(referencePageSnapshot()).toEqual(before);
    await userEvent.click(save());
    await waitFor(() => expect(referencePageSnapshot().cast.entities.some((entity) => entity.id === 'hero')).toBe(false));
  }
};

export const ExternalImageSupport: Story = {
  name: 'Референс — своя опора из кастинга и отмена без изменения сущности',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const before = referencePageSnapshot();
    const dialog = await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage });
    const local = within(dialog);
    await userEvent.click(local.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.referenceSupports) }));
    await userEvent.click(local.getByRole('button', { name: (name) => name.startsWith(sourcesTexts.additionalSupports) }));
    const label = sourcesTexts.additionalSupportLabel({ name: 'story-image.png' });
    await expect(await local.findByRole('checkbox', { name: sourcesTexts.referenceUseImage({ label }) })).toBeChecked();
    await waitFor(() => expect(local.getByRole('button', { name: sourcesTexts.generateReferenceImage })).toBeEnabled());
    await userEvent.click(local.getByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const confirmation = await screen.findByRole('dialog', { name: sourcesTexts.confirmPromptTitle });
    await expectReferenceConfirmation(confirmation);
    await expect(referencePageInspection().creates[0].input?.images.map((image) => image.path)).toEqual([
      `${IMAGE_STORY_PROJECT}/source/${REFERENCE_PAGE_SAVED}`,
      REFERENCE_PAGE_UPLOAD
    ]);
    await userEvent.click(within(confirmation).getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: sourcesTexts.confirmPromptTitle })).not.toBeInTheDocument());
    await userEvent.click(local.getByRole('button', { name: commonTexts.cancel }));
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(referencePageInspection().generations).toBe(0);
  }
};

const STATE_IMPACT: ScenarioImpactShot[] = [
  { id: 'M02', reason: scenarioTexts.main.impactCastInitialState({ names: REFERENCE_PAGE_NAME }), state: 'completed', produced: true, accepted: true },
  { id: 'M05', reason: scenarioTexts.main.impactCastInitialState({ names: REFERENCE_PAGE_NAME }), state: 'completed', produced: true, accepted: true }
];

export const InitialStateChoice: Story = {
  name: 'Начальное состояние · выбор по принятым планам с этой сущностью',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true, stateImpact: STATE_IMPACT }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const coat = await canvas.findByRole('combobox', { name: 'Куртка' });
    await userEvent.clear(coat);
    await userEvent.type(coat, 'красная');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await expect(dialog.getByText(castTexts.saveDescription)).toBeInTheDocument();
    await expect(dialog.getAllByText(STATE_IMPACT[0].reason)).toHaveLength(2);
    // Умолчание как у сценария: каждый принятый план переснимается, пока не выбрано иное.
    const group = (shot: string) => within(dialog.getByRole('radiogroup', { name: shot }));
    await expect(group('M02').getByRole('radio', { name: scenarioTexts.check.dialog.reshoot })).toBeChecked();
    await expect(dialog.getByRole('button', { name: scenarioTexts.save.keepAll })).toBeInTheDocument();
    await userEvent.click(group('M02').getByRole('radio', { name: scenarioTexts.check.dialog.keep }));
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(referencePageSnapshot().kept).toEqual(['M02']);
    await expect(referencePageSnapshot().cast.entities[0].initial_state.coat).toBe('красная');
  }
};

export const InitialStateStaleConfirmation: Story = {
  name: 'Начальное состояние · новое производство отклоняет старый выбор, повтор требует нового решения',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true, stateImpact: STATE_IMPACT }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const before = referencePageSnapshot();
    const coat = await canvas.findByRole('combobox', { name: 'Куртка' });
    await userEvent.clear(coat);
    await userEvent.type(coat, 'красная');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    const dialog = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    await userEvent.click(within(dialog.getByRole('radiogroup', { name: 'M02' })).getByRole('radio', { name: scenarioTexts.check.dialog.keep }));
    // Новая попытка появилась уже после показа последствий: прежнее согласие ей не принадлежит.
    referencePageChangeProduction();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(REFERENCE_PAGE_PRODUCTION_CHANGED);
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(coat).toHaveValue('красная');
    await expect(dialog.getByRole('radio', { name: scenarioTexts.check.dialog.keep, checked: true })).toBeChecked();
    await userEvent.click(dialog.getByRole('button', { name: commonTexts.cancel }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    const fresh = within(await screen.findByRole('dialog', { name: scenarioTexts.save.productionTitle }));
    for (const id of ['M02', 'M05'])
      await expect(within(fresh.getByRole('radiogroup', { name: id })).getByRole('radio', { name: scenarioTexts.check.dialog.reshoot })).toBeChecked();
    await userEvent.click(fresh.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(referencePageSnapshot().castSaves).toBe(1);
    await expect(referencePageSnapshot().kept).toEqual([]);
    await expect(referencePageSnapshot().cast.entities[0].initial_state.coat).toBe('красная');
  }
};

export const InitialStateOutdatedOnly: Story = {
  name: 'Начальное состояние · задеты только устаревшие до правки планы, сохранение без окна',
  tags: ['ci'],
  parameters: {
    songframe: referencePageOptions('cast', {
      stateFields: true,
      stateImpact: STATE_IMPACT.map((shot) => ({ ...shot, state: 'stale' as const, nothingToKeep: true }))
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const coat = await canvas.findByRole('combobox', { name: 'Куртка' });
    await userEvent.clear(coat);
    await userEvent.type(coat, 'серая');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    // Перенос этим планам ничего не даст, а сохранение их не ухудшит: выбора нет и окна тоже.
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(referencePageSnapshot().castSaves).toBe(1);
    await expect(referencePageSnapshot().kept).toEqual([]);
    await expect(referencePageSnapshot().cast.entities[0].initial_state.coat).toBe('серая');
  }
};

export const InitialStateWithoutChoice: Story = {
  name: 'Начальное состояние · сущности нет в принятых планах, сохранение без окна',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const coat = await canvas.findByRole('combobox', { name: 'Куртка' });
    await userEvent.clear(coat);
    await userEvent.type(coat, 'зелёная');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await expect(referencePageSnapshot().castSaves).toBe(1);
    await expect(referencePageSnapshot().kept).toEqual([]);
    await expect(referencePageSnapshot().cast.entities[0].initial_state.coat).toBe('зелёная');
  }
};

export const ArchivedReference: Story = {
  tags: ['ci'],
  name: 'Архив изображений — получить и принять к текущей сущности',
  parameters: { songframe: referencePageOptions('cast', { archive: 'submitted' }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement),
      screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: sourcesTexts.generateReferenceImage }));
    const dialog = within(await screen.findByRole('dialog', { name: sourcesTexts.createReferenceImage }));
    await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.referenceArchive }));
    await userEvent.click(await dialog.findByRole('radio'));
    await expect(dialog.getByRole('textbox', { name: sourcesTexts.referenceArchivePrompt })).toHaveValue('  Архивный портрет механика сбоку.\n');
    await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.referenceArchiveResume }));
    await waitFor(() => expect(dialog.getByRole('button', { name: sourcesTexts.accept })).toBeEnabled());
    await expect(referencePageInspection()).toMatchObject({ creates: [], generations: 0, preparations: 0, attachments: [] });
    await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.accept }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(referencePageInspection()).toMatchObject({
      resumes: [{ project: IMAGE_STORY_PROJECT, sessionId: 'archived-image', attemptId: 'attempt-1' }],
      attachments: ['hero'],
      attachedViews: ['side'],
      creates: [],
      generations: 0,
      preparations: 0
    });
    await expect(await screen.findByText(castTexts.imageAttached)).toBeVisible();
  }
};

export const G20ConstructorState: Story = {
  name: 'Г20 · constructor в составе · пустое поле, строка и сохранение',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { constructorField: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    const texts = componentsTexts.stateEditor;
    const before = referencePageSnapshot();
    await userEvent.click(await canvas.findByRole('combobox', { name: texts.dictionaryProperty }));
    await userEvent.click(await screen.findByRole('option', { name: 'Конструктор' }));
    await userEvent.click(canvas.getByRole('button', { name: texts.addDictionaryProperty }));
    const input = canvas.getByRole('combobox', { name: 'Конструктор' });
    await expect(input).toHaveFocus();
    await expect(input).toHaveValue('');
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(canvas.getByRole('button', { name: commonTexts.save })).toBeDisabled();
    await userEvent.type(input, 'строка кастинга');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(referencePageSnapshot().cast.entities[0].initial_state).toEqual({ constructor: 'строка кастинга' });
    await expect(canvas.getByRole('combobox', { name: 'Конструктор' })).toHaveValue('строка кастинга');
    await expect(referencePageSnapshot().castSaves).toBe(1);
  }
};

export const G20ChecklistTemplateRetry: Story = {
  name: 'Г20 · шаблон проверки · отказ без потери черновика и повтор с {{А}}',
  tags: ['ci'],
  parameters: { songframe: referencePageOptions('cast', { stateFields: true, checklistTemplate: true }) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: new RegExp(castTexts.propertiesTitle) }));
    const edit = () => canvas.getByRole('button', { name: castTexts.editProperty({ name: 'Куртка' }) });
    await userEvent.click(await canvas.findByRole('button', { name: castTexts.editProperty({ name: 'Куртка' }) }));
    const template = () => canvas.getByRole('textbox', { name: castTexts.propertyChecklist });
    await expect(template()).toHaveValue('Куртка: {value}');
    await userEvent.clear(template());
    // В фигурных скобках userEvent.type ищет клавиши; paste вводит именно текст шаблона.
    await userEvent.click(template());
    await userEvent.paste('Литерал {А}');
    const before = referencePageSnapshot();
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await expect(await screen.findByText(REFERENCE_PAGE_TEMPLATE_ERROR)).toBeVisible();
    await expect(template()).toHaveValue('Литерал {А}');
    await expect(referencePageSnapshot()).toEqual(before);
    await expect(canvas.getByText(commonTexts.unsavedChanges)).toBeInTheDocument();
    await userEvent.clear(template());
    await userEvent.click(template());
    await userEvent.paste('Литерал {{А}}');
    await userEvent.click(canvas.getByRole('button', { name: commonTexts.save }));
    await screen.findByText(castTexts.saved);
    await expect(referencePageSnapshot().cast.properties.character[0].checklist).toBe('Литерал {{А}}');
    await expect(referencePageSnapshot().cast.entities).toEqual(before.cast.entities);
    await expect(referencePageSnapshot().manifest).toEqual(before.manifest);
    await expect(referencePageSnapshot().castSaves).toBe(1);
    await userEvent.click(edit());
    await expect(template()).toHaveValue('Литерал {{А}}');
  }
};

export const DamagedCast: Story = {
  tags: ['ci'],
  name: 'Повреждённый кастинг · создание из исходников убеждается, что файл на месте',
  parameters: {
    songframe: {
      ...referencePageOptions('cast'),
      createApi: () => {
        const session = referencePageOptions('cast').createApi!();
        if (!('api' in session)) throw new Error('Нужна сессия кастинга.');
        const view = session.api.cast.view;
        session.api.cast.view = async (project) => ({ ...(await view(project)), cast: null, problems: ['Кастинг не читается.'] });
        session.api.cast.init = async () => {
          throw new Error('Кастинг повреждён. Файл сохранён.');
        };
        return session;
      }
    }
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const feedback = within(canvasElement.ownerDocument.body);
    await expect(await canvas.findByText(castTexts.unreadable)).toBeVisible();
    await expect(canvas.queryByText(castTexts.empty)).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole('button', { name: castTexts.create }));
    await expect(await feedback.findByText('Кастинг повреждён. Файл сохранён.')).toBeVisible();
    await expect(canvas.getByText(castTexts.unreadable)).toBeVisible();
  }
};
