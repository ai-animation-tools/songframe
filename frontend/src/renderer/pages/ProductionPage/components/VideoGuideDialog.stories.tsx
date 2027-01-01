/** Замена героя из кастинга в исходном видео. Файлы и ограничения поставляет модель витрины. */
import { useState } from 'react';
import { Alert } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import type { ProductionEditInput } from '@shared/production-workflow';
import { productionTexts } from '@shared/texts/production';
import { GUIDE_SIZE_ERROR, guidePicker, storyVideoGuideOptions } from '../../../testing/productionPageStories';
import { createStoryApi, STORY_IMAGE_PATH, STORY_VIDEO_PATH, type StoryOptions } from '../../../testing/storybook';
import { VideoGuideDialog } from './VideoGuideDialog';

const texts = productionTexts.videoGuide;
const phrase = 'Заменить танцора героем с фото.';

function VideoGuideStory() {
  const [submitted, setSubmitted] = useState<ProductionEditInput | null>(null);
  return submitted ? (
    <Alert severity="success">{`${submitted.externalPath} ${submitted.start}–${submitted.end} с, ${submitted.images[0]?.entity}: ${submitted.request}`}</Alert>
  ) : (
    <VideoGuideDialog project="/mock/project" shot="M04" busy={false} error={null} onClose={() => undefined} onCreate={setSubmitted} />
  );
}

const options: StoryOptions = {
  createApi: () => {
    const pickGuide = guidePicker();
    return createStoryApi({
      productionWorkflow: { externalEditOptions: async (_project, _shot, path) => storyVideoGuideOptions(path) },
      dialog: { pickFiles: async () => [pickGuide()] },
      cast: {
        view: async () => ({
          cast: {
            schema_version: 1 as const,
            entities: [
              {
                id: 'hero',
                kind: 'character',
                name: 'Фёдор',
                short_name: 'Фёдор',
                role: '',
                appearance: '',
                images: ['source/hero.png'],
                initial_state: {}
              }
            ],
            properties: {}
          },
          manifest: null,
          imagePaths: { 'source/hero.png': STORY_IMAGE_PATH },
          problems: []
        })
      }
    });
  }
};

const meta = {
  title: 'Производство/Видео-эталон',
  component: VideoGuideStory,
  parameters: { songframe: options }
} satisfies Meta<typeof VideoGuideStory>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ReplaceHero: Story = {
  tags: ['ci'],
  name: 'Заменить героя · фото из кастинга, предел участка, создание попытки',
  play: async ({ canvasElement }) => {
    const screen = within(canvasElement.ownerDocument.body);
    const dialog = within(await screen.findByRole('dialog', { name: texts.title({ shot: 'M04' }) }));
    await expect(dialog.getByRole('button', { name: texts.next })).toBeDisabled();
    await userEvent.click(dialog.getByRole('radio', { name: new RegExp(texts.replace) }));
    await userEvent.click(dialog.getByRole('button', { name: texts.pickVideo }));
    await expect(await dialog.findByText(GUIDE_SIZE_ERROR)).toBeVisible();
    await expect(dialog.getByRole('button', { name: texts.next })).toBeDisabled();
    await userEvent.click(dialog.getByRole('button', { name: texts.replaceVideo }));
    await expect(await dialog.findByText(texts.videoFilename({ name: 'story-video.mp4' }))).toBeVisible();
    await expect(dialog.queryByText(GUIDE_SIZE_ERROR)).not.toBeInTheDocument();
    const end = await dialog.findByRole('spinbutton', { name: productionTexts.editVideo.segment.end });
    const start = dialog.getByRole('spinbutton', { name: productionTexts.editVideo.segment.start });
    await expect(start).toHaveValue(0);
    await expect(end).toHaveValue(5);
    await expect(end).toBeDisabled();
    await expect(dialog.queryByRole('button', { name: productionTexts.editVideo.segment.setEnd })).not.toBeInTheDocument();
    await userEvent.click(await dialog.findByRole('button', { name: texts.useImage }));
    await expect(dialog.getByRole('button', { name: texts.imageSelected })).toBeVisible();
    await userEvent.type(dialog.getByRole('textbox', { name: texts.instruction }), phrase);
    await userEvent.clear(start);
    await userEvent.type(start, '4');
    await expect(end).toHaveValue(9);
    await expect(dialog.getByText(texts.lateStart('5'))).toBeVisible();
    await expect(dialog.getByRole('button', { name: texts.next })).toBeDisabled();
    await userEvent.clear(start);
    await userEvent.type(start, '3');
    await expect(end).toHaveValue(8);
    await userEvent.click(dialog.getByRole('button', { name: texts.next }));
    await expect(await screen.findByText(`${STORY_VIDEO_PATH} 3–8 с, hero: ${phrase}`)).toBeVisible();
  }
};
