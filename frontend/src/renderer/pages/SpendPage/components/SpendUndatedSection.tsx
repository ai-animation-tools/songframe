/**
 * Записи без даты: старые записи журнала, у которых дата не известна. Пользователь ставит день в строке и
 * сохраняет его (spend.setDate): запись получает месяц и курс в долларах. Раздел показывает все такие записи клипа,
 * фильтры страницы на него не действуют, и виден только пока такие записи есть.
 */
import { useState, type ReactElement } from 'react';
import { Box, Button, Chip, Paper, Stack, Table, TableBody, TableCell, TableHead, TableRow, TextField, Typography } from '@mui/material';
import SaveIcon from '@mui/icons-material/Save';
import { spendTexts } from '@shared/texts/spend';
import type { SpendRow } from '@shared/types';
import { spendAmount, spendSource } from '../../../components/SpendChips';
import { isUnpricedOwn } from '../spendTable';

const texts = spendTexts.undated;

/** Чья это запись: план или «Кастинг» с началом описания. */
export function undatedRecordLabel(row: SpendRow): string {
  if (row.source === 'casting') return row.note ? `${texts.casting}: ${row.note}` : texts.casting;
  return row.shot;
}

function UndatedRow({ row, busy, onSave }: { row: SpendRow; busy: boolean; onSave(row: SpendRow, date: string): void }): ReactElement {
  const [date, setDate] = useState('');
  const record = undatedRecordLabel(row);
  return (
    <TableRow data-testid="spend-undated-row">
      <TableCell>
        <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <span>{record}</span>
          <Chip size="small" variant="outlined" label={spendTexts.filters.statuses[row.status]} />
        </Stack>
      </TableCell>
      <TableCell>{spendTexts.filters.kinds[row.kind]}</TableCell>
      <TableCell>
        {isUnpricedOwn(row) ? (
          <Chip size="small" variant="outlined" label={texts.unpricedAmount} title={spendTexts.table.unpricedHint} />
        ) : row.amount === null ? (
          <Chip size="small" color="warning" label={texts.unknownAmount} />
        ) : (
          `${spendAmount({ amount: row.amount, unit: row.unit })}${row.unit === 'credits' ? ` (${spendSource(row.provider)})` : ''}`
        )}
      </TableCell>
      <TableCell>
        <TextField
          size="small"
          type="date"
          value={date}
          onChange={(event) => setDate(event.target.value)}
          slotProps={{ htmlInput: { 'aria-label': texts.dateLabel({ record }) } }}
          sx={{ width: 170 }}
        />
      </TableCell>
      <TableCell>
        <Button
          size="small"
          variant="contained"
          startIcon={<SaveIcon />}
          disabled={busy || !date}
          onClick={() => onSave(row, date)}
          aria-label={texts.saveRow({ record })}
        >
          {texts.save}
        </Button>
      </TableCell>
    </TableRow>
  );
}

export function SpendUndatedSection({
  rows,
  busy,
  onSave
}: {
  rows: SpendRow[];
  busy: boolean;
  onSave(row: SpendRow, date: string): void;
}): ReactElement | null {
  if (!rows.length) return null;
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="spend-undated">
      <Box sx={{ mb: 1 }}>
        <Typography variant="subtitle1" fontWeight={600} component="h2">
          {texts.title} ({rows.length})
        </Typography>
        <Typography variant="body2" color="text.secondary">
          {texts.hint}
        </Typography>
      </Box>
      <Table size="small" aria-label={texts.title}>
        <TableHead>
          <TableRow>
            <TableCell>{texts.record}</TableCell>
            <TableCell>{texts.kind}</TableCell>
            <TableCell>{texts.amount}</TableCell>
            <TableCell>{texts.date}</TableCell>
            <TableCell />
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row) => (
            <UndatedRow key={row.id} row={row} busy={busy} onSave={onSave} />
          ))}
        </TableBody>
      </Table>
    </Paper>
  );
}
