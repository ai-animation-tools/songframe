/** Синтетические события проверяют границу полей и подтверждения без DOM, кодеков и Wails. */
import { Children, isValidElement, type ComponentProps, type ReactElement, type ReactNode } from 'react';
import { TextField } from '@mui/material';
import { describe, expect, it, vi } from 'vitest';
import type { MontageDraft, MontageView } from '@shared/montage';
import { montageTexts } from '@shared/texts/montage';
import { MontageAudioRange } from './components/MontageAudioRange';
import { MontageApplyDialog } from './components/MontageApplyDialog';
import { ActionButton } from '../../components/ActionButton';
import type { ConfirmationDialog } from '../../components/ConfirmationDialog';

vi.mock('../../hooks/useProjectFps', () => ({ useProjectFps: () => 24 }));
const draft = (): MontageDraft => ({
  schema_version: 1,
  name: 'Проба',
  audio: { path: 'source/song.wav', source_sha256: 'track', start_frame: 0, end_frame_exclusive: 24 },
  clips: [
    {
      id: 'M01',
      scene: 'M01',
      path: 'assets/shots/M01/video.mp4',
      kind: 'video',
      source_sha256: 'video',
      source_frames: 48,
      source_start_frame: 0,
      source_end_frame_exclusive: 24
    }
  ],
  base_scenes_sha256: 'registry',
  base_manifest_sha256: { M01: 'manifest' }
});
const view = (): MontageView => ({
  scenarioStatus: 'ready',
  fps: 24,
  trackPath: 'source/song.wav',
  trackSha256: 'track',
  duration: 10,
  scenesSha256: 'registry',
  manifestSha256: { M01: 'manifest' },
  scenes: [{ id: 'M01', title: 'План', startFrame: 0, endFrame: 24 }],
  sources: [
    {
      id: 'video',
      scene: 'M01',
      title: 'План',
      label: 'Принятое',
      path: 'assets/shots/M01/video.mp4',
      sha256: 'video',
      kind: 'video',
      frames: 48,
      original: false
    }
  ],
  saved: [],
  problems: [],
  lyricLines: [],
  lyricProblem: null
});
/** Дерево предметного компонента ещё хранит обработчики: вызываем именно их, не копию логики поля. */
function elements(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  return Children.toArray(node).flatMap((child) =>
    isValidElement<Record<string, unknown>>(child) ? [child, ...elements(child.props.children as ReactNode)] : []
  );
}

describe('граница полей музыки', () => {
  it.each([false, true])('доступность и поздний blur согласованы при disabled=%s', (disabled) => {
    const onChange = vi.fn();
    const tree = elements(MontageAudioRange({ draft: draft(), trackFrames: 240, disabled, onChange }));
    const fields = tree.filter((element) => element.type === TextField);
    expect(fields).toHaveLength(2);
    for (const field of fields) {
      expect(field.props.disabled).toBe(disabled);
      (field.props.onBlur as (event: { target: { value: string } }) => void)({ target: { value: '12' } });
    }
    const fit = tree.find((element) => element.type === ActionButton)!;
    expect(fit.props.disabled).toBe(disabled);
    (fit.props.onClick as () => void)();
    expect(onChange).toHaveBeenCalledTimes(disabled ? 0 : 3);
  });
});

describe('применимость открытого подтверждения', () => {
  it('переоценивает изменённый материал и границы, не оставляет прежнее разрешение', () => {
    const currentDraft = draft();
    const currentView = view();
    const render = (busy = false) =>
      MontageApplyDialog({ open: true, draft: currentDraft, view: currentView, busy, onClose: vi.fn(), onApply: vi.fn() }) as ReactElement<
        ComponentProps<typeof ConfirmationDialog>
      >;
    expect(render().props.confirmDisabled).toBe(false);
    currentView.sources[0].attempt = true;
    expect(render().props.confirmDisabled).toBe(true);
    expect(render().props.confirmDisabledReason).toBe(montageTexts.applyAcceptedVideo);
    currentView.sources[0].attempt = false;
    currentDraft.audio.start_frame = 1;
    currentDraft.clips[0].source_start_frame = 1;
    expect(render().props.confirmDisabledReason).toBe(montageTexts.applyOuterBounds);
    expect(render(true).props.confirmDisabled).toBe(true);
  });
});
