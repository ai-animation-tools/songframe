import { secondsToFrames } from '@shared/video';
import { montageTexts } from '@shared/texts/montage';
import type { MontageClip, MontageDraft, MontageScene, MontageSource, MontageView } from '@shared/montage';
import { joinPath } from '../../format';

export const clipLength = (clip: MontageClip): number => clip.source_end_frame_exclusive - clip.source_start_frame;
export const montageLength = (clips: MontageClip[]): number => clips.reduce((sum, clip) => sum + clipLength(clip), 0);
const clamp = (value: number, min: number, max: number): number => Math.max(min, Math.min(max, Math.round(value)));

/** Все операции работают в целых кадрах; промежутков и неявного стоп-кадра в монтаже нет. */
export function trimClip(clips: MontageClip[], id: string, edge: 'start' | 'end', delta: number): MontageClip[] {
  return clips.map((clip) => {
    if (clip.id !== id) return clip;
    // У карточки нет временной шкалы исходника: меняется только длительность показа от кадра 0.
    if (clip.kind === 'card')
      return {
        ...clip,
        source_start_frame: 0,
        source_end_frame_exclusive: Math.max(1, Math.round(clip.source_end_frame_exclusive + (edge === 'start' ? -delta : delta)))
      };
    return edge === 'start'
      ? { ...clip, source_start_frame: clamp(clip.source_start_frame + delta, 0, clip.source_end_frame_exclusive - 1) }
      : {
          ...clip,
          source_end_frame_exclusive: clamp(
            clip.source_end_frame_exclusive + delta,
            clip.source_start_frame + 1,
            clip.source_frames ?? clip.source_end_frame_exclusive
          )
        };
  });
}

/** Общий стык передаёт кадры соседу: сумма длительностей и внешние края остаются прежними. */
export function rollCut(clips: MontageClip[], leftId: string, delta: number): MontageClip[] {
  const index = clips.findIndex((clip) => clip.id === leftId);
  if (index < 0 || index >= clips.length - 1) return clips;
  const left = clips[index];
  const right = clips[index + 1];
  const shift = clamp(
    delta,
    Math.max(1 - clipLength(left), right.kind === 'card' ? -Infinity : -right.source_start_frame),
    Math.min(left.kind === 'card' ? Infinity : (left.source_frames ?? left.source_end_frame_exclusive) - left.source_end_frame_exclusive, clipLength(right) - 1)
  );
  return clips.map((clip, i) =>
    i === index
      ? { ...clip, source_end_frame_exclusive: clip.source_end_frame_exclusive + shift }
      : i === index + 1
        ? clip.kind === 'card'
          ? { ...clip, source_end_frame_exclusive: clip.source_end_frame_exclusive - shift }
          : { ...clip, source_start_frame: clip.source_start_frame + shift }
        : clip
  );
}

export function slipClip(clips: MontageClip[], id: string, delta: number): MontageClip[] {
  return clips.map((clip) => {
    if (clip.id !== id || clip.kind === 'card') return clip;
    const shift = clamp(delta, -clip.source_start_frame, (clip.source_frames ?? clip.source_end_frame_exclusive) - clip.source_end_frame_exclusive);
    return { ...clip, source_start_frame: clip.source_start_frame + shift, source_end_frame_exclusive: clip.source_end_frame_exclusive + shift };
  });
}

export function moveClip(clips: MontageClip[], id: string, before: string | null): MontageClip[] {
  const clip = clips.find((item) => item.id === id);
  if (!clip || before === id) return clips;
  const rest = clips.filter((item) => item.id !== id);
  const index = before === null ? rest.length : rest.findIndex((item) => item.id === before);
  return [...rest.slice(0, index < 0 ? rest.length : index), clip, ...rest.slice(index < 0 ? rest.length : index)];
}

/**
 * Новый фрагмент на дорожке. Первый берёт музыку своей сцены; пока длина музыки равна длине дорожки,
 * следующие продлевают её вперёд, иначе плеер оставался бы на участке первого плана. Вручную
 * заданное расхождение длин не трогаем: его показывает панель, а подгоняет явная кнопка.
 */
export function addClip(draft: MontageDraft, clip: MontageClip, before: string | null, scene: MontageScene | undefined): MontageDraft {
  const clips = moveClip([...draft.clips, clip], clip.id, before);
  const { audio } = draft;
  if (!draft.clips.length)
    return { ...draft, clips, audio: { ...audio, start_frame: scene?.startFrame ?? 0, end_frame_exclusive: scene?.endFrame ?? clipLength(clip) } };
  if (audio.end_frame_exclusive - audio.start_frame !== montageLength(draft.clips)) return { ...draft, clips };
  return { ...draft, clips, audio: { ...audio, end_frame_exclusive: audio.start_frame + montageLength(clips) } };
}

