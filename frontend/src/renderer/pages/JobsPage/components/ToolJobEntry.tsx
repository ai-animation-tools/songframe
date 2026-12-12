/** Запись задания инструментов в журнале: карточка, хвост журнала прошлого сеанса с диска и копирование для разработчика. */
import { jobsTexts } from '@shared/texts/jobs';
import { commonTexts } from '@shared/texts/common';
import { useEffect, useState, type ReactElement } from 'react';
import { Alert, Box, Button, Stack, Typography } from '@mui/material';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import ReplayIcon from '@mui/icons-material/Replay';
import type { JobInfo } from '@shared/types';
import { JobCard } from '../../../components/JobCard';
import { describeError } from '../../../state';

/** List даёт метаданные прошлых заданий. Пустоту журнала подтверждает только успешный Get. */
export function ToolJobEntry({ job, onCopy }: { job: JobInfo; onCopy: (job: JobInfo) => void }): ReactElement {
  const [read, setRead] = useState<{ id: string; job: JobInfo | null; error: string | null } | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!job.previousSession) return;
    let active = true;
    setRead(null);
    window.api.jobs.get(job.id).then(
      (next) => {
        if (active) setRead({ id: job.id, job: next, error: next ? null : jobsTexts.toolLogUnavailable });
      },
      (reason) => {
        if (active) setRead({ id: job.id, job: null, error: describeError(reason) });
      }
    );
    return () => {
      active = false;
    };
  }, [job.id, job.previousSession, attempt]);

  const detail = job.previousSession && read?.id === job.id ? read : null;
  const placeholder =
    job.previousSession &&
    !detail?.job &&
    (detail?.error != null ? (
      <Alert
        severity="error"
        sx={{ mt: 0.5, overflowWrap: 'anywhere' }}
        action={
          <Button size="small" startIcon={<ReplayIcon />} onClick={() => setAttempt((value) => value + 1)}>
            {commonTexts.retry}
          </Button>
        }
      >
        {jobsTexts.toolLogReadFailed({ reason: detail.error })}
      </Alert>
    ) : (
      <Typography variant="caption" color="text.secondary" role="status">
        {jobsTexts.readingToolLog}
      </Typography>
    ));
  return (
    <Stack spacing={0.5} sx={{ minWidth: 0 }}>
      <JobCard job={detail?.job ?? job} logPlaceholder={placeholder || undefined} />
      <Box>
        <Button size="small" startIcon={<ContentCopyIcon />} onClick={() => onCopy(job)}>
          {jobsTexts.copyLog}
        </Button>
      </Box>
    </Stack>
  );
}
