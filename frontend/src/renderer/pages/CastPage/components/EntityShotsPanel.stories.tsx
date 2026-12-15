/** Таблица «Сущности по планам» на локальной модели API: Go не вызывается, переходы только отмечаются под таблицей. */
import { useState, type ReactElement } from 'react';
import { REFERENCE_VIEW_LABELS } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { componentsTexts } from '@shared/texts/components';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { Stack, Typography } from '@mui/material';
import { castTexts } from '@shared/texts/cast';
import { savedLooksTexts } from '@shared/texts/saved-looks';
import type { EntityShotsView } from '@shared/scenario-workflow';
import { storyAccess } from '../../../testing/commonStories';
import { createStoryApi, STORY_IMAGE_PATH, type StoryOptions } from '../../../testing/storybook';
import { EntityShotsPanel } from './EntityShotsPanel';

const PROJECT = '/mock/Клип у старых ворот';
const texts = castTexts.entityShots;
const KINDS: Record<string, string> = { character: 'Персонаж', location: 'Локация', vehicle: 'Транспорт', prop: 'Предмет' };
const SHEET_NOTE = 'Спереди, сбоку слева, сзади. Куртка застёгнута, капюшон снят.';

const VIEW: EntityShotsView = {
  hasScenes: true,
  rows: [
    {
      entity: 'vera',
      name: 'Вера',
      kind: 'character',
      shots: ['M01', 'M03', 'M07', 'M12'],
      closeShots: ['M03', 'M12'],
      cameraSides: [
        { side: 'south', count: 3 },
        { side: 'east', count: 1 }
      ],
      images: [
        { path: 'heroes/vera-front.png', view: 'front', label: 'Вера — Спереди', note: '' },
        { path: 'heroes/vera-sheet.png', view: 'sheet', label: 'Вера — Лист', note: SHEET_NOTE },
        { path: 'heroes/vera-face.png', view: 'face', label: 'Вера — Лицо', note: 'Без шапки, волосы мокрые после дождя.' }
      ],
      savedLook: 'ready'
    },
    {
      entity: 'gate',
      name: 'Старые ворота',
      kind: 'location',
      shots: ['M01', 'M07'],
      closeShots: [],
      cameraSides: [{ side: 'north', count: 2 }],
      images: [{ path: 'locations/gate.png', view: '', label: 'Старые ворота', note: 'Вид с улицы днём.' }],
      savedLook: 'stale'
    },
    {
      entity: 'bicycle',
      name: 'Велосипед',
      kind: 'vehicle',
      shots: ['M12'],
      closeShots: ['M12'],
      cameraSides: [],
      images: [],
      savedLook: null
    }
  ]
};

const IMAGE_PATHS = Object.fromEntries(
  VIEW.rows.flatMap((row) => row.images.map((image, index) => [image.path, `${STORY_IMAGE_PATH}?entity=${row.entity}&index=${index}`]))
);

/** Обёртка: переходы из таблицы отмечаются строкой под ней. */
function EntityShotsStory({ dirty = false }: { dirty?: boolean }): ReactElement {
  const [action, setAction] = useState('');
  return (
    <Stack spacing={1}>
      <EntityShotsPanel
        project={PROJECT}
        revision={null}
        imagePaths={IMAGE_PATHS}
        kindLabel={(kind) => KINDS[kind] ?? kind}
        leaveDisabledReason={dirty ? castTexts.saveFirst : null}
        onOpenEntity={(entity) => setAction(`card:${entity}`)}
        onOpenSources={(entity) => setAction(`sources:${entity}`)}
      />
      <Typography variant="caption" data-testid="story-action">
        {action}
      </Typography>
    </Stack>
  );
}

/** Запросы таблицы в последней истории: раскрытие блока перечитывает её. */
let reads = 0;

function shotsOptions(view: EntityShotsView): StoryOptions {
  return {
    app: { online: true, aiAccess: storyAccess },
    createApi: () => {
      reads = 0;
      return createStoryApi({
        scenarioWorkflow: {
          entityShots: async () => {
            reads++;
            return structuredClone(view);
          }
        }
      });
    }
  };
}

const meta = {
  title: 'Кастинг/Сущности по планам',
  component: EntityShotsStory,
  tags: ['!autodocs'],
  parameters: { songframe: shotsOptions(VIEW), controls: { disable: true } }
} satisfies Meta<typeof EntityShotsStory>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Раскрывает блок и ждёт таблицу. */
async function open(canvasElement: HTMLElement) {
  const canvas = within(canvasElement);
  await expect(await canvas.findByText(texts.withoutImages({ count: 1 }))).toBeVisible();
  await userEvent.click(canvas.getByRole('button', { name: new RegExp(texts.title) }));
  return within(await canvas.findByRole('table', { name: texts.title }));
}

