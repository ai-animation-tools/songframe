import type { ReactElement } from 'react';
import { MenuItem, Stack, TextField, Typography } from '@mui/material';
import type { CastFile, ScenarioStory } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { assigned, cardName, storyAssignmentChanges, validRenames, type StoryDraft } from '../episodeBindings';

const t = scenarioTexts.story;

/** До утверждения видны снятия и переносы из сохранённого сюжета.
 * Выбор доступен и в сравнении, поэтому не требует ручной правки текста агента. */
export function StoryBindingChanges({
  saved,
  value,
  cast,
  onChange
}: {
  saved: ScenarioStory;
  value: StoryDraft;
  cast?: CastFile | null;
  onChange(value: StoryDraft): void;
}): ReactElement | null {
  const changes = storyAssignmentChanges(saved, value);
  if (!changes.length) return null;
  return (
    <Stack spacing={1.5} sx={{ overflowWrap: 'anywhere' }}>
      <Typography variant="h6">{t.castChanges}</Typography>
      {changes.map(({ ep, index, sources, targets, removed, transfers }) => {
        const cards = (need: string) =>
          assigned(saved.bindings ?? {}, ep.id, need)
            .map((id) => cardName(cast, id))
            .join(', ');
        return (
          <Stack key={ep.id} spacing={1.5}>
            <Typography variant="subtitle2">
              {removed ? t.removedEpisode(index + 1) : t.episode(index + 1)} · {ep.music} · {ep.action}
            </Typography>
            {sources
              .filter((from) => !transfers.some((item) => item.from === from))
              .map((from) => (
                <Typography key={from} color="warning.main">
                  {t.dropped(from, cards(from))}
                </Typography>
              ))}
            {targets.map((to) => {
              const selected = transfers.find((item) => item.to === to);
              const options = sources.filter((from) => !transfers.some((item) => item.from === from && item.to !== to));
              if (!options.length) return <Typography key={to}>{t.newRequirement(to)}</Typography>;
              return (
                <TextField
                  key={to}
                  select
                  label={t.assignment(to)}
                  value={selected?.from ?? ''}
                  slotProps={{ inputLabel: { shrink: true }, select: { displayEmpty: true, sx: { '& .MuiSelect-select': { whiteSpace: 'normal' } } } }}
                  onChange={(event) => {
                    const from = event.target.value;
                    const renames = validRenames(saved, value).filter((item) => item.episodeId !== ep.id || item.to !== to);
                    if (from) renames.push({ episodeId: ep.id, from, to });
                    onChange({ ...value, renames });
                  }}
                >
                  <MenuItem value="">{t.chooseAgain}</MenuItem>
                  {options.map((from) => (
                    <MenuItem key={from} value={from} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                      {t.transfer(from, cards(from))}
                    </MenuItem>
                  ))}
                </TextField>
              );
            })}
          </Stack>
        );
      })}
    </Stack>
  );
}
