import { projectTexts } from '@shared/texts/project';
import { commonTexts } from '@shared/texts/common';
/** Пакет для монтажёра: выбор папки, копирование медиа, запуск export_edit_bundle и список собранных пакетов. */

import { type ReactElement, useCallback, useEffect, useRef, useState } from 'react';
import { Alert, Box, Button, Checkbox, Chip, CircularProgress, FormControlLabel, Paper, Stack, TextField, Typography } from '@mui/material';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import InventoryIcon from '@mui/icons-material/Inventory';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import BuildIcon from '@mui/icons-material/Build';
import type { BundleInfo, JobInfo } from '@shared/types';
import { joinPath } from '../../../format';
import { useApp } from '../../../state';
import { useJobResultOwner } from '../../../hooks/backgroundJobs';
import { ActionButton, DateTime, JobStatus } from '../../../components';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { bundleName, renewedBundleTarget } from '../bundleTarget';
import { RequestScope } from '../../../hooks/requestScope';

/** Состояние пакета восстанавливается из менеджера заданий, а не из времени жизни карточки. */
export function useEditBundleCard(project: string) {
  const { notify, describeError } = useApp();
  const [target, setTarget] = useState(() => joinPath(project, 'plan', 'batches', bundleName()));
  const [copy, setCopy] = useState(true);
  const [bundles, setBundles] = useState<BundleInfo[]>([]);
  const [job, setJob] = useState<JobInfo | null>(null);
  const [busy, setBusy] = useState(false);
  const [deletingBundle, setDeletingBundle] = useState<string | null>(null);
  const removingBundle = useRef(false);

  const scope = useRef(new RequestScope()).current;
  scope.update(project);
  const loadVersion = useRef(0);
  const announced = useRef(new Set<string>());
  const operation = useRef(false);
  const readEpoch = useRef(0);
  const hiddenJobs = useRef(new Set<string>());
  const [readError, setReadError] = useState<string | null>(null);

  useJobResultOwner(project, '/project', job?.project === project && !readError ? [job.id] : []);

  const load = useCallback(async () => {
    const current = scope.capture(project);
    const version = ++loadVersion.current;
    const next = await window.api.production.listBundles(project);
    if (current() && version === loadVersion.current) setBundles(next);
    return next;
  }, [project, scope]);

  // Последовательное чтение jobs.get возвращает и журнал прошлой сессии, которого нет в jobs.list.
  // Читаем список пакетов после задания: завершение между двумя ответами тоже даёт свежий результат.
  useEffect(() => {
    const current = scope.capture(project);
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    setTarget(joinPath(project, 'plan', 'batches', bundleName()));
    setBundles([]);
    setJob(null);
    setBusy(true);
    setDeletingBundle(null);
    setReadError(null);
    removingBundle.current = false;
    operation.current = false;
    const read = async (): Promise<void> => {
      const epoch = readEpoch.current;
      const fresh = () => active && current() && epoch === readEpoch.current && !operation.current && !removingBundle.current;
      try {
        // Пока запуск или удаление ждёт ответа, снимок jobs может описывать ещё прежнее состояние.
        if (operation.current || removingBundle.current) return;
        const jobs = await window.api.jobs.list();
        if (!fresh()) return;
        const relevant = jobs
          .filter(
            (item) =>
              item.project === project &&
              item.kind === 'tool' &&
              item.steps.some((step) => step.tool === 'export_edit_bundle') &&
              !hiddenJobs.current.has(item.id)
          )
          .sort((a, b) => b.startedAt.localeCompare(a.startedAt));
        const latest = relevant.find((item) => item.status === 'running') ?? relevant[0];
        const next = latest ? await window.api.jobs.get(latest.id) : null;
        if (!fresh()) return;
        const bundles = await load();
        if (!fresh()) return;
        setReadError(null);
        const summary = next?.status === 'done' ? parseSummary(next.log) : null;
        // Go перечисляет все внутренние готовые пакеты; журнал удалённого результата остаётся в истории.
        // Внешние папки в listBundles не входят и таким сравнением не проверяются.
        if (
          next &&
          summary &&
          normalizedBundlePath(summary.target).startsWith(`${normalizedBundlePath(project)}/plan/batches/`) &&
          !bundles.some((bundle) => normalizedBundlePath(bundle.dir) === normalizedBundlePath(summary.target))
        ) {
          hiddenJobs.current.add(next.id);
          setJob(null);
          return;
        }
        setJob(next);
        if (next && next.status !== 'running' && !announced.current.has(next.id)) {
          announced.current.add(next.id);
          setTarget(renewedBundleTarget);
          notify(next.status === 'done' ? projectTexts.bundle.built : projectTexts.bundle.failed, next.status === 'done' ? 'success' : 'error');
        }
      } catch (error) {
        if (fresh()) setReadError(describeError(error));
      } finally {
        if (active && current()) {
          if (!operation.current && !removingBundle.current) setBusy(false);
          timer = setTimeout(() => void read(), 1500);
        }
      }
    };
    void read();
    return () => {
      active = false;
      clearTimeout(timer);
      scope.invalidate();
    };
  }, [project, scope, load, notify, describeError]);

  const pickFolder = async (): Promise<void> => {
    const current = scope.capture(project);
    const folder = await window.api.dialog.pickFolder({ title: projectTexts.bundle.pickFolder });
    if (current() && folder) setTarget(joinPath(folder, bundleName()));
  };

  const run = async (): Promise<void> => {
    if (busy || operation.current || deletingBundle || job?.status === 'running') return;
    const current = scope.capture(project);
    operation.current = true;
    readEpoch.current++;
    loadVersion.current++;
    setBusy(true);
    try {
      const next = await window.api.production.exportBundle(project, { target, copy });
      if (current()) {
        // Отзываем и чтение, которое могло попасть между отправкой команды и принятием её ответа.
        readEpoch.current++;
        loadVersion.current++;
        setJob(next);
      }
    } catch (error) {
      if (current()) notify(describeError(error), 'error');
    } finally {
      if (current()) {
        operation.current = false;
        setBusy(false);
      }
    }
  };

  const summary = job?.status === 'done' ? parseSummary(job.log) : null;
  // Сборка и удаление пакетов не идут одновременно: обе операции меняют plan/batches.
  const operationReason =
    job?.status === 'running'
      ? projectTexts.bundle.waitBuilding
      : busy
        ? projectTexts.bundle.waitStarting
        : deletingBundle !== null
          ? projectTexts.bundle.waitDeleting
          : null;

  /** Удаляем папку собранного пакета вместе с копиями; исходники проекта остаются на месте. */
  const removeBundle = async (bundle: BundleInfo): Promise<void> => {
    if (removingBundle.current || busy || job?.status === 'running') return;
    const current = scope.capture(project);
    removingBundle.current = true;
    readEpoch.current++;
    loadVersion.current++;
    setDeletingBundle(bundle.dir);
    try {
      await window.api.production.removeBundle(project, bundle.dir);
      if (!current()) return;
      readEpoch.current++;
      loadVersion.current++;
      setBundles((current) => current.filter((item) => item.dir !== bundle.dir));
      // Сводка удалённого результата больше не предлагает открыть несуществующую папку.
      if (summary?.target === bundle.dir) {
        if (job) hiddenJobs.current.add(job.id);
        setJob(null);
      }
      await load();
      if (current()) notify(projectTexts.bundle.removed, 'success');
    } catch (error) {
      if (current()) notify(describeError(error), 'error');
    } finally {
      if (current()) {
        removingBundle.current = false;
        setDeletingBundle(null);
      }
    }
  };

  return { target, setTarget, copy, setCopy, bundles, job, busy, deletingBundle, readError, pickFolder, run, summary, operationReason, removeBundle };
}

