import { productionTexts } from '@shared/texts/production';
import { commonTexts } from '@shared/texts/common';
/** Состояние производства и действия выбранного пакета; платная отправка требует подтверждения снимка. */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import type { AcceptOptions, BrokenPackage, JobInfo, KeyframeNoteScope, PackageView, ProductionView, ShotProduction } from '@shared/types';
import { useApp } from '../../state';
import { useJobResultOwner } from '../../hooks/backgroundJobs';
import { VERDICT_LABELS, type ProductionFilter } from './constants';
import { defaultAttempt, initialAttempt } from './planPath';
import {
  decisionNoteKey,
  isQueuedPackage,
  regeneratedPackage,
  relocatedPackage,
  reviewMontageRoute,
  sendConfirmedRequest,
  acceptShownResult,
  acceptTargetFor,
  defaultAcceptOptions,
  withResultMedia,
  recutOptionsFor,
  recutTargetFor,
  withKitMedia,
  type AcceptTarget
} from './decisions';
import { completeInScope, RequestScope } from '../../hooks/requestScope';
import { useProjectFps } from '../../hooks/useProjectFps';
import { defaultShot } from '../../components/shotState';

interface OperationResult {
  job?: JobInfo;
  error?: string;
  running?: boolean;
  label?: string;
  /** Намерение от начала операции и показанный путь: поздний результат не заменяет новый выбор. */
  navigation?: () => boolean;
  initialPackage?: string;
}

// Один экземпляр формы владеет вводом, уточнениями источника и итогом своего задания.
interface AcceptanceForm {
  id: number;
  project: string;
  target: AcceptTarget;
  options: AcceptOptions;
  edited?: boolean;
  starting?: boolean;
  job?: JobInfo;
  error?: string;
}

// Завершённый ответ запуска не заменяется более старым снимком незавершённого опроса.
function operationJob(operation: OperationResult, jobs: JobInfo[]): JobInfo | undefined {
  return operation.job && operation.job.status !== 'running' ? operation.job : (jobs.find((job) => job.id === operation.job?.id) ?? operation.job);
}

