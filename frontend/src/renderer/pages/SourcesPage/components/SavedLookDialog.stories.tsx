/** Окно образа отдельно: состояния, которые страница показывает редко, — образ удалён в аккаунте и мало снимков. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { SourceReference } from '@shared/types';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import { SAVED_LOOKS_STORY_RULES } from '../../../testing/savedLooksStories';
import { SavedLookDialog, type SavedLookDialogProps } from './SavedLookDialog';

const reference: SourceReference = {
  id: 'hero',
  kind: 'character',
  name: 'Герой',
  short_name: '',
  description: '',
  prompt: null,
  files: [
    { path: 'heroes/story-image.png', sha256: 'a'.repeat(64), bytes: 1, view: 'full', note: '' },
    { path: 'heroes/story-frame-a.png', sha256: 'b'.repeat(64), bytes: 1, view: 'side', note: '' }
  ]
};

const done = async (): Promise<string | null> => null;

function Preview(props: Partial<SavedLookDialogProps>) {
  return (
    <SavedLookDialog
      reference={reference}
      rules={SAVED_LOOKS_STORY_RULES}
      state={{ reference: 'hero', status: 'none', matches: [] }}
      looks={[]}
      fileUrl={(path) => window.api.shell.fileUrl(`/mock/${path}`)}
      onClose={() => undefined}
      onCreate={done}
      onBind={done}
      onUnbind={done}
      onRemove={done}
      {...props}
    />
  );
}

const meta = { title: 'Исходники/Окно сохранённого образа', component: Preview, tags: ['!autodocs'] } satisfies Meta<typeof Preview>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Missing: Story = {
  name: 'Образ удалён в аккаунте · создать новый или выбрать другой',
  args: { state: { reference: 'hero', status: 'missing', look: '7', name: 'Герой', matches: [] } },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await expect(await screen.findByText(savedLooksTexts.missingNotice({ name: 'Герой' }))).toBeVisible();
    await expect(screen.getByRole('tab', { name: savedLooksTexts.tabCreate })).toBeVisible();
    await expect(screen.queryByRole('button', { name: savedLooksTexts.remove })).not.toBeInTheDocument();
  }
};

export const DescriptionRequired: Story = {
  name: 'Описание облика обязательно · без него создание недоступно с объяснением',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const create = await screen.findByRole('button', { name: savedLooksTexts.create });
    const description = screen.getByRole('textbox', { name: savedLooksTexts.description });
    await expect(description).toBeRequired();
    await expect(create).toBeDisabled();
    await expect(create).toHaveAttribute('title', expect.stringContaining(savedLooksTexts.descriptionRequired));
    // Одни пробелы — тоже пустое описание.
    await userEvent.type(description, '   ');
    await expect(create).toBeDisabled();
    await userEvent.type(description, 'Mechanic, about 40.');
    // Доступная кнопка — другой элемент: у недоступной подсказка-обёртка, поэтому кнопка ищется заново.
    await waitFor(() => expect(screen.getByRole('button', { name: savedLooksTexts.create })).toBeEnabled());
  }
};

export const TooFewFiles: Story = {
  name: 'У референса один снимок · создание недоступно с объяснением',
  args: { reference: { ...reference, files: reference.files.slice(0, 1) } },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await expect(await screen.findByText(savedLooksTexts.extraNeedFiles({ min: 1 }))).toBeVisible();
    await expect(screen.getByRole('button', { name: savedLooksTexts.create })).toBeDisabled();
  }
};

export const ChooseEmpty: Story = {
  name: 'Выбор из пустого аккаунта',
  args: { looks: [] }
};

export const ChooseGroups: Story = {
  name: 'Выбор из аккаунта по группам · образы других героев свёрнуты',
  args: {
    state: { reference: 'hero', status: 'none', matches: ['1'] },
    looks: [
      { id: '1', name: 'Герой', owners: [{ clip: 'zavod', hero: 'Герой', current: false }] },
      { id: '2', name: 'С сайта', owners: [] },
      { id: '3', name: 'Рыбак', owners: [{ clip: 'prichal', hero: 'Рыбак', current: false }] },
      { id: '4', name: 'Сторож', owners: [{ clip: '', hero: 'Сторож', current: true }] }
    ]
  },
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    await userEvent.click(await screen.findByRole('tab', { name: savedLooksTexts.tabChoose }));
    await expect(screen.getByRole('radiogroup', { name: savedLooksTexts.matchingLabel })).toHaveTextContent('Герой');
    await expect(screen.getByRole('button', { name: savedLooksTexts.otherLabel({ count: 2 }) })).toHaveAttribute('aria-expanded', 'false');
    await userEvent.click(screen.getByRole('button', { name: savedLooksTexts.otherLabel({ count: 2 }) }));
    await expect(await screen.findByText(savedLooksTexts.owner({ clip: savedLooksTexts.ownerCurrent, hero: 'Сторож' }))).toBeVisible();
  }
};