export function EditBundleCard({ project }: { project: string }): ReactElement {
  const { notify, describeError } = useApp();
  const { target, setTarget, copy, setCopy, bundles, job, busy, deletingBundle, readError, pickFolder, run, summary, operationReason, removeBundle } =
    useEditBundleCard(project);
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
        <InventoryIcon color="action" />
        <Typography variant="subtitle1" fontWeight={600} sx={{ flex: 1 }}>
          {projectTexts.bundle.title}
        </Typography>
      </Box>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
        {projectTexts.bundle.description}
      </Typography>
      <Box sx={{ display: 'flex', gap: 1, alignItems: 'flex-start', flexWrap: 'wrap' }}>
        <TextField
          label={projectTexts.bundle.folder}
          value={target}
          onChange={(e) => setTarget(e.target.value)}
          sx={{ flex: 1, minWidth: 320 }}
          helperText={projectTexts.bundle.folderHelp}
        />
        <Button variant="outlined" startIcon={<FolderOpenIcon />} onClick={pickFolder} sx={{ mt: 0.25 }}>
          {projectTexts.bundle.outsideProject}
        </Button>
      </Box>
      <Box sx={{ display: 'flex', gap: 2, alignItems: 'center', flexWrap: 'wrap', mt: 1 }}>
        <FormControlLabel control={<Checkbox checked={copy} onChange={(e) => setCopy(e.target.checked)} />} label={projectTexts.bundle.copyMedia} />
        <ActionButton
          variant="contained"
          disabled={busy || deletingBundle !== null || job?.status === 'running'}
          disabledReason={operationReason}
          onClick={run}
          startIcon={job?.status === 'running' ? <CircularProgress size={16} color="inherit" aria-hidden /> : <BuildIcon />}
        >
          {job?.status === 'running' ? projectTexts.bundle.building : projectTexts.bundle.build}
        </ActionButton>
      </Box>
      {readError ? <Alert severity="error">{readError}</Alert> : null}
      {job ? (
        <Box sx={{ mt: 1.5 }}>
          {job.status === 'failed' || job.status === 'interrupted' ? <Alert severity="error">{projectTexts.bundle.buildFailed}</Alert> : null}
          {summary ? (
            <Alert
              severity="success"
              action={
                <Button
                  size="small"
                  startIcon={<FolderOpenIcon />}
                  onClick={() => window.api.shell.openPath(summary.target).catch((error) => notify(describeError(error), 'error'))}
                >
                  {commonTexts.openFolder}
                </Button>
              }
            >
              {projectTexts.bundle.summary({ shots: summary.shots, videos: summary.videos, copied: summary.copied })}
            </Alert>
          ) : null}
          <JobStatus running={job.status === 'running'} />
        </Box>
      ) : null}
      {bundles.length ? (
        <Stack spacing={0.5} sx={{ mt: 2 }}>
          <Typography variant="subtitle2">{projectTexts.bundle.builtList}</Typography>
          {bundles.map((b) => (
            <Box key={b.dir} sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
              <Typography variant="body2" sx={{ fontFamily: 'monospace', flex: 1 }} noWrap title={b.dir}>
                {b.dir.split(/[\\/]/).pop()}
              </Typography>
              <Chip size="small" variant="outlined" label={projectTexts.bundle.videos({ videos: b.videos, shots: b.shots })} />
              {b.copied ? <Chip size="small" variant="outlined" label={projectTexts.bundle.withMedia} /> : null}
              <Typography variant="caption" color="text.secondary">
                {b.createdAt ? <DateTime value={b.createdAt} /> : ''}
              </Typography>
              <Button
                size="small"
                startIcon={<FolderOpenIcon />}
                onClick={() => window.api.shell.openPath(b.dir).catch((error) => notify(describeError(error), 'error'))}
              >
                {commonTexts.open}
              </Button>
              <DestructiveButton
                icon
                label={projectTexts.bundle.remove}
                description={projectTexts.bundle.removeDescription({ folder: b.dir.split(/[\\/]/).pop() })}
                disabled={deletingBundle !== null || busy || job?.status === 'running'}
                disabledReason={operationReason}
                onConfirm={() => void removeBundle(b)}
              >
                <DeleteOutlineIcon fontSize="small" />
              </DestructiveButton>
            </Box>
          ))}
        </Stack>
      ) : null}
    </Paper>
  );
}

