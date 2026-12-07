import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, within } from 'storybook/test';
import { productionTexts } from '@shared/texts/production';
import type { ProductionComposition } from '@shared/production-workflow';
import { CompositionPanel } from './CompositionPanel';

const texts = productionTexts.composition;

function composition(digest: string): ProductionComposition {
  return {
    enabled: true,
    digest,
    phases: ['start'],
    viewpoint: { location: 'pier', side: 'south', size: 'wide', camera: { start: [0, 0] }, subjects: [] },
    scheme: { id: 's1', location: 'pier', title: 'Причал', objects: [] },
    heights: {},
    vehicles: [],
    sizes: {},
    frames: [{ phase: 'start', path: '/story/composition-start.png', version: digest }]
  };
}

const meta = {
  title: 'Производство/Схема композиции/Снимок',
  component: CompositionPanel,
  args: { composition: composition('digest-1'), onToggle: () => undefined }
} satisfies Meta<typeof CompositionPanel>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Снимок перерисован под тем же именем файла после смены точки съёмки: версия — его отпечаток, адрес миниатюры другой. */
export const VersionInUrl: Story = {
  name: 'Миниатюра · версия снимка в адресе',
  play: async ({ canvasElement }) => {
    const image = await within(canvasElement).findByAltText(texts.phases.start);
    await expect(image.getAttribute('src')).toContain('?v=digest-1');
  }
};

export const NewVersionAfterViewpointChange: Story = {
  name: 'Миниатюра · после смены точки съёмки адрес новый',
  args: { composition: composition('digest-2') },
  play: async ({ canvasElement }) => {
    const image = await within(canvasElement).findByAltText(texts.phases.start);
    const src = image.getAttribute('src') ?? '';
    await expect(src).toContain('?v=digest-2');
    await expect(src).not.toContain('digest-1');
  }
};
