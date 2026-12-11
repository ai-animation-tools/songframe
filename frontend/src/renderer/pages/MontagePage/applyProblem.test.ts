/** Известные редактору ограничения применения проверяются без API, файлов и медиапроцессов. */
import { describe, expect, it } from 'vitest';
import type { MontageDraft, MontageView } from '@shared/montage';
import { montageTexts } from '@shared/texts/montage';
import { applyProblem, initialDraft } from './model';

const view = (): MontageView => ({
  scenarioStatus: 'ready',
  fps: 24,
  trackPath: 'source/song.mp3',
  trackSha256: 'song',
  duration: 10,
  lyricLines: [],
  lyricProblem: null,
  scenesSha256: 'registry',
  manifestSha256: { M01: 'one', M02: 'two', M03: 'three' },
  saved: [],
  problems: [],
  scenes: ['M01', 'M02', 'M03'].map((id, index) => ({ id, title: id, startFrame: index * 24, endFrame: (index + 1) * 24 })),
  sources: ['M01', 'M02', 'M03'].map((scene) => ({
    id: scene,
    scene,
    title: scene,
    label: scene,
    path: `assets/shots/${scene}/video.mp4`,
    sha256: scene,
    kind: 'video',
    frames: 72,
    original: false
  }))
});
const setup = (): { draft: MontageDraft; catalog: MontageView } => {
  const catalog = view();
  return { catalog, draft: initialDraft(catalog, ['M01', 'M02'], catalog.trackPath!) };
};

describe('применимость монтажного черновика', () => {
  it('разрешает соседей с перенесённым внутренним стыком и сохранёнными внешними краями', () => {
    const { draft, catalog } = setup();
    draft.clips[0].source_end_frame_exclusive = 30;
    draft.clips[1].source_end_frame_exclusive = 18;
    expect(applyProblem(draft, catalog)).toBeNull();
  });
  it.each(['gap', 'reverse', 'repeat', 'missing'] as const)('отклоняет состав или порядок: %s', (kind) => {
    const { draft, catalog } = setup();
    if (kind === 'gap') draft.clips[1] = initialDraft(catalog, ['M03'], catalog.trackPath!).clips[0];
    if (kind === 'reverse') draft.clips.reverse();
    if (kind === 'repeat') draft.clips[1] = { ...draft.clips[0], id: 'copy' };
    if (kind === 'missing') catalog.scenes.shift();
    expect(applyProblem(draft, catalog)).toBe(montageTexts.applyNeighbours);
  });
  it.each(['start', 'end'] as const)('отклоняет сдвинутый внешний край: %s', (edge) => {
    const { draft, catalog } = setup();
    if (edge === 'start') {
      draft.audio.start_frame = 1;
      draft.clips[0].source_start_frame = 1;
    } else {
      draft.audio.end_frame_exclusive = 47;
      draft.clips[1].source_end_frame_exclusive = 23;
    }
    expect(applyProblem(draft, catalog)).toBe(montageTexts.applyOuterBounds);
  });
  it.each(['card', 'attempt'] as const)('отклоняет материал: %s', (kind) => {
    const { draft, catalog } = setup();
    if (kind === 'card') {
      draft.clips[0].kind = 'card';
      catalog.sources[0].kind = 'card';
    } else {
      catalog.sources[0].attempt = true;
      catalog.sources[0].original = true;
    }
    expect(applyProblem(draft, catalog)).toBe(montageTexts.applyAcceptedVideo);
  });
  it('разрешает полный оригинал принятого комплекта', () => {
    const { draft, catalog } = setup();
    catalog.sources[0].original = true;
    expect(applyProblem(draft, catalog)).toBeNull();
  });
  it.each(['track', 'clip', 'snapshot', 'unknown', 'length', 'review'] as const)('сохраняет прежнюю проверку: %s', (kind) => {
    const { draft, catalog } = setup();
    if (kind === 'track') delete draft.audio.source_sha256;
    if (kind === 'clip') delete draft.clips[0].source_sha256;
    if (kind === 'snapshot') draft.base_manifest_sha256.M01 = 'old';
    if (kind === 'unknown') draft.clips[0].source_frames = null;
    if (kind === 'length') draft.audio.end_frame_exclusive = 47;
    if (kind === 'review') catalog.blockedReason = 'Сценарий требует утверждения';
    expect(applyProblem(draft, catalog)).not.toBeNull();
  });
});