export const Table: Story = {
  name: 'Таблица · планы, крупно, стороны, изображения и образ',
  tags: ['!autodocs', 'ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const table = await open(canvasElement);
    // Раскрытие перечитывает таблицу: изображения могли измениться на «Исходниках».
    await waitFor(() => expect(reads).toBeGreaterThanOrEqual(2));
    await expect(table.getByRole('columnheader', { name: texts.columns.look })).toBeVisible();
    await expect(table.getByText(texts.shotCount({ count: 4 }))).toBeVisible();
    await expect(table.getByText(texts.side({ side: scenarioTexts.viewpoint.sides.south, count: 3 }))).toBeVisible();
    await expect(table.getByText(texts.side({ side: scenarioTexts.viewpoint.sides.north, count: 2 }))).toBeVisible();
    // Подпись под миниатюрой — вид; без вида — подпись изображения; примечание целиком — в подсказке.
    await expect(table.getByText(REFERENCE_VIEW_LABELS.sheet)).toBeVisible();
    await expect(table.getByText(REFERENCE_VIEW_LABELS.face)).toBeVisible();
    const gate = table.getByRole('figure', { name: 'Старые ворота. Вид с улицы днём.' });
    await expect(within(gate).getByText('Старые ворота')).toBeVisible();
    const sheet = table.getByRole('figure', { name: `Вера — Лист. ${SHEET_NOTE}` });
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.hover(within(sheet).getByRole('button'));
    await expect(await body.findByRole('tooltip', {}, { timeout: 2000 })).toHaveTextContent(SHEET_NOTE);
    await userEvent.unhover(within(sheet).getByRole('button'));
    // Миниатюра открывает просмотр изображений сущности с этого изображения: листаются только её изображения.
    await userEvent.click(within(sheet).getByRole('button'));
    const gallery = await body.findByRole('dialog');
    await expect(gallery).toHaveTextContent(`${texts.galleryKind} · 2 / 3`);
    await expect(within(gallery).getByRole('img')).toHaveAttribute('src', window.api.shell.fileUrl(IMAGE_PATHS['heroes/vera-sheet.png']));
    await userEvent.keyboard('{ArrowRight}');
    await expect(within(gallery).getByRole('img')).toHaveAttribute('src', window.api.shell.fileUrl(IMAGE_PATHS['heroes/vera-face.png']));
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument());
    await expect(table.getByText(savedLooksTexts.status.ready)).toBeVisible();
    await expect(table.getByText(savedLooksTexts.status.stale)).toBeVisible();
    // Переход к «Исходникам» — у каждой сущности; без изображений — ещё и предупреждение.
    for (const { name } of VIEW.rows) await expect(table.getByRole('button', { name: texts.openSourcesFor({ name }) })).toBeEnabled();
    await expect(table.getByText(texts.noImages)).toBeVisible();
    await userEvent.click(table.getByRole('button', { name: texts.openSourcesFor({ name: 'Вера' }) }));
    await expect(canvas.getByTestId('story-action')).toHaveTextContent('sources:vera');
    await userEvent.click(table.getByRole('button', { name: texts.openSourcesFor({ name: 'Велосипед' }) }));
    await expect(canvas.getByTestId('story-action')).toHaveTextContent('sources:bicycle');
    await userEvent.click(table.getByRole('button', { name: texts.openEntity({ name: 'Старые ворота' }) }));
    await expect(canvas.getByTestId('story-action')).toHaveTextContent('card:gate');
    // Коды планов — ссылки на план в «Сценарии»; M12 у Веры и у велосипеда — и в планах, и среди крупных.
    const links = table.getAllByRole('link', { name: componentsTexts.shot.openPlan({ shot: 'M12', title: componentsTexts.shot.pages.scenario.title }) });
    await expect(links).toHaveLength(4);
    for (const link of links) await expect(link).toHaveAttribute('href', '/project/scenario?shot=M12');
  }
};

export const NoScenes: Story = {
  name: 'Без сценария · планов нет, изображения видны',
  parameters: {
    songframe: shotsOptions({
      hasScenes: false,
      rows: VIEW.rows.map((row) => ({ ...row, shots: [], closeShots: [], cameraSides: [], savedLook: null }))
    })
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const table = await open(canvasElement);
    await expect(canvas.getByText(texts.noScenes)).toBeVisible();
    await expect(table.getAllByText(texts.shotCount({ count: 0 }))).toHaveLength(3);
    // Модель не принимает образы — столбца «Образ» нет.
    await expect(table.queryByRole('columnheader', { name: texts.columns.look })).not.toBeInTheDocument();
  }
};

export const UnsavedCast: Story = {
  name: 'Несохранённый кастинг · переходы на другие страницы выключены',
  args: { dirty: true },
  play: async ({ canvasElement }) => {
    const table = await open(canvasElement);
    await expect(table.queryByRole('link')).not.toBeInTheDocument();
    await expect(table.getByRole('button', { name: texts.openSourcesFor({ name: 'Вера' }) })).toBeDisabled();
    // Карточка на этой же странице открывается и с несохранёнными правками.
    await expect(table.getByRole('button', { name: texts.openEntity({ name: 'Вера' }) })).toBeEnabled();
  }
};
