/** Границы размеченных областей сверяются с пикселями синтетического PNG при разном масштабе. */
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { ProductionSheet } from '@shared/production-workflow';
import { commonTexts } from '@shared/texts/common';
import { componentsTexts } from '@shared/texts/components';
import { productionTexts } from '@shared/texts/production';
import { sheetPreviewTexts as texts } from '@shared/texts/sheet-preview';
import { createStoryApi } from '../../../testing/storybook';
import { SheetPreview } from './SheetPreview';

const meta = {
  title: 'Производство/Просмотр листа',
  component: SheetPreview,
  tags: ['!autodocs', 'ci'],
  parameters: { controls: { disable: true } }
} satisfies Meta<typeof SheetPreview>;
export default meta;
type Story = StoryObj<typeof meta>;
type Frame = [number, number, number, number];

const width = 1200;
const height = 800;
const materials = ['Место действия', 'Одежда', 'Лицо героя', 'Транспорт', 'Предмет в руке'];
const colors = ['#316a89', '#ac6150', '#558464', '#965982', '#b78127'];

/** Цветные области есть в самом файле, подсветку рисует только интерфейс. */
function sample(frames: Frame[]): string {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const paint = canvas.getContext('2d')!;
  paint.fillStyle = '#ded9cc';
  paint.fillRect(0, 0, width, height);
  frames.forEach(([x, y, w, h], i) => {
    paint.fillStyle = colors[i];
    paint.fillRect(x, y, w, h);
  });
  return canvas.toDataURL();
}

function preview(frames: Frame[]): Story {
  const sheet: ProductionSheet = {
    path: '/mock/лист.png',
    notes: 'Сверьте назначение каждого фрагмента.',
    panels: frames.map(([x, y, w, h], index) => ({
      x: x / width,
      y: y / height,
      width: w / width,
      height: h / height,
      role: materials[index],
      source: `вид-${index + 1}.png`
    }))
  };
  return {
    args: { sheet },
    parameters: {
      songframe: {
        createApi: () => {
          const png = sample(frames);
          return createStoryApi({ shell: { fileUrl: () => png } });
        }
      }
    },
    play: async ({ canvasElement }) => {
      const screen = within(canvasElement.ownerDocument.body);
      const thumb = within(canvasElement).getByRole('button', { name: componentsTexts.gallery.openLarge({ label: productionTexts.sheet.label }) });
      await userEvent.click(thumb);
      const dialog = await screen.findByRole('dialog', { name: productionTexts.sheet.label });
      const view = within(dialog);
      const slider = view.getByRole('slider', { name: componentsTexts.imageZoom.label });
      await waitFor(() => expect(slider).toBeEnabled());
      const check = (frame: Frame) => {
        const image = view.getByRole('img').getBoundingClientRect();
        const rect = dialog.querySelector('[data-sheet-panel]')!.getBoundingClientRect();
        const [x, y, w, h] = frame;
        expect(rect.left - image.left).toBeCloseTo((image.width * x) / width, 0);
        expect(rect.top - image.top).toBeCloseTo((image.height * y) / height, 0);
        expect(rect.width).toBeCloseTo((image.width * w) / width, 0);
        expect(rect.height).toBeCloseTo((image.height * h) / height, 0);
      };
      for (const [index, frame] of frames.entries()) {
        const radio = view.getByRole('radio', { name: new RegExp(texts.panel(index + 1)) });
        await userEvent.click(radio);
        await expect(radio).toBeChecked();
        await waitFor(() => check(frame));
      }
      slider.focus();
      await userEvent.keyboard('{End}');
      await waitFor(() => expect(dialog.querySelector('[data-zoom-value]')).toHaveAttribute('data-zoom-value', '300'));
      await waitFor(() => check(frames.at(-1)!));
      await userEvent.click(view.getByRole('radio', { name: texts.all }));
      await expect(dialog.querySelector('[data-sheet-panel]')).toBeNull();
      await userEvent.click(view.getByRole('button', { name: commonTexts.close }));
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
      await expect(thumb).toHaveFocus();
    }
  };
}
export const FourPanels: Story = {
  name: 'Четыре панели · границы и масштаб',
  ...preview([
    [0, 0, 600, 400],
    [600, 0, 600, 400],
    [0, 400, 600, 400],
    [600, 400, 600, 400]
  ])
};
export const FreeLayout: Story = {
  name: 'Пять панелей · свободная компоновка и отступы',
  ...preview([
    [18, 30, 480, 490],
    [515, 60, 650, 210],
    [706, 301, 420, 453],
    [70, 545, 302, 230],
    [409, 561, 231, 173]
  ])
};
