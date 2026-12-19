/** Единая хронология сохраняет штатные карточки и операции двух разных API заданий. */
import { jobsTexts } from '@shared/texts/jobs';
import { commonTexts } from '@shared/texts/common';
import { navigationTexts } from '@shared/texts/navigation';
import { useEffect, useState, type ReactElement } from 'react';
import { ActionButton } from '../../components/ActionButton';
import { usePageLoading } from '../../components/PageLoader';
import { useSearchParams } from 'react-router-dom';
import { Alert, AlertTitle, Box, Button, InputAdornment, MenuItem, Paper, Stack, TextField, ToggleButtonGroup, ToggleButton, Typography } from '@mui/material';
import BugReportOutlinedIcon from '@mui/icons-material/BugReportOutlined';
import ReplayIcon from '@mui/icons-material/Replay';
import { PageActionBar } from '../../components/PageActionBar';
import type { AgentJob } from '@shared/agents';
import type { JobInfo, PreviousSessionInfo } from '@shared/types';
import { formatDateTime } from '../../format';
import { AgentJobCard } from '../../components/AgentJobCard';
import { AgentRetryDialog } from '../../components/AgentRetryDialog';
import { useApp } from '../../state';
import { JournalEntry, PromptLogEntry, ToolJobEntry } from './components';
import SearchIcon from '@mui/icons-material/Search';
import FilterAltOffIcon from '@mui/icons-material/FilterAltOff';
import { promptLogTexts } from '@shared/texts/prompt-log';
import { usePromptLog } from './usePromptLog';
import { journalJobs, journalRows, matchesRow, type JournalFilter } from './journal';
import { useJobsJournal } from './useJobsJournal';

const filters = Object.keys(jobsTexts.filters) as JournalFilter[];

/**
 * Журнал заданий: общая хронология заданий агентов и инструментов по проектам — состояние, журнал, отмена и повтор
 * задания агента, предупреждение о сбое прошлого сеанса и сохранение отчёта диагностики.
 */
export function JobsPage(): ReactElement {
  const { state, notify, describeError } = useApp();
  const journal = useJobsJournal();
  const readFailed = journal.toolsError !== null || journal.agentsError !== null;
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
  const [search, setSearch] = useState('');
  const [filter, setFilter] = useState<JournalFilter>('all');
  const query = search.trim().toLowerCase();
  const jobs = journalJobs(journal.agents, journal.tools);
  const projects = [
    ...new Set([
      ...(state?.current ? [state.current] : []),
      ...(state?.history.map((project) => project.path) ?? []),
      ...jobs.flatMap(({ job }) => (job.project ? [job.project] : []))
    ])
  ];
  const projectName = (path: string): string => state?.history.find((project) => project.path === path)?.name ?? path;
  const selectedEntry = jobs.find(({ job }) => job.id === selectedId);
  // Прямая ссылка выбирает проект записи; ручной выбор фильтра снимает привязку к ней.
  const selectedProject = selectedEntry?.job.project ?? null;
  const selectedScope = selectedEntry ? (selectedProject === (state?.current ?? null) ? 'current' : (selectedProject ?? 'global')) : scope;
  const project = selectedScope === 'current' ? state?.current : selectedScope;
  const paths = selectedScope === 'all' ? projects : project && project !== 'global' ? [project] : [];
  const { logs, loading } = usePromptLog(paths, query);
  const included = jobs.filter(({ job }) => !job.project || paths.includes(job.project));
  const entries = journalRows(included, logs);
  // Уже прочитанные отправки доступны, пока загружаются задания.
  usePageLoading(journal.loading && !readFailed && !entries.length && !logs.some((log) => log.error));
  const visible = entries.filter((entry) => matchesRow(entry, filter, query));
  const selectedVisible = visible.some((entry) => entry.type !== 'send' && entry.job.id === selectedId);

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
          sx={{ minWidth: 240, maxWidth: '40%' }}
        >
          <MenuItem value="current">{state?.current ? jobsTexts.currentProject({ name: projectName(state.current) }) : jobsTexts.globalJobs}</MenuItem>
          <MenuItem value="all">{jobsTexts.allProjects}</MenuItem>
          {state?.current && <MenuItem value="global">{jobsTexts.onlyGlobalJobs}</MenuItem>}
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

      <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap' }}>
        <TextField
          type="search"
          placeholder={jobsTexts.search}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          sx={{ flex: '1 1 320px' }}
          slotProps={{
            htmlInput: { 'aria-label': jobsTexts.search },
            input: {
              startAdornment: (
                <InputAdornment position="start">
                  <SearchIcon fontSize="small" />
                </InputAdornment>
              )
            }
          }}
        />
        <ToggleButtonGroup
          exclusive
          size="small"
          value={filter}
          onChange={(_, value: JournalFilter | null) => {
            if (value) setFilter(value);
          }}
          aria-label={jobsTexts.filter}
        >
          {filters.map((value) => (
            <ToggleButton key={value} value={value}>
              {jobsTexts.filters[value]}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
      </Stack>
      <Typography variant="body2" color="text.secondary">
        {entries.length > 0 && <>{promptLogTexts.count({ shown: visible.length, total: entries.length })} · </>}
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
      {logs.map(
        (log) =>
          log.error && (
            <Alert severity="error" key={log.project}>
              {projectName(log.project)} · {promptLogTexts.loadFailed({ reason: log.error })}
            </Alert>
          )
      )}
      {!visible.length && !readFailed && !logs.some((log) => log.error) && (
        <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
          <Typography color="text.secondary">
            {journal.loading || loading ? jobsTexts.loading : entries.length ? jobsTexts.emptyFiltered : jobsTexts.empty}
          </Typography>
          {entries.length > 0 && !loading && (
            <Button
              startIcon={<FilterAltOffIcon />}
              onClick={() => {
                setFilter('all');
                setSearch('');
              }}
            >
              {jobsTexts.resetFilters}
            </Button>
          )}
        </Stack>
      )}
      {visible.length > 0 && (
        <Paper variant="outlined">
          {visible.map((entry) => {
            const selected = entry.type !== 'send' && entry.job.id === selectedId;
            return (
              <JournalEntry key={entry.key} entry={entry} selected={selected} projectLabel={entry.project ? projectName(entry.project) : jobsTexts.globalJob}>
                <Stack spacing={2} sx={{ minWidth: 0 }}>
                  {entry.type === 'agent' && <AgentJobCard job={entry.job} onCancel={journal.cancel} onRetry={setRetry} />}
                  {entry.type === 'tool' && <ToolJobEntry job={entry.job} onCopy={(job) => void copyJob(job)} />}
                  {entry.sends.map((send) => (
                    <PromptLogEntry key={send.id} project={entry.project} entry={send} />
                  ))}
                </Stack>
              </JournalEntry>
            );
          })}
        </Paper>
      )}
      {retry && <AgentRetryDialog key={retry.id} job={retry} onClose={() => setRetry(null)} />}
    </Stack>
  );
}