export function sourceClip(source: MontageSource, length: number): MontageClip {
  return {
    id: source.scene,
    scene: source.scene,
    path: source.path,
    source_sha256: source.sha256,
    kind: source.kind,
    source_start_frame: 0,
    source_end_frame_exclusive: Math.max(1, Math.min(length, source.frames ?? length)),
    source_frames: source.frames
  };
}

/** Повторный выбор сохраняет монтажные окна и расширения, меняя только выбранный материал и его длину. */
export function selectClipSource(previous: MontageClip, source: MontageSource): MontageClip {
  return { ...previous, path: source.path, kind: source.kind, source_sha256: source.sha256, source_frames: source.frames };
}

/** Явный повторный выбор обновляет снимок только своей сцены; реестр и остальные окна не перебазируются. */
export function reselectDraftSource(draft: MontageDraft, source: MontageSource, manifestSha256: string | undefined): MontageDraft {
  return {
    ...draft,
    clips: draft.clips.map((clip) => (clip.scene === source.scene ? selectClipSource(clip, source) : clip)),
    base_manifest_sha256: manifestSha256 ? { ...draft.base_manifest_sha256, [source.scene]: manifestSha256 } : draft.base_manifest_sha256
  };
}

/** Путь источника сравнивается без учёта разделителей: ссылка приходит из другой страницы или ОС. */
export function samePath(a: string, b: string): boolean {
  return a.replaceAll('\\', '/') === b.replaceAll('\\', '/');
}

export function initialDraft(view: MontageView, selected: string[], trackPath: string, preferred: Record<string, string> = {}): MontageDraft {
  const scenes = view.scenes.filter((scene) => selected.includes(scene.id));
  const clips = scenes.flatMap((scene) => {
    const sources = view.sources.filter((source) => source.scene === scene.id);
    // Начальная проба повторяет текущий монтаж сцены, включая ранее выбранную обрезку.
    // Полный original выбирается явно, когда для новой склейки нужен дополнительный запас.
    // Со страницы производства проба открывается с результатом попытки этой сцены.
    const wanted = preferred[scene.id];
    const source =
      (wanted ? sources.find((item) => samePath(item.path, wanted)) : undefined) ??
      sources.find((item) => item.kind === 'video' && !item.original) ??
      sources.find((item) => item.original) ??
      sources[0];
    return source ? [sourceClip(source, scene.endFrame - scene.startFrame)] : [];
  });
  const start = scenes[0]?.startFrame ?? 0;
  return {
    schema_version: 1,
    name: montageTexts.defaultName,
    audio: { path: trackPath, source_sha256: view.trackSha256 ?? undefined, start_frame: start, end_frame_exclusive: scenes.at(-1)?.endFrame ?? start },
    clips,
    base_scenes_sha256: view.scenesSha256,
    base_manifest_sha256: { ...view.manifestSha256 }
  };
}

/** Без сохранённой версии выбранный путь не становится воспроизводимым источником. */
export function projectMediaUrl(project: string, relative: string, sha256?: string): string | undefined {
  if (!sha256) return undefined;
  const url = window.api.shell.fileUrl(joinPath(project, relative));
  return `${url}${url.includes('?') ? '&' : '?'}sha256=${encodeURIComponent(sha256)}`;
}

/** Ключ причины выбирает полную подпись в словаре. Краткая подпись зависит от той же причины, даже если сообщения совпадают. */
type SourceProblem = 'trackVersionRequired' | 'audioPastEnd' | 'sourceVersionRequired' | 'sourceBoundsRequired';

/** Старый черновик остаётся редактируемым, но текущий каталог не подменяет выбранные байты. */
export function selectedSourceProblem(draft: MontageDraft, view: MontageView): SourceProblem | null {
  if (!draft.audio.source_sha256 || draft.audio.path !== view.trackPath || draft.audio.source_sha256 !== view.trackSha256) return 'trackVersionRequired';
  if (view.duration !== null && draft.audio.end_frame_exclusive > secondsToFrames(view.duration, view.fps)) return 'audioPastEnd';
  for (const clip of draft.clips) {
    const source = view.sources.find(
      (source) => source.scene === clip.scene && source.kind === clip.kind && samePath(source.path, clip.path) && source.sha256 === clip.source_sha256
    );
    if (!clip.source_sha256 || !source) return 'sourceVersionRequired';
    // Как в Go, при неизвестной длине в каталоге учитываем метаданные только совпавшей версии.
    const frames = source.frames ?? clip.source_frames;
    if (clip.kind === 'video' && frames !== null && clip.source_end_frame_exclusive > frames) return 'sourceBoundsRequired';
  }
  return null;
}