export function useProductionPage() {
  const { state, refresh, notify, describeError } = useApp();
  const project = state?.current ?? '';
  const [loadError, setLoadError] = useState<string | null>(null);
  const [jobsError, setJobsError] = useState<string | null>(null);
  const [view, setView] = useState<ProductionView | null>(null);
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [selected, setSelected] = useState<string | null>(params.get('shot'));
  // Переход по ссылке ?shot= на уже открытой странице (например, со «Сцен» или из уведомления) выбирает новый план.
  const shotParam = params.get('shot');
  useEffect(() => {
    if (shotParam) setSelected(shotParam);
  }, [shotParam]);
  const [jobs, setJobs] = useState<JobInfo[]>([]);
  const [operations, setOperations] = useState<Record<string, OperationResult>>({});
  const announcedJobs = useRef(new Set<string>());
  const openedJobs = useRef(new Set<string>());
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busyPackages, setBusyPackages] = useState<string[]>([]);
  const [workflowBusy, setWorkflowBusy] = useState<Record<string, boolean>>({});
  const reportWorkflowBusy = useCallback(
    (dir: string, busy: boolean) => setWorkflowBusy((current) => (current[dir] === busy ? current : { ...current, [dir]: busy })),
    []
  );
  const [filter, setFilter] = useState<ProductionFilter>('all');
  const fps = useProjectFps();
  const [acceptForm, setAcceptForm] = useState<AcceptanceForm | null>(null);
  const acceptSequence = useRef(0);
  const acceptSubmitting = useRef<number | null>(null);
  const acceptance = acceptForm?.project === project ? acceptForm : null;
  const acceptJob = acceptance?.job ? operationJob(acceptance, jobs) : undefined;
  const acceptBusy = !!acceptance?.starting || acceptJob?.status === 'running';
  // «Изменить участок» принятого плана: то же окно приёмки, заполненное прежним участком комплекта.
  const [recutDialog, setRecutDialog] = useState<AcceptTarget | null>(null);
  const [recutOptions, setRecutOptions] = useState<AcceptOptions>({ mode: 'cut' });
  // План открытого окна «Изменить участок»: поздний ответ ffprobe не трогает закрытое или другое окно.
  const recutOpened = useRef<string | null>(null);
  useEffect(() => {
    if (!recutDialog) recutOpened.current = null;
  }, [recutDialog]);
  // Длина оригинала комплекта приходит от ffprobe после открытия: по ней окно показывает сводку оригинала,
  // номера кадров границ, ставит участок к краю и не даёт принять конец за оригиналом.
  const openRecut = useCallback(
    (shot: ShotProduction) => {
      const options = recutOptionsFor(shot, fps);
      if (!options) return;
      const target = recutTargetFor(shot, fps);
      recutOpened.current = shot.id;
      setRecutOptions(options);
      setRecutDialog(target);
      window.api.production
        .kitMedia(project, shot.id)
        .then((media) => {
          if (!media || recutOpened.current !== shot.id) return;
          setRecutDialog((current) => (current ? withKitMedia(current, media) : current));
        })
        // Без ffprobe окно остаётся без длины оригинала; Go всё равно проверит участок при сборке.
        .catch(() => undefined);
    },
    [fps, project]
  );
  // При отказе старта заново показываем последствия, сохраняя введённые границы участка.
  const readCleanup = useCallback(
    async (id: number, target: AcceptTarget) => {
      try {
        const cleanup = await window.api.production.acceptCleanup(project, target.shot, target.dir);
        setAcceptForm((current) => (current?.id === id ? { ...current, target: { ...current.target, cleanup } } : current));
      } catch (reason) {
        setAcceptForm((current) =>
          current?.id === id ? { ...current, error: describeError(reason), target: { ...current.target, cleanup: undefined } } : current
        );
      }
    },
    [project, describeError]
  );
  // Затем окно уточняется настоящими длиной, кадром и частотой оригинала: своё видео и ручная генерация
  // запроса к сервису не имеют, и «целиком» для них обычно недоступно.
  const openAccept = useCallback(
    (pkg: PackageView, hasAsset: boolean, lipsync = false) => {
      const target = acceptTargetFor(pkg, hasAsset, fps, lipsync);
      const id = ++acceptSequence.current;
      setAcceptForm({ id, project, target, options: defaultAcceptOptions(target) });
      window.api.production
        .resultMedia(project, pkg.dir)
        .then((media) => {
          if (!media) return;
          setAcceptForm((current) => {
            if (current?.id !== id) return current;
            const exact = withResultMedia(current.target, media);
            return { ...current, target: exact, options: current.edited ? current.options : defaultAcceptOptions(exact) };
          });
        })
        // Без ffprobe окно остаётся при оценке по запросу; Go всё равно проверит оригинал при приёмке.
        .catch(() => undefined);
      void readCleanup(id, target);
    },
    [fps, project, readCleanup]
  );
  // Готовность определяет собственное задание формы. Поздний итог не закрывает новое окно для того же результата.
  useEffect(() => {
    if (!acceptance || !acceptJob || acceptJob.status === 'running') return;
    const { id } = acceptance;
    if (acceptSubmitting.current === id) acceptSubmitting.current = null;
    setAcceptForm((current) => {
      if (current?.id !== id || current.job?.id !== acceptJob.id) return current;
      if (acceptJob.status === 'done') return null;
      return {
        ...current,
        job: undefined,
        error: productionTexts.useProductionPage.jobFailed({ title: acceptJob.title, error: acceptJob.error, code: acceptJob.code })
      };
    });
  }, [acceptance, acceptJob]);
  // Видео, загруженное пользователем (своё или ручной генерации), ждёт приёмки: окно «Принять результат»
  // открывается само, когда задание загрузки завершилось и снимок попытки показывает скачанный результат.
  // Ожидание одно на страницу: новая загрузка заменяет прежнюю, отказ задания или смена проекта его снимают.
  const [acceptAfter, setAcceptAfter] = useState<{
    project: string;
    job: JobInfo;
    dir: string;
    shot: string;
    currentShot: () => boolean;
    navigation?: () => boolean;
    fallbackPackage?: string;
  } | null>(null);
  const [confirmSend, setConfirmSend] = useState<PackageView | null>(null);
  const [confirmRegenerate, setConfirmRegenerate] = useState<{ shot: string; source?: PackageView } | null>(null);
  const projectScope = useRef(new RequestScope()).current;
  projectScope.update(project);
  const sendScope = useRef(new RequestScope()).current;
  const navigationScope = useRef(new RequestScope()).current;
  const shotScope = useRef(new RequestScope()).current;
  shotScope.update(`${project}\0${selected ?? ''}`);
  sendScope.update(confirmSend);
  useEffect(
    () => () => {
      projectScope.invalidate();
      sendScope.invalidate();
      navigationScope.invalidate();
      shotScope.invalidate();
    },
    [projectScope, sendScope, navigationScope, shotScope]
  );
  const loadVersion = useRef(0);
  const [selectedPackages, setSelectedPackages] = useState<Record<string, string>>({});
  const selectionKey = `${project}\0${selected ?? ''}`;
  const operationKey = (dir: string, shotId: string | null = selected): string => `${project}\0${shotId ?? ''}\0${dir}`;
  const operationFor = (dir = ''): OperationResult => {
    const operation = operations[operationKey(dir)] ?? {};
    return { ...operation, job: operationJob(operation, jobs) };
  };

  useJobResultOwner(
    project,
    '/project/production',
    Object.entries(operations)
      .filter(([key]) => key.split('\0')[0] === project)
      .flatMap(([, operation]) => {
        const job = operationJob(operation, jobs);
        return job?.project === project ? [job.id] : [];
      })
  );
  const selectPackage = useCallback(
    (dir: string) => {
      // Явный повторный выбор того же пути тоже завершает прежнее намерение автоперехода.
      navigationScope.invalidate();
      setSelectedPackages((current) => ({ ...current, [selectionKey]: dir }));
    },
    [selectionKey, navigationScope]
  );
  const openQueuedPackage = (pkg: PackageView): void => {
    setSelected(pkg.shot);
    setSelectedPackages((current) => ({ ...current, [`${project}\0${pkg.shot}`]: pkg.dir }));
    setFilter('queued');
  };

  const load = useCallback(async () => {
    const version = ++loadVersion.current;
    const current = projectScope.capture(project);
    try {
      const next = await window.api.production.view(project);
      if (!current() || loadVersion.current !== version) return;
      setView(next);
      setLoadError(null);
      setSelected((current) => (current && next.shots.some((shot) => shot.id === current) ? current : defaultShot(next.shots)));
    } catch (reason) {
      // Ошибка чтения принадлежит странице: прежний снимок и черновики остаются доступны.
      if (current() && loadVersion.current === version) setLoadError(describeError(reason));
    }
  }, [project, projectScope, describeError]);

  const jobsVersion = useRef(0);
  const loadJobs = useCallback(async () => {
    const version = ++jobsVersion.current;
    const current = projectScope.capture(project);
    try {
      const next = await window.api.jobs.list();
      if (!current() || jobsVersion.current !== version) return;
      setJobs(next);
      setJobsError(null);
    } catch (reason) {
      if (current() && jobsVersion.current === version) setJobsError(describeError(reason));
    }
  }, [project, projectScope, describeError]);
  const reload = useCallback(async () => {
    await Promise.all([load(), loadJobs()]);
  }, [load, loadJobs]);

  useEffect(() => {
    setView(null);
    setLoadError(null);
    setJobsError(null);
    setNotes({});
    setBusyPackages([]);
    setJobs([]);
    setOperations({});
    setWorkflowBusy({});
    setConfirmSend(null);
    setConfirmRegenerate(null);
    setAcceptForm(null);
    acceptSubmitting.current = null;
    setAcceptAfter(null);
  }, [project]);

  useEffect(() => {
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const read = async (): Promise<void> => {
      await reload();
      // Опрос восстанавливает чтение сам; повторяющийся отказ остаётся одной плашкой без уведомлений.
      if (active) timer = setTimeout(() => void read(), 1800);
    };
    void read();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [reload]);

  // Успешный вызов API означает запуск, а не результат: уведомляем о завершении по состоянию задания.
  useEffect(() => {
    for (const [key, operation] of Object.entries(operations)) {
      if (key.split('\0')[0] !== project) continue;
      const job = operationJob(operation, jobs);
      if (!job || job.status === 'running') continue;
      // Новая попытка по кнопке пользователя открывается сама: искать её в списке пакетов не нужно.
      const created = job.kind === 'regenerate' && job.status === 'done' ? regeneratedPackage(job.log) : null;
      const shotId = key.split('\0')[1];
      if (created && !openedJobs.current.has(job.id)) {
        // Закрепляем уже показанный путь: новая папка не должна выбраться по умолчанию
        // раньше проверки намерения, когда её снимок придёт следующим опросом.
        const selectionKey = `${project}\0${shotId}`;
        setSelectedPackages((current) =>
          current[selectionKey] === undefined && operation.initialPackage !== undefined ? { ...current, [selectionKey]: operation.initialPackage } : current
        );
      }
      // Готовое задание может опередить снимок: откладываем выбор до появления папки,
      // сохраняя исходную проверку намерения, а не назначая скрытый будущий переход.
      if (created && !openedJobs.current.has(job.id) && view?.shots.find((item) => item.id === shotId)?.packages.some((pkg) => pkg.dir === created)) {
        openedJobs.current.add(job.id);
        const mayNavigate = operation.navigation?.() ?? false;
        // В другом плане запоминаем результат, но не заменяем более поздний выбор попытки.
        setSelectedPackages((current) => {
          const key = `${project}\0${shotId}`;
          return mayNavigate || (selected !== shotId && current[key] === operation.initialPackage) ? { ...current, [key]: created } : current;
        });
        if (mayNavigate) {
          setSelected(shotId);
          setFilter((current) => (current === 'queued' ? 'all' : current));
        }
      }
      if (announcedJobs.current.has(job.id)) continue;
      announcedJobs.current.add(job.id);
      const failed = job.status === 'failed' || job.status === 'interrupted';
      notify(
        failed
          ? productionTexts.useProductionPage.jobFailed({ title: job.title, error: job.error, code: job.code })
          : productionTexts.useProductionPage.jobDone({ title: job.title }),
        failed ? 'error' : 'success'
      );
    }
  }, [jobs, operations, notify, project, selected, view]);

  const shot = view?.shots.find((item) => item.id === selected) ?? null;
  // После выбора пакет закреплён: появление новой попытки не переключает текущий просмотр.
  const rememberedPackage = selectedPackages[selectionKey];
  // Непринятое предложение агента открывается сразу: выбирается его пакет или «Новая подготовка».
  const proposalSelection = shot?.proposal ? (shot.proposal.packageDir ?? '__new__') : undefined;
  // Запомненный пакет мог исчезнуть (приёмка очищает рабочие пакеты): для выбора он считается отсутствующим.
  // Сырое значение остаётся у эффекта автовыбора: попытка повтора, ещё не попавшая в снимок, не перезаписывается.
  const currentPackage =
    rememberedPackage === '' || rememberedPackage === '__new__' || shot?.packages.some((pkg) => pkg.dir === rememberedPackage) ? rememberedPackage : undefined;
  // Без выбора попытка открывается сама: с открытым вопросом, иначе последняя.
  const packageSelection = currentPackage ?? proposalSelection ?? defaultAttempt(shot?.packages ?? [])?.dir ?? '__new__';
  const selectedPackage = shot?.packages.find((pkg) => pkg.dir === packageSelection) ?? null;
  navigationScope.update(`${project}\0${selected ?? ''}\0${rememberedPackage ?? packageSelection}\0${filter}`);
  // Загрузка своего видео или видео ручной генерации — намерение поставить его в план: после задания
  // сразу открывается приёмка (с заменой, если комплект уже принят). Снимок страницы может отставать
  // от завершения задания на один опрос, поэтому окно ждёт скачанного результата в самой попытке.
  // Отмена окна оставляет вопрос попытки открытым: «Принять» на шаге «Результат» открывает его снова.
  useEffect(() => {
    if (!acceptAfter || acceptAfter.project !== project || acceptance) return;
    // Уход и возврат тоже отменяют автопереход: новый черновик не принадлежит прежней загрузке.
    if (!acceptAfter.currentShot() || (acceptAfter.navigation && !acceptAfter.navigation())) {
      // Пока новая папка ещё не пришла в снимке, показан прежний путь. Закрепляем его,
      // иначе позднее появление папки перемонтирует форму даже без явного автоперехода.
      if (acceptAfter.navigation && !view?.shots.find((item) => item.id === acceptAfter.shot)?.packages.some((item) => item.dir === acceptAfter.dir)) {
        const key = `${project}\0${acceptAfter.shot}`;
        setSelectedPackages((current) => (current[key] === acceptAfter.dir ? { ...current, [key]: acceptAfter.fallbackPackage ?? '__new__' } : current));
      }
      setAcceptAfter(null);
      return;
    }
    if (!acceptAfter.navigation) {
      // Запуск мог выбрать новую попытку в том же render: закрепляем уже показанный путь после этого выбора.
      if (selected !== acceptAfter.shot || (rememberedPackage ?? packageSelection) !== acceptAfter.dir) {
        setAcceptAfter(null);
        return;
      }
      setAcceptAfter({ ...acceptAfter, navigation: navigationScope.capture(), fallbackPackage: packageSelection });
      return;
    }
    if (!view) return;
    const job = jobs.find((item) => item.id === acceptAfter.job.id) ?? acceptAfter.job;
    if (job.status === 'running') return;
    const target = view.shots.find((item) => item.id === acceptAfter.shot);
    const pkg = target?.packages.find((item) => item.dir === acceptAfter.dir);
    // Новая попытка своего видео может ещё не попасть в снимок: ждём её, пока задание не отказало.
    const ready = !!target && !!pkg && pkg.request?.attemptStatus === 'downloaded' && !!pkg.resultToken;
    if (job.status === 'done' && !ready) return;
    setAcceptAfter(null);
    if (!ready || job.status !== 'done') return;
    setSelected(target.id);
    setSelectedPackages((current) => ({ ...current, [`${project}\0${target.id}`]: pkg.dir }));
    openAccept(pkg, !!target.asset, target.lipsync);
  }, [acceptAfter, acceptance, view, jobs, project, openAccept, selected, packageSelection, rememberedPackage, filter, navigationScope]);
  const acceptAfterUpload = useCallback(
    (job: JobInfo, dir: string, shotId: string) => setAcceptAfter({ project, job, dir, shot: shotId, currentShot: shotScope.capture(`${project}\0${shotId}`) }),
    [project, shotScope]
  );

  // Автовыбор закрепляется как выбор пользователя, в том числе попытка предложения: иначе после его отклонения
  // просмотр ушёл бы на попытку с открытым вопросом.
  useEffect(() => {
    const attempt = shot && rememberedPackage === undefined ? initialAttempt(shot) : null;
    if (attempt) selectPackage(attempt);
  }, [rememberedPackage, shot, selectPackage]);
  const queued = useMemo(() => (view?.shots ?? []).flatMap((item) => item.packages.filter(isQueuedPackage)), [view]);
  const visible = useMemo(
    () =>
      (view?.shots ?? []).filter(
        (item) =>
          filter === 'all' || (filter === 'queued' ? item.packages.some(isQueuedPackage) : filter === 'attention' ? !!item.attention : item.state === filter)
      ),
    [view, filter]
  );
  const changeFilter = (value: ProductionFilter): void => {
    if (value === 'queued' && queued.length) {
      const pkg = queued.find((item) => item.shot === selected && item.dir === packageSelection) ?? queued[0];
      openQueuedPackage(pkg);
      return;
    }
    // Как и очередь, фильтр «Ждут вашего действия» сразу открывает первый такой план, если выбранный не ждёт.
    const waiting = value === 'attention' ? (view?.shots ?? []).filter((item) => item.attention) : [];
    if (waiting.length && !waiting.some((item) => item.id === selected)) setSelected(waiting[0].id);
    setFilter(value);
  };

  const busyFor = (dir: string): boolean => busyPackages.includes(dir) || operationFor(dir).job?.status === 'running';
  const workflowBusyFor = (dir: string): boolean => !!workflowBusy[dir];
  const act = async (title: string, action: () => Promise<JobInfo | void>, dir = '', shotId: string | null = selected): Promise<boolean> => {
    const current = projectScope.capture(project);
    if (!current()) return false;
    const key = operationKey(dir, shotId);
    const navigation = shotId === selected ? navigationScope.capture() : () => false;
    const initialPackage = shotId === selected ? packageSelection : selectedPackages[`${project}\0${shotId}`];
    setOperations((current) => ({ ...current, [key]: { running: true, label: productionTexts.useProductionPage.launchingAction } }));
    setBusyPackages((packages) => [...packages, dir]);
    let completed = false;
    let startedJob: JobInfo | void = undefined;
    try {
      const job = await action();
      completed = true;
      startedJob = job;
      if (!current()) return false;
      setOperations((current) => ({ ...current, [key]: job ? { job, navigation, initialPackage } : {} }));
      await load();
      await refresh();
      if (!current()) return false;
      await loadJobs();
      if (!current()) return false;
      if (!job) notify(title, 'success');
      return true;
    } catch (error) {
      if (current()) {
        const message = describeError(error);
        // Сбой обновления страницы не отменяет уже запущенную операцию и не скрывает её результат.
        if (!startedJob) setOperations((current) => ({ ...current, [key]: { error: message } }));
        notify(message, 'error');
      }
      // Отказ последующего чтения не отменяет уже подтверждённую запись Go.
      return current() && completed;
    } finally {
      if (current()) setBusyPackages((current) => current.filter((value) => value !== dir));
    }
  };

  /** До завершения задания держим отправленный ввод; отказ старта и отказ публикации разрешают повтор в той же форме. */
  const confirmAccept = async (): Promise<void> => {
    if (!acceptance || acceptBusy || acceptSubmitting.current === acceptance.id) return;
    const { id, target, options } = acceptance;
    acceptSubmitting.current = id;
    setAcceptForm((current) => (current?.id === id ? { ...current, starting: true, edited: true, error: undefined } : current));
    const started = await act(
      productionTexts.productionPage.acceptanceStarted,
      async () => {
        try {
          const job = await acceptShownResult(window.api, project, target, options);
          setAcceptForm((current) => (current?.id === id ? { ...current, starting: false, job } : current));
          return job;
        } catch (reason) {
          const error = describeError(reason);
          await readCleanup(id, target);
          setAcceptForm((current) => (current?.id === id ? { ...current, starting: false, error } : current));
          throw reason;
        }
      },
      target.dir,
      target.shot
    );
    if (!started && acceptSubmitting.current === id) {
      acceptSubmitting.current = null;
      setAcceptForm((current) => (current?.id === id ? { ...current, starting: false } : current));
    }
  };

  /** Переобрезка принадлежит всему плану: карточка и принятый комплект слушают пустой ключ операции. */
  const confirmRecut = async (): Promise<void> => {
    if (!recutDialog) return;
    const target = recutDialog;
    setRecutDialog(null);
    await act(productionTexts.productionPage.recutStarted, () => window.api.production.recut(project, target.shot, recutOptions), '', target.shot);
  };

  const noteFor = (pkg: PackageView): string => notes[decisionNoteKey(pkg)] ?? '';
  const setNoteFor = (pkg: PackageView, value: string): void => setNotes((current) => ({ ...current, [decisionNoteKey(pkg)]: value }));

  /** after выполняется после записи ответа в той же операции: так доработка сразу запускает агента. */
  const decide = (pkg: PackageView, verdict: string, noteScope?: KeyframeNoteScope, after?: () => Promise<void>): void => {
    const note = noteFor(pkg).trim();
    const frame = pkg.pendingDecision?.frame;
    if (verdict === 'revise' && !note) {
      notify(productionTexts.useProductionPage.revisionNoteRequired, 'warning');
      return;
    }
    if (verdict === 'retry' && shot?.packages.some((item) => ['submission_unknown', 'submitting'].includes(item.request?.attemptStatus ?? ''))) {
      notify(productionTexts.useProductionPage.submissionUnknown, 'warning');
      return;
    }
    if (verdict === 'send') {
      setConfirmSend(pkg);
      return;
    }
    // Пробу собирает сам пользователь в монтаже; вопрос о результате остаётся открытым до его решения.
    if (verdict === 'review' && view) {
      navigate(reviewMontageRoute(view, pkg, project));
      return;
    }
    const current = projectScope.capture(project);
    const currentNavigation = navigationScope.capture();
    void act(
      verdict === 'park'
        ? productionTexts.useProductionPage.parked
        : verdict === 'revise' && frame
          ? productionTexts.useProductionPage.frameNoteSaved({ frame })
          : verdict === 'revise'
            ? after
              ? productionTexts.useProductionPage.revisionStarted
              : productionTexts.useProductionPage.revisionSaved
            : verdict === 'approve' && frame
              ? productionTexts.useProductionPage.frameApproved({ frame })
              : productionTexts.useProductionPage.answerSaved({ label: VERDICT_LABELS[verdict]?.label ?? verdict }),
      async () => {
        // Ответ на результат уже записан, а решение передумали: вопрос восстанавливается сам.
        if (!pkg.pendingDecision) await window.api.production.reopenQuestion(project, pkg.dir);
        const token = pkg.pendingDecision
          ? pkg.decisionToken
          : (await window.api.production.view(project)).shots.flatMap((item) => item.packages).find((item) => item.dir === pkg.dir)?.decisionToken;
        await window.api.production.decide(project, pkg.dir, verdict, note, token, frame && verdict === 'revise' ? noteScope : undefined);
        if (verdict === 'park') {
          await window.api.production.park(project, pkg.dir);
          if (!current()) return;
          const next = await window.api.production.view(project);
          if (!current()) return;
          const parked = relocatedPackage(pkg, next);
          ++loadVersion.current;
          setView(next);
          if (parked) {
            const key = `${project}\0${pkg.shot}`;
            // Запоминаем новый путь и после ухода с плана, сохраняя последующий ручной выбор другого пакета.
            setSelectedPackages((current) => (current[key] === undefined || current[key] === pkg.dir ? { ...current, [key]: parked.dir } : current));
          }
          // Завершение переноса не возвращает пользователя к пакету, с которого он уже ушёл.
          if (parked && currentNavigation()) openQueuedPackage(parked);
          else if (!parked && currentNavigation()) {
            setFilter('queued');
            selectPackage('');
            notify(productionTexts.useProductionPage.relocated, 'info');
          }
        }
        if (!current()) return;
        setNoteFor(pkg, '');
        await after?.();
        if (verdict === 'accept') openAccept(pkg, !!shot?.asset, !!shot?.lipsync);
        if (verdict === 'retry') setConfirmRegenerate({ shot: pkg.shot, source: pkg });
      },
      pkg.dir
    );
  };

  /** Возврат утверждённой опоры: Go откажет, если видеопромпт или запрос видео уже построены на ней. */
  const reopenFrame = (pkg: PackageView, frame: string, note: string, scope: KeyframeNoteScope): Promise<boolean> => {
    return act(
      productionTexts.useProductionPage.frameReopened({ frame }),
      () => window.api.production.reopenFrame(project, pkg.dir, frame, note, scope),
      pkg.dir
    );
  };

  /** Прежний вариант опоры снова кандидат: Go откажет, если видеопромпт или запрос видео уже построены на опорах. */
  const restoreFrame = (pkg: PackageView, frame: string, variant: string): void => {
    void act(productionTexts.useProductionPage.frameRestored({ frame }), () => window.api.production.restoreFrame(project, pkg.dir, frame, variant), pkg.dir);
  };

  /** Свой файл вместо утверждённой опоры одним действием: файл выбирают в диалоге, Go откажет на тех же условиях, что у прежнего варианта. */
  const replaceFrame = async (pkg: PackageView, frame: string): Promise<void> => {
    let files: string[];
    try {
      files = await window.api.dialog.pickFiles({
        title: productionTexts.packageKeyframes.replaceTitle({ id: frame }),
        multiple: false,
        filters: [{ name: commonTexts.files.images, extensions: ['png', 'jpg', 'jpeg', 'webp'] }]
      });
    } catch (reason) {
      notify(describeError(reason), 'error');
      return;
    }
    if (!files[0]) return;
    await act(productionTexts.useProductionPage.frameReplaced({ frame }), () => window.api.production.replaceFrame(project, pkg.dir, frame, files[0]), pkg.dir);
  };

  /** Файл path (кадр принятого плана из «Взять кадр») вместо утверждённой опоры — тем же путём, что свой файл. */
  const replaceFrameWith = (pkg: PackageView, frame: string, path: string): Promise<boolean> => {
    return act(productionTexts.useProductionPage.frameReplaced({ frame }), () => window.api.production.replaceFrame(project, pkg.dir, frame, path), pkg.dir);
  };

  /** Пользователь решил, что правка сценария не меняет материалы неотправленного пакета. */
  const keepPackageForScene = (pkg: PackageView): void => {
    void act(productionTexts.useProductionPage.sceneRetained, () => window.api.production.keepPackageForScene(project, pkg.dir), pkg.dir);
  };

  /** Пользователь решил, что принятое видео плана соответствует изменённой постановке: план снова принят. */
  const keepAcceptedForScene = (shotId: string): void => {
    void act(productionTexts.useProductionPage.acceptedKept({ shot: shotId }), () => window.api.production.keepAcceptedForScene(project, shotId), '', shotId);
  };

  const setKeyframeNote = (pkg: PackageView, id: number, active: boolean): void => {
    void act(
      active ? productionTexts.useProductionPage.frameNoteActivated : productionTexts.useProductionPage.frameNoteDeactivated,
      () => window.api.production.setKeyframeNote(project, pkg.dir, id, active),
      pkg.dir
    );
  };

  // Выбор опоры связан с показанным оригиналом; это ещё не художественное утверждение кадра.
  const selectImage = (pkg: PackageView, index: number): void => {
    if (!pkg.resultToken) {
      notify(productionTexts.useProductionPage.candidateUnconfirmed, 'warning');
      return;
    }
    void act(productionTexts.useProductionPage.candidateSelected, () => window.api.production.selectImage(project, pkg.dir, index, pkg.resultToken!), pkg.dir);
  };

  const confirmRequest = async (quoteToken?: string, unknownCostConsentToken?: string): Promise<void> => {
    const pkg = confirmSend;
    if (!pkg) return;
    const currentProject = projectScope.capture(project);
    if (!currentProject()) return;
    const currentDialog = sendScope.capture();
    await completeInScope(
      sendConfirmedRequest(window.api, project, pkg, quoteToken, unknownCostConsentToken).then((job) => {
        if (job && currentProject()) {
          const key = operationKey(pkg.dir, pkg.shot);
          setOperations((current) => ({ ...current, [key]: { job } }));
          // Запущено фоновое задание. Проверка материалов ещё может остановить отправку.
          notify(productionTexts.useProductionPage.requestStarted({ shot: pkg.shot }), 'info');
        }
      }),
      () => currentProject() && currentDialog(),
      () => setConfirmSend(null)
    );
    if (currentProject()) await load();
  };

  /** После удаления попытки выбор пакета возвращается к новой подготовке: другие пакеты плана пользователь выбирает сам. */
  const discardPackage = (pkg: PackageView): void => {
    void act(
      productionTexts.useProductionPage.attemptDeleted({ relative: pkg.relative }),
      async () => {
        await window.api.production.discardAttempt(project, pkg.dir);
        // Выбор сбрасывается: откроется попытка с вопросом или последняя, как при обычном открытии плана.
        setSelectedPackages(({ [`${project}\0${pkg.shot}`]: _removed, ...rest }) => rest);
      },
      pkg.dir,
      pkg.shot
    );
  };

  /** Новая попытка с теми же опорами создаётся в Go и сразу выбирается: дальше пользователь правит опору или промпт в ней. */
  const retryWithFrames = (pkg: PackageView): void => {
    void act(
      productionTexts.useProductionPage.attemptRetried({ relative: pkg.relative }),
      async () => {
        const created = await window.api.productionWorkflow.retryWithFrames(project, pkg.shot, pkg.dir);
        if (created.packageDir) selectPackage(created.packageDir);
      },
      pkg.dir,
      pkg.shot
    );
  };

  /** Новая попытка только с первой опорой создаётся в Go и сразу выбирается: дальше агент пишет видеопромпт для одной опоры. */
  const retryFirstFrame = (pkg: PackageView): void => {
    void act(
      productionTexts.useProductionPage.attemptFirstFrame({ relative: pkg.relative }),
      async () => {
        const created = await window.api.productionWorkflow.retryFirstFrame(project, pkg.shot, pkg.dir);
        if (created.packageDir) selectPackage(created.packageDir);
      },
      pkg.dir,
      pkg.shot
    );
  };

  /** Повреждённая папка не является пакетом: удаление не трогает выбор и просто обновляет сводку. */
  const discardBroken = (item: BrokenPackage): void => {
    void act(
      productionTexts.useProductionPage.folderDeleted({ relative: item.relative }),
      () => window.api.production.discardAttempt(project, item.dir),
      item.dir,
      item.shot ?? selected
    );
  };

  return {
    project,
    loadError: loadError ?? jobsError,
    reload,
    view,
    selected,
    setSelected,
    jobs,
    noteFor,
    setNoteFor,
    busyFor,
    operationFor,
    filter,
    setFilter: changeFilter,
    queued,
    openQueuedPackage,
    acceptance,
    acceptBusy,
    closeAccept: () => {
      if (!acceptance || acceptSubmitting.current === acceptance.id) return;
      setAcceptForm((current) => (current?.id === acceptance.id ? null : current));
    },
    confirmAccept,
    markAcceptEdited: () => {
      if (!acceptance || acceptSubmitting.current === acceptance.id) return;
      setAcceptForm((current) => (current?.id === acceptance.id && !current.edited ? { ...current, edited: true } : current));
    },
    updateAcceptOptions: (options: AcceptOptions) => {
      if (!acceptance || acceptSubmitting.current === acceptance.id) return;
      setAcceptForm((current) => (current?.id === acceptance.id ? { ...current, options, edited: true } : current));
    },
    openAccept,
    recutDialog,
    setRecutDialog,
    recutOptions,
    setRecutOptions,
    openRecut,
    confirmRecut,
    acceptAfterUpload,
    captureNavigation: () => navigationScope.capture(),
    confirmSend,
    setConfirmSend,
    confirmRequest,
    confirmRegenerate,
    setConfirmRegenerate,
    discardPackage,
    discardBroken,
    load,
    shot,
    visible,
    act,
    decide,
    reopenFrame,
    restoreFrame,
    replaceFrame,
    replaceFrameWith,
    keepPackageForScene,
    keepAcceptedForScene,
    setKeyframeNote,
    selectImage,
    packageSelection,
    selectedPackage,
    // Новая подготовка открыта пользователем или выбрана сама ради ожидающего предложения новой попытки
    // (например, после перезапуска): у принятого плана её путь показывается вместо принятого комплекта.
    newAttempt: rememberedPackage === '__new__' || (currentPackage === undefined && proposalSelection === '__new__'),
    selectPackage,
    retryWithFrames,
    retryFirstFrame,
    reportWorkflowBusy,
    workflowBusyFor
  };
}
