import { montageTexts } from '@shared/texts/montage';
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react';
import type { MontageApi, MontageDraft, MontageSource, MontageView } from '@shared/montage';
import type { JobInfo } from '@shared/types';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';
import {
  addClip,
  applyProblem,
  clipLength,
  historyReducer,
  initialDraft,
  montageLength,
  sourceClip,
  selectedSourceProblem,
  selectCurrentTrack,
  reselectDraftSource
} from './model';
import { overlayOpen } from './useMontageRemove';
import { RequestScope } from '../../hooks/requestScope';

const EMPTY: MontageDraft = {
  schema_version: 1,
  name: montageTexts.defaultName,
  audio: { path: '', start_frame: 0, end_frame_exclusive: 0 },
  clips: [],
  base_scenes_sha256: '',
  base_manifest_sha256: {}
};
const api = (): MontageApi => (window.api as typeof window.api & { montage: MontageApi }).montage;

/** Ответы старого проекта не попадают в новый монтаж; черновик хранит исходные хеши до явного переоткрытия. */
export function useMontage(project: string, shots: string[], preferred: Record<string, string> = {}) {
  const { describeError, notify } = useApp();
  const alive = useRef(true);
  const requestId = useRef(0);
  const scope = useRef(new RequestScope()).current;
  scope.update(project);
  const context = useMemo(() => scope.capture(project), [scope, project]);
  const catalogVersion = useRef(0);
  const draftVersion = useRef(0);
  const refreshingSources = useRef<number | null>(null);
  const metadata = useRef<Record<string, number>>({});
  // Ошибка первого чтения заменяет страницу; после загрузки ошибки операций уходят в уведомления.
  const loaded = useRef(false);
  const [view, setView] = useState<MontageView | null>(null);
  const [sources, setSources] = useState<MontageSource[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [savedId, setSavedId] = useState<string | undefined>();
  const [baseline, setBaseline] = useState<MontageDraft>(EMPTY);
  const [history, dispatch] = useReducer(historyReducer, { past: [], present: EMPTY, future: [] });
  const [selected, setSelected] = useState<string | null>(null);
  const [frame, setFrame] = useState(0);
  const [seekVersion, setSeekVersion] = useState(0);
  const seek = (next: number): void => {
    setFrame(next);
    setSeekVersion((value) => value + 1);
  };
  const [job, setJob] = useState<JobInfo | null>(null);
  const operation = useRef(false);
  const locked = useRef(false);
  locked.current = busy || job?.status === 'running';
  const [jobAction, setJobAction] = useState<'export' | 'apply' | null>(null);
  const [video, setVideo] = useState<string | null>(null);

  useJobResultOwner(project, '/project/montage', job?.project === project && !error ? [job.id] : []);
  const [applyOpen, setApplyOpen] = useState(false);
  const draft = history.present;
  const snapshot = useCallback(
    (next: MontageDraft): MontageDraft => ({
      ...next,
      clips: next.clips.map((clip) => {
        const frames = metadata.current[`${clip.path}\0${clip.source_sha256}`];
        return frames
          ? {
              ...clip,
              source_frames: frames
            }
          : clip;
      })
    }),
    []
  );

  // Жест может завершиться после чтения метаданных. Его старый снимок получает длины той же
  // выбранной версии до записи истории; отмена и повтор меняют монтаж, а не знание об исходнике.
  const commit = useCallback(
    (next: MontageDraft) => {
      if (!alive.current || !context() || operation.current || locked.current) return;
      dispatch({ type: 'commit', draft: snapshot(next) });
    },
    [snapshot, context]
  );
  // История защищена у владельца, поэтому поздний обработчик кнопки или клавиши не обходит busy.
  const editHistory = useCallback(
    (action: { type: 'undo' | 'redo' }) => {
      if (!alive.current || !context() || operation.current || locked.current) return;
      dispatch(action);
    },
    [context]
  );

  /** scenes — сцены начальной пробы; по умолчанию выбранные при открытии страницы. */
  const load = useCallback(
    async (scenes: string[] = shots): Promise<void> => {
      const request = ++requestId.current;
      ++catalogVersion.current;
      ++draftVersion.current;
      setError(null);
      locked.current = true;
      setBusy(true);
      try {
        const next = await api().view(project);
        if (!alive.current || !context() || request !== requestId.current) return;
        setView(next);
        loaded.current = true;
        setSources(next.sources);
        const initial = snapshot(initialDraft(next, scenes, next.trackPath ?? '', preferred));
        dispatch({ type: 'reset', draft: initial });
        // Новая проба ещё не сохранена, но само открытие не является правкой.
        setBaseline(initial);
        setSavedId(undefined);
        setSelected(initial.clips[0]?.id ?? null);
        setFrame(0);
        // Открытие черновика — явная перемотка, даже если путь музыки и границы участка совпадают.
        setSeekVersion((value) => value + 1);
        // Сервис хранит связь экспорта в сеансе: возврат к странице восстанавливает
        // именно её задание и конечный MP4, независимо от заново открытого черновика.
        setJob(next.lastExport?.job ?? null);
        setJobAction(next.lastExport ? 'export' : null);
        setVideo(next.lastExport?.video ?? null);
      } catch (cause) {
        if (!alive.current || !context() || request !== requestId.current) return;
        if (loaded.current) notify(describeError(cause), 'error');
        else setError(describeError(cause));
      } finally {
        if (alive.current && context() && request === requestId.current) setBusy(false);
      }
    },
    [project, shots, preferred, snapshot, describeError, notify, context]
  );
  useEffect(() => {
    alive.current = true;
    void load();
    const catalogRequests = catalogVersion;
    const draftRequests = draftVersion;
    return () => {
      alive.current = false;
      requestId.current += 1;
      ++catalogRequests.current;
      ++draftRequests.current;
      refreshingSources.current = null;
    };
  }, [load]);

  /** После применения нужен новый каталог, даже если чтение по ошибке плеера ещё идёт. */
  const refreshSources = useCallback(
    async (applied = false): Promise<void> => {
      if (!alive.current || !context() || (!applied && refreshingSources.current !== null)) return;
      const request = ++catalogVersion.current;
      refreshingSources.current = request;
      try {
        const next = await api().view(project);
        if (!alive.current || !context() || request !== catalogVersion.current) return;
        setView(next);
        setSources(
          next.sources.map((source) => {
            const frames = metadata.current[`${source.path}\0${source.sha256}`];
            return frames ? { ...source, frames } : source;
          })
        );
        if (applied) notify(montageTexts.applied, 'success');
      } catch (cause) {
        if (alive.current && context() && request === catalogVersion.current) notify(describeError(cause), 'error');
      } finally {
        if (refreshingSources.current === request) refreshingSources.current = null;
      }
    },
    [project, context, notify, describeError]
  );

  const onMetadata = useCallback((path: string, frames: number, sha256?: string): void => {
    if (!alive.current || !sha256 || metadata.current[`${path}\0${sha256}`] === frames) return;
    metadata.current[`${path}\0${sha256}`] = frames;
    setSources((current) => current.map((source) => (source.path === path && source.sha256 === sha256 ? { ...source, frames } : source)));
    dispatch({ type: 'metadata', path, frames, sha256 });
  }, []);

  const operate = async (action: () => Promise<void>): Promise<void> => {
    if (!alive.current || !context() || operation.current || locked.current) return;
    const request = requestId.current;
    operation.current = true;
    setBusy(true);
    try {
      await action();
    } catch (cause) {
      // Панель и плеер закреплены, поэтому итог операции виден только в уведомлении.
      if (alive.current && context() && requestId.current === request) notify(describeError(cause), 'error');
    } finally {
      operation.current = false;
      if (alive.current && context() && requestId.current === request) setBusy(false);
    }
  };
  const save = (asNew = false): Promise<void> =>
    operate(async () => {
      const captured = draft;
      const saved = await api().save(project, captured, asNew ? undefined : savedId);
      if (!alive.current) return;
      setSavedId(saved.id);
      setBaseline(captured);
      setView((current) => (current ? { ...current, saved: [saved, ...current.saved.filter((item) => item.id !== saved.id)] } : current));
      notify(montageTexts.draftSaved, 'success');
    });
  // Переоткрытие обновляет материалы тех же сцен, что на дорожке; страница без выбранных сцен иначе
  // получала бы пустую дорожку. Границы и источники берутся заново из текущих принятых версий.
  const reopen = (): Promise<void> => load(draft.clips.length ? [...new Set(draft.clips.map((clip) => clip.scene))] : shots);
  const removeDraft = (): Promise<void> =>
    operate(async () => {
      const id = savedId;
      if (!id) return;
      await api().remove(project, id);
      if (!alive.current) return;
      setSavedId(undefined);
      setView((current) => (current ? { ...current, saved: current.saved.filter((item) => item.id !== id) } : current));
      notify(montageTexts.draftRemoved, 'success');
    });
  const open = (id: string): Promise<void> =>
    operate(async () => {
      const request = ++draftVersion.current;
      const catalog = ++catalogVersion.current;
      const [savedValue, next] = await Promise.all([api().load(project, id), api().view(project)]);
      if (!alive.current || !context() || request !== draftVersion.current) return;
      if (catalog === catalogVersion.current) {
        setView(next);
        setSources(next.sources);
      }
      const saved = snapshot(savedValue);
      dispatch({ type: 'reset', draft: saved });
      setSavedId(id);
      setBaseline(saved);
      setSelected(saved.clips[0]?.id ?? null);
      setFrame(0);
      // Открытие черновика — явная перемотка, даже если путь музыки и границы участка совпадают.
      setSeekVersion((value) => value + 1);
      setVideo(null);
      setJob(null);
    });
  // Итог задания сообщается один раз: при старте уже завершённого задания или на последнем опросе.
  const reportJob = useCallback(
    async (next: JobInfo, action: 'export' | 'apply'): Promise<void> => {
      if (next.status === 'failed' || next.status === 'interrupted') {
        const reason = next.error ?? montageTexts.jobDetails;
        notify(action === 'export' ? montageTexts.exportFailed(reason) : montageTexts.applyFailed(reason), 'error');
        return;
      }
      if (next.status !== 'done') return;
      if (action === 'export') {
        notify(montageTexts.exportReady, 'success');
        return;
      }
      await refreshSources(true);
    },
    [refreshSources, notify]
  );
  const exportVideo = (): Promise<void> =>
    operate(async () => {
      if (sourceReason) throw new Error(montageTexts[sourceReason]);
      const exported = await api().export(project, draft);
      if (!alive.current) return;
      setJob(exported.job);
      setJobAction('export');
      setVideo(exported.video);
      await reportJob(exported.job, 'export');
    });
  const apply = (): Promise<void> =>
    operate(async () => {
      if (!view) return;
      const problem = applyProblem(draft, view);
      if (problem) throw new Error(problem);
      const started = await api().apply(project, draft);
      if (!alive.current) return;
      setJob(started);
      setJobAction('apply');
      setVideo(null);
      setApplyOpen(false);
      await reportJob(started, 'apply');
    });
  const saveVideo = (): Promise<void> =>
    operate(async () => {
      if (!video) return;
      const path = await api().saveVideo(project, video);
      if (alive.current && path) notify(montageTexts.videoSaved(path), 'success');
    });

  const jobId = job?.id;
  const jobStatus = job?.status;
  useEffect(() => {
    if (!jobId || jobStatus !== 'running') return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async (): Promise<void> => {
      try {
        const next = await window.api.jobs.get(jobId);
        if (cancelled || !alive.current || !context()) return;
        if (!next) {
          notify(montageTexts.jobMissing, 'error');
          return;
        }
        if (next.status !== 'running' && jobAction) {
          await reportJob(next, jobAction);
          if (cancelled || !alive.current || !context()) return;
        }
        setJob(next);
        if (next.status !== 'running') return;
      } catch (cause) {
        if (!cancelled && alive.current && context()) notify(describeError(cause), 'error');
      }
      if (!cancelled) timer = setTimeout(() => void poll(), 1200);
    };
    timer = setTimeout(() => void poll(), 500);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [jobId, jobStatus, jobAction, notify, describeError, reportJob, context]);

  useEffect(() => {
    if (view?.scenarioStatus !== 'ready') return;
    const handler = (event: KeyboardEvent): void => {
      if (event.defaultPrevented || applyOpen || operation.current || locked.current || !(event.ctrlKey || event.metaKey) || event.altKey) return;
      if (overlayOpen()) return;
      if ((event.target as HTMLElement)?.closest('input, textarea, select, [contenteditable="true"]')) return;
      // Физическая клавиша, а не символ: в русской раскладке Ctrl+Z приходит как «я», Ctrl+Y — как «н».
      const redo = event.code === 'KeyY' || (event.code === 'KeyZ' && event.shiftKey);
      if (event.code !== 'KeyZ' && !redo) return;
      event.preventDefault();
      editHistory({ type: redo ? 'redo' : 'undo' });
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [applyOpen, editHistory, view?.scenarioStatus]);

  // Стабильный обработчик позволяет каталогу пропускать кадровые обновления плеера.
  const addSource = useCallback(
    (id: string, before: string | null = null): void => {
      const source = sources.find((item) => item.id === id);
      if (!source || !view) return;
      const existing = draft.clips.find((clip) => clip.scene === source.scene);
      const canonical = view.scenes.find((scene) => scene.id === source.scene);
      const clip = sourceClip(source, existing ? clipLength(existing) : canonical ? canonical.endFrame - canonical.startFrame : (source.frames ?? 1));
      if (existing) commit(reselectDraftSource(draft, source, view.manifestSha256[source.scene]));
      else commit(addClip(draft, clip, before, canonical));
      // При замене сохраняется id фрагмента на дорожке, поэтому выделение должно ссылаться на него же.
      setSelected(existing?.id ?? clip.id);
    },
    [sources, view, draft, commit]
  );
  const audioLength = draft.audio.end_frame_exclusive - draft.audio.start_frame;
  const length = montageLength(draft.clips);
  const stale =
    !!view &&
    (draft.base_scenes_sha256 !== view.scenesSha256 || draft.clips.some((clip) => draft.base_manifest_sha256[clip.scene] !== view.manifestSha256[clip.scene]));
  const unknown = draft.clips.some((clip) => clip.kind === 'video' && clip.source_frames === null);
  const sourceReason = view ? selectedSourceProblem(draft, view) : null;
  const sourceProblem = sourceReason ? montageTexts[sourceReason] : null;
  const trackNeedsSelection = sourceReason === 'trackVersionRequired';
  const exportProblem =
    sourceProblem ??
    (!draft.clips.length
      ? montageTexts.addClipRequired
      : !draft.audio.path
        ? montageTexts.noTrack
        : unknown
          ? montageTexts.awaitVideoLength
          : length !== audioLength
            ? montageTexts.lengthMismatch({ audioLength, length })
            : null);
  // Короткая причина для чипа панели; полный текст остаётся под дорожкой и в подсказке кнопки.
  const exportProblemLabel = sourceReason
    ? sourceReason === 'sourceBoundsRequired'
      ? montageTexts.sourceBoundsLabel
      : sourceReason === 'audioPastEnd'
        ? montageTexts.pastEndLabel
        : montageTexts.sourcesNeedSelection
    : !draft.clips.length
      ? montageTexts.noClips
      : !draft.audio.path
        ? montageTexts.noMusic
        : unknown
          ? montageTexts.waitingLength
          : length !== audioLength
            ? montageTexts.lengthsDiffer
            : null;
  return {
    project,
    view,
    sources,
    error,
    notify,
    busy,
    draft,
    history,
    commit,
    dispatch: editHistory,
    selected,
    setSelected,
    frame,
    setFrame,
    seek,
    seekVersion,
    savedId,
    // Прочитанная длительность видео уточняет и базу: метаданные не являются монтажной правкой.
    dirty: JSON.stringify(snapshot(baseline)) !== JSON.stringify(draft),
    save,
    open,
    load,
    reopen,
    removeDraft,
    addSource,
    onMetadata,
    refreshSources,
    exportVideo,
    apply,
    applyOpen,
    setApplyOpen,
    applyProblem: view ? applyProblem(draft, view) : montageTexts.addClipRequired,
    requestApply: () => {
      if (!operation.current && !locked.current && view && !applyProblem(draft, view)) setApplyOpen(true);
    },
    job,
    jobAction,
    video,
    exportReady: !!video && job?.status === 'done' && jobAction === 'export',
    saveVideo,
    stale,
    sourceProblem,
    trackNeedsSelection,
    useCurrentTrack: () => {
      if (view) commit(selectCurrentTrack(draft, view));
    },
    exportProblem,
    exportProblemLabel,
    length,
    audioLength
  };
}
