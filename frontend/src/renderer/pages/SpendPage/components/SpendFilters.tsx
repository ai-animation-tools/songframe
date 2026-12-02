/**
 * Фильтры страницы «Расход»: месяц или диапазон дат (по дате записи), часть сценария, вид, источник и статус.
 * Месяц — быстрый способ задать диапазон: он ставит первый и последний день, а ручное изменение дат его снимает.
 * Записи без даты при фильтре по дате не показываются; число скрытых названо в Alert под полями.
 */
import type { ReactElement } from 'react';
import { Alert, Button, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material';
import FilterAltOffIcon from '@mui/icons-material/FilterAltOff';
import { spendTexts } from '@shared/texts/spend';
import type { SpendPage } from '@shared/types';
import { EMPTY_FILTER, hasDateFilter, isFiltered, monthBounds, monthLabel, type SpendFilter } from '../spendTable';

const texts = spendTexts.filters;
const KINDS = Object.keys(texts.kinds) as (keyof typeof texts.kinds)[];
const SOURCES = Object.keys(texts.sources) as (keyof typeof texts.sources)[];
const STATUSES = Object.keys(texts.statuses) as (keyof typeof texts.statuses)[];

export function SpendFilters({
  filter,
  months,
  parts,
  undatedHidden,
  onChange
}: {
  filter: SpendFilter;
  /** Месяцы, в которых есть записи, ГГГГ-ММ. */
  months: string[];
  parts: SpendPage['parts'];
  /** Сколько записей без даты скрыто фильтром по дате. */
  undatedHidden: number;
  onChange(filter: SpendFilter): void;
}): ReactElement {
  const month = months.find((value) => {
    const bounds = monthBounds(value);
    return filter.from === bounds.from && filter.to === bounds.to;
  });
  const set = (patch: Partial<SpendFilter>): void => onChange({ ...filter, ...patch });
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="spend-filters">
      <Stack spacing={1.5}>
        <Typography variant="subtitle1" fontWeight={600} component="h2">
          {texts.title}
        </Typography>
        <Stack direction="row" spacing={1.5} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'flex-start' }}>
          <TextField
            select
            size="small"
            label={texts.month}
            value={month ?? ''}
            onChange={(event) => set(event.target.value ? monthBounds(event.target.value) : { from: '', to: '' })}
            sx={{ minWidth: 170 }}
          >
            <MenuItem value="">{texts.anyMonth}</MenuItem>
            {months.map((value) => (
              <MenuItem key={value} value={value}>
                {monthLabel(value)}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            size="small"
            type="date"
            label={texts.from}
            value={filter.from}
            onChange={(event) => set({ from: event.target.value })}
            slotProps={{ inputLabel: { shrink: true } }}
            sx={{ width: 160 }}
          />
          <TextField
            size="small"
            type="date"
            label={texts.to}
            value={filter.to}
            onChange={(event) => set({ to: event.target.value })}
            slotProps={{ inputLabel: { shrink: true } }}
            sx={{ width: 160 }}
          />
          <TextField select size="small" label={texts.part} value={filter.part} onChange={(event) => set({ part: event.target.value })} sx={{ minWidth: 190 }}>
            <MenuItem value="all">{texts.all}</MenuItem>
            {parts.map((part) => (
              <MenuItem key={part.id} value={part.id}>
                {part.title}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label={texts.kind}
            value={filter.kind}
            onChange={(event) => set({ kind: event.target.value as SpendFilter['kind'] })}
            sx={{ minWidth: 140 }}
          >
            <MenuItem value="all">{texts.all}</MenuItem>
            {KINDS.map((value) => (
              <MenuItem key={value} value={value}>
                {texts.kinds[value]}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label={texts.source}
            value={filter.source}
            onChange={(event) => set({ source: event.target.value as SpendFilter['source'] })}
            sx={{ minWidth: 160 }}
          >
            <MenuItem value="all">{texts.all}</MenuItem>
            {SOURCES.map((value) => (
              <MenuItem key={value} value={value}>
                {texts.sources[value]}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label={texts.status}
            value={filter.status}
            onChange={(event) => set({ status: event.target.value as SpendFilter['status'] })}
            sx={{ minWidth: 160 }}
          >
            <MenuItem value="all">{texts.all}</MenuItem>
            {STATUSES.map((value) => (
              <MenuItem key={value} value={value} title={texts.statusHints[value]}>
                {texts.statuses[value]}
              </MenuItem>
            ))}
          </TextField>
          <Button startIcon={<FilterAltOffIcon />} disabled={!isFiltered(filter)} onClick={() => onChange(EMPTY_FILTER)} sx={{ height: 40 }}>
            {texts.reset}
          </Button>
        </Stack>
        {hasDateFilter(filter) && undatedHidden > 0 ? <Alert severity="info">{texts.undatedHidden({ count: undatedHidden })}</Alert> : null}
      </Stack>
    </Paper>
  );
}
