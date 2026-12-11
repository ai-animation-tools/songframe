/**
 * Состояние страницы «Эффекты»: снимок effects.view, выбранный план (?shot=), черновик цепочки
 * эффектов каждого плана, превью кадра «до» и «после», задание рендера и снятие эффекта.
 * Черновик живёт в странице до «Применить»: Go пишет рецепт только вместе с готовым роликом;
 * dirtyShots — планы с непримененным черновиком (смена плана спрашивает подтверждение).
 * Превью пересчитывается с задержкой после правки; поздний ответ прежнего запроса отбрасывается.
 * На весь экран кадр запрашивается в полном размере ролика.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { JobInfo } from '@shared/types';
import { editableSteps, mergeSteps, sameSteps, type EffectShot, type EffectStep, type EffectsView } from '@shared/effects';
import { effectsTexts as texts } from '@shared/texts/effects';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';
import { RequestScope } from '../../hooks/requestScope';

/** Ширина кадра превью: вдвое меньше кадра ролика, этого хватает для подбора на глаз. */
export const PREVIEW_WIDTH = 960;
/** Ширина кадра на весь экран — полный кадр ролика: при уменьшении зерно усредняется. */
export const FULL_WIDTH = 1920;
/** Задержка пересчёта превью после правки: ввод числа не запускает кадр на каждой цифре. */
export const PREVIEW_DELAY_MS = 350;
const JOB_POLL_MS = 1000;

export type PreviewMode = 'after' | 'before';

