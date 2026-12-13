/** Выбранные байты, старые черновики и повторный выбор проверяются без файлов и медиадекодера. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import type { MontageDraft, MontageSource, MontageView } from '@shared/montage';
import { montageTexts } from '@shared/texts/montage';
import { historyReducer, initialDraft, projectMediaUrl, selectClipSource, reselectDraftSource, selectedSourceProblem, selectCurrentTrack } from './model';
import { MontagePreview } from './components/MontagePreview';

const source: MontageSource = {
  id: 's1',
  scene: 'M01',
  title: 'План',
  label: 'Принятое',
  path: 'assets/shots/M01/video.mp4',
  sha256: 'clip-v2',
  kind: 'video',
  frames: 120,
  original: false
};
const view: MontageView = {
  scenarioStatus: 'ready',
  fps: 24,
  trackPath: 'source/current.mp3',
  trackSha256: 'track-v2',
  duration: 10,
  lyricLines: [],
  lyricProblem: null,
  scenes: [{ id: 'M01', title: 'План', startFrame: 0, endFrame: 48 }],
  sources: [source],
  scenesSha256: 'registry',
  manifestSha256: { M01: 'manifest' },
  saved: [],
  problems: []
};
const current = (): MontageDraft => initialDraft(view, ['M01'], view.trackPath!);
afterEach(() => vi.unstubAllGlobals());

describe('версии выбранных материалов монтажа', () => {
  it('новая проба закрепляет версии песни и клипа из каталога', () => {
    const value = current();
    expect(value.audio.source_sha256).toBe('track-v2');
    expect(value.clips[0].source_sha256).toBe('clip-v2');
    expect(selectedSourceProblem(value, view)).toBeNull();
  });

  it.each(['missing', 'changed'] as const)('версия клипа %s блокирует его использование без изменения черновика', (mode) => {
    const value = current();
    if (mode === 'missing') delete value.clips[0].source_sha256;
    else value.clips[0].source_sha256 = 'clip-v1';
    const before = JSON.stringify(value);
    expect(selectedSourceProblem(value, view)).toBe('sourceVersionRequired');
    expect(JSON.stringify(value)).toBe(before);
  });

  it.each(['missing', 'changed'] as const)('явный выбор песни исправляет %s версию и сохраняет окна и расширения', (mode) => {
    const value = current();
    value.audio = { ...value.audio, start_frame: 17, end_frame_exclusive: 65, ...{ note: 'пользовательская заметка' } };
    if (mode === 'missing') delete value.audio.source_sha256;
    else value.audio.source_sha256 = 'track-v1';
    expect(selectedSourceProblem(value, view)).toBe('trackVersionRequired');
    const selected = selectCurrentTrack(value, view);
    expect(selected.audio).toEqual({ ...value.audio, path: view.trackPath, source_sha256: 'track-v2' });
    expect(selected.clips).toBe(value.clips);
    expect(value.audio.source_sha256).not.toBe('track-v2');
  });

  it('явный повторный выбор клипа сохраняет монтажные окна и чужие поля', () => {
    const previous = { ...current().clips[0], source_start_frame: 9, source_end_frame_exclusive: 57, note: 'сохранить' };
    const next = selectClipSource(previous, source);
    expect(next).toEqual({ ...previous, source_sha256: source.sha256, source_frames: source.frames });
  });

  it.each([undefined, 'clip-v1'])('метаданные текущей версии не обогащают старую версию %s', (sha256) => {
    const value = current();
    value.clips[0].source_sha256 = sha256;
    value.clips[0].source_frames = null;
    const next = historyReducer({ past: [], present: value, future: [] }, { type: 'metadata', path: source.path, frames: 100, sha256: source.sha256 });
    expect(next.present.clips[0]).toEqual(value.clips[0]);
    expect(next.present.clips[0].source_frames).toBeNull();
  });

  it('метаданные своей версии не присваивают и не меняют отпечаток', () => {
    const value = current();
    const next = historyReducer({ past: [], present: value, future: [] }, { type: 'metadata', path: source.path, frames: 100, sha256: source.sha256 });
    expect(next.present.clips[0].source_frames).toBe(100);
    expect(next.present.clips[0].source_sha256).toBe(source.sha256);
  });

  it('повторный выбор обновляет только снимок своей сцены и сохраняет окна с реестром', () => {
    const value = current();
    value.base_scenes_sha256 = 'old-registry';
    value.base_manifest_sha256 = { M01: 'old-manifest', M02: 'keep-other' };
    value.clips[0].source_start_frame = 11;
    value.clips[0].source_end_frame_exclusive = 59;
    const next = reselectDraftSource(value, { ...source, sha256: 'new-version' }, 'shown-manifest');
    expect(next.base_manifest_sha256).toEqual({ M01: 'shown-manifest', M02: 'keep-other' });
    expect(next.base_scenes_sha256).toBe('old-registry');
    expect(next.clips[0]).toMatchObject({ source_sha256: 'new-version', source_start_frame: 11, source_end_frame_exclusive: 59 });
    expect(value.base_manifest_sha256.M01).toBe('old-manifest');
  });

  it('короткий повторно выбранный материал требует исправить окна без автоматической обрезки', () => {
    const value = current();
    const shortSource = { ...source, frames: 10 };
    value.clips[0] = selectClipSource(value.clips[0], shortSource);
    const end = value.clips[0].source_end_frame_exclusive;
    expect(selectedSourceProblem(value, { ...view, sources: [shortSource] })).toBe('sourceBoundsRequired');
    const metadata = historyReducer({ past: [], present: value, future: [] }, { type: 'metadata', path: source.path, frames: 10, sha256: source.sha256 });
    expect(metadata.present.clips[0].source_end_frame_exclusive).toBe(end);
    expect(metadata.present.clips[0].source_frames).toBe(10);
  });

  it('короткая текущая песня требует исправить окно после явного выбора', () => {
    const value = selectCurrentTrack(current(), view);
    expect(selectedSourceProblem(value, { ...view, duration: 1 })).toBe('audioPastEnd');
    expect(value.audio.end_frame_exclusive).toBe(48);
  });

  it.each([
    [48, 47, 2, null],
    [47, 48, 2, 'sourceBoundsRequired'],
    [null, 48, 2, null],
    [null, 47, 2, 'sourceBoundsRequired'],
    [48, 48, 47 / 24, 'audioPastEnd'],
    [47, 47, 47 / 24, 'audioPastEnd']
  ] as const)('окно 0–48 при длине видео в каталоге %s, в черновике %s и песне %s с', (frames, saved, duration, reason) => {
    const value = current();
    value.clips[0].source_frames = saved;
    expect(selectedSourceProblem(value, { ...view, duration, sources: [{ ...source, frames }] })).toBe(reason);
  });

  it('без версии не создаёт URL, а с версией добавляет отдельный query sha256', () => {
    const fileUrl = vi.fn((path: string) => `https://synthetic.invalid/file?path=${encodeURIComponent(path)}`);
    vi.stubGlobal('window', { api: { shell: { fileUrl } } });
    expect(projectMediaUrl('/project', source.path)).toBeUndefined();
    expect(fileUrl).not.toHaveBeenCalled();
    const url = new URL(projectMediaUrl('/project', source.path, source.sha256)!);
    expect(url.searchParams.get('sha256')).toBe(source.sha256);
  });

  it.each([
    ['/proj\\take', '/proj\\take/source/track.mp3'],
    ['/proj\\', '/proj\\/source/track.mp3'],
    ['C:\\proj\\take\\', 'C:\\proj\\take\\source/track.mp3']
  ])('сохраняет каталог %s в пути материала монтажа', (project, expected) => {
    const fileUrl = vi.fn(() => 'https://synthetic.invalid/file');
    vi.stubGlobal('window', { api: { shell: { fileUrl } } });
    expect(projectMediaUrl(project, 'source/track.mp3', source.sha256)).toBeDefined();
    expect(fileUrl).toHaveBeenCalledWith(expected);
  });

  it('плеер старого черновика не открывает видео, карточку и песню без сохранённой версии', () => {
    const value = current();
    delete value.audio.source_sha256;
    delete value.clips[0].source_sha256;
    value.clips[0].kind = 'card';
    const markup = renderToStaticMarkup(
      createElement(MontagePreview, {
        fps: 24,
        project: '/project',
        draft: value,
        trackUrl: 'https://synthetic.invalid/song',
        frame: 0,
        seekVersion: 0,
        selectedClipId: value.clips[0].id,
        loop: false,
        volume: 100,
        onPreferences: () => {},
        onFrame: () => {},
        onMetadata: () => {},
        onTrackFrames: () => {},
        suspended: false
      })
    );
    expect(markup).not.toContain('src=');
    expect(markup).not.toContain('<audio');
    expect(markup).toContain(montageTexts.sourcesNeedSelection);
  });
});
