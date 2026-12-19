/** В свёрнутой строке виден итог задания и отдельно — иной итог отправки. */
import { useId, type ReactElement, type ReactNode } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Box, Typography } from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import { promptLogTexts } from '@shared/texts/prompt-log';
import { formatDateTime } from '../../../format';
import { STATUS_COLORS, type Row } from '../journal';

export function JournalEntry({
  entry,
  projectLabel,
  selected,
  children
}: {
  entry: Row;
  projectLabel: string;
  selected: boolean;
  children: ReactNode;
}): ReactElement {
  const id = useId();
  return (
    <Accordion
      id={selected ? `job-${entry.job.id}` : undefined}
      disableGutters
      defaultExpanded={selected}
      elevation={0}
      slotProps={{ transition: { unmountOnExit: true } }}
      sx={{ scrollMarginTop: 100 }}
    >
      <AccordionSummary
        id={id}
        aria-controls={id + '-panel'}
        expandIcon={<ExpandMoreIcon />}
        sx={{
          bgcolor: selected ? 'action.selected' : undefined,
          '&.Mui-focusVisible': { bgcolor: 'transparent', outline: '2px solid', outlineColor: 'primary.main', outlineOffset: -2 },
          '& .MuiAccordionSummary-content': { minWidth: 0 }
        }}
      >
        <Box
          component="span"
          sx={{
            display: 'grid',
            width: '100%',
            gridTemplateColumns: '130px minmax(0,1fr) 85px 120px 130px',
            alignItems: 'center',
            gap: 1.5,
            overflowWrap: 'anywhere'
          }}
        >
          <Typography component="span" variant="caption" color="text.secondary">
            {formatDateTime(entry.job.startedAt)}
          </Typography>
          <Box component="span">
            <Typography component="span" variant="body2" fontWeight={600}>
              {entry.title}
            </Typography>
            <Typography component="span" variant="caption" color="text.secondary" title={entry.project || undefined} sx={{ display: 'block' }}>
              {projectLabel}
            </Typography>
          </Box>
          <Typography component="span" variant="body2">
            {entry.sends[0]?.place?.shot}
          </Typography>
          <Typography component="span" variant="body2" color="text.secondary">
            {entry.executor}
          </Typography>
          <Box component="span">
            <Typography component="span" variant="body2" color={STATUS_COLORS[entry.status] + '.main'}>
              {promptLogTexts.statuses[entry.status]}
            </Typography>
            {entry.type !== 'send' &&
              entry.sends
                .filter((send) => send.status !== entry.status)
                .map((send) => (
                  <Typography key={send.id} component="span" variant="caption" color={STATUS_COLORS[send.status] + '.main'} sx={{ display: 'block' }}>
                    {promptLogTexts.sendStatus({ status: promptLogTexts.statuses[send.status] })}
                  </Typography>
                ))}
          </Box>
        </Box>
      </AccordionSummary>
      <AccordionDetails>{children}</AccordionDetails>
    </Accordion>
  );
}
