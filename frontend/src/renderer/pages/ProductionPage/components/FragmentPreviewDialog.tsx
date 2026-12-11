/**
 * Просмотр опор под музыку: подряд идущие планы собираются заданием animatic.fragment
 * (build_animatic --from --to) из принятых видео, утверждённых опор или карточек под их участок
 * песни. Это рабочий просмотр: генерации, приёмка планов и latest не меняются. Каждый запуск
 * получает отдельный файл результата. Задание продолжает выполняться и при закрытом диалоге; его
 * состояние и результат живут, пока открыта страница.
 */
import { useEffect, useMemo, useRef, useState, type ReactElement } from 'react';
import { Alert, Box, MenuItem, Stack, TextField, Typography } from '@mui/material';
import PlayCircleOutlineIcon from '@mui/icons-material/PlayCircleOutline';
import { productionTexts } from '@shared/texts/production';
import type { AnimaticFragment, ShotProduction } from '@shared/types';
import { useApp } from '../../../state';
import { formatClock, joinPath } from '../../../format';
import { ConfirmationDialog } from '../../../components/ConfirmationDialog';
import { JobStatus } from '../../../components/JobStatus';
import { VideoPlayer } from '../../../components/VideoPlayer';
import { RequestScope } from '../../../hooks/requestScope';

const texts = productionTexts.fragmentPreview;

/** Интервал опроса задания фрагмента. */
const POLL_MS = 1000;

interface FragmentSession {
  project: string;
  from: string;
  to: string;
  result: AnimaticFragment | null;
  /** Видимые границы и доступные версии материалов выбранных планов на момент запуска. */
  selectionKey: string | null;
  error: string | null;
  starting: boolean;
}

/**
 * Диапазон, задание и файл хранятся вместе: смена выбора скрывает прежний ролик.
 * Закрытый диалог продолжает опрос, а смена проекта отзывает ответы через общий RequestScope.
 */
