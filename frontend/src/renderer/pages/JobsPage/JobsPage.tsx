/** Единая хронология сохраняет штатные карточки и операции двух разных API заданий. */
import { jobsTexts } from '@shared/texts/jobs';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { useEffect, useState, type ReactElement } from 'react';
import { ActionButton } from '../../components/ActionButton';
import { usePageLoading } from '../../components/PageLoader';
import { useSearchParams } from 'react-router-dom';
import { Alert, AlertTitle, Box, Chip, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material';
import BugReportOutlinedIcon from '@mui/icons-material/BugReportOutlined';
import ReplayIcon from '@mui/icons-material/Replay';
import { PageActionBar } from '../../components/PageActionBar';
import type { AgentJob } from '@shared/agents';
import type { JobInfo, PreviousSessionInfo } from '@shared/types';
import { formatDateTime } from '../../format';
import { AgentJobCard } from '../../components/AgentJobCard';
import { AgentRetryDialog } from '../../components/AgentRetryDialog';
import { useApp } from '../../state';
import { ToolJobEntry } from './components';
import { useJobsJournal } from './useJobsJournal';

/**
 * Журнал заданий: общая хронология заданий агентов и инструментов по проектам — состояние, журнал, отмена и повтор
 * задания агента, предупреждение о сбое прошлого сеанса и сохранение отчёта диагностики.
 */
export function JobsPage(): ReactElement {
  const { state, notify, describeError } = useApp();
  const journal = useJobsJournal();
  const readFailed = journal.toolsError !== null || journal.agentsError !== null;
  // Общий прелоадер нужен до первого результата. Повтор оставляет видимыми причину и независимые действия.
  usePageLoading(journal.loading && !readFailed && !journal.tools.length && !journal.agents.length);
  const [saving, setSaving] = useState(false);
  // Сбой прошлого сеанса виден весь текущий сеанс; недоступность сведений не мешает странице.
  const [previousCrash, setPreviousCrash] = useState<PreviousSessionInfo | null>(null);
  useEffect(() => {
    let active = true;
    window.api.diagnostics
      .previousSession()
      .then((info) => {
        if (active) setPreviousCrash(info?.crashed ? info : null);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);
  const [params, setParams] = useSearchParams();
  const selectedId = params.get('job');
  const [scope, setScope] = useState('current');
  const [retry, setRetry] = useState<AgentJob | null>(null);
  const entries = [...journal.tools.map((job) => ({ type: 'tool' as const, job })), ...journal.agents.map((job) => ({ type: 'agent' as const, job }))].sort(
    (a, b) => b.job.startedAt.localeCompare(a.job.startedAt)
  );
  const projects = [
    ...new Set([...(state?.history.map((project) => project.path) ?? []), ...entries.flatMap(({ job }) => (job.project ? [job.project] : []))])
  ];
  const projectName = (path: string): string => state?.history.find((project) => project.path === path)?.name ?? path;
  const selectedEntry = entries.find(({ job }) => job.id === selectedId);
  // Прямая ссылка выбирает проект записи; ручной выбор фильтра снимает привязку к ней.
  const selectedScope = selectedEntry ? (selectedEntry.job.project === state?.current ? 'current' : (selectedEntry.job.project ?? 'global')) : scope;
  const project = selectedScope === 'current' ? state?.current : selectedScope;
  const visible = entries.filter(({ job }) => selectedScope === 'all' || (selectedScope === 'global' ? !job.project : !job.project || job.project === project));
  const selectedVisible = visible.some(({ job }) => job.id === selectedId);

  const copyJob = async (job: JobInfo): Promise<void> => {
    try {
      await navigator.clipboard.writeText(await window.api.jobs.copyText(job.id));
      notify(jobsTexts.copied({ title: job.title }), 'success');
    } catch (error) {
      notify(describeError(error), 'error');
    }
  };

  const saveReport = async (): Promise<void> => {
    setSaving(true);
    try {
      const path = await window.api.diagnostics.saveReport();
      if (path) notify(jobsTexts.reportSaved({ path }), 'success');
    } catch (error) {
      notify(describeError(error), 'error');
    } finally {
      setSaving(false);
    }
  };

  useEffect(() => {
    // Прямой переход с рабочей страницы прокручивает хронологию к нужной записи.
    if (selectedId && selectedVisible) document.getElementById(`job-${selectedId}`)?.scrollIntoView({ block: 'center' });
  }, [selectedId, selectedVisible]);

  return (
    <Stack spacing={2} sx={{ width: '100%', minWidth: 0 }}>
      <PageActionBar>
        <Typography variant="h5">{navigationTexts.pages.jobs}</Typography>
        <Box sx={{ flex: 1 }} />
        <TextField
          select
          size="small"
          label={navigationTexts.pages.project}
          value={selectedScope}
          onChange={(event) => {
            setScope(event.target.value);
            setParams({}, { replace: true });
          }}
          sx={{ minWidth: 240, maxWidth: '100%' }}
        >
          <MenuItem value="current">{state?.current ? jobsTexts.currentProject({ name: projectName(state.current) }) : jobsTexts.globalJobs}</MenuItem>
          <MenuItem value="all">{jobsTexts.allProjects}</MenuItem>
          <MenuItem value="global">{jobsTexts.onlyGlobalJobs}</MenuItem>
          {projects
            .filter((path) => path !== state?.current)
            .map((path) => (
              <MenuItem key={path} value={path}>
                {projectName(path)}
              </MenuItem>
            ))}
        </TextField>
        <ActionButton
          startIcon={<BugReportOutlinedIcon />}
          disabled={saving}
          disabledReason={jobsTexts.savingReport}
          onClick={() => void saveReport()}
          title={jobsTexts.reportDescription}
        >
          {jobsTexts.saveReport}
        </ActionButton>
      </PageActionBar>
      <Typography variant="body2" color="text.secondary">
        {jobsTexts.description}
      </Typography>
      {previousCrash && (
        <Alert
          severity="warning"
          action={
            <ActionButton color="inherit" size="small" disabled={saving} disabledReason={jobsTexts.savingReport} onClick={() => void saveReport()}>
              {jobsTexts.saveReportShort}
            </ActionButton>
          }
        >
          <AlertTitle>{jobsTexts.previousCrashTitle}</AlertTitle>
          {jobsTexts.previousCrash({
            startedAt: previousCrash.startedAt ? formatDateTime(previousCrash.startedAt) : null,
            version: previousCrash.version
          })}
        </Alert>
      )}
      {journal.toolsError && <Alert severity="error">{jobsTexts.refreshFailed({ reason: journal.toolsError })}</Alert>}
      {journal.agentsError && (
        <Alert
          severity="error"
          action={
            <ActionButton
              size="small"
              startIcon={<ReplayIcon />}
              disabled={journal.agentsLoading}
              disabledReason={jobsTexts.agentListReadingReason}
              onClick={journal.retryAgents}
            >
              {commonTexts.retry}
            </ActionButton>
          }
        >
          {jobsTexts.agentListReadFailed({ reason: journal.agentsError })}
        </Alert>
      )}
      {!visible.length && !readFailed && <Typography color="text.secondary">{journal.loading ? jobsTexts.loading : jobsTexts.empty}</Typography>}
      {visible.map((entry) => (
        <Paper
          key={`${entry.type}-${entry.job.id}`}
          id={`job-${entry.job.id}`}
          variant="outlined"
          sx={{ p: 2, scrollMarginTop: 70, borderColor: entry.job.id === selectedId ? 'primary.main' : 'divider' }}
        >
          <Stack spacing={1} sx={{ minWidth: 0 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
              <Chip size="small" variant="outlined" label={entry.type === 'agent' ? jobsTexts.agent : jobsTexts.tool} />
              <Typography variant="caption" color="text.secondary" title={entry.job.project ?? undefined} sx={{ overflowWrap: 'anywhere' }}>
                {entry.job.project ? projectName(entry.job.project) : jobsTexts.globalJob}
              </Typography>
            </Box>
            {entry.type === 'agent' ? (
              <AgentJobCard job={entry.job} onCancel={journal.cancel} onRetry={setRetry} />
            ) : (
              <ToolJobEntry job={entry.job} onCopy={(job) => void copyJob(job)} />
            )}
          </Stack>
        </Paper>
      ))}
      {retry && <AgentRetryDialog key={retry.id} job={retry} onClose={() => setRetry(null)} />}
    </Stack>
  );
}
