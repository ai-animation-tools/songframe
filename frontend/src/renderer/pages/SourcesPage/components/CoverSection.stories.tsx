/** Обложка загружается вручную; отсутствие провайдера изображений не ограничивает выбор файла. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fn, userEvent, within } from 'storybook/test';
import { sourcesTexts } from '@shared/texts/sources';
import { IMAGE_STORY_PATH, imageStoryOptions } from '../../../testing/imageStories';
import { storyFileUrl } from '../../../testing/storybook';
import { CoverSection } from './CoverSection';

const meta = {
  title: 'Исходники/Обложка',
  component: CoverSection,
  tags: ['!autodocs'],
  args: { coverSrc: null, onPick: fn(async () => undefined), onRemove: fn(), onDrop: fn() },
  parameters: { songframe: imageStoryOptions({}, false) }
} satisfies Meta<typeof CoverSection>;
export default meta;
type Story = StoryObj<typeof CoverSection>;

export const UploadWithoutProvider: Story = {
  name: 'Загрузка файла без провайдера изображений',
  tags: ['ci'],
  play: async ({ canvasElement, args }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: new RegExp(sourcesTexts.uploadCover) }));
    await expect(args.onPick).toHaveBeenCalledTimes(1);
    await expect(canvas.queryByRole('button', { name: sourcesTexts.generateCover })).not.toBeInTheDocument();
  }
};

export const UploadedCover: Story = {
  name: 'Загруженная обложка — возврат к картинке трека',
  args: { coverSrc: storyFileUrl(IMAGE_STORY_PATH), useTrackCover: true },
  play: async ({ canvasElement, args }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('img', { name: sourcesTexts.cover })).toBeVisible();
    await userEvent.click(canvas.getByRole('button', { name: sourcesTexts.useTrackCover }));
    const dialog = within(await within(canvasElement.ownerDocument.body).findByRole('dialog'));
    await expect(dialog.getByText(sourcesTexts.useTrackCoverDescription)).toBeVisible();
    await expect(args.onRemove).not.toHaveBeenCalled();
    await userEvent.click(dialog.getByRole('button', { name: sourcesTexts.useTrackCover }));
    await expect(args.onRemove).toHaveBeenCalledTimes(1);
  }
};

export const EmbeddedCover: Story = {
  name: 'Картинка из трека — только замена файлом',
  args: { coverSrc: storyFileUrl(IMAGE_STORY_PATH), onRemove: null },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('img', { name: sourcesTexts.cover })).toBeVisible();
    await expect(canvas.queryByRole('button', { name: sourcesTexts.removeCover })).not.toBeInTheDocument();
    await expect(canvas.queryByRole('button', { name: sourcesTexts.useTrackCover })).not.toBeInTheDocument();
  }
};