export function useFragmentPreview(open: boolean, project: string, shots: ShotProduction[], initialShot: string | null) {
  const { describeError } = useApp();
  const ids = useMemo(() => shots.map((shot) => shot.id), [shots]);
  const initial = (): FragmentSession => ({
    project,
    from: initialShot ?? ids[0] ?? '',
    to: initialShot ?? ids[0] ?? '',
    result: null,
    selectionKey: null,
    error: null,
    starting: false
  });
  const [stored, setStored] = useState<FragmentSession>(initial);
  const session = stored.project === project ? stored : initial();
  const scope = useRef(new RequestScope()).current;
  scope.update(project);
  const context = useMemo(() => scope.capture(project), [scope, project]);
  const mounted = useRef(true);
  const operation = useRef(false);
  const version = useRef(0);
  const previous = useRef({ project, open: false });
  const latest = useRef(session);
  latest.current = session;
  useEffect(() => {
    mounted.current = true;
    const requests = version;
    return () => {
      mounted.current = false;
      ++requests.current;
    };
  }, [scope]);
  useEffect(() => {
    operation.current = false;
    setStored((current) => (current.project === project ? current : initial()));
    // Начальные границы нужны только при смене проекта; повторное открытие обработано отдельно.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [project]);

  // Пока сборка запускается или выполняется, повторное открытие сохраняет её диапазон.
  useEffect(() => {
    const opened = open && (!previous.current.open || previous.current.project !== project);
    previous.current = { project, open };
    if (!opened) return;
    const target = initialShot ?? ids[0] ?? '';
    setStored((current) => {
      if (current.project !== project || current.starting || current.result?.job.status === 'running') return current;
      return {
        ...current,
        from: target,
        to: target,
        error: null,
        result: current.result?.from === target && current.result.to === target ? current.result : null
      };
    });
  }, [open, project, initialShot, ids]);

  const result = session.result;
  const jobId = result?.job.status === 'running' ? result.job.id : null;
  // Следующий опрос начинается после ответа предыдущего: старый running не возвращает завершённое задание назад.
  useEffect(() => {
    if (!jobId) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const current = (): boolean => active && mounted.current && context();
    const poll = async (): Promise<void> => {
      try {
        const next = await window.api.jobs.get(jobId);
        if (!current()) return;
        if (next)
          setStored((value) => (value.project === project && value.result?.job.id === jobId ? { ...value, result: { ...value.result, job: next } } : value));
        if (next && next.status !== 'running') return;
      } catch (reason) {
        if (!current()) return;
        setStored((value) => (value.project === project ? { ...value, error: describeError(reason) } : value));
      }
      if (current()) timer = setTimeout(() => void poll(), POLL_MS);
    };
    timer = setTimeout(() => void poll(), POLL_MS);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [jobId, project, context, describeError]);

  const running = session.starting || result?.job.status === 'running';
  const { from, to, error } = session;
  const fromIndex = ids.indexOf(from);
  const toIndex = ids.indexOf(to);
  const selected = fromIndex >= 0 && toIndex >= fromIndex ? shots.slice(fromIndex, toIndex + 1) : [];
  const selectionKey = JSON.stringify(
    selected.map((shot) => [shot.id, shot.start, shot.end, shot.asset?.video, shot.asset?.version, shot.asset?.frameVersion])
  );
  // Обновление тех же ID может поменять время или принятые байты: старый ролик нельзя подписать новым окном.
  useEffect(() => {
    setStored((value) =>
      value.project === project && value.result && value.result.job.status !== 'running' && value.selectionKey !== selectionKey
        ? { ...value, result: null, selectionKey: null }
        : value
    );
  }, [project, selectionKey, result?.job.status]);
  // Границы меняются явно, прежняя сборка при этом больше не относится к выбранному участку.
  const chooseFrom = (value: string): void => {
    if (operation.current || running) return;
    setStored((current) => ({ ...current, from: value, to: ids.indexOf(value) > ids.indexOf(current.to) ? value : current.to, result: null, error: null }));
  };
  const chooseTo = (value: string): void => {
    if (operation.current || running) return;
    setStored((current) => ({ ...current, to: value, from: ids.indexOf(value) < ids.indexOf(current.from) ? value : current.from, result: null, error: null }));
  };
  const build = async (): Promise<void> => {
    if (operation.current || running || !selected.length || !context() || !mounted.current) return;
    operation.current = true;
    const request = ++version.current;
    const current = (): boolean => mounted.current && context() && request === version.current;
    const captured = latest.current;
    setStored({ ...captured, starting: true, error: null, result: null, selectionKey });
    try {
      const fragment = await window.api.animatic.fragment(project, captured.from, captured.to);
      if (current()) setStored({ ...captured, starting: false, error: null, result: fragment, selectionKey });
    } catch (reason) {
      if (current()) setStored({ ...captured, starting: false, result: null, error: describeError(reason) });
    } finally {
      if (current()) operation.current = false;
    }
  };
  const visibleResult = result?.job.status === 'running' || session.selectionKey === selectionKey ? result : null;
  const done = visibleResult?.job.status === 'done' && visibleResult.from === from && visibleResult.to === to;
  return { from, to, error, running, selected, result: visibleResult, done, chooseFrom, chooseTo, build };
}

export function FragmentPreviewDialog({
  open,
  project,
  shots,
  initialShot,
  onClose
}: {
  open: boolean;
  project: string;
  shots: ShotProduction[];
  /** План, выбранный на странице: диапазон по умолчанию начинается и заканчивается им. */
  initialShot: string | null;
  onClose(): void;
}): ReactElement {
  const { from, to, error, running, selected, result, done, chooseFrom, chooseTo, build } = useFragmentPreview(open, project, shots, initialShot);
  const job = result?.job;
  return (
    <ConfirmationDialog
      open={open}
      onClose={onClose}
      title={texts.title}
      description={texts.description}
      cancelLabel={texts.close}
      onConfirm={() => void build()}
      confirmLabel={done ? texts.rebuild : texts.build}
      confirmIcon={<PlayCircleOutlineIcon />}
      confirmDisabled={running || !selected.length}
      confirmDisabledReason={running ? texts.runningReason : null}
    >
      <Stack spacing={2} sx={{ mt: 2 }}>
        <Box sx={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 1.5 }}>
          <TextField select size="small" label={texts.from} value={from} disabled={running} onChange={(event) => chooseFrom(event.target.value)}>
            {shots.map((shot) => (
              <MenuItem key={shot.id} value={shot.id}>
                {shot.id} · {shot.title}
              </MenuItem>
            ))}
          </TextField>
          <TextField select size="small" label={texts.to} value={to} disabled={running} onChange={(event) => chooseTo(event.target.value)}>
            {shots.map((shot) => (
              <MenuItem key={shot.id} value={shot.id}>
                {shot.id} · {shot.title}
              </MenuItem>
            ))}
          </TextField>
        </Box>
        {selected.length ? (
          <Typography variant="body2" color="text.secondary">
            {texts.window({ start: formatClock(selected[0].start), end: formatClock(selected[selected.length - 1].end) })}
          </Typography>
        ) : null}
        {error ? <Alert severity="error">{error}</Alert> : null}
        {running ? <JobStatus running label={texts.running} /> : null}
        {job && job.status !== 'running' && job.status !== 'done' ? <JobStatus job={job} /> : null}
        {done ? (
          <Stack spacing={1}>
            <Alert severity="success">{texts.ready}</Alert>
            {/* Плеер читает путь именно завершённого задания, а не общий изменяемый файл. */}
            <VideoPlayer path={joinPath(project, result!.video)} version={job!.id} label={texts.video} />
          </Stack>
        ) : null}
      </Stack>
    </ConfirmationDialog>
  );
}
