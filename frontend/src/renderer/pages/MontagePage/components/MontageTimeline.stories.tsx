/** Выбранный и соседний клипы проверяются вместе: контраст надписей нужен на обоих оттенках primary. */
import { useState } from 'react';
import { Stack, Typography } from '@mui/material';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, userEvent, within } from 'storybook/test';
import { montageTexts } from '@shared/texts/montage';
import { dragMusicFromZero, montageDraft } from '../../../testing/montageStories';
import { MontageTimeline } from './MontageTimeline';
function TimelineStory({ empty = false }: { empty?: boolean }) {
  const [draft, setDraft] = useState(() => {
    const initial = montageDraft();
    return empty ? { ...initial, clips: [], audio: { ...initial.audio, start_frame: 0, end_frame_exclusive: 0 } } : initial;
  });
  const [selected, setSelected] = useState<string | null>('M01');
  const [frame, setFrame] = useState(0);
  return (
    <Stack spacing={2}>
      <MontageTimeline
        draft={draft}
        duration={5}
        trackUrl={null}
        lyricLines={[]}
        lyricProblem={null}
        frame={frame}
        selected={selected}
        onSelect={setSelected}
        onSeek={setFrame}
        onChange={setDraft}
        onDropSource={() => undefined}
        onMove={() => undefined}
      />
      <Typography role="status">
        Выбрано: {selected}. Длительности: {draft.clips.map((clip) => clip.source_end_frame_exclusive - clip.source_start_frame).join(', ')}. Кадр: {frame}.
        {empty ? ` Музыка: ${draft.audio.start_frame}–${draft.audio.end_frame_exclusive}.` : ''}
      </Typography>
    </Stack>
  );
}
const meta = { title: 'Монтаж/Таймлайн', component: TimelineStory, tags: ['!autodocs'] } satisfies Meta<typeof TimelineStory>;
export default meta;
type Story = StoryObj<typeof meta>;
export const SelectedAndAdjacent: Story = {
  name: 'Выбранный и соседний клип · читаемые подписи в обеих темах',
  tags: ['ci'],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole('status')).toHaveTextContent('Выбрано: M01. Длительности: 45, 45.');
    await expect(canvas.getAllByText(montageTexts.videoClipLength(45))).toHaveLength(2);
    // Надписи пропускают указатель к области клипа: выбираем тот же контейнер, что получает реальный клик.
    await userEvent.click(canvas.getByText('M02').closest<HTMLElement>('[draggable]')!);
    // Выбор плана переводит плеер к его началу, иначе звук остаётся на прежнем плане.
    await expect(canvas.getByRole('status')).toHaveTextContent('Выбрано: M02. Длительности: 45, 45. Кадр: 45.');
    await userEvent.click(canvas.getByText('M01').closest<HTMLElement>('[draggable]')!);
    await expect(canvas.getByRole('status')).toHaveTextContent('Выбрано: M01. Длительности: 45, 45. Кадр: 0.');
  }
};
export const FirstMusicSelection: Story = {
  name: 'Пустая волна · первое выделение с нуля',
  args: { empty: true },
  play: async ({ canvasElement }) => {
    const status = within(canvasElement).getByRole('status');
    await expect(status).toHaveTextContent('Музыка: 0–0.');
    await dragMusicFromZero(canvasElement.querySelector('canvas')!);
    await expect(status).toHaveTextContent('Музыка: 0–10.');
  }
};
