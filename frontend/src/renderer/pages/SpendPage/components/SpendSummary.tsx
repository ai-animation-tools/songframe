/**
 * Итог по показанным записям: суммы по единицам отдельно для принятого, потерянного и остального и общий итог в $.
 * Единицы не складываются; $ считается только по записям, у которых он известен, а число остальных названо рядом.
 * Без покупок в «Настройках» доллары не считаются, и это сказано заметным Alert со ссылкой; суммы трат сверх
 * купленного, оценённые по текущей средней цене, отмечены рядом с итогом.
 */
import type { ReactElement } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { Alert, Button, Chip, Paper, Stack, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material';
import SettingsIcon from '@mui/icons-material/Settings';
import { spendTexts } from '@shared/texts/spend';
import { spendAmount } from '../../../components/SpendChips';
import type { Bucket, SpendSummary as Summary, UnitSum } from '../spendTable';
import { unitName, unitSumLabel } from './UnitSums';

const texts = spendTexts.summary;

/** Сумма набора в этой единице или прочерк. */
function cell(bucket: Bucket, unit: UnitSum): string {
  const found = bucket.sums.find((sum) => sum.key === unit.key);
  return found ? unitSumLabel(found) : texts.none;
}

/** Сумма в $ набора или прочерк. */
function usdCell(bucket: Bucket): string {
  return bucket.hasUsd ? spendAmount({ amount: bucket.usd, unit: 'USD' }) : texts.none;
}

export function SpendSummary({ summary, hasPurchases, rows }: { summary: Summary; hasPurchases: boolean; rows: number }): ReactElement {
  const total = summary.total;
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="spend-summary">
      <Stack spacing={1.5}>
        <Typography variant="subtitle1" fontWeight={600} component="h2">
          {texts.title}
        </Typography>
        {rows && !hasPurchases ? (
          <Alert
            severity="info"
            action={
              <Button color="inherit" size="small" component={RouterLink} to="/settings" startIcon={<SettingsIcon />}>
                {texts.openSettings}
              </Button>
            }
          >
            {texts.noPurchases}
          </Alert>
        ) : null}
        {total.unknown ? <Alert severity="warning">{texts.unknown({ count: total.unknown })}</Alert> : null}
        <Table size="small" aria-label={texts.title}>
          <TableHead>
            <TableRow>
              <TableCell>{texts.unit}</TableCell>
              <TableCell>{texts.accepted}</TableCell>
              <TableCell>{texts.lost}</TableCell>
              <TableCell title={texts.otherHint}>{texts.other}</TableCell>
              <TableCell>{texts.total}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {summary.units.map((unit) => (
              <TableRow key={unit.key}>
                <TableCell>{unitName(unit)}</TableCell>
                <TableCell>{cell(summary.accepted, unit)}</TableCell>
                <TableCell>{cell(summary.lost, unit)}</TableCell>
                <TableCell>{cell(summary.other, unit)}</TableCell>
                <TableCell sx={{ fontWeight: 600 }}>{cell(total, unit)}</TableCell>
              </TableRow>
            ))}
            <TableRow>
              <TableCell title={texts.usdHint} sx={{ fontWeight: 600 }}>
                {texts.usdRow}
              </TableCell>
              <TableCell>{usdCell(summary.accepted)}</TableCell>
              <TableCell>{usdCell(summary.lost)}</TableCell>
              <TableCell>{usdCell(summary.other)}</TableCell>
              <TableCell sx={{ fontWeight: 600 }} data-testid="spend-total-usd">
                <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                  <span>{usdCell(total)}</span>
                  {total.noUsd ? <Chip size="small" color="warning" label={texts.noUsd({ count: total.noUsd })} title={texts.noUsdHint} /> : null}
                  {total.usdEstimated ? (
                    <Chip size="small" color="warning" label={texts.usdEstimated({ count: total.usdEstimated })} title={texts.usdEstimatedHint} />
                  ) : null}
                </Stack>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </Stack>
    </Paper>
  );
}