/** Проверяем известные редактору условия до диалога и повторно перед отправкой.
 * Целостность комплектов и фактические байты окончательно проверяет Go под общей границей проекта.
 */
export function applyProblem(draft: MontageDraft, view: MontageView): string | null {
  if (view.blockedReason) return view.blockedReason;
  const sourceProblem = selectedSourceProblem(draft, view);
  if (sourceProblem) return montageTexts[sourceProblem];
  if (!draft.clips.length) return montageTexts.addClipRequired;
  if (draft.clips.some((clip) => clip.kind === 'video' && clip.source_frames === null)) return montageTexts.awaitVideoLength;
  const length = montageLength(draft.clips);
  const audioLength = draft.audio.end_frame_exclusive - draft.audio.start_frame;
  if (length !== audioLength) return montageTexts.lengthMismatch({ audioLength, length });
  if (draft.base_scenes_sha256 !== view.scenesSha256 || draft.clips.some((clip) => draft.base_manifest_sha256[clip.scene] !== view.manifestSha256[clip.scene]))
    return montageTexts.staleApply;
  for (const clip of draft.clips) {
    const source = view.sources.find(
      (source) => source.scene === clip.scene && source.kind === clip.kind && samePath(source.path, clip.path) && source.sha256 === clip.source_sha256
    );
    // Рабочий original ещё не принят: флаг original сам по себе не разрешает применение.
    if (clip.kind !== 'video' || !source || source.attempt) return montageTexts.applyAcceptedVideo;
    if (clip.source_frames !== null && clip.source_end_frame_exclusive > clip.source_frames) return montageTexts.sourceBoundsRequired;
  }
  const positions = draft.clips.map((clip) => view.scenes.findIndex((scene) => scene.id === clip.scene));
  if (positions.some((position, index) => position < 0 || position !== positions[0] + index)) return montageTexts.applyNeighbours;
  if (draft.audio.start_frame !== view.scenes[positions[0]].startFrame || draft.audio.end_frame_exclusive !== view.scenes[positions.at(-1)!].endFrame)
    return montageTexts.applyOuterBounds;
  return null;
}

/** Явный повторный выбор меняет только версию песни, сохраняя окна и дополнительные поля. */
export function selectCurrentTrack(draft: MontageDraft, view: MontageView): MontageDraft {
  if (!view.trackPath || !view.trackSha256) return draft;
  return { ...draft, audio: { ...draft.audio, path: view.trackPath, source_sha256: view.trackSha256 } };
}

/** Время кадра «мм:сс:кк» на сетке fps проекта. */
export function frameLabel(frame: number, fps: number): string {
  const seconds = Math.floor(frame / fps);
  return `${Math.floor(seconds / 60)
    .toString()
    .padStart(2, '0')}:${(seconds % 60).toString().padStart(2, '0')}:${(frame % fps).toString().padStart(2, '0')}`;
}

export interface DraftHistory {
  past: MontageDraft[];
  present: MontageDraft;
  future: MontageDraft[];
}
export type HistoryAction =
  { type: 'commit' | 'reset'; draft: MontageDraft } | { type: 'undo' | 'redo' } | { type: 'metadata'; path: string; frames: number; sha256?: string };
export function historyReducer(state: DraftHistory, action: HistoryAction): DraftHistory {
  if (action.type === 'reset') return { past: [], present: action.draft, future: [] };
  if (action.type === 'commit')
    return JSON.stringify(state.present) === JSON.stringify(action.draft)
      ? state
      : { past: [...state.past.slice(-99), state.present], present: action.draft, future: [] };
  if (action.type === 'undo')
    return state.past.length ? { past: state.past.slice(0, -1), present: state.past.at(-1)!, future: [state.present, ...state.future] } : state;
  if (action.type === 'redo')
    return state.future.length ? { past: [...state.past, state.present], present: state.future[0], future: state.future.slice(1) } : state;
  if (action.type !== 'metadata') return state;
  // Метаданные своей версии уточняют только длину. Монтажные окна и неизвестные поля сохраняются даже у слишком короткого нового материала.
  const enrich = (draft: MontageDraft): MontageDraft => ({
    ...draft,
    clips: draft.clips.map((clip) =>
      clip.path !== action.path || !action.sha256 || clip.source_sha256 !== action.sha256
        ? clip
        : {
            ...clip,
            source_frames: action.frames
          }
    )
  });
  return { past: state.past.map(enrich), present: enrich(state.present), future: state.future.map(enrich) };
}
