import type { ReactElement } from 'react';
import { Accordion, AccordionDetails, AccordionSummary, Box, Button, List, ListItem, Stack, Typography } from '@mui/material';
import ArrowDownwardIcon from '@mui/icons-material/ArrowDownward';
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward';
import AddIcon from '@mui/icons-material/Add';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import FolderOpenIcon from '@mui/icons-material/FolderOpen';
import RemoveCircleOutlineIcon from '@mui/icons-material/RemoveCircleOutline';
import type { PreviousFolder } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { ActionIconButton } from '../../../components/ActionIconButton';
import { DestructiveButton } from '../../../components/DestructiveButton';
import { LinkedText } from '../../../components/LinkedText';
import { moveItem } from '../../../moveItem';

const texts = scenarioTexts.previous;

/** Порядок истории задают строки общего черновика. До первого чтения проекта
 * у строки есть только путь, после переноса может остаться только название. */
export function PreviousClipsEditor({
  folders,
  onChange,
  onPick,
  leaveReason,
  locked,
  defaultExpanded
}: {
  folders: PreviousFolder[];
  onChange(folders: PreviousFolder[]): void;
  onPick(id?: string): Promise<void>;
  leaveReason: string | null;
  locked: boolean;
  defaultExpanded: boolean;
}): ReactElement {
  return (
    <Accordion variant="outlined" disableGutters defaultExpanded={defaultExpanded}>
      <AccordionSummary expandIcon={<ExpandMoreIcon />}>
        <Typography variant="subtitle1" component="h2">
          {texts.title} ({folders.length})
        </Typography>
      </AccordionSummary>
      <AccordionDetails>
        <Stack spacing={1} inert={locked || undefined} sx={{ alignItems: 'flex-start' }}>
          <Typography variant="body2" color="text.secondary">
            <LinkedText text={texts.hint} disabledReason={leaveReason} />
          </Typography>
          {folders.length > 0 && (
            <List component="ol" disablePadding aria-label={texts.title} sx={{ width: '100%' }}>
              {folders.map(({ part, path }, index) => (
                <ListItem key={part.id} disableGutters divider={index < folders.length - 1} sx={{ gap: 1 }}>
                  <Typography variant="body2">{index + 1}.</Typography>
                  <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
                    {part.title && <Typography variant="subtitle2">{part.title}</Typography>}
                    <Typography variant="body2" color={!path ? 'warning.main' : part.title ? 'text.secondary' : 'text.primary'}>
                      {path || texts.missing}
                    </Typography>
                  </Box>
                  <Stack direction="row">
                    <ActionIconButton
                      size="small"
                      aria-label={texts.up(index + 1)}
                      disabled={index === 0}
                      disabledReason={texts.first}
                      onClick={() => onChange(moveItem(folders, index, -1))}
                    >
                      <ArrowUpwardIcon fontSize="small" />
                    </ActionIconButton>
                    <ActionIconButton
                      size="small"
                      aria-label={texts.down(index + 1)}
                      disabled={index === folders.length - 1}
                      disabledReason={texts.last}
                      onClick={() => onChange(moveItem(folders, index, 1))}
                    >
                      <ArrowDownwardIcon fontSize="small" />
                    </ActionIconButton>
                    <ActionIconButton size="small" aria-label={texts.choose(index + 1)} onClick={() => void onPick(part.id)}>
                      <FolderOpenIcon fontSize="small" />
                    </ActionIconButton>
                    <DestructiveButton
                      icon
                      label={texts.remove(index + 1)}
                      description={texts.removeHint}
                      confirmLabel={texts.removeConfirm}
                      onConfirm={() => onChange(folders.filter((row) => row.part.id !== part.id))}
                    >
                      <RemoveCircleOutlineIcon fontSize="small" />
                    </DestructiveButton>
                  </Stack>
                </ListItem>
              ))}
            </List>
          )}
          <Button color="success" startIcon={<AddIcon />} onClick={() => void onPick()}>
            {texts.add}
          </Button>
        </Stack>
      </AccordionDetails>
    </Accordion>
  );
}
