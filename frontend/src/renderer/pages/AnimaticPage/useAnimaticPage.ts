import { animaticTexts } from '@shared/texts/animatic';
/** Загрузка сборки, наблюдение за заданиями и переходы плеера для страницы аниматика. */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { AnimaticShot, AnimaticView, JobInfo } from '@shared/types';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';

export function useAnimaticPage() {
  const { state, notify, describeError, refresh } = useApp();
  const project = state?.current ?? '';
  const [loadError, setLoadError] = useState<string | null>(null);
  const [view, setView] = useState<AnimaticView | null>(null);
  const [jobs, setJobs] = useState<JobInfo[]>([]);
  const lifetime = useRef({ project, active: false, viewSequence: 0, jobsSequence: 0 });
  const observedJobs = useRef<JobInfo[]>([]);
  useEffect(() => {
    const scope = { project, active: true, viewSequence: 0, jobsSequence: 0 };
    lifetime.current = scope;
    observedJobs.current = [];
    setJobs([]);
    setView(null);
    return () => {
      scope.active = false;
    };
  }, [project]);

  useJobResultOwner(project, '/project/animatic', loadError || !view ? [] : jobs.filter((job) => job.project === project).map((job) => job.id));
  const [time, setTime] = useState(0);
  const [params, setParams] = useSearchParams();
  const videoRef = useRef<HTMLVideoElement>(null);
  const requestedShot = params.get('shot');
  // До запуска, перемотки или выбора плана карточка показывает подсказку: в момент 0
  // первый план совпадал бы со временем, и подсказка не появлялась бы никогда.
  const [engaged, setEngaged] = useState(false);
  const engage = useCallback(() => setEngaged(true), []);

  /** Ответы принадлежат открытому проекту и последнему чтению: уход со страницы их отзывает. */
  const load = useCallback(async () => {
    const scope = lifetime.current;
    if (!scope.active || scope.project !== project) return;
    const sequence = ++scope.viewSequence;
    setLoadError(null);
    try {
      const next = await window.api.animatic.view(project);
      if (scope.active && sequence === scope.viewSequence) setView(next);
    } catch (error) {
      if (scope.active && sequence === scope.viewSequence) setLoadError(describeError(error));
    }
  }, [project, describeError]);
  const loadJobs = useCallback(async () => {
    const scope = lifetime.current;
    if (!scope.active || scope.project !== project) return;
    const sequence = ++scope.jobsSequence;
    try {
      const next = (await window.api.jobs.list()).filter((job) => job.kind === 'animatic' && job.project === project);
      if (!scope.active || sequence !== scope.jobsSequence) return;
      observedJobs.current = next;
      setJobs(next);
    } catch (error) {
      if (scope.active && sequence === scope.jobsSequence) notify(describeError(error), 'error');
    }
  }, [project, describeError, notify]);
  useEffect(() => {
    // Сначала фиксируем задания, затем читаем результат: завершение до первого списка
    // уже попадёт в view, а замеченное running продолжит наблюдаться до конечного статуса.
    let cancelled = false;
    void loadJobs().then(() => {
      if (!cancelled) return load();
    });
    return () => {
      cancelled = true;
    };
  }, [load, loadJobs]);

  const running = jobs.some((job) => job.project === project && job.status === 'running');
  useEffect(() => {
    if (!running) return;
    const scope = lifetime.current;
    let cancelled = false;
    let polling = false;
    // Восстановленное задание опрашивается без повторного запуска; чужие проекты не блокируют сборку.
    const update = async (): Promise<void> => {
      if (polling) return;
      polling = true;
      const sequence = ++scope.jobsSequence;
      try {
        const before = observedJobs.current.filter((job) => job.status === 'running').map((job) => job.id);
        const next = (await window.api.jobs.list()).filter((job) => job.kind === 'animatic' && job.project === project);
        if (cancelled || !scope.active || sequence !== scope.jobsSequence) return;
        observedJobs.current = next;
        const finished = next.filter((job) => before.includes(job.id) && job.status !== 'running');
        if (finished.length) {
          await load();
          if (cancelled || !scope.active) return;
          await refresh();
          if (cancelled || !scope.active) return;
          const failed = finished.filter((job) => job.status === 'failed' || job.status === 'interrupted');
          notify(
            failed.length ? animaticTexts.jobFailed({ title: failed[0].title }) : animaticTexts.jobReady({ title: finished[0].title }),
            failed.length ? 'error' : 'success'
          );
        }
        if (!cancelled && scope.active && sequence === scope.jobsSequence) setJobs(next);
      } catch (error) {
        if (!cancelled && scope.active && sequence === scope.jobsSequence) notify(describeError(error), 'error');
      } finally {
        polling = false;
      }
    };
    const handle = setInterval(() => void update(), 2000);
    return () => {
      cancelled = true;
      clearInterval(handle);
    };
  }, [running, project, load, refresh, notify, describeError]);

  const shots = useMemo(() => view?.shots ?? [], [view]);
  const current = useMemo(
    () =>
      !engaged
        ? null
        : (shots.find((s) => time >= s.start && time < s.end) ?? (shots.length > 0 && time >= shots[shots.length - 1].end ? shots[shots.length - 1] : null)),
    [engaged, shots, time]
  );
  // Журнал ведёт к сборке этого проекта: идущей или последней завершённой со сбоем.
  const projectJobs = jobs.filter((job) => job.project === project).sort((a, b) => b.startedAt.localeCompare(a.startedAt));
  const runningJob = projectJobs.find((job) => job.status === 'running') ?? null;
  const failedJob = projectJobs[0]?.status === 'failed' || projectJobs[0]?.status === 'interrupted' ? projectJobs[0] : null;
  const duration = view?.built?.duration ?? (shots.length ? shots[shots.length - 1].end : 0);

  const seek = (shot: AnimaticShot): void => {
    const video = videoRef.current;
    if (!video) return;
    video.currentTime = shot.start + 0.001;
    setTime(shot.start + 0.001);
    setEngaged(true);
    setParams({ shot: shot.id }, { replace: true });
  };

  // Ссылка может измениться без размонтирования страницы; ждём метаданные нового видео.
  const seekRequested = useCallback(() => {
    const shot = shots.find((item) => item.id === requestedShot);
    const video = videoRef.current;
    if (!shot || !video || video.readyState < 1) return;
    video.currentTime = shot.start + 0.001;
    setTime(shot.start + 0.001);
    setEngaged(true);
  }, [requestedShot, shots]);
  useEffect(() => {
    seekRequested();
  }, [seekRequested]);

  const build = async (planOnly: boolean): Promise<void> => {
    try {
      await window.api.animatic.build(project, planOnly);
      await loadJobs();
    } catch (error) {
      notify(describeError(error), 'error');
    }
  };

  const built = view?.built;
  const videoUrl = built?.videoPath ? `${window.api.shell.fileUrl(built.videoPath)}?v=${built.videoSha256 ?? built.builtAt}` : undefined;
  const openFolder = (): void => {
    if (!built?.videoPath) return;
    void window.api.shell.openPath(built.videoPath.replace(/[\\/][^\\/]+$/, '')).catch((error) => notify(describeError(error), 'error'));
  };

  return {
    loadError,
    view,
    jobs,
    time,
    videoRef,
    running,
    shots,
    current,
    engage,
    runningJob,
    failedJob,
    duration,
    seek,
    seekRequested,
    setTime,
    build,
    load,
    loadJobs,
    videoUrl,
    openFolder
  };
}