/** export_edit_bundle печатает JSON с корневыми скобками на отдельных строках. Компактные записи также читаются целиком. */
function parseSummary(log: string): { target: string; shots: number; videos: number; copied: number } | null {
  const lines = log.split(/\r?\n/);
  let end = -1;
  for (let index = lines.length - 1; index >= 0; index--) {
    const line = lines[index].trimEnd();
    if (line === '}') end = index;
    if (!line.startsWith('{')) continue;
    const record = line === '{' && end > index ? lines.slice(index, end + 1).join('\n') : line;
    end = -1;
    try {
      const data = JSON.parse(record) as { target: string; shots: number; videos: number; copied_files: number } | null;
      if (
        typeof data?.target === 'string' &&
        data.target &&
        [data.shots, data.videos, data.copied_files].every((count) => Number.isInteger(count) && count >= 0)
      )
        return { target: data.target, shots: data.shots, videos: data.videos, copied: data.copied_files };
    } catch {
      // Текст журнала и обрезанные записи не описывают готовый пакет.
    }
  }
  return null;
}

/** Сводка и список Go могут использовать разные разделители Windows; сравниваем границы папок целиком. */
function normalizedBundlePath(path: string): string {
  return path.replaceAll('\\', '/').replace(/\/+$/, '');
}
