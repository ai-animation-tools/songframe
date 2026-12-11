import { checksTexts } from '@shared/texts/checks';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { CheckId, CheckInfo, JobInfo, ReviewInfo, ShotProduction } from '@shared/types';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';
import { RequestScope } from '../../hooks/requestScope';
import type { CheckOutcome } from './types';
import { selectShot, type ShotSelection } from './shot-selection';

const JOB_KINDS = new Set(['check', 'review', 'tool']);

type ReadingSource = 'checks' | 'shots' | 'jobs' | 'reviews';
/** Последний снимок каждого источника принадлежит одному проекту; ошибка не стирает успешные данные. */
interface ReadingData {
  project: string;
  checks: CheckInfo[];
  shots: ShotProduction[];
  jobs: JobInfo[];
  reviews: ReviewInfo[];
  shotsRead: boolean;
  errors: Partial<Record<ReadingSource, string>>;
}

/** Неизвестный список планов отличается от успешно прочитанного пустого сценария. */
function emptyReading(project: string): ReadingData {
  return { project, checks: [], shots: [], jobs: [], reviews: [], shotsRead: false, errors: {} };
}

/** Загружает данные панели, отслеживает задания и сохраняет параметры запуска. */
export function useChecksPage() {
  const { state, notify, describeError } = useApp();
  const project = state?.current ?? '';
  const [reading, setReading] = useState(() => emptyReading(project));
  // Данные прежнего проекта не показываются даже на первом render до исполнения эффектов.
  const { checks, jobs, reviews, shots, shotsRead, errors: readErrors } = reading.project === project ? reading : emptyReading(project);
  const scopes = useRef({
    project: new RequestScope(),
    checks: new RequestScope(),
    shots: new RequestScope(),
    jobs: new RequestScope(),
    reviews: new RequestScope()
  }).current;
  for (const scope of Object.values(scopes)) scope.update(project);
  const [strict, setStrict] = useState(false);
  const [next, setNext] = useState(false);
  const [planOnly, setPlanOnly] = useState(false);
  const [selection, setSelection] = useState<ShotSelection & { project: string }>({ project, selected: [], anchor: null });
  const [openReview, setOpenReview] = useState<ReviewInfo | null>(null);
  const [deletingReview, setDeletingReview] = useState<string | null>(null);
  const removingReview = useRef(false);
  // Ref блокирует второй вызов ещё до render; token не позволяет старому finally снять новый старт.
  const startingRef = useRef<{ project: string; token: object | null }>({ project, token: null });
  if (startingRef.current.project !== project) startingRef.current = { project, token: null };
  const [startingRequest, setStartingRequest] = useState<object | null>(null);
  const starting = startingRef.current.token !== null && startingRef.current.token === startingRequest;
  /** Последнее задание каждой проверки: по нему строка показывает итог. */
  const [lastJob, setLastJob] = useState<Record<string, string>>({});

  // Готовый ID из первого списка ещё не означает, что страница покажет его итог.
  // Владение возникает после running или привязки к конкретной строке проверки.
  const observed = useRef({ project, ids: new Set<string>() });
  if (observed.current.project !== project) observed.current = { project, ids: new Set<string>() };
  for (const job of jobs) {
    if (job.project === project && (job.status === 'running' || Object.values(lastJob).includes(job.id))) observed.current.ids.add(job.id);
  }
  useJobResultOwner(project, '/project/checks', [...observed.current.ids]);

  /** Каждый источник сохраняет последний успешный ответ; новый запрос отзывает оба исхода прежнего чтения. */
  const read = useCallback(
    async <S extends ReadingSource>(source: S, action: () => Promise<ReadingData[S]>): Promise<ReadingData[S] | null> => {
      const inProject = scopes.project.capture(project);
      if (!inProject()) return null;
      const scope = scopes[source];
      scope.invalidate();
      const latest = scope.capture(project);
      const current = (): boolean => inProject() && latest();
      try {
        const value = await action();
        if (!current()) return null;
        setReading((previous) => {
          const base = previous.project === project ? previous : emptyReading(project);
          return { ...base, [source]: value, shotsRead: source === 'shots' || base.shotsRead, errors: { ...base.errors, [source]: undefined } };
        });
        return value;
      } catch (error) {
        if (current()) {
          const reason = describeError(error);
          setReading((previous) => {
            const base = previous.project === project ? previous : emptyReading(project);
            return { ...base, errors: { ...base.errors, [source]: reason } };
          });
        }
        return null;
      }
    },
    [project, scopes, describeError]
  );
  const loadJobs = useCallback(() => read('jobs', async () => (await window.api.jobs.list()).filter((j) => JOB_KINDS.has(j.kind))), [read]);
  const loadReviews = useCallback(() => read('reviews', () => window.api.checks.listReviews(project)), [project, read]);
  const refresh = useCallback(async (): Promise<void> => {
    await Promise.all([
      read('checks', () => window.api.checks.list()),
      read('shots', async () => (await window.api.production.view(project)).shots),
      loadJobs(),
      loadReviews()
    ]);
  }, [project, read, loadJobs, loadReviews]);

  useEffect(() => {
    void refresh();
    return () => {
      // Возврат к прежнему пути и размонтирование не возвращают владение старым ответам.
      for (const scope of Object.values(scopes)) scope.invalidate();
    };
  }, [refresh, scopes]);

  const running = jobs.some((j) => j.status === 'running');
  // Идущая сборка пробы: её ход показывает панель пробы под кнопкой запуска.
  const reviewJob = jobs.find((j) => j.kind === 'review' && j.status === 'running') ?? null;
  useEffect(() => {
    if (!running) return;
    const current = scopes.project.capture(project);
    const handle = setInterval(async () => {
      const before = jobs.filter((j) => j.status === 'running').map((j) => j.id);
      const after = await loadJobs();
      if (!after || !current()) return;
      const finished = before.filter((id) => after.find((j) => j.id === id)?.status !== 'running');
      if (finished.length) {
        await loadReviews();
        if (!current()) return;
        const failed = after.filter((j) => finished.includes(j.id) && j.status === 'failed');
        // Называем завершившиеся задания: страница запускает разные проверки, и общее «Задание завершено» не говорит, что именно готово.
        const titles = after.filter((j) => finished.includes(j.id)).map((j) => j.title);
        notify(failed.length ? checksTexts.jobsFailed(failed.map((j) => j.title)) : checksTexts.jobsDone(titles), failed.length ? 'warning' : 'success');
      }
    }, 1500);
    return () => clearInterval(handle);
  }, [running, jobs, loadJobs, loadReviews, notify, project, scopes]);

  const startScope = scopes.project.capture(project);
  const start = async (action: () => Promise<JobInfo>, checkId?: string): Promise<void> => {
    const current = startScope;
    if (!current() || startingRef.current.token || running) return;
    const token = {};
    startingRef.current = { project, token };
    setStartingRequest(token);
    try {
      const job = await action();
      if (!current()) return;
      if (checkId === 'all') {
        // В общем запуске итог принадлежит только проверкам, вошедшим в его шаги.
        setLastJob((prev) => ({
          ...prev,
          ...Object.fromEntries(checks.filter((c) => job.steps.some((step) => step.tool === c.tool)).map((c) => [c.id, job.id]))
        }));
      } else if (checkId) setLastJob((prev) => ({ ...prev, [checkId]: job.id }));
      // Ответ запуска уже подтверждает задание: отказ следующего чтения не открывает окно для повтора.
      setReading((previous) => {
        const base = previous.project === project ? previous : emptyReading(project);
        return { ...base, jobs: [job, ...base.jobs.filter((item) => item.id !== job.id)] };
      });
      await loadJobs();
    } catch (error) {
      if (current()) notify(describeError(error), 'error');
    } finally {
      if (startingRef.current.token === token) {
        startingRef.current.token = null;
        if (current()) setStartingRequest(null);
      }
    }
  };

  const runAll = (): Promise<void> => start(() => window.api.checks.runAll(project, { strict, next }), 'all');

  const options = (id: CheckId): { strict?: boolean; next?: boolean } => (id === 'lint' ? { strict } : id === 'status' ? { next } : {});
  // Список прочитан для этой страницы, тогда как сводка проекта могла остаться от момента до создания сценария.
  const scenesReady = shots.length > 0;
  const byId = useMemo(() => new Map(jobs.map((j) => [j.id, j])), [jobs]);

  /** Итог проверки: по её собственному заданию или по шагу общего задания. */
  const outcome = (check: CheckInfo): CheckOutcome | null => {
    const job = byId.get(lastJob[check.id]);
    if (!job) return null;
    const step = job.steps.length > 1 ? job.steps.find((s) => s.tool === check.tool) : job.steps[0];
    // Прерванное закрытием программы задание для итога проверки равно неудачному.
    if (!step) return { job, status: job.status === 'interrupted' ? 'failed' : job.status, code: job.code };
    // После остановки задания незапущенные шаги больше не выполняются.
    const stepStatus = step.status === 'pending' ? (job.status === 'running' ? 'running' : 'skipped') : step.status;
    return { job, status: stepStatus, code: step.code };
  };

  // Выбор и начало диапазона принадлежат текущему проекту; удалённые планы не отправляются в сборку.
  const selected = selection.project === project ? shots.filter((shot) => selection.selected.includes(shot.id)).map((shot) => shot.id) : [];
  const toggleShot = (id: string, extend = false): void =>
    setSelection((previous) => ({
      project,
      ...selectShot(
        previous.project === project ? previous : { selected: [], anchor: null },
        shots.map((shot) => shot.id),
        id,
        extend
      )
    }));
  const clearSelection = (): void => setSelection({ project, selected: [], anchor: null });

  const buildReview = (): Promise<void> =>
    start(async () => {
      const job = await window.api.checks.buildReview(project, { shots: selected, planOnly });
      return job;
    });

  /** Удаляется только выбранная пара MP4 и рецепта; закрываем плеер до обращения к файлу. */
  const removeReview = async (review: ReviewInfo): Promise<void> => {
    if (removingReview.current) return;
    removingReview.current = true;
    setDeletingReview(review.video);
    setOpenReview((current) => (current?.video === review.video ? null : current));
    try {
      await window.api.checks.removeReview(project, review.video);
      setReading((current) => (current.project === project ? { ...current, reviews: current.reviews.filter((item) => item.video !== review.video) } : current));
      await loadReviews();
      notify(checksTexts.reviewRemoved, 'success');
    } catch (error) {
      notify(describeError(error), 'error');
    } finally {
      removingReview.current = false;
      setDeletingReview(null);
    }
  };

  return {
    project,
    checks,
    jobs,
    reviews,
    shots,
    shotsRead,
    readErrors,
    refresh,
    strict,
    next,
    planOnly,
    selected,
    openReview,
    deletingReview,
    running,
    starting,
    reviewJob,
    scenesReady,
    setStrict,
    setNext,
    setPlanOnly,
    clearSelection,
    setOpenReview,
    loadJobs,
    loadReviews,
    runAll,
    outcome,
    toggleShot,
    buildReview,
    removeReview,
    runCheck: (check: CheckInfo) => start(() => window.api.checks.run(project, check.id, options(check.id)), check.id),
    updateViews: (check: CheckInfo) => start(() => window.api.checks.updateViews(project), check.id),
    openDirectory: (dir: string) => window.api.shell.openPath(dir).catch((error) => notify(describeError(error), 'error'))
  };
}
