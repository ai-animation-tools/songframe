/**
 * Окно «Исправить деталь»: выбор исходника у принятого комплекта (без значения по умолчанию), участок с пределами режима,
 * просьба, картинки и образы с общим пределом, отказ Go в окне. Файлы не читаются: пределы и исходники отдаёт локальная модель.
 */
import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { Alert, Stack } from '@mui/material';
import { commonTexts } from '@shared/texts/common';
import { productionTexts } from '@shared/texts/production';
import type { ProductionEditInput } from '@shared/production-workflow';
import { expectImplicitCloseBlocked } from '../../../testing/dialogStories';
import { storyEditOptions } from '../../../testing/productionPageStories';
import { createSavedLooksModel } from '../../../testing/savedLooksStories';
import { createStoryApi, STORY_IMAGE_PATH, type StoryOptions } from '../../../testing/storybook';
import type { ShotFrameSource } from './ShotFrameDialog';
import { EditVideoDialog } from './EditVideoDialog';

const texts = productionTexts.editVideo;
const CHOICE_REQUIRED = texts.choice.required;
const GO_ERROR = 'Участок исходного видео задан неверно: начало раньше конца, в пределах ролика.';

const HEROES = [
  { code: 'hero', name: 'Фёдор', kind: 'character' },
  { code: 'friend', name: 'Игорь', kind: 'character' }
];

/** Принятые планы для «Взять кадр»: у одного есть принятый участок. */
const SHOT_FRAMES: ShotFrameSource = {
  project: '/mock/project',
  defaultShot: 'M01',
  shots: [
    {
      id: 'M01',
      title: 'Подъезд',
      asset: { dir: '/mock/assets/shots/M01', video: '/mock/story-video.mp4', original: null, edit: { fps: 30, frames: 90 } }
    }
  ] as unknown as ShotFrameSource['shots']
};

/** Модель страницы: создание записывается в строку результата; failCreate оставляет отказ Go в окне. */
function EditVideoStory({ packageDir, failCreate = false }: { packageDir: string; failCreate?: boolean }) {
  const [open, setOpen] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<string | null>(null);
  const create = (input: ProductionEditInput): void => {
    if (failCreate) {
      setError(GO_ERROR);
      return;
    }
    setCreated(
      `${input.video ?? 'попытка'} ${input.start}–${input.end} · ${input.request} · картинок ${input.images.length} (${input.images.map((image) => image.entity ?? 'файл').join(',')}) · образов ${input.looks.join(',') || 'нет'}`
    );
    setOpen(false);
  };
  return (
    <Stack spacing={2}>
      <Alert severity={created ? 'success' : 'info'} data-testid="edit-video-result">
        {created ?? 'Правка ещё не создана'}
      </Alert>
      {open ? (
        <EditVideoDialog
          project="/mock/project"
          shot="M04"
          packageDir={packageDir}
          shotFrames={SHOT_FRAMES}
          busy={false}
          error={error}
          onClose={() => setOpen(false)}
          onCreate={create}
        />
      ) : null}
    </Stack>
  );
}

/** Локальные модели: пределы режима, образ героя «Фёдор» (действующий) и «Игорь» без образа, кастинг с их изображениями. */
const options = (maxInputs = 3): StoryOptions => ({
  createApi: () =>
    createStoryApi({
      productionWorkflow: { editOptions: async (_project, _shot, dir) => storyEditOptions(!dir, maxInputs, HEROES) },
      savedLooks: createSavedLooksModel(
        { heroes: HEROES, looks: [{ id: '7', name: 'Фёдор в куртке' }], bindings: { hero: { look: '7' } }, model: 'test-video', limit: 3 },
        () => HEROES.map((hero) => hero.code)
      ),
      cast: {
        view: async () => ({
          cast: {
            schema_version: 1 as const,
            entities: HEROES.map((hero) => ({
              id: hero.code,
              kind: hero.kind,
              name: hero.name,
              short_name: hero.name,
              role: '',
              appearance: '',
              images: [`source/${hero.code}.png`],
              initial_state: {}
            })),
            properties: {}
          },
          manifest: null,
          imagePaths: { 'source/hero.png': `${STORY_IMAGE_PATH}?cast=hero`, 'source/friend.png': `${STORY_IMAGE_PATH}?cast=friend` },
          problems: []
        })
      },
      dialog: { pickFiles: async () => ['/mock/own/pose.png'] }
    })
});

const meta = {
  title: 'Производство/Исправить деталь/Окно',
  component: EditVideoStory,
  tags: ['!autodocs'],
  args: { packageDir: '' },
  parameters: { controls: { disable: true }, songframe: options() }
} satisfies Meta<typeof EditVideoStory>;
export default meta;
type Story = StoryObj<typeof meta>;
type Context = Parameters<NonNullable<Story['play']>>[0];

