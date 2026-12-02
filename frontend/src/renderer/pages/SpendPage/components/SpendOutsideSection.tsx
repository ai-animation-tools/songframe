/** Расход вне приложения: список внесённых строк с «Изменить» и «Удалить»; добавление — кнопка в панели страницы. */
import type { ReactElement } from 'react';
import { Box, Button, Paper, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material';
import DeleteIcon from '@mui/icons-material/Delete';
import EditIcon from '@mui/icons-material/Edit';
import { spendTexts } from '@shared/texts/spend';
import type { SpendRow } from '@shared/types';
import { spendAmount, spendSource } from '../../../components/SpendChips';
import { dayLabel, dayOf } from '../spendTable';

const texts = spendTexts.outside;

export function SpendOutsideSection({
  rows,
  busy,
  onEdit,
  onDelete
}: {
  rows: SpendRow[];
  busy: boolean;
  onEdit(row: SpendRow): void;
  onDelete(row: SpendRow): void;
}): ReactElement {
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="spend-outside">
      <Box sx={{ mb: 1 }}>
        <Typography variant="subtitle1" fontWeight={600} component="h2">
          {texts.title}
        </Typography>
        <Typography variant="body2" color="text.secondary">
          {texts.hint}
        </Typography>
      </Box>
      {rows.length ? (
        <Table size="small" aria-label={texts.title}>
          <TableHead>
            <TableRow>
              <TableCell>{texts.date}</TableCell>
              <TableCell>{texts.kind}</TableCell>
              <TableCell>{texts.amount}</TableCell>
              <TableCell>{texts.provider}</TableCell>
              <TableCell>{texts.note}</TableCell>
              <TableCell>{texts.actions}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.id} data-testid="spend-outside-row">
                <TableCell>{dayLabel(dayOf(row.at))}</TableCell>
                <TableCell>{spendTexts.filters.kinds[row.kind]}</TableCell>
                <TableCell>{row.amount === null ? '' : spendAmount({ amount: row.amount, unit: row.unit })}</TableCell>
                <TableCell>{row.unit === 'credits' ? spendSource(row.provider) : spendTexts.table.noPart}</TableCell>
                <TableCell sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{row.note}</TableCell>
                <TableCell sx={{ whiteSpace: 'nowrap' }}>
                  <Button size="small" startIcon={<EditIcon />} disabled={busy} onClick={() => onEdit(row)} aria-label={texts.editRow({ note: row.note })}>
                    {texts.edit}
                  </Button>
                  <Button
                    size="small"
                    color="error"
                    startIcon={<DeleteIcon />}
                    disabled={busy}
                    onClick={() => onDelete(row)}
                    aria-label={texts.deleteRow({ note: row.note })}
                  >
                    {texts.delete}
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {texts.empty}
        </Typography>
      )}
    </Paper>
  );
}
