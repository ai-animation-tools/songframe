/** Суммы набора записей по единицам, по строке на единицу; неизвестные суммы — предупреждающей отметкой. */
import type { ReactElement } from 'react';
import { Chip, Stack, Typography } from '@mui/material';
import { spendTexts } from '@shared/texts/spend';
import { spendAmount, spendSource } from '../../../components/SpendChips';
import type { Bucket, UnitSum } from '../spendTable';

/** Сумма в своей единице; кредиты называют сервис из реестра. */
export function unitSumLabel(sum: UnitSum): string {
  const amount = spendAmount(sum);
  return sum.unit === 'credits' ? `${amount} (${spendSource(sum.provider)})` : amount;
}

/** Название единицы для заголовка строки: «кредиты (Сервис)», «₽», «$». */
export function unitName(sum: Pick<UnitSum, 'provider' | 'unit'>): string {
  const units: Record<string, string> = spendTexts.dialog.units;
  const name = (sum.unit && units[sum.unit]) || sum.unit || spendTexts.table.noUsd;
  return sum.unit === 'credits' ? `${name} (${spendSource(sum.provider)})` : name;
}

export function UnitSums({ bucket, showUnknown = false }: { bucket: Bucket; showUnknown?: boolean }): ReactElement {
  if (!bucket.sums.length && !(showUnknown && bucket.unknown)) {
    if (bucket.unpriced) {
      return <Chip size="small" variant="outlined" label={spendTexts.table.unpriced} title={spendTexts.table.unpricedHint} />;
    }
    return (
      <Typography variant="body2" color="text.secondary">
        {spendTexts.table.noUsd}
      </Typography>
    );
  }
  return (
    <Stack spacing={0.25} sx={{ alignItems: 'flex-start' }}>
      {bucket.sums.map((sum) => (
        <Typography key={sum.key} variant="body2">
          {unitSumLabel(sum)}
        </Typography>
      ))}
      {showUnknown && bucket.unknown ? (
        <Chip size="small" color="warning" label={spendTexts.table.unknown({ count: bucket.unknown })} title={spendTexts.table.unknownHint} />
      ) : null}
    </Stack>
  );
}