export function useEffectsPage() {
  const { state, notify, describeError } = useApp();
  const project = state?.current ?? '';
  const [params, setParams] = useSearchParams();
  const [view, setView] = useState<EffectsView | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [drafts, setDrafts] = useState<Record<string, EffectStep[]>>({});
  // Локальный ошибочный текст отсутствует в числовом рецепте, но тоже запрещает применение и требует сброса.
  const [invalidFields, setInvalidFields] = useState<Record<string, Record<string, true>>>({});
  const [editorRevisions, setEditorRevisions] = useState<Record<string, Record<string, number>>>({});
  const [frames, setFrames] = useState<Record<string, number>>({});
  const [mode, setMode] = useState<PreviewMode>('after');
  // Кадр открыт на весь экран: превью запрашивается в полном размере.
  const [full, setFull] = useState(false);
  const [preview, setPreview] = useState<{ key: string; url: string | null; error: string | null; loading: boolean }>({
    key: '',
    url: null,
    error: null,
    loading: false
  });
  // Связь задания с планом берём у effects.view до исчезновения jobId из завершённого снимка.
  const [jobs, setJobs] = useState<Record<string, JobInfo>>({});

  useJobResultOwner(
    project,
    '/project/effects',
    loadError
      ? []
      : Object.values(jobs)
          .filter((job) => job.project === project)
          .map((job) => job.id)
  );
  const observed = useRef(new Map<string, string>());
  const announced = useRef(new Set<string>());
  const scope = useRef(new RequestScope()).current;
  scope.update(project);
  const loadVersion = useRef(0);
  const [pending, setPending] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  // Пока снимается эффект, плеер ролика с эффектом убран: в Windows открытый файл не удалить.
  const [releasing, setReleasing] = useState(false);
  const current = useRef(project);
  current.current = project;

  const load = useCallback(async () => {
    const valid = scope.capture(project);
    const version = ++loadVersion.current;
    try {
      const next = await window.api.effects.view(project);
      if (!valid() || version !== loadVersion.current) return;
      for (const shot of next.shots) if (shot.jobId && !announced.current.has(shot.jobId)) observed.current.set(shot.jobId, shot.shot);
      setView(next);
      setLoadError(null);
    } catch (failure) {
      if (valid() && version === loadVersion.current) setLoadError(describeError(failure));
    }
  }, [describeError, project, scope]);

  useEffect(() => {
    setView(null);
    setDrafts({});
    setInvalidFields({});
    setEditorRevisions({});
    setFrames({});
    setJobs({});
    setPending(false);
    setReleasing(false);
    setActionError(null);
    setLoadError(null);
    observed.current.clear();
  }, [project]);

  const shots = useMemo(() => view?.shots ?? [], [view]);
  const requested = params.get('shot');
  const selected: EffectShot | null = shots.find((shot) => shot.shot === requested) ?? shots[0] ?? null;
  const select = useCallback(
    (shot: string) => {
      setActionError(null);
      setParams(
        (previous) => {
          const next = new URLSearchParams(previous);
          next.set('shot', shot);
          return next;
        },
        { replace: true }
      );
    },
    [setParams]
  );

  const saved = useMemo(() => (selected ? editableSteps(selected.steps) : []), [selected]);
  const draft = selected ? (drafts[selected.shot] ?? saved) : [];
  const invalidParameters = !!selected && Object.keys(invalidFields[selected.shot] ?? {}).length > 0;
  const dirty = !!selected && (!sameSteps(draft, saved) || invalidParameters);
  // Планы с непримененным черновиком: отметка на карточке и вопрос при смене плана.
  const dirtyShots = useMemo(
    () =>
      new Set(
        shots
          .filter(
            (shot) => Object.keys(invalidFields[shot.shot] ?? {}).length > 0 || (drafts[shot.shot] && !sameSteps(drafts[shot.shot], editableSteps(shot.steps)))
          )
          .map((shot) => shot.shot)
      ),
    [drafts, invalidFields, shots]
  );
  const frame = selected ? Math.min(frames[selected.shot] ?? Math.floor(selected.frames / 2), Math.max(0, selected.frames - 1)) : 0;

  const change = (steps: EffectStep[]): void => {
    if (selected) setDrafts((value) => ({ ...value, [selected.shot]: steps }));
  };
  const selectedShot = selected?.shot;
  /** Ключи полей принадлежат своему плану; повторный отчёт того же флага не запускает ещё один рендер. */
  const fieldValidity = useCallback(
    (field: string, valid: boolean): void => {
      if (!selectedShot || current.current !== project) return;
      setInvalidFields((previous) => {
        const fields = previous[selectedShot] ?? {};
        if (!!fields[field] === !valid) return previous;
        const next = { ...fields };
        if (valid) delete next[field];
        else next[field] = true;
        return { ...previous, [selectedShot]: next };
      });
    },
    [project, selectedShot]
  );
  /** Явный сброс или копирование заменяет и строку поля, даже если его прежнее число совпало с новым. */
  const resetEditors = (effects: string[]): void => {
    if (!selectedShot) return;
    setEditorRevisions((previous) => {
      const next = { ...previous[selectedShot] };
      for (const effect of effects) next[effect] = (next[effect] ?? 0) + 1;
      return { ...previous, [selectedShot]: next };
    });
    setInvalidFields((previous) => ({
      ...previous,
      [selectedShot]: Object.fromEntries(
        Object.entries(previous[selectedShot] ?? {}).filter(([field]) => !effects.some((effect) => field.startsWith(`${effect}:`)))
      )
    }));
  };
  const setFrame = (value: number): void => {
    if (selected) setFrames((frames) => ({ ...frames, [selected.shot]: value }));
  };

  // Превью: «до» — кадр без эффектов, «после» — с черновиком. Ключ запроса отличает поздние ответы.
  const previewSteps = mode === 'before' ? [] : draft;
  const width = full ? FULL_WIDTH : PREVIEW_WIDTH;
  const previewKey = selected && !selected.problem ? JSON.stringify([project, selected.shot, frame, previewSteps, width]) : '';
  useEffect(() => {
    if (!previewKey || !selected) {
      setPreview({ key: '', url: null, error: null, loading: false });
      return;
    }
    let active = true;
    setPreview((value) => ({ ...value, key: previewKey, loading: true }));
    const timer = setTimeout(() => {
      window.api.effects
        .preview(project, selected.shot, previewSteps, frame, width)
        .then((url) => {
          if (active) setPreview({ key: previewKey, url, error: null, loading: false });
        })
        .catch((failure: unknown) => {
          if (active) setPreview({ key: previewKey, url: null, error: describeError(failure), loading: false });
        });
    }, PREVIEW_DELAY_MS);
    return () => {
      active = false;
      clearTimeout(timer);
    };
    // previewKey включает проект, план, кадр, шаги и ширину: остальные зависимости из него следуют.
    // eslint-disable-next-line react-hooks/exhaustive-deps -- шаги черновика — новый массив на каждом рендере, сравнивается их JSON в ключе.
  }, [previewKey]);

  // Опрос принадлежит проекту, а не выбранной карточке: ошибки соседних планов тоже видны.
  // Следующий цикл начинается после ответа; cleanup и поколение проекта отзывают поздние ответы.
  useEffect(() => {
    const valid = scope.capture(project);
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async (): Promise<void> => {
      try {
        await load();
        if (!active || !valid()) return;
        let completed = false;
        for (const [id, shot] of observed.current) {
          const info = await window.api.jobs.get(id).catch((failure: unknown) => {
            if (active && valid()) setLoadError(describeError(failure));
            return null;
          });
          if (!active || !valid()) return;
          if (!info) continue;
          setJobs((previous) => ({ ...previous, [shot]: info }));
          if (info.status !== 'running') {
            observed.current.delete(id);
            completed = true;
            if (!announced.current.has(id)) {
              announced.current.add(id);
              if (info.status === 'done') notify(texts.applied, 'success');
              else notify(info.error || info.title, 'error');
            }
          }
        }
        if (completed) await load();
      } catch (failure) {
        if (active && valid()) setLoadError(describeError(failure));
      } finally {
        if (active && valid()) timer = setTimeout(() => void poll(), JOB_POLL_MS);
      }
    };
    void poll();
    return () => {
      active = false;
      clearTimeout(timer);
      scope.invalidate();
    };
  }, [describeError, load, notify, project, scope]);

  const busy = pending || shots.some((shot) => !!shot.jobId) || Object.values(jobs).some((info) => info.status === 'running');
  const jobForShot = selected ? (jobs[selected.shot] ?? null) : null;

  const apply = async (): Promise<void> => {
    if (!selected || busy || invalidParameters) return;
    const valid = scope.capture(project);
    setPending(true);
    setActionError(null);
    try {
      const info = await window.api.effects.render(project, selected.shot, draft);
      if (!valid()) return;
      observed.current.set(info.id, selected.shot);
      setJobs((previous) => ({ ...previous, [selected.shot]: info }));
    } catch (failure) {
      if (valid()) setActionError(describeError(failure));
    } finally {
      if (valid()) setPending(false);
    }
  };

  const remove = async (): Promise<void> => {
    if (!selected || busy) return;
    const valid = scope.capture(project);
    setPending(true);
    setActionError(null);
    setReleasing(true);
    try {
      // Плеер успевает отпустить файл до удаления.
      await new Promise((resolve) => setTimeout(resolve, 0));
      const next = await window.api.effects.remove(project, selected.shot);
      if (!valid()) return;
      setView(next);
      setDrafts((value) => {
        const rest = { ...value };
        delete rest[selected.shot];
        return rest;
      });
      notify(texts.removed, 'success');
    } catch (failure) {
      if (valid()) setActionError(describeError(failure));
    } finally {
      if (valid()) {
        setPending(false);
        setReleasing(false);
      }
    }
  };

  const copyFrom = (source: EffectShot): void => {
    if (!selected || busy) return;
    change(
      mergeSteps(
        draft,
        editableSteps(source.steps),
        (view?.kinds ?? []).map((kind) => kind.id)
      )
    );
    resetEditors(editableSteps(source.steps).map((step) => step.effect));
    notify(texts.copied({ shot: source.shot }), 'info');
  };

  const reasons = {
    apply: busy
      ? texts.busy
      : invalidParameters
        ? texts.invalidParameters
        : !draft.length
          ? texts.noSteps
          : !dirty && selected?.applied && !selected.stale
            ? texts.noChanges
            : null,
    reset: busy ? texts.busy : !dirty ? texts.noChanges : null,
    remove: busy ? texts.busy : null
  };

  return {
    project,
    view,
    loadError,
    load,
    shots,
    selected,
    select,
    draft,
    dirty,
    dirtyShots,
    change,
    invalidFields: selected ? (invalidFields[selected.shot] ?? {}) : {},
    editorRevisions: selected ? (editorRevisions[selected.shot] ?? {}) : {},
    fieldValidity,
    reset: () => {
      if (!selected || busy) return;
      change(saved);
      resetEditors(draft.map((step) => step.effect));
    },
    resetStep: (effect: string) => {
      if (!selected || busy) return;
      change(draft.map((step) => (step.effect === effect ? { effect, given: {} } : step)));
      resetEditors([effect]);
    },
    frame,
    setFrame,
    mode,
    setMode,
    full,
    setFull,
    // Пока считается новый кадр, прежний остаётся на экране с признаком загрузки.
    preview: preview.key === previewKey ? preview : { ...preview, error: null, loading: !!previewKey },
    busy,
    job: jobForShot,
    actionError,
    releasing,
    reasons,
    apply,
    remove,
    copyFrom
  };
}
