/**
 * Таблица расхода по планам: строка на план с принятым, потерянным, расходом в работе и итогом по единицам и в $,
 * затем отдельные строки «Кастинг» и «Вне приложения». Колонки сортируются; строки плана ведут в окно «Расход Mxx»
 * и к плану на «Производстве». Итог в $ с тратами сверх купленного отмечен «по оценке». Таблице нужна ширина окна 1320×860: колонки сумм переносят единицы строками.
 */
import { Fragment, type ReactElement } from 'react';
import { useNavigate } from 'react-router-dom';
import { Box, Chip, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TableSortLabel, Typography } from '@mui/material';
import BuildIcon from '@mui/icons-material/Build';
import ReceiptLongIcon from '@mui/icons-material/ReceiptLong';
import { generationTexts } from '@shared/texts/generation';
import { spendTexts } from '@shared/texts/spend';
import { ActionIconButton } from '../../../components/ActionIconButton';
import { spendAmount, spendSource } from '../../../components/SpendChips';
import { shotPageRoute } from '../../../components/shotRoutes';
import type { SortColumn, SortState, SpendGroup } from '../spendTable';
import { UnitSums } from './UnitSums';

const texts = spendTexts.table;

const COLUMNS: { id: SortColumn; label: string; width: number | string }[] = [
  { id: 'shot', label: texts.shot, width: '8%' },
  { id: 'part', label: texts.part, width: '15%' },
  { id: 'accepted', label: texts.accepted, width: '15%' },
  { id: 'lost', label: texts.lost, width: '15%' },
  { id: 'working', label: texts.working, width: '13%' },
  { id: 'total', label: texts.total, width: '15%' },
  { id: 'usd', label: texts.usd, width: '9%' }
];

export function SpendPlansTable({
  groups,
  sort,
  partTitle,
  onSort,
  onOpenSpend
}: {
  groups: SpendGroup[];
  sort: SortState;
  partTitle(id: string): string;
  onSort(column: SortColumn): void;
  onOpenSpend(shot: string): void;
}): ReactElement {
  const navigate = useNavigate();
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="spend-table">
      <Typography variant="subtitle1" fontWeight={600} component="h2" sx={{ mb: 1 }}>
        {texts.title}
      </Typography>
      <TableContainer>
        <Table size="small" aria-label={texts.title} sx={{ tableLayout: 'fixed', width: '100%', minWidth: 0 }}>
          <TableHead>
            <TableRow>
              {COLUMNS.map((column) => (
                <TableCell key={column.id} sx={{ width: column.width }} sortDirection={sort.column === column.id ? sort.direction : false}>
                  <TableSortLabel
                    active={sort.column === column.id}
                    direction={sort.column === column.id ? sort.direction : 'asc'}
                    onClick={() => onSort(column.id)}
                    title={texts.sortBy({ column: column.label })}
                  >
                    {column.label}
                  </TableSortLabel>
                </TableCell>
              ))}
              <TableCell sx={{ width: 104 }}>{texts.actions}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {groups.map((group) => {
              const plan = group.kind === 'plan';
              // Итоги уже учитывают каждую запись один раз. Пояснения относятся к отдельным заказам этой группы.
              const details = group.rows.flatMap((row) => {
                const charge = generationTexts.spendCharge(row);
                return charge ? [{ row, charge }] : [];
              });
              return (
                <Fragment key={group.id}>
                  <TableRow hover data-testid="spend-group" data-group={group.id}>
                    <TableCell sx={{ fontWeight: 600 }}>{plan ? group.shot : group.kind === 'casting' ? texts.casting : texts.outside}</TableCell>
                    <TableCell>{plan && group.part ? partTitle(group.part) : texts.noPart}</TableCell>
                    <TableCell>{plan ? <UnitSums bucket={group.accepted} /> : texts.noPart}</TableCell>
                    <TableCell>{plan ? <UnitSums bucket={group.lost} /> : texts.noPart}</TableCell>
                    <TableCell>{plan ? <UnitSums bucket={group.working} /> : texts.noPart}</TableCell>
                    <TableCell sx={{ fontWeight: 600 }}>
                      <UnitSums bucket={group.total} showUnknown />
                    </TableCell>
                    <TableCell>
                      <Stack spacing={0.5} sx={{ alignItems: 'flex-start' }}>
                        <span>{group.total.hasUsd ? spendAmount({ amount: group.total.usd, unit: 'USD' }) : texts.noUsd}</span>
                        {group.total.noUsd ? <Chip size="small" variant="outlined" label={texts.noUsdChip({ count: group.total.noUsd })} /> : null}
                        {group.total.usdEstimated ? (
                          <Chip
                            size="small"
                            color="warning"
                            label={texts.usdEstimatedChip({ count: group.total.usdEstimated })}
                            title={texts.usdEstimatedHint}
                          />
                        ) : null}
                      </Stack>
                    </TableCell>
                    <TableCell>
                      {plan ? (
                        <Stack direction="row" spacing={0.5}>
                          <ActionIconButton
                            size="small"
                            aria-label={texts.openSpend({ shot: group.shot })}
                            title={texts.openSpendHint({ shot: group.shot })}
                            onClick={() => onOpenSpend(group.shot)}
                          >
                            <ReceiptLongIcon fontSize="small" />
                          </ActionIconButton>
                          <ActionIconButton
                            size="small"
                            aria-label={texts.openPlan({ shot: group.shot })}
                            onClick={() => navigate(shotPageRoute('production', group.shot))}
                          >
                            <BuildIcon fontSize="small" />
                          </ActionIconButton>
                        </Stack>
                      ) : null}
                    </TableCell>
                  </TableRow>
                  {details.length ? (
                    <TableRow>
                      <TableCell colSpan={COLUMNS.length + 1} sx={{ overflowWrap: 'anywhere' }}>
                        {details.map(({ row, charge }) => (
                          <Box key={row.id}>
                            <Typography variant="body2">
                              {[row.shot || row.note, spendTexts.filters.kinds[row.kind], spendSource(row.provider), row.ref.generationId, charge]
                                .filter(Boolean)
                                .join(' · ')}
                            </Typography>
                            {row.priceInfo ? (
                              <Typography variant="caption" color="text.secondary">
                                {row.priceInfo}
                              </Typography>
                            ) : null}
                          </Box>
                        ))}
                      </TableCell>
                    </TableRow>
                  ) : null}
                </Fragment>
              );
            })}
          </TableBody>
        </Table>
      </TableContainer>
    </Paper>
  );
}