const screenOf = ({ canvasElement }: Context) => within(canvasElement.ownerDocument.body);
const dialog = async (context: Context) => screenOf(context).findByRole('dialog', { name: texts.title({ shot: 'M04' }) });
const startButton = (body: ReturnType<typeof within>) => body.getByRole('button', { name: texts.start });

export const KitBeforeChoice: Story = {
  name: 'Комплект · до выбора видео: выбора по умолчанию нет, остальное недоступно с причиной',
  tags: ['ci'],
  play: async (context) => {
    const screen = screenOf(context);
    const body = within(await dialog(context));
    await expectImplicitCloseBlocked(await dialog(context));
    await expect(body.getByText(texts.intro)).toBeVisible();
    const radios = await body.findAllByRole('radio');
    await expect(radios).toHaveLength(2);
    for (const radio of radios) await expect(radio).not.toBeChecked();
    await expect(body.getByText(texts.choice.acceptedHint)).toBeVisible();
    // Плеера и участка нет, «Начать правку» недоступна по причине выбора.
    await expect(body.queryByText(texts.segment.heading)).not.toBeInTheDocument();
    await expect(startButton(body)).toBeDisabled();
    await userEvent.hover(startButton(body).parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(CHOICE_REQUIRED);
  }
};

export const KitOriginal: Story = {
  name: 'Комплект · участок оригинала: принятый участок с запасом, просьба, картинка и образ, создание',
  tags: ['ci'],
  play: async (context) => {
    const screen = screenOf(context);
    const body = within(await dialog(context));
    await userEvent.click(await body.findByRole('radio', { name: new RegExp(texts.choice.original) }));
    // Принятый участок 4–8 с расширен до предела 10 с поровну: 1–11.
    await waitFor(() => expect(body.getByRole('spinbutton', { name: texts.segment.start })).toHaveValue(1));
    await expect(body.getByRole('spinbutton', { name: texts.segment.end })).toHaveValue(11);
    await expect(body.getByLabelText(texts.source.player({ shot: 'M04' }))).toBeInTheDocument();
    await expect(body.getByText(texts.segment.summary({ seconds: '10', min: '3', max: '10' }))).toBeVisible();
    // Просьба обязательна.
    await expect(startButton(body)).toBeDisabled();
    await userEvent.type(body.getByRole('textbox', { name: new RegExp(texts.request.label) }), 'Убрать шарф с героя');
    await expect(startButton(body)).toBeEnabled();
    // Герой с образом — образом, герой без образа — картинкой из кастинга.
    await expect(await body.findByText(texts.inputs.counter({ count: 0, max: 3 }))).toBeVisible();
    await userEvent.click(await body.findByRole('button', { name: `${texts.inputs.addLook}: Фёдор` }));
    await userEvent.click(await body.findByRole('button', { name: texts.inputs.add }));
    await expect(body.getByText(texts.inputs.counter({ count: 2, max: 3 }))).toBeVisible();
    // Свой файл из диалога выбора.
    await userEvent.click(body.getByRole('button', { name: texts.inputs.own }));
    await expect(await body.findByText(texts.inputs.counter({ count: 3, max: 3 }))).toBeVisible();
    await userEvent.click(startButton(body));
    await waitFor(() =>
      expect(screen.getByTestId('edit-video-result')).toHaveTextContent('original 1–11 · Убрать шарф с героя · картинок 2 (friend,файл) · образов hero')
    );
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  }
};

export const KitAccepted: Story = {
  name: 'Комплект · принятый ролик: короткий исходник берётся целиком',
  play: async (context) => {
    const body = within(await dialog(context));
    await userEvent.click(await body.findByRole('radio', { name: new RegExp(texts.choice.accepted) }));
    await waitFor(() => expect(body.getByRole('spinbutton', { name: texts.segment.start })).toHaveValue(0));
    await expect(body.getByRole('spinbutton', { name: texts.segment.end })).toHaveValue(6.5);
  }
};

export const AttemptSource: Story = {
  name: 'Попытка · исходник один — её оригинал, выбора нет',
  tags: ['ci'],
  args: { packageDir: '/mock/project/plan/batches/M04-attempt-01' },
  play: async (context) => {
    const body = within(await dialog(context));
    await expect(await body.findByText(texts.attemptSource)).toBeVisible();
    await expect(body.queryByRole('radio')).not.toBeInTheDocument();
    await waitFor(() => expect(body.getByRole('spinbutton', { name: texts.segment.end })).toHaveValue(8));
    await expect(body.getByLabelText(texts.source.player({ shot: 'M04' }))).toBeInTheDocument();
  }
};

export const InvalidInputAndSourceReset: Story = {
  name: 'Ошибочный ввод участка · подстановка из плеера и смена источника сбрасывают свои поля',
  tags: ['ci'],
  play: async (context) => {
    const body = within(await dialog(context));
    const source = (name: string) => body.findByRole('radio', { name: new RegExp(name) });
    const start = () => body.getByRole('spinbutton', { name: texts.segment.start });
    const end = () => body.getByRole('spinbutton', { name: texts.segment.end });
    await userEvent.click(await source(texts.choice.accepted));
    await userEvent.type(body.getByRole('textbox', { name: new RegExp(texts.request.label) }), 'Поменять погоду');
    await expect(start()).toHaveValue(0);
    await expect(startButton(body)).toBeEnabled();
    await userEvent.type(start(), '99');
    await expect(startButton(body)).toBeDisabled();
    await expect(start()).toHaveAttribute('aria-invalid', 'true');
    // Время плеера и прежняя числовая модель равны нулю, но видимая строка всё равно сбрасывается.
    await userEvent.click(body.getByRole('button', { name: texts.segment.setStart }));
    await waitFor(() => expect(start()).toHaveValue(0));
    await expect(startButton(body)).toBeEnabled();
    await userEvent.type(end(), '9');
    await expect(end()).toHaveAttribute('aria-invalid', 'true');
    await expect(startButton(body)).toBeDisabled();
    await userEvent.click(await source(texts.choice.original));
    await waitFor(() => expect(end()).toHaveValue(11));
    await expect(end()).toHaveAttribute('aria-invalid', 'false');
    await expect(startButton(body)).toBeEnabled();
  }
};

export const SegmentOutOfLimit: Story = {
  name: 'Участок вне предела · ошибка и «Начать правку» недоступна',
  tags: ['ci'],
  play: async (context) => {
    const screen = screenOf(context);
    const body = within(await dialog(context));
    await userEvent.click(await body.findByRole('radio', { name: new RegExp(texts.choice.original) }));
    await userEvent.type(body.getByRole('textbox', { name: new RegExp(texts.request.label) }), 'Поменять погоду');
    const end = await body.findByRole('spinbutton', { name: texts.segment.end });
    await waitFor(() => expect(end).toHaveValue(11));
    // Конец 12 с при начале 1 с — 11 с против предела 10 с.
    await userEvent.clear(end);
    await userEvent.type(end, '12');
    await expect(await body.findByText(texts.segment.long({ min: '3', max: '10' }))).toBeVisible();
    await expect(startButton(body)).toBeDisabled();
    await userEvent.hover(startButton(body).parentElement!);
    await expect(await screen.findByRole('tooltip')).toHaveTextContent(texts.segment.long({ min: '3', max: '10' }));
    // Слишком короткий участок.
    await userEvent.clear(end);
    await userEvent.type(end, '2');
    await expect(await body.findByText(texts.segment.short({ min: '3', max: '10' }))).toBeVisible();
    await expect(startButton(body)).toBeDisabled();
  }
};

export const InputsLimit: Story = {
  name: 'Картинки и образы · предел режима: сверх него добавить нельзя',
  tags: ['ci'],
  parameters: { songframe: options(1) },
  play: async (context) => {
    const body = within(await dialog(context));
    await userEvent.click(await body.findByRole('radio', { name: new RegExp(texts.choice.accepted) }));
    await userEvent.click(await body.findByRole('button', { name: `${texts.inputs.addLook}: Фёдор` }));
    await expect(await body.findByText(texts.inputs.counter({ count: 1, max: 1 }))).toBeVisible();
    await expect(body.getByRole('button', { name: texts.inputs.own })).toBeDisabled();
    await expect(body.getByRole('button', { name: texts.inputs.add })).toBeDisabled();
    // Убрать образ освобождает место.
    await userEvent.click(body.getByRole('button', { name: texts.inputs.remove }));
    await expect(await body.findByText(texts.inputs.counter({ count: 0, max: 1 }))).toBeVisible();
    await expect(body.getByRole('button', { name: texts.inputs.own })).toBeEnabled();
  }
};

export const GoRefusal: Story = {
  name: 'Отказ Go · остаётся в окне вместе с введённым',
  tags: ['ci'],
  args: { failCreate: true },
  play: async (context) => {
    const screen = screenOf(context);
    const body = within(await dialog(context));
    await userEvent.click(await body.findByRole('radio', { name: new RegExp(texts.choice.original) }));
    await userEvent.type(body.getByRole('textbox', { name: new RegExp(texts.request.label) }), 'Убрать шарф');
    await userEvent.click(startButton(body));
    await expect(await body.findByText(GO_ERROR)).toBeVisible();
    await expect(body.getByRole('textbox', { name: new RegExp(texts.request.label) })).toHaveValue('Убрать шарф');
    await userEvent.click(screen.getByRole('button', { name: commonTexts.cancel }));
    await expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  }
};
